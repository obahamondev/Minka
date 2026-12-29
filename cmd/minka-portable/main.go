// minka-portable is an opt-in macOS pilot. It cannot certify Linux readiness.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/obahamondev/Minka/internal/portable"
	"os"
	"os/signal"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "preflight" {
		fmt.Fprintln(os.Stderr, "usage: minka-portable preflight -model ID")
		os.Exit(2)
	}
	f := flag.NewFlagSet("preflight", flag.ExitOnError)
	var n portable.Native
	f.StringVar(&n.CLI, "codex", portable.DefaultCLI, "absolute path to the approved official Codex CLI")
	f.StringVar(&n.Pin, "codex-sha256", "", "required sha256: digest for a non-default executable")
	f.StringVar(&n.Profile, "profile", "", "optional canonical approved CODEX_HOME, interpreted only by Codex")
	model := f.String("model", "", "approved OpenAI model with low reasoning effort")
	f.Parse(os.Args[2:])
	if f.NArg() != 0 {
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	report, err := portable.Probe(ctx, n, *model)
	_ = json.NewEncoder(os.Stdout).Encode(report)
	if err != nil {
		fmt.Fprintln(os.Stderr, "portable preflight blocked:", err)
		os.Exit(1)
	}
}
