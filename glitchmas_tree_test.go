package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// G1375 Light the Glitchmas Tree (glitchmas_tree.go).

const treeStreet = "GLI3272LOTD1B1F" // Groddle Forest Junction

// treeRig is the projects rig with the tree on, Global's lines kept and yesterday's players set.
type treeRig struct {
	*projRig
	global  []string
	players int64
	known   bool
}

func newTreeRig(t *testing.T, at time.Time, players int64) *treeRig {
	t.Helper()
	saved, savedDate := glitchmasTreeForTest, seasonDateForTest
	glitchmasTreeForTest, seasonDateForTest = true, ""
	t.Cleanup(func() { glitchmasTreeForTest, seasonDateForTest = saved, savedDate })
	r := &treeRig{projRig: newProjRig(t, "", newFakeProjectLedger(), at), players: players, known: players > 0}
	r.hub.provided["channels.notice"] = func(room, text string) { r.global = append(r.global, room+": "+text) }
	r.hub.provided["feats.yesterday"] = func() (int64, bool) { return r.players, r.known }
	return r
}

// fire runs the first waiting timer that is due within d (moving the clock to it); false when none.
func (r *treeRig) fire(d time.Duration) bool {
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d > 0 && tm.d <= d && !tm.stopped {
			tm.stopped = true
			r.now = r.now.Add(tm.d)
			tm.fn()
			return true
		}
	}
	return false
}

func (r *treeRig) said(text string) int {
	n := 0
	for _, l := range r.global {
		if l == "global: "+text {
			n++
		}
	}
	return n
}

func pacific(y int, m time.Month, d, h, min int) time.Time {
	return time.Date(y, m, d, h, min, 0, 0, urZone)
}

func TestTreeSpawnsAtTheGlitchmasOpeningSizedFromYesterday(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 11, 23, 0), 30)
	a := r.player(1, "Ada", treeStreet)
	if len(r.m.st.Seasons) != 0 {
		t.Fatalf("no tree on December 11: %v", r.m.st.Seasons)
	}
	drain(a)
	if !r.fire(time.Hour) {
		t.Fatal("a timer wakes the module at midnight Pacific")
	}
	job := r.m.st.Seasons["xmas-tree-2026"]
	if job == nil || job.Kind != "season" || job.Street != treeStreet || job.Scale != 1.5 {
		t.Fatalf("this year's tree, 30 players over 20: %+v", job)
	}
	if got := r.now; !got.Equal(pacific(2026, time.December, 12, 0, 0)) {
		t.Fatalf("set out at the opening, not %v", got)
	}
	if r.said(treeTextSpawn) != 1 {
		t.Fatalf("Global hears it once: %v", r.global)
	}
	row := lastRow(t, drain(a), "xmas-tree-2026")
	if num(row["scale"]) != 1.5 {
		t.Fatalf("a player already there sees the board, with its size: %v", row)
	}
	// Another connect says nothing again and keeps the size, even when the count moves.
	r.players = 200
	b := r.player(2, "Bo", treeStreet)
	if r.said(treeTextSpawn) != 1 || r.m.st.Seasons["xmas-tree-2026"].Scale != 1.5 {
		t.Fatalf("sized once: %v %v", r.global, r.m.st.Seasons["xmas-tree-2026"])
	}
	street := kinds(drain(b), "project_street")
	if len(street) != 1 || street[0]["jobs"].(map[string]any)["xmas-tree-2026"] == nil {
		t.Fatalf("the tree's board on a join: %v", street)
	}
}

