package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"
)

// Every home its own room (R99, #1746, #1747; Austin 2026-12-23): a player's second apartment or treehouse
// is a room of its own, APT_<owner>_<n>, TREE_<owner>_<n>, with its own door setting and let-ins; keys stay
// one a kind; room 0 is as it always was.

// roomsRig is the homes module beside the real quarter table and a faked site that gives out rooms.
type roomsRig struct {
	*homesRig
	q       *quarter
	site    *fakeQuarterSite
	pending []func()
}

func newRoomsRig(t *testing.T, rows ...quarterRow) *roomsRig {
	r := &roomsRig{homesRig: &homesRig{t: t, now: time.Unix(1_700_000_000, 0), ign: &fakeIgnores{ign: map[[2]int64]bool{}}}, site: newFakeQuarterSite()}
	r.site.rooms = true
	r.site.bonus[7] = 5
	for _, row := range rows {
		r.site.rows[row.Street+"#"+strconv.Itoa(row.Lot)] = row
	}
	savedSecret, saved := homesSecretForTest, modules
	homesSecretForTest = homesTestSecret
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newHomes(h).(*homes); return r.m },
		func(h *Hub) Module { return r.ign },
		func(h *Hub) Module {
			r.q = newQuarter(h).(*quarter)
			for _, d := range []quarterData{treehouseFixture(), modelFixture()} {
				for street, b := range d.Streets {
					r.q.data.Streets[street] = b
				}
			}
			return r.q
		},
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules, homesSecretForTest = saved, savedSecret
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.q.site = r.site
	r.q.spawn = func(fn func()) { r.pending = append(r.pending, fn) }
	r.q.load()
	r.settle()
	return r
}

func (r *roomsRig) settle() {
	for len(r.pending) > 0 {
		fn := r.pending[0]
		r.pending = r.pending[1:]
		fn()
	}
	r.fire(0)
}

// ask sends a frame past every rate limit and lets the site answer.
func (r *roomsRig) ask(cl *Client, msg map[string]any) {
	r.now = r.now.Add(10 * time.Second)
	r.do(cl, msg)
	r.settle()
}

func (r *roomsRig) in(cl *Client, street string) {
	r.t.Helper()
	r.now = r.now.Add(2 * time.Second) // the hub takes only so many joins at once
	r.join(cl, street)
	if f := drain(cl); cl.Street() != street {
		r.t.Fatalf("%s into %s: %v", cl.Name(), street, f)
	}
}

func (r *roomsRig) shut(cl *Client, street, want string) {
	r.t.Helper()
	r.now = r.now.Add(2 * time.Second) // the hub takes only so many joins at once
	r.join(cl, street)
	f := only(r.t, drain(cl), "error")
	if f["code"] != "home_locked" || f["message"] != want {
		r.t.Fatalf("%s at %s: %v, want %q", cl.Name(), street, f, want)
	}
}

// letInto has visitor knock at owner's door lot on the hall or block street while owner stands in room.
func (r *roomsRig) letInto(visitor, owner *Client, street string, lot int, room string) map[string]any {
	r.t.Helper()
	r.in(owner, room)
	r.in(visitor, street)
	drain(owner)
	r.ask(visitor, map[string]any{"t": "home_knock", "owner": owner.ID(), "lot": lot})
	only(r.t, drain(visitor), "home_knock_sent")
	only(r.t, drain(owner), "home_knocked")
	r.do(owner, map[string]any{"t": "home_answer", "id": visitor.ID(), "allow": true})
	return only(r.t, drain(visitor), "home_let_in")
}

const aptFloor = aptGregarious2

func apt(lot, room int) quarterRow {
	return quarterRow{Street: aptFloor, Lot: lot, Owner: 7, Name: "Ada", Room: room}
}

func treeRow(lot, room int) quarterRow {
	return quarterRow{Street: treeBlock, Lot: lot, Owner: 7, Name: "Ada", Room: room}
}

