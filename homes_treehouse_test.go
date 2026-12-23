package main

import (
	"strconv"
	"testing"
	"time"
)

// The owner's treehouse (Austin 2026-12-06): TREE_<owner> keeps the house's door, keys and
// permissions. The owner, a holder of the house's key, or one let in at the treehouse's door goes in;
// the door is on the treehouse block where the owner holds a lot (quarter.heldOn gives the kind).

// atTreeDoor stands cl on the treehouse block where owner holds lot 1105, at its door.
func (r *homesRig) atTreeDoor(cl *Client, owner int64) {
	r.quart.kinds[treeBlock] = "treehouse"
	r.quart.held[treeBlock+"#"+strconv.FormatInt(owner, 10)] = 1105
	r.join(cl, treeBlock)
	drain(cl)
}

func TestTreehouseOwnerReadsOnlyTreeStreets(t *testing.T) {
	for street, want := range map[string]int64{"TREE_7": 7, "TREE_07": 0, "TREE_": 0, "TREE_x": 0, "APT_7": 0, "HOUSE_7": 0} {
		if got := treehouseOwner(street); got != want {
			t.Fatalf("treehouseOwner(%q) = %d, want %d", street, got, want)
		}
	}
	if o, house := doorOwner("TREE_7"); o != 7 || !house || placeOf("TREE_7") != placeTreehouse || treehouseStreet(7, 0) != "TREE_7" {
		t.Fatal("the treehouse keeps the house's door rules")
	}
	if o, _ := homeOwner("TREE_7"); o != 0 {
		t.Fatal("the treehouse is no home street for drops, machines or summons")
	}
}

// The house's key opens the treehouse; an apartment key does not; nothing else does but the owner's word.
func TestTheHousesKeyOpensTheTreehouse(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy, di := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy"), r.connect(13, "Di")
	r.join(ada, "TREE_7")
	if f := drain(ada); f[0]["t"] != "street" {
		t.Fatalf("the owner walks in: %v", f)
	}
	r.join(di, "TREE_7")
	if got := buddyKinds(drain(di)); got != "error:home_private" {
		t.Fatalf("no pass: %s", got)
	}
	r.placePass(bo, 7, "Ada", false, true)
	r.placePass(cy, 7, "Ada", true, false)
	r.join(bo, "TREE_7")
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("an apartment key does not open the treehouse: %s", got)
	}
	r.join(cy, "TREE_7")
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("a house key opens the treehouse: %v", f)
	}
	if f := kinds(drain(ada), "home_entered"); len(f) != 1 || f[0]["text"] != "Cy just entered your treehouse." {
		t.Fatalf("the owner hears a key-holder come in: %v", f)
	}
	// A house key knocking at the treehouse's door is told to go in.
	r.atTreeDoor(cy, 7)
	r.do(cy, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(cy), "home_open"); f["why"] != "key" || f["at"] != placeTreehouse {
		t.Fatalf("open: %v", f)
	}
	// The house key taken back walks its holder out of the treehouse too.
	r.join(cy, "TREE_7")
	drain(cy)
	drain(ada)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 11, placeHouse, false)})
	frames := drain(cy)
	if o := kinds(frames, "home_out"); len(o) != 1 || o[0]["at"] != placeTreehouse || o[0]["why"] != "revoked" || cy.Street() != "" {
		t.Fatalf("Cy walks out: %v (%q)", frames, cy.Street())
	}
}