func TestTreeSizeAndAmounts(t *testing.T) {
	for _, c := range []struct {
		n     int64
		known bool
		want  float64
	}{{20, true, 1}, {30, true, 1.5}, {5, true, 0.5}, {3, true, 0.5}, {500, true, 2}, {0, true, 1}, {40, false, 1}} {
		if got := treeScale(c.n, c.known); got != c.want {
			t.Errorf("treeScale(%d, %v) = %v, want %v", c.n, c.known, got, c.want)
		}
	}
	for _, c := range []struct {
		n     int64
		scale float64
		fixed bool
		want  int64
	}{{60, 2, false, 120}, {60, 0.5, false, 30}, {44, 0.5, false, 22}, {33, 0.5, false, 22}, {33, 0.2, false, 7}, {4, 0.2, false, 1}, {66, 2, true, 66}, {66, 0.2, true, 66}, {1100, 1.5, false, 1650}} {
		if got := scaledNeed(c.n, c.scale, c.fixed); got != c.want {
			t.Errorf("scaledNeed(%d, %v, %v) = %d, want %d (the game's scaledNeed)", c.n, c.scale, c.fixed, got, c.want)
		}
	}
	var table projTable
	r := newTreeRig(t, pacific(2026, time.December, 15, 12, 0), 40)
	table = r.m.t
	tpl := table.Seasons[treeTemplate]
	if tpl.Kind != "season" || len(tpl.Phases) != 3 || tpl.Phases[0].Delay != 0 || tpl.Phases[1].Delay != 14400 || tpl.Phases[2].Delay != 14400 {
		t.Fatalf("three phases a Groddle day apart: %+v", tpl)
	}
	tpl.Scale = 2
	cls, _ := table.class(tpl, 2)
	need := map[string]int64{}
	for _, q := range cls.Reqs {
		need[q.ID] = q.Need
	}
	if need["gx305"] != 66 || need["gx302"] != 44 {
		t.Fatalf("Bulbs fixed at 66, copper doubled: %v", need)
	}
	if base, _ := table.class(table.Seasons[treeTemplate], 2); base.Reqs[1].Need != 22 {
		t.Fatalf("the table itself is not changed by a scaled copy: %+v", base.Reqs)
	}
}

func TestTreePhasesOneGroddleDayApartWithGlobalLinesAndBulbsOneByOne(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 15, 12, 0), 20)
	r.led.items[1] = map[string]int64{"bulb": 80}
	a := r.player(1, "Ada", treeStreet)
	const id = "xmas-tree-2026"
	job := r.m.st.Seasons[id]
	if job == nil {
		t.Fatal("the tree stands mid-season")
	}
	// Phase 1 and 2 filled by everyone but the last unit; the last comes through the ledger.
	finish := func(phase int, last string) {
		t.Helper()
		row := r.m.row(id)
		if row.Phase != phase {
			t.Fatalf("phase %d, row at %d", phase, row.Phase)
		}
		if row.Started == 0 {
			row.Started = r.m.ms()
		}
		for len(row.Per) <= phase {
			row.Per = append(row.Per, projPhaseRec{})
		}
		row.Per[phase].Mine = append(row.Per[phase].Mine, projContrib{ID: 9, Name: "Cy", Cost: 100})
		for _, v := range r.m.reqs(*job, row) {
			row.Got[v.ID] = v.Need
		}
		row.Got[last]--
		r.led.items[1]["plank"], r.led.items[1]["sparkly"] = 5, 5
		r.now = r.now.Add(time.Second)
		r.do(a, map[string]any{"t": "project_give", "job": id, "req": last, "n": 1})
		r.settle()
		if errs := errorsOf(drain(a)); len(errs) != 0 {
			t.Fatalf("phase %d's last %s: %v", phase+1, last, errs)
		}
	}
	finish(0, "gx101")
	row := r.m.st.Jobs[id]
	if row.Phase != 1 || row.Ready != r.m.ms()+14400*1000 {
		t.Fatalf("trimming waits a Groddle day: phase %d ready %d now %d", row.Phase, row.Ready, r.m.ms())
	}
	if r.said(treeTextStood) != 1 {
		t.Fatalf("Global: the tree stands: %v", r.global)
	}
	r.now = r.now.Add(14400 * time.Second)
	finish(1, "gx201")
	if row.Phase != 2 || r.said(treeTextTrimmed) != 1 {
		t.Fatalf("trimmed: phase %d, %v", row.Phase, r.global)
	}
	r.now = r.now.Add(14400 * time.Second)
	drain(a)
	// The Bulbs, one at a time: each one counted is one more bulb on the tree for everyone.
	for n := int64(1); n <= 66; n++ {
		r.now = r.now.Add(time.Second)
		r.do(a, map[string]any{"t": "project_give", "job": id, "req": "gx305", "n": 1})
		r.settle()
		got := lastRow(t, drain(a), id)["got"].(map[string]any)
		if num(got["gx305"]) != float64(n) {
			t.Fatalf("bulb %d: %v", n, got)
		}
	}
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": id, "req": "gx305", "n": 1})
	r.settle()
	if errs := errorsOf(drain(a)); len(errs) != 1 {
		t.Fatalf("no 67th bulb: %v", errs)
	}
	if r.led.items[1]["bulb"] != 80-66 {
		t.Fatalf("the ledger took 66 Bulbs, left %d", r.led.items[1]["bulb"])
	}
	// The rest of the stringing, then the last unit: lit.
	for _, v := range r.m.reqs(*job, row) {
		if v.ID != "gx305" {
			row.Got[v.ID] = v.Need
		}
	}
	row.Got["gx302"]--
	r.led.items[1]["copper"] = 1
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "project_give", "job": id, "req": "gx302", "n": 1})
	r.settle()
	if row.Done == 0 || r.said(treeTextLit) != 1 {
		t.Fatalf("lit: done %d, %v", row.Done, r.global)
	}
	if built := kinds(drain(a), "project_built"); len(built) != 1 || built[0]["job"] != id {
		t.Fatalf("everyone hears it is lit: %v", built)
	}
	if _, rested := r.m.st.Rest[treeStreet]; rested {
		t.Fatal("no street rest after the tree")
	}
	if len(strings.Join(r.global, "")) == 0 || r.said(treeTextSpawn) != 1 {
		t.Fatalf("each line once: %v", r.global)
	}
}

