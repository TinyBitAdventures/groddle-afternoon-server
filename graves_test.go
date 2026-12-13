package main

import (
	"testing"
	"time"
)

// G1022 (#505): a croak's grave is the street's, and another player may mourn or celebrate it once.

type graveRig struct {
	t      *testing.T
	hub    *Hub
	now    time.Time
	timers []*toyTimer
}

func newGraveRig(t *testing.T) *graveRig {
	t.Helper()
	r := &graveRig{t: t, now: time.Unix(1_800_000_000, 0)}
	saved := modules
	modules = []moduleFactory{newGraves}
	t.Cleanup(func() { modules = saved })
	r.hub = NewHub(func() time.Time { return r.now })
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		ft := &toyTimer{at: r.now.Add(d), fn: fn}
		r.timers = append(r.timers, ft)
		return func() bool { ft.stopped = true; return true }
	}
	return r
}

func (r *graveRig) advance(d time.Duration) {
	end := r.now.Add(d)
	for _, ft := range r.timers {
		if !ft.stopped && !ft.at.After(end) {
			ft.stopped = true
			r.now = ft.at
			ft.fn()
		}
	}
	r.now = end
}

func (r *graveRig) croak(cl *Client, street string) {
	send(r.hub, cl, map[string]any{"t": "grave_set", "croak": 1, "street": street, "x": 120, "y": -80, "giant": "alph", "age": 0, "state": "none"})
	send(r.hub, cl, map[string]any{"t": "join", "street": hellOne, "x": 0, "y": 0})
}

func TestGraveIsSeenAndMournedOnceByAnotherPlayer(t *testing.T) {
	r := newGraveRig(t)
	ada := joinAt(r.hub, 1, "Ada", "GA1", 120, 0)
	bo := joinAt(r.hub, 2, "Bo", "GA1", 300, 0)
	cy := joinAt(r.hub, 3, "Cy", "GA1", 400, 0)
	drain(ada)
	drain(bo)
	drain(cy)
	r.croak(ada, "GA1")
	if g := one(t, drain(bo), "grave")["grave"].(map[string]any); g["name"] != "Ada" || g["state"] != "none" || g["giant"] != "alph" || g["owner"] != float64(1) {
		t.Fatalf("Bo sees Ada's grave appear: %v", g)
	}
	drain(ada)
	drain(cy)

	// A late arrival is sent the street's graves.
	dee := joinAt(r.hub, 4, "Dee", "GA1", 0, 0)
	if list := one(t, drain(dee), "graves")["graves"].([]any); len(list) != 1 {
		t.Fatalf("Dee: %v", list)
	}

	send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
	done := one(t, drain(bo), "grave_done")
	if done["ok"] != true || done["favor"] != float64(graveFavor) || done["name"] != "Ada" || done["giant"] != "alph" {
		t.Fatalf("Bo mourned: %v", done)
	}
	if m := one(t, drain(ada), "grave_mourned"); m["by"] != "Bo" || m["verb"] != "mourn" || m["croak"] != float64(1) {
		t.Fatalf("Ada is told (recognizeDeath): %v", m)
	}
	if g := one(t, drain(cy), "grave")["grave"].(map[string]any); g["state"] != "mourn" || g["by"] != "Bo" {
		t.Fatalf("the street sees it mourned: %v", g)
	}

	// The first wins: the source's two refusals.
	send(r.hub, cy, map[string]any{"t": "grave_act", "owner": 1, "verb": "celebrate"})
	if d := one(t, drain(cy), "grave_done"); d["ok"] != false || d["text"] != graveTextOther {
		t.Fatalf("Cy: %v", d)
	}
	send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
	if d := one(t, drain(bo), "grave_done"); d["ok"] != false || d["text"] != graveTextSelf {
		t.Fatalf("Bo again: %v", d)
	}
	if len(kinds(drain(ada), "grave_mourned")) != 0 {
		t.Fatal("one recognition a grave")
	}
}

