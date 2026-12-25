package main

import (
	"strings"
	"testing"
	"time"
)

// newRookAwayRig is a rig whose server also hears who is away (quoins.go quoin_status).
func newRookAwayRig(t *testing.T) *rookRig { return newRookRig(t, true, newQuoins) }

// status is the page's own word (js/features/shared-quoins-feature.js sendStatus).
func (r *rookRig) status(cl *Client, afk bool) {
	r.send(cl, map[string]any{"t": "quoin_status", "afk": afk, "following": false, "mult": 1})
}

func (r *rookRig) attack() *rookAttack { return r.mod.streets[rookTestStreet].attack }

// loneOrb is cl's orb with nobody joining it; it answers whether the orb struck.
func (r *rookRig) loneOrb(cl *Client) bool {
	r.drain(cl)
	r.send(cl, map[string]any{"t": "rook_orb"})
	r.advance(rookOrbWindow)
	ev, _ := evOf(r.drain(cl), "stun")
	return ev != nil && rnum(ev["damage"]) > 0
}

func awayIDs(t *testing.T, frames []map[string]any) []int64 {
	t.Helper()
	return ids(rookLastAttack(t, frames)["away"])
}

func TestRookALoneFighterBesideAnAwayPlayerStuns(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.status(a, false)
	r.status(b, true)
	r.dev(a, "attack")
	if at := rookLastAttack(t, r.drain(a)); rnum(at["crowd"]) != 1 || rnum(at["maxHealth"]) != 100 {
		t.Fatalf("an away player makes the Rook no stronger: %v", at)
	}
	if !r.loneOrb(a) {
		t.Fatal("the street should join a lone fighter's orb with an away player beside them")
	}
	// Bo back: the source's rule, an orb is only its players.
	r.advance(time.Second)
	r.status(b, false)
	if r.loneOrb(a) {
		t.Fatal("with someone there a lone orb fails")
	}
}

func TestRookGrowsWhenAnAwayPlayerComesBack(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.status(b, true)
	r.dev(a, "attack")
	r.drain(a)
	r.advance(time.Second)
	r.status(b, false)
	f := r.drain(a)
	ev, _ := evOf(f, "crowd")
	at := rookLastAttack(t, f)
	if rnum(ev["crowd"]) != 2 || rnum(at["health"]) != 200 || len(ids(at["away"])) != 0 {
		t.Fatalf("coming back is arriving: %v %v", ev, at)
	}
	// Going away again takes nothing off, and coming back once more adds nothing.
	for i := 0; i < 3; i++ {
		r.advance(time.Second)
		r.status(b, true)
		r.status(b, false)
	}
	if f := r.drain(a); len(f) != 0 || r.attack().maxHealth != 200 {
		t.Fatalf("no strength and no message from toggling: %v, max %d", f, r.attack().maxHealth)
	}
}

func TestRookCountsWhoeverActsWhateverTheyReport(t *testing.T) {
	for _, act := range []map[string]any{
		{"t": "rook_orb"}, {"t": "rook_orb_join", "by": 1}, {"t": "rook_prime"}, {"t": "rook_strike", "item": "plank", "count": 40},
		{"t": "rook_help", "id": 1}, {"t": "rook_hug", "kind": "hug", "key": "npc_piggy:0"},
		{"t": "rook_revive_start", "key": "npc_piggy:0"}, {"t": "rook_revive", "key": "npc_piggy:0"},
	} {
		r := newRookAwayRig(t)
		a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
		r.status(b, true)
		r.dev(a, "attack")
		if r.attack().crowd != 1 {
			t.Fatal("setup: Bo is away")
		}
		r.send(b, act)
		r.status(b, true)
		if r.attack().crowd != 2 {
			t.Fatalf("%v: acting is being there, crowd %d", act["t"], r.attack().crowd)
		}
		r.advance(rookOrbWindow) // whatever orb that began is gone
		if r.loneOrb(a) {
			t.Fatalf("%v: Ada is not alone while Bo fights", act["t"])
		}
	}
}

