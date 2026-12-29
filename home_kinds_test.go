package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Every home on its own (Austin 2026-12-26: "Every house needs a unique key and spaces. Doing something in one
// house shouldn't affect the other house."; the plan own-a-model-home, section K4, the server's half): for every
// kind of the table and its first room, 1, 2 and 99, each name this server keeps a home by is its own and reads
// back to it, and an unknown kind is refused, never read as another.

// The cabinets' numbers as they are in players' saves.
const (
	apartmentBoxUIDBase = 100_000_000
	treehouseBoxUIDBase = 200_000_000
	modelBoxUIDBase     = 300_000_000
	lotBoxUIDBase       = 400_000_000
)

type homeAt struct {
	kind string
	room int
}

// everyHome is each kind with its first room, 1, 2 and 99.
func everyHome() []homeAt {
	out := []homeAt{}
	for name, k := range homeKinds.Kinds {
		if !k.Rooms {
			out = append(out, homeAt{name, 0})
			continue
		}
		rooms := []int{k.FirstRoom, 1, 2, homeRoomMax}
		slices.Sort(rooms)
		for _, n := range slices.Compact(rooms) {
			out = append(out, homeAt{name, n})
		}
	}
	return out
}

func TestHomeKindsMatrix(t *testing.T) {
	homes := everyHome()
	if len(homes) != 1+4+4+3+3 {
		t.Fatalf("a kind was added: say here how many homes the matrix has, and read section K for it: %v", homes)
	}
	owner := map[string]map[string]homeAt{} // what kind of name -> the name -> its home
	own := func(what, name string, at homeAt) {
		t.Helper()
		if name == "" {
			t.Errorf("%s of %v: none", what, at)
			return
		}
		if owner[what] == nil {
			owner[what] = map[string]homeAt{}
		}
		if other, taken := owner[what][name]; taken {
			t.Errorf("%s %q is %v's and %v's", what, name, other, at)
		}
		owner[what][name] = at
	}
	for _, at := range homes {
		k := homeKindOf(at.kind)
		// The place (door setting, let-in, key: rows 21 to 23).
		place := placeName(at.kind, at.room)
		own("place", place, at)
		if kind, room := placeParse(place); kind != at.kind || room != at.room || !validPlace(place) {
			t.Errorf("%s reads back as %s %d", place, kind, room)
		}
		// The street: who may join it (28), whose it is and what place it is (21, 22), drops (8), the radio (20),
		// where a friend is told to be (29), whether a game starts there (40).
		street := homeRoomStreet(at.kind, 7, at.room)
		own("street", street, at)
		if o, house := doorOwner(street); o != 7 || !house || placeOf(street) != place {
			t.Errorf("%s reads back as %d's %q", street, o, placeOf(street))
		}
		if !moduleInstance(street) || !streetRe.MatchString(street) || dropFloatHomeOwner(street) != 7 || listenHomeOwner(street) != 7 || !gravePlaceOwn(street, 7) {
			t.Errorf("%s: join %v, drops %d, radio %d", street, moduleInstance(street), dropFloatHomeOwner(street), listenHomeOwner(street))
		}
		if !crownsPrivate(street) || !mayhemPrivate(street) {
			t.Errorf("%s: a challenge can start in it", street)
		}
		if s := accessStreets(7, place); len(s) == 0 || s[0] != street {
			t.Errorf("%s: its door is %v", place, s)
		}
		if shown := shownStreet(&Client{street: street}); at.kind != placeHouse && shown != homeRoomStreet(at.kind, 7, k.FirstRoom) {
			t.Errorf("%s is shown as %q", street, shown)
		}
		// Its key's kind, for a pass from before each home had its own (23).
		if place != keyPlace(place) && (&homePass{key: true, aptKey: true, keys: map[string]bool{}}).keyFor(place) {
			t.Errorf("%s opens to a pass that names no key", place)
		}
		if p := (&homePass{keys: map[string]bool{place: true}}); !p.keyFor(place) {
			t.Errorf("%s: its own key", place)
		} else {
			for _, other := range homes {
				if other != at && p.keyFor(placeName(other.kind, other.room)) {
					t.Errorf("%s's key opens %v", place, other)
				}
			}
		}
		// What is in it (13, 15) and its gardens (12).
		thing := "b:"
		if k.Rooms {
			thing = k.Things
			if at.room > 0 {
				thing += strconv.Itoa(at.room)
			}
			thing += ":"
		}
		for _, id := range []string{thing + "a3", thing + "patch:0"} {
			own("thing", id, at)
			if s, away := yardPlaceStreet(id, 7); s != street || away == "" || away == yardTextAway || away == yardTextBad {
				t.Errorf("%s is at %q (%q)", id, s, away)
			}
			if yardOwnersPatch("plot", id, "dig") != (at.kind != placeHouse && at.kind != placeLot) {
				t.Errorf("%s: whose Patch to dig", id)
			}
		}
		if !yardAnimalRe.MatchString(thing+"a3") || !yardPlotRe.MatchString(thing+"patch:0") {
			t.Errorf("%s names nothing", thing)
		}
		for yard := range k.Yards {
			if at.room > 0 {
				yard += ":" + strconv.Itoa(at.room)
			}
			own("yard", yard, at)
			if kind, room := homeYardOf(yard); kind != at.kind || room != at.room {
				t.Errorf("%s is in %s %d", yard, kind, room)
			}
			want := ""
			if at.room > 0 || at.kind == placeTreehouse {
				want = street
			}
			if got := tendRoomStreet(7, yard); got != want {
				t.Errorf("%s is told at %q", yard, got)
			}
		}
		// Its cabinets' numbers, first and last (9).
		last := homeKinds.RoomBoxes - 1
		for _, id := range []int64{1, last} {
			uid := k.Boxes + int64(at.room)*homeKinds.RoomBoxes + id
			own("cabinet", strconv.FormatInt(uid, 10), at)
			if got := cabinetStreet(7, uid); got != street {
				t.Errorf("cabinet %d of %s is at %q", uid, place, got)
			}
			if away := cabinetAway(uid); away == cabTextBad || (away == cabTextAway) != (at.kind == placeHouse || at.kind == placeLot) {
				t.Errorf("cabinet %d of %s: %q", uid, place, away)
			}
		}
		// The words name it.
		if text := homeLockedText(place); text != "That "+k.Noun+" is locked." {
			t.Errorf("%s: %q", place, text)
		}
		if at.kind != placeHouse {
			if kind := quarterSlot(at.kind); kind == "" || !slices.Contains(quarterKinds, at.kind) || homeRoom(at.kind, at.room) != at.room {
				t.Errorf("%s: slot %q, room %d", place, kind, homeRoom(at.kind, at.room))
			}
		}
	}
}

// The names homes have today, as they stand in saves, journals and older games: none may move.
func TestTodaysHomeNamesStand(t *testing.T) {
	for _, c := range []struct {
		kind          string
		room          int
		place, street string
		uid           int64
	}{
		{"house", 0, "house", "HOUSE_7", 5},
		{"apartment", 0, "apartment", "APT_7", 100_000_005}, {"apartment", 1, "apartment:1", "APT_7_1", 101_000_005}, {"apartment", 99, "apartment:99", "APT_7_99", 199_000_005},
		{"treehouse", 0, "treehouse", "TREE_7", 200_000_005}, {"treehouse", 1, "treehouse:1", "TREE_7_1", 201_000_005}, {"treehouse", 99, "treehouse:99", "TREE_7_99", 299_000_005},
		{"model", 1, "model:1", "MODEL_7_1", 301_000_005}, {"model", 99, "model:99", "MODEL_7_99", 399_000_005},
		{"lot", 1, "lot:1", "LOT_7_1", 401_000_005}, {"lot", 99, "lot:99", "LOT_7_99", 499_000_005},
	} {
		if p, s := placeName(c.kind, c.room), homeRoomStreet(c.kind, 7, c.room); p != c.place || s != c.street || cabinetStreet(7, c.uid) != c.street {
			t.Errorf("%+v: %q %q %q", c, p, s, cabinetStreet(7, c.uid))
		}
	}
	for id, street := range map[string]string{"a1": "HOME_7", "b:a1": "HOUSE_7", "p:a1": "APT_7", "p2:a1": "APT_7_2", "t:a1": "TREE_7", "t2:a1": "TREE_7_2", "m2:a1": "MODEL_7_2", "l2:a1": "LOT_7_2"} {
		if got, _ := yardPlaceStreet(id, 7); got != street {
			t.Errorf("%s: %q, want %q", id, got, street)
		}
	}
	for kind, slot := range map[string]string{"lot": "lot", "apartment": "apartment", "treehouse": "treehouse", "model": "lot", "house": "", "boat": ""} {
		if got := quarterSlot(kind); got != slot {
			t.Errorf("%s takes the slot %q, want %q", kind, got, slot)
		}
	}
}

// A bare MODEL_7 is no home, nor is a kind the table has not: nothing answers with the house, a treehouse or a lot.
func TestAnUnknownHomeIsRefused(t *testing.T) {
	for _, street := range []string{"MODEL_7", "MODEL_7_0", "MODEL_7_01", "MODEL_7_100", "MODEL_7_1_1", "MODEL_07_1", "MODEL_0_1", "MODEL_", "MODEL__1", "model_7_1", "MODELS_7_1", "LOT_7", "LOT_7_0", "LOT_7_100", "BOAT_7", "BOAT_7_1", "GMODEL_7_1"} {
		if o, house := doorOwner(street); o != 0 || house || placeOf(street) != "" || moduleInstance(street) {
			t.Errorf("%s: %d's %q", street, o, placeOf(street))
		}
		if dropFloatHomeOwner(street) != 0 || listenHomeOwner(street) != 0 || gravePlaceOwn(street, 7) {
			t.Errorf("%s is somebody's home", street)
		}
		if g := (&streetGate{on: true}); g.refusal(nil, street) != "unknown" {
			t.Errorf("%s: a player may join it", street)
		}
	}
	if !crownsPrivate("MODEL_7") || !mayhemPrivate("MODEL_7") {
		t.Error("nor does a game start on a street that only looks like one")
	}
	for _, place := range []string{"model", "model:0", "model:01", "model:100", "model:", "model:1:1", "models:1", "boat", "boat:1", "lot", "lot:0", "lot:100", ""} {
		if kind, room := placeParse(place); kind != "" || room != 0 || validPlace(place) || keyPlace(place) != "" || accessStreets(7, place) != nil {
			t.Errorf("%q: %s %d %v", place, kind, room, accessStreets(7, place))
		}
		if (&homePass{key: true, aptKey: true}).keyFor(place) || (&homePass{key: true, aptKey: true, keys: map[string]bool{"house": true}}).keyFor(place) {
			t.Errorf("a key opens %q", place)
		}
	}
	for _, at := range []homeAt{{"model", 0}, {"model", 100}, {"model", -1}, {"boat", 0}, {"boat", 1}, {"lot", 0}, {"house", 1}, {"apartment", 100}, {"treehouse", -1}, {"", 0}} {
		if p, s := placeName(at.kind, at.room), homeRoomStreet(at.kind, 7, at.room); p != "" || s != "" {
			t.Errorf("%v: %q %q", at, p, s)
		}
	}
	for _, id := range []string{"m:a3", "m0:a3", "m01:a3", "m100:a3", "m1:b:a3", "x:a3", "x1:a3", "M1:a3", "b1:a3"} {
		if yardAnimalRe.MatchString(id) {
			t.Errorf("%q is an animal", id)
		}
	}
	for _, yard := range []string{"model", "model:0", "model:100", "deck", "deck:1", "tree:0", "street", "street:1", "back:1", ""} {
		if kind, room := homeYardOf(yard); kind != "" || room != 0 || tendRoomStreet(7, yard) != "" {
			t.Errorf("%q is in %s %d", yard, kind, room)
		}
	}
	// Model/lot room 0's numbers, piece ID 0 in any room, past room 99's, a Tower floor's, and past every kind's.
	for _, uid := range []int64{apartmentBoxUIDBase, treehouseBoxUIDBase, modelBoxUIDBase, modelBoxUIDBase + 5, modelBoxUIDBase + 999_999, lotBoxUIDBase, lotBoxUIDBase + 5, lotBoxUIDBase + 1_000_000, 500_000_000, 500_000_005, 3_000_005, 1 << 62} {
		if s := cabinetStreet(7, uid); s != "" {
			t.Errorf("cabinet %d is at %q", uid, s)
		}
	}
}

// The table itself: one that would let two homes share a name does not load, and the shipped one is the game's.
func TestHomeKindsTableIsRefusedWhenTwoHomesWouldShareAName(t *testing.T) {
	if _, err := parseHomeKinds(homeKindsJSON); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{`"realtime": "MODEL_"`, `"realtime": "TREE_"`}, {`"realtime": "MODEL_"`, `"realtime": "HOME_"`}, {`"realtime": "MODEL_"`, `"realtime": "MODEL"`}, {`"realtime": "MODEL_"`, `"realtime": "APT_M_"`},
		{`"things": "m"`, `"things": "t"`}, {`"things": "m"`, `"things": ""`}, {`"boxes": 300000000`, `"boxes": 200000000`}, {`"boxes": 300000000`, `"boxes": 250000000`}, {`"boxes": 300000000`, `"boxes": 0`},
		{`"model": "m"`, `"tree": "m"`}, {`"roomMax": 99`, `"roomMax": 100`}, {`"house": {`, `"cave": {`},
	} {
		raw := strings.Replace(string(homeKindsJSON), c[0], c[1], 1)
		if raw == string(homeKindsJSON) {
			t.Fatalf("%s is not in the table", c[0])
		}
		if _, err := parseHomeKinds([]byte(raw)); err == nil {
			t.Errorf("%s: loads", c[1])
		}
	}
	// Every block the server ships has a kind it knows (a new kind's data needs its server first).
	q := &quarter{data: parseQuarterData(quartersJSON)}
	for street := range q.data.Streets {
		if q.kindOf(street) == "" {
			t.Errorf("%s: kind %q", street, q.data.Streets[street].Kind)
		}
	}
}

