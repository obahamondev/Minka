//go:build linux

// minka-supervisor serves one isolated Linux operator profile.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/obahamondev/Minka/internal/workspace"
	"github.com/obahamondev/Minka/supervisor"
)

func run(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("minka-supervisor", flag.ContinueOnError)
	inspect := f.Bool("inspect", false, "read-only Linux inventory, optionally with both profiles")
	profile := f.String("worker", "", "private worker profile")
	settings := f.String("operator", "", "private operator settings")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *inspect && f.NArg() == 0 && (*profile == "") == (*settings == "") {
		report := supervisor.InspectHost(*profile, *settings)
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return err
		}
		if len(report.Blockers) != 0 {
			return workspace.ErrIsolation
		}
		return nil
	}
	if *inspect || f.NArg() != 0 || *profile == "" || *settings == "" {
		f.Usage()
		return errors.New("missing configuration")
	}
	server, operator, e := supervisor.Install(ctx, *profile, *settings)
	if e != nil {
		return e
	}
	defer operator.Close()
	defer server.Close()
	return server.Serve(ctx)
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	e := run(ctx, os.Args[1:])
	if e == nil || errors.Is(e, flag.ErrHelp) {
		return
	}
	if errors.Is(e, workspace.ErrIsolation) {
		fmt.Fprintln(os.Stderr, "minka-supervisor: required Linux isolation unavailable")
	} else {
		fmt.Fprintln(os.Stderr, "minka-supervisor: operator installation unavailable")
	}
	os.Exit(1)
}
