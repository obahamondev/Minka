//go:build linux

package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"strings"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/handoff"
)

func handoffReview(ctx context.Context, args []string, out io.Writer) error {
	var q handoff.Inquiry
	f := flag.NewFlagSet("handoff-review", flag.ContinueOnError)
	// Unknown options and values may be sensitive. Only emit our fixed help.
	f.SetOutput(io.Discard)
	f.StringVar(&q.State, "state", "", "stopped private console directory")
	f.StringVar(&q.Bindings, "tracker-bindings", "", "private read-only binding directory")
	f.StringVar(&q.Profile, "worker", "", "operator profile metadata")
	f.StringVar(&q.Operator, "operator-ref", "", "independent operator reference digest")
	f.StringVar(&q.Scope.Workspace, "workspace", "", "workspace ID")
	f.StringVar(&q.Scope.Project, "project", "", "project ID")
	f.StringVar(&q.Scope.Ticket, "ticket", "", "ticket ID")
	f.StringVar(&q.Scope.Creator, "actor", "", "creator ID")
	f.StringVar(&q.Scope.Reviewer, "reviewer", "", "independent reviewer ID")
	f.Int64Var(&q.Scope.Revision, "revision", 0, "current ticket revision number")
	f.StringVar(&q.Scope.RevisionDigest, "revision-digest", "", "current ticket digest")
	f.StringVar(&q.Expect, "expect", "", "compare to an earlier review digest")
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		f.SetOutput(out)
		f.PrintDefaults()
		return nil
	}
	if f.Parse(args) != nil || f.NArg() != 0 {
		return domain.ErrInvalid
	}
	// These flags all require exactly one value. Reject repeated selectors.
	options := 0
	for i := 0; i < len(args); i++ {
		options++
		if !strings.Contains(args[i], "=") {
			i++
		}
	}
	empty := false
	f.Visit(func(fl *flag.Flag) { empty = empty || fl.Value.String() == "" })
	required := 11
	if q.Expect != "" {
		required++
	}
	if empty || options != f.NFlag() || options != required {
		return domain.ErrInvalid
	}
	receipt, err := handoff.Inspect(ctx, q)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(receipt)
}
