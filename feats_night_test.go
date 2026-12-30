package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// I282, feats_night.go: Night Lights, a shared Feat on the days -night-lights names.

const nightDates = "2027-01-06..2027-01-08"

type nightRig struct {
	*objRig
	f   *feats
	led *fakeFeatLedger
	req int
}

// newNightRig is a hub with the street objects and the Feats together, at a time, with the flag's value.
func newNightRig(t *testing.T, dates string, now time.Time, feats, objs string) *nightRig {
	t.Helper()
	n := &nightRig{objRig: &objRig{t: t, now: now}, led: newFakeFeatLedger()}
	saved, savedObjs := modules, objectsFileForTest
	objectsFileForTest = objs
	defer func() { modules, objectsFileForTest = saved, savedObjs }()
	modules = []moduleFactory{
		func(h *Hub) Module { n.mod = newObjects(h).(*objects); return n.mod },
		func(h *Hub) Module {
			n.f = newFeatsWith(h, featTableForTest(t), feats)
			n.f.ledger = n.led
			n.f.spawn = func(fn func()) { fn() }
			n.f.setNight(dates)
			return n.f
		},
	}
	n.hub = NewHub(func() time.Time { return n.now })
	n.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &objTimer{at: n.now.Add(d), fn: fn}
		n.timers = append(n.timers, tm)
		return func() bool { was := !tm.done; tm.done = true; return was }
	}
	n.mod.roll = func() float64 { return 0.9 }
	return n
}

func at(s string) time.Time {
	v, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return v
}

func (n *nightRig) on(id int64, name string, node int) *Client {
	spot := sharedWorld.streets[fireflyTestStreet]["node:npc_firefly:"+strconv.Itoa(node)]
	cl := n.player(id, name, fireflyTestStreet, spot.x, spot.y)
	n.send(cl, map[string]any{"t": "feat_sync"})
	n.drain(cl)
	return cl
}

// wild draws the street's own Firefly into cl's jar, true when the street gave it.
func (n *nightRig) wild(cl *Client, node int) bool {
	n.req++
	n.drain(cl)
	n.act(cl, n.req, "node:npc_firefly:"+strconv.Itoa(node), "catch", nil)
	return len(kinds(n.drain(cl), "obj_ok")) == 1
}

// out lets one out where cl stands: the feat_counted answers and the Firefly's number.
func (n *nightRig) out(cl *Client) ([]map[string]any, int) {
	n.t.Helper()
	n.req++
	n.drain(cl)
	x, y := cl.Pos()
	n.send(cl, map[string]any{"t": "obj_ffly", "req": n.req, "do": "out", "x": x, "y": y, "fx": x, "fy": y})
	got := n.drain(cl)
	num := 0
	if ok := kinds(got, "obj_ok"); len(ok) == 1 {
		num = int(ok[0]["n"].(float64))
	}
	return kinds(got, "feat_counted"), num
}

func (n *nightRig) recatch(cl *Client, fly int) bool {
	n.req++
	n.drain(cl)
	n.send(cl, map[string]any{"t": "obj_ffly", "req": n.req, "do": "catch", "n": fly})
	return len(kinds(n.drain(cl), "obj_ok")) == 1
}

func (n *nightRig) total() int64 {
	if n.f.st.Run == nil {
		return 0
	}
	return n.f.st.Run.Total
}

func counted(t *testing.T, got []map[string]any, n int, reason string) {
	t.Helper()
	why := ""
	if len(got) == 1 {
		why, _ = got[0]["reason"].(string)
	}
	if len(got) != 1 || int(num(got[0]["n"])) != n || why != reason {
		t.Fatalf("want one feat_counted n %d %q: %v", n, reason, got)
	}
}

func TestNightLightsIsNowhereUntilItHasItsDays(t *testing.T) {
	for _, bad := range []string{"", "2027-01-06", "2027-01-08..2027-01-06", "2027-01-06..2028-01-08", "soon..later"} {
		n := newNightRig(t, bad, at("2027-01-07 05:10"), "", "")
		if n.f.night != nil {
			t.Fatalf("%q leaves it off", bad)
		}
		a := n.on(1, "Ada", 0)
		n.send(a, map[string]any{"t": "feat_sync"})
		st := kinds(n.drain(a), "feat_state")[0]
		if _, has := st["event"]; has || st["feat"] == nightLightsFeat {
			t.Fatalf("off, today's Feat is the turn's and nothing names the event: %v", st)
		}
		if !n.wild(a, 0) {
			t.Fatal("Fireflies are caught as ever")
		}
		if got, fly := n.out(a); len(got) != 0 || fly == 0 {
			t.Fatalf("and let out as ever, with no word of a Feat: %v %d", got, fly)
		}
		if n.f.st.Flies != nil || n.mod.flies[fireflyTestStreet].List[0].New {
			t.Fatal("nothing is kept while it is off")
		}
		b, _ := json.Marshal(n.f.st)
		if s := string(b); strings.Contains(s, "night") || strings.Contains(s, "flies") {
			t.Fatalf("nor in the state file: %s", s)
		}
		n.send(a, map[string]any{"t": "feat_add", "feat": nightLightsFeat, "n": 5})
		if got := kinds(n.drain(a), "feat_counted"); len(got) != 1 || got[0]["reason"] != "not_today" {
			t.Fatalf("a page cannot open it: %v", got)
		}
	}
}

