package main

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// Root R78 (lane gate1210): v0.70.0's street gate was tested on the game's street index alone and
// refused the game's own home scene keys (RH_HOME_INT ...), so moving between homes put players on
// Hechey Track (#1146, fixed in 22fd37d). This feeds the gate every street id the game can send in a
// join: testdata/game-street-ids.json, written by the game repo's tools/build-realtime-street-ids.mjs
// from the game's own id builders (index streets, home scenes, HOME_/HOUSE_/TOWER_/APT_/TREE_ for
// every floor, HALLCLUB_ rooms, Bureaucratic Hall scenes), and the instance ids this server mints
// itself (PARTY_, RACE_, CROWNS_, MAYHEM_, TRAIN_), made here with each module's own newID.

type gameStreetIDs struct {
	IDs map[string]string `json:"ids"`
}

func readGameStreetIDs(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("testdata/game-street-ids.json")
	if err != nil {
		t.Fatal(err)
	}
	var d gameStreetIDs
	if err := json.Unmarshal(b, &d); err != nil || len(d.IDs) == 0 {
		t.Fatalf("testdata/game-street-ids.json: %v", err)
	}
	return d.IDs
}

// mintedInstanceIDs are the instance streets this server makes, each by its module's own id maker.
func mintedInstanceIDs(t *testing.T, h *Hub) map[string]string {
	t.Helper()
	out := map[string]string{}
	for i := 0; i < 20; i++ {
		ra := newRaces(h).(*races)
		out[raceStreet(ra.newID())] = "race"
		cr := newCrowns(h).(*crowns)
		out[crownsStreet(cr.newID())] = "crowns"
		mm := newMayhem(h).(*mayhem)
		out[mayhemStreet(mm.newID())] = "mayhem"
		sw := newSubway(h).(*subway)
		out["TRAIN_"+sw.newID()] = "train"
		pa := newParties(h).(*parties)
		out[partySpaceStreet+strings.ToUpper(pa.spaces.newID())] = "party space"
	}
	return out
}

func TestStreetGateTakesEveryStreetTheGameSends(t *testing.T) {
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	g := &streetGate{h: r.hub}
	ids := readGameStreetIDs(t)
	n := map[string]int{}
	for _, kind := range ids {
		n[kind]++
	}
	// tools/build-realtime-street-ids.mjs: the index less its 46 refused and 8 Party Space templates,
	// 21 home scene keys (a Quarter lot's rooms with them, #2071) (RH_HOME_EXT, RH_HOME_INT, RH_HOME_APT, RH_HOME_TREE, RH_HOME_MODEL_1 and _99, RH_HOME_FLOOR_1..2,
	// RH_HOME_TOWER and RH_HOME_TOWER_0..9), 72 home ids (3 owners: street, 3 house floors, 10 Tower
	// floors, and an apartment and a treehouse with room 0, 1 and 99, R99, and a model home 1 and 99), 20 hall rooms (10 HALLCLUB_ and 10 HALLLIB_, group_hall_library.go) and
	// 3 Bureaucratic Halls; every quarter block and group hall street must already be in the index (0 left over).
	if n["index"] != len(streetIndex)-len(streetRefused)-len(partyTemplates) || n["home scene"] != 21 || n["home"] != 72 || n["hall room"] != 20 || n["bureaucratic hall"] != 3 || n["quarter"] != 0 || n["group hall"] != 0 {
		t.Fatalf("the game's ids by kind: %v", n)
	}
	for id, kind := range mintedInstanceIDs(t, r.hub) {
		ids[id] = kind
	}
	var refused []string
	for id, kind := range ids {
		if why := g.refusal(ada, id); why != "" {
			refused = append(refused, kind+" "+id+": "+why)
		}
		if kind == "index" && strings.HasPrefix(id, "G") {
			l := "L" + id[1:]
			if why := g.refusal(ada, l); why != "" {
				refused = append(refused, "index-L "+l+": "+why)
			}
		}
	}
	sort.Strings(refused)
	if len(refused) > 0 {
		t.Fatalf("the gate refuses %d street(s) the game sends:\n%s", len(refused), strings.Join(refused, "\n"))
	}
}
