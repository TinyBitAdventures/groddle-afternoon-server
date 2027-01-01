package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestCreditsAsyncJournalWriterCompactsAndDrainsOnClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "credits-async.jsonl")
	o := journalledOutbox(t, &fakeCreditSite{answer: allDone}, path)
	o.startJournalWriter()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		batch := make([]creditEvent, 0, 25)
		for i := 0; i < creditCompactAt+150; i++ {
			ev := creditEvent{
				ID:   fmt.Sprintf("cr-q-async-%d", i),
				User: 7,
				Why:  "quoin",
				Got:  tradeGoods{Currants: 1, Items: []tradeItem{}},
			}
			batch = append(batch, ev)
			if len(batch) == 25 {
				o.addBatch(batch)
				batch = batch[:0]
			}
		}
		o.addBatch(batch)
	}()
	for i := 0; i < 40; i++ {
		_, _ = o.flushOnce()
	}
	wg.Wait()
	for o.pending() > 0 {
		if _, err := o.flushOnce(); err != nil {
			t.Fatal(err)
		}
	}
	// Queue two more credits while the site is unreachable, then close the writer and verify durability.
	o.site = &fakeCreditSite{answer: down}
	o.add(event(1))
	o.add(event(2))
	o.closeJournal()

	reopened := journalledOutbox(t, &fakeCreditSite{answer: down}, path)
	if reopened.pending() != 2 || reopened.queue[0].ID != event(1).ID || reopened.queue[1].ID != event(2).ID {
		t.Fatalf("reopened async journal had %d pending: %+v", reopened.pending(), reopened.queue)
	}
}

func TestNewUrTableDebouncedSaveFlushesOnShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new-ur-table.json")
	wasDebounce := stateSaveDebounce
	stateSaveDebounce = 500 * time.Millisecond
	t.Cleanup(func() { stateSaveDebounce = wasDebounce })

	r := newUrTableRig(t, urTableNoon, path)
	ada := joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	r.act(ada, "lay", "waffles")
	r.act(ada, "eat", "waffles")

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected debounced save not to write before timer/shutdown, got err=%v", err)
	}

	r.hub.Shutdown()
	flushStateWrites(path)

	r2 := newUrTableRig(t, urTableNoon, path)
	if len(r2.mod.s.Rows) != 1 || r2.mod.s.Rows[0].C != "waffles" || r2.mod.s.Rows[0].B != newUrTableBites-1 {
		t.Fatalf("reopened debounced table = %+v", r2.mod.s.Rows)
	}
}

func TestRaceLogAsyncWriterDrainsOnShutdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "races-async.jsonl")
	saved := raceLogFileForTest
	raceLogFileForTest = path
	t.Cleanup(func() { raceLogFileForTest = saved })

	now := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	savedMods := modules
	modules = []moduleFactory{newRaceLog}
	h := NewHub(func() time.Time { return now })
	modules = savedMods

	l := h.provided["races.log"].(*raceLog)
	l.startWriter()

	h.mu.Lock()
	noteRaceLocked(h, "race", "canyon_run", "won")
	noteRaceLocked(h, "race", "canyon_run", "won")
	noteRaceLocked(h, "cubimal", "cubimal", "won")
	h.mu.Unlock()
	h.Shutdown()

	savedMods2 := modules
	modules = []moduleFactory{newRaceLog}
	h2 := NewHub(func() time.Time { return now })
	modules = savedMods2
	l2 := h2.provided["races.log"].(*raceLog)
	if l2.sums[raceLogKey{"2026-12-31", "race", "canyon_run", "won"}] != 2 ||
		l2.sums[raceLogKey{"2026-12-31", "cubimal", "cubimal", "won"}] != 1 {
		t.Fatalf("async race log reopened as %+v", l2.sums)
	}
}

func TestChannelHistorySaveIfDirtySkipsCleanStateAndTracksReactions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "channels-dirty.json")
	r := newChanHistRig(t, path, time.Unix(1_700_000_000, 0))
	ada := r.connect(7, "Ada")
	r.watch(ada, nil, "global", "")
	r.joinHistory(ada, "global")

	if r.m.histDirty {
		t.Fatal("fresh channel history should not start dirty")
	}
	if !r.m.saveHistoryIfDirty() {
		t.Fatal("saveHistoryIfDirty failed on clean state")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("clean saveHistoryIfDirty unexpectedly wrote file: err=%v", err)
	}

	lid := r.say(ada, "global", "happy new ur")
	if !r.m.histDirty {
		t.Fatal("channel_say did not mark history dirty")
	}
	if !r.m.saveHistoryIfDirty() || r.m.histDirty {
		t.Fatal("saveHistoryIfDirty did not flush and clear dirty flag")
	}

	r.send(ada, map[string]any{"t": "react", "line": lid, "e": "heart", "on": true})
	if !r.m.histDirty {
		t.Fatal("channel reaction did not mark history dirty")
	}
	if !r.m.saveHistoryIfDirty() || r.m.histDirty {
		t.Fatal("saveHistoryIfDirty did not flush reaction and clear dirty flag")
	}
}

func TestNewUrPopPreMarshaledBroadcastAndMovedTimestamp(t *testing.T) {
	now := time.Unix(1_800_000_000, 500_000_000)
	h := NewHub(func() time.Time { return now })
	ada := joinAt(h, 1, "Ada", urTableStreet, 100, 0)
	near := joinAt(h, 2, "Near", urTableStreet, 120, 0)
	far := joinAt(h, 3, "Far", urTableStreet, 2000, 0)
	frames(ada)
	frames(near)
	frames(far)

	send(h, ada, map[string]any{"t": "move", "x": 110, "y": 0, "dir": 1, "anim": "walk"})
	moved := lastOf(t, near, "moved")
	if ts, ok := moved["ts"].(float64); !ok || int64(ts) != now.UnixMilli() {
		t.Fatalf("moved ts = %v, want %d", moved["ts"], now.UnixMilli())
	}
	frames(far)

	send(h, ada, map[string]any{"t": "new_ur_pop", "c": "shiny"})
	popNear := lastOf(t, near, "new_ur_popped")
	popFar := lastOf(t, far, "new_ur_popped")
	if popNear["near"] != true || popFar["near"] != false || popNear["c"] != "shiny" || popFar["c"] != "shiny" {
		t.Fatalf("pop broadcast mismatch: near=%v far=%v", popNear, popFar)
	}
}
