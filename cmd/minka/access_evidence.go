package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/telemetry"
)

func accessEvidence(ctx context.Context, args []string, in io.Reader, out io.Writer) error {
	var s console.AccessScope
	f := flag.NewFlagSet("access-evidence", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	state := f.String("state", "", "stopped private console directory")
	pin := f.String("digest", "", "independently saved digest for the observation file on stdin")
	f.StringVar(&s.Workspace, "workspace", "", "workspace ID")
	f.StringVar(&s.Project, "project", "", "project ID")
	f.StringVar(&s.Actor, "actor", "", "test actor user ID")
	f.StringVar(&s.Login, "login", "", "one of google, microsoft or github")
	f.StringVar(&s.Ticket, "ticket", "", "approved test ticket ID")
	f.BoolVar(&s.SingleReader, "single-reader", false, "resolve the only import under this one-issue session on a stopped owner installation")
	f.StringVar(&s.Bindings, "tracker-bindings", "", "operator grant directory, metadata only")
	if e := f.Parse(args); e != nil {
		return domain.ErrInvalid
	}
	if f.NArg() != 0 || *state == "" || !domain.Digest(*pin) {
		return domain.ErrInvalid
	}
	// An arbitrary command-line SHA cannot replace clean build provenance.
	window, e := telemetry.ReadHTTP(in, portable.ControllerRevision(), *pin)
	if e != nil {
		return e
	}
	summary, e := console.CollectAccess(ctx, *state, s, window)
	if e != nil {
		return e
	}
	return json.NewEncoder(out).Encode(summary)
}
