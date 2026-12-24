package main

import (
	"testing"
	"time"
)

// waver joins a player at a ledger level with a game that knows the waves (or, w 0, an older one).
func (r *rookRig) waver(id int64, name string, level, w int) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name, Lvl: level})
	sp := r.shrine()
	r.send(cl, map[string]any{"t": "join", "street": rookTestStreet, "x": sp.x, "y": sp.y})
	msg := map[string]any{"t": "rook_sync", "keys": []string{"npc_piggy:0", "npc_piggy:1", "npc_piggy:2", "npc_piggy:3", "npc_piggy:4", "npc_piggy:5", "npc_piggy:6", "npc_piggy:7", "npc_piggy:8", "trant_bean:0"}}
	if w > 0 {
		msg["w"] = w
	}
	r.send(cl, msg)
	r.drain(cl)
	return cl
}

func (r *rookRig) dev(cl *Client, do string) { r.send(cl, map[string]any{"t": "rook_dev", "do": do}) }

func (r *rookRig) downs() map[int64]*rookDown { return r.mod.streets[rookTestStreet].down }

func ids(v any) []int64 {
	out := []int64{}
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, int64(rnum(x)))
	}
	return out
}

// evOf is the last rook event of a type in frames, with the message it came on.
func evOf(frames []map[string]any, typ string) (ev, msg map[string]any) {
	for _, f := range frames {
		if e, _ := f["ev"].(map[string]any); e != nil && e["type"] == typ {
			ev, msg = e, f
		}
	}
	return ev, msg
}

func TestRookWavesHitHalfThenThreeQuartersThenEverything(t *testing.T) {
	r := newRookRig(t, true)
	a := r.waver(1, "Ada", 20, 1)
	r.waver(2, "Bo", 20, 1)
	r.dev(a, "attack")
	for _, c := range []struct {
		roll float64
		hits int
	}{{0.5, 0}, {0.74, 10}, {0.999, 0}} { // the last has nothing left to rook
		r.roll = c.roll
		r.dev(a, "wingbeat")
		ev, _ := evOf(r.drain(a), "wing_beat")
		if hit, _ := ev["hit"].([]any); len(hit) != c.hits {
			t.Fatalf("roll %v hit %v, want %d", c.roll, ev["hit"], c.hits)
		}
	}
	for n, want := range map[int]float64{1: 0.5, 2: 0.75, 3: 1, 9: 1} {
		if got := rookWaveChance(n); got != want {
			t.Fatalf("wave %d: %v", n, got)
		}
	}
}

func TestRookThirdWaveTakesEverythingAndTheFightIsLost(t *testing.T) {
	r := newRookRig(t, true)
	a := r.waver(1, "Ada", 20, 1)
	r.dev(a, "attack")
	r.roll = 0.999
	r.dev(a, "wingbeat")
	r.dev(a, "wingbeat")
	r.drain(a)
	r.dev(a, "wingbeat")
	f := r.drain(a)
	beat, msg := evOf(f, "wing_beat")
	if hit, _ := beat["hit"].([]any); len(hit) != 10 || len(msg["rooked"].(map[string]any)) != 10 {
		t.Fatalf("the third wave hit %v", beat["hit"])
	}
	if ev, _ := evOf(f, "depart"); ev["lost"] != true {
		t.Fatalf("depart %v", ev)
	}
	r.advance(rookDepartClear)
	if s := r.mod.streets[rookTestStreet]; s.attack != nil || len(s.rooked) != 10 {
		t.Fatal("what the lost fight rooked stays rooked")
	}
}

