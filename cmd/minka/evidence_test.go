package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func TestEvidenceNeverOverwritesOrTrustsInput(t *testing.T) {
	out := filepath.Join(t.TempDir(), "review.zip")
	if err := createEvidenceFile(out, []byte("keep")); err != nil {
		t.Fatal(err)
	}
	if err := createEvidenceFile(out, []byte("replace")); err == nil {
		t.Fatal("overwrote evidence")
	}
	for _, args := range [][]string{{"-check-actions"}, {"-review-out", out}, {"-receipt-stdin", "-review-out", out}, {"-receipt-stdin", "unexpected"}, {"-verify-viewer-stdin", "-out", out}, {"-verify-viewer-stdin", "-receipt-stdin"}} {
		if err := evidence(t.Context(), args, strings.NewReader("{}")); err == nil {
			t.Fatal(args)
		}
	}
	data, err := os.ReadFile(out)
	s, statErr := os.Stat(out)
	if err != nil || statErr != nil || string(data) != "keep" || s.Mode().Perm()&0077 != 0 {
		t.Fatal("corrupted or shared output")
	}
}

func TestOfflineViewerIsBoundToSourceAndHistory(t *testing.T) {
	ref, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	files := func(commit, report string) fstest.MapFS {
		body := []byte(`<meta content="connect-src 'none'"><div id="pilot" data-revision="` + commit + `">review</div>`)
		raw, err := json.Marshal(viewerIndex{"minka.viewer.v1", commit, domain.Hash(body), report})
		if err != nil {
			t.Fatal(err)
		}
		return fstest.MapFS{"pilot-42.html": {Data: body}, "pilot-42.index.json": {Data: raw}}
	}
	valid := files(ref, portable.HistorySHA256)
	got, meta, err := readViewer(valid, ref, true)
	if err != nil || meta.Commit != ref || matchViewer(bytes.NewReader(got), got) != nil {
		t.Fatal("matching build rejected", err)
	}
	for name, raw := range map[string][]byte{
		"truncated": got[:len(got)-1], "altered": bytes.Replace(got, []byte("review"), []byte("change"), 1),
		"extra": append(bytes.Clone(got), 0),
	} {
		if !errors.Is(matchViewer(bytes.NewReader(raw), got), domain.ErrCorrupt) {
			t.Fatal(name)
		}
	}
	stream := strings.NewReader(strings.Repeat("x", len(got)+1000))
	if !errors.Is(matchViewer(stream, got), domain.ErrCorrupt) || stream.Len() != 999 {
		t.Fatal("unbounded read")
	}
	polluted := files(ref, portable.HistorySHA256)
	polluted["pilot-42.html"].Data[0] = '?'
	archive := files("", portable.HistorySHA256)
	for name, fs := range map[string]fstest.MapFS{
		"wrong revision": files(other, portable.HistorySHA256), "dirty viewer": archive,
		"wrong history": files(ref, domain.Hash([]byte("other"))), "stale asset": polluted,
	} {
		if _, _, err := readViewer(fs, ref, true); !errors.Is(err, domain.ErrCorrupt) {
			t.Fatal(name, err)
		}
	}
	if _, stamp, err := readViewer(archive, "", false); err != nil || stamp.Commit != "" {
		t.Fatal("source preview", err)
	}
	if _, _, err := readViewer(fstest.MapFS{}, ref, true); !errors.Is(err, domain.ErrWait) {
		t.Fatal("source-only build", err)
	}
}
