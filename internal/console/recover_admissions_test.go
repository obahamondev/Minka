package console

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestCommittedAdmissionBacklog(t *testing.T) {
	a := setup(t)
	owner := a.person("owner", true)
	w, p, base := owner.project()
	cfg, d, _ := example(t)
	owner.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})
	// Commit actual local previews and confirmations, without invoking the
	// HTTP handler's post-commit callback. An interruption leaves this shape.
	const total = 145
	err := a.s.write(t.Context(), func(tx *sql.Tx) error {
		q := &request{tx: tx, c: a.Server, w: w, p: p, now: a.s.now().Unix()}
		q.who.User.ID = owner.id
		if e := q.authorize("editor"); e != nil {
			return e
		}
		for i := range total {
			q.t = ""
			d.Title = fmt.Sprintf("Queued design %03d", i)
			var e error
			q.input, e = json.Marshal(object{"expected_version": 1, "draft": d})
			if e != nil {
				return e
			}
			pin, e := preview(q)
			if e != nil {
				return e
			}
			q.input, e = json.Marshal(object{"digest": pin.(object)["digest"]})
			if e != nil {
				return e
			}
			if _, e = confirm(q); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, e := a.finishAdmissions("", p); !errors.Is(e, domain.ErrInvalid) {
		t.Fatal("missing scope")
	}
	if n, e := a.finishAdmissions(w, "other"); e != nil || n != 0 {
		t.Fatal("cross-project admission")
	}
	wake, stop := a.watchProject(w, p)
	<-wake
	if n, e := a.finishAdmissions(w, p); n != 16 || !errors.Is(e, domain.ErrWait) {
		t.Fatal("missing backlog notice", n, e)
	}
	select {
	case <-wake:
	default:
		t.Fatal("missing committed event hint")
	}
	stop()
	if e := a.s.Close(); e != nil {
		t.Fatal(e)
	}
	a.open()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if n, e := a.RecoverAdmissions(canceled); n != 0 || !errors.Is(e, context.Canceled) {
		t.Fatal("ignored shutdown", n, e)
	}
	if n, e := a.RecoverAdmissions(t.Context()); e != nil || n != total-16 {
		t.Fatal("startup did not finish backlog", n, e)
	}
	if n, e := a.RecoverAdmissions(t.Context()); e != nil || n != 0 {
		t.Fatal("duplicate startup admission", n, e)
	}
	var n int
	if e := a.s.db.QueryRow("SELECT count(DISTINCT run_id) FROM admissions WHERE status='queued' AND workspace=? AND project=?", w, p).Scan(&n); e != nil || n != total {
		t.Fatal("unexpected runs", n, e)
	}
	if e := a.s.db.QueryRow("SELECT count(*) FROM events WHERE kind='engine_admitted' AND workspace=? AND project=?", w, p).Scan(&n); e != nil || n != total {
		t.Fatal("wrong admission event count", n, e)
	}
}
