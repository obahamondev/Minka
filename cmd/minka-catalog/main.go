// Command minka-catalog operates one reviewed CAT-18 ticket. It never
// runs candidate code, applies SQL or invokes a hosting provider.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/obahamondev/Minka/internal/catalogcheck"
	"github.com/obahamondev/Minka/internal/catalogspec"
	"github.com/obahamondev/Minka/internal/catalogwork"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/release"
)

const help = `minka-catalog contract | prepare | spec | inspect | status | approve | implement | receipt | verify-release | check-smoke
Use contract for local policy inspection. Use verify-release -sha SHA -digest DIGEST
with a reviewed inventory on stdin to recheck public Actions.
Use check-smoke -sha SHA -inventory FILE -digest DIGEST -artifact DIGEST -run ID
with the HTTP receipt on stdin for offline consistency only. Include -access FILE to
check the separate Supabase read evidence for the same run. The remaining commands
require -pilot-state and -state. Use -h after a command for its exact flags.
Use status -summary en|es to read the journal without calling GitHub or Codex.
Build from a clean reviewed checkout with -buildvcs=true. This CLI cannot deploy.`

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		label := "blocked. Inspect local claims before retrying"
		for _, kind := range []error{domain.ErrWait, domain.ErrUnknown, domain.ErrBudget, domain.ErrStale, domain.ErrDenied, domain.ErrConflict, domain.ErrCorrupt, domain.ErrInvalid} {
			if errors.Is(err, kind) {
				label = kind.Error()
				break
			}
		}
		fmt.Fprintln(os.Stderr, "minka-catalog:", label)
		os.Exit(1)
	}
}
func emit(v any) error {
	data, e := json.Marshal(v)
	if e != nil || domain.Sensitive(data) {
		return domain.ErrCorrupt
	}
	_, e = os.Stdout.Write(append(data, '\n'))
	return e
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "help" || args[0] == "--help" {
		fmt.Println(help)
		return nil
	}
	cmd := args[0]
	if cmd == "check-smoke" {
		return checkSmoke(args[1:], os.Stdin)
	}
	if cmd == "verify-release" {
		f := flag.NewFlagSet(cmd, flag.ContinueOnError)
		f.SetOutput(io.Discard)
		sha := f.String("sha", "", "reviewed child commit")
		digest := f.String("digest", "", "reviewed inventory digest")
		if err := f.Parse(args[1:]); err == flag.ErrHelp {
			f.SetOutput(os.Stdout)
			f.PrintDefaults()
			return flag.ErrHelp
		} else if err != nil || f.NArg() != 0 || !domain.SHA(*sha) || !domain.Digest(*digest) {
			return domain.ErrInvalid
		}
		base := portable.ControllerRevision()
		if !domain.SHA(base) {
			return domain.ErrDenied
		}
		raw, e := io.ReadAll(io.LimitReader(os.Stdin, 16385))
		if e != nil {
			return domain.ErrInvalid
		}
		if e = release.VerifyCatalogSource(ctx, raw, *digest, base, *sha); e != nil {
			return e
		}
		return emit(map[string]any{"candidate_sha": *sha, "controller_sha": base, "inventory_digest": *digest, "independent_ci": "verified", "deployment_authorized": false})
	}
	if cmd == "contract" {
		if len(args) != 1 {
			return domain.ErrInvalid
		}
		return emit(map[string]any{"ticket": json.RawMessage(catalogspec.Ticket()), "ticket_digest": catalogspec.TicketHash, "policy": catalogwork.Policy(), "acceptance": catalogcheck.ContractDigest(), "controller_sha": portable.ControllerRevision(), "model": catalogwork.Model, "turn_limit": 2, "tokens_limit": portable.MaxTokens, "paths": catalogwork.Paths(), "trusted": catalogwork.Digests(catalogwork.Infrastructure()), "deploy": false})
	}
	f := flag.NewFlagSet(cmd, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	var x portable.CatalogRun
	var n portable.Native
	var g portable.PilotGate
	var base, pin, subject, m, id, sha, locale string
	var runID int64
	var attempt int
	switch cmd {
	case "prepare", "spec", "implement":
		f.StringVar(&n.CLI, "codex", portable.DefaultCLI, "official signed CLI executable")
		f.StringVar(&n.Pin, "codex-sha256", "", "required digest of any non-default CLI")
		f.StringVar(&n.Profile, "profile", "", "optional authorized Codex profile for the CLI only")
		x.Worker = n
	case "status":
		f.StringVar(&locale, "summary", "en", "read-only journal summary (en or es)")
	case "inspect", "approve", "receipt":
	default:
		return domain.ErrInvalid
	}
	f.StringVar(&x.State, "state", "", "absolute private CAT-18 state path")
	f.StringVar(&x.Pilot.State, "pilot-state", "", "original private PILOT-42 state directory")
	if cmd == "prepare" {
		f.StringVar(&base, "base", "", "exact approved clean controller and candidate parent SHA")
		f.StringVar(&g.Request, "pilot-request", "", "PILOT-42 request digest")
		f.StringVar(&g.Manifest, "pilot-manifest", "", "approved PILOT-42 review manifest digest")
		f.StringVar(&g.SHA, "pilot-sha", "", "exact PILOT-42 candidate commit")
		f.Int64Var(&g.Run, "pilot-run", 0, "PILOT-42 Actions run")
		f.IntVar(&g.Attempt, "pilot-attempt", 1, "PILOT-42 Actions attempt")
	} else {
		f.StringVar(&pin, "request", "", "prepared CAT-18 request digest")
	}
	if cmd == "approve" {
		f.StringVar(&subject, "accept", "", "reviewed CAT-18 subject")
		f.StringVar(&m, "manifest", "", "reviewed CAT-18 manifest digest")
		f.StringVar(&id, "decision", "", "unique human decision alias")
	}
	if cmd == "receipt" {
		f.StringVar(&sha, "sha", "", "exact CAT-18 candidate commit")
		f.Int64Var(&runID, "run", 0, "CAT-18 Actions run")
		f.IntVar(&attempt, "attempt", 1, "CAT-18 Actions attempt")
	}
	if e := f.Parse(args[1:]); errors.Is(e, flag.ErrHelp) {
		f.SetOutput(os.Stdout)
		f.PrintDefaults()
		return flag.ErrHelp
	} else if e != nil || f.NArg() != 0 || x.Pilot.State == "" || x.State == "" {
		return domain.ErrInvalid
	}
	if x.Worker != nil {
		x.Worker = n
	}
	x.ControllerSHA = portable.ControllerRevision()
	if x.ControllerSHA == "" {
		return domain.ErrDenied
	}
	ticket, e := os.ReadFile("testdata/model-pilot.json")
	if e != nil || domain.Hash(ticket) != portable.TicketHash {
		return domain.ErrDenied
	}
	x.Pilot.Ticket = ticket
	switch cmd {
	case "prepare":
		request, report, e := x.Prepare(ctx, base, g)
		if e != nil {
			if report.Stage != "" {
				_ = emit(report.DiagnosticView("en"))
			}
			return e
		}
		return emit(map[string]any{"request": request, "stage": report.Stage, "ticket": "CAT-18", "turns": 0})
	case "spec", "implement":
		cp, report, e := x.Step(ctx, pin, cmd)
		if e != nil {
			if report.Stage != "" {
				_ = emit(map[string]string{"stage": report.Stage})
			}
			return e
		}
		return emit(map[string]any{"stage": report.Stage, "checkpoint": cp})
	case "approve":
		exp, e := x.Approve(pin, subject, m, id)
		if e != nil {
			return e
		}
		return emit(map[string]any{"approval": "recorded", "expires": exp.UTC().Format(time.RFC3339Nano), "deployment_authorized": false})
	case "status":
		v, e := x.Status(pin, locale)
		if e != nil {
			return e
		}
		return emit(v)
	case "inspect":
		cp, e := x.Inspect(pin)
		if e != nil {
			return e
		}
		return emit(cp)
	case "receipt":
		cp, e := x.Receipt(ctx, pin, sha, runID, attempt)
		if e != nil {
			return e
		}
		return emit(cp)
	}
	return domain.ErrInvalid
}
