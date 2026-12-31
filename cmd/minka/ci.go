package main

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

func developmentCI(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("ci", flag.ContinueOnError)
	suite := f.String("suite", "", "integration, browser, macos or qualification on a public product or review branch")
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
	if *suite != "" {
		if *protocol || *full {
			return domain.ErrInvalid
		}
		expected := tracker.IntegrationBranch
		f.Visit(func(v *flag.Flag) {
			if v.Name == "branch" {
				expected = *branch
			}
		})
		receipt, e := c.SuiteCheck(ctx, *suite, expected, *sha, *run)
		if e != nil {
			return describeCIRetry(e)
		}
		return printJSON(receipt)
	}
	verify := c.DevelopmentCheck
	if *full {
		verify = c.FullDevelopmentCheck
	}
	if *protocol {
		verify = c.ProtocolDevelopmentCheck
	}
	receipt, e := verify(ctx, *branch, *sha, *run)
	if e != nil {
		return describeCIRetry(e)
	}
	return printJSON(receipt)
}

func describeCIRetry(e error) error {
	var limited tracker.RetryAfter
	if errors.As(e, &limited) {
		return fmt.Errorf("%w, retry the read after %s", e, limited.Delay)
	}
	return e
}