func TestRookKnocksDownOnlyWhoFoughtAtLevelFiveInAGameThatKnows(t *testing.T) {
	r := newRookRig(t, true)
	a := r.waver(1, "Ada", 5, 1)
	b := r.waver(2, "Bo", 4, 1)   // too low
	c := r.waver(3, "Cy", 40, 0)  // an older game
	d := r.waver(4, "Dee", 40, 1) // never touched an orb
	e := r.waver(5, "Ed", 0, 1)   // no level on the ticket
	r.dev(a, "attack")
	for _, cl := range []*Client{a, b, c, e} {
		r.dev(cl, "mark")
	}
	r.roll = 0
	r.drain(a)
	r.dev(a, "wingbeat")
	ev, msg := evOf(r.drain(a), "wing_beat")
	if down := ids(ev["down"]); len(down) != 1 || down[0] != 1 {
		t.Fatalf("down %v", ev["down"])
	}
	if dizzy := ids(ev["dizzy"]); len(dizzy) != 4 || rnum(ev["dizzyFor"]) != 30000 {
		t.Fatalf("dizzy %v for %v", ev["dizzy"], ev["dizzyFor"])
	}
	rows, _ := msg["down"].([]any)
	if len(rows) != 1 || rnum(rows[0].(map[string]any)["in"]) != 10000 || rows[0].(map[string]any)["name"] != "Ada" {
		t.Fatalf("the street hears who is down: %v", msg["down"])
	}
	// Nothing but the wave's usual 20 and 20 is taken, and it wears off by itself.
	for _, y := range rookYous(r.drain(d)) {
		if rnum(y["energy"]) != -20 || rnum(y["mood"]) != -20 {
			t.Fatalf("cost %v", y)
		}
	}
	r.advance(rookDownFor - time.Millisecond)
	if r.downs()[1] == nil {
		t.Fatal("up too soon")
	}
	r.advance(time.Millisecond)
	if ev, msg := evOf(r.drain(a), "up"); r.downs()[1] != nil || rnum(ev["id"]) != 1 || rnum(ev["by"]) != 0 || len(msg["down"].([]any)) != 0 {
		t.Fatalf("up by itself: %v", ev)
	}
	// The mark is spent: the next wave only makes Ada dizzy.
	r.dev(a, "wingbeat")
	if ev, _ := evOf(r.drain(a), "wing_beat"); len(ids(ev["down"])) != 0 {
		t.Fatalf("knocked down without an orb since: %v", ev["down"])
	}
}

func TestRookOrbMarksItsPlayersAndAStunClearsThem(t *testing.T) {
	r := newRookRig(t, true)
	a, b, c := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1), r.waver(3, "Cy", 9, 1)
	r.dev(a, "attack")
	r.send(a, map[string]any{"t": "rook_orb"})
	r.send(b, map[string]any{"t": "rook_orb_join", "by": 1})
	r.advance(rookOrbWindow)
	at := r.mod.streets[rookTestStreet].attack
	if !at.marked[1] || !at.marked[2] || at.marked[3] {
		t.Fatalf("marked %v", at.marked)
	}
	r.dev(c, "stun")
	if len(at.marked) != 0 || at.phase != "stunned" {
		t.Fatalf("a finished stun spares them: %v %s", at.marked, at.phase)
	}
	// A lone orb that nobody joined marks nobody.
	r.advance(rookStunRecovery)
	r.send(a, map[string]any{"t": "rook_orb"})
	r.advance(rookOrbWindow)
	if len(at.marked) != 0 {
		t.Fatalf("a failed orb marked %v", at.marked)
	}
}

func TestRookNeverKnocksDownAPlayerAlone(t *testing.T) {
	r := newRookRig(t, true)
	a := r.waver(1, "Ada", 60, 1)
	r.dev(a, "attack")
	r.roll = 0
	for i := 0; i < 3; i++ {
		r.dev(a, "mark")
		r.dev(a, "wingbeat")
		ev, _ := evOf(r.drain(a), "wing_beat")
		if len(ids(ev["down"])) != 0 || len(ids(ev["dizzy"])) != 1 {
			t.Fatalf("alone, wave %d: %v", i+1, ev)
		}
	}
}

