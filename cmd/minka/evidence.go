package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func evidence(ctx context.Context, args []string, in io.Reader) error {
	f := flag.NewFlagSet("evidence", flag.ContinueOnError)
	receipt := f.Bool("receipt-stdin", false, "verify the exact historical PILOT-42 receipt on stdin")
	online := f.Bool("check-actions", false, "also recheck the public GitHub run, jobs, candidate and trusted inputs")
	archive := f.String("review-out", "", "create the verified review zip (new file)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || !*receipt && (*online || *archive != "") {
		return domain.ErrInvalid
	}
	if !*receipt {
		h, err := portable.PublishedHistory()
		if err != nil {
			return err
		}
		return printJSON(h)
	}
	h, b, err := portable.InspectHistory(ctx, minka.PortableTicket(), in, *online)
	if err != nil {
		return err
	}
	if *archive != "" {
		if err := createEvidenceFile(*archive, b); err != nil {
			return err
		}
	}
	if *online {
		fmt.Fprintln(os.Stderr, "GitHub Actions and candidate inputs rechecked")
	}
	return printJSON(h)
}

func createEvidenceFile(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	closed := f.Close()
	if err != nil {
		return err
	}
	return closed
}