// —— Model homes ——

// modelFixture is two streets of model homes, made up (the real ones wait: the plan's WAITING_QUARTERS), and one
// street of a kind nobody knows.
func modelFixture() quarterData {
	return quarterData{Streets: map[string]quarterBlockData{
		modelLarge:  {Label: "Test Estates, 1100", Kind: "model", Lots: []int{1116, 1138}, ParentLabel: "Test Cleft", QuarterLabel: "Test Estates"},
		modelMedium: {Label: "Test Estates, 2100", Kind: "model", Lots: []int{2112, 2125}},
		boatStreet:  {Label: "Test Boats", Kind: "boat", Lots: []int{5}},
	}}
}

const (
	modelLarge  = "GTESTMODEL1100"
	modelMedium = "GTESTMODEL2100"
	boatStreet  = "GTESTBOATS"
	modelLocked = "That estate is locked."
)

func modelRow(street string, lot, room int) quarterRow {
	return quarterRow{Street: street, Lot: lot, Owner: 7, Name: "Ada", Room: room}
}

// aLot is one Quarter lot of the shipped data.
func aLot(t *testing.T, r *roomsRig) (string, int) {
	t.Helper()
	streets := []string{}
	for street, b := range r.q.data.Streets {
		if b.Kind == quarterKindLot && !r.q.closedBlock(street) {
			streets = append(streets, street)
		}
	}
	slices.Sort(streets)
	return streets[0], r.q.data.Streets[streets[0]].Lots[0]
}

