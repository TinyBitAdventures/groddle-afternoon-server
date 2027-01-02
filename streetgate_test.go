package main

import (
	"testing"
	"time"
)

// Lane tphard (Austin 2026-12-09): the street gate (streetgate.go) refuses a join to a street a
// normal game never offers; each class, the exceptions, and where a refused player stays.

const (
	gateNormal   = "GLI2V0UN7RD1T2J" // Hechey Track, the starter street
	gateNormal2  = "GLI3272LOTD1B1F" // Groddle Forest Junction
	gateClosed   = "GCR101UN0NJ1QPQ" // Middle Arbor: a street project's street, closed in a new world
	gateTemplate = "GA93VBH3H3D38HF" // Gentle Island Exit: a one-player instance (js/private-streets.js)
	gateEvent    = "GHFQOLEIHN63P27" // Radial Heights: a Paradise course, held as an instance (js/location-events.js)
	gateQuest    = "GIFII3UBRFB3KBE" // Breezy, EZ Cookin': a quest room (js/quest-rooms/catalog.js)
)

func newGateRig(t *testing.T) *spaceRig {
	t.Helper()
	saved := streetGateForTest
	streetGateForTest = true
	t.Cleanup(func() { streetGateForTest = saved })
	return newSpaceRig(t, newStreetGate)
}

// gateRefused is whether cl's join to street was refused with the gate's words, cl staying on was.
func gateRefused(t *testing.T, r *spaceRig, cl *Client, street string) bool {
	t.Helper()
	was := cl.Street()
	drain(cl)
	r.now = r.now.Add(time.Second) // past the join rate (hub.go joinBurst)
	r.join(cl, street)
	msgs := drain(cl)
	for _, m := range kinds(msgs, "error") {
		if m["code"] == streetGateCode {
			if m["message"] != "Your teleportation target is unavailable." {
				t.Fatalf("the refusal's words: %v", m)
			}
			if cl.Street() != was {
				t.Fatalf("refused onto %s, the player moved from %q to %q", street, was, cl.Street())
			}
			return true
		}
	}
	if cl.Street() != street {
		t.Fatalf("join %s: neither refused nor there (%v)", street, msgs)
	}
	return false
}

func TestStreetGateTakesTheGamesStreets(t *testing.T) {
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	for _, s := range []string{gateNormal, gateNormal2, "L" + gateNormal[1:]} {
		if gateRefused(t, r, ada, s) {
			t.Fatalf("a street of the index was refused: %s", s)
		}
	}
	// A street still being built is never refused: someone may have stood there before it closed.
	if gateRefused(t, r, ada, gateClosed) {
		t.Fatal("a street project's street was refused")
	}
	if streetRefused[gateClosed] != "" || !streetIndex[gateClosed] {
		t.Fatal("Middle Arbor is an index street, in no refused class")
	}
	// The instances modules gate themselves pass this gate (their own decide).
	for _, s := range []string{"HOME_5", "HOUSE_5", "HOUSE_5_2", "TOWER_5_3", "APT_5", "TREE_5", "PARTY_EV_AABBCCDDEEFF", "PARTY_00000000000000AB", "RACE_ABCDEF0123456789", "CROWNS_AB12", "MAYHEM_AB12", "TRAIN_0123456789ABCDEF", "HALLCLUB_7", "HALL_LDOCV86VHCD245F"} {
		if why := (&streetGate{h: r.hub}).refusal(ada, s); why != "" {
			t.Fatalf("%s refused as %s", s, why)
		}
	}
}

func TestStreetGateRefusesEachClass(t *testing.T) {
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	r.join(ada, gateNormal)
	for name, s := range map[string]string{
		"unknown":                 "GNOTASTREET0001",
		"unknown, not a tsid":     "anywhere",
		"a home with no owner":    "HOME_abc",
		"an instance badly named": "RACE_abc",
		"a hall that is none":     "HALL_LNOTASTREET0001",
		"template":                gateTemplate,
		"template, a held event":  gateEvent,
		"template, its L name":    "L" + gateTemplate[1:],
		"quest":                   gateQuest,
		"party, no space running": moonStreet,
	} {
		if !gateRefused(t, r, ada, s) {
			t.Fatalf("%s (%s) was let in", name, s)
		}
	}
	if ada.Street() != gateNormal {
		t.Fatalf("after the refusals Ada stands on %q", ada.Street())
	}
	// held: a Level Builder zone's street (none ships yet; the class is the table's).
	streetIndex["GZTESTZONE00001"], streetRefused["GZTESTZONE00001"] = true, "held"
	t.Cleanup(func() { delete(streetIndex, "GZTESTZONE00001"); delete(streetRefused, "GZTESTZONE00001") })
	if !gateRefused(t, r, ada, "GZTESTZONE00001") {
		t.Fatal("a held street was let in")
	}
}

