package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"github.com/obahamondev/Minka/internal/tracker"
	"github.com/obahamondev/Minka/internal/workflow"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type envCredentials struct{ binding string }

func (c envCredentials) Resolve(_ context.Context, id, purpose string) ([]byte, error) {
	if c.binding != id {
		return nil, domain.ErrDenied
	}
	name := map[string]string{"read": "MINKA_TRACKER_READ", "webhook": "MINKA_WEBHOOK_SECRET"}[purpose]
	if name == "" || os.Getenv(name) == "" {
		return nil, domain.ErrDenied
	}
	return []byte(os.Getenv(name)), nil
}

// Explicit intake only. Network-originated work never enters the local
// template runner and this command has no tracker-write credentials.
func intake(ctx context.Context, args []string) error {
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	runID := f.String("id", "", "run to revalidate")
	public := f.Bool("public-read", false, "anonymous read-only GitHub request")
	binding := f.String("binding", "", "trusted binding JSON")
	dir := f.String("state", ".minka", "private state root")
	revision := f.String("base", "", "pinned project commit")
	cursor := f.String("cursor", "", "initial cursor for a new binding")
	port := f.Int("port", 8091, "loopback port")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if args[0] == "refresh" {
		if !domain.Digest(*runID) || *revision != "" || *cursor != "" {
			return domain.ErrInvalid
		}
	} else if !domain.SHA(*revision) || *runID != "" {
		return domain.ErrInvalid
	}
	if f.NArg() != 0 || *binding == "" || *port < 1024 || *port > 65535 {
		return domain.ErrInvalid
	}
	raw, e := os.ReadFile(*binding)
	if e != nil {
		return e
	}
	var b tracker.Binding
	if domain.Strict(raw, &b) != nil || b.AllowComments || !domain.ID(b.ID) || !domain.ID(b.Project) {
		return domain.ErrDenied
	}
	if e = os.MkdirAll(*dir, 0700); e != nil {
		return e
	}
	info, e := os.Lstat(*dir)
	if e != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return domain.ErrDenied
	}
	db, e := store.SQLite(ctx, filepath.Join(*dir, "state.sqlite"))
	if e != nil {
		return e
	}
	defer db.Close()
	raw, e = os.ReadFile("workflows/mvp.yaml")
	if e != nil {
		return e
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		return e
	}
	w.Mode = "preview"
	client := tracker.Client{Binding: b, Credentials: envCredentials{b.ID}}
	if *public {
		if b.Provider != "github" || args[0] == "serve" {
			return domain.ErrDenied
		}
		client.Credentials = nil
		client.PublicRead = true
	}
	service := tracker.Intake{State: db, Adapter: client, Workflow: w, Profile: store.Profile{Project: b.Project, Version: "intake-v1", Policy: domain.Key(b), Base: *revision, Build: "disabled", Target: "inbox", Scenario: "intake"}}
	if args[0] == "refresh" {
		r, e := db.Load(ctx, *runID)
		if e != nil {
			return e
		}
		if r.Profile.Target != "inbox" || r.Profile.Policy != domain.Key(b) || r.Item.Binding != b.ID || r.Workflow.Mode != "preview" {
			return domain.ErrDenied
		}
		current, e := db.Current(ctx, r.Item.Ref)
		if e != nil {
			return e
		}
		if current.ID != r.ID {
			return domain.ErrStale
		}
		service.Profile = r.Profile
		service.Workflow = r.Workflow
		if e = service.Refresh(ctx, r); e != nil && !errors.Is(e, domain.ErrStale) && !errors.Is(e, tracker.NotFound) {
			return e
		}
		current, e = db.Current(ctx, r.Item.Ref)
		if e != nil {
			return e
		}
		return summary(current)
	}
	if args[0] == "poll" {
		next, count, e := service.PollOnce(ctx, *cursor)
		if e != nil {
			return e
		}
		result := map[string]any{"more": next != "", "accepted": count}
		if b.Provider == "github" {
			result["next"] = next
		}
		return printJSON(result)
	}
	if _, e = client.Source(); e != nil {
		return e
	}
	if os.Getenv("MINKA_WEBHOOK_SECRET") == "" {
		return domain.ErrDenied
	}
	if e = db.PinBinding(ctx, b.ID, domain.Key(b)); e != nil {
		return e
	}
	listener, e := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if e != nil {
		return e
	}
	srv := http.Server{Handler: service, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	fmt.Fprintln(os.Stderr, "intake only on", listener.Addr())
	if e = srv.Serve(listener); errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