// Claimed, a model home is room 1 of its kind; the owner and nobody else goes in until a knock at its own door.
func TestAModelHomesDoorIsItsOwn(t *testing.T) {
	r := newRoomsRig(t, treeRow(1105, 1))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	for i, at := range []struct {
		street string
		lot    int
	}{{modelLarge, 1138}, {modelMedium, 2112}} {
		r.in(ada, at.street)
		r.ask(ada, map[string]any{"t": "quarter_claim", "lot": at.lot})
		if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "settled" || f["room"] != float64(i+1) {
			t.Fatalf("claim %d: %v", i, f)
		}
	}
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	r.shut(bo, "MODEL_7_1", modelLocked)
	// Ada is in the medium (room 2): a knock at the large finds nobody.
	r.in(ada, "MODEL_7_2")
	r.in(bo, modelLarge)
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 1138})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("the large: %v", f)
	}
	r.in(bo, modelMedium)
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 2112})
	only(t, drain(bo), "home_knock_sent")
	if f := only(t, drain(ada), "home_knocked"); f["at"] != "model:2" || f["text"] != "Bo is knocking on your door and would like to enter your estate..." {
		t.Fatalf("the knock: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	if f := only(t, drain(bo), "home_let_in"); f["at"] != "model:2" || f["text"] != "Ada has let you into their estate." || insideClaims(t, f["inside"].(string)).At != "model:2" {
		t.Fatalf("let in: %v", f)
	}
	r.in(bo, "MODEL_7_2")
	r.shut(bo, "MODEL_7_1", modelLocked)
	r.shut(bo, "TREE_7_1", "That treehouse is locked.")
	r.shut(bo, "HOUSE_7", "That house is locked.")
	r.shut(bo, "MODEL_7_3", modelLocked) // no such home
	r.now = r.now.Add(homePassEvery * 2)
	r.pass(bo, 7, "Ada", false)
	if rooms, _ := only(t, drain(bo), "home_pass_ok")["insideRooms"].(map[string]any); len(rooms) != 1 || insideClaims(t, rooms["model:2"].(string)).At != "model:2" {
		t.Fatalf("the let-in lasts, for that place alone: %v", rooms)
	}
	// The owner gone, he is outside.
	r.in(bo, "MODEL_7_2")
	r.hub.Disconnect(ada)
	if f := only(t, kinds(drain(bo), "home_out"), "home_out"); f["at"] != "model:2" || f["why"] != "owner_left" || bo.Street() != "" {
		t.Fatalf("out: %v", f)
	}
}

