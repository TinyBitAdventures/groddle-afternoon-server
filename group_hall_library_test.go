package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The Library (group_hall_library.go; the game's js/group-hall-library.js, idea I408).

const hsLib = "HALLLIB_692"

// Any built hall starts its Library at level 0, no garden first, and building it leaves the hall's level alone.
func TestHallLibraryIsAnUpgradeBesideTheHall(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallRoomRig(t)
	lib := r.m.t.Jobs["hall692-library"]
	if lib.Kind != "hallup" || lib.Hall != hallJob692 || lib.After != "" || !lib.Side || len(lib.Options) != 1 || lib.Options[0] != "library" || len(lib.Offer) != 1 || lib.Offer[0] != hallStreet692 {
		t.Fatalf("data/projects.json library: %+v", lib)
	}
	if why := r.m.hallUpgradeGate("hall692-library", lib); why != hallUpTextNoHall {
		t.Fatalf("unowned: %q", why)
	}
	hallMembers(r.projRig, map[int64]map[int64]bool{7: {hallGroup1: true}})
	r.hall.members[hallGroup1] = map[int64]bool{7: true}
	ada := r.player(7, "Ada", hallLot692)
	r.ownHall692(ada)
	r.do(ada, map[string]any{"t": "join", "street": hallStreet692, "x": 100, "y": -100})
	drain(ada)
	// Level 0: waits only for its start.
	if _, why := r.m.gate(ada, "hall692-library"); why != hallUpTextStart {
		t.Fatalf("library before its start: %q", why)
	}
	if a := r.startUpgrade("library", http.StatusOK); a["status"] != "started" || a["upgrade"] != "hall692-library" {
		t.Fatalf("start: %v", a)
	}
	if _, why := r.m.gate(ada, "hall692-library"); why != "" {
		t.Fatalf("library started: %q", why)
	}
	r.hub.mu.Lock()
	r.m.row("hall692-library")
	r.hub.mu.Unlock()
	built := r.fill(ada, "hall692-library")
	if row := r.m.st.Jobs["hall692-library"]; row == nil || row.Done <= 0 {
		t.Fatalf("library not built: %+v", row)
	}
	if len(kinds(built, "project_built")) == 0 {
		t.Fatal("no project_built")
	}
	r.hub.mu.Lock()
	libBuilt, on := r.m.libraryBuilt(hallJob692), r.m.upgradeOn(hallStreet692)
	done := r.m.hallUpgradesDone(hallJob692)
	r.hub.mu.Unlock()
	if !libBuilt {
		t.Fatal("libraryBuilt")
	}
	// The hall street's layout is still level 0's: no garden bed, no rocks.
	if on != "" {
		t.Fatalf("the street's layout after the library: %q", on)
	}
	// The charter lists it (hall_upgrades).
	if len(done) != 1 || done[0].ID != "library" || done[0].Job != "hall692-library" {
		t.Fatalf("hall_upgrades: %+v", done)
	}
	// The garden after it still names the street's layout.
	r.startUpgrade("garden", http.StatusOK)
	r.hub.mu.Lock()
	r.m.row("hall692-garden")
	r.hub.mu.Unlock()
	r.fill(ada, "hall692-garden")
	r.hub.mu.Lock()
	on = r.m.upgradeOn(hallStreet692)
	r.hub.mu.Unlock()
	if on != "garden" {
		t.Fatalf("after the garden: %q", on)
	}
}

func (r *hallSocialRig) buildLibrary() {
	r.hub.mu.Lock()
	r.p.st.Jobs["hall692-library"] = &projRow{Done: r.now.UnixMilli()}
	r.hub.mu.Unlock()
}

// The reading room takes the group's members only, once the Library is built; an open house does not open it.
func TestHallLibraryRoomIsTheMembersOnly(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	ada := r.at(hsMember, "Ada", hsLot)
	bo := r.at(hsOther, "Bo", hsLot)
	r.do(ada, map[string]any{"t": "join", "street": hsLib})
	if got := hallErrors(drain(ada), "hall_library"); len(got) != 1 || got[0] != hallTextNoLibrary || ada.Street() != hsLot {
		t.Fatalf("before it is built: %v on %s", got, ada.Street())
	}
	r.buildLibrary()
	r.do(ada, map[string]any{"t": "join", "street": hsLib})
	if ada.Street() != hsLib {
		t.Fatalf("a member goes in: on %s", ada.Street())
	}
	drain(ada)
	r.do(bo, map[string]any{"t": "join", "street": hsLib})
	if got := hallErrors(drain(bo), "hall_members"); len(got) != 1 || got[0] != "Only members of Ada Pals can read in its Library." || bo.Street() != hsLot {
		t.Fatalf("a non-member: %v on %s", got, bo.Street())
	}
	// An open house lets a visitor tour the Library, and closing it walks them out (while members stay).
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(3600_000_000_000).UnixMilli(), "by": "Ada"})
	drain(bo)
	r.do(bo, map[string]any{"t": "join", "street": hsLib})
	if bo.Street() != hsLib {
		t.Fatalf("the open house should let a visitor into the Library: on %s", bo.Street())
	}
	drain(bo)
	drain(ada)
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": 0, "by": "Ada"})
	if got := kinds(drain(bo), "hall_out"); len(got) != 1 || bo.Street() == hsLib {
		t.Fatalf("closing open house should walk visitor out of the Library: %v on %s", got, bo.Street())
	}
	if ada.Street() != hsLib {
		t.Fatalf("member should stay in the Library when open house closes: on %s", ada.Street())
	}
	drain(ada)
	// Ada leaves the group: walked out of the Library.
	r.lists[hsMember] = map[int64]bool{}
	r.hub.mu.Lock()
	r.p.hallRecheck(ada)
	r.hub.mu.Unlock()
	if got := kinds(drain(ada), "hall_out"); len(got) != 1 || ada.Street() == hsLib {
		t.Fatalf("a former member stays in: %v on %s", got, ada.Street())
	}
	// Ill-formed ids are no instance; the Library's are.
	if !moduleInstance(hsLib) || moduleInstance("HALLLIB_") || moduleInstance("HALLLIB_6x2") {
		t.Fatal("moduleInstance HALLLIB_")
	}
}