func TestStreetGateCountsFromTheGamesData(t *testing.T) {
	n := map[string]int{}
	for _, why := range streetRefused {
		n[why]++
	}
	// tools/build-realtime-streets.mjs: 1570 streets (adding Pasha's Place Treehouses' tall 3100 block, the two blocks of Snowfall Quarter, the street of winter model houses off Snullin Ballin with its four homes, Gregarious Towers' floor 4, the Testers' Lab's Snowfall Quarter and its three model homes, Doon Way Treehouses 1400, Isalan Interval 1500, Tii Street Treehouses 1400, Alakol Estates 1200 & 2200, Marylpole Mount 1300, Mien Evoke 1200, Isalan Interval 1400, Pasha's Place Treehouses 1200, Vuos Bosca Treehouses 1200, Alakol Estates 1100 & 2100, the model homes, Bog Apartments, and Tii Street Treehouses), 34 one-player instances and 10 held events, 5 quest rooms, 3 Tier-4 Weird Door lab rooms, no zone.
	if len(streetIndex) != 1570 || n["lab_home"] != 2 || n["template"] != 44 || n["quest"] != 5 || n["held"] != 0 || n["lab"] != 3 || len(partyTemplates) != 8 {
		t.Fatalf("index %d, refused %v, party templates %d", len(streetIndex), n, len(partyTemplates))
	}
	for _, tpl := range partyTemplates {
		if !streetIndex[tpl.street] || streetRefused[tpl.street] != "" {
			t.Fatalf("party template %s: in the index, refused only by the party rule", tpl.street)
		}
	}
}

func TestStreetGatePartyTemplateOnlyWithItsSpace(t *testing.T) {
	r := newGateRig(t)
	a, b, c := r.connect(1, "Ada"), r.connect(2, "Bo"), r.connect(3, "Cy")
	for _, cl := range []*Client{a, b, c} {
		r.join(cl, gateNormal)
	}
	r.party(a, b)
	drain(a)
	drain(b)
	if !gateRefused(t, r, a, moonStreet) {
		t.Fatal("a party with no space running was let onto the Toxic Moon template")
	}
	r.open(a, "party_pack_toxic_moon")
	if gateRefused(t, r, a, moonStreet) || gateRefused(t, r, b, moonStreet) {
		t.Fatal("the party with its Toxic Moon running was refused its template")
	}
	if !gateRefused(t, r, c, moonStreet) {
		t.Fatal("someone outside the party was let onto the template")
	}
	if !gateRefused(t, r, b, partyTemplates["aquarius"].street) {
		t.Fatal("another template than the party's space was let in")
	}
}

func TestStreetGateNeverRefusesAnAdministrator(t *testing.T) {
	r := newGateRig(t)
	adm := r.hub.Connect(Claims{Sub: 7, Name: "Admin", Adm: true})
	for _, s := range []string{gateTemplate, gateQuest, moonStreet, "GNOTASTREET0001"} {
		if gateRefused(t, r, adm, s) {
			t.Fatalf("an administrator was refused %s", s)
		}
	}
	// The street an administrator's teleport (teleport.go, the site's signed call) sends a player to:
	// that one join, never after.
	bo := r.connect(2, "Bo")
	r.join(bo, gateNormal)
	if !r.hub.Teleport(2, gateTemplate, nil, nil) {
		t.Fatal("Bo is online")
	}
	if gateRefused(t, r, bo, gateTemplate) {
		t.Fatal("the administrator's teleport was refused")
	}
	r.join(bo, gateNormal)
	if !gateRefused(t, r, bo, gateTemplate) {
		t.Fatal("the teleport's pass held for a second join")
	}
	// Teleported to one street, the pass opens no other.
	r.hub.Teleport(2, gateTemplate, nil, nil)
	if !gateRefused(t, r, bo, gateQuest) {
		t.Fatal("the pass opened another street")
	}
}

func TestStreetGateLogsAtALowRate(t *testing.T) {
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	r.join(ada, gateNormal)
	g := &streetGate{h: r.hub, on: true, logged: map[int64]*streetGateNote{}}
	for i := 0; i < 5; i++ {
		g.gate(ada, gateTemplate)
	}
	if n := g.logged[1]; n == nil || n.n != 4 || !n.at.Equal(r.now) {
		t.Fatalf("one line, then four counted: %+v", n)
	}
	r.now = r.now.Add(streetGateLog)
	g.gate(ada, gateTemplate)
	if n := g.logged[1]; n.n != 0 || !n.at.Equal(r.now) {
		t.Fatalf("a minute on, the next line (with the count) and the count starts again: %+v", n)
	}
}

// v0.70.1: the game's home scene keys were refused as unknown on v0.70.0, so a player going between
// house, treehouse and apartment was put back on Hechey Track ("Your teleportation target is unavailable.").
func TestStreetGateTakesTheHomeSceneKeys(t *testing.T) {
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	for _, s := range []string{"RH_HOME_INT", "RH_HOME_EXT", "RH_HOME_APT", "RH_HOME_TREE", "RH_HOME_TOWER", "RH_HOME_TOWER_2", "RH_HOME_FLOOR_1"} {
		if gateRefused(t, r, ada, s) {
			t.Fatalf("a home scene key was refused: %s", s)
		}
	}
	for _, s := range []string{"RH_HOME_", "RH_HOME_int", "RH_HOMEX"} {
		if !gateRefused(t, r, ada, s) {
			t.Fatalf("a malformed home key was let through: %s", s)
		}
	}
}
