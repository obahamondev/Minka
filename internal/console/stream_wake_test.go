package console

import "testing"

func TestScopedStreamHints(t *testing.T) {
	a := setup(t)
	u := a.person("builder", true)
	w, p, base := u.project()
	current, stop := a.watchProject(w, p)
	sibling, done := a.watchProject(w, "different")
	other, closeOther := a.watchProject("other", p)
	defer done()
	defer closeOther()
	defer stop()
	check := func(ch <-chan struct{}, want bool) {
		t.Helper()
		select {
		case <-ch:
			if !want {
				t.Fatal("unexpected hint")
			}
		default:
			if want {
				t.Fatal("missing hint")
			}
		}
	}
	for _, ch := range []<-chan struct{}{current, sibling, other} {
		check(ch, true)
	}
	cfg, _, _ := example(t)
	invalid := cfg
	invalid.Base = "invalid"
	u.call(400, base+"/configure", object{"expected_version": 0, "config": invalid})
	check(current, false)
	u.call(200, base+"/configure", object{"expected_version": 0, "config": cfg})
	check(current, true)
	check(sibling, false)
	check(other, false)
	// A slow reader coalesces multiple changes. Only the durable event cursor
	// decides which individual events it may see.
	a.wakeProject(w, p)
	a.wakeProject(w, p)
	check(current, true)
	check(current, false)
	stop()
	a.wakeProject(w, "")
	check(sibling, true)
	check(current, false)
	check(other, false)
}
