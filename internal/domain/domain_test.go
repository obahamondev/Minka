package domain

import (
	"errors"
	"testing"
	"time"
)

func TestStrictInputs(t *testing.T) {
	for _, raw := range []string{`{"ok":true,"OK":false}`, `{"ok":true}{}`, `{"unknown":1}`, `null`} {
		var x struct{ OK bool }
		if Strict([]byte(raw), &x) == nil {
			t.Fatalf("ambiguous JSON: %s", raw)
		}
	}
	i := Item{Ref: Ref{"scope", "42"}, Project: "demo", Revision: "v1", Updated: time.Now(), Body: "password=synthetic-value"}
	if !errors.Is(i.Validate(), ErrDenied) {
		t.Fatal("sensitive input")
	}
	i.Body = "safe"
	i.External = "bad\nheading"
	if i.Validate() == nil {
		t.Fatal("multiline external key")
	}
}
func TestUnknownUsage(t *testing.T) {
	max := int64(10)
	b := Budget{Turns: 2, Attempts: 1, Seconds: 10, Tokens: &max}
	var usage Usage
	usage.Settle(nil)
	if usage.Tokens != nil || !errors.Is(usage.Admit(b), ErrBudget) {
		t.Fatal("unknown token count treated as free")
	}
}