func TestNightLightsTakesItsDaysAndNoOthersTurnMoves(t *testing.T) {
	off := newNightRig(t, "", at("2027-01-04 12:00"), "", "")
	n := newNightRig(t, nightDates, at("2027-01-04 12:00"), "", "")
	for day := 0; day < 14; day++ {
		now := at("2027-01-04 12:00").Add(time.Duration(day) * 24 * time.Hour)
		_, _, _, was := off.f.schedule(now.UnixMilli())
		_, start, _, is := n.f.schedule(now.UnixMilli())
		event := now.Day() >= 6 && now.Day() <= 8
		if event && (is != nightLightsFeat || time.UnixMilli(start).UTC().Hour() != 5) || !event && is != was {
			t.Fatalf("%s: %s, without the event %s", now, is, was)
		}
	}
}

// The live server's days (deploy/groddle-realtime.service, Austin 2026-12-30: January 6 to 8, 2027), to the
// second at both ends, by the clock alone: open at midnight Eastern, nothing said before, gone after.
func TestNightLightsLiveDaysOpenAndCloseByThemselves(t *testing.T) {
	unit, err := os.ReadFile("deploy/groddle-realtime.service")
	if err != nil {
		t.Fatal(err)
	}
	flags := regexp.MustCompile(`(?m) -night-lights (\S+)`).FindAllStringSubmatch(string(unit), -1)
	if len(flags) != 1 || flags[0][1] != nightDates {
		t.Fatalf("the live unit's days: %v", flags)
	}
	east := time.FixedZone("EST", -5*3600)
	opens, closes := time.Date(2027, 1, 6, 0, 0, 0, 0, east), time.Date(2027, 1, 9, 0, 0, 0, 0, east)
	n := newNightRig(t, flags[0][1], opens.Add(-time.Second), "", "")
	a := n.on(1, "Ada", 0)
	state := func() map[string]any {
		t.Helper()
		n.drain(a)
		n.send(a, map[string]any{"t": "feat_sync"})
		return kinds(n.drain(a), "feat_state")[0]
	}
	quiet := func(when string) {
		t.Helper()
		b, _ := json.Marshal(state())
		n.send(a, map[string]any{"t": "feat_add", "feat": nightLightsFeat, "n": 1})
		c, _ := json.Marshal(n.drain(a))
		if strings.Contains(string(b), nightLightsFeat) || !strings.Contains(string(c), "not_today") {
			t.Fatalf("%s: %s %s", when, b, c)
		}
	}
	quiet("a second before it opens")
	for _, now := range []time.Time{opens, opens.Add(30 * time.Hour), closes.Add(-time.Second)} {
		n.now = now
		st := state()
		ev, _ := st["event"].(map[string]any)
		if st["feat"] != nightLightsFeat || int64(num(ev["start"])) != opens.UnixMilli() || int64(num(ev["end"])) != closes.UnixMilli() {
			t.Fatalf("%s: %v", now, st)
		}
	}
	n.now = closes
	st := state()
	if _, has := st["event"]; has || st["feat"] == nightLightsFeat {
		t.Fatalf("the second it closes: %v", st)
	}
}

