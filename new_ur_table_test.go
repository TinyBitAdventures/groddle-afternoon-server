package main

import (
	"path/filepath"
	"testing"
	"time"
)

const urTableStreet = "G" + newUrTableStreetKey

// urTableRig is the Harvest Table's rig with the party table in it.
type urTableRig struct {
	*feastRig
	mod *newUrTable
}

var urTableNoon = time.Date(2026, time.December, 31, 12, 0, 0, 0, urZone)

func newUrTableRig(t *testing.T, at time.Time, path string) *urTableRig {
	t.Helper()
	r := &urTableRig{feastRig: &feastRig{t: t, now: at}}
	savedMods, savedPath, savedDate := modules, newUrTableFileForTest, seasonDateForTest
	newUrTableFileForTest, seasonDateForTest = path, ""
	modules = []moduleFactory{func(h *Hub) Module { m := newNewUrTable(h); r.mod = m.(*newUrTable); return m }}
	t.Cleanup(func() { modules, newUrTableFileForTest, seasonDateForTest = savedMods, savedPath, savedDate })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &toyTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	return r
}

func (r *urTableRig) act(cl *Client, kind, c string) {
	r.now = r.now.Add(time.Second)
	send(r.hub, cl, map[string]any{"t": "urtable_" + kind, "c": c})
	r.advance(0)
}

func TestPartyTableIsSharedAndEatenFrom(t *testing.T) {
	r := newUrTableRig(t, urTableNoon, "")
	ada := joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	bo := joinAt(r.hub, 2, "Bo", urTableStreet, 50, -150)
	if st := lastOf(t, ada, "urtable_state"); st["on"] != true || st["total"].(float64) != 0 || st["cap"].(float64) != 11 {
		t.Fatalf("joined %v", st)
	}
	frames(bo)
	r.act(ada, "lay", "waffles")
	mine := lastOf(t, ada, "urtable_laid")
	if mine["mine"] != true || mine["first"] != true || mine["row"].(map[string]any)["b"].(float64) != 3 {
		t.Fatalf("mine %v", mine)
	}
	if seen := lastOf(t, bo, "urtable_laid"); seen["mine"] != nil || seen["row"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("the street's %v", seen)
	}
	// Three bites, whoever has them, and it is gone: never a fourth.
	r.act(bo, "eat", "waffles")
	if a := lastOf(t, bo, "urtable_ate"); a["b"].(float64) != 2 || a["ate"].(float64) != 1 || a["c"] != "waffles" {
		t.Fatalf("Bo's bite %v", a)
	}
	if b := lastOf(t, ada, "urtable_bite"); b["b"].(float64) != 2 {
		t.Fatalf("Ada hears %v", b)
	}
	r.act(ada, "eat", "waffles")
	r.act(bo, "eat", "waffles")
	frames(ada)
	r.act(ada, "eat", "waffles")
	noneOf(t, ada, "urtable_ate")
	r.act(ada, "eat", "waffles")
	if no := lastOf(t, ada, "urtable_no"); no["code"] != "gone" || no["act"] != "eat" {
		t.Fatalf("a fourth bite %v", no)
	}
	if len(r.mod.s.Rows) != 0 || r.mod.s.Total != 1 {
		t.Fatalf("table %v of %d", r.mod.s.Rows, r.mod.s.Total)
	}
}

func TestPartyTableRefusals(t *testing.T) {
	r := newUrTableRig(t, urTableNoon, "")
	ada := joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	away := joinAt(r.hub, 2, "Bo", "GLI2V0UN7RD1T2J", 0, -120)
	r.act(away, "lay", "waffles")
	if no := lastOf(t, away, "urtable_no"); no["code"] != "not_here" {
		t.Fatalf("away %v", no)
	}
	for _, c := range []string{"pick", "onion", "cherry"} {
		r.act(ada, "lay", c)
		if no := lastOf(t, ada, "urtable_no"); no["code"] != "not_dish" {
			t.Fatalf("%s %v", c, no)
		}
	}
	for _, c := range []string{"bubbly", "slow_gin_fizz", "pumpkin_pie"} {
		r.act(ada, "lay", c)
		if lastOf(t, ada, "urtable_laid")["row"].(map[string]any)["c"] != c {
			t.Fatalf("%s refused", c)
		}
	}
	// The day's bites: eleven, and a new day on Ur's clock gives them again.
	for i := 0; i < 3; i++ {
		r.act(ada, "lay", "waffles")
	}
	for i, c := range []string{"waffles", "waffles", "waffles", "waffles", "waffles", "waffles", "waffles", "waffles", "waffles", "bubbly", "bubbly"} {
		r.act(ada, "eat", c)
		if a := lastOf(t, ada, "urtable_ate"); a["ate"].(float64) != float64(i+1) {
			t.Fatalf("bite %d %v", i, a)
		}
	}
	r.act(ada, "eat", "bubbly")
	if no := lastOf(t, ada, "urtable_no"); no["code"] != "full" {
		t.Fatalf("a twelfth %v", no)
	}
	r.advance(13 * time.Hour)
	r.act(ada, "eat", "bubbly")
	if a := lastOf(t, ada, "urtable_ate"); a["ate"].(float64) != 1 {
		t.Fatalf("the next day %v", a)
	}
}

