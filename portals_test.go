package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// portalRig is a hub with only the portals, a fake clock and timers, and (optionally) the fake
// ledger answering in place.
type portalRig struct {
	t      *testing.T
	hub    *Hub
	mod    *portals
	now    time.Time
	timers []*fakeTimer
	led    *fakeUseLedger
}

func newPortalRig(t *testing.T, withLedger bool) *portalRig {
	t.Helper()
	r := &portalRig{t: t, now: time.UnixMilli(1_800_000_000_000)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.mod = newPortals(h).(*portals); return r.mod }}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &fakeTimer{d: r.now.Sub(time.UnixMilli(0)) + d, fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	if withLedger {
		r.led = newFakeUseLedger()
		r.mod.uses.ledger = r.led
		r.mod.uses.spawn = func(fn func()) { fn() }
		n := 0
		r.mod.uses.newOp = func() string { n++; return fmt.Sprintf("use-%016x", n) }
	}
	return r
}

func (r *portalRig) advance(d time.Duration) {
	r.now = r.now.Add(d)
	for {
		ran := false
		for _, ft := range r.timers {
			if !ft.stopped && ft.d <= r.now.Sub(time.UnixMilli(0)) {
				ft.stopped = true
				ft.fn()
				ran = true
			}
		}
		if !ran {
			return
		}
	}
}

func (r *portalRig) pour(cl *Client, extra map[string]any) map[string]any {
	r.t.Helper()
	x, y := cl.Pos()
	msg := map[string]any{"t": "portal_pour", "street": cl.Street(), "x": x, "y": y, "tag": "d1"}
	for k, v := range extra {
		msg[k] = v
	}
	send(r.hub, cl, msg)
	r.advance(0) // the ledger's answer comes back through h.After(0)
	return lastOf(r.t, cl, "portal_poured")
}

// goTo moves a player to another street (a teleport is a join elsewhere).
func goTo(hub *Hub, cl *Client, street string, x, y float64) {
	send(hub, cl, map[string]any{"t": "join", "street": street, "x": x, "y": y})
}

func doorList(t *testing.T, m map[string]any) []map[string]any {
	t.Helper()
	raw, ok := m["doors"].([]any)
	if !ok {
		t.Fatalf("no doors in %v", m)
	}
	out := []map[string]any{}
	for _, d := range raw {
		out = append(out, d.(map[string]any))
	}
	return out
}

func targetOf(d map[string]any) string {
	tg, ok := d["target"].(map[string]any)
	if !ok {
		return "none"
	}
	return fmt.Sprintf("%v@%v,%v", tg["street"], tg["x"], tg["y"])
}

// #1053: a door poured on a street is the street's: the pourer and everyone there see it, and a player
// arriving later is sent it. The very first door has nowhere to go yet.
func TestADoorIsSeenByEveryoneOnTheStreet(t *testing.T) {
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	bo := r.join(2, "Bo", "GSTREET1", 900, -80)
	frames(bo)
	ok := r.pour(ada, nil)
	door := ok["door"].(map[string]any)
	if ok["ok"] != true || ok["tag"] != "d1" || door["x"].(float64) != 500 || door["y"].(float64) != -80 || targetOf(door) != "none" {
		t.Fatalf("poured %v", ok)
	}
	seen := doorList(t, lastOf(t, bo, "portal_doors"))
	if len(seen) != 1 || seen[0]["id"] != door["id"] {
		t.Fatalf("Bo sees %v", seen)
	}
	cy := r.join(3, "Cy", "GSTREET1", 100, -80)
	if got := doorList(t, lastOf(t, cy, "portal_doors")); len(got) != 1 {
		t.Fatalf("Cy arriving sees %v", got)
	}
	dee := r.join(4, "Dee", "GELSEWHERE", 100, -80)
	noneOf(t, dee, "portal_doors") // nothing to see on a street with no door
}

