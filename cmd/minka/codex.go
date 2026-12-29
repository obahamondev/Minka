//go:build linux

package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka"
	"path/filepath"

	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/codexpilot"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/worker"
	"github.com/obahamondev/Minka/internal/workflow"
)

func doctor(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("doctor", flag.ContinueOnError)
	config := f.String("worker", "", "private Linux worker profile")
	app := f.Bool("app", false, "check authorized App Server before creating any thread or turn")
	jsonOut := f.Bool("json", false, "machine-readable readiness")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return domain.ErrInvalid
	}
	var profile *worker.Profile
	if *config != "" {
		v, e := worker.Read(*config)
		if e != nil {
			return e
		}
		profile = &v
	}
	diagnose := worker.Diagnose
	if *app {
		if profile == nil {
			return domain.ErrDenied
		}
		diagnose = worker.DiagnoseApp
	}
	r, e := diagnose(ctx, profile)
	if *jsonOut {
		if err := printJSON(r); err != nil {
			return err
		}
	} else {
		fmt.Printf("OS isolation  %s\nSupervisor    %s\nWorker        %s\nTransport     %s\nAccount       %s\nGo checker    %s\n", r.Isolation, r.Supervisor, r.Worker, r.Transport, r.Account, r.Checker)
		if r.App != nil {
			fmt.Printf("App Server    %t\nAccount type  %t\nModel/effort  %t\nIncluded use  %t\n", r.App.Initialized, r.App.ChatGPT, r.App.ModelAndEffort, r.App.IncludedUsage)
		}
	}
	return e
}

// readTicket opens a bounded local spool item. Re-open on every admission
// check, including the point immediately before starting each model turn.
func readTicket(path string) (domain.Item, error) {
	var item domain.Item
	raw, e := inputFile(path, nil)
	if e != nil || len(raw) > 256<<10 || domain.Strict(raw, &item) != nil {
		return item, domain.ErrInvalid
	}
	return item, item.Validate()
}
func codex(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return domain.ErrInvalid
	}
	action := args[0]
	f := flag.NewFlagSet("codex "+action, flag.ContinueOnError)
	pg := f.String("postgres", "", "private TLS connection profile for migrated state")
	file := f.String("worker", "", "private Linux worker profile")
	ticket := f.String("ticket", "", "trusted local spool path")
	root := f.String("state", ".minka/codex", "private state directory")
	graph := f.String("workflow", "", "approved two-turn graph")
	id := f.String("id", "", "run digest")
	subject := f.String("subject", "", "exact spec gate subject")
	feedback := f.String("feedback", "", "digest of requested changes")
	actor := f.String("actor", "", "operator alias verified by supervisor")
	delivery := f.String("decision", "", "external decision ID")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 || *file == "" || *ticket == "" {
		return domain.ErrInvalid
	}
	if action == "request-changes" && !domain.Digest(*feedback) || action != "request-changes" && *feedback != "" {
		return domain.ErrInvalid
	}
	switch action {
	case "run":
		if *id != "" || *subject != "" || *actor != "" || *delivery != "" {
			return domain.ErrDenied
		}
	case "approve", "reject", "request-changes":
		if !domain.Digest(*id) || !domain.Digest(*subject) || !domain.ID(*actor) || !domain.ID(*delivery) {
			return domain.ErrInvalid
		}
	default:
		return domain.ErrInvalid
	}
	profile, e := worker.Read(*file)
	if e != nil {
		return e
	}
	b, e := inputFile(*graph, minka.PilotWorkflow)
	if e != nil {
		return e
	}
	w, e := workflow.Parse(b)
	if e != nil || w.Mode != "pilot" {
		return domain.ErrDenied
	}
	cfg, e := profile.Config(ctx, func(context.Context) (domain.Item, error) { return readTicket(*ticket) })
	if e != nil {
		return e
	}
	db, e := openState(ctx, *root, action == "run", *pg)
	if e != nil {
		return e
	}
	defer db.Close()
	objects, e := artifacts.Open(filepath.Join(*root, "objects"))
	if e != nil {
		return e
	}
	defer objects.Close()
	p, e := codexpilot.Connect(ctx, db, objects, w, cfg)
	if e != nil {
		return e
	}
	if action != "run" {
		return p.Decide(ctx, store.Decision{Run: *id, Subject: *subject, Actor: *actor, Delivery: *delivery, Allow: action == "approve", Changes: *feedback})
	}
	r, e := p.Advance(ctx)
	if e != nil {
		return e
	}
	return summary(r)
}
