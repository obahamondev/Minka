package release

import (
	"archive/zip"
	"bytes"
	"io"
	"net/url"
	"strconv"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Only the two small evidence archives are consumed. Never unpack a candidate,
// dependency, log, prebuilt archive or provider response onto the operator host.
const MaxCatalogReceiptZIP = 128 << 10

type CatalogStageRecord struct {
	CatalogBuild
	Deployment      string    `json:"deployment_id"`
	URL             string    `json:"url"`
	Target          string    `json:"target"`
	State           string    `json:"provider_state"`
	TrafficPromoted *bool     `json:"traffic_promoted"`
	Verified        time.Time `json:"verified_at"`
}

// CatalogStageFacts are structural facts, not authorization or live provider
// state. A trusted Actions check must separately authenticate both ZIP digests.
type CatalogStageFacts struct {
	Stage                             CatalogStageRecord
	StageArchive, SmokeArchive        string
	StageSize, SmokeSize              int64
	SmokeDigest, AccessDigest         string
	FirstHTTP, HTTPFinished, Finished time.Time
	HTTPChecks, DirectChecks          int
}

func (f CatalogStageFacts) Valid(expected CatalogBuild, earliest, now time.Time) bool {
	d := f.Stage
	id, e := strconv.ParseInt(d.Run, 10, 64)
	u, err := url.Parse(d.URL)
	return e == nil && id > 0 && d.Run == strconv.FormatInt(id, 10) && d.CatalogBuild == expected &&
		d.Version == 1 && domain.SHA(d.Source) && domain.Digest(d.Manifest) && domain.Digest(d.Spec) && domain.Digest(d.Digest) &&
		d.Team == CatalogVercelTeam && d.Project == CatalogVercelProject && d.Supabase == CatalogSupabaseRef &&
		catalogDeployment.MatchString(d.Deployment) && err == nil && catalogHost.MatchString(u.Host) && d.URL == "https://"+u.Host &&
		(d.Target == "production" || d.Target == "staging") && d.State == "READY" && d.TrafficPromoted != nil && !*d.TrafficPromoted &&
		!earliest.IsZero() && !d.Verified.Before(earliest) && !f.FirstHTTP.Before(d.Verified) && !f.HTTPFinished.Before(f.FirstHTTP) &&
		!f.Finished.Before(f.HTTPFinished) && !f.Finished.After(now) &&
		f.HTTPChecks == len(catalogHTTPOrder) && f.DirectChecks == len(catalogReadOrder) &&
		f.StageSize > 0 && f.StageSize <= MaxCatalogReceiptZIP && f.SmokeSize > 0 && f.SmokeSize <= MaxCatalogReceiptZIP &&
		domain.Digest(f.SmokeDigest) && domain.Digest(f.AccessDigest) && f.SmokeDigest != f.AccessDigest &&
		domain.Digest(f.StageArchive) && domain.Digest(f.SmokeArchive) && f.StageArchive != f.SmokeArchive
}

func receiptFiles(raw []byte, allowed map[string]int64) (map[string][]byte, error) {
	if len(raw) == 0 || len(raw) > MaxCatalogReceiptZIP {
		return nil, domain.ErrInvalid
	}
	r, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil || len(r.File) != len(allowed) {
		return nil, domain.ErrDenied
	}
	out := map[string][]byte{}
	for _, f := range r.File {
		limit, ok := allowed[f.Name]
		if !ok || out[f.Name] != nil || !f.Mode().IsRegular() || f.Flags&1 != 0 || f.UncompressedSize64 == 0 ||
			f.UncompressedSize64 > uint64(limit) || (f.Method != zip.Deflate && f.Method != zip.Store) {
			return nil, domain.ErrDenied
		}
		part, e := f.Open()
		if e != nil {
			return nil, domain.ErrCorrupt
		}
		b, e := io.ReadAll(io.LimitReader(part, limit+1))
		closed := part.Close()
		if e != nil || closed != nil || int64(len(b)) > limit || uint64(len(b)) != f.UncompressedSize64 || domain.Sensitive(b) {
			return nil, domain.ErrCorrupt
		}
		out[f.Name] = b
	}
	return out, nil
}

func CheckCatalogStageArchives(stageZIP, smokeZIP, review []byte, controller string, expected CatalogBuild, earliest, now time.Time) (CatalogStageFacts, error) {
	var empty CatalogStageFacts
	staged, e := receiptFiles(stageZIP, map[string]int64{"deployment.json": 16384})
	if e != nil {
		return empty, e
	}
	smoke, e := receiptFiles(smokeZIP, map[string]int64{"receipt.json": 32768, "access.json": 16384})
	if e != nil {
		return empty, e
	}
	var stage CatalogStageRecord
	if domain.Strict(staged["deployment.json"], &stage) != nil || stage.CatalogBuild != expected ||
		stage.TrafficPromoted == nil || *stage.TrafficPromoted {
		return empty, domain.ErrDenied
	}
	raw, extra := smoke["receipt.json"], smoke["access.json"]
	web, direct, e := ValidateCatalogReceiptPair(raw, extra, review, controller, expected, now)
	if e != nil {
		return empty, e
	}
	if stage.Deployment != web.Deployment || stage.URL != web.URL || stage.Target != web.Target || stage.State != web.State ||
		!stage.Verified.Equal(web.Verified) || len(web.Checks) == 0 {
		return empty, domain.ErrStale
	}
	facts := CatalogStageFacts{Stage: stage, StageArchive: domain.Hash(stageZIP), SmokeArchive: domain.Hash(smokeZIP),
		StageSize: int64(len(stageZIP)), SmokeSize: int64(len(smokeZIP)),
		SmokeDigest: domain.Hash(raw), AccessDigest: domain.Hash(extra),
		FirstHTTP: web.Checks[0].At, HTTPFinished: web.Finished, Finished: direct.Finished,
		HTTPChecks: len(web.Checks), DirectChecks: len(direct.Checks)}
	if !facts.Valid(expected, earliest, now) {
		return empty, domain.ErrDenied
	}
	return facts, nil
}
