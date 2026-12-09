package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const yeti = "limited_edition_imitation_grichmas_yeti"

// fakeAffords is the ledger's word on currants: each player's balance; down: no answer.
type fakeAffords struct {
	currants map[int64]int64
	down     bool
	asked    []int64
}

func (f *fakeAffords) affords(id int64, currants int64) (bool, bool) {
	f.asked = append(f.asked, currants)
	if f.down {
		return false, false
	}
	return f.currants[id] >= currants, true
}

type stockRig struct {
	t      *testing.T
	now    time.Time
	hub    *Hub
	m      *rareStock
	ledger *fakeAffords
	timers []*toyTimer
	hold   bool
	held   []func()
}

// newStockRig starts a hub with only the rare stock, kept in path ("" memory only).
func newStockRig(t *testing.T, path string) *stockRig {
	t.Helper()
	r := &stockRig{t: t, now: time.Unix(1_765_500_000, 0)}
	saved, savedPath := modules, rareStockFileForTest
	rareStockFileForTest = path
	modules = []moduleFactory{func(h *Hub) Module { r.m = newRareStock(h).(*rareStock); return r.m }}
	r.hub = NewHub(func() time.Time { return r.now })
	modules, rareStockFileForTest = saved, savedPath
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &toyTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	r.ledger = &fakeAffords{currants: map[int64]int64{}}
	r.m.ledger = r.ledger
	r.m.spawn = func(fn func()) {
		if r.hold {
			r.held = append(r.held, fn)
			return
		}
		fn()
	}
	return r
}

// settle fires the ledger's answers (h.After(0)).
func (r *stockRig) settle() {
	for {
		var next *toyTimer
		for _, ft := range r.timers {
			if !ft.stopped && !ft.at.After(r.now) {
				next = ft
				break
			}
		}
		if next == nil {
			return
		}
		next.stopped = true
		next.fn()
	}
}

func (r *stockRig) take(cl *Client, n int) map[string]any {
	r.t.Helper()
	frames(cl)
	send(r.hub, cl, map[string]any{"t": "rare_stock_take", "c": yeti, "n": n, "req": "r1"})
	r.settle()
	return lastOf(r.t, cl, "rare_stock_took")
}

func TestRareStockSellsTheYetiAndCountsTheWorldDown(t *testing.T) {
	r := newStockRig(t, "")
	ada := joinAt(r.hub, 1, "Ada", rareVendorStreet, 100, 100)
	r.ledger.currants[1] = 3_000_000
	send(r.hub, ada, map[string]any{"t": "rare_stock_sync"})
	stock := lastOf(t, ada, "rare_stock")["stock"].(map[string]any)[yeti].(map[string]any)
	if stock["left"] != float64(99) || stock["total"] != float64(99) {
		t.Fatalf("stock %v", stock)
	}
	got := r.take(ada, 1)
	if got["ok"] != true || got["n"] != float64(1) || got["left"] != float64(98) || got["req"] != "r1" {
		t.Fatalf("took %v", got)
	}
	// The best haggled price: 90% of 3,000,000 (the Haggler cards).
	if len(r.ledger.asked) != 1 || r.ledger.asked[0] != 2_700_000 {
		t.Fatalf("asked the ledger %v", r.ledger.asked)
	}
	// Without the price in the ledger: refused, and the unit is not counted.
	r.ledger.currants[1] = 2_699_999
	if got := r.take(ada, 1); got["ok"] != false || got["text"] != rareStockTextBroke || got["left"] != float64(98) {
		t.Fatalf("broke %v", got)
	}
	// No answer from the ledger: refused, nothing counted.
	r.ledger.down = true
	if got := r.take(ada, 1); got["ok"] != false || got["text"] != rareStockTextBank || r.m.left(yeti) != 98 {
		t.Fatalf("down %v", got)
	}
	// Not a counted class, or a zero count.
	frames(ada)
	send(r.hub, ada, map[string]any{"t": "rare_stock_take", "c": "antique_spigot", "n": 1})
	if got := lastOf(t, ada, "rare_stock_took"); got["ok"] != false || got["text"] != rareStockTextGone {
		t.Fatalf("spigot %v", got)
	}
	send(r.hub, ada, map[string]any{"t": "rare_stock_take", "c": yeti, "n": 0})
	if got := lastOf(t, ada, "rare_stock_took"); got["ok"] != false || got["text"] != rareStockTextZero {
		t.Fatalf("zero %v", got)
	}
}

