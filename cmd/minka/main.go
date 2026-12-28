// Command minka operates the local software delivery controller.
package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/workflow"
	"github.com/obahamondev/Minka/internal/workspace"
	"os"
	"os/signal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if e := run(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "minka:", e)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(help)
		return nil
	}
	if args[0] == "doctor" {
		if e := workspace.Probe(ctx); e != nil {
			return e
		}
		fmt.Println("namespace probe passed; live authorization still required")
		return nil
	}
	if args[0] != "demo" && args[0] != "validate" {
		return control(ctx, args)
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	manifest := f.String("workflow", "workflows/mvp.yaml", "trusted workflow")
	ticket := f.String("ticket", "testdata/health.json", "local ticket")
	out := f.String("out", "demo-output", "new demo directory")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return domain.ErrInvalid
	}
	b, e := os.ReadFile(*manifest)
	if e != nil {
		return e
	}
	w, e := workflow.Parse(b)
	if e != nil {
		return e
	}
	if args[0] == "validate" {
		fmt.Println(w.ID, w.Hash())
		return nil
	}
	if args[0] == "doctor" {
		if e := workspace.Probe(ctx); e != nil {
			return e
		}
		fmt.Println("namespace probe passed; live authorization still required")
		return nil
	}
	if args[0] != "demo" || w.Mode != "fixture" {
		return domain.ErrDenied
	}
	b, e = os.ReadFile(*ticket)
	if e != nil {
		return e
	}
	var item domain.Item
	if e = domain.Strict(b, &item); e != nil {
		return e
	}
	proof, e := pilot.Demo(ctx, item, w.Defaults.Budget, *out, os.Stdout)
	if e != nil {
		return e
	}
	fmt.Println(proof.Result, "(local template, no model or deployment)")
	return nil
}