func TestPartyTableNeverDropsADishToMakeRoom(t *testing.T) {
	r := newUrTableRig(t, urTableNoon, "")
	f := newFakeUseLedger()
	r.mod.uses.ledger = f
	r.mod.uses.spawn = func(fn func()) { fn() }
	ada := joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	f.give(1, "waffles", newUrTableOwn+5)
	for i := 0; i < newUrTableOwn; i++ {
		r.act(ada, "lay", "waffles")
		lastOf(t, ada, "urtable_laid")
	}
	asked := len(f.calls)
	r.act(ada, "lay", "waffles")
	if no := lastOf(t, ada, "urtable_no"); no["code"] != "own_full" || len(f.calls) != asked {
		t.Fatalf("one too many %v (asked %d)", no, len(f.calls)-asked)
	}
	for len(r.mod.s.Rows) < newUrTableKeep {
		r.mod.s.Serial++
		r.mod.s.Rows = append(r.mod.s.Rows, newUrDish{N: r.mod.s.Serial, C: "waffles", By: 99, B: 3})
	}
	bo := joinAt(r.hub, 2, "Bo", urTableStreet, 0, -150)
	f.give(2, "potcorn", 1)
	r.act(bo, "lay", "potcorn")
	if no := lastOf(t, bo, "urtable_no"); no["code"] != "full_table" || f.held[2]["potcorn"] != 1 || len(r.mod.s.Rows) != newUrTableKeep {
		t.Fatalf("a full table %v", no)
	}
	// The table fills while the ledger answers: the dish is not on the table and the answer is a refusal.
	r.mod.s.Rows = r.mod.s.Rows[:newUrTableKeep-1]
	r.mod.uses.spawn = func(fn func()) {
		r.mod.s.Rows = append(r.mod.s.Rows, newUrDish{N: 9999, C: "waffles", By: 98, B: 3})
		fn()
	}
	r.act(bo, "lay", "potcorn")
	if no := lastOf(t, bo, "urtable_no"); no["code"] != "full_table" || len(r.mod.s.Rows) != newUrTableKeep {
		t.Fatalf("filled meanwhile %v", no)
	}
	// Nothing held, or no answer: nothing on the table.
	r.mod.uses.spawn = func(fn func()) { fn() }
	r.mod.s.Rows = nil
	r.act(bo, "lay", "bubbly")
	if no := lastOf(t, bo, "urtable_no"); no["code"] != "no_item" || len(r.mod.s.Rows) != 0 {
		t.Fatalf("none held %v", no)
	}
	f.down = true
	r.act(ada, "lay", "waffles")
	if no := lastOf(t, ada, "urtable_no"); no["code"] != "no_answer" || len(r.mod.s.Rows) != 0 {
		t.Fatalf("no answer %v", no)
	}
}

func TestPartyTableComesAndGoesWithTheSeasonEveryYear(t *testing.T) {
	// Christmas night: a player already there sees it set out at midnight, without joining again.
	r := newUrTableRig(t, time.Date(2026, time.December, 25, 22, 0, 0, 0, urZone), "")
	ada := joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	if st := lastOf(t, ada, "urtable_state"); st["on"] != false {
		t.Fatalf("before %v", st)
	}
	r.act(ada, "lay", "waffles")
	if no := lastOf(t, ada, "urtable_no"); no["code"] != "no_season" {
		t.Fatalf("before %v", no)
	}
	r.advance(3 * time.Hour)
	if st := lastOf(t, ada, "urtable_state"); st["on"] != true || r.mod.s.Key != "new_ur:2026" {
		t.Fatalf("set out %v %q", st, r.mod.s.Key)
	}
	r.act(ada, "lay", "waffles")
	frames(ada)
	// The year turns: the same season and the same dish.
	r.advance(8 * 24 * time.Hour)
	if r.mod.s.Key != "new_ur:2026" || len(r.mod.s.Rows) != 1 || r.now.In(urZone).Month() != time.January {
		t.Fatalf("over the year %q %v %v", r.mod.s.Key, r.mod.s.Rows, r.now)
	}
	r.advance(2 * 24 * time.Hour)
	if st := lastOf(t, ada, "urtable_state"); st["on"] != false || len(st["rows"].([]any)) != 0 || r.mod.s.Key != "" {
		t.Fatalf("packed away %v", st)
	}
	// And next December it is out again, by itself, empty.
	r.advance(357 * 24 * time.Hour)
	if r.mod.s.Key != "new_ur:2027" || len(r.mod.s.Rows) != 0 || r.mod.s.Total != 0 {
		t.Fatalf("next year %q %v at %v", r.mod.s.Key, r.mod.s.Rows, r.now)
	}
}

func TestPartyTableSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "table.json")
	r := newUrTableRig(t, urTableNoon, path)
	ada := joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	r.act(ada, "lay", "waffles")
	r.act(ada, "lay", "bubbly")
	r.act(ada, "eat", "waffles")
	flushStateWrites("")
	again := newUrTableRig(t, urTableNoon.Add(time.Hour), path)
	s := again.mod.s
	if len(s.Rows) != 2 || s.Rows[0].B != 2 || s.Rows[1].B != 3 || s.Total != 2 || s.Serial != 2 || again.mod.eaten(1) != 1 || s.Daily[1] == 0 {
		t.Fatalf("after a restart %+v", s)
	}
	later := newUrTableRig(t, time.Date(2027, time.February, 1, 0, 0, 0, 0, urZone), path)
	if later.mod.s.Key != "" || len(later.mod.s.Rows) != 0 {
		t.Fatalf("after the season %+v", later.mod.s)
	}
}

func TestPartyTableTellsGlobalOnceASeason(t *testing.T) {
	r := newUrTableRig(t, urTableNoon, "")
	var said []string
	r.hub.provided["channels.notice"] = func(ch, text string) { said = append(said, ch+": "+text) }
	joinAt(r.hub, 1, "Ada", urTableStreet, 0, -150)
	joinAt(r.hub, 2, "Bo", urTableStreet, 0, -150)
	if len(said) != 1 || said[0] != "global: "+newUrTableTextGlobal {
		t.Fatalf("said %q", said)
	}
}
