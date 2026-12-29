package main

import (
	"flag"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/release"
)

// This is an offline consistency check. The caller must independently
// authenticate the build, deployment and smoke job before trusting a result.
func checkSmoke(args []string, stdin io.Reader) error {
	f := flag.NewFlagSet("check-smoke", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	access := f.String("access", "", "optional exact direct access receipt")
	file := f.String("inventory", "", "exact reviewed inventory JSON file")
	digest := f.String("digest", "", "digest of reviewed inventory")
	artifact := f.String("artifact", "", "sealed prebuilt archive digest")
	source := f.String("sha", "", "reviewed source SHA")
	run := f.Int64("run", 0, "release workflow run ID")
	if err := f.Parse(args); err == flag.ErrHelp {
		f.SetOutput(os.Stdout)
		f.PrintDefaults()
		return flag.ErrHelp
	} else if err != nil {
		return domain.ErrInvalid
	}
	directRequested := false
	f.Visit(func(option *flag.Flag) {
		if option.Name == "access" {
			directRequested = true
		}
	})
	if directRequested && *access == "" || f.NArg() != 0 || *run < 1 || !domain.SHA(*source) || !domain.Digest(*digest) ||
		!domain.Digest(*artifact) || *file == "" {
		return domain.ErrInvalid
	}
	base := portable.ControllerRevision()
	if !domain.SHA(base) {
		return domain.ErrDenied
	}
	review, e := readCatalogEvidence(*file)
	if e != nil {
		return e
	}
	var inv release.CatalogManifest
	if domain.Hash(review) != *digest || domain.Strict(review, &inv) != nil || inv.Source != *source || inv.Base != base {
		return domain.ErrStale
	}
	raw, e := io.ReadAll(io.LimitReader(stdin, 32769))
	if e != nil || len(raw) > 32768 || domain.Sensitive(raw) {
		return domain.ErrInvalid
	}
	build := release.CatalogBuild{Version: 1, Source: *source, Manifest: *digest, Spec: inv.Spec, Digest: *artifact,
		Team: release.CatalogVercelTeam, Project: release.CatalogVercelProject, Supabase: release.CatalogSupabaseRef, Run: strconv.FormatInt(*run, 10)}
	now := time.Now().UTC()
	var result release.CatalogSmoke
	var direct release.CatalogAccess
	var extra []byte
	if *access == "" {
		result, e = release.ValidateCatalogReleaseSmoke(raw, review, base, build, now)
	} else {
		extra, e = readCatalogEvidence(*access)
		if e != nil {
			return e
		}
		result, direct, e = release.ValidateCatalogReceiptPair(raw, extra, review, base, build, now)
	}
	if e != nil {
		return e
	}
	out := map[string]any{"status": "consistent", "profile": result.Profile, "source_sha": *source, "controller_sha": base,
		"receipt_digest": domain.Hash(raw), "http_checks": len(result.Checks), "asset_digests": len(inv.Frontend),
		"direct_checks": len(direct.Checks), "provider_verified_by_command": false, "deployment_authorized": false}
	if *access != "" {
		out["direct_receipt_digest"] = domain.Hash(extra)
		out["direct_profile"] = direct.Profile
	}
	return emit(out)
}

func readCatalogEvidence(file string) ([]byte, error) {
	st, e := os.Lstat(file)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 16384 {
		return nil, domain.ErrInvalid
	}
	input, e := os.Open(file)
	if e != nil {
		return nil, domain.ErrInvalid
	}
	defer input.Close()
	opened, e := input.Stat()
	if e != nil || !os.SameFile(st, opened) {
		return nil, domain.ErrDenied
	}
	raw, e := io.ReadAll(io.LimitReader(input, 16385))
	if e != nil || len(raw) > 16384 || domain.Sensitive(raw) {
		return nil, domain.ErrInvalid
	}
	return raw, nil
}
