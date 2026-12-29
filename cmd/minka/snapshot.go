package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/obahamondev/Minka/internal/console"
	"github.com/obahamondev/Minka/internal/domain"
)

func snapshotCommand(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return domain.ErrInvalid
	}
	f := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	state := f.String("state", "", "stopped private console")
	from := f.String("from", "", "private snapshot directory")
	digest := f.String("digest", "", "separately retained SHA-256")
	dest := f.String("out", "", "new private destination")
	if f.Parse(args[1:]) != nil || f.NArg() != 0 {
		return domain.ErrInvalid
	}
	var receipt console.SnapshotReceipt
	var err error
	switch args[0] {
	case "create":
		if *state == "" || *dest == "" || *from != "" || *digest != "" {
			return domain.ErrInvalid
		}
		receipt, err = console.Snapshot(ctx, *state, *dest)
	case "verify", "restore":
		if *state != "" || *from == "" || !domain.Digest(*digest) || (args[0] == "restore") != (*dest != "") {
			return domain.ErrInvalid
		}
		if args[0] == "verify" {
			receipt, err = console.VerifySnapshot(ctx, *from, *digest)
		} else {
			receipt, err = console.RestoreSnapshot(ctx, *from, *digest, *dest)
		}
	default:
		return domain.ErrInvalid
	}
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrBusy):
			return errors.New("stop the control plane and close all local ledgers before taking a snapshot")
		case errors.Is(err, domain.ErrConflict):
			return errors.New("choose a new destination")
		case errors.Is(err, domain.ErrDenied):
			return errors.New("require private canonical directories and independent snapshot digest")
		case errors.Is(err, domain.ErrStale):
			return errors.New("admissions and ledgers disagree, reconcile before retrying")
		default:
			return errors.New("console snapshot incomplete or invalid")
		}
	}
	return json.NewEncoder(out).Encode(receipt)
}