// The night: 04:30 to 05:50 UTC and every four hours. A Firefly counts at night only, once, whoever has it.
func TestOneFireflyCountsOnce(t *testing.T) {
	n := newNightRig(t, nightDates, at("2027-01-06 06:00"), "", "") // day
	a, b := n.on(1, "Ada", 0), n.on(2, "Bo", 0)
	if !n.wild(a, 0) || n.wild(b, 0) {
		t.Fatal("one jar gets it")
	}
	got, fly := n.out(a)
	counted(t, got, 0, "day")
	// By day it stays new: Bo's jar takes it up, and it counts for him after dark.
	if !n.recatch(b, fly) || n.recatch(a, fly) {
		t.Fatal("one jar gets a let-out one")
	}
	n.advance(150 * time.Minute) // 08:30, dusk
	got, _ = n.out(a)
	counted(t, got, 0, "seen") // Ada holds none
	got, fly = n.out(b)
	counted(t, got, 1, "")
	// Out, in, out again, in either jar: nothing more, ever.
	for i := 0; i < 3; i++ {
		for _, cl := range []*Client{a, b} {
			n.advance(time.Minute)
			if !n.recatch(cl, fly) {
				t.Fatal("caught again")
			}
			got, fly = n.out(cl)
			counted(t, got, 0, "seen")
		}
	}
	if n.total() != 1 || n.f.st.Run.idx[1] != nil {
		t.Fatalf("one Firefly, one count: %d", n.total())
	}
	// The page's word is not asked.
	n.send(a, map[string]any{"t": "feat_add", "feat": nightLightsFeat, "n": 50, "id": "fo-abcdefgh"})
	counted(t, kinds(n.drain(a), "feat_counted"), 0, "already")
	// The same frame sent twice (a retry) lets out a second Firefly she does not hold.
	for i := 0; i < 2; i++ {
		if !n.wild(a, 0) || n.wild(a, 0) {
			t.Fatal("the spawner puts out one at a time")
		}
		n.advance(11 * time.Second)
	}
	n.out(a)
	n.out(a)
	got, _ = n.out(a)
	counted(t, got, 0, "seen")
	if n.total() != 3 {
		t.Fatalf("two caught, two counted: %d", n.total())
	}
}

func TestNightLightsKeepsTheNightAndTheMomentAfterIt(t *testing.T) {
	n := newNightRig(t, nightDates, at("2027-01-06 05:40"), "", "")
	a := n.on(1, "Ada", 0)
	for i := 0; i < 4; i++ {
		n.wild(a, i)
	}
	n.now = at("2027-01-06 05:49")
	got, _ := n.out(a)
	counted(t, got, 1, "")
	n.now = at("2027-01-06 05:50").Add(9 * time.Second) // a jar still emptying at dawn
	got, _ = n.out(a)
	counted(t, got, 1, "")
	n.now = at("2027-01-06 05:51")
	got, _ = n.out(a)
	counted(t, got, 0, "day")
	n.now = at("2027-01-06 08:29")
	got, _ = n.out(a)
	counted(t, got, 0, "day")
}

func TestNightLightsPace(t *testing.T) {
	n := newNightRig(t, nightDates, at("2027-01-06 04:50"), "", "")
	a := n.on(1, "Ada", 0)
	n.f.st.Flies = map[int64]int64{1: 500} // as many jars as she likes
	n.now = at("2027-01-06 05:01")
	n.send(a, map[string]any{"t": "feat_sync"})
	n.drain(a)
	n.f.st.Flies = map[int64]int64{1: 500}
	hit := 0
	for i := 0; i < 160; i++ {
		n.now = n.now.Add(300 * time.Millisecond)
		got, _ := n.out(a)
		if len(got) == 1 && num(got[0]["n"]) == 1 {
			hit++
		}
	}
	// 48 seconds: ten jars at once and 7 a minute.
	if hit < 70 || hit > 76 || n.total() != int64(hit) {
		t.Fatalf("ten jars, then a jar a minute: %d of %d", hit, n.total())
	}
	last := n.mod.flies[fireflyTestStreet].List
	if !last[len(last)-1].New {
		t.Fatal("one past the pace is still new, to be caught again")
	}
}