// A model home's key opens it alone, and no key of the kinds before it opens one, whatever pass or journal says so.
func TestAModelHomesKeyIsItsOwn(t *testing.T) {
	r := newRoomsRig(t, modelRow(modelLarge, 1116, 1), modelRow(modelMedium, 2112, 2), apt(210, 1), treeRow(1105, 1))
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.in(ada, "HOME_7")
	// An older site's pass: every key it knows, and an older one's tell.
	r.placePass(cy, 7, "Ada", true, true)
	r.shut(cy, "MODEL_7_1", modelLocked)
	r.in(cy, "TREE_7_1")
	r.hand(bo, r.keysToken(9, 1, placeHouse, "apartment:1", "treehouse:1", "model", "model:0"))
	r.shut(bo, "MODEL_7_1", modelLocked)
	// Given.
	r.tellKey(ada, r.keyProofOne(9, "model:1", true))
	if f := only(t, drain(bo), "home_key"); f["at"] != "model" || f["place"] != "model:1" || f["on"] != true || f["text"] != "Ada sent you a key to their estate! (Keys can be found at your Magic Rock.)" {
		t.Fatalf("given: %v", f)
	}
	drain(ada)
	r.in(bo, "MODEL_7_1")
	if f := only(t, drain(ada), "home_entered"); f["text"] != "Bo just entered your estate." {
		t.Fatalf("Ada hears it: %v", f)
	}
	r.shut(bo, "MODEL_7_2", modelLocked)
	all := r.keysToken(9, 1, placeHouse, "apartment:1", "treehouse:1", "model:1")
	r.hand(bo, all)
	// The house's key and the apartments' taken back as an older site tells it: the model home's stays.
	r.now = r.now.Add(time.Second)
	r.tellKey(ada, r.placeKeyProof(7, 9, placeHouse, false))
	r.tellKey(ada, r.placeKeyProof(7, 9, placeApartment, false))
	if f := drain(bo); len(kinds(f, "home_out")) != 0 || bo.Street() != "MODEL_7_1" {
		t.Fatalf("Bo stays: %v", f)
	}
	if ok := r.hand(bo, all); len(ok["keys"].([]any)) != 1 || ok["keys"].([]any)[0] != "model:1" {
		t.Fatalf("the pass from before: %v", ok)
	}
	// Its own taken back, from a holder whose pass knows kinds only too: their house key is not touched.
	r.in(cy, "HOUSE_7")
	r.tellKey(ada, r.keyProofOne(11, "model:1", false))
	r.tellKey(ada, r.keyProofOne(9, "model:1", false))
	if f := only(t, kinds(drain(bo), "home_out"), "home_out"); f["at"] != "model:1" || f["why"] != "revoked" {
		t.Fatalf("Bo out: %v", f)
	}
	r.shut(bo, "MODEL_7_1", modelLocked)
	r.in(cy, "APT_7_1")
	r.in(cy, "HOUSE_7")
	if ok := r.hand(bo, all); len(ok["keys"].([]any)) != 0 {
		t.Fatalf("nothing left: %v", ok)
	}
	// No proof is about every model home, nor about a bare one.
	drain(ada)
	for _, bad := range []string{r.placeKeyProof(7, 9, "model", true), r.placeKeyProof(7, 9, "model:1", true), r.keyProofOne(9, "model", true), r.keyProofOne(9, "boat:1", true)} {
		r.tellKey(ada, bad)
		if got := buddyKinds(drain(ada)); got != "error:homes" {
			t.Fatalf("no such key: %s", got)
		}
	}
}

// Its door setting is its own, from the owner's socket and from the site.
func TestAModelHomesDoorSettingIsItsOwn(t *testing.T) {
	r := newRoomsRig(t, modelRow(modelLarge, 1116, 1), modelRow(modelMedium, 2112, 2))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.passWith(bo, 7, false, map[string]string{"model:1": accessOpen, "model": accessOpen, "model:0": accessOpen})
	drain(bo)
	r.in(bo, "MODEL_7_1")
	r.shut(bo, "MODEL_7_2", modelLocked)
	r.shut(bo, "HOUSE_7", "That house is locked.")
	r.in(bo, "MODEL_7_1")
	r.now = r.now.Add(time.Second)
	r.tellAccess(ada, "model:1", accessLocked)
	if f := only(t, drain(bo), "home_out"); f["at"] != "model:1" || f["why"] != "locked" {
		t.Fatalf("locked: %v", f)
	}
	push := func(at string) int {
		body, _ := json.Marshal(map[string]any{"owner": 7, "at": at, "access": accessOpen})
		code, _ := adminHomeAccess(r.hub, body)
		return code
	}
	r.now = r.now.Add(time.Second)
	if push("model") != http.StatusBadRequest || push("boat:1") != http.StatusBadRequest || push("model:2") != http.StatusOK || r.m.accessOf(7, "model:2", nil) != accessOpen || r.m.accessOf(7, "model:1", nil) != accessLocked {
		t.Fatal("the site's own push")
	}
}

// Sold with people inside: guest and key-holder are sent out, its keys and let-ins end, a waiting knock is over,
// and every other home of the owner's is as it was. The next home with its number starts clean.
func TestSellingAModelHomeWithPeopleInside(t *testing.T) {
	r := newRoomsRig(t, modelRow(modelLarge, 1116, 1), modelRow(modelMedium, 2112, 2), apt(210, 0), treeRow(1105, 0))
	ada, guest, key, knocker := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy"), r.connect(13, "Di")
	others := map[*Client]string{r.connect(21, "Ed"): "MODEL_7_2", r.connect(22, "Fi"): "APT_7", r.connect(23, "Gu"): "TREE_7", r.connect(24, "Hy"): "HOUSE_7"}
	holds := func(cl *Client, places ...string) string {
		return signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": 7, "name": "Ada", "key": 0, "aptKey": 0, "keys": append([]string{}, places...), "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
	}
	for cl, street := range others {
		r.hand(cl, holds(cl, placeOf(street)))
		r.in(cl, street)
	}
	r.hand(guest, holds(guest))
	r.hand(knocker, holds(knocker))
	old := holds(key, "model:1", "model:2")
	r.hand(key, old)
	r.letInto(guest, ada, modelLarge, 1116, "MODEL_7_1")
	r.in(guest, "MODEL_7_1")
	r.in(key, "MODEL_7_1")
	r.in(knocker, modelLarge)
	r.ask(knocker, map[string]any{"t": "home_knock", "owner": 7, "lot": 1116})
	for _, cl := range []*Client{ada, guest, key, knocker} {
		drain(cl)
	}
	for cl := range others {
		drain(cl)
	}
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "model", "street": modelLarge, "lot": 1116})
	f := drain(ada)
	if a := pick(t, f, "quarter_released"); a["status"] != "settled" {
		t.Fatalf("sold: %v", a)
	}
	pick(t, f, "home_knock_over")
	for _, cl := range []*Client{guest, key} {
		f := drain(cl)
		if o := kinds(f, "home_out"); len(o) != 1 || o[0]["at"] != "model:1" || o[0]["why"] != "gone" || cl.Street() != "" {
			t.Fatalf("%s is sent out: %v", cl.Name(), f)
		}
		if k := kinds(f, "home_key"); (cl == key) != (len(k) == 1 && k[0]["place"] == "model:1" && k[0]["on"] == false) {
			t.Fatalf("%s's keyring: %v", cl.Name(), k)
		}
	}
	if a := pick(t, drain(knocker), "home_answered"); a["allow"] != false {
		t.Fatalf("the knock: %v", a)
	}
	for cl, street := range others {
		if f := drain(cl); len(f) != 0 || cl.Street() != street {
			t.Fatalf("%s in %s: %q %v", cl.Name(), street, cl.Street(), f)
		}
	}
	// Bought again: room 1 anew.
	r.in(ada, modelLarge)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 1138})
	if f := pick(t, drain(ada), "quarter_claimed"); f["room"] != float64(1) {
		t.Fatalf("the number again: %v", f)
	}
	r.shut(guest, "MODEL_7_1", modelLocked)
	if ok := r.hand(key, old); len(ok["keys"].([]any)) != 1 || ok["keys"].([]any)[0] != "model:2" {
		t.Fatalf("the pass from before: %v", ok)
	}
	r.shut(key, "MODEL_7_1", modelLocked)
	r.in(key, "MODEL_7_2")
}