func TestRoomStreetAndPlaceNames(t *testing.T) {
	for _, c := range []struct {
		street, place string
		owner         int64
	}{
		{"APT_7", "apartment", 7}, {"APT_7_1", "apartment:1", 7}, {"APT_7_99", "apartment:99", 7},
		{"TREE_7", "treehouse", 7}, {"TREE_7_2", "treehouse:2", 7}, {"TREE_9223372036854775807_99", "treehouse:99", 9223372036854775807},
		{"HOUSE_7_1", "house", 7},
	} {
		if o, house := doorOwner(c.street); o != c.owner || !house || placeOf(c.street) != c.place || !validPlace(c.place) || !moduleInstance(c.street) || !streetRe.MatchString(c.street) {
			t.Errorf("%s: owner %d house %v place %q", c.street, o, house, placeOf(c.street))
		}
		if s := accessStreets(c.owner, c.place); c.place != "house" && (len(s) != 1 || s[0] != c.street) {
			t.Errorf("%s: streets %v", c.place, s)
		}
	}
	for _, bad := range []string{"APT_7_0", "APT_7_00", "APT_7_01", "APT_7_100", "APT_7_-1", "APT_7_+1", "APT_7_", "APT_7_1_", "APT_7_1_2", "APT_7_x", "APT_7_ 1", "APT_07_1", "APT_0_1", "APT_-7_1", "APT_+7_1", "APT__1", "APT_7_1000000000000000000000", "TREE_7_0", "TREE_7_100", "TREE_7_1_1", "TREE_7_01", "apt_7_1", "APT_7_\u0661"} {
		if o, _ := doorOwner(bad); o != 0 || moduleInstance(bad) {
			t.Errorf("%q reads as a home of %d", bad, o)
		}
	}
	for _, bad := range []string{"", "apartment:0", "apartment:01", "apartment:100", "apartment:", "apartment:1:1", "apartment:x", "treehouse:+1", "house:1", "tower", "Apartment"} {
		if validPlace(bad) || placeKind(bad) != "" || keyPlace(bad) != "" || (&homePass{key: true, aptKey: true}).keyFor(bad) {
			t.Errorf("%q is no place", bad)
		}
	}
	if keyPlace("apartment:3") != placeApartment || keyPlace("treehouse:3") != placeHouse {
		t.Error("keys are one a kind")
	}
}

// The street gate itself, on: a well formed room is a home, a bad name goes nowhere.
func TestTheStreetGateTakesRoomsOnly(t *testing.T) {
	g := &streetGate{on: true}
	for street, want := range map[string]string{"APT_5_1": "", "TREE_5_99": "", "RH_HOME_APT_1": "", "RH_HOME_TREE_12": "", "APT_5_0": "unknown", "TREE_5_100": "unknown", "APT_5_1_1": "unknown"} {
		if got := g.refusal(nil, street); got != want {
			t.Errorf("%s: %q, want %q", street, got, want)
		}
	}
}