func TestGraveRules(t *testing.T) {
	r := newGraveRig(t)
	ada := joinAt(r.hub, 1, "Ada", "GA1", 120, 0)
	bo := joinAt(r.hub, 2, "Bo", "GA2", 0, 0)
	r.croak(ada, "GA1")
	drain(bo)

	// Only from the grave's street.
	send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
	if d := one(t, drain(bo), "grave_done"); d["ok"] != false {
		t.Fatalf("from another street: %v", d)
	}
	// A living player elsewhere places no grave; nor one in Naraka, a place they never stood in, or
	// a home scene key (nobody else's).
	send(r.hub, bo, map[string]any{"t": "grave_set", "croak": 1, "street": "GA1", "x": 0, "y": 0})
	send(r.hub, bo, map[string]any{"t": "grave_set", "croak": 1, "street": "GA2", "x": 0, "y": 0})
	dead := joinAt(r.hub, 3, "Cy", hellOne, 0, 0)
	send(r.hub, dead, map[string]any{"t": "grave_set", "croak": 1, "street": hellOne, "x": 0, "y": 0})
	send(r.hub, dead, map[string]any{"t": "grave_set", "croak": 1, "street": "HOME_9", "x": 0, "y": 0})
	send(r.hub, dead, map[string]any{"t": "grave_set", "croak": 1, "street": "RH_HOME_EXT", "x": 0, "y": 0})
	cy := joinAt(r.hub, 4, "Dee", "GA2", 0, 0)
	if list := one(t, drain(cy), "graves")["graves"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "Bo" {
		t.Fatalf("GA2 has only the grave Bo set standing there: %v", list)
	}
	ga1 := joinAt(r.hub, 6, "Fay", "GA1", 0, 0)
	if list := one(t, drain(ga1), "graves")["graves"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "Ada" {
		t.Fatalf("GA1 has Ada's only: %v", list)
	}

	// A generic Giant's grave gives no favor (graveside_marker.js 68).
	send(r.hub, bo, map[string]any{"t": "join", "street": "GA1", "x": 0, "y": 0})
	eve := joinAt(r.hub, 5, "Eve", "GA3", 0, 0)
	send(r.hub, eve, map[string]any{"t": "grave_set", "croak": 2, "street": "GA3", "x": 0, "y": 0, "giant": "nobody"})
	send(r.hub, eve, map[string]any{"t": "join", "street": hellOne})
	send(r.hub, cy, map[string]any{"t": "join", "street": "GA3"})
	drain(cy)
	send(r.hub, cy, map[string]any{"t": "grave_act", "owner": 5, "verb": "celebrate"})
	if d := one(t, drain(cy), "grave_done"); d["ok"] != true || d["favor"] != float64(0) || d["giant"] != "generic" {
		t.Fatalf("generic: %v", d)
	}
}

func TestGraveOwnerAliveOfflineAndTime(t *testing.T) {
	r := newGraveRig(t)
	ada := joinAt(r.hub, 1, "Ada", "GA1", 120, 0)
	bo := joinAt(r.hub, 2, "Bo", "GA1", 0, 0)
	r.croak(ada, "GA1")
	drain(bo)

	// Offline: the recognition waits for the next connect (player.js 200-204).
	r.hub.Disconnect(ada)
	send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "celebrate"})
	if d := one(t, drain(bo), "grave_done"); d["ok"] != true {
		t.Fatalf("offline owner's grave: %v", d)
	}
	ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	m := one(t, drain(ada), "grave_mourned")
	if m["by"] != "Bo" || m["verb"] != "celebrate" {
		t.Fatalf("at login: %v", m)
	}
	// Owed (owe.go): a page that never saved it hears it again; once acked, never again.
	r.hub.Disconnect(ada)
	ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	if len(kinds(drain(ada), "grave_mourned")) != 1 {
		t.Fatal("not acked: again at the next connect")
	}
	send(r.hub, ada, map[string]any{"t": "owed_ack", "id": m["oid"]})
	r.hub.Disconnect(ada)
	ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	if len(kinds(drain(ada), "grave_mourned")) != 0 {
		t.Fatal("once")
	}

	// A reconnect while dead keeps the croak's grave and its state.
	send(r.hub, ada, map[string]any{"t": "grave_set", "croak": 1, "street": "GA1", "x": 120, "y": -80, "giant": "alph", "age": 60000, "state": "none"})
	send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
	if d := one(t, drain(bo), "grave_done"); d["text"] != graveTextSelf {
		t.Fatalf("still recognized: %v", d)
	}

	// Alive again: walking onto a street outside Naraka takes the grave away.
	send(r.hub, ada, map[string]any{"t": "join", "street": "GA9"})
	if g := one(t, drain(bo), "grave_gone"); g["owner"] != float64(1) {
		t.Fatalf("gone: %v", g)
	}

	// A new croak: the grave goes 60 minutes after it (onFade + onDisappear), and the owner's own
	// state (a solo companion mourned first) closes it.
	send(r.hub, ada, map[string]any{"t": "join", "street": "GA1"})
	r.croak(ada, "GA1")
	drain(bo)
	send(r.hub, ada, map[string]any{"t": "grave_set", "croak": 1, "street": "GA1", "x": 120, "y": -80, "state": "mourn", "by": "Amp"})
	if g := one(t, drain(bo), "grave")["grave"].(map[string]any); g["state"] != "mourn" || g["by"] != "Amp" {
		t.Fatalf("closed by the owner's game: %v", g)
	}
	r.advance(graveLife)
	one(t, drain(bo), "grave_gone")
	send(r.hub, bo, map[string]any{"t": "join", "street": "GA1"})
	if len(kinds(drain(bo), "graves")) != 0 {
		t.Fatal("expired: no graves to list")
	}

	// Resurrected (grave_clear), and a grave whose owner is alive though the clear never came.
	send(r.hub, ada, map[string]any{"t": "join", "street": "GA1"})
	r.croak(ada, "GA1")
	drain(bo)
	send(r.hub, ada, map[string]any{"t": "grave_clear"})
	one(t, drain(bo), "grave_gone")
}