// Every player starts with 1 house, so a 2nd estate without a free extra slot is refused with its own words,
// while a 1st Quarter lot still places that starter house; a give-up names its home or gives up none.
func TestAModelHomeAndALotAreNeverTakenForEachOther(t *testing.T) {
	r := newRoomsRig(t, modelRow(modelLarge, 1116, 1))
	r.site.bonus[7] = 1 // 1 estate uses the 1 bonus slot; 0 free left
	ada := r.connect(7, "Ada")
	// A 2nd estate is refused "have" with quarterTextHaveModel.
	r.in(ada, modelMedium)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 2112})
	if f := pick(t, drain(ada), "quarter_claimed"); f["why"] != "have" || f["text"] != quarterTextHaveModel {
		t.Fatalf("second estate with no free extra slot: %v", f)
	}
	r.in(ada, aptFloor)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 210})
	if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "settled" {
		t.Fatalf("an apartment has a slot of its own: %v", f)
	}
	held := func() int { return len(r.q.holdingsOf(7, quarterKindModel)) }
	r.in(ada, modelLarge)
	for _, c := range []struct {
		msg       map[string]any
		why, text string
	}{
		{map[string]any{"kind": "lot"}, "none", quarterTextNone},
		{map[string]any{"kind": "lot", "street": modelLarge, "lot": 1116}, "none", quarterTextNone},
		{map[string]any{"kind": "treehouse", "street": modelLarge, "lot": 1116}, "none", quarterTextNoneTreehouse},
		{map[string]any{"kind": "boat"}, "none", quarterTextNone},
		{map[string]any{"kind": "boat", "street": modelLarge, "lot": 1116}, "none", quarterTextNone},
		{map[string]any{}, "which", quarterTextWhichModel}, // an old page's, standing on its street
		{map[string]any{"kind": "model", "street": aptFloor, "lot": 210}, "none", quarterTextNoneModel},
	} {
		c.msg["t"] = "quarter_release"
		r.ask(ada, c.msg)
		if f := pick(t, drain(ada), "quarter_released"); f["status"] != "refused" || f["why"] != c.why || f["text"] != c.text || held() != 1 || len(r.q.holdingsOf(7, "")) != 2 {
			t.Fatalf("%v: %v", c.msg, f)
		}
	}
	if len(r.site.frees) != 0 {
		t.Fatalf("the site is not asked: %+v", r.site.frees)
	}
	// Nobody moves house with one.
	r.in(ada, modelMedium)
	r.ask(ada, map[string]any{"t": "quarter_move", "lot": 2112, "fromStreet": modelLarge, "fromLot": 1116})
	if f := pick(t, drain(ada), "quarter_moved"); f["why"] != "shape" || f["text"] != quarterTextNoMove || len(r.site.moves) != 0 {
		t.Fatalf("moved: %v", f)
	}
	// A 1st Quarter lot still settles while holding an estate (places starter house in a Quarter, still 2 houses).
	street, lot := aLot(t, r)
	r.in(ada, street)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": lot})
	if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "settled" {
		t.Fatalf("first Quarter lot beside an estate: %v", f)
	}
	// By its kind alone, the one estate held.
	r.in(ada, modelLarge)
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "model"})
	if f := pick(t, drain(ada), "quarter_released"); f["status"] != "settled" || held() != 0 || r.site.frees[0].Kind != "model" {
		t.Fatalf("given up: %v", f)
	}
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "model"})
	if f := pick(t, drain(ada), "quarter_released"); f["why"] != "none" || f["text"] != quarterTextNoneModel {
		t.Fatalf("none left: %v", f)
	}
	// With 0 bonus slots and 0 estates, buying an estate asks for an extra abode slot.
	r.site.bonus[7] = 0
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 1116})
	if f := pick(t, drain(ada), "quarter_claimed"); f["why"] != "have" || f["text"] != quarterTextNeedSlotModel {
		t.Fatalf("estate without extra slot: %v", f)
	}
	// With 1 Quarter lot and 0 bonus slots, buying an estate still asks for an extra abode slot,
	// while a 2nd Quarter lot says you already own a Quarter lot.
	r.in(ada, modelLarge)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 1116})
	if f := pick(t, drain(ada), "quarter_claimed"); f["why"] != "have" || f["text"] != quarterTextNeedSlotModel {
		t.Fatalf("a model home beside a lot: %v", f)
	}
	r.in(ada, street)
	otherLot := r.q.data.Streets[street].Lots[1]
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": otherLot})
	if f := pick(t, drain(ada), "quarter_claimed"); f["why"] != "have" || f["text"] != quarterTextHave {
		t.Fatalf("a second Quarter lot without extra slot: %v", f)
	}
}