func TestTreePacksAwayAfterJanuary3AndComesBackFresh(t *testing.T) {
	r := newTreeRig(t, pacific(2027, time.January, 3, 23, 0), 20)
	r.player(1, "Ada", treeStreet)
	const id = "xmas-tree-2026"
	if r.m.st.Seasons[id] == nil {
		t.Fatal("January 3 still has the December tree")
	}
	r.m.row(id).Got["gx101"] = 5
	if !r.fire(2 * time.Hour) {
		t.Fatal("a timer wakes the module at the season's end")
	}
	if len(r.m.st.Seasons) != 0 || r.m.st.Jobs[id] != nil {
		t.Fatalf("packed away on January 4: %v %v", r.m.st.Seasons, r.m.st.Jobs[id])
	}
	if got := r.now; got.Before(pacific(2027, time.January, 4, 0, 0)) {
		t.Fatalf("not before midnight: %v", got)
	}
	// Next season: a fresh tree with a fresh row.
	r.now = pacific(2027, time.December, 12, 0, 1)
	r.player(2, "Bo", treeStreet)
	if r.m.st.Seasons["xmas-tree-2027"] == nil || r.m.st.Jobs["xmas-tree-2027"] != nil {
		t.Fatalf("next year's: %v", r.m.st.Seasons)
	}
	if r.said(treeTextSpawn) != 2 {
		t.Fatalf("this season's line, then next year's: %v", r.global)
	}
}

func TestTreeHeldBackByTheFlag(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 20, 12, 0), 20)
	glitchmasTreeForTest = false
	r.player(1, "Ada", treeStreet)
	if len(r.m.st.Seasons) != 0 || r.said(treeTextSpawn) != 0 {
		t.Fatalf("no tree: %v %v", r.m.st.Seasons, r.global)
	}
}

func TestGlitchmasWindowOnUrsClock(t *testing.T) {
	for _, c := range []struct {
		at   time.Time
		on   bool
		year int
	}{
		{pacific(2026, time.December, 11, 23, 59), false, 2026},
		{pacific(2026, time.December, 12, 0, 0), true, 2026},
		{pacific(2027, time.January, 3, 23, 59), true, 2026},
		{pacific(2027, time.January, 4, 0, 0), false, 2026},
	} {
		if got := glitchmasOn(c.at); got != c.on {
			t.Errorf("glitchmasOn(%v) = %v", c.at, got)
		}
		if c.on && glitchmasYear(c.at) != c.year {
			t.Errorf("glitchmasYear(%v) = %d", c.at, glitchmasYear(c.at))
		}
	}
	if d := glitchmasStartIn(pacific(2026, time.December, 5, 12, 0)); d != pacific(2026, time.December, 12, 0, 0).Sub(pacific(2026, time.December, 5, 12, 0)) {
		t.Errorf("start in %v", d)
	}
	if d := glitchmasLeft(pacific(2027, time.January, 3, 23, 0)); d != time.Hour {
		t.Errorf("left %v", d)
	}
}