// One chain for the whole world (groups/portal.js set_active_portal): a new door leads to the last
// door anyone poured, anywhere, and every older door now leads to the new one.
func TestOneChainForTheWholeWorld(t *testing.T) {
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	bo := r.join(2, "Bo", "GSTREET1", 900, -80)
	first := r.pour(ada, nil)["door"].(map[string]any)
	r.advance(portalPourEvery)
	goTo(r.hub, ada, "GSTREET2", 1200, -40)
	frames(bo)
	second := r.pour(ada, nil)["door"].(map[string]any)
	if targetOf(second) != "GSTREET1@500,-80" {
		t.Fatalf("the new door leads to %s", targetOf(second))
	}
	// Bo on street 1 is told door 1 now leads to street 2, where Ada poured.
	got := doorList(t, lastOf(t, bo, "portal_doors"))
	if len(got) != 1 || got[0]["id"] != first["id"] || targetOf(got[0]) != "GSTREET2@1200,-40" {
		t.Fatalf("Bo's door %v", got)
	}
	// A third player's door anywhere joins the same chain: it leads to door 2 and both older doors to it.
	cy := r.join(3, "Cy", "GSTREET3", 300, 0)
	third := r.pour(cy, nil)["door"].(map[string]any)
	if targetOf(third) != "GSTREET2@1200,-40" {
		t.Fatalf("door 3 leads to %s", targetOf(third))
	}
	if got := doorList(t, lastOf(t, bo, "portal_doors")); targetOf(got[0]) != "GSTREET3@300,0" {
		t.Fatalf("door 1 now %v", got)
	}
	if got := doorList(t, lastOf(t, ada, "portal_doors")); targetOf(got[0]) != "GSTREET3@300,0" {
		t.Fatalf("door 2 now %v", got)
	}
	if a, _ := r.hub.ProvidedLocked("portals.active").(func() int64); a() != int64(third["id"].(float64)) {
		t.Fatalf("active %d", a())
	}
}

// A door stays until two more doors have been poured after it, then goes 10 s after it was made
// (or at once when it is older than that): set_active_portal's delete_portal for every door but the
// new one and the one before it.
func TestADoorGoesTenSecondsAfterItWasMadeOnceTwoMoreArePoured(t *testing.T) {
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	bo := r.join(2, "Bo", "GSTREET2", 900, -80)
	r.pour(ada, nil)
	r.advance(3 * time.Second)
	r.pour(bo, nil) // door 2: door 1 is the one before it and stays
	if n := len(r.mod.doors); n != 2 {
		t.Fatalf("%d doors after two pours", n)
	}
	r.advance(time.Hour) // doors stay while nothing more is poured
	if n := len(r.mod.doors); n != 2 {
		t.Fatalf("%d doors an hour on", n)
	}
	cy := r.join(3, "Cy", "GSTREET3", 300, 0)
	frames(ada)
	third := r.pour(cy, nil)["door"].(map[string]any) // door 3: door 1 goes now (made over 10 s ago)
	if got := doorList(t, lastOf(t, ada, "portal_doors")); len(got) != 0 {
		t.Fatalf("door 1 still on street 1: %v", got)
	}
	// A door poured quickly after: door 2 (made over 10 s ago) goes at once on the fourth pour, and the
	// fifth, a second after the fourth, sends door 3 off 10 s after it was made.
	r.advance(time.Second)
	goTo(r.hub, ada, "GSTREET4", 10, 10)
	r.pour(ada, nil) // door 4
	r.advance(0)
	if r.mod.doors[2] != nil {
		t.Fatal("door 2 is still there after the fourth pour")
	}
	r.advance(2 * time.Second)
	goTo(r.hub, bo, "GSTREET5", 20, 20)
	r.pour(bo, nil) // door 5 at about 3 s after door 4; door 3 is about 3 s old
	if r.mod.doors[3] == nil {
		t.Fatal("door 3 went before its 10 s")
	}
	made3 := time.UnixMilli(r.mod.doors[3].Made)
	r.advance(made3.Add(portalDeleteAfter).Sub(r.now) - time.Millisecond)
	if r.mod.doors[3] == nil {
		t.Fatal("door 3 went early")
	}
	r.advance(time.Millisecond)
	if r.mod.doors[3] != nil || r.mod.doors[4] == nil || r.mod.doors[5] == nil {
		t.Fatalf("doors %v", r.mod.doors)
	}
	_ = third
}

// canPour (potion_chris.js 512-526): no pouring in homes, houses, Tower floors, instances or Hell.
func TestNoDoorsInHomesInstancesOrHell(t *testing.T) {
	r := newPortalRig(t, true)
	for i, street := range []string{"HOME_7", "HOUSE_7", "PARTY_3", "CROWNS_9", hellOne, "LA5PPFP86NF2FOS"} {
		id := int64(10 + i)
		r.led.give(id, useDoorDrink, 1)
		cl := r.join(id, "P", street, 100, 100)
		no := r.pour(cl, nil)
		if no["ok"] != false || no["why"] != "where" || no["message"] != portalTextWhere {
			t.Fatalf("%s: %v", street, no)
		}
	}
	if len(r.mod.doors) != 0 || len(r.led.calls) != 0 {
		t.Fatalf("doors %d, ledger calls %v", len(r.mod.doors), r.led.calls)
	}
	// A pour naming another street than the one this server has the player on is refused too.
	ada := r.join(1, "Ada", "GSTREET1", 100, 100)
	if no := r.pour(ada, map[string]any{"street": "GSTREET9"}); no["why"] != "where" {
		t.Fatalf("other street %v", no)
	}
}

