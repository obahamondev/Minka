package tracker

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestLastResetWinsAndUncertainWritesStayUncertain(t *testing.T) {
	c := github()
	now := time.Unix(120, 500000000)
	c.Now = func() time.Time { return now }
	h := http.Header{}
	h.Add("Retry-After", now.Add(2*time.Hour).UTC().Format(http.TimeFormat))
	h.Add("Retry-After", "45")
	h.Set("X-RateLimit-Reset", "8100")
	if d := c.retryAfter(h).Delay; d != 7980*time.Second {
		t.Fatal(d)
	}
	h.Set("Retry-After", "9999999999999999999999")
	if c.retryAfter(h).Delay < 365*24*time.Hour {
		t.Fatal("overflow shortened pause")
	}
	c.Transport = transport(func(r *http.Request) (*http.Response, error) {
		v := reply(503, "{}")
		v.Header.Set("Retry-After", "3601")
		return v, nil
	})
	c.Binding.AllowComments = true
	err := c.call(t.Context(), "POST", "/issues/5/comments", object{"body": "synthetic"}, &object{}, true)
	var rate RetryAfter
	if !errors.Is(err, domain.ErrUnknown) || !errors.As(err, &rate) || rate.Delay != 3601*time.Second {
		t.Fatal(err)
	}
}
