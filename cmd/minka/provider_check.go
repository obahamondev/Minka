package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/tracker"
)

// This is explicitly online, unlike access-check. All requests are
// unauthenticated and go to fixed public provider endpoints.
type publicCheck struct {
	Schema          string                         `json:"schema"`
	Controller      string                         `json:"controller_sha,omitempty"`
	Provider        string                         `json:"provider"`
	Observed        time.Time                      `json:"observed_at"`
	Status          string                         `json:"status"`
	Authenticated   bool                           `json:"authenticated"`
	WriteAuthorized bool                           `json:"write_authorized"`
	Discovery       *loginprovider.PublicDiscovery `json:"discovery,omitempty"`
	Resource        string                         `json:"resource_id,omitempty"`
	Target          string                         `json:"target_digest,omitempty"`
	Head            string                         `json:"head,omitempty"`
	Retry           int64                          `json:"retry_after_seconds,omitempty"`
}

func providerCheck(ctx context.Context, args []string, out io.Writer) error {
	f := flag.NewFlagSet("provider-check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	name := f.String("provider", "", "google, microsoft or github-issues")
	tenant := f.String("tenant", "", "single Entra directory ID")
	repo := f.String("repo", "", "public owner/repository")
	branch := f.String("branch", "", "exact branch")
	head := f.String("sha", "", "expected commit")
	if f.Parse(args) != nil || f.NArg() != 0 {
		return domain.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	report := publicCheck{Schema: "minka.provider.public.v1", Controller: portable.ControllerRevision(), Provider: *name}
	var err error
	switch *name {
	case "google", "microsoft":
		if *repo != "" || *branch != "" || *head != "" {
			return domain.ErrInvalid
		}
		var doc loginprovider.PublicDiscovery
		doc, err = loginprovider.CheckDiscovery(ctx, *name, *tenant)
		if err == nil {
			report.Discovery = &doc
			report.Status = "discovery_checked"
		}
	case "github-issues":
		if *tenant != "" || *repo == "" || *branch == "" || !domain.SHA(*head) {
			return domain.ErrInvalid
		}
		report.Resource, err = tracker.PublicGitHubTarget(ctx, *repo, *branch, *head)
		if err == nil {
			report.Status = "public_reads_checked"
			report.Target = domain.Key("github", *repo, *branch)
			report.Head = *head
		}
	default:
		return domain.ErrInvalid
	}
	if errors.Is(err, domain.ErrInvalid) {
		return domain.ErrInvalid
	}
	if err != nil {
		report.Status = "metadata_unverified"
		var limit tracker.RetryAfter
		switch {
		case errors.As(err, &limit):
			report.Status = "rate_limited"
			report.Retry = int64(limit.Delay / time.Second)
		case errors.Is(err, domain.ErrStale):
			report.Status = "head_changed"
		case errors.Is(err, tracker.NotFound):
			report.Status = "target_not_visible"
		}
	}
	report.Observed = time.Now().UTC().Truncate(time.Second)
	if e := json.NewEncoder(out).Encode(report); e != nil {
		return e
	}
	if err != nil {
		return errors.New("public provider check incomplete")
	}
	return nil
}