// The bottle is the ledger's: each pour uses one through it and the go-ahead carries the ledger's
// word; without a bottle nothing opens and nobody hears of it.
func TestAPourUsesTheBottleThroughTheLedger(t *testing.T) {
	r := newPortalRig(t, true)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	bo := r.join(2, "Bo", "GSTREET1", 900, -80)
	frames(bo)
	no := r.pour(ada, nil)
	if no["ok"] != false || no["why"] != "no_item" || no["message"] != useTextLacks || no["tag"] != "d1" {
		t.Fatalf("no bottle %v", no)
	}
	noneOf(t, bo, "portal_doors")
	r.led.give(1, useDoorDrink, 1)
	r.advance(portalPourEvery)
	ok := r.pour(ada, map[string]any{"tag": "pour-2"})
	use, _ := ok["use"].(map[string]any)
	if ok["ok"] != true || ok["tag"] != "pour-2" || use == nil || use["c"] != useDoorDrink || use["left"].(float64) != 4 {
		t.Fatalf("poured %v", ok)
	}
	if len(r.led.calls) != 2 || r.led.calls[1] != "use-0000000000000002 1 potion_chris" {
		t.Fatalf("ledger calls %v", r.led.calls)
	}
	// One pour a player per 2 s.
	if slow := r.pour(ada, nil); slow["why"] != "slow" {
		t.Fatalf("too soon %v", slow)
	}
}

// The door stands where the game put it (the signpost nudge) only near where this server saw the
// pourer; further off it stands at the pourer's feet. A bad tag is dropped.
func TestTheDoorStandsNearThePourer(t *testing.T) {
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	ok := r.pour(ada, map[string]any{"x": 700, "y": -80, "tag": "bad tag!"})
	d := ok["door"].(map[string]any)
	if d["x"].(float64) != 700 || ok["tag"] != "" {
		t.Fatalf("nudged door %v", ok)
	}
	r.advance(portalPourEvery)
	d = r.pour(ada, map[string]any{"x": 5000, "y": -80})["door"].(map[string]any)
	if d["x"].(float64) != 500 || d["y"].(float64) != -80 {
		t.Fatalf("far door %v", d)
	}
}

// A pourer who leaves the street while the ledger answers gets nothing and the pour is given back.
func TestAPourerWhoLeftMeanwhileGetsNoDoor(t *testing.T) {
	r := newPortalRig(t, true)
	r.led.give(1, useDoorDrink, 1)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	var answer func()
	r.mod.uses.spawn = func(fn func()) { answer = fn }
	send(r.hub, ada, map[string]any{"t": "portal_pour", "street": "GSTREET1", "tag": "d1"})
	goTo(r.hub, ada, "GSTREET2", 0, 0)
	answer()
	r.advance(0)
	no := lastOf(t, ada, "portal_poured")
	if no["ok"] != false || no["why"] != "where" || len(r.mod.doors) != 0 {
		t.Fatalf("left meanwhile %v, doors %d", no, len(r.mod.doors))
	}
}

// The chain and its doors outlive a restart: the newest door, every target, and the doors on their
// way out, which go at their time after the start.
func TestDoorsOutliveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-portals.json")
	portalsFileForTest = path
	t.Cleanup(func() { portalsFileForTest = "" })
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	r.pour(ada, nil)
	r.advance(portalPourEvery)
	goTo(r.hub, ada, "GSTREET2", 100, 0)
	r.pour(ada, nil)
	r.advance(portalPourEvery)
	goTo(r.hub, ada, "GSTREET3", 200, 0)
	r.pour(ada, nil) // door 1 goes 10 s after it was made: about 6 s from now
	r.advance(time.Second)
	r.hub.Shutdown()
	flushStateWrites(path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f portalsFile
	if json.Unmarshal(b, &f) != nil || f.V != 1 || f.Seq != 3 || f.Active != 3 || len(f.Doors) != 3 || f.Doors[0].Gone == 0 {
		t.Fatalf("file %s", b)
	}

	r2 := newPortalRig(t, false)
	r2.now = r.now
	if len(r2.mod.doors) != 3 || r2.mod.active != 3 || r2.mod.seq != 3 {
		t.Fatalf("after the restart: %d doors, active %d, seq %d", len(r2.mod.doors), r2.mod.active, r2.mod.seq)
	}
	bo := r2.join(2, "Bo", "GSTREET1", 0, 0)
	got := doorList(t, lastOf(t, bo, "portal_doors"))
	if len(got) != 1 || targetOf(got[0]) != "GSTREET3@200,0" {
		t.Fatalf("Bo sees %v", got)
	}
	r2.advance(10 * time.Second)
	if r2.mod.doors[1] != nil {
		t.Fatal("door 1 did not go after the restart")
	}
	if got := doorList(t, lastOf(t, bo, "portal_doors")); len(got) != 0 {
		t.Fatalf("Bo still sees %v", got)
	}
	// The next pour goes on from the chain: door 4 leads to door 3.
	cy := r2.join(3, "Cy", "GSTREET4", 0, 0)
	if d := r2.pour(cy, nil)["door"].(map[string]any); d["id"].(float64) != 4 || targetOf(d) != "GSTREET3@200,0" {
		t.Fatalf("door after restart %v", d)
	}
}

