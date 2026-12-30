package localrun

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

func testRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "private")
}
func openTest(t *testing.T, root string) *journal {
	t.Helper()
	j, err := openJournal(root, testProfile.Operator, testProfile.Base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(j.close)
	return j
}
func newCommand(t *testing.T, p ProfileInfo, d Draft) Command {
	t.Helper()
	v, err := d.preview(p)
	if err != nil {
		t.Fatal(err)
	}
	return Command{Workspace: p.Workspace, Action: "create", Key: nonce(), Preview: v.Pin, Draft: &d}
}
func cmd(t Ticket, action string) Command {
	return Command{Workspace: t.Profile.Workspace, Ticket: t.ID, Action: action, Subject: t.subject(), Manifest: t.Doc.Manifest, Version: t.Version, Revision: t.Revision, Key: nonce()}
}
func TestLocalCommandRolesReplayAndRestart(t *testing.T) {
	root := testRoot(t)
	j := openTest(t, root)
	ctx := t.Context()
	at := time.Now().UnixMilli()
	check := func(actor string, a Command, when int64, want error) Ticket {
		t.Helper()
		_, ticket, err := j.execute(ctx, actor, a, when, false)
		if !errors.Is(err, want) {
			t.Fatalf("%s as %s got %v, want %v", a.Action, actor, err, want)
		}
		return ticket
	}
	initial := newCommand(t, j.profile, sample)
	check(reviewer, initial, at, domain.ErrDenied)
	other := openTest(t, testRoot(t))
	if _, _, err := other.execute(ctx, creator, initial, at, false); !errors.Is(err, domain.ErrDenied) {
		t.Fatal("cross-workspace accepted")
	}
	first := check(creator, initial, at, nil)
	if first.Stage != awaiting || first.Version != 3 || first.ID != "LAB-1" {
		t.Fatal(first.Stage)
	}
	if _, err := openJournal(root, testProfile.Operator, testProfile.Base); !errors.Is(err, domain.ErrBusy) {
		t.Fatal("second serving process", err)
	}
	approve := cmd(first, "approve")
	check(creator, approve, at, domain.ErrDenied)
	check(reviewer, approve, first.Expires, domain.ErrStale)
	for _, field := range []string{"manifest", "subject", "revision", "version", "workspace"} {
		a := approve
		want := domain.ErrStale
		switch field {
		case "subject":
			a.Subject = domain.Hash(nil)
		case "manifest":
			a.Manifest = domain.Hash(nil)
		case "revision":
			a.Revision++
		case "version":
			a.Version++
		case "workspace":
			a.Workspace = other.profile.Workspace
			want = domain.ErrDenied
		}
		check(reviewer, a, at, want)
	}
	refuse := cmd(first, "reject")
	refuse.Reason = "scope"
	refused := check(reviewer, refuse, at+1, nil)
	replacement := cmd(refused, "revise")
	edited := newCommand(t, j.profile, Draft{"Second request", "/health", "ready"})
	replacement.Preview = edited.Preview
	replacement.Draft = edited.Draft
	second := check(creator, replacement, at+2, nil)
	if second.Revision != 2 || second.Doc.Manifest == first.Doc.Manifest || second.Approval != nil {
		t.Fatal("revision inherited authority")
	}
	check(reviewer, approve, at+3, domain.ErrStale)
	j.close()
	j = openTest(t, root)
	if id, _, e := j.delivery(j.db, creator, initial.Key); e != nil || id != second.ID {
		t.Fatal("lost reply failed", e)
	}
	if _, _, e := j.delivery(j.db, reviewer, initial.Key); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal("cross-actor lookup", e)
	}
	res, _, err := j.execute(ctx, creator, initial, at+3, false)
	if err != nil || !res.Replay || res.ID != first.ID {
		t.Fatal("replay created work", err)
	}
	initial.Preview = domain.Hash(nil)
	check(creator, initial, at+3, domain.ErrConflict)
	a := cmd(second, "approve")
	var wg sync.WaitGroup
	var success, replay atomic.Int32
	for range 5 {
		wg.Go(func() {
			res, _, e := j.execute(ctx, reviewer, a, at+4, false)
			if e != nil {
				t.Error(e)
				return
			}
			if res.Replay {
				replay.Add(1)
			} else {
				success.Add(1)
			}
		})
	}
	wg.Wait()
	if success.Load() != 1 || replay.Load() != 4 {
		t.Fatal("incorrect delivery counts")
	}
	now, _, err := j.head(j.db, first.ID)
	if err != nil || now.Stage != developing || j.decision(j.db, now, now.Approval, awaiting) != nil {
		t.Fatal("approval binding", err)
	}
	copy := *now.Approval
	copy.Subject = first.subject()
	if j.decision(j.db, now, &copy, awaiting) == nil {
		t.Fatal("approval from old revision")
	}
	copy = *now.Approval
	copy.At++
	if !errors.Is(j.decision(j.db, now, &copy, awaiting), domain.ErrCorrupt) {
		t.Fatal("an invented timestamp inside the review window was accepted")
	}
	fiction := Decision{Actor: reviewer, At: refused.Updated, Expires: first.Expires, Subject: first.subject(), Version: first.Version}
	if !errors.Is(j.decision(j.db, refused, &fiction, awaiting), domain.ErrCorrupt) {
		t.Fatal("a rejection supplied an approval despite a matching version and subject")
	}
	check(creator, cmd(now, "cancel"), at+5, nil)
	if err = j.audit(); err != nil {
		t.Fatal(err)
	}
}
func TestPrivateStateAndEvidenceDamage(t *testing.T) {
	top := t.TempDir()
	path := filepath.Join(top, "state")
	if err := os.Symlink(top, path); err != nil {
		t.Fatal(err)
	}
	if _, e := openJournal(path, testProfile.Operator, testProfile.Base); !errors.Is(e, domain.ErrDenied) {
		t.Fatal("symlinked root", e)
	}
	j := openTest(t, testRoot(t))
	now := time.Now().UnixMilli()
	_, a, e := j.execute(t.Context(), creator, newCommand(t, j.profile, sample), now, false)
	if e != nil {
		t.Fatal(e)
	}
	if _, err := j.db.Exec("UPDATE events SET version=0"); err == nil {
		t.Fatal("mutable events")
	}
	if _, err := j.db.Exec("UPDATE objects SET content=x'01' WHERE digest=?", a.Doc.Archive); err != nil {
		t.Fatal(err)
	}
	if _, _, err := j.execute(t.Context(), reviewer, cmd(a, "approve"), now+1, false); !errors.Is(err, domain.ErrCorrupt) {
		t.Fatal("damaged design admitted", err)
	}
}