// knocked is a street with player 1 knocked down and player 2 standing by.
func knocked(t *testing.T) (r *rookRig, a, b *Client) {
	t.Helper()
	r = newRookRig(t, true)
	a, b = r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.dev(a, "attack")
	r.dev(a, "mark")
	r.roll = 0
	r.dev(a, "wingbeat")
	r.roll = 0.5
	if r.downs()[1] == nil || r.downs()[2] != nil {
		t.Fatal("setup: Ada down, Bo up")
	}
	r.drain(a)
	r.drain(b)
	return r, a, b
}

func TestRookAFriendHelpsAKnockedDownPlayerUp(t *testing.T) {
	r, a, b := knocked(t)
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	ev, msg := evOf(r.drain(a), "help_start")
	row := msg["down"].([]any)[0].(map[string]any)
	if rnum(ev["by"]) != 2 || row["byName"] != "Bo" || rnum(row["done"]) != 3000 {
		t.Fatalf("help_start %v %v", ev, row)
	}
	// Asking again and again neither hurries it nor starts it over.
	r.advance(2 * time.Second)
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	r.advance(rookHelpFor - 2*time.Second)
	fb := r.drain(b)
	if ev, _ := evOf(fb, "up"); r.downs()[1] != nil || rnum(ev["by"]) != 2 {
		t.Fatalf("up %v", ev)
	}
	if y := rookYous(fb); len(y) != 0 {
		t.Fatalf("helping pays nothing: %v", y)
	}
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	if code := rookLastNo(r.drain(b)); code != "not_down" {
		t.Fatalf("already up: %q", code)
	}
}

func TestRookHelpIsRefusedFromElsewhereFarOffOrOnTheGround(t *testing.T) {
	r, a, b := knocked(t)
	sp := r.shrine()
	// On the ground: not herself, not anyone, and none of the fight's own messages.
	for _, m := range []map[string]any{{"t": "rook_help", "id": 1}, {"t": "rook_orb"}, {"t": "rook_orb_join", "by": 2}, {"t": "rook_strike", "item": "plank", "count": 1},
		{"t": "rook_revive", "key": "npc_piggy:0"}, {"t": "rook_prime"}, {"t": "rook_revive_start", "key": "npc_piggy:0"}, {"t": "rook_hug", "kind": "hug", "key": "npc_piggy:0"}} {
		r.now = r.now.Add(300 * time.Millisecond)
		r.send(a, m)
		if code := rookLastNo(r.drain(a)); code != "down" {
			t.Fatalf("%v while down: %q", m["t"], code)
		}
	}
	// Two at once.
	c := r.waver(3, "Cy", 9, 1)
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	r.send(c, map[string]any{"t": "rook_help", "id": 1})
	if code := rookLastNo(r.drain(c)); code != "busy" {
		t.Fatalf("a second helper: %q", code)
	}
	// The helper walks off before it lands.
	r.hub.mu.Lock()
	b.player.X = sp.x + rookHelpReach + 200
	r.hub.mu.Unlock()
	r.drain(b)
	r.advance(rookHelpFor)
	fb := r.drain(b)
	if ev, _ := evOf(fb, "help_stop"); ev == nil || rookLastNo(fb) != "far" || r.downs()[1] == nil {
		t.Fatalf("a helper who walked off: %v", rookEvs(fb))
	}
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	if code := rookLastNo(r.drain(b)); code != "far" {
		t.Fatalf("out of reach: %q", code)
	}
	// From another street.
	r.send(c, map[string]any{"t": "join", "street": "GCR10157DMK1L0G", "x": sp.x, "y": sp.y})
	r.send(c, map[string]any{"t": "rook_help", "id": 1})
	if code := rookLastNo(r.drain(c)); code != "not_down" || r.downs()[1] == nil {
		t.Fatalf("from another street: %q", code)
	}
	for _, bad := range []any{-1, 99, "x", 1.5} {
		r.now = r.now.Add(time.Second)
		r.send(b, map[string]any{"t": "rook_help", "id": bad})
	}
	if r.downs()[1] == nil {
		t.Fatal("a bad message got her up")
	}
}

