// minka-portable is an opt-in macOS pilot. It cannot certify Linux readiness.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "minka-portable catalog|preflight|prepare|spec|approve|implement|inspect|status|receipt")
		os.Exit(2)
	}
	if e := run(ctx, os.Args[1], os.Args[2:]); e != nil {
		if !errors.Is(e, domain.ErrUnknown) && !errors.Is(e, domain.ErrStale) && !errors.Is(e, domain.ErrConflict) &&
			!errors.Is(e, domain.ErrCorrupt) && !errors.Is(e, domain.ErrBudget) && !errors.Is(e, domain.ErrDenied) && !errors.Is(e, domain.ErrInvalid) {
			fmt.Fprintln(os.Stderr, "portable pilot blocked, inspect the redacted stage before retry")
		} else {
			fmt.Fprintln(os.Stderr, "portable pilot blocked:", e)
		}
		os.Exit(1)
	}
}
func emit(v any) error { return json.NewEncoder(os.Stdout).Encode(v) }
func run(ctx context.Context, command string, args []string) error {
	f := flag.NewFlagSet(command, flag.ContinueOnError)
	f.SetOutput(os.Stderr)
	var n portable.Native
	var summary, state, pin, model, base, subject, manifest, decision, sha string
	var runID int64
	var attempt int
	switch command {
	case "catalog", "preflight", "prepare", "spec", "implement":
		f.StringVar(&n.CLI, "codex", portable.DefaultCLI, "absolute path to the approved official Codex CLI")
		f.StringVar(&n.Pin, "codex-sha256", "", "required sha256: digest for a non-default executable")
		f.StringVar(&n.Profile, "profile", "", "optional canonical approved CODEX_HOME interpreted only by Codex")
	case "approve", "inspect", "status", "receipt":
	default:
		return domain.ErrInvalid
	}
	if command == "catalog" || command == "preflight" || command == "status" || command == "receipt" {
		f.StringVar(&summary, "summary", "", "redacted read-only view in en or es")
	}
	if command == "preflight" || command == "prepare" {
		f.StringVar(&model, "model", "", "approved OpenAI model with low reasoning effort")
	}
	if command != "catalog" && command != "preflight" {
		f.StringVar(&state, "state", "", "absolute private pilot state directory outside the repository")
	}
	if command == "prepare" {
		f.StringVar(&base, "base", "", "approved exact parent commit")
	}
	if command != "catalog" && command != "preflight" && command != "prepare" {
		f.StringVar(&pin, "request", "", "prepared request digest")
	}
	if command == "approve" {
		f.StringVar(&subject, "accept", "", "reviewed SPEC subject")
		f.StringVar(&manifest, "manifest", "", "reviewed manifest SHA-256 digest")
		f.StringVar(&decision, "decision", "", "recorded operator decision ID")
	}
	if command == "receipt" {
		f.StringVar(&sha, "sha", "", "exact candidate commit")
		f.Int64Var(&runID, "run", 0, "GitHub Actions run ID")
		f.IntVar(&attempt, "attempt", 1, "GitHub Actions run attempt")
	}
	if f.Parse(args) != nil || f.NArg() != 0 || (summary != "" && summary != "es" && summary != "en") {
		return domain.ErrInvalid
	}
	if command == "preflight" || command == "catalog" {
		var report portable.Report
		var e error
		if command == "catalog" {
			report, e = portable.Catalog(ctx, n)
		} else {
			report, e = portable.Probe(ctx, n, model)
		}
		var output any = report
		if summary != "" {
			output = report.DiagnosticView(summary)
		}
		if err := emit(output); err != nil {
			return err
		}
		return e
	}
	if state == "" {
		return domain.ErrInvalid
	}
	ticket, e := os.ReadFile("testdata/model-pilot.json")
	if e != nil {
		return domain.ErrInvalid
	}
	x := portable.Run{Worker: n, State: state, Ticket: ticket}
	switch command {
	case "prepare":
		req, r, e := x.Prepare(ctx, base, model)
		if err := emit(struct {
			Request string
			Report  portable.Report
		}{req, r}); err != nil {
			return err
		}
		return e
	case "approve":
		until, e := x.Approve(pin, subject, manifest, decision)
		if e != nil {
			return e
		}
		return emit(struct {
			Approved string
			Expires  time.Time
		}{subject, until})
	case "spec", "implement":
		cp, r, e := x.Step(ctx, pin, command)
		if e != nil {
			_ = emit(r)
			return e
		}
		return emit(cp)
	case "inspect":
		cp, e := x.Inspect(pin)
		if e != nil {
			return e
		}
		return emit(cp)
	case "status":
		if summary == "" {
			summary = "en"
		}
		view, e := x.Status(pin, summary)
		if e != nil {
			return e
		}
		return emit(view)
	case "receipt":
		if summary != "" {
			view, e := x.ReceiptView(ctx, pin, sha, runID, attempt, summary)
			if e != nil {
				return e
			}
			return emit(view)
		}
		proof, e := x.Receipt(ctx, pin, sha, runID, attempt)
		if e != nil {
			return e
		}
		return emit(proof)
	}
	return domain.ErrInvalid
}
