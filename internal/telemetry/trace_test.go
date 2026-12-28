package telemetry

import (
	"bytes"
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/store"
	"testing"
)

func TestNoTicketTextOrUnknownTokens(t *testing.T) {
	r := &store.Run{ID: domain.Key("run"), Created: 12, Version: 1, State: "blocked", Item: domain.Item{Body: "private text"}, Usage: domain.Usage{Unknown: true}}
	var b bytes.Buffer
	if e := Write(&b, r, []store.Event{{Version: 1, Event: "blocked", Time: 14}}); e != nil {
		t.Fatal(e)
	}
	if !json.Valid(b.Bytes()) || bytes.Contains(b.Bytes(), []byte("private text")) || bytes.Contains(b.Bytes(), []byte("minka.tokens")) {
		t.Fatal("unsafe export")
	}
}