func TestRookLeavingOrTheFightEndingGetsEveryoneUp(t *testing.T) {
	sp := func(r *rookRig) rookSpot { return r.shrine() }
	// Another street and back.
	r, a, b := knocked(t)
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	r.send(a, map[string]any{"t": "join", "street": "GCR10157DMK1L0G", "x": 1, "y": 1})
	r.send(a, map[string]any{"t": "join", "street": rookTestStreet, "x": sp(r).x, "y": sp(r).y})
	if len(r.downs()) != 0 {
		t.Fatal("still down after a street change")
	}
	if ev, _ := evOf(r.drain(b), "up"); ev == nil {
		t.Fatal("the street was not told")
	}
	r.advance(time.Minute) // no timer of the old knock down does anything
	// A dropped connection.
	r, a, _ = knocked(t)
	r.hub.Disconnect(a)
	if len(r.downs()) != 0 {
		t.Fatal("still down after a disconnect")
	}
	// The helper drops: the one on the ground still gets up in time.
	r, _, b = knocked(t)
	r.send(b, map[string]any{"t": "rook_help", "id": 1})
	r.hub.Disconnect(b)
	if d := r.downs()[1]; d == nil || d.by != 0 {
		t.Fatalf("the helper left: %+v", d)
	}
	r.advance(rookDownFor)
	if len(r.downs()) != 0 {
		t.Fatal("stuck without the helper")
	}
	// The attack ends.
	r, a, _ = knocked(t)
	r.mod.clear(r.mod.streets[rookTestStreet].attack)
	if len(r.downs()) != 0 {
		t.Fatal("still down after the Rook left")
	}
	if _, msg := evOf(r.drain(a), "clear"); len(msg["down"].([]any)) != 0 {
		t.Fatal("the clear still lists someone down")
	}
}

// stunnedStreet is a stunned Rook whose window is open for kind.
func stunnedStreet(t *testing.T, kind string, players int) (*rookRig, []*Client, *rookAttack) {
	t.Helper()
	r := newRookRig(t, true)
	cls := []*Client{}
	for i := 1; i <= players; i++ {
		cls = append(cls, r.waver(int64(i), string(rune('A'+i)), 9, 1))
	}
	r.dev(cls[0], "attack")
	r.roll = 0
	if kind == "kiss" {
		r.roll = 0.5
	}
	r.dev(cls[0], "stun")
	a := r.mod.streets[rookTestStreet].attack
	if a.phase != "stunned" || a.love.state(r.now) != nil {
		t.Fatalf("stunned, not open yet: %+v", a.love)
	}
	r.advance(rookLoveWaitMin + time.Duration(r.roll*float64(rookLoveWaitMax-rookLoveWaitMin)))
	for _, cl := range cls {
		f := r.drain(cl)
		if ev, msg := evOf(f, "window"); ev["kind"] != kind || rnum(msg["attack"].(map[string]any)["window"].(map[string]any)["in"]) != 10000 {
			t.Fatalf("window %v", ev)
		}
	}
	return r, cls, a
}

func hug(kind, key string) map[string]any {
	return map[string]any{"t": "rook_hug", "kind": kind, "key": key}
}

