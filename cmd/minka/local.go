package main

import (
	"context"
	"flag"
	"os"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/localrun"
)

func localCommand(ctx context.Context, args []string) error {
	f := flag.NewFlagSet("local", flag.ContinueOnError)
	state := f.String("state", "", "dedicated private local directory")
	file := f.String("handoff", "", "new protected one-use browser file instead of the Mac window")
	smoke := f.Bool("presentation-check", false, "exercise synthetic sessions in an empty private test directory")
	inspect := f.Bool("inspect", false, "inspect archived public CI evidence without starting the app")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *inspect && f.NArg() == 0 && *state == "" && *file == "" && !*smoke {
		return localrun.Inspect(os.Stdout)
	}
	if f.NArg() != 0 || *state == "" || *inspect {
		return domain.ErrInvalid
	}
	return localrun.Serve(ctx, *state, *file, *smoke, os.Stdout)
}
