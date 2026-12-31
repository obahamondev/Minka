package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/loginprovider"
	"github.com/obahamondev/Minka/internal/portable"
)

// Keep this operator-only command offline. A passing check is limited to
// declared metadata. It never implies login, connectivity or consent.
type setupReport struct {
	Schema       string                     `json:"schema"`
	Login        []loginprovider.LoginSetup `json:"login"`
	Tracker      *console.TrackerSetup      `json:"tracker,omitempty"`
	Missing      []string                   `json:"missing"`
	Requests     int                        `json:"provider_requests"`
	LiveVerified bool                       `json:"live_verified"`
}

func accessCheck(args []string, out io.Writer) error {
	f := flag.NewFlagSet("access-check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	form := f.Bool("form", false, "render the public-only offline registration form")
	origin := f.String("origin", "https://127.0.0.1:8443", "operator HTTPS origin")
	providers := f.String("login-providers", "", "private login registrations")
	login := f.String("require-login", "", "github, google or microsoft")
	control := f.String("reader-control", "", "offline checks on a dedicated, stopped private reader installation")
	directory := f.String("tracker-bindings", "", "private operator grants")
	workspace := f.String("workspace", "", "workspace ID")
	project := f.String("project", "", "project ID")
	actor := f.String("actor", "", "actor ID")
	alias := f.String("alias", "", "one operator grant alias")
	create := f.Bool("require-create", false, "also require a separate creation reference")
	if e := f.Parse(args); e != nil || f.NArg() != 0 || domain.Sensitive([]byte(*origin)) {
		return domain.ErrInvalid
	}
	if *control != "" {
		if *directory == "" || f.NFlag() != 2 {
			return domain.ErrInvalid
		}
		sha := portable.ControllerRevision()
		if _, err := console.LocalAssets(sha); err != nil {
			return domain.ErrDenied
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := console.InspectReaderStore(ctx, *directory, *control); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"controller_sha": sha, "stopped": true, "provider_requests": 0, "live_verified": false})
	}
	if *form {
		valid := true
		f.Visit(func(arg *flag.Flag) {
			if arg.Name != "origin" && arg.Name != "form" {
				valid = false
			}
		})
		if !valid {
			return domain.ErrInvalid
		}
		return registrationForm(out, *origin)
	}
	if *login != "" && *login != "github" && *login != "google" && *login != "microsoft" {
		return domain.ErrInvalid
	}
	if *directory == "" && (*workspace != "" || *project != "" || *actor != "" || *alias != "" || *create) {
		return domain.ErrInvalid
	}
	report := setupReport{Schema: "minka.operator.access.v1", Missing: []string{}}
	entries, e := loginprovider.Inspect(*providers, *origin)
	if e != nil {
		return errors.New("invalid HTTPS origin or private login registration")
	}
	report.Login = entries
	for _, v := range entries {
		if v.State == "reference_unavailable" || v.State == "registration_required" && *login == v.Provider {
			report.Missing = append(report.Missing, v.Provider+"."+v.State)
		}
	}
	if *directory != "" {
		grants, e := console.OpenTrackerBindings(*directory)
		if e != nil {
			return errors.New("invalid private tracker registry")
		}
		item, e := grants.Inspect(*workspace, *project, *actor, *alias)
		if e != nil {
			return errors.New("specify one workspace, project, actor and grant alias")
		}
		report.Tracker = &item
		if item.Read != "metadata_checked" {
			report.Missing = append(report.Missing, "tracker.read."+item.Read)
		}
		if *create && item.Create != "metadata_checked" {
			report.Missing = append(report.Missing, "tracker.create."+item.Create)
		}
	}
	if e = json.NewEncoder(out).Encode(report); e != nil {
		return e
	}
	if len(report.Missing) > 0 {
		return errors.New("required provider metadata unavailable")
	}
	return nil
}