// A knock on the treehouse block reaches the owner standing in the treehouse; yes opens the treehouse only.
func TestAKnockAtTheTreehouseDoor(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	// Nowhere near a door of Ada's.
	r.join(bo, treeBlock)
	drain(bo)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "door" {
		t.Fatalf("no lot of Ada's here: %v", f)
	}
	// Ada is on her home street, not in her treehouse: away.
	r.join(ada, home(7))
	drain(ada)
	r.now = r.now.Add(homeKnockEvery)
	r.atTreeDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("the owner is not in the treehouse: %v", f)
	}
	if f := drain(ada); len(f) != 0 {
		t.Fatalf("nothing reaches Ada: %v", f)
	}
	// In her treehouse, she hears it.
	r.join(ada, "TREE_7")
	drain(ada)
	r.now = r.now.Add(homeKnockEvery)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	if f := only(t, drain(ada), "home_knocked"); f["text"] != "Bo is knocking on your door and would like to enter your treehouse..." || f["at"] != placeTreehouse {
		t.Fatalf("the treehouse's knock: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	f := only(t, drain(bo), "home_let_in")
	if f["at"] != placeTreehouse || f["text"] != "Ada has let you into their treehouse." || insideClaims(t, f["inside"].(string)).At != placeTreehouse {
		t.Fatalf("let in: %v", f)
	}
	r.join(bo, house(7))
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("the treehouse's let-in does not open the house: %s", got)
	}
	r.join(bo, "APT_7")
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("nor the apartment: %s", got)
	}
	r.join(bo, "TREE_7")
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("let into the treehouse: %v", f)
	}
	// A fresh pass while let in carries the treehouse's proof.
	r.now = r.now.Add(homePassEvery * 2)
	r.pass(bo, 7, "Ada", false)
	if ok := only(t, drain(bo), "home_pass_ok"); ok["inside"] != nil || ok["insideTree"] == nil || insideClaims(t, ok["insideTree"].(string)).At != placeTreehouse {
		t.Fatalf("insideTree: %v", ok)
	}
	// Knocking again from inside: already let in.
	r.now = r.now.Add(homeKnockEvery)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_open"); f["why"] != "let_in" || f["at"] != placeTreehouse {
		t.Fatalf("open: %v", f)
	}
}

// The owner going offline walks keyless visitors out of the treehouse; the house's key-holders stay.
func TestTheTreehouseOwnerGoingOfflineWalksKeylessVisitorsOut(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "TREE_7")
	drain(ada)
	r.pass(bo, 7, "Ada", false)
	r.pass(cy, 7, "Ada", true)
	drain(bo)
	drain(cy)
	r.atTreeDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	drain(bo)
	r.join(bo, "TREE_7")
	r.join(cy, "TREE_7")
	drain(bo)
	drain(cy)
	r.hub.Disconnect(ada)
	if o := kinds(drain(bo), "home_out"); len(o) != 1 || o[0]["at"] != placeTreehouse || o[0]["why"] != "owner_left" || bo.Street() != "" {
		t.Fatalf("Bo walks out: %v (%q)", o, bo.Street())
	}
	if cy.Street() != "TREE_7" {
		t.Fatalf("Cy has the house key and stays: %q", cy.Street())
	}
}

// Giving the treehouse up walks everyone but the house's key-holders out ("gone") and takes no key.
func TestGivingUpTheTreehouseWalksVisitorsOutAndKeepsTheKeys(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "TREE_7")
	drain(ada)
	r.pass(bo, 7, "Ada", false)
	r.pass(cy, 7, "Ada", true)
	drain(bo)
	drain(cy)
	r.atTreeDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	drain(bo)
	r.join(bo, "TREE_7")
	r.join(cy, "TREE_7")
	drain(bo)
	drain(cy)
	drain(ada)
	r.now = r.now.Add(time.Minute)
	gone := r.hub.ProvidedLocked("homes.treehouseGone").(func(int64, int, bool))
	gone(7, 0, true)
	if o := kinds(drain(bo), "home_out"); len(o) != 1 || o[0]["at"] != placeTreehouse || o[0]["why"] != "gone" || bo.Street() != "" {
		t.Fatalf("Bo walks out: %v (%q)", o, bo.Street())
	}
	if f := drain(cy); len(kinds(f, "home_out"))+len(kinds(f, "home_key")) != 0 || cy.Street() != "TREE_7" {
		t.Fatalf("Cy keeps the house key and stays: %v (%q)", f, cy.Street())
	}
	if ada.Street() != "TREE_7" {
		t.Fatal("the owner stays where she is")
	}
	// The let-in went with it.
	r.join(bo, "TREE_7")
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("Bo's let-in is gone: %s", got)
	}
	r.now = r.now.Add(homePassEvery * 2)
	r.pass(cy, 7, "Ada", true)
	if ok := only(t, drain(cy), "home_pass_ok"); ok["key"] != true {
		t.Fatalf("the house key stays: %v", ok)
	}
}