// Two apartments on one floor: the knock names its door, reaches the owner only in that room, and a yes opens
// that room alone.
func TestLetIntoOneApartmentAndNotTheOther(t *testing.T) {
	r := newRoomsRig(t, apt(220, 0), apt(210, 1))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	r.in(ada, "APT_7_1")
	r.in(bo, aptFloor)
	// She is in 210 (room 1): 220 finds nobody home. 210 is also the door an older game's knock is on (the lowest).
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 220})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("220: %v", f)
	}
	for _, lot := range []int{230, 1105, -1} { // free, no lot here, nonsense
		r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": lot})
		if f := only(t, drain(bo), "home_refused"); f["why"] != "door" {
			t.Fatalf("a door she does not hold (%d): %v", lot, f)
		}
	}
	if f := drain(ada); len(f) != 0 {
		t.Fatalf("nothing reached Ada: %v", f)
	}
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	if f := only(t, drain(ada), "home_knocked"); f["at"] != "apartment:1" || f["text"] != "Bo is knocking on your door and would like to enter your house..." {
		t.Fatalf("the lowest door held here, and no number in the words: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	if f := only(t, drain(bo), "home_let_in"); f["at"] != "apartment:1" || insideClaims(t, f["inside"].(string)).At != "apartment:1" {
		t.Fatalf("let into room 1: %v", f)
	}
	r.shut(bo, "APT_7", "That apartment is locked.")
	r.in(bo, "APT_7_1")
	// A fresh pass while let in: the room's proof by its place name, nothing for room 0.
	r.now = r.now.Add(homePassEvery * 2)
	r.pass(bo, 7, "Ada", false)
	ok := only(t, drain(bo), "home_pass_ok")
	rooms, _ := ok["insideRooms"].(map[string]any)
	if ok["insideApt"] != nil || ok["inside"] != nil || ok["insideTree"] != nil || len(rooms) != 1 || insideClaims(t, rooms["apartment:1"].(string)).At != "apartment:1" {
		t.Fatalf("home_pass_ok: %v", ok)
	}
	// Inside a room its own street is the door, whatever lot the knock names.
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 220})
	if f := only(t, drain(bo), "home_open"); f["at"] != "apartment:1" || f["why"] != "let_in" {
		t.Fatalf("already in room 1: %v", f)
	}
	// Ada going offline walks him out of it.
	r.hub.Disconnect(ada)
	if f := pick(t, drain(bo), "home_out"); f["at"] != "apartment:1" || f["why"] != "owner_left" || bo.Street() != "" {
		t.Fatalf("out: %v", f)
	}
}

// A player with one apartment hears nothing new: no insideRooms, places without numbers.
func TestOneApartmentIsAsItWas(t *testing.T) {
	r := newRoomsRig(t, apt(220, 0))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	if f := r.letInto(bo, ada, aptFloor, 0, "APT_7"); f["at"] != placeApartment {
		t.Fatalf("let in: %v", f)
	}
	r.now = r.now.Add(homePassEvery * 2)
	r.pass(bo, 7, "Ada", false)
	if ok := only(t, drain(bo), "home_pass_ok"); ok["insideApt"] == nil || ok["insideRooms"] != nil {
		t.Fatalf("home_pass_ok: %v", ok)
	}
	r.in(bo, aptFloor)
	r.join(bo, aptFloor)
	for _, row := range pick(t, drain(bo), "quarter_lots")["lots"].([]any) {
		if _, has := row.(map[string]any)["room"]; has {
			t.Fatalf("room 0 is not named: %v", row)
		}
	}
}

// Each room has its own door setting; an open one opens no other, a locked one empties only itself.
func TestDoorSettingsAreEachRoomsOwn(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1), treeRow(1105, 0), treeRow(1115, 1))
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.passWith(bo, 7, false, map[string]string{"apartment:1": accessOpen, "treehouse": accessOpen, "apartment:01": accessOpen})
	r.passWith(cy, 7, false, map[string]string{"apartment": accessOpen, "apartment:1": accessOpen})
	r.in(bo, "APT_7_1")
	r.shut(bo, "APT_7", "That apartment is locked.")
	r.in(bo, "TREE_7")
	r.shut(bo, "TREE_7_1", "That treehouse is locked.")
	r.in(bo, "APT_7_1")
	r.in(cy, "APT_7")
	r.now = r.now.Add(time.Second)
	r.tellAccess(ada, "apartment:1", accessLocked)
	if f := pick(t, drain(ada), "home_access_ok"); f["at"] != "apartment:1" || f["access"] != accessLocked {
		t.Fatalf("the setting is in force: %v", f)
	}
	if f := only(t, drain(bo), "home_out"); f["at"] != "apartment:1" || f["why"] != "locked" {
		t.Fatalf("Bo out of room 1: %v", f)
	}
	if f := drain(cy); cy.Street() != "APT_7" || len(f) != 0 {
		t.Fatalf("Cy stays in room 0: %v %q", f, cy.Street())
	}
	r.shut(cy, "APT_7_1", "That apartment is locked.")
	r.in(cy, aptFloor)
	r.ask(cy, map[string]any{"t": "home_knock", "owner": 7, "lot": 220})
	if f := only(t, drain(cy), "home_refused"); f["why"] != "locked" || f["text"] != "That apartment is locked." {
		t.Fatalf("a knock at the locked one: %v", f)
	}
	r.ask(cy, map[string]any{"t": "home_knock", "owner": 7, "lot": 210})
	if f := only(t, drain(cy), "home_open"); f["at"] != "apartment" || f["why"] != "open" {
		t.Fatalf("the other is still open: %v", f)
	}
	// A restart forgets what was told; the journal keeps each place's own.
	r.m.told = map[int64]map[string]accessNote{}
	if a, b := r.m.accessOf(7, "apartment", nil), r.m.accessOf(7, "apartment:1", nil); a != accessKnock || b != accessLocked {
		t.Fatalf("from the journal: %q %q", a, b)
	}
	// The site's offline push takes place names too, and only good ones.
	push := func(at string) int {
		body, _ := json.Marshal(map[string]any{"owner": 7, "at": at, "access": accessOpen})
		code, _ := adminHomeAccess(r.hub, body)
		return code
	}
	if push("apartment:1") != http.StatusOK || r.m.accessOf(7, "apartment:1", nil) != accessOpen || push("apartment:100") != http.StatusBadRequest || push("house:1") != http.StatusBadRequest {
		t.Fatal("home_access from the site")
	}
}

