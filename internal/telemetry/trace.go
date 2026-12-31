// Package telemetry serializes a sanitized OTLP/HTTP JSON trace. It emits
// no provider text, ticket contents, command arguments or credential values.
package telemetry

import (
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"io"
	"strconv"
	"time"
)

type obj = map[string]any

func attr(key, value string) obj { return obj{"key": key, "value": obj{"stringValue": value}} }
func number(key string, n int64) obj {
	return obj{"key": key, "value": obj{"intValue": strconv.FormatInt(n, 10)}}
}
func nano(s int64) string { return strconv.FormatInt(time.Unix(s, 0).UnixNano(), 10) }
func Write(w io.Writer, r *store.Run, events []store.Event) error {
	if !domain.Digest(r.ID) || len(events) == 0 || events[len(events)-1].Version != r.Version {
		return domain.ErrStale
	}
	attrs := []obj{attr("minka.run", r.ID), attr("minka.mode", r.Workflow.Mode), attr("minka.state", r.State), number("minka.turns", int64(r.Usage.Turns)), number("minka.rework", int64(r.Usage.Rework)), number("minka.cost.reserved_micros", r.Usage.ReservedMicros)}
	if r.Usage.SpentMicros > 0 {
		attrs = append(attrs, number("minka.cost.observed_micros", r.Usage.SpentMicros))
	}
	if !r.Usage.Unknown && r.Usage.Tokens != nil {
		attrs = append(attrs, number("minka.tokens", *r.Usage.Tokens))
	}
	traceID := r.ID[7:39]
	var entries []obj
	for _, ev := range events {
		entries = append(entries, obj{"timeUnixNano": nano(ev.Time), "name": ev.Event, "attributes": []obj{attr("minka.node", ev.Node), attr("minka.state", ev.State), number("minka.epoch", ev.Epoch), number("minka.version", ev.Version)}})
	}
	code := 0
	switch r.State {
	case "failed", "blocked", "incident", "reconcile":
		code = 2
	case "fixture_verified", "pilot_verified", "staging_verified", "prod_verified", "done":
		code = 1
	}
	span := obj{"traceId": traceID, "spanId": domain.Key(r.ID, "controller")[7:23], "name": "minka.ticket", "kind": 1, "startTimeUnixNano": nano(r.Created), "endTimeUnixNano": nano(events[len(events)-1].Time), "attributes": attrs, "events": entries, "status": obj{"code": code}}
	return json.NewEncoder(w).Encode(obj{"resourceSpans": []obj{{"resource": obj{"attributes": []obj{attr("service.name", "minka")}}, "scopeSpans": []obj{{"scope": obj{"name": "minka.controller"}, "spans": []obj{span}}}}}})
}
