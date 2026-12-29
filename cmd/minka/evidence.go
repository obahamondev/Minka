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
	"runtime/debug"

	"github.com/obahamondev/Minka"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func evidence(ctx context.Context, args []string, in io.Reader) error {
	f := flag.NewFlagSet("evidence", flag.ContinueOnError)
	viewer := f.String("out", "", "save the bundled offline PILOT-42 viewer (new .html file)")
	checkViewer := f.Bool("verify-viewer-stdin", false, "compare stdin with this build's offline viewer, without opening it")
	receipt := f.Bool("receipt-stdin", false, "verify the exact historical PILOT-42 receipt on stdin")
	online := f.Bool("check-actions", false, "also recheck the public GitHub run, jobs, candidate and trusted inputs")
	archive := f.String("review-out", "", "create the verified review zip (new file)")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 0 || !*receipt && (*online || *archive != "") {
		return domain.ErrInvalid
	}
	if *viewer != "" || *checkViewer {
		if *receipt || (*checkViewer && *viewer != "") {
			return domain.ErrInvalid
		}
		return offlineViewer(*viewer, in)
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

type viewerIndex struct {
	Schema  string `json:"schema"`
	Commit  string `json:"viewer_commit"`
	SHA256  string `json:"sha256"`
	History string `json:"history_sha256"`
}

// The trusted anchor is the locally reviewed executable. Never parse, open
// links from or execute a supplied HTML file. This comparison cannot grant
// approval or authenticate the producer of a different binary.
func offlineViewer(path string, in io.Reader) error {
	if path != "" && filepath.Ext(path) != ".html" {
		return domain.ErrInvalid
	}
	if _, err := portable.PublishedHistory(); err != nil {
		return err
	}
	assets, err := minka.ConsoleUI()
	if err != nil {
		return err
	}
	var revision string
	var clean bool
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				revision = s.Value
			case "vcs.modified":
				clean = s.Value == "false"
			}
		}
	}
	body, index, err := readViewer(assets, revision, clean)
	if err != nil {
		return fmt.Errorf("rebuild the offline viewer in frontend with npm run build:pilot: %w", err)
	}
	operation := "export"
	if path == "" {
		operation = "verify"
		if err := matchViewer(in, body); err != nil {
			return err
		}
	} else if err = createEvidenceFile(path, body); err != nil {
		return err
	}
	return printJSON(map[string]any{
		"sha256": index.SHA256, "history_sha256": index.History, "viewer_commit": index.Commit,
		"ticket": "PILOT-42", "execution_authorized": false, "surface": "offline_history",
		"operation": operation,
	})
}

func readViewer(assets fs.FS, revision string, clean bool) ([]byte, viewerIndex, error) {
	var stamp viewerIndex
	raw, err := fs.ReadFile(assets, "pilot-42.index.json")
	if err != nil {
		return nil, stamp, domain.ErrWait
	}
	body, err := fs.ReadFile(assets, "pilot-42.html")
	if err != nil || len(body) == 0 || len(body) >= 800_000 ||
		domain.Strict(raw, &stamp) != nil || stamp.Schema != "minka.viewer.v1" ||
		stamp.History != portable.HistorySHA256 || stamp.SHA256 != domain.Hash(body) ||
		stamp.Commit != "" && !domain.SHA(stamp.Commit) ||
		revision != "" && (clean || stamp.Commit != "") && stamp.Commit != revision ||
		!bytes.Contains(body, []byte(`id="pilot" data-revision="`+stamp.Commit+`"`)) ||
		!bytes.Contains(body, []byte("connect-src 'none'")) {
		return nil, viewerIndex{}, domain.ErrCorrupt
	}
	return body, stamp, nil
}

func matchViewer(in io.Reader, want []byte) error {
	got, err := io.ReadAll(io.LimitReader(in, int64(len(want))+1))
	if err != nil || !bytes.Equal(got, want) {
		return fmt.Errorf("file does not match this build's offline viewer: %w", domain.ErrCorrupt)
	}
	return nil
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
