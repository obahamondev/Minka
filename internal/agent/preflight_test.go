package agent

import (
	"encoding/json"
	"errors"
	"github.com/obahamondev/Minka/internal/domain"
	"net"
	"testing"
	"time"
)

func TestAccountPreflightNoTurn(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"included", nil}, {"api-key", domain.ErrDenied}, {"missing", domain.ErrDenied}, {"other-effort", domain.ErrDenied}, {"unknown-usage", ErrQuota}, {"no-usage", ErrQuota}, {"exhausted", ErrQuota}, {"spend-stop", ErrQuota},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := net.Pipe()
			defer b.Close()
			b.SetDeadline(time.Now().Add(2 * time.Second))
			done := make(chan error, 1)
			go func() {
				defer b.Close()
				dec, enc := json.NewDecoder(b), json.NewEncoder(b)
				for {
					var msg struct {
						ID     int
						Method string
						Params fields
					}
					if err := dec.Decode(&msg); err != nil {
						done <- nil
						return
					}
					var result fields
					switch msg.Method {
					case "initialize":
						result = fields{"userAgent": "synthetic"}
					case "initialized":
						continue
					case "account/read":
						if msg.Params["refreshToken"] != false {
							done <- ErrProtocol
							return
						}
						account := fields{"type": "chatgpt"}
						if tc.name == "api-key" {
							account["type"] = "apiKey"
						}
						if tc.name == "missing" {
							account = nil
						}
						result = fields{"requiresOpenaiAuth": true, "account": account}
					case "model/list":
						if msg.Params["modelProvider"] != "openai" || msg.Params["includeHidden"] != false {
							done <- ErrProtocol
							return
						}
						effort := "medium"
						if tc.name == "other-effort" {
							effort = "low"
						}
						result = fields{"data": []fields{{"model": "exact", "supportedReasoningEfforts": []fields{{"reasoningEffort": effort}}}}}
						if msg.Params["cursor"] == nil {
							result = fields{"data": []fields{}, "nextCursor": "page2"}
						}
					case "account/rateLimits/read":
						limit := fields{}
						result = fields{"rateLimits": limit, "ordinaryUsageAllowed": true}
						switch tc.name {
						case "unknown-usage":
							delete(result, "ordinaryUsageAllowed")
						case "no-usage":
							result["ordinaryUsageAllowed"] = false
						case "exhausted":
							limit["secondary"] = fields{"usedPercent": 100}
						case "spend-stop":
							limit["spendControlReached"] = true
						}
					default:
						done <- domain.ErrDenied
						return
					}
					if e := enc.Encode(fields{"id": msg.ID, "result": result}); e != nil {
						done <- e
						return
					}
				}
			}()
			report, e := ProbeAppServer(t.Context(), a, "exact", "medium")
			if err := <-done; err != nil {
				t.Fatal("unexpected request", err)
			}
			if !errors.Is(e, tc.want) || !report.Initialized || report.IncludedUsage != (tc.want == nil) {
				t.Fatal(report, e)
			}
		})
	}
}