// A block of a kind this server does not know: nothing is claimed there, a row there is nobody's lot, and it
// has no chimneys; a model home's street has none either.
func TestABlockOfAnUnknownKindIsNobodysLot(t *testing.T) {
	r := newRoomsRig(t, quarterRow{Street: boatStreet, Lot: 5, Owner: 7, Name: "Ada"}, modelRow(modelLarge, 1116, 1))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	if h := r.q.holdingsOf(7, ""); len(h) != 1 || h[0].Kind != quarterKindModel {
		t.Fatalf("held: %+v", h)
	}
	r.in(ada, boatStreet)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 5})
	if f := pick(t, drain(ada), "quarter_claimed"); f["why"] != "lot" || len(r.site.claims) != 0 {
		t.Fatalf("claimed: %v", f)
	}
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	r.in(bo, boatStreet)
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 5})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "door" {
		t.Fatalf("a door there: %v", f)
	}
	chimneys := r.hub.provided["quarter.chimneys"].(func(string) (map[int]int64, bool))
	for _, street := range []string{boatStreet, modelLarge, aptFloor, "GA1"} {
		if _, ok := chimneys(street); ok {
			t.Errorf("%s has chimneys", street)
		}
	}
	if _, ok := chimneys(treeBlock); !ok {
		t.Error("a treehouse block has them")
	}
	// A site that sent a model home without its number: nobody's inside, and giving it up breaks nothing.
	r.site.rows[modelLarge+"#1116"] = modelRow(modelLarge, 1116, 0)
	r.q.setTable(r.site.table(), true)
	r.in(bo, modelLarge)
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 1116})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "door" {
		t.Fatalf("no number, no door: %v", f)
	}
	r.site.rooms = false
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "model"})
	if f := pick(t, drain(ada), "quarter_released"); f["status"] != "settled" {
		t.Fatalf("given up: %v", f)
	}
	// Sales stopped (`soon`): the words are a street's, not a floor's.
	b := r.q.data.Streets[modelLarge]
	b.Soon = true
	r.q.data.Streets[modelLarge] = b
	if got := r.q.closedText(modelLarge); got != quarterTextSoonStreet {
		t.Errorf("stopped: %q", got)
	}
	b.Soon = false
	r.q.data.Streets[modelLarge] = b
	if got := r.q.closedText(modelLarge); got != "The road to Test Cleft is still under construction, so Test Estates are not open yet. They open when the road is built." {
		t.Errorf("closed: %q", got)
	}
}