// Keys are one a kind: an apartment key opens both apartments and no treehouse, the house's every treehouse;
// taken back, its holder walks out of whichever they stand in.
func TestOneKeyOpensEveryRoomOfItsKind(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1), treeRow(1105, 0), treeRow(1115, 1))
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.placePass(bo, 7, "Ada", false, true)
	r.placePass(cy, 7, "Ada", true, false)
	drain(bo)
	drain(cy)
	r.shut(bo, "TREE_7_1", "That treehouse is locked.")
	r.shut(cy, "APT_7_1", "That apartment is locked.")
	r.in(bo, "APT_7")
	r.in(bo, "APT_7_1")
	r.in(cy, "TREE_7")
	drain(ada)
	r.in(cy, treeBlock)
	r.in(cy, "TREE_7_1")
	if f := kinds(drain(ada), "home_entered"); len(f) != 1 || f[0]["text"] != "Cy just entered your treehouse." {
		t.Fatalf("Ada hears it: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 9, placeApartment, false)})
	if f := kinds(drain(bo), "home_out"); len(f) != 1 || f[0]["at"] != "apartment:1" || f[0]["why"] != "revoked" {
		t.Fatalf("Bo out: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 11, placeHouse, false)})
	if f := kinds(drain(cy), "home_out"); len(f) != 1 || f[0]["at"] != "treehouse:1" || f[0]["why"] != "revoked" {
		t.Fatalf("Cy out: %v", f)
	}
	r.shut(bo, "APT_7", "That apartment is locked.")
	r.shut(cy, "TREE_7", "That treehouse is locked.")
	// A key proof names a kind, never a room.
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.placeKeyProof(7, 9, "apartment:1", true)})
	if got := buddyKinds(drain(ada)); got != "error:homes" {
		t.Fatalf("no key to one room: %s", got)
	}
}

// Selling one apartment empties that room alone: the other's visitors stay, its let-ins and keys too.
func TestSellingOneApartmentLeavesTheOthers(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1))
	ada, bo, cy, di := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy"), r.connect(13, "Di")
	for _, cl := range []*Client{bo, cy} {
		r.pass(cl, 7, "Ada", false)
		drain(cl)
	}
	r.placePass(di, 7, "Ada", false, true)
	drain(di)
	r.letInto(bo, ada, aptFloor, 210, "APT_7")
	r.in(bo, "APT_7")
	r.letInto(cy, ada, aptFloor, 220, "APT_7_1")
	r.in(cy, "APT_7_1")
	r.in(di, "APT_7_1")
	r.tellAccess(ada, "apartment:1", accessOpen)
	drain(ada)
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "apartment", "street": aptFloor, "lot": 220})
	if f := pick(t, drain(ada), "quarter_released"); f["status"] != "settled" {
		t.Fatalf("sold: %v", f)
	}
	for _, cl := range []*Client{cy, di} {
		f := drain(cl)
		if o := kinds(f, "home_out"); len(o) != 1 || o[0]["at"] != "apartment:1" || o[0]["why"] != "gone" || len(kinds(f, "home_key")) != 0 {
			t.Fatalf("%s out of the one sold, keys kept: %v", cl.Name(), f)
		}
	}
	if f := drain(bo); len(kinds(f, "home_out")) != 0 || bo.Street() != "APT_7" {
		t.Fatalf("Bo stays: %v %q", f, bo.Street())
	}
	if ada.Street() != "APT_7_1" {
		t.Fatal("the game moves the owner itself")
	}
	r.in(di, "APT_7")
	// The room is nobody's now: open or keyed, it says what a locked door says.
	r.shut(di, "APT_7_1", "That apartment is locked.")
	r.shut(cy, "APT_7_1", "That apartment is locked.")
	r.shut(cy, "APT_7_55", "That apartment is locked.")
	// Bought again it is room 1 anew: no old let-in, no old door setting.
	r.in(ada, aptFloor)
	r.ask(ada, map[string]any{"t": "quarter_claim", "lot": 230})
	if f := pick(t, drain(ada), "quarter_claimed"); f["status"] != "settled" || f["room"] != float64(1) {
		t.Fatalf("the claim says its room: %v", f)
	}
	r.shut(cy, "APT_7_1", "That apartment is locked.")
	r.in(di, "APT_7_1")
	// The last one takes the keys.
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "apartment", "street": aptFloor, "lot": 210})
	if f := drain(di); len(f) != 0 {
		t.Fatalf("not the last: %v", f)
	}
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "apartment"})
	if f := drain(di); len(kinds(f, "home_key")) != 1 || kinds(f, "home_key")[0]["at"] != placeApartment || len(kinds(f, "home_out")) != 1 {
		t.Fatalf("the last: %v", f)
	}
}

