package main

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"os"
	"path/filepath"
	"syscall"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
	"github.com/obahamondev/Minka/internal/telemetry"
)

var errObserve = errors.New("observation requires a clean build and a new file in a private operator directory")

func observeFile(path string) (*os.File, *telemetry.HTTPWindow, error) {
	sha := portable.ControllerRevision()
	if !domain.SHA(sha) || filepath.Clean(path) != path {
		return nil, nil, errObserve
	}
	parent := filepath.Dir(path)
	fi, e := os.Lstat(parent)
	if e != nil || !fi.IsDir() || fi.Mode().Perm() != 0700 || fi.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, nil, errObserve
	}
	dir, e := os.OpenRoot(parent)
	if e != nil {
		return nil, nil, errObserve
	}
	defer dir.Close()
	current, e := dir.Stat(".")
	if e != nil || !os.SameFile(fi, current) {
		return nil, nil, errObserve
	}
	f, e := dir.OpenFile(filepath.Base(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return nil, nil, errObserve
	}
	window, e := telemetry.Observe(f, sha)
	if e != nil {
		f.Close()
		return nil, nil, errObserve
	}
	return f, window, nil
}

func serviceReport(args []string, in io.Reader, out io.Writer) error {
	f := flag.NewFlagSet("service-report", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	commit := f.String("commit", "", "expected clean server revision")
	pin := f.String("digest", "", "expected SHA-256 of the sealed window")
	otlp := f.Bool("otlp", false, "export local OTLP/HTTP JSON lines instead of a summary")
	minOK := f.Int("min-success", 0, "minimum successful API responses")
	p95 := f.Int("p95-ms", 0, "maximum p95 API latency, in milliseconds")
	rate := f.Int("error-bps", -1, "maximum service error rate, in basis points")
	if e := f.Parse(args); e != nil {
		return domain.ErrInvalid
	}
	if f.NArg() != 0 {
		return domain.ErrInvalid
	}
	var obj *telemetry.Objectives
	f.Visit(func(opt *flag.Flag) {
		switch opt.Name {
		case "min-success", "p95-ms", "error-bps":
			obj = &telemetry.Objectives{MinResponses: *minOK, P95Millis: *p95, ErrorsBPS: *rate}
		}
	})
	if *otlp && obj != nil {
		return domain.ErrInvalid
	}
	w, e := telemetry.ReadHTTP(in, *commit, *pin)
	if e != nil {
		return e
	}
	if *otlp {
		return w.WriteOTLP(out)
	}
	report, e := w.Report(obj)
	if e != nil {
		return e
	}
	if e = json.NewEncoder(out).Encode(report); e != nil {
		return e
	}
	if report.State == "breach" || report.State == "insufficient" {
		return errors.New("local sample did not satisfy supplied objectives")
	}
	return nil
}
