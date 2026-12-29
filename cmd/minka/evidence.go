package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func evidence(ctx context.Context, args []string, in io.Reader) error {
	f := flag.NewFlagSet("evidence", flag.ContinueOnError)
	viewer := f.String("out", "", "save the bundled offline PILOT-42 viewer (new .html file)")
	receipt := f.Bool("receipt-stdin", false, "verify the exact historical PILOT-42 receipt on stdin")
	online := f.Bool("check-actions", false, "also recheck the public GitHub run, jobs, candidate and trusted inputs")
	archive := f.String("review-out", "", "create the verified review zip (new file)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || !*receipt && (*online || *archive != "") {
		return domain.ErrInvalid
	}
	if *viewer != "" {
		if *receipt {
			return domain.ErrInvalid
		}
		return exportViewer(*viewer)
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

func exportViewer(path string) error {
	if filepath.Ext(path) != ".html" {
		return domain.ErrInvalid
	}
	if _, err := portable.PublishedHistory(); err != nil {
		return err
	}
	assets, err := minka.ConsoleUI()
	if err != nil {
		return err
	}
	body, err := fs.ReadFile(assets, "pilot-42.html")
	if err != nil || len(body) == 0 || !bytes.Contains(body, []byte("connect-src 'none'")) {
		return fmt.Errorf("build the offline viewer in frontend with npm run build:pilot: %w", domain.ErrWait)
	}
	if err = createEvidenceFile(path, body); err != nil {
		return err
	}
	return printJSON(map[string]any{"sha256": domain.Hash(body), "ticket": "PILOT-42", "execution_authorized": false, "surface": "offline_history"})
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
