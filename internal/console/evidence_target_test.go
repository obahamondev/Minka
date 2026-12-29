package console

import (
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/portable"
)

func TestEvidenceTargetBoundToCurrentOwnerAndPolicy(t *testing.T) {
	a := setup(t)
	u := a.person("builder", true)
	other := a.person("reviewer", false)
	w, p, base := u.project()
	cfg, _, _ := example(t)
	cfg.Repository = portable.Repository
	policy := u.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})["plan"].(map[string]any)["digest"].(string)
	read := func(c client) *EvidenceTarget {
		raw := c.call(200, api+"/onboarding", nil)["evidence_target"]
		if raw == nil {
			return nil
		}
		data, e := json.Marshal(raw)
		var d EvidenceTarget
		if e != nil || domain.Strict(data, &d) != nil {
			t.Fatal("invalid target")
		}
		return &d
	}
	got := read(u)
	if got == nil {
		t.Fatal("missing owner handoff")
	}
	want := PilotTarget{Workspace: w, Project: p, Owner: u.id, Policy: policy}
	if target, e := got.Target(); e != nil || target != want || got.Digest != want.Pin() {
		t.Fatal("wrong target")
	}
	u.grant(w, p, "admin", 0, other)
	other.call(200, base+"/select", object{})
	if read(other) != nil {
		t.Fatal("admin received owner target")
	}
	cfg.MaxTokens--
	body, _ := u.draftPolicy(base, 1, cfg)
	u.call(200, base+"/configure", body)
	next := read(u)
	if next == nil || next.Digest == got.Digest || next.Policy == got.Policy {
		t.Fatal("old handoff survived new policy")
	}
	if e := a.s.write(t.Context(), func(tx *sql.Tx) error {
		fresh, err := next.Target()
		if err != nil {
			return err
		}
		if _, _, err = fresh.authorize(a.Server, tx); err != nil {
			return err
		}
		if _, _, err := want.authorize(a.Server, tx); !errors.Is(err, domain.ErrStale) {
			return errors.New("old target authorized")
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	name := u.call(200, api+"/workspaces/"+w+"/projects", object{"name": "Other"})["project"].(string)
	cfg.Repository = "example/catalog"
	u.call(200, api+"/workspaces/"+w+"/projects/"+name+"/configure", object{"config": cfg, "expected_version": 0})
	if read(u) != nil {
		t.Fatal("target escaped its repository")
	}
}
