package store

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestStageProjectionReadThrough(t *testing.T) {
	ctx := t.Context()
	db := database(t)
	id := admit(t, db)
	i, w, p := seed(t)
	bind := StageBinding{ID: id, Item: i, Workflow: w.Hash(), Profile: p}
	var cache StageCache
	read := func() Stage {
		m, err := db.ProjectStages(ctx, []StageBinding{bind}, &cache)
		if err != nil || len(m) != 1 {
			t.Fatal(err)
		}
		real, err := db.Load(ctx, id)
		if err != nil || real.Stage() != m[id] {
			t.Fatal("projection disagrees with ledger", err)
		}
		return m[id]
	}
	first := read()
	if first != read() || len(cache.entries) != 1 {
		t.Fatal("unexpected cache content")
	}
	for _, fn := range []func(*StageBinding){
		func(b *StageBinding) { b.Item.Title = "other" },
		func(b *StageBinding) { b.Profile.Policy = domain.Key("other") },
		func(b *StageBinding) { b.Item.Project = "other"; b.Profile.Project = "other" },
		func(b *StageBinding) { b.Workflow = domain.Key("other") },
		func(b *StageBinding) { b.ID = domain.Key("missing") },
	} {
		wrong := bind
		fn(&wrong)
		if rows, err := db.ProjectStages(ctx, []StageBinding{wrong}, &cache); err == nil || rows != nil {
			t.Fatal("underbound cache hit")
		}
	}
	for _, group := range [][]StageBinding{nil, {bind, bind}, make([]StageBinding, 101), {bind, {ID: domain.Key("missing"), Item: i, Workflow: w.Hash(), Profile: p}}} {
		if rows, err := db.ProjectStages(ctx, group, &cache); err == nil || rows != nil {
			t.Fatal("partial page")
		}
	}
	claim(t, db, id)
	second := read()
	if first.Version >= second.Version || first == second {
		t.Fatal("stale result after real claim")
	}
	// Tamper with stored bytes without changing the indexed version.
	if _, err := db.db.Exec("UPDATE runs SET snapshot=? WHERE id=?", `{"ID":"`+id+`"}`, id); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.ProjectStages(ctx, []StageBinding{bind}, &cache); err == nil || rows != nil {
		t.Fatal("same-version tampering hidden")
	}
}

func TestStageCacheConcurrentBound(t *testing.T) {
	var wg sync.WaitGroup
	var cache StageCache
	for j := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range 800 {
				k := stageKey{binding: fmt.Sprintf("%d:%d", j, n)}
				v := Stage{Node: strings.Repeat("a", 1+j), Version: int64(n + 1)}
				cache.remember(k, v)
				if got, ok := cache.find(k); ok && got != v {
					t.Error("wrong record")
					return
				}
			}
		}()
	}
	wg.Wait()
	if len(cache.entries) != stageCapacity || len(cache.ring) != stageCapacity {
		t.Fatal("cache exceeded limit")
	}
}