// A treehouse sold beside another: everyone out of it, the house's key-holders too; the other as it was.
func TestSellingOneTreehouseLeavesTheOther(t *testing.T) {
	r := newRoomsRig(t, treeRow(1105, 0), treeRow(1115, 1))
	ada, cy, di := r.connect(7, "Ada"), r.connect(11, "Cy"), r.connect(13, "Di")
	r.pass(cy, 7, "Ada", true)
	r.pass(di, 7, "Ada", true)
	r.in(cy, "TREE_7")
	r.in(di, "TREE_7_1")
	r.ask(ada, map[string]any{"t": "quarter_release", "street": treeBlock, "lot": 1105})
	if f := kinds(drain(cy), "home_out"); len(f) != 1 || f[0]["at"] != placeTreehouse || f[0]["why"] != "gone" {
		t.Fatalf("Cy out of room 0: %v", f)
	}
	if di.Street() != "TREE_7_1" || len(kinds(drain(di), "home_out")) != 0 {
		t.Fatalf("Di stays in room 1: %q", di.Street())
	}
	r.shut(cy, "TREE_7", "That treehouse is locked.")
	r.in(cy, "TREE_7_1")
}

// A knock waiting at a door that is sold is over: a yes to it opens nothing.
func TestAKnockAtADoorThatIsSoldIsOver(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1))
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.in(ada, "APT_7_1")
	r.in(bo, aptFloor)
	r.ask(bo, map[string]any{"t": "home_knock", "owner": 7, "lot": 220})
	drain(bo)
	drain(ada)
	r.ask(ada, map[string]any{"t": "quarter_release", "street": aptFloor, "lot": 220})
	if f := pick(t, drain(bo), "home_answered"); f["allow"] != false {
		t.Fatalf("Bo: %v", f)
	}
	pick(t, drain(ada), "home_knock_over")
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	if f := drain(bo); len(f) != 0 {
		t.Fatalf("a yes too late: %v", f)
	}
}