func TestTreeDevWalksEveryPhaseOnlineOnlyUnderTheDevFlag(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 16, 12, 0), 20)
	a := r.player(1, "Ada", treeStreet)
	const id = "xmas-tree-2026"
	drain(a)
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	if errs := errorsOf(drain(a)); len(errs) != 1 || r.m.st.Jobs[id] != nil && r.m.st.Jobs[id].Phase != 0 {
		t.Fatalf("refused without GRODDLE_PROJECTS_DEV: %v", errs)
	}
	r.m.feat.dev = true
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	row := r.m.st.Jobs[id]
	if row == nil || row.Phase != 1 || row.Ready == 0 || r.said(treeTextStood) != 1 {
		t.Fatalf("phase 1 filled: %+v %v", row, r.global)
	}
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "skip"})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx305", "n": 1})
	if row.Phase != 2 || row.Got["gx305"] != 1 || row.Ready != 0 {
		t.Fatalf("one bulb in phase 3: %+v", row)
	}
	if got := lastRow(t, drain(a), id)["got"].(map[string]any); num(got["gx305"]) != 1 {
		t.Fatalf("the street sees the bulb: %v", got)
	}
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx305", "fill": true})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	if row.Done == 0 || r.said(treeTextLit) != 1 {
		t.Fatalf("lit: %+v %v", row, r.global)
	}
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "reset", "scale": 0.5})
	if r.m.st.Jobs[id] != nil || r.m.st.Seasons[id].Scale != 0.5 || r.m.st.SeasonTold[id+"/lit"] {
		t.Fatalf("reset: %v %v", r.m.st.Jobs[id], r.m.st.Seasons[id])
	}
	b := r.player(2, "Bo", "GOTHER")
	r.do(b, map[string]any{"t": "project_tree_dev", "op": "fill"})
	if errs := errorsOf(drain(b)); len(errs) != 1 || errs[0] != projectTextNotHere {
		t.Fatalf("only on the tree's street: %v", errs)
	}
}

func TestTreeKeepsakesOwedToEveryHelperOnceLitOrNot(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 16, 12, 0), 20)
	r.m.feat.dev = true
	const id = "xmas-tree-2026"
	a := r.player(1, "Ada", treeStreet)
	b := r.player(2, "Bo", treeStreet)
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "skip"})
	r.do(b, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx201", "n": 3})
	drain(a)
	row := lastRow(t, drain(b), id)
	lighters, _ := row["lighters"].([]any)
	if len(lighters) != 2 || num(row["helpers"]) != 2 || lighters[0].(map[string]any)["name"] != "Ada" {
		t.Fatalf("the top helpers over the whole tree, most first: %v %v", row["lighters"], row["helpers"])
	}
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "skip"})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "fill"})
	if r.m.st.Jobs[id].Done == 0 {
		t.Fatal("lit")
	}
	for _, c := range []*Client{a, b} {
		got := kinds(drain(c), "project_keepsake")
		if len(got) != 1 || got[0]["item"] != "glitchmas_tree" || got[0]["badge"] != "gx_tree_lighter" || got[0]["lit"] != true {
			t.Fatalf("%v: one keepsake and the badge: %v", c, got)
		}
		r.do(c, map[string]any{"t": "project_ack", "id": got[0]["id"]})
	}
	keepsakes := func() int {
		n := 0
		for _, list := range r.m.st.Owed {
			for _, o := range list {
				if strings.HasPrefix(o.ID, "job-k-") {
					n++
				}
			}
		}
		return n
	}
	if keepsakes() != 0 {
		t.Fatalf("acked: %v", r.m.st.Owed)
	}
	r.m.treeKeepsakes(id, true)
	if keepsakes() != 0 {
		t.Fatal("once a season: not owed again")
	}
}