// Animals, trees, gardens, cabinets, refreshes, the radio: each is told in its own home and nowhere else.
func TestWhatIsInAModelHomeStaysInIt(t *testing.T) {
	y := newYardRig(t)
	ada, in1, in2 := y.connect(7, "Ada"), y.connect(11, "Cy"), y.connect(12, "Dan")
	y.join(ada, home(7))
	for cl, place := range map[*Client]string{in1: "model:1", in2: "model:2"} {
		y.do(cl, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": 7, "name": "Ada", "keys": []string{place}, "iat": y.now.Unix(), "exp": y.now.Add(30 * time.Minute).Unix()})})
		y.join(cl, map[string]string{"model:1": "MODEL_7_1", "model:2": "MODEL_7_2"}[place])
		drain(cl)
	}
	drain(ada)
	for i, c := range []struct{ kind, id, verb string }{{"animal", "m1:a3", "pet"}, {"tree", "m1:patch:0", "water"}, {"rock", "m1:rock:0", "mine"}} {
		y.site.answer = yardAnswer{Status: "settled", Added: 4, Act: json.RawMessage(fmt.Sprintf(`{"id":"yd-%d","kind":"%s","target":"%s","verb":"%s"}`, i, c.kind, c.id, c.verb))}
		msg := map[string]any{"t": "home_yard", "req": 1, "owner": 7, "kind": c.kind, "id": c.id, "verb": c.verb}
		y.do(in2, msg)
		if f := only(t, drain(in2), "home_yard_done"); f["why"] != "away" || f["text"] != yardTextAwayModel {
			t.Fatalf("%s from the other one: %v", c.id, f)
		}
		y.do(in1, msg)
		y.settle()
		if f := only(t, drain(in1), "home_yard_done"); f["status"] != "settled" {
			t.Fatalf("%s: %v", c.id, f)
		}
		only(t, drain(ada), "home_yard_acted")
		if f := drain(in2); len(f) != 0 {
			t.Fatalf("the other hears nothing: %v", f)
		}
	}
	for _, c := range []struct{ kind, id, verb string }{{"animal", "m:a3", "pet"}, {"plot", "m1:patch:0", "dig"}} {
		y.do(in1, map[string]any{"t": "home_yard", "req": 1, "owner": 7, "kind": c.kind, "id": c.id, "verb": c.verb})
		if f := only(t, drain(in1), "home_yard_done"); f["why"] != "bad" {
			t.Fatalf("%v: %v", c, f)
		}
	}

	// Tending: the owner hears all; each room its own; a yard nobody knows is the owner's alone.
	h := newHelpRig(t)
	owner, bo := h.visiting()
	m1, m2 := h.connect(13, "Ed"), h.connect(14, "Fi")
	for cl, n := range map[*Client]string{m1: "1", m2: "2"} {
		h.do(cl, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": 7, "name": "Ada", "keys": []string{"model:" + n}, "iat": h.now.Unix(), "exp": h.now.Add(30 * time.Minute).Unix()})})
		h.join(cl, "MODEL_7_"+n)
		drain(cl)
	}
	watcher := h.connect(15, "Gu")
	h.pass(watcher, 7, "Ada", false)
	h.join(watcher, home(7))
	drain(watcher)
	drain(owner)
	acts := []map[string]any{}
	for _, yard := range []string{"model:1", "model", "deck:1", "deck"} {
		acts = append(acts, map[string]any{"y": yard, "g": "c1", "p": "1-1", "a": "water", "s": "", "at": 5})
	}
	h.do(bo, map[string]any{"t": "home_tend_tell", "token": signBuddy(homesTestSecret, map[string]any{"k": "home_tend", "sub": 9, "o": 7, "acts": acts, "iat": h.now.Unix(), "exp": h.now.Add(time.Minute).Unix(), "n": "model"})})
	if f := only(t, drain(owner), "home_tended"); len(f["acts"].([]any)) != 4 {
		t.Fatalf("the owner: %v", f)
	}
	if f := only(t, drain(m1), "home_tended"); len(f["acts"].([]any)) != 1 || f["acts"].([]any)[0].(map[string]any)["y"] != "model:1" {
		t.Fatalf("room 1: %v", f)
	}
	for _, cl := range []*Client{m2, watcher} {
		if f := drain(cl); len(f) != 0 {
			t.Fatalf("%s hears nothing: %v", cl.Name(), f)
		}
	}

	// A cabinet: from its own room only.
	b := newHomeBoxesRig(t)
	c1, c2 := b.at(9, "Bo", "MODEL_7_1"), b.at(10, "Cy", "MODEL_7_2")
	move := map[string]any{"t": "cabinet_move", "owner": 7, "uid": modelBoxUIDBase + 1_000_005, "op": cabOp, "kind": "take", "slot": 0, "class": "apple", "n": 1}
	b.do(c2, move)
	if f := only(t, drain(c2), "cabinet_moved"); f["why"] != "away" || f["text"] != cabTextAwayModel {
		t.Fatalf("from the other: %v", f)
	}
	b.do(c1, move)
	if f := drain(c1); len(kinds(f, "cabinet_moved")) != 0 || len(b.pending) != 1 {
		t.Fatalf("from its own the site is asked: %v", f)
	}

	// The owner's changes and radio reach each of them; a friend is told no number.
	s := newHomeStreetRig(t)
	o, v := s.at(7, "Ada", "HOME_7"), s.at(20, "Vi", "MODEL_7_2")
	s.do(o, map[string]any{"t": "home_refresh", "what": "home"})
	if got := kinds(drain(v), "home_refresh"); len(got) != 1 {
		t.Fatalf("refresh: %v", got)
	}
	if got := shownStreet(v); got != "MODEL_7_1" {
		t.Fatalf("shown at %q", got)
	}
	l := newListenRig(t)
	pl, vis := l.connect(7, "Ada", false), l.connect(11, "Cy", false)
	l.join(pl, "GA5SOMEWHEREFAR")
	l.join(vis, "MODEL_7_2")
	drain(vis)
	l.do(pl, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 0})
	if m := lastNow(t, vis); m == nil || m["track"] != listenTrackA {
		t.Fatalf("the radio: %v", m)
	}
}

// apartmentOwner and treehouseOwner are whose apartment or treehouse a street is, or 0 (tests from before the table).
func apartmentOwner(street string) int64 { return ownerOfKind(street, placeApartment) }
func treehouseOwner(street string) int64 { return ownerOfKind(street, placeTreehouse) }

func ownerOfKind(street, kind string) int64 {
	if o, k, _ := homeRoomOf(street); k == kind {
		return o
	}
	return 0
}

// treehouseStreet is a treehouse of owner's: TREE_<owner>, TREE_<owner>_<room>.
func treehouseStreet(owner int64, room int) string {
	return homeRoomStreet(placeTreehouse, owner, room)
}

// A model home the site put back on sale without telling this server (its character deleted 30 days ago:
// Quarter.php does it when next asked) is still held in the table here. A claim on it is put to the site, whose
// answer corrects the table; never one held by a player who is online, and no other kind's.
func TestAClaimOnAHeldModelHomeIsTheSitesToJudge(t *testing.T) {
	theirs := func(street string, lot, room int) quarterRow {
		return quarterRow{Street: street, Lot: lot, Owner: 9, Name: "Bo", Room: room}
	}
	r := newRoomsRig(t, theirs(modelLarge, 1116, 1), theirs(modelLarge, 1138, 2), theirs(aptFloor, 210, 1), theirs(treeBlock, 1105, 1))
	street, lot := aLot(t, r)
	r.site.rows[street+"#"+strconv.Itoa(lot)] = theirs(street, lot, 0)
	r.q.setTable(r.site.table(), true)
	ada := r.connect(7, "Ada")
	owner := func(street string, lot int) int64 {
		if h := r.q.lots[street][lot]; h != nil {
			return h.owner
		}
		return 0
	}
	claim := func(street string, lot int) map[string]any {
		t.Helper()
		if ada.Street() != street {
			r.in(ada, street)
		}
		r.ask(ada, map[string]any{"t": "quarter_claim", "lot": lot})
		return pick(t, drain(ada), "quarter_claimed")
	}
	// Still Bo's at the site: asked, and refused as taken.
	if f := claim(modelLarge, 1116); f["status"] != "refused" || f["why"] != "taken" || f["text"] != quarterTextTaken || len(r.site.claims) != 1 || owner(modelLarge, 1116) != 9 {
		t.Fatalf("held at the site: %v, asked %d times", f, len(r.site.claims))
	}
	// Both back on sale there. Bo online, his are his: the site is not asked.
	delete(r.site.rows, modelLarge+"#1116")
	delete(r.site.rows, modelLarge+"#1138")
	bo := r.connect(9, "Bo")
	if f := claim(modelLarge, 1116); f["why"] != "taken" || len(r.site.claims) != 1 {
		t.Fatalf("its owner is online: %v, asked %d times", f, len(r.site.claims))
	}
	r.hub.Disconnect(bo)
	if f := claim(modelLarge, 1116); f["status"] != "settled" || f["room"] != float64(1) || owner(modelLarge, 1116) != 7 || owner(modelLarge, 1138) != 0 {
		t.Fatalf("back on sale: %v, held by %d and %d", f, owner(modelLarge, 1116), owner(modelLarge, 1138))
	}
	// Every other kind is judged here, as before.
	asked := len(r.site.claims)
	for s, n := range map[string]int{aptFloor: 210, treeBlock: 1105, street: lot} {
		delete(r.site.rows, s+"#"+strconv.Itoa(n))
		if f := claim(s, n); f["why"] != "taken" || len(r.site.claims) != asked {
			t.Fatalf("%s: %v, asked %d times", s, f, len(r.site.claims)-asked)
		}
	}
	// As many asks as any claims may be: past the burst the site hears no more.
	r.q.setTable(append(r.site.table(), theirs(modelLarge, 1138, 2)), true)
	r.site.rows[modelLarge+"#1138"] = theirs(modelLarge, 1138, 2)
	r.in(ada, modelLarge)
	for i := 0; i < quarterBurst*3; i++ {
		r.do(ada, map[string]any{"t": "quarter_claim", "lot": 1138})
		r.settle()
	}
	if n := len(r.site.claims) - asked; n < 1 || n > quarterBurst {
		t.Fatalf("asked %d times at once", n)
	}
}

// #2071: Extra Quarter lots (room >= 1) get their own independent room (LOT_<owner>_<n>), keys, door knocks,
// cabinets, yard, and drops, without colliding with upper house floors (HOUSE_<owner>_<n>) or ever clearing
// the starter house when room 0 is released.
func TestExtraQuarterLotRoomsAreIndependent(t *testing.T) {
	// Zero collision between LOT_7_1 and HOUSE_7_1 (upper floor 1 of starter house).
	if o, f := houseFloorOwner("LOT_7_1"); o != 0 || f != 0 {
		t.Fatalf("LOT_7_1 must never be read as upper house floor: %d %d", o, f)
	}
	if o, ok := doorOwner("LOT_7_1"); o != 7 || !ok || placeOf("LOT_7_1") != "lot:1" {
		t.Fatalf("LOT_7_1 doorOwner/placeOf: %d %v %q", o, ok, placeOf("LOT_7_1"))
	}
	if got := dropSiteStreet("LOT_7_1"); got != "LOT-7-1" {
		t.Fatalf("dropSiteStreet(LOT_7_1) = %q, want LOT-7-1", got)
	}
	ox := 1200.0
	if got := dropOrigin("LOT_7_1", &ox); got != 1200 {
		t.Fatalf("dropOrigin(LOT_7_1) = %v, want 1200", got)
	}
	if got := shiftStreets("LOT_7_1"); len(got) != 1 || got[0] != "LOT_7_1" {
		t.Fatalf("shiftStreets(LOT_7_1) = %v", got)
	}
	if !houseAtticStack("LOT_7_1", 100, houseAtticTop+10) || houseAtticStack("LOT_7_1", 100, houseAtticBottom+10) {
		t.Fatal("LOT_7_1 attic stack detection failed")
	}

	r := newRoomsRig(t)
	r.site.bonus[7] = 2
	ada, guest, inStarter, inLot2 := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy"), r.connect(12, "Dan")
	street, lot0 := aLot(t, r)
	lots := r.q.data.Streets[street].Lots
	lot1, lot2 := lots[1], lots[2]

	// Claim 1st, 2nd, and 3rd Quarter lots -> rooms 0, 1, 2.
	r.in(ada, street)
	for wantRoom, l := range []int{lot0, lot1, lot2} {
		r.ask(ada, map[string]any{"t": "quarter_claim", "lot": l})
		if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "settled" || f["room"] != float64(wantRoom) {
			t.Fatalf("claim lot %d: got %v, want room %d", l, f, wantRoom)
		}
	}

	// Put Cy in starter HOUSE_7 and Dan in LOT_7_2.
	holds := func(cl *Client, places ...string) string {
		return signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": 7, "name": "Ada", "key": 0, "aptKey": 0, "keys": append([]string{}, places...), "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
	}
	r.hand(inStarter, holds(inStarter, placeHouse))
	r.in(inStarter, "HOUSE_7")
	r.hand(inLot2, holds(inLot2, "lot:2"))
	r.in(inLot2, "LOT_7_2")
	r.hand(guest, holds(guest))
	drain(inStarter)
	drain(inLot2)
	drain(guest)

	// Ada is in LOT_7_1; Bo knocks on lot1 -> reaches Ada for lot:1 and lets Bo into LOT_7_1 only.
	r.in(ada, "LOT_7_1")
	r.in(guest, street)
	r.ask(guest, map[string]any{"t": "home_knock", "owner": 7, "lot": lot1})
	only(t, drain(guest), "home_knock_sent")
	if f := only(t, drain(ada), "home_knocked"); f["at"] != "lot:1" {
		t.Fatalf("knock on 2nd Quarter lot: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	only(t, drain(guest), "home_let_in")
	r.in(guest, "LOT_7_1")
	r.shut(guest, "LOT_7_2", "That Quarter lot is locked.")
	r.shut(guest, "HOUSE_7", "That house is locked.")
	drain(guest)
	drain(ada)

	// Releasing lot 0 (starter Quarter lot) must NEVER touch HOUSE_7, LOT_7_1, or LOT_7_2!
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "lot", "street": street, "lot": lot0})
	if f := pick(t, drain(ada), "quarter_released"); f["status"] != "settled" {
		t.Fatalf("release lot 0: %v", f)
	}
	if f := drain(inStarter); len(f) != 0 || inStarter.Street() != "HOUSE_7" {
		t.Fatalf("releasing lot 0 disturbed starter house: %q %v", inStarter.Street(), f)
	}
	if f := drain(guest); len(f) != 0 || guest.Street() != "LOT_7_1" {
		t.Fatalf("releasing lot 0 disturbed lot:1: %q %v", guest.Street(), f)
	}

	// Releasing lot 1 (extra Quarter lot, room 1) evicts Bo from LOT_7_1, leaving HOUSE_7 and LOT_7_2 untouched!
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "lot", "street": street, "lot": lot1})
	if f := pick(t, drain(ada), "quarter_released"); f["status"] != "settled" {
		t.Fatalf("release lot 1: %v", f)
	}
	if o := kinds(drain(guest), "home_out"); len(o) != 1 || o[0]["at"] != "lot:1" || o[0]["why"] != "gone" || guest.Street() != "" {
		t.Fatalf("guest in LOT_7_1 should be evicted: %q %v", guest.Street(), o)
	}
	if f := drain(inStarter); len(f) != 0 || inStarter.Street() != "HOUSE_7" {
		t.Fatalf("releasing lot 1 disturbed starter house: %q %v", inStarter.Street(), f)
	}
	if f := drain(inLot2); len(f) != 0 || inLot2.Street() != "LOT_7_2" {
		t.Fatalf("releasing lot 1 disturbed lot:2: %q %v", inLot2.Street(), f)
	}
}

// Part 1 isolation fix: jumping directly between two independent rooms of the same owner notifies the owner.
func TestDirectRoomToRoomSwitchNotifiesOwner(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.in(ada, "HOME_7")
	r.hand(bo, r.keysToken(9, 1, "apartment", "apartment:1"))
	r.in(bo, "APT_7")
	only(t, drain(ada), "home_entered")
	// Direct jump from APT_7 to APT_7_1 (different places, same owner) must notify Ada again.
	r.in(bo, "APT_7_1")
	if f := only(t, drain(ada), "home_entered"); f["name"] != "Bo" {
		t.Fatalf("direct room-to-room switch did not notify owner: %v", f)
	}
}
