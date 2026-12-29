package agent

import (
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestAdapterCapabilities(t *testing.T) {
	c := Codex{}.Capabilities()
	b := domain.Budget{Turns: 1, Attempts: 1, Seconds: 120}
	if !c.Supports("codex", b) || c.Supports("other", b) {
		t.Fatal(c)
	}
	c.Usage = false
	n := int64(100)
	b.Tokens = &n
	if c.Supports("codex", b) {
		t.Fatal("unmetered budget")
	}
	c.Usage = true
	c.Interrupt = false
	if c.Supports("codex", b) {
		t.Fatal("uninterruptible provider")
	}
}