func TestRookAllAwayIsACrowdOfOne(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.status(a, true)
	r.status(b, true)
	r.dev(a, "attack")
	if at := r.attack(); at.crowd != 1 || at.maxHealth != 100 || at.maxStun != 125 {
		t.Fatalf("crowd %d health %d stun %d", at.crowd, at.maxHealth, at.maxStun)
	}
}

// A page behind another tab has stopped (no frames, so no quoin_status and no going AFK): silence for
// the page's own two minutes is away too, and its next word is coming back.
func TestRookAPageGoneSilentIsAway(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.status(a, false)
	r.status(b, false)
	for i := 0; i < 9; i++ {
		r.advance(15 * time.Second)
		r.status(a, false)
	}
	r.dev(a, "attack")
	f := r.drain(a)
	if at := rookLastAttack(t, f); rnum(at["crowd"]) != 1 || len(awayIDs(t, f)) != 1 || awayIDs(t, f)[0] != 2 {
		t.Fatalf("crowd %v away %v", at["crowd"], at["away"])
	}
	r.status(b, false)
	if r.attack().crowd != 2 {
		t.Fatal("the page is back")
	}
}

func TestRookTellsTheStreetWhoIsAway(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.dev(a, "attack")
	if got := awayIDs(t, r.drain(a)); len(got) != 0 {
		t.Fatalf("a page that never said is there: %v", got)
	}
	r.advance(time.Second)
	r.status(b, true)
	r.advance(15 * time.Second)
	f := r.drain(a)
	if got := awayIDs(t, f); len(got) != 1 || got[0] != 2 || len(rookEvs(f)) != 0 {
		t.Fatalf("away %v events %v", got, rookEvs(f))
	}
	r.advance(time.Minute)
	if f := r.drain(a); strings.Contains(strings.Join(rookEvs(f), ","), "crowd") || len(f) != 0 {
		t.Fatalf("told once: %v", f)
	}
	// The answer to a rook_sync has it too.
	r.send(a, map[string]any{"t": "rook_sync"})
	if got := awayIDs(t, r.drain(a)); len(got) != 1 {
		t.Fatalf("snapshot away %v", got)
	}
}

func TestRookWaveBesideAnAwayPlayer(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.status(b, true)
	r.dev(a, "attack")
	r.dev(a, "mark")
	r.roll = 0
	r.drain(a)
	r.drain(b)
	r.dev(a, "wingbeat")
	ev, _ := evOf(r.drain(a), "wing_beat")
	if len(ids(ev["down"])) != 0 || len(ids(ev["dizzy"])) != 2 {
		t.Fatalf("nobody there to help Ada up, so she is only dizzy: %v", ev)
	}
	// The away player is struck as before.
	if y := rookYous(r.drain(b))["wing_beat"]; rnum(y["energy"]) != -20 || rnum(y["mood"]) != -20 {
		t.Fatalf("Bo's share %v", y)
	}
}

func TestRookAKnockedDownPlayerIsThere(t *testing.T) {
	r := newRookAwayRig(t)
	a, b := r.waver(1, "Ada", 9, 1), r.waver(2, "Bo", 9, 1)
	r.dev(a, "attack")
	r.dev(b, "mark")
	r.roll = 0
	r.dev(a, "wingbeat")
	if r.downs()[2] == nil {
		t.Fatal("setup: Bo down")
	}
	r.status(b, true)
	r.drain(a)
	r.send(a, map[string]any{"t": "rook_sync", "w": 1})
	if got := awayIDs(t, r.drain(a)); len(got) != 0 {
		t.Fatalf("down is not away: %v", got)
	}
	r.dev(a, "mark")
	r.dev(a, "wingbeat")
	if r.downs()[1] == nil {
		t.Fatal("Ada is not alone beside a knocked down player")
	}
}
