package main

// Re-entry sweep 2026-12-06 (root R3): a result reaches the character whatever happened to the socket
// that asked (a reload, a dropped socket, a second browser), and a per-player limit is the
// character's. Each failed on server v0.65.0 (owe.go, the hub's replace order, feats.go pace).

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// R3 re-entry #A: a Transcendental Radiation cut by a socket drop or a second browser ends on the
// server (left -> finish "street"), and radiate_done goes to ClientLocked(r.by): the OLD socket,
// because hub.Connect/Disconnect run leaveLocked before the new client is in h.clients. The page
// (meditation-feature.js 760-764) is still waiting for that rad and never hears it: the radiator
// paid every burst's mood and energy and loses the end bonus, the meditation seconds and the
// transcendence_5players flag, while the server has already started the 120 s cooldown.
func TestReentryRadiateDoneReachesTheReplacingSocket(t *testing.T) {
	r := newRadRig(t)
	ada := r.player(1, "Ada", "GRAD", 1000)
	bo := r.player(2, "Bo", "GRAD", 1100)
	r.watch(ada, 1, "")
	r.do(ada, map[string]any{"t": "radiate_start"})
	rad := radOne(t, drain(ada), "radiate_started")["rad"].(string)
	drain(bo)
	r.seconds(4)
	drain(ada)

	// Scenario (d): the same character opens a second browser (or the page's reconnect lands
	// before the old socket's read loop noticed it was dead): the new socket replaces the old.
	ada2 := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	r.do(ada2, map[string]any{"t": "join", "street": "GRAD", "x": 1000, "y": 500})
	old := radKind(drain(ada), "radiate_done")
	now := radKind(drain(ada2), "radiate_done")
	if len(now) != 1 || now[0]["rad"] != rad {
		t.Fatalf("the radiation %s ended for the replaced socket (%d radiate_done there), the live socket heard %v", rad, len(old), now)
	}
}

// Scenario (c): the socket drops (phone network, laptop lid), then the page reconnects. The end
// was sent to the dead socket; the reconnect should be told (an owed radiate_done on connect).
func TestReentryRadiateDoneIsOwedAcrossADisconnect(t *testing.T) {
	r := newRadRig(t)
	ada := r.player(1, "Ada", "GRAD", 1000)
	r.player(2, "Bo", "GRAD", 1100)
	r.watch(ada, 1, "")
	r.do(ada, map[string]any{"t": "radiate_start"})
	rad := radOne(t, drain(ada), "radiate_started")["rad"].(string)
	r.seconds(4)
	r.hub.Disconnect(ada)
	r.seconds(2)
	ada2 := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	r.do(ada2, map[string]any{"t": "join", "street": "GRAD", "x": 1000, "y": 500})
	got := radKind(drain(ada2), "radiate_done")
	if len(got) != 1 || got[0]["rad"] != rad {
		t.Fatalf("after a reconnect the page still waits for %s; heard %v", rad, got)
	}
}

// R3 re-entry #B: a new player's Greeter summons ends on the server when they reload or drop
// (greeters.go disconnected -> endSummons, which tells only the greeters). The page took the twig
// and saved twigOwed: true (greeters-feature.js 197-198), and gives it back only on
// greeter_summon_refused or greeter_none, neither of which comes. Glitch kept the summons on the
// location (location.js 3937-4018), so a reload lost nothing. The fixed server tells the newbie's
// next socket that the summons ended unanswered (greeter_none), so the page gives the twig back.
func TestReentryGreeterSummonEndedByAReloadTellsTheNewbie(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	a := r.ready(2, "Ann", "GA")
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	greeterOne(t, drain(a), "greeter_asked")
	drain(newbie)

	// A reload: the old socket closes, the new one connects and joins the same street.
	r.hub.Disconnect(newbie)
	back := r.player(1, "Nia", "")
	r.at(back, "GNEW", 500, -100)
	msgs := drain(back)
	told := len(kinds(msgs, "greeter_none")) + len(kinds(msgs, "greeter_coming")) + len(kinds(msgs, "greeter_summon_refused"))
	if told == 0 && r.g.summons[1] == nil {
		t.Fatalf("the summons ended with the reload and the new page was told nothing (its twig is gone): %v", msgs)
	}
}

// R3 re-entry #C (low impact): the Feats' per-player pace (feats.go 790-792) is page-session state on
// the server: OnDisconnect deletes the buckets (456-457), so each reload refills the burst. The
// Ramble's repeat Qurazy pace is five a game day (location.js:255); a reload buys five more.
func TestReentryFeatPaceSurvivesAReload(t *testing.T) {
	table := featTableForTest(t)
	start := featRunStart(t, table, "qurazy_quoin_collecting")
	r := newFeatRig(t, filepath.Join(t.TempDir(), "feats.json"), nil, start.Add(time.Hour), nil)
	a := r.player(1, "Ada")
	drain(a)
	street := func(i int) string { return fmt.Sprintf("GA5101HF7F%03dQ", i) }
	quoin := func(cl *Client, s string) map[string]any {
		return r.add(cl, "qurazy_quoin_collecting", 9, "act", "quoin", "street", s)
	}
	for i := 0; i < 6; i++ { // first visits: no pace
		quoin(a, street(i))
		r.now = r.now.Add(20 * time.Second)
	}
	r.now = r.now.Add(time.Duration(table.GameDayMs) * time.Millisecond)
	for i := 0; i < 5; i++ {
		quoin(a, street(i))
	}
	if got := quoin(a, street(5)); got["reason"] != "pace" {
		t.Fatalf("the sixth repeat should wait for the pace: %v", got)
	}
	r.hub.Disconnect(a)
	a = r.player(1, "Ada")
	drain(a)
	if got := quoin(a, street(5)); got["reason"] != "pace" {
		t.Fatalf("a reload refilled the pace: the sixth repeat counted %v", got)
	}
}

// A page whose save still owes the twig back asks on coming online (greeter_sync): open while the
// summons runs; ended with no greeter, the twig goes back; taken by a greeter, it was used.
func TestReentryGreeterSyncSaysWhatBecameOfTheSummons(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	r.ready(2, "Ann", "GA")
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	drain(newbie)
	r.do(newbie, map[string]any{"t": "greeter_sync"})
	if m := greeterOne(t, drain(newbie), "greeter_summon_status"); m["open"] != true {
		t.Fatalf("running: %v", m)
	}
	r.hub.Disconnect(newbie)
	back := r.player(1, "Nia", "")
	r.at(back, "GNEW", 500, -100)
	msgs := drain(back)
	none := greeterOne(t, msgs, "greeter_none")
	if none["why"] != "gone" || none["oid"] == nil {
		t.Fatalf("owed greeter_none: %v", none)
	}
	r.do(back, map[string]any{"t": "greeter_sync"})
	if m := greeterOne(t, drain(back), "greeter_summon_status"); m["open"] != false || m["greeted"] != false {
		t.Fatalf("ended: %v", m)
	}
}
