//go:build linux

package supervisor

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/agent"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/worker"
)

type channelBackend struct{ probeOnly }

func (channelBackend) Authorize(_ context.Context, r Request) (Permit, error) {
	if r.Action != "preflight" {
		return Permit{}, domain.ErrDenied
	}
	return Permit{Deadline: time.Now().Add(10 * time.Second), ModelTransport: true, AccountAuthorized: true, WorkerIsolated: true, CheckerReady: true}, nil
}
func (channelBackend) Start(ctx context.Context, r Request) (io.ReadWriteCloser, error) {
	a, b := net.Pipe()
	go func() {
		defer b.Close()
		stop := context.AfterFunc(ctx, func() { b.Close() })
		defer stop()
		dec, enc := json.NewDecoder(b), json.NewEncoder(b)
		for {
			var m struct {
				ID     int
				Method string
			}
			if dec.Decode(&m) != nil {
				return
			}
			var result object
			switch m.Method {
			case "initialize":
				result = object{"userAgent": "synthetic"}
			case "initialized":
				continue
			case "account/read":
				result = object{"requiresOpenaiAuth": true, "account": object{"type": "chatgpt"}}
			case "model/list":
				result = object{"data": []object{{"model": r.Model, "supportedReasoningEfforts": []object{{"reasoningEffort": r.Effort}}}}}
			case "account/rateLimits/read":
				result = object{"ordinaryUsageAllowed": true, "rateLimits": object{}}
			default:
				return
			}
			if enc.Encode(object{"id": m.ID, "result": result}) != nil {
				return
			}
		}
	}()
	return a, nil
}
func TestBoundedAppChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p := example()
	s := Server{profile: p, backend: channelBackend{}, seen: map[string]int64{}, active: make(chan struct{}, 1)}
	a, b := net.Pipe()
	defer a.Close()
	done := make(chan struct{})
	go func() { s.handle(ctx, b); close(done) }()
	r := sample(p)
	r.Action = "preflight"
	raw, _ := json.Marshal(r)
	if e := json.NewEncoder(a).Encode(r); e != nil {
		t.Fatal(e)
	}
	var resp worker.Response
	line, e := bufio.NewReader(a).ReadBytes('\n')
	if e != nil || domain.Strict(line, &resp) != nil || resp.RequestDigest != domain.Hash(raw) || !resp.Authorized {
		t.Fatal(e)
	}
	v, e := agent.ProbeAppServer(ctx, a, p.Model, p.Effort)
	if e != nil || !v.IncludedUsage || !v.ModelAndEffort {
		t.Fatal(v, e)
	}
	select {
	case <-done:
		if len(s.active) != 0 {
			t.Fatal("capacity not released")
		}
	case <-ctx.Done():
		t.Fatal("process channel did not stop")
	}
}