// An older site sends no rooms: two apartments are one room 0, and selling one of them empties nothing.
func TestAnOlderSitesTwoApartmentsShareRoomZero(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 0))
	r.site.rooms = false
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.placePass(bo, 7, "Ada", false, true)
	r.in(bo, "APT_7")
	r.ask(ada, map[string]any{"t": "quarter_release", "street": aptFloor, "lot": 220})
	if f := pick(t, drain(ada), "quarter_released"); f["status"] != "settled" {
		t.Fatalf("sold: %v", f)
	} else if _, has := f["room"]; has {
		t.Fatalf("the site sent no room: %v", f)
	}
	if f := drain(bo); len(f) != 0 || bo.Street() != "APT_7" {
		t.Fatalf("the other one is the same room: %v", f)
	}
	r.ask(ada, map[string]any{"t": "quarter_release", "kind": "apartment"})
	if f := drain(bo); len(kinds(f, "home_out")) != 1 || len(kinds(f, "home_key")) != 1 {
		t.Fatalf("the last: %v", f)
	}
}

// The site's room goes on in the claim (0 too, owed copies as well) and on the block's rows (past 0).
func TestTheTableAndTheClaimSayTheRoom(t *testing.T) {
	r := newRoomsRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.in(bo, aptFloor)
	r.in(ada, aptFloor)
	for i, lot := range []int{220, 210} {
		r.ask(ada, map[string]any{"t": "quarter_claim", "lot": lot})
		if f := pick(t, drain(ada), "quarter_claimed"); f["room"] != float64(i) {
			t.Fatalf("claim %d: %v", lot, f)
		}
	}
	var last map[string]any
	for _, f := range kinds(drain(bo), "quarter_lots") {
		last = f
	}
	for _, row := range last["lots"].([]any) {
		row := row.(map[string]any)
		if _, has := row["room"]; has != (row["lot"] == float64(210)) || (has && row["room"] != float64(1)) {
			t.Fatalf("rows: %v", last)
		}
	}
	// Moving house keeps the room.
	r.ask(ada, map[string]any{"t": "quarter_move", "lot": 230, "fromStreet": aptFloor, "fromLot": 210})
	if lot, kind, room := r.hub.provided["quarter.heldOn"].(func(string, int64, int) (int, string, int))(aptFloor, 7, 230); lot != 230 || kind != quarterKindApartment || room != 1 {
		t.Fatalf("moved: %d %s %d", lot, kind, room)
	}
	// Not saved yet: a new socket hears the claims again, rooms and all.
	r.hub.Disconnect(ada)
	frames := drain(r.hub.Connect(Claims{Sub: 7, Name: "Ada"}))
	seen := map[float64]any{}
	for _, f := range kinds(frames, "quarter_claimed") {
		seen[f["lot"].(float64)] = f["room"]
	}
	if seen[220] != float64(0) || seen[210] != float64(1) {
		t.Fatalf("owed copies: %v", frames)
	}
}

// Until the table is in, and with a table that never comes, the door's own rules are all there is.
func TestRoomsBeforeTheTableIsIn(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0))
	bo := r.connect(9, "Bo")
	r.placePass(bo, 7, "Ada", false, true)
	r.shut(bo, "APT_7_1", "That apartment is locked.")
	r.q.loaded = false
	r.in(bo, "APT_7_1")
}