// R3 (2026-12-13): croak() 1305 puts the marker on whatever location you are on, home exterior
// included: every place others can be in with you takes a grave, under the key it is joined by.
func TestGraveInSharedPlaces(t *testing.T) {
	for _, place := range []string{"HOME_1", "HOME_2", "HOUSE_1", "HOUSE_1_1", "HOUSE_1_2", "TOWER_1_0", "TOWER_1_3", "APT_1", "TREE_1", "PARTY_AB12", "HALLCLUB_5", "HALLLIB_5", "RACE_R1", "CROWNS_C1", "MAYHEM_M1", "TRAIN_T1", "HALL_LDOCV86VHCD245F"} {
		t.Run(place, func(t *testing.T) {
			r := newGraveRig(t)
			ada := joinAt(r.hub, 1, "Ada", place, 120, 0)
			bo := joinAt(r.hub, 2, "Bo", place, 300, 0)
			out := joinAt(r.hub, 3, "Cy", "GA1", 0, 0)
			drain(ada)
			drain(bo)
			r.croak(ada, place)
			if m := one(t, drain(bo), "grave"); m["street"] != place || m["grave"].(map[string]any)["name"] != "Ada" {
				t.Fatalf("Bo sees Ada's grave in %s: %v", place, m)
			}
			// Another place with the same tail is not this one (no L/G prefix swap for a place).
			if len(kinds(drain(out), "grave")) != 0 {
				t.Fatal("only the place's players")
			}
			send(r.hub, out, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
			if d := one(t, drain(out), "grave_done"); d["ok"] != false {
				t.Fatalf("from elsewhere: %v", d)
			}
			dee := joinAt(r.hub, 4, "Dee", place, 0, 0)
			if list := one(t, drain(dee), "graves")["graves"].([]any); len(list) != 1 {
				t.Fatalf("an arrival is sent the place's graves: %v", list)
			}
			send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
			if d := one(t, drain(bo), "grave_done"); d["ok"] != true || d["favor"] != float64(graveFavor) {
				t.Fatalf("Bo mourned: %v", d)
			}
			if m := one(t, drain(ada), "grave_mourned"); m["by"] != "Bo" {
				t.Fatalf("Ada is told: %v", m)
			}
			// Alive again (back from Naraka): the grave goes (resurrect 1338).
			send(r.hub, ada, map[string]any{"t": "join", "street": place})
			one(t, drain(bo), "grave_gone")
		})
	}
}

func TestGravePlaceFromNaraka(t *testing.T) {
	r := newGraveRig(t)
	// The set waited on a reconnect: the place last joined is taken from Naraka.
	ada := joinAt(r.hub, 1, "Ada", "APT_2", 0, 0)
	send(r.hub, ada, map[string]any{"t": "join", "street": hellOne})
	send(r.hub, ada, map[string]any{"t": "grave_set", "croak": 1, "street": "APT_2", "x": 5, "y": 0})
	bo := joinAt(r.hub, 2, "Bo", "APT_2", 0, 0)
	if list := one(t, drain(bo), "graves")["graves"].([]any); len(list) != 1 {
		t.Fatalf("the last place: %v", list)
	}
	// Your own home is yours from anywhere in Naraka (a restart forgot the grave); another's, never stood in, is not.
	cy := joinAt(r.hub, 3, "Cy", "GA1", 0, 0)
	send(r.hub, cy, map[string]any{"t": "join", "street": hellOne})
	send(r.hub, cy, map[string]any{"t": "grave_set", "croak": 1, "street": "PARTY_X1", "x": 0, "y": 0})
	send(r.hub, cy, map[string]any{"t": "grave_set", "croak": 1, "street": "HOUSE_2", "x": 0, "y": 0})
	send(r.hub, cy, map[string]any{"t": "grave_set", "croak": 1, "street": "TOWER_3_1", "x": 0, "y": 0})
	send(r.hub, bo, map[string]any{"t": "join", "street": "TOWER_3_1"})
	if list := one(t, drain(bo), "graves")["graves"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "Cy" {
		t.Fatalf("Cy's own Tower floor: %v", list)
	}
	for _, s := range []string{"PARTY_X1", "HOUSE_2"} {
		send(r.hub, bo, map[string]any{"t": "join", "street": s})
		if len(kinds(drain(bo), "graves")) != 0 {
			t.Fatalf("%s: no grave", s)
		}
	}
	// Malformed keys are no place.
	for _, s := range []string{"HOME_0", "HOME_x", "TOWER_3", "PARTY_", "FOO_1", "RH_HOME_INT"} {
		if graveStreetOK(s) {
			t.Fatalf("%s accepted", s)
		}
	}
}

// A croak at home: the page names its home scene (RH_HOME_EXT) on the way to Naraka. The grave stays,
// and the owner there is still dead; a scene is no place to set one from or remember.
func TestGraveHomeSceneOnTheWayToNaraka(t *testing.T) {
	r := newGraveRig(t)
	ada := joinAt(r.hub, 1, "Ada", "HOME_1", 120, 0)
	bo := joinAt(r.hub, 2, "Bo", "HOME_1", 300, 0)
	send(r.hub, ada, map[string]any{"t": "grave_set", "croak": 1, "street": "HOME_1", "x": 120, "y": -80, "giant": "alph", "age": 0, "state": "none"})
	send(r.hub, ada, map[string]any{"t": "join", "street": "RH_HOME_EXT"})
	drain(bo)
	send(r.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "celebrate"})
	if d := one(t, drain(bo), "grave_done"); d["ok"] != true {
		t.Fatalf("the grave stayed and its owner is still dead: %v", d)
	}
	// A visitor's croak whose set waited: the place before the scene is still the one taken from Naraka.
	cy := joinAt(r.hub, 3, "Cy", "HOME_9", 0, 0)
	send(r.hub, cy, map[string]any{"t": "join", "street": "RH_HOME_EXT"})
	send(r.hub, cy, map[string]any{"t": "join", "street": hellOne})
	send(r.hub, cy, map[string]any{"t": "grave_set", "croak": 1, "street": "HOME_9", "x": 0, "y": 0})
	send(r.hub, bo, map[string]any{"t": "join", "street": "HOME_9"})
	if list := one(t, drain(bo), "graves")["graves"].([]any); len(list) != 1 || list[0].(map[string]any)["name"] != "Cy" {
		t.Fatalf("HOME_9: %v", list)
	}
}

// R3: a restart (a deploy) keeps the graves and the last places (-graves-file): a visitor's croak in
// someone's home is still there to mourn, its hour still counted from the croak.
func TestGravesKeptAcrossARestart(t *testing.T) {
	gravesFileForTest = t.TempDir() + "/graves.json"
	t.Cleanup(func() { gravesFileForTest = "" })
	r := newGraveRig(t)
	ada := joinAt(r.hub, 1, "Ada", "HOME_9", 120, 0)
	r.croak(ada, "HOME_9")
	r.advance(10 * time.Minute)
	flushStateWrites(gravesFileForTest)

	r2 := newGraveRig(t)
	r2.now = r.now
	bo := joinAt(r2.hub, 2, "Bo", "HOME_9", 0, 0)
	list := one(t, drain(bo), "graves")["graves"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["name"] != "Ada" || list[0].(map[string]any)["age"] != float64((10*time.Minute).Milliseconds()) {
		t.Fatalf("after the restart: %v", list)
	}
	// The owner's resend from Naraka is the same croak (kept), and the place is still theirs to name.
	ada = joinAt(r2.hub, 1, "Ada", hellOne, 0, 0)
	send(r2.hub, ada, map[string]any{"t": "grave_set", "croak": 1, "street": "HOME_9", "x": 120, "y": -80})
	send(r2.hub, bo, map[string]any{"t": "grave_act", "owner": 1, "verb": "mourn"})
	if d := one(t, drain(bo), "grave_done"); d["ok"] != true {
		t.Fatalf("mourned after the restart: %v", d)
	}
	// Its hour runs from the croak: 50 more minutes and it is gone.
	r2.advance(50 * time.Minute)
	one(t, drain(bo), "grave_gone")
}
