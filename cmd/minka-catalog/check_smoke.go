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
	file := f.String("inventory", "", "exact reviewed inventory JSON file")
	digest := f.String("digest", "", "digest of reviewed inventory")
	artifact := f.String("artifact", "", "sealed prebuilt archive digest")
	source := f.String("sha", "", "reviewed source SHA")
	run := f.Int64("run", 0, "release workflow run ID")
	if f.Parse(args) != nil || f.NArg() != 0 || *run < 1 || !domain.SHA(*source) || !domain.Digest(*digest) ||
		!domain.Digest(*artifact) || *file == "" {
		return domain.ErrInvalid
	}
	base := portable.ControllerRevision()
	if !domain.SHA(base) {
		return domain.ErrDenied
	}
	st, e := os.Lstat(*file)
	if e != nil || !st.Mode().IsRegular() || st.Size() > 16384 {
		return domain.ErrInvalid
	}
	manifest, e := os.Open(*file)
	if e != nil {
		return domain.ErrInvalid
	}
	defer manifest.Close()
	opened, e := manifest.Stat()
	if e != nil || !os.SameFile(st, opened) {
		return domain.ErrDenied
	}
	review, e := io.ReadAll(io.LimitReader(manifest, 16385))
	var inv release.CatalogManifest
	if e != nil || len(review) > 16384 || domain.Hash(review) != *digest || domain.Strict(review, &inv) != nil || inv.Source != *source || inv.Base != base {
		return domain.ErrStale
	}
	raw, e := io.ReadAll(io.LimitReader(stdin, 32769))
	if e != nil || len(raw) > 32768 || domain.Sensitive(raw) {
		return domain.ErrInvalid
	}
	build := release.CatalogBuild{Version: 1, Source: *source, Manifest: *digest, Spec: inv.Spec, Digest: *artifact,
		Team: release.CatalogVercelTeam, Project: release.CatalogVercelProject, Supabase: release.CatalogSupabaseRef, Run: strconv.FormatInt(*run, 10)}
	result, e := release.ValidateCatalogReleaseSmoke(raw, review, base, build, time.Now().UTC())
	if e != nil {
		return e
	}
	return emit(map[string]any{"status": "consistent", "profile": result.Profile, "source_sha": *source, "controller_sha": base,
		"receipt_digest": domain.Hash(raw), "http_checks": len(result.Checks), "asset_digests": len(inv.Frontend),
		"provider_verified_by_command": false, "deployment_authorized": false})
}