// A cabinet's uid names its room, and only that room's street reaches it.
func TestACabinetsUidNamesItsRoom(t *testing.T) {
	const m = 1_000_000
	for uid, want := range map[int64]string{
		5: "HOUSE_7", 100*m + 5: "APT_7", 101*m + 5: "APT_7_1", 199*m + 5: "APT_7_99",
		200*m + 5: "TREE_7", 202*m + 5: "TREE_7_2", 299*m + 999_999: "TREE_7_99", 300 * m: "", 1 << 62: "", 3 * m: "",
	} {
		if got := cabinetStreet(7, uid); got != want {
			t.Errorf("%d: %q, want %q", uid, got, want)
		}
	}
	r := newHomeBoxesRig(t)
	bo, cy := r.at(9, "Bo", "APT_7"), r.at(10, "Cy", "APT_7_1")
	move := map[string]any{"t": "cabinet_move", "owner": 7, "uid": 101*m + 5, "op": cabOp, "kind": "take", "slot": 0, "class": "apple", "n": 1}
	r.do(bo, move)
	if f := only(t, drain(bo), "cabinet_moved"); f["why"] != "away" || f["text"] != cabTextAwayApt {
		t.Fatalf("from the other apartment: %v", f)
	}
	r.do(cy, move)
	if f := drain(cy); len(kinds(f, "cabinet_moved")) != 0 {
		t.Fatalf("from its own room the site is asked: %v", f)
	}
}

func TestAYardThingNamesItsRoom(t *testing.T) {
	for id, want := range map[string]string{"a3": "HOME_7", "b:a3": "HOUSE_7", "t:a3": "TREE_7", "t1:a3": "TREE_7_1", "p:a3": "APT_7", "p12:a3": "APT_7_12"} {
		if got, _ := yardPlaceStreet(id, 7); got != want || !yardAnimalRe.MatchString(id) {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	if got, _ := yardPlaceStreet("patch:1", 7); got != "HOME_7" {
		t.Errorf("patch:1: %q", got)
	}
	for _, bad := range []string{"t0:a3", "t01:a3", "p100:a3", "b1:a3", "t1:p1:a3", "p-1:a3", "1:a3"} {
		if yardAnimalRe.MatchString(bad) {
			t.Errorf("%q is no animal", bad)
		}
	}
	// Acting in one room is heard in that room.
	r := newYardRig(t)
	ada, cy, dan := r.connect(7, "Ada"), r.connect(11, "Cy"), r.connect(12, "Dan")
	r.join(ada, home(7))
	for cl, street := range map[*Client]string{cy: "TREE_7_1", dan: "TREE_7"} {
		r.placePass(cl, 7, "Ada", true, true)
		r.join(cl, street)
		drain(cl)
	}
	drain(ada)
	r.site.answer = yardAnswer{Status: "settled", Added: 4, Act: json.RawMessage(`{"id":"yd-1","kind":"animal","target":"t1:a3","verb":"pet"}`)}
	r.do(dan, map[string]any{"t": "home_yard", "req": 1, "owner": 7, "kind": "animal", "id": "t1:a3", "verb": "pet"})
	if f := only(t, drain(dan), "home_yard_done"); f["why"] != "away" {
		t.Fatalf("from the other treehouse: %v", f)
	}
	r.do(cy, map[string]any{"t": "home_yard", "req": 1, "owner": 7, "kind": "animal", "id": "t1:a3", "verb": "pet"})
	r.settle()
	if f := only(t, drain(cy), "home_yard_done"); f["status"] != "settled" {
		t.Fatalf("Cy: %v", f)
	}
	only(t, drain(ada), "home_yard_acted")
	if f := drain(dan); len(f) != 0 {
		t.Fatalf("the other treehouse hears nothing: %v", f)
	}
}

// Tending in one room is told to the owner and those in that room; room 0's as before.
func TestTendingInARoomIsToldThere(t *testing.T) {
	r := newHelpRig(t)
	ada, bo := r.visiting()
	in0, in1, tree1 := r.connect(12, "Di"), r.connect(13, "Ed"), r.connect(14, "Fi")
	for cl, street := range map[*Client]string{in0: "APT_7", in1: "APT_7_1", tree1: "TREE_7_1"} {
		r.do(cl, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": cl.ID(), "o": 7, "name": "Ada", "key": 1, "aptKey": 1, "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})})
		r.join(cl, street)
		drain(cl)
	}
	drain(ada)
	drain(bo)
	acts := []map[string]any{}
	for _, y := range []string{"balcony", "balcony:1", "tree:1"} {
		acts = append(acts, map[string]any{"y": y, "g": "c1", "p": "1-1", "a": "water", "s": "", "at": 5})
	}
	r.do(bo, map[string]any{"t": "home_tend_tell", "token": signBuddy(homesTestSecret, map[string]any{"k": "home_tend", "sub": 9, "o": 7, "acts": acts, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "rooms"})})
	if f := only(t, drain(ada), "home_tended"); len(f["acts"].([]any)) != 3 {
		t.Fatalf("the owner hears all: %v", f)
	}
	for cl, want := range map[*Client]string{in0: "balcony", in1: "balcony:1", tree1: "tree:1"} {
		f := only(t, drain(cl), "home_tended")
		if a := f["acts"].([]any); len(a) != 1 || a[0].(map[string]any)["y"] != want {
			t.Fatalf("%s hears %q alone: %v", cl.Name(), want, f)
		}
	}
	if tendRoomStreet(7, "bog_cellar") != "" || tendRoomStreet(7, "bog_cellar:1") != apartmentStreet(7, 1) {
		t.Fatal("bog_cellar:1 routes to apartment room 1")
	}
	if tendRoomStreet(7, "balcony:0") != "" || tendRoomStreet(7, "bog_cellar:0") != "" || tendRoomStreet(7, "street:1") != "" || tendRoomStreet(7, 5) != "" {
		t.Fatal("only a room past 0 is its own")
	}
}

