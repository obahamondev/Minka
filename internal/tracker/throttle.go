package tracker

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

func linearThrottle(raw []byte) bool {
	var v struct {
		Errors []struct{ Extensions struct{ Code string } }
	}
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	for _, e := range v.Errors {
		if e.Extensions.Code == "RATELIMITED" {
			return true
		}
	}
	return false
}

// Persist the latest applicable deadline. In particular an HTTP-date and a
// reset header must never be shortened to the polling lease duration.
func (c Client) retryAfter(headers http.Header) RetryAfter {
	now := c.now()
	var seconds int64
	for _, raw := range headers.Values("Retry-After") {
		if n, e := strconv.ParseInt(raw, 10, 64); e == nil || n > 0 {
			seconds = max(seconds, n)
		} else if until, e := http.ParseTime(raw); e == nil {
			seconds = max(seconds, until.Unix()-now.Unix())
		}
	}
	if reset, e := strconv.ParseInt(headers.Get("X-RateLimit-Reset"), 10, 64); e == nil && reset > now.Unix() {
		seconds = max(seconds, reset-now.Unix())
	}
	if c.Binding.Provider == "linear" {
		for _, name := range []string{"X-RateLimit-Requests-Reset", "X-RateLimit-Complexity-Reset"} {
			if stamp, e := strconv.ParseInt(headers.Get(name), 10, 64); e == nil && stamp > now.UnixMilli() {
				seconds = max(seconds, (stamp-now.UnixMilli()-1)/1000+1)
			}
		}
	}
	if seconds <= 0 {
		seconds = 60
	}
	// Saturate before converting seconds to a duration, never wrap to zero.
	const capSeconds = int64((1<<63 - 1) / time.Second)
	return RetryAfter{time.Duration(min(capSeconds, max(int64(10), seconds))) * time.Second}
}