func TestRookHugsHoldTheStunWithinTheirLimits(t *testing.T) {
	r, cls, a := stunnedStreet(t, "hug", 4)
	ends := a.clockAt
	r.send(cls[0], hug("hug", "npc_piggy:0"))
	f := r.drain(cls[0])
	if y := rookYous(f)["hug"]; rnum(y["energy"]) != -5 || y["xp"] != nil || y["mood"] != nil {
		t.Fatalf("a hug costs the bear's 5 energy and pays nothing: %v", y)
	}
	if ev, msg := evOf(f, "hug"); rnum(ev["add"]) != 5000 || rnum(ev["held"]) != 5000 || !a.clockAt.Equal(ends.Add(5*time.Second)) || rnum(msg["attack"].(map[string]any)["held"]) != 5000 {
		t.Fatalf("hug %v", ev)
	}
	want := func(cl *Client, msg map[string]any, code string) {
		t.Helper()
		r.now = r.now.Add(300 * time.Millisecond) // the rate limit is not what is tested here
		r.drain(cl)
		r.send(cl, msg)
		if got := rookLastNo(r.drain(cl)); got != code {
			t.Fatalf("%v: %q, want %q", msg, got, code)
		}
	}
	want(cls[1], hug("hug", "npc_piggy:0"), "used")
	want(cls[1], hug("kiss", "npc_piggy:1"), "closed")
	want(cls[1], hug("punch", "npc_piggy:1"), "bad")
	want(cls[1], hug("hug", "npc_piggy:77"), "bad") // nothing of that key here
	want(cls[1], hug("hug", "pc:1"), "bad")
	want(cls[0], hug("hug", "npc_piggy:1"), "")
	want(cls[0], hug("hug", "npc_piggy:2"), "")
	want(cls[0], hug("hug", "npc_piggy:3"), "enough")
	r.mod.streets[rookTestStreet].rooked["npc_piggy:8"] = &rookedThing{class: "npc_piggy"}
	want(cls[1], hug("hug", "npc_piggy:8"), "rooked")
	want(cls[1], hug("hug", "npc_piggy:3"), "")
	want(cls[2], hug("hug", "npc_piggy:4"), "")
	want(cls[2], hug("hug", "npc_piggy:5"), "")
	want(cls[3], hug("hug", "npc_piggy:6"), "full")
	if held := a.clockAt.Sub(ends); held != rookLoveMax {
		t.Fatalf("held %v", held)
	}
	// The stun still ends, at that time and no later.
	r.advance(a.clockAt.Sub(r.now) - time.Millisecond)
	if a.phase != "stunned" {
		t.Fatal("ended early")
	}
	r.advance(time.Millisecond)
	if a.phase != "build_up" || a.love.held != 0 {
		t.Fatalf("after the stun: %s %+v", a.phase, a.love)
	}
}

func TestRookKissWindowClosesAndHugsOutsideItDoNothing(t *testing.T) {
	r, cls, a := stunnedStreet(t, "kiss", 1)
	r.send(cls[0], hug("kiss", "trant_bean:0"))
	if y := rookYous(r.drain(cls[0]))["hug"]; rnum(y["energy"]) != -10 {
		t.Fatalf("a kiss costs 10: %v", y)
	}
	r.advance(rookLoveFor)
	f := r.drain(cls[0])
	if ev, msg := evOf(f, "window_end"); ev == nil || msg["attack"].(map[string]any)["window"] != nil {
		t.Fatalf("closed %v", rookEvs(f))
	}
	ends := a.clockAt
	r.send(cls[0], hug("kiss", "npc_piggy:1"))
	if code := rookLastNo(r.drain(cls[0])); code != "closed" || !a.clockAt.Equal(ends) {
		t.Fatalf("after the window: %q", code)
	}
	// Spam: past the rate limit it is only told to slow down.
	for i := 0; i < 50; i++ {
		r.send(cls[0], hug("kiss", "npc_piggy:1"))
	}
	if code := rookLastNo(r.drain(cls[0])); code != "slow_down" || !a.clockAt.Equal(ends) {
		t.Fatalf("spam: %q", code)
	}
}

func TestRookWavesLeaveAWeakTreeStanding(t *testing.T) {
	r := newObjRig(t)
	spot := sharedWorld.streets[defaultStreet]["tree:3"]
	a := r.player(1, "Ada", defaultStreet, spot.x, spot.y)
	for i := 0; i < 8; i++ {
		r.drain(a)
		if !r.mod.rookTree(defaultStreet, "tree:3") {
			t.Fatal("the rooking did not land")
		}
	}
	got := objOf(r.only(a, "objs"), "tree:3")
	if num(got["health"]) != 1 || num(got["fruit"]) != 0 || got["dead"] != nil {
		t.Fatalf("a tree rooked again and again reads %v", got)
	}
}