func TestTreeKeepsakeAtTheSeasonsEndWhenNeverLit(t *testing.T) {
	r := newTreeRig(t, pacific(2027, time.January, 3, 23, 0), 20)
	r.m.feat.dev = true
	const id = "xmas-tree-2026"
	a := r.player(1, "Ada", treeStreet)
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx101", "n": 2})
	drain(a)
	if !r.fire(2 * time.Hour) {
		t.Fatal("the season ends")
	}
	if r.m.st.Seasons[id] != nil {
		t.Fatal("packed away")
	}
	var owed []projOwed
	for _, o := range r.m.st.Owed[1] {
		if strings.HasPrefix(o.ID, "job-k-") {
			owed = append(owed, o)
		}
	}
	if len(owed) != 1 || !strings.Contains(string(owed[0].Msg), `"item":"glitchmas_tree"`) || strings.Contains(string(owed[0].Msg), "gx_tree_lighter") {
		t.Fatalf("a keepsake, no badge: %v", owed)
	}
	if got := kinds(drain(a), "project_keepsake"); len(got) != 1 || got[0]["lit"] != false {
		t.Fatalf("sent while online: %v", got)
	}
}

func TestTreeAdminStatusScaleSpawnReset(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 16, 12, 0), 20)
	call := func(body string) (int, map[string]any) {
		t.Helper()
		code, out := serviceHandlers["glitchmas_tree"](r.hub, []byte(body))
		b, _ := json.Marshal(out)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return code, m
	}
	a := r.player(1, "Ada", treeStreet)
	const id = "xmas-tree-2026"
	if code, st := call(`{"op":"status"}`); code != 200 || st["job"] != id || st["season"] != true || st["scalable"] != true {
		t.Fatalf("status: %d %v", code, st)
	}
	if _, st := call(`{"op":"scale","scale":1.5}`); st["scale"] != 1.5 || r.m.st.Seasons[id].Scale != 1.5 {
		t.Fatalf("sized before anything is in: %v", st)
	}
	if code, _ := call(`{"op":"scale","scale":3}`); code != 400 {
		t.Fatal("0.5 to 2 only")
	}
	r.m.feat.dev = true
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx101", "n": 1})
	if _, st := call(`{"op":"scale","scale":1}`); st["status"] != "started" || r.m.st.Seasons[id].Scale != 1.5 {
		t.Fatalf("never resized once started: %v", st)
	}
	if _, st := call(`{"op":"reset"}`); r.m.st.Jobs[id] != nil || st["helpers"] != float64(0) {
		t.Fatalf("reset: %v", st)
	}
	r.m.treeWake()
	if r.said(treeTextSpawn) != 1 {
		t.Fatalf("a reset tells Global nothing again: %v", r.global)
	}
	if code, st := call(`{"op":"bogus"}`); code != 400 {
		t.Fatalf("unknown op: %v", st)
	}
	// Spawn: a missed timer.
	delete(r.m.st.Seasons, id)
	if _, st := call(`{"op":"spawn"}`); st["job"] != id {
		t.Fatalf("spawned: %v", st)
	}
	// A state saved before anything was told has no seasonTold map (omitempty): reset still works.
	r.m.st.SeasonTold = nil
	if code, st := call(`{"op":"reset"}`); code != 200 || r.m.st.Jobs[id] != nil || !r.m.st.SeasonTold[id+"/spawn"] {
		t.Fatalf("reset with no told map: %d %v", code, st)
	}
}

func TestTreeHungSeedMatchesTheGame(t *testing.T) {
	// js/glitchmas-tree.js hungSeed / hungFor give the same (tests/glitchmas-tree-slice3.test.js).
	for _, c := range []struct {
		id      int64
		seed    uint32
		v, spot int
	}{{0, 299366608, 0, 2}, {1, 316144227, 3, 3}, {7, 416809941, 1, 9}, {99999, 3597401599, 3, 11}} {
		if s := treeHungSeed("xmas-tree-2026", c.id); s != c.seed {
			t.Fatalf("seed %d: %d, want %d", c.id, s, c.seed)
		}
		if v, spot := treeHungFor("xmas-tree-2026", c.id, nil); v != c.v || spot != c.spot {
			t.Fatalf("hung %d: %d %d", c.id, v, spot)
		}
	}
}