// The owner's refreshes and radio reach every room; a friend is told room 0's street whichever room it is.
func TestRoomsHearTheOwnerAndFriendsHearNoNumber(t *testing.T) {
	r := newHomeStreetRig(t)
	owner := r.at(7, "Ada", "HOME_7")
	for i, street := range []string{"APT_7", "APT_7_1", "TREE_7", "TREE_7_99"} {
		cl := r.at(int64(20+i), "V", street)
		r.do(owner, map[string]any{"t": "home_refresh", "what": "yard"})
		if got := kinds(drain(cl), "home_refresh"); len(got) != 1 {
			t.Fatalf("%s: %v", street, got)
		}
		r.now = r.now.Add(10 * time.Second)
	}
	l := newListenRig(t)
	ada, cy := l.connect(7, "Ada", false), l.connect(11, "Cy", false)
	l.join(ada, "GA5SOMEWHEREFAR")
	l.join(cy, "APT_7_2")
	drain(cy)
	l.do(ada, map[string]any{"t": "listen_set", "track": listenTrackA, "pos": 0})
	if m := lastNow(t, cy); m == nil || m["track"] != listenTrackA {
		t.Fatalf("the radio in room 2: %v", m)
	}
	if got := shownStreet(cy); got != "APT_7" {
		t.Fatalf("shown at %q", got)
	}
}

// A block walks its player out of whichever room they stand in and keeps them out of every one.
func TestABlockHoldsInEveryRoom(t *testing.T) {
	r := newRoomsRig(t, apt(210, 0), apt(220, 1))
	bo := r.connect(9, "Bo")
	r.placePass(bo, 7, "Ada", false, true)
	r.in(bo, "APT_7_1")
	r.ign.ign[[2]int64{7, 9}] = true
	r.m.evictBlocked(7, 9)
	if f := only(t, drain(bo), "home_out"); f["at"] != "apartment:1" || f["why"] != "blocked" || bo.Street() != "" {
		t.Fatalf("out: %v", f)
	}
	r.now = r.now.Add(10 * time.Second)
	r.placePass(bo, 7, "Ada", false, true)
	for _, street := range []string{"APT_7", "APT_7_1", "APT_7_2"} {
		r.join(bo, street)
		if got := buddyKinds(drain(bo)); got != "error:home_blocked" {
			t.Fatalf("%s: %s", street, got)
		}
	}
}
