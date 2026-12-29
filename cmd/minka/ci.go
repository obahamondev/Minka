package main

import (
	"context"
	"flag"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

func developmentCI(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("ci", flag.ContinueOnError)
	protocol := f.Bool("protocol", false, "require full checks plus the signed-out, offline Codex App Server handshake")
	full := f.Bool("full", false, "require PostgreSQL, CDK, offline images, sandbox and worker diagnostics")
	repo := f.String("repo", "", "public GitHub repository (owner/name)")
	branch := f.String("branch", "codex/core-fixture", "expected source branch")
	sha := f.String("sha", "", "full expected push commit SHA")
	run := f.Int64("run", 0, "GitHub Actions run ID")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *repo == "" || !domain.SHA(*sha) || *run <= 0 {
		return domain.ErrInvalid
	}
	c := tracker.Client{Binding: tracker.Binding{ID: "public:checks", Provider: "github", Project: "ci", Scope: *repo, Ready: "read-only"}, PublicRead: true}
	verify := c.DevelopmentCheck
	if *full {
		verify = c.FullDevelopmentCheck
	}
	if *protocol {
		verify = c.ProtocolDevelopmentCheck
	}
	receipt, e := verify(ctx, *branch, *sha, *run)
	if e != nil {
		return e
	}
	return printJSON(receipt)
}