func TestTreeHelpersHangOneOrnamentEachKeptAndSent(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 16, 12, 0), 20)
	r.m.feat.dev = true
	const id = "xmas-tree-2026"
	a := r.player(1, "Ada", treeStreet)
	b := r.player(2, "Bo", treeStreet)
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx101", "n": 1})
	r.do(a, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx101", "n": 1})
	r.do(b, map[string]any{"t": "project_tree_dev", "op": "give", "req": "gx101", "n": 1})
	hung := r.m.st.Jobs[id].Hung
	if len(hung) != 2 || hung[0].ID != 1 || hung[1].ID != 2 || hung[0].Spot == hung[1].Spot || hung[0].Spot < 0 {
		t.Fatalf("one each, in their own spots: %+v", hung)
	}
	if v, spot := treeHungFor(id, 1, nil); hung[0].V != v || hung[0].Spot != spot {
		t.Fatalf("by the seed: %+v", hung[0])
	}
	drain(a)
	row := lastRow(t, drain(b), id)
	sent, _ := row["hung"].([]any)
	if len(sent) != 2 || num(row["hungAll"]) != 2 || sent[1].(map[string]any)["name"] != "Bo" {
		t.Fatalf("sent with the row: %v", row)
	}
	// Past the 22 spots: hung all the same, not drawn.
	taken := map[int]bool{}
	for i := 0; i < treeHungSpots; i++ {
		taken[i] = true
	}
	if _, spot := treeHungFor(id, 3, taken); spot != -1 {
		t.Fatal("all taken: -1")
	}
	// Another street's project hangs nothing.
	other := &projRow{}
	r.m.treeHang(other, 9, "Cy")
	if len(other.Hung) != 0 {
		t.Fatal("only the tree")
	}
}

func TestGlitchmasTreeLatecomerClaim(t *testing.T) {
	r := newTreeRig(t, pacific(2026, time.December, 16, 12, 0), 20)
	const id = "xmas-tree-2026"
	helper := r.player(1, "Ada", treeStreet)
	latecomer := r.player(2, "Bo", treeStreet)
	away := r.player(3, "Cy", "GLI32G31A1D1B1F")
	drain(helper)
	drain(latecomer)
	drain(away)

	// Refused before the tree is lit.
	r.do(latecomer, map[string]any{"t": "project_tree_claim"})
	if errs := errorsOf(drain(latecomer)); len(errs) != 1 || errs[0] != treeTextNotLitYet {
		t.Fatalf("claim before lit should be refused with %q, got %v", treeTextNotLitYet, errs)
	}

	// Refused away from the tree street.
	r.do(away, map[string]any{"t": "project_tree_claim"})
	if errs := errorsOf(drain(away)); len(errs) != 1 || errs[0] != projectTextNotHere {
		t.Fatalf("claim away from tree should be refused, got %v", errs)
	}

	// Mark tree lit with Ada as a helper who already got her keepsake.
	row := r.m.row(id)
	row.Done = r.m.ms()
	row.Per = []projPhaseRec{{Mine: []projContrib{{ID: 1, Name: "Ada", Cost: 100}}}}
	r.m.treeKeepsakes(id, true)
	drain(helper)

	// Helper who already received the keepsake cannot claim a second one.
	r.do(helper, map[string]any{"t": "project_tree_claim"})
	if errs := errorsOf(drain(helper)); len(errs) != 1 || errs[0] != treeTextAlreadyKept {
		t.Fatalf("helper second claim should be refused, got %v", errs)
	}

	// Latecomer on the tree street claims 1 free lit keepsake without the Tree Lighter badge.
	r.do(latecomer, map[string]any{"t": "project_tree_claim"})
	msgs := kinds(drain(latecomer), "project_keepsake")
	if len(msgs) != 1 {
		t.Fatalf("expected 1 project_keepsake for latecomer, got %v", msgs)
	}
	if msgs[0]["item"] != treeKeepsake || msgs[0]["lit"] != true || msgs[0]["badge"] != false || msgs[0]["text"] != treeTextKeptVisitor {
		t.Fatalf("unexpected latecomer keepsake payload: %v", msgs[0])
	}

	// Latecomer cannot claim twice in the same season.
	r.do(latecomer, map[string]any{"t": "project_tree_claim"})
	if errs := errorsOf(drain(latecomer)); len(errs) != 1 || errs[0] != treeTextAlreadyKept {
		t.Fatalf("latecomer second claim should be refused, got %v", errs)
	}
}
