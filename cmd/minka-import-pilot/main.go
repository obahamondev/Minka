// Command minka-import-pilot is the standalone form of minka import-pilot.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka/internal/pilotimport"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if e := pilotimport.Run(ctx, os.Args[1:], os.Stdout); e != nil && !errors.Is(e, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "minka-import-pilot:", e)
		os.Exit(1)
	}
}
