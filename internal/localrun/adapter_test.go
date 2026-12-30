package localrun

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/tracker"
)

func TestDisconnectedProviderContracts(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, p := range catalogs {
		t.Run(p.Provider, func(t *testing.T) {
			ctx := t.Context()
			m := mockFeed{mapping: p, serial: 1, modified: now.UnixMilli(), base: testProfile.Base, ephemeral: nonce()}
			conn, item, delivery, err := m.observe(ctx, now, true)
			if err != nil || !domain.ID(delivery) || item.State != "ready" || item.Native != p.Native || conn.Resource != p.Resource || len(conn.Capabilities) == 0 {
				t.Fatal("mapping", err)
			}
			_, again, d, err := m.observe(ctx, now.Add(time.Second), true)
			if err != nil || domain.Key(again) != domain.Key(item) || d != delivery {
				t.Fatal("replayed event changed", err)
			}
			h, b, _ := m.envelope(ctx, now)
			if _, err = m.client(now).ParseEvent(ctx, h, append(b, ' ')); !errors.Is(err, tracker.Denied) {
				t.Fatal("modified event", err)
			}
			if _, err = m.Resolve(ctx, "test-"+p.Provider, "create"); !errors.Is(err, tracker.Denied) {
				t.Fatal("reader became publisher")
			}
			req, _ := http.NewRequest("POST", "https://api.linear.app/graphql", strings.NewReader(`{"query":"mutation {}"}`))
			req.Header.Set("Authorization", "synthetic")
			if _, err = m.RoundTrip(req); !errors.Is(err, tracker.Denied) {
				t.Fatal("write admitted", err)
			}
			m.serial++
			m.modified++
			m.closed = true
			_, closed, _, err := m.observe(ctx, now, true)
			if err != nil || closed.Disposition() != "canceled" || item.Revision == closed.Revision {
				t.Fatal("closed", err)
			}
			m.limited = true
			_, _, _, err = m.observe(ctx, now, false)
			var limited tracker.RetryAfter
			if !errors.As(err, &limited) || limited.Delay != 10*time.Second {
				t.Fatal("missing Retry-After", err)
			}
		})
	}
}
