// Command minka operates the local software delivery controller.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/localrun"
	"github.com/obahamondev/Minka/internal/pilot"
	"github.com/obahamondev/Minka/internal/pilotimport"
	"github.com/obahamondev/Minka/internal/workflow"
	"syscall"

	"os"
	"os/signal"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if e := run(ctx, os.Args[1:]); e != nil && !errors.Is(e, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "minka:", e)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(help)
		return nil
	}
	if args[0] == "version" || args[0] == "--version" {
		if len(args) != 1 {
			return domain.ErrInvalid
		}
		return version()
	}
	if args[0] == "project" {
		return checkProject(args[1:])
	}
	if args[0] == "aws" {
		return localrun.AWSCommand(args[1:], os.Stdin, os.Stdout)
	}
	if args[0] == "local" {
		return localCommand(ctx, args[1:])
	}
	if args[0] == "plan" {
		return plan(args[1:])
	}
	if args[0] == "evidence" {
		return evidence(ctx, args[1:], os.Stdin)
	}
	if args[0] == "verify-design" {
		return verifyDesign(args[1:])
	}
	if args[0] == "review" {
		return review(ctx, args[1:])
	}
	if args[0] == "ci" {
		return developmentCI(ctx, args[1:])
	}
	if args[0] == "import-pilot" {
		return pilotimport.Run(ctx, args[1:], os.Stdout)
	}
	if args[0] == "service-check" {
		return serviceCheck(ctx, args[1:], os.Stdout)
	}
	if args[0] == "service-report" {
		return serviceReport(args[1:], os.Stdin, os.Stdout)
	}
	if args[0] == "snapshot" {
		return snapshotCommand(ctx, args[1:], os.Stdout)
	}
	if args[0] == "provider-check" {
		return providerCheck(ctx, args[1:], os.Stdout)
	}
	if args[0] == "handoff-review" {
		return handoffReview(ctx, args[1:], os.Stdout)
	}
	if args[0] == "access-evidence" {
		return accessEvidence(ctx, args[1:], os.Stdin, os.Stdout)
	}
	if args[0] == "access-check" {
		return accessCheck(args[1:], os.Stdout)
	}
	if args[0] == "user" {
		return userCommand(ctx, args[1:])
	}
	if args[0] == "serve" && !legacyIngress(args[1:]) {
		return serveConsole(ctx, args[1:])
	}
	if args[0] == "poll" || args[0] == "serve" || args[0] == "refresh" {
		return intake(ctx, args)
	}
	if args[0] == "doctor" {
		return doctor(ctx, args[1:])
	}
	if args[0] == "codex" {
		return codex(ctx, args[1:])
	}
	if args[0] != "demo" && args[0] != "validate" {
		return control(ctx, args)
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	manifest := f.String("workflow", "", "trusted workflow")
	ticket := f.String("ticket", "", "local ticket")
	out := f.String("out", "demo-output", "new demo directory")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if f.NArg() != 0 {
		return domain.ErrInvalid
	}
	b, e := inputFile(*manifest, minka.DeliveryWorkflow)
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
	if args[0] != "demo" || w.Mode != "fixture" {
		return domain.ErrDenied
	}
	b, e = inputFile(*ticket, minka.SampleTicket)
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
