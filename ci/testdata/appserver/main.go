// Command probe is built only for the isolated CI container. There is no
// credential binding or model request in this integration check.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
)

type handshake struct {
	io.Reader
	send io.WriteCloser
	sent atomic.Int32
}

func (h *handshake) Close() error { return h.send.Close() }
func (h *handshake) Write(data []byte) (int, error) {
	var call struct {
		Method string
		Params map[string]any
		ID     int
	}
	if json.Unmarshal(data, &call) != nil {
		return 0, domain.ErrDenied
	}
	switch h.sent.Add(1) {
	case 1:
		if call.Method != "initialize" || call.ID != 1 || len(call.Params) != 1 || call.Params["clientInfo"] == nil {
			return 0, domain.ErrDenied
		}
	case 2:
		if call.Method != "initialized" || len(call.Params) != 0 {
			return 0, domain.ErrDenied
		}
	case 3:
		if call.Method != "account/read" || call.ID != 10 || len(call.Params) != 1 || call.Params["refreshToken"] != false {
			return 0, domain.ErrDenied
		}
	default:
		return 0, domain.ErrDenied
	}
	return h.send.Write(data)
}
func verify() error {
	if os.Geteuid() != 65532 {
		return domain.ErrDenied
	}
	for _, dir := range []string{"/tmp/home", "/tmp/codex", "/tmp/work"} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	proc := exec.CommandContext(ctx, "/codex-app-server", "--listen", "stdio://")
	proc.Dir = "/tmp/work"
	proc.Env = []string{"HOME=/tmp/home", "CODEX_HOME=/tmp/codex", "PATH=/usr/bin:/bin", "RUST_LOG=off"}
	proc.Stderr = io.Discard
	proc.WaitDelay = 2 * time.Second
	out, e := proc.StdoutPipe()
	if e != nil {
		return e
	}
	in, e := proc.StdinPipe()
	if e != nil {
		return e
	}
	if e = proc.Start(); e != nil {
		return e
	}
	h := &handshake{Reader: out, send: in}
	result, err := agent.ProbeAppServer(ctx, h, "offline-probe", "low")
	cancel()
	_ = proc.Wait()
	fmt.Printf("Minka handshake initialized=%t signed_out=%t messages=%d model_authorized=%t\n", result.Initialized, result.SignedOut, h.sent.Load(), result.IncludedUsage)
	if !errors.Is(err, domain.ErrDenied) || !result.Initialized || !result.SignedOut || result.ChatGPT || result.ModelAndEffort || result.IncludedUsage || h.sent.Load() != 3 {
		return domain.ErrDenied
	}
	return nil
}
func main() {
	if e := verify(); e != nil {
		fmt.Fprintln(os.Stderr, "offline handshake failed", e)
		os.Exit(1)
	}
}
