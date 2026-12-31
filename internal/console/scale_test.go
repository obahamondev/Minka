package console

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/obahamondev/Minka/internal/domain"
)

// Opt-in scale acceptance. Build synthetic load only in a new, test-owned
// directory. Neither the CLI nor the HTTP service has a seeding operation.
var scaleMode = flag.String("minka-scale", "", "measure a disposable project (api or browser)")

func TestConsoleScale(t *testing.T) {
	if *scaleMode == "" {
		t.Skip("explicit scale acceptance only")
	}
	if *scaleMode != "api" && *scaleMode != "browser" {
		t.Fatal("unknown mode")
	}
	const count, total = 1000, 20000
	a := setup(t)
	owner := a.person("load-owner", true)
	password := []byte(rand.Text())
	defer clear(password)
	member, e := a.s.CreateUser(t.Context(), "load-member", password, false)
	if e != nil {
		t.Fatal(e)
	}
	w, p, base := owner.project()
	cfg, d, _ := example(t)
	owner.call(200, base+"/configure", object{"config": cfg, "expected_version": 0})
	owner.grant(w, p, "editor", 0, client{installation: a, name: member.Name, id: member.ID})
	ids := make([]string, 0, count)
	marshal := func(v object) []byte {
		b, e := json.Marshal(v)
		if e != nil {
			panic(e)
		}
		return b
	}
	// Use real preview/confirmation handlers and the engine's admission
	// reconciler. Only the test input volume is generated.
	e = a.s.write(t.Context(), func(tx *sql.Tx) error {
		q := &request{c: a.Server, tx: tx, w: w, p: p, now: a.s.now().Unix()}
		q.who.User = member
		if e := q.authorize("editor"); e != nil {
			return e
		}
		if e := q.choose(); e != nil {
			return e
		}
		for i := range count {
			q.t = ""
			d.Title = fmt.Sprintf("Synthetic intake %04d", i+1)
			q.input = marshal(object{"expected_version": 1, "draft": d})
			view, e := preview(q)
			if e != nil {
				return e
			}
			q.input = marshal(object{"digest": view.(object)["digest"]})
			admitted, e := confirm(q)
			if e != nil {
				return e
			}
			ids = append(ids, admitted.(object)["ticket"].(string))
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	for range 4 {
		n, e := a.Server.reconcile(t.Context(), count/4, w, p)
		if e != nil || n != count/4 {
			t.Fatal("incomplete synthetic admission", n, e)
		}
	}
	e = a.s.write(t.Context(), func(tx *sql.Tx) error {
		q := &request{c: a.Server, tx: tx, w: w, p: p, now: a.s.now().Unix()}
		q.who.User = member
		var start, rows, queued int
		if err := tx.QueryRow("SELECT sequence FROM projects WHERE workspace=? AND id=?", w, p).Scan(&start); err != nil {
			return err
		}
		if start > total || start < 2*count {
			return errors.New("unexpected project cursor")
		}
		// Label load-only events explicitly. They convey no action, progress,
		// model usage, approval, artifact or release.
		for i := start; i < total; i++ {
			q.t = ids[i%count]
			if e := q.emit(1, "synthetic_load", "intake", "recorded", domain.Key("scale", i)); e != nil {
				return e
			}
		}
		if err := tx.QueryRow("SELECT count(*) FROM events WHERE workspace=? AND project=?", w, p).Scan(&rows); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT count(distinct run_id) FROM admissions WHERE workspace=? AND project=? AND status='queued'", w, p).Scan(&queued); err != nil {
			return err
		}
		if rows != total || queued != count {
			return errors.New("load shape mismatch")
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if *scaleMode == "api" {
		start := time.Now()
		page := owner.call(200, base+"/snapshot", nil)
		seen := len(page["tickets"].([]any))
		for pages := 1; page["next_after"] != nil && pages < 20; pages++ {
			page = owner.call(200, base+"/snapshot?at="+url.QueryEscape(page["cursor"].(string))+"&after="+url.QueryEscape(page["next_after"].(string)), nil)
			seen += len(page["tickets"].([]any))
		}
		if seen != count || page["sequence"] != float64(total) {
			t.Fatal("incomplete snapshot")
		}
		overview := time.Since(start)
		start = time.Now()
		item := owner.call(200, base+"/tickets/"+ids[0], nil)
		if item["run_state"] != "queued" {
			t.Fatal("unexpected ticket")
		}
		t.Logf("API only, %d tickets, %d events, snapshot %s, inspector %s", seen, total, overview, time.Since(start))
		return
	}
	if e = a.s.Close(); e != nil {
		t.Fatal(e)
	}
	frontend, e := filepath.Abs("../../frontend")
	if e != nil {
		t.Fatal(e)
	}
	chrome, e := exec.LookPath("google-chrome")
	if e != nil {
		t.Fatal("hosted Chrome is required")
	}
	cmd := exec.CommandContext(t.Context(), "node", "scripts/scale.mjs")
	cmd.Dir = frontend
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Dir(a.root), "LANG=C", "CHROMIUM_BIN=" + chrome}
	// Keep the one-time account and its private directory off argv and logs.
	in := marshal(object{"root": a.root, "password": string(password), "tickets": count, "events": total})
	defer clear(in)
	cmd.Stdin = bytes.NewReader(in)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal("scale acceptance", err)
	}
}