func TestRareStockRefusesTheHundredthYeti(t *testing.T) {
	r := newStockRig(t, "")
	r.m.sold[yeti] = 98
	ada := joinAt(r.hub, 1, "Ada", rareVendorStreet, 100, 100)
	bo := joinAt(r.hub, 2, "Bo", rareVendorStreet, 200, 100)
	r.ledger.currants[1], r.ledger.currants[2] = 9_000_000, 9_000_000
	// Both ask for the 99th while the ledger is out: Ada's take holds it, so Bo is refused at once.
	r.hold = true
	frames(ada)
	frames(bo)
	send(r.hub, ada, map[string]any{"t": "rare_stock_take", "c": yeti, "n": 1, "req": "a"})
	send(r.hub, bo, map[string]any{"t": "rare_stock_take", "c": yeti, "n": 1, "req": "b"})
	if got := lastOf(t, bo, "rare_stock_took"); got["ok"] != false || got["text"] != rareStockTextGone || got["left"] != float64(0) {
		t.Fatalf("Bo got the 99th too: %v", got)
	}
	r.hold = false
	for _, fn := range r.held {
		fn()
	}
	r.settle()
	if got := lastOf(t, ada, "rare_stock_took"); got["ok"] != true || got["left"] != float64(0) {
		t.Fatalf("Ada %v", got)
	}
	if r.m.sold[yeti] != 99 {
		t.Fatalf("sold %d", r.m.sold[yeti])
	}
	// The 100th: refused, nothing asked of the ledger.
	asked := len(r.ledger.asked)
	if got := r.take(bo, 1); got["ok"] != false || got["text"] != rareStockTextGone {
		t.Fatalf("the 100th: %v", got)
	}
	if len(r.ledger.asked) != asked || r.m.sold[yeti] != 99 {
		t.Fatal("the 100th was asked or counted")
	}
}

func TestRareStockGivesAHeldUnitBackWhenTheBuyerCannotPay(t *testing.T) {
	r := newStockRig(t, "")
	r.m.sold[yeti] = 98
	ada := joinAt(r.hub, 1, "Ada", rareVendorStreet, 100, 100)
	bo := joinAt(r.hub, 2, "Bo", rareVendorStreet, 200, 100)
	r.ledger.currants[2] = 3_000_000
	if got := r.take(ada, 1); got["ok"] != false || got["text"] != rareStockTextBroke {
		t.Fatalf("Ada %v", got)
	}
	if got := r.take(bo, 5); got["ok"] != true || got["n"] != float64(1) || got["left"] != float64(0) {
		t.Fatalf("Bo gets the last one (and no more than are left): %v", got)
	}
}

func TestRareStockSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-rare-stock.json")
	// A row a later build no longer names is kept, never dropped (projects.go's lesson).
	os.WriteFile(path, []byte(`{"v":1,"sold":{"`+yeti+`":40,"some_old_row":3},"sales":[]}`), 0o600)
	r := newStockRig(t, path)
	if r.m.left(yeti) != 59 {
		t.Fatalf("loaded left %d", r.m.left(yeti))
	}
	ada := joinAt(r.hub, 1, "Ada", rareVendorStreet, 100, 100)
	r.ledger.currants[1] = 6_000_000
	if got := r.take(ada, 2); got["ok"] != true || got["left"] != float64(57) {
		t.Fatalf("took %v", got)
	}
	// On disk before the buyer heard.
	var f rareStockFile
	b, _ := os.ReadFile(path)
	if json.Unmarshal(b, &f) != nil || f.Sold[yeti] != 42 || f.Sold["some_old_row"] != 3 || len(f.Sales) != 1 || f.Sales[0].ID != 1 || f.Sales[0].N != 2 {
		t.Fatalf("file %s", b)
	}
	// A new server on the same file.
	r2 := newStockRig(t, path)
	bo := joinAt(r2.hub, 2, "Bo", "GSTREET1", 100, 100)
	send(r2.hub, bo, map[string]any{"t": "rare_stock_sync"})
	stock := lastOf(t, bo, "rare_stock")["stock"].(map[string]any)[yeti].(map[string]any)
	if stock["left"] != float64(57) {
		t.Fatalf("after a restart: %v", stock)
	}
	r2.m.save()
	b, _ = os.ReadFile(path)
	if json.Unmarshal(b, &f) != nil || f.Sold["some_old_row"] != 3 {
		t.Fatalf("the old row was dropped: %s", b)
	}
}
