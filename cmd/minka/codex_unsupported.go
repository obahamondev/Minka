//go:build !linux

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/obahamondev/Minka/internal/domain"
)

// The strict worker and the portable pilot have different authorities. A
// control-plane build on another system must never silently select the pilot.
func doctor(_ context.Context, args []string) error {
	f := flag.NewFlagSet("doctor", flag.ContinueOnError)
	f.String("worker", "", "private Linux worker profile (Linux only)")
	f.Bool("app", false, "check authorized Linux worker (Linux only)")
	report := f.Bool("json", false, "machine-readable readiness")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 {
		return domain.ErrInvalid
	}
	if *report {
		if err := printJSON(map[string]any{
			"platform": runtime.GOOS, "worker": "blocked", "reason": "linux_worker_required",
			"checked": false,
		}); err != nil {
			return err
		}
	} else {
		fmt.Fprintln(os.Stderr, "Worker blocked: the strict worker requires Linux. No checks or agent calls performed.")
	}
	return domain.ErrDenied
}

func codex(_ context.Context, _ []string) error {
	fmt.Fprintln(os.Stderr, "The strict Codex workflow requires a Linux worker. The approved macOS pilot uses a separate minka-portable receipt.")
	return domain.ErrDenied
}
