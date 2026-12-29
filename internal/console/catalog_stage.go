package console

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/release"
	"github.com/obahamondev/Minka/internal/tracker"
)

//go:embed catalog_stages.sql
var catalogStagesSchema string

const stagedCatalog = "staged_smoke_verified"

// CatalogStageInput can accompany the existing owner-only catalog import.
// Both unmodified, separately downloaded evidence ZIPs are required. No
// caller may supply a trusted GitHub receipt or set a deployment state.
type CatalogStageInput struct {
	Run                int64
	Artifact           string
	StageZIP, SmokeZIP []byte
}

func (in *CatalogStageInput) valid() bool {
	return in == nil || in.Run > 0 && domain.Digest(in.Artifact) &&
		len(in.StageZIP) > 0 && len(in.StageZIP) <= release.MaxCatalogReceiptZIP &&
		len(in.SmokeZIP) > 0 && len(in.SmokeZIP) <= release.MaxCatalogReceiptZIP
}

type stageObservation struct {
	Facts   release.CatalogStageFacts
	Receipt tracker.CatalogDeliveryReceipt
}

func stageBuild(a portable.CatalogArchive, run int64, artifact string) release.CatalogBuild {
	return release.CatalogBuild{Version: 1, Source: a.CI.SHA, Manifest: a.ReleaseInventory, Spec: a.Manifest,
		Team: release.CatalogVercelTeam, Project: release.CatalogVercelProject, Supabase: release.CatalogSupabaseRef,
		Run: strconv.FormatInt(run, 10), Digest: artifact}
}

func verifyStage(ctx context.Context, in *CatalogStageInput, a portable.CatalogArchive, now time.Time) (*stageObservation, error) {
	if in == nil {
		return nil, nil
	}
	if !in.valid() || a.CI == nil || in.Run == a.CI.Run {
		return nil, domain.ErrInvalid
	}
	raw, e := release.ReviewCatalogSource(a.Base, a.Manifest, a.Decision, a.Candidate, a.Files, *a.CI)
	if e != nil || domain.Hash(raw) != a.ReleaseInventory {
		return nil, domain.ErrStale
	}
	facts, e := release.CheckCatalogStageArchives(in.StageZIP, in.SmokeZIP, raw, a.Base, stageBuild(a, in.Run, in.Artifact), a.CI.Completed, now)
	if e != nil {
		return nil, e
	}
	c := tracker.Client{Binding: tracker.Binding{ID: "public:checks", Provider: "github", Project: "ci", Scope: tracker.IntegrationRepo, Ready: "read-only"}, PublicRead: true}
	proof, e := c.VerifyCatalogDelivery(ctx, a.Base, facts, a.CI.Completed)
	if e != nil {
		return nil, e
	}
	return &stageObservation{Facts: facts, Receipt: proof}, nil
}

func (q *request) stagePin(a portable.CatalogArchive, data []byte) string {
	return domain.Key("minka.catalog.observation.v1", q.w, q.p, catalogTicket, 1, a.Request, a.CI.Proof, a.ReleaseInventory, domain.Hash(data))
}

func (q *request) readStage(a portable.CatalogArchive) (*stageObservation, error) {
	if q.t != catalogTicket || a.CI == nil {
		return nil, domain.ErrDenied
	}
	var data []byte
	var pin string
	var id int64
	e := q.tx.QueryRow("SELECT run,observation,digest FROM catalog_stages WHERE workspace=? AND project=? AND ticket=? AND revision=1", q.w, q.p, q.t).Scan(&id, &data, &pin)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var record stageObservation
	if pin != q.stagePin(a, data) || domain.Strict(data, &record) != nil || id != record.Receipt.Run || id == a.CI.Run ||
		!record.Receipt.Consistent(a.Base, record.Facts) || !record.Facts.Valid(stageBuild(a, id, record.Facts.Stage.Digest), a.CI.Completed, time.Unix(q.now, 999999999)) {
		return nil, domain.ErrCorrupt
	}
	return &record, nil
}

func (q *request) recordStage(a portable.CatalogArchive, record *stageObservation) (bool, error) {
	prior, e := q.readStage(a)
	if e != nil || record == nil {
		return false, e
	}
	if prior != nil {
		if domain.Key(prior) != domain.Key(record) {
			return false, domain.ErrConflict
		}
		return false, nil
	}
	data, e := json.Marshal(record)
	if e != nil || len(data) > 16384 || domain.Sensitive(data) {
		return false, domain.ErrCorrupt
	}
	pin := q.stagePin(a, data)
	if _, e = q.tx.Exec("INSERT INTO catalog_stages VALUES(?,?,?,1,?,?,?)", q.w, q.p, q.t, record.Receipt.Run, data, pin); e != nil {
		return false, domain.ErrConflict
	}
	if _, e = q.readStage(a); e != nil {
		return false, e
	}
	if e = q.emit(1, "catalog_stage_observed", "deploy", stagedCatalog, record.Receipt.Proof); e != nil {
		return false, e
	}
	return true, audit(q.tx, q.who.User.ID, "operator_catalog_stage", domain.Key(q.w, q.p, q.t, 1), pin, q.now)
}

func (s *stageObservation) evidence() object {
	d, r := s.Facts.Stage, s.Receipt
	return object{
		"basis": "github_actions_stage", "deployment_id": d.Deployment, "url": d.URL, "target": d.Target, "provider_state": d.State,
		"verified_at": d.Verified.Unix(), "finished_at": s.Facts.Finished.Unix(), "source_sha": d.Source, "artifact_digest": d.Digest,
		"inventory_digest": d.Manifest, "spec_digest": d.Spec,
		"run": r.Run, "attempt": 1, "release_url": fmt.Sprintf("https://github.com/%s/actions/runs/%d/attempts/1", tracker.IntegrationRepo, r.Run),
		"receipt_digest": r.Proof, "approvals_digest": r.Approvals, "stage_archive_digest": s.Facts.StageArchive, "smoke_archive_digest": s.Facts.SmokeArchive,
		"http_checks": s.Facts.HTTPChecks, "direct_checks": s.Facts.DirectChecks,
		"traffic_promoted": false, "live_probe": false, "deployment_authorized": false,
	}
}