// Jars filled in the days before count, a restart keeps what is held and what is new, and the days' end clears it.
func TestNightLightsThroughARestartToItsReward(t *testing.T) {
	dir := t.TempDir()
	fp, op := filepath.Join(dir, "feats.json"), filepath.Join(dir, "objs.json")
	n := newNightRig(t, nightDates, at("2027-01-05 13:00"), fp, op)
	a := n.on(1, "Ada", 0)
	for i := 0; i < 11; i++ {
		n.wild(a, i) // the ones in reach
	}
	held := n.f.st.Flies[1]
	if held < 2 {
		t.Fatalf("held %d", held)
	}
	if got, _ := n.out(a); len(got) != 0 {
		t.Fatalf("before its days it says nothing: %v", got)
	}
	n.advance(2 * time.Second)
	n.hub.Shutdown()
	n = newNightRig(t, nightDates, at("2027-01-06 05:05"), fp, op)
	if n.f.st.Flies[1] != held-1 {
		t.Fatalf("held through a restart: %v", n.f.st.Flies)
	}
	a = n.on(1, "Ada", 0)
	fly := n.mod.flies[fireflyTestStreet].List[0]
	if !fly.New || !n.recatch(a, fly.N) {
		t.Fatalf("the one let out early is new and is caught again: %+v", fly)
	}
	n.send(a, map[string]any{"t": "feat_sync"})
	n.drain(a)
	var first []map[string]any
	for i := int64(0); i < held; i++ {
		n.now = n.now.Add(time.Second)
		n.req++
		x, y := a.Pos()
		n.send(a, map[string]any{"t": "obj_ffly", "req": n.req, "do": "out", "x": x, "y": y, "fx": x, "fy": y})
		first = append(first, kinds(n.drain(a), "feat_first")...)
	}
	if n.total() != held || len(first) != 1 || first[0]["id"] != "feat-f-100-1" {
		t.Fatalf("all %d count, and the first says so: %d %v", held, n.total(), first)
	}
	// The minimum met: the usual reward, once, under an id of its own.
	n.f.st.Flies = map[int64]int64{1: 60}
	for i := 0; i < 60; i++ {
		n.now = n.now.Add(9 * time.Second)
		n.out(a)
	}
	total := n.total()
	if total < 42 {
		t.Fatalf("the minimum of 42: %d", total)
	}
	n.drain(a)
	n.now = at("2027-01-07 05:00")
	n.advance(time.Second)
	rw := kinds(n.drain(a), "feat_reward")
	if len(rw) != 1 || rw[0]["feat"] != nightLightsFeat || !strings.Contains(rw[0]["id"].(string), "-100-1") || n.led.currants[1] < 170 || len(n.led.calls) != 1 {
		t.Fatalf("the Feat's own reward: %v, %v", rw, n.led.currants)
	}
	if n.f.st.Run.Feat != nightLightsFeat || n.total() != 0 {
		t.Fatal("a second day of it")
	}
	n.f.st.Flies = map[int64]int64{1: 5}
	n.now = at("2027-01-09 05:00")
	n.advance(time.Second)
	if n.f.current().Feat == nightLightsFeat || n.f.st.Flies != nil || n.f.nightEvent() != nil {
		t.Fatalf("over: %s %v", n.f.st.Run.Feat, n.f.st.Flies)
	}
}

// The flag changed in the middle of a day never ends the Feat people are putting into.
func TestNightLightsSwitchedMidDayWaitsForTheNextRun(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "feats.json")
	n := newNightRig(t, "", at("2027-01-06 09:00"), fp, "")
	a := n.on(1, "Ada", 0)
	was := n.f.current().Feat
	n.f.count(n.f.st.Run, 1, "Ada", 3)
	n.advance(2 * time.Second)
	n.hub.Shutdown()
	n = newNightRig(t, nightDates, at("2027-01-06 10:00"), fp, "")
	if r := n.f.current(); r.Feat != was || r.Total != 3 {
		t.Fatalf("on: today's stays: %+v", r)
	}
	n.now = at("2027-01-07 05:00")
	n.advance(time.Second)
	if n.f.current().Feat != nightLightsFeat {
		t.Fatal("and it begins with the next")
	}
	a = n.on(1, "Ada", 0)
	n.wild(a, 0)
	n.advance(2 * time.Second)
	n.hub.Shutdown()
	n = newNightRig(t, "", at("2027-01-07 05:20"), fp, "")
	a = n.on(1, "Ada", 0)
	if got, _ := n.out(a); n.f.current().Feat != nightLightsFeat {
		t.Fatal("off: the day it is on finishes")
	} else {
		counted(t, got, 1, "")
	}
	n.now = at("2027-01-08 05:00")
	n.advance(time.Second)
	if n.f.current().Feat == nightLightsFeat || n.f.st.Flies != nil {
		t.Fatal("and no more after it")
	}
}

// A street already keeping its most Fireflies still counts one, once.
func TestNightLightsOnAFullStreet(t *testing.T) {
	n := newNightRig(t, nightDates, at("2027-01-06 05:05"), "", "")
	a := n.on(1, "Ada", 0)
	n.wild(a, 0)
	sf := &streetFlies{}
	for i := 1; i <= fflyMax; i++ {
		sf.List = append(sf.List, streetFly{N: i})
	}
	sf.Seq = fflyMax
	n.mod.flies[fireflyTestStreet] = sf
	got, fly := n.out(a)
	counted(t, got, 1, "")
	got, _ = n.out(a)
	counted(t, got, 0, "seen")
	if fly != 0 || len(sf.List) != fflyMax {
		t.Fatal("the street keeps no more")
	}
}