// A shelving, a taking out or a bay named at the site reaches the Library and the hall street.
func TestHallLibraryNoteReachesTheRoomAndTheStreet(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	r.buildLibrary()
	ada := r.at(hsMember, "Ada", hsLib)
	cy := r.at(3, "Cy", hsHall)
	r.lists[3] = map[int64]bool{hsGroup: true}
	cy = r.at(3, "Cy", hsHall)
	bo := r.at(hsOther, "Bo", hsLot)
	if code := r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "library", "text": "Ada shelved Moss."}); code != http.StatusOK {
		t.Fatalf("hall_note library: %d", code)
	}
	for _, cl := range []*Client{ada, cy} {
		if got := kinds(drain(cl), "hall_library"); len(got) != 1 || got[0]["job"] != hsJob {
			t.Fatalf("%s: %v", cl.Name(), got)
		}
	}
	if len(kinds(drain(bo), "hall_library")) != 0 {
		t.Fatal("the lot street heard the Library")
	}
	// A change to the Library's decor reaches the Library, not the Hall Room.
	r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "decor", "rev": 3, "room": "library"})
	if got := kinds(drain(ada), "hall_decor"); len(got) != 1 || got[0]["room"] != "library" || got[0]["rev"].(float64) != 3 {
		t.Fatalf("library decor: %v", got)
	}
	if len(kinds(drain(cy), "hall_decor")) != 0 {
		t.Fatal("the hall street heard the Library's decor")
	}
	b, _ := json.Marshal(map[string]any{"group": hsGroup, "job": hsJob, "kind": "nope"})
	if code, _ := hallNoteService(r.hub, b); code != http.StatusBadRequest {
		t.Fatalf("unknown kind: %d", code)
	}
}
