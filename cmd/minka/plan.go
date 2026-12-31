package main

import (
	"flag"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/phase"
	"os"
)

func jsonFile(path string, value any) error {
	raw, e := inputFile(path, nil)
	if e != nil {
		return e
	}
	if domain.Sensitive(raw) {
		return domain.ErrDenied
	}
	return domain.Strict(raw, value)
}
func plan(args []string) error {
	f := flag.NewFlagSet("plan", flag.ContinueOnError)
	design := f.String("design", "", "reviewable architecture JSON")
	policy := f.String("policy", "", "trusted project constraints")
	out := f.String("out", "", "new directory for the validated bundle")
	workspace := f.String("workspace", "", "workspace ID for a scoped ticket preview")
	source := f.String("ticket", "", "normalized ticket JSON for the review package")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return domain.ErrInvalid
	}
	var d phase.Design
	var p phase.Policy
	if e := jsonFile(*design, &d); e != nil {
		return e
	}
	if e := jsonFile(*policy, &p); e != nil {
		return e
	}
	v, e := d.Compile(p)
	if e != nil {
		return e
	}
	b := artifacts.Bundle{}
	scope := designScope(d, p)
	if *source != "" || *workspace != "" {
		var item domain.Item
		if !domain.ID(*workspace) || jsonFile(*source, &item) != nil || item.Validate() != nil || item.Project != d.Project || item.Revision != d.Revision || item.Body != d.Requirement || item.Disposition() != "ready" {
			return domain.ErrStale
		}
		scope.Workspace = *workspace
		scope.Ticket = item.Native
		scope.Input = domain.Key(item)
	}
	man, e := v.WriteReview(b, scope)
	if e != nil {
		return e
	}
	if _, e = phase.VerifyReview(b, p, scope); e != nil {
		return e
	}
	hashes := map[string]string{}
	for name, raw := range b {
		hashes[name] = domain.Hash(raw)
	}
	if *out != "" {
		if e = os.Mkdir(*out, 0700); e != nil {
			return e
		}
		root, e := os.OpenRoot(*out)
		if e != nil {
			return e
		}
		defer root.Close()
		for name, raw := range b {
			file, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			_, e = file.Write(raw)
			if err := file.Close(); e == nil {
				e = err
			}
			if e != nil {
				return e
			}
		}
	}
	return printJSON(map[string]any{"plan": v.Delivery, "artifacts": hashes, "bundle": domain.Key(hashes), "authorized": false, "subject": man.Subject(), "review_digest": man.Digest(), "scope": scope, "ticket_bound": *source != ""})
}

func designScope(d phase.Design, p phase.Policy) design.Scope {
	return design.Scope{Workspace: "offline", Project: d.Project, Ticket: "unbound", Revision: d.Revision, Input: domain.Key("offline", d.Requirement), Policy: domain.Key(p)}
}