// A file that names a door on a street no door may stand on (a home) drops it.
func TestTheFileKeepsOnlyDoorsThatMayStand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-portals.json")
	os.WriteFile(path, []byte(`{"v":1,"seq":9,"active":9,"doors":[{"id":8,"street":"HOME_4","x":1,"y":1,"made":1},{"id":9,"street":"GOK","x":2,"y":2,"made":1,"target":{"street":"HOME_4","x":1,"y":1}}]}`), 0o600)
	portalsFileForTest = path
	t.Cleanup(func() { portalsFileForTest = "" })
	r := newPortalRig(t, false)
	if len(r.mod.doors) != 1 || r.mod.doors[9] == nil || r.mod.doors[9].Target != nil || r.mod.seq != 9 || r.mod.active != 9 {
		t.Fatalf("loaded %v seq %d active %d", r.mod.doors, r.mod.seq, r.mod.active)
	}
}

func (r *portalRig) join(id int64, name, street string, x, y float64) *Client {
	return joinAt(r.hub, id, name, street, x, y)
}

// I1604: going through a door swings it open for everyone else on its street (items/portal.js openDoor
// 66-86), and nowhere else; a door that leads nowhere, is far away or is not there opens for nobody, and
// one player opens at most one a second.
func TestGoingThroughADoorOpensItForTheStreet(t *testing.T) {
	r := newPortalRig(t, false)
	ada := r.join(1, "Ada", "GSTREET1", 500, -80)
	bo := r.join(2, "Bo", "GSTREET1", 2000, -80)
	cy := r.join(3, "Cy", "GSTREET2", 100, 0)
	first := r.pour(ada, nil)["door"].(map[string]any)["id"]
	opens := func(cl *Client, street string, id any) {
		send(r.hub, cl, map[string]any{"t": "portal_open", "street": street, "id": id})
	}
	for _, cl := range []*Client{ada, bo, cy} {
		frames(cl)
	}
	// The world's first door has nowhere to go.
	opens(ada, "GSTREET1", first)
	noneOf(t, bo, "portal_opened")
	// Cy's door on GSTREET2 pairs the two.
	away := r.pour(cy, nil)["door"].(map[string]any)["id"]
	for _, cl := range []*Client{ada, bo, cy} {
		frames(cl)
	}
	opens(ada, "GSTREET1", first)
	if got := lastOf(t, bo, "portal_opened"); got["id"] != first || got["street"] != "GSTREET1" {
		t.Fatalf("Bo sees %v", got)
	}
	noneOf(t, ada, "portal_opened") // their own page opened it already
	noneOf(t, cy, "portal_opened")  // the door they come out of stays shut
	// Again at once: paced. A second later it opens again.
	opens(ada, "GSTREET1", first)
	noneOf(t, bo, "portal_opened")
	r.advance(portalOpenEvery)
	opens(ada, "GSTREET1", first)
	lastOf(t, bo, "portal_opened")
	// Too far off, a door of another street, a frame for another street, no such door.
	r.advance(portalOpenEvery)
	opens(bo, "GSTREET1", first)
	opens(ada, "GSTREET1", away)
	opens(ada, "GSTREET2", first)
	opens(ada, "GSTREET1", 99)
	send(r.hub, ada, map[string]any{"t": "portal_open", "id": "x"})
	for _, cl := range []*Client{ada, bo, cy} {
		noneOf(t, cl, "portal_opened")
	}
	// The chain is as it was: opening moves nothing.
	if len(r.mod.doors) != 2 || r.mod.active != int64(away.(float64)) {
		t.Fatalf("doors %d active %d", len(r.mod.doors), r.mod.active)
	}
	r.hub.Disconnect(ada)
	if len(r.mod.openAt) != 0 {
		t.Fatalf("openAt kept %v", r.mod.openAt)
	}
}
