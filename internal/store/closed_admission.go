package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"

	"github.com/obahamondev/Minka/internal/domain"
)

// ClosedAdmission is the original delivery, before any attempt. It has no
// handle to the database, no lease and no capability to start work.
type ClosedAdmission struct {
	Delivery, Run, Pin, Evidence string
	Created, Deadline            int64
}

// InspectAdmission is for the stopped control plane under its exclusive
// directory lock. Opening the normal Store here would initialize or migrate
// the ledger. Never recover a WAL or follow a link to obtain a review.
func InspectAdmission(ctx context.Context, dir string, id string, item domain.Item, profile Profile, graph, revision string, rev, now int64) (ClosedAdmission, error) {
	var none ClosedAdmission
	if !domain.Digest(revision) || rev < 1 || profile.Version != "console-v1" || profile.Target != "inbox" || profile.Build != "disabled" || profile.Scenario != "intake" ||
		item.Disposition() != "ready" || len(item.BlockedBy) != 0 {
		return none, domain.ErrDenied
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir || !filepath.IsAbs(dir) {
		return none, domain.ErrDenied
	}
	file := filepath.Join(dir, "state.sqlite")
	for _, name := range []string{file + "-wal", file + "-shm", file + "-journal", filepath.Join(dir, "COMPLETE")} {
		if _, err := os.Lstat(name); !os.IsNotExist(err) {
			return none, domain.ErrBusy
		}
	}
	f, err := safeFile(file)
	if err != nil {
		return none, domain.ErrDenied
	}
	defer f.Close()
	u := url.URL{Scheme: "file", Path: file, RawQuery: "mode=ro&immutable=1&_query_only=1"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return none, domain.ErrDenied
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var version, bad int
	var integrity string
	if db.QueryRowContext(ctx, "SELECT max(version) FROM schema_version").Scan(&version) != nil || version != 5 ||
		db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity) != nil || integrity != "ok" ||
		db.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&bad) != nil || bad != 0 {
		return none, domain.ErrCorrupt
	}
	obs, err := (&DB{db: db}).Observe(ctx, id, item, profile, graph)
	if err != nil {
		return none, err
	}
	r := obs.Run
	if r.Workflow.Mode != "preview" || r.Created < 1 || r.Created > now || r.Deadline <= now ||
		r.Deadline != r.Created+int64(r.Workflow.Defaults.Budget.Seconds) || r.Version != 1 || r.Epoch != 0 || len(obs.Attempts) != 0 || len(obs.Events) != 1 {
		return none, domain.ErrStale
	}
	// The ledger is not a second queue. Require the exact unscheduled
	// snapshot created by Admit, one inbox delivery and its first audit row.
	initial := Run{ID: id, Pin: r.Pin, Item: item, Workflow: r.Workflow, Profile: profile, Records: map[string]Record{}, Created: r.Created, Deadline: r.Deadline, State: "queued", Version: 1}
	snapshot, err := json.Marshal(initial)
	ev := obs.Events[0]
	if err != nil || ev != (Event{Seq: ev.Seq, Version: 1, Time: r.Created, Node: "intake", Event: "received", State: "queued"}) ||
		int64(obs.Budget.Revisions) != rev || obs.Budget != (TicketBudget{Ticket: item.Ref.Key(), Revisions: obs.Budget.Revisions}) {
		return none, domain.ErrDenied
	}
	delivery := domain.Key("admission.v1", revision)
	// Correlate both directions. Reject a stale head, orphaned receipt,
	// duplicate delivery, revoked policy or a second active revision.
	var ok bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM work_items w JOIN runs r ON r.id=w.current_run AND r.item_id=w.item_id
 JOIN tracker_bindings b ON b.binding=w.binding
 JOIN event_inbox i ON i.run_id=r.id AND i.payload_hash=w.payload_hash
 JOIN outbox o ON o.seq=? AND o.op_key=? AND o.target='audit' AND o.state='pending' AND o.receipt=''
 WHERE w.item_id=? AND w.binding=? AND w.native=? AND w.project=? AND w.revision=? AND w.updated_ns=? AND w.payload_hash=?
 AND b.policy_hash=? AND r.id=? AND r.state='queued' AND r.version=1 AND r.created=? AND r.snapshot=?
 AND i.source=? AND i.delivery=? AND i.received=r.created
 AND (SELECT count(*) FROM event_inbox WHERE run_id=r.id)=1
 AND NOT EXISTS(SELECT 1 FROM revocations WHERE policy_hash=b.policy_hash)
 AND NOT EXISTS(SELECT 1 FROM runs x WHERE x.item_id=w.item_id AND x.id!=r.id AND x.state!='superseded')
 AND NOT EXISTS(SELECT 1 FROM runs x WHERE x.item_id=w.item_id AND (
   EXISTS(SELECT 1 FROM slots WHERE run_id=x.id)
   OR EXISTS(SELECT 1 FROM grants WHERE run_id=x.id)
   OR EXISTS(SELECT 1 FROM attempts WHERE run_id=x.id)
   OR EXISTS(SELECT 1 FROM operations WHERE run_id=x.id))))`,
		ev.Seq, domain.Key(id, ev.Version), item.Ref.Key(), item.Binding, item.Native, item.Project, item.Revision, item.Updated.UnixNano(), domain.Key(item),
		profile.Policy, id, r.Created, string(snapshot), "tracker:"+item.Binding, delivery).Scan(&ok)
	if err == nil && !ok {
		// A missing/uncertain effect acknowledgement is a reconciliation
		// case. Never try an effect or acknowledge a notice while inspecting.
		var uncertain bool
		if db.QueryRowContext(ctx, `SELECT
          EXISTS(SELECT 1 FROM outbox o JOIN state_events e USING(seq) WHERE e.run_id=? AND o.state='unknown')
          OR EXISTS(SELECT 1 FROM operations WHERE run_id=? AND state!='confirmed')`, id, id).Scan(&uncertain) == nil && uncertain {
			return none, domain.ErrUnknown
		}
	}
	here, statErr := os.Lstat(file)
	opened, fdErr := f.Stat()
	if err != nil || !ok || statErr != nil || fdErr != nil || !os.SameFile(here, opened) {
		return none, domain.ErrStale
	}
	return ClosedAdmission{delivery, id, r.Pin, domain.Key("console.admission.v1", delivery, initial, ev, obs.Budget), r.Created, r.Deadline}, nil
}
