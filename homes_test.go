package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

var homesTestSecret = []byte("homes-test-secret-homes-test-secret-homes")

// fakeIgnores stands in for buddies.go's buddies.ignoring hook.
type fakeIgnores struct{ ign map[[2]int64]bool }

func (f *fakeIgnores) Register(r *Registry) {
	r.Provide("buddies.ignoring", func(ignorer, other int64) bool { return f.ign[[2]int64{ignorer, other}] })
}

// homesRig is a hub with only the homes module (and a block list), a manual clock and timers.
type homesRig struct {
	t      *testing.T
	hub    *Hub
	m      *homes
	ign    *fakeIgnores
	quart  *fakeQuarter
	now    time.Time
	timers []*rigTimer
	n      int
}

func newHomesRig(t *testing.T) *homesRig {
	r := &homesRig{t: t, now: time.Unix(1_700_000_000, 0), ign: &fakeIgnores{ign: map[[2]int64]bool{}}, quart: &fakeQuarter{held: map[string]int{}, kinds: map[string]string{}}}
	savedSecret := homesSecretForTest
	homesSecretForTest = homesTestSecret
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newHomes(h).(*homes); return r.m },
		func(h *Hub) Module { return r.ign },
		func(h *Hub) Module { return r.quart },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	homesSecretForTest = savedSecret
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	return r
}

func (r *homesRig) fire(d time.Duration) int {
	n := 0
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d == d && !tm.stopped {
			tm.stopped = true
			tm.fn()
			n++
		}
	}
	return n
}

func (r *homesRig) connect(id int64, name string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	drain(cl)
	return cl
}

func (r *homesRig) do(cl *Client, msg map[string]any) {
	(&buddyRig{hub: r.hub}).do(cl, msg)
}

func (r *homesRig) join(cl *Client, street string) {
	r.do(cl, map[string]any{"t": "join", "street": street})
}

func (r *homesRig) passToken(visitor, owner int64, name string, key bool) string {
	k := 0
	if key {
		k = 1
	}
	return signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": visitor, "o": owner, "name": name, "key": k, "iat": r.now.Unix(), "exp": r.now.Add(30 * time.Minute).Unix()})
}

func (r *homesRig) pass(cl *Client, owner int64, name string, key bool) {
	r.do(cl, map[string]any{"t": "home_pass", "token": r.passToken(cl.ID(), owner, name, key)})
}

func (r *homesRig) keyProof(owner, holder int64, on bool) string {
	r.n++
	o := 0
	if on {
		o = 1
	}
	return signBuddy(homesTestSecret, map[string]any{"k": "house_key", "sub": owner, "to": holder, "on": o, "iat": r.now.Unix(), "exp": r.now.Add(time.Minute).Unix(), "n": "n" + strconv.Itoa(r.n)})
}

// atDoor stands cl at owner's house door, on their home street (homes.go knockPlace reads the door from it).
func (r *homesRig) atDoor(cl *Client, owner int64) {
	r.join(cl, home(owner))
	drain(cl)
}

// fakeQuarter stands in for quarter.go's quarter.heldOn: {street, owner} -> the door they hold there, and
// the street's kind (kinds[street], else an apartment floor).
type fakeQuarter struct {
	held  map[string]int
	kinds map[string]string
}

func (f *fakeQuarter) Register(r *Registry) {
	r.Provide("quarter.heldOn", func(street string, owner int64, want int) (int, string, int) {
		lot := f.held[street+"#"+strconv.FormatInt(owner, 10)]
		if lot <= 0 || (want != 0 && want != lot) {
			return 0, "", 0
		}
		if k := f.kinds[street]; k != "" {
			return lot, k, 0
		}
		return lot, "apartment", 0
	})
}

func home(id int64) string  { return "HOME_" + strconv.FormatInt(id, 10) }
func house(id int64) string { return "HOUSE_" + strconv.FormatInt(id, 10) }

func TestHomeOwnerReadsOnlyHomeStreets(t *testing.T) {
	for street, want := range map[string]int64{"HOME_7": 7, "HOUSE_12": 12, "HOME_0": 0, "HOME_07": 0, "HOME_x": 0, "GA5101HF7F429V5": 0, "HOMES_7": 0, "HOUSE_-3": 0} {
		if got, _ := homeOwner(street); got != want {
			t.Errorf("%s: owner %d, want %d", street, got, want)
		}
	}
	if _, inside := homeOwner("HOUSE_3"); !inside {
		t.Fatal("HOUSE_ is the house")
	}
	if _, inside := homeOwner("HOME_3"); inside {
		t.Fatal("HOME_ is the street")
	}
}

func TestOnlyAPassLetsAVisitorOntoAHomeStreet(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	if f := drain(ada); f[0]["t"] != "street" {
		t.Fatalf("an owner walks onto their own street: %v", f)
	}
	r.join(bo, home(7))
	if got := buddyKinds(drain(bo)); got != "error:home_private" {
		t.Fatalf("no pass: %s", got)
	}
	r.pass(bo, 7, "Ada", false)
	if f := only(t, drain(bo), "home_pass_ok"); f["owner"] != float64(7) || f["key"] != false {
		t.Fatalf("pass: %v", f)
	}
	r.join(bo, home(7))
	if f := drain(bo); f[0]["t"] != "street" || len(f[0]["players"].([]any)) != 1 {
		t.Fatalf("with a pass Bo stands with Ada: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "joined" {
		t.Fatalf("Ada sees Bo: %s", got)
	}
	// A pass for one home is no pass for another.
	r.join(bo, home(8))
	if got := buddyKinds(drain(bo)); got != "error:home_private" {
		t.Fatalf("another home: %s", got)
	}
}

func TestForgedForeignOrOldPassesAreRefused(t *testing.T) {
	r := newHomesRig(t)
	bo := r.connect(9, "Bo")
	bad := []string{
		"nope",
		r.passToken(10, 7, "Ada", true), // someone else's
		signBuddy([]byte("another-secret-another-secret-another"), map[string]any{"k": "home", "sub": 9, "o": 7, "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()}),
		signBuddy(homesTestSecret, map[string]any{"k": "buddies", "sub": 9, "o": 7, "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()}),
		signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": 9, "o": 7, "iat": r.now.Unix(), "exp": r.now.Add(-time.Second).Unix()}),
	}
	for i, tok := range bad {
		r.do(bo, map[string]any{"t": "home_pass", "token": tok})
		if got := buddyKinds(drain(bo)); got != "error:homes" {
			t.Fatalf("token %d: %s", i, got)
		}
	}
	// A pass that says a year is good for an hour here.
	r.do(bo, map[string]any{"t": "home_pass", "token": signBuddy(homesTestSecret, map[string]any{"k": "home", "sub": 9, "o": 7, "iat": r.now.Unix(), "exp": r.now.Add(365 * 24 * time.Hour).Unix()})})
	drain(bo)
	r.now = r.now.Add(homePassLife + time.Second)
	r.join(bo, home(7))
	if got := buddyKinds(drain(bo)); got != "error:home_private" {
		t.Fatalf("an old pass: %s", got)
	}
}

func TestABlockKeepsTheVisitorOut(t *testing.T) {
	r := newHomesRig(t)
	bo := r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", true)
	drain(bo)
	r.ign.ign[[2]int64{7, 9}] = true
	r.join(bo, home(7))
	if got := buddyKinds(drain(bo)); got != "error:home_blocked" {
		t.Fatalf("blocked since the pass: %s", got)
	}
}

func TestTheHouseNeedsAKeyOrTheOwnersWord(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, house(7))
	drain(ada)
	r.pass(bo, 7, "Ada", false)
	r.pass(cy, 7, "Ada", true)
	drain(bo)
	drain(cy)
	r.join(bo, house(7))
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("no key: %s", got)
	}
	r.join(cy, house(7))
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("a key opens the door: %v", f)
	}
	frames := drain(ada)
	if got := buddyKinds(frames); got != "joined,home_entered" {
		t.Fatalf("Ada hears Cy come in: %s", got)
	}
	if frames[1]["text"] != "Cy just entered your house." {
		t.Fatalf("copy: %v", frames[1])
	}
}

func TestKnockingAnsweredYes(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7) // knocks come from the owner's home street, at the house's door
	drain(bo)
	// Ada is out in the world: not at home.
	r.join(ada, "GA5101HF7F429V5")
	drain(ada)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" || f["text"] != "The owner of this location (Ada) is not at home right now" {
		t.Fatalf("away: %v", f)
	}
	r.join(ada, home(7))
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_knock_sent"); f["text"] != "Ok! We'll let you know if they answer the door" {
		t.Fatalf("sent: %v", f)
	}
	if f := only(t, drain(ada), "home_knocked"); f["id"] != float64(9) || f["text"] != "Bo is knocking on your door and would like to enter your house..." {
		t.Fatalf("knocked: %v", f)
	}
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "asked" || f["text"] != "You've already asked Ada if you can enter - be patient!" {
		t.Fatalf("asked twice: %v", f)
	}
	// Only someone knocking can be let in.
	r.do(ada, map[string]any{"t": "home_answer", "id": 11, "allow": true})
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	if f := only(t, drain(bo), "home_let_in"); f["text"] != "Ada has let you into their house." {
		t.Fatalf("let in: %v", f)
	}
	if r.fire(homeKnockWait) != 0 {
		t.Fatal("an answered knock stops waiting")
	}
	r.join(bo, house(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("in: %v", f)
	}
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_open"); f["why"] != "let_in" {
		t.Fatalf("let in already: %v", f)
	}
	// Nobody else came in on Bo's word.
	cy := r.connect(11, "Cy")
	r.pass(cy, 7, "Ada", false)
	drain(cy)
	r.join(cy, house(7))
	if got := buddyKinds(drain(cy)); got != "error:home_locked" {
		t.Fatalf("Cy: %s", got)
	}
}

func TestAKnockNobodyAnswers(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7) // knocks come from the owner's home street, at the house's door
	r.join(ada, house(7))
	drain(ada)
	drain(bo)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	drain(bo)
	drain(ada)
	if r.fire(homeKnockWait) != 1 {
		t.Fatal("the knock waits knockWait")
	}
	if f := only(t, drain(bo), "home_answered"); f["allow"] != false {
		t.Fatalf("no answer: %v", f)
	}
	only(t, drain(ada), "home_knock_over")
	// A late yes lets nobody in.
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	if got := buddyKinds(drain(bo)); got != "" {
		t.Fatalf("late answer: %s", got)
	}
	r.now = r.now.Add(homeKnockEvery)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": false})
	if f := only(t, drain(bo), "home_answered"); f["allow"] != false {
		t.Fatalf("no: %v", f)
	}
}

func TestKnockingOnAnOfflineOrBlockingOwner(t *testing.T) {
	r := newHomesRig(t)
	bo := r.connect(9, "Bo")
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "private" {
		t.Fatalf("no pass: %v", f)
	}
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7) // knocks come from the owner's home street, at the house's door
	drain(bo)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "offline" || f["text"] != "The owner of this location (Ada) is currently offline" {
		t.Fatalf("offline: %v", f)
	}
	r.ign.ign[[2]int64{7, 9}] = true
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "blocked" || f["text"] != "Ada is blocking you." {
		t.Fatalf("blocked: %v", f)
	}
}

func TestAKeyGivenAndTakenBack(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	proof := r.keyProof(7, 9, true)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": proof})
	f := only(t, drain(bo), "home_key")
	if f["on"] != true || f["text"] != "Ada sent you a key to their house! (Keys can be found at your Magic Rock.)" || f["from"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("key: %v", f)
	}
	// Told once, and only by the owner it names.
	r.do(ada, map[string]any{"t": "home_key_tell", "token": proof})
	r.do(bo, map[string]any{"t": "home_key_tell", "token": r.keyProof(7, 9, true)})
	if got := buddyKinds(drain(bo)); got != "error:homes" {
		t.Fatalf("again or forged: %s", got)
	}
	// The pass Bo holds now opens the house.
	r.join(bo, house(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("in with the new key: %v", f)
	}
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.keyProof(7, 9, false)})
	frames := drain(bo)
	if got := buddyKinds(frames); got != "home_key,home_out" || frames[1]["why"] != "revoked" {
		t.Fatalf("revoked: %v", frames)
	}
	if bo.Street() != "" {
		t.Fatalf("Bo is out of the house: %q", bo.Street())
	}
	r.join(bo, house(7))
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("no way back in: %s", got)
	}
	r.join(bo, home(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("the home street is still open: %v", f)
	}
}

func TestAnOwnerGoingOfflineEmptiesTheHouseButKeyHolders(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, house(7))
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7) // knocks come from the owner's home street, at the house's door
	r.pass(cy, 7, "Ada", true)
	drain(bo)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	r.join(bo, house(7))
	r.join(cy, house(7))
	drain(bo)
	drain(cy)
	r.hub.Disconnect(ada)
	frames := drain(bo)
	var kinds []string
	for _, f := range frames {
		kinds = append(kinds, f["t"].(string))
	}
	if !strings.Contains(strings.Join(kinds, ","), "home_out") || bo.Street() != "" {
		t.Fatalf("Bo goes out: %v (%q)", frames, bo.Street())
	}
	if cy.Street() != house(7) {
		t.Fatalf("Cy has a key and stays: %q", cy.Street())
	}
	// Ada back online: being let in went with her session (house_auth).
	ada = r.connect(7, "Ada")
	r.join(ada, house(7))
	drain(ada)
	r.join(bo, house(7))
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("let in again only on a new knock: %s", got)
	}
}

func TestNoSecretMeansOnlyOwnersAtHome(t *testing.T) {
	r := newHomesRig(t)
	r.m.secret = nil
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.join(ada, home(7))
	if f := drain(ada); f[0]["t"] != "street" {
		t.Fatalf("owner: %v", f)
	}
	r.pass(bo, 7, "Ada", true)
	if got := buddyKinds(drain(bo)); got != "error:homes" {
		t.Fatalf("pass with no secret: %s", got)
	}
	r.join(bo, home(7))
	if got := buddyKinds(drain(bo)); got != "error:home_private" {
		t.Fatalf("visitor: %s", got)
	}
}

func TestHomePassesAreRateLimited(t *testing.T) {
	r := newHomesRig(t)
	bo := r.connect(9, "Bo")
	for i := 0; i < homePassBurst; i++ {
		r.pass(bo, 7, "Ada", false)
	}
	drain(bo)
	r.pass(bo, 7, "Ada", false)
	if got := buddyKinds(drain(bo)); got != "error:slow_down" {
		t.Fatalf("burst: %s", got)
	}
}

func TestTowerFloorsAreOpenLikeTheHomeStreet(t *testing.T) {
	for street, want := range map[string]int64{"TOWER_7_0": 7, "TOWER_7_8": 7, "TOWER_7_9": 7, "TOWER_7_10": 0, "TOWER_7_01": 0, "TOWER_07_0": 0, "TOWER_7": 0, "TOWER_x_0": 0, "TOWER_-7_0": 0, "HOME_7": 0} {
		if got := towerOwner(street); got != want {
			t.Errorf("%s: owner %d, want %d", street, got, want)
		}
	}
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "TOWER_7_1")
	if f := drain(ada); f[0]["t"] != "street" {
		t.Fatalf("the owner climbs her own Tower: %v", f)
	}
	// tower.js:2-22 is_public: pols_canEnter lets in anyone but those the owner blocks (inc_pols.js:452-458).
	r.join(bo, "TOWER_7_1")
	if got := buddyKinds(drain(bo)); got != "error:home_private" {
		t.Fatalf("no pass, no Tower: %s", got)
	}
	r.pass(bo, 7, "Ada", false)
	drain(bo)
	r.join(bo, "TOWER_7_1")
	if f := drain(bo); f[0]["t"] != "street" || len(f[0]["players"].([]any)) != 1 {
		t.Fatalf("a visitor without a key rides up to Ada: %v", f)
	}
	r.pass(cy, 7, "Ada", false)
	drain(cy)
	r.ign.ign[[2]int64{7, 11}] = true
	r.join(cy, "TOWER_7_0")
	if got := buddyKinds(drain(cy)); got != "error:home_blocked" {
		t.Fatalf("a blocked visitor stays out: %s", got)
	}
}

// R5 (G1313, Austin 2026-11-25: "as Glitch: key holders and let-in visitors go upstairs"): an upper
// floor of the house is HOUSE_<owner>_<floor> (G1249), and every floor of it is the house. Glitch's
// house was one location (inc_homes.js homes_add_floor_at 189-219), its floors joined by Doors no
// verb guards (items/furniture_door.js), so whoever pols_canEnter let in stood on every floor.
func TestEveryFloorOfTheHouseIsTheHouse(t *testing.T) {
	for street, want := range map[string][2]int64{"HOUSE_7_1": {7, 1}, "HOUSE_7_2": {7, 2}, "HOUSE_7": {7, 0}, "HOUSE_7_0": {0, 0}, "HOUSE_7_3": {0, 0}, "HOUSE_7_01": {0, 0}, "HOUSE_07_1": {0, 0}, "HOUSE_7_": {0, 0}, "TOWER_7_1": {0, 0}, "HOME_7_1": {0, 0}} {
		if o, f := houseFloorOwner(street); o != want[0] || int64(f) != want[1] {
			t.Errorf("%s: %d %d, want %v", street, o, f, want)
		}
	}
	for _, street := range []string{"HOUSE_7_1", "HOUSE_7_2"} {
		if o, inside := homeOwner(street); o != 7 || !inside {
			t.Fatalf("%s is Ada's house: %d %v", street, o, inside)
		}
	}
	if got := strings.Join(houseStreets(7), ","); got != "HOUSE_7,HOUSE_7_1,HOUSE_7_2" {
		t.Fatalf("every floor: %s", got)
	}
	r := newHomesRig(t)
	ada, bo, cy, di := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy"), r.connect(13, "Di")
	r.join(ada, "HOUSE_7_1")
	if f := drain(ada); f[0]["t"] != "street" {
		t.Fatalf("the owner goes up to her second floor: %v", f)
	}
	// Cy has a pass but no key and was never let in: no floor of the house opens.
	r.pass(cy, 7, "Ada", false)
	drain(cy)
	for _, street := range []string{"HOUSE_7_1", "HOUSE_7_2", house(7)} {
		r.join(cy, street)
		if got := buddyKinds(drain(cy)); got != "error:home_locked" {
			t.Fatalf("Cy onto %s: %s", street, got)
		}
	}
	// No pass at all: private, as the ground floor.
	r.join(di, "HOUSE_7_1")
	if got := buddyKinds(drain(di)); got != "error:home_private" {
		t.Fatalf("Di with no pass: %s", got)
	}
	// A key-holder comes in and goes upstairs; Ada hears her come in once, not each floor.
	r.pass(bo, 7, "Ada", true)
	drain(bo)
	r.join(bo, house(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("a key-holder comes into the house: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "home_entered" {
		t.Fatalf("Ada upstairs hears Bo come in: %s", got)
	}
	r.join(bo, "HOUSE_7_1")
	if f := drain(bo); f[0]["t"] != "street" || len(f[0]["players"].([]any)) != 1 {
		t.Fatalf("and goes upstairs to Ada: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "joined" {
		t.Fatalf("walking upstairs is no coming in: %s", got)
	}
	r.join(bo, house(7))
	drain(bo)
	if got := buddyKinds(drain(ada)); got != "left" {
		t.Fatalf("nor walking down: %s", got)
	}
	// A block made since the pass keeps her out upstairs too.
	r.ign.ign[[2]int64{7, 9}] = true
	r.join(bo, "HOUSE_7_2")
	if got := buddyKinds(drain(bo)); got != "error:home_blocked" {
		t.Fatalf("a blocked key-holder: %s", got)
	}
}

// R5 (G1313): a visitor the owner let in (house_auth) goes upstairs as she came in; one summoned in
// (G668, one arrival) walks between the floors while she is inside.
func TestLetInAndSummonedVisitorsGoUpstairs(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, house(7))
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7) // knocks come from the owner's home street, at the house's door
	r.pass(cy, 7, "Ada", false)
	drain(bo)
	drain(cy)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	drain(bo)
	r.join(bo, "HOUSE_7_2")
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("let in, Bo goes straight up: %v", f)
	}
	// Cy summoned in: the one arrival, then the stairs.
	summoned := r.hub.ProvidedLocked("homes.summoned").(func(visitor, owner int64))
	summoned(11, 7)
	drain(cy)
	r.join(cy, house(7))
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("Cy summoned in: %v", f)
	}
	r.join(cy, "HOUSE_7_1")
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("Cy goes upstairs: %v", f)
	}
	r.join(cy, house(7))
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("and down again: %v", f)
	}
	// Out of the house, the summons is spent: no way back to any floor.
	r.join(cy, home(7))
	drain(cy)
	r.now = r.now.Add(time.Minute) // past the join rate (hub.go joinBurst)
	r.join(cy, "HOUSE_7_1")
	if got := buddyKinds(drain(cy)); got != "error:home_locked" {
		t.Fatalf("Cy back from the street: %s", got)
	}
}

// R5 (G1313): houses_logout and acl_keys_remove walk visitors out of every floor of the house.
func TestWalkOutsReachEveryFloor(t *testing.T) {
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, house(7))
	r.pass(bo, 7, "Ada", false)
	r.atDoor(bo, 7) // knocks come from the owner's home street, at the house's door
	r.pass(cy, 7, "Ada", true)
	drain(bo)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	r.join(bo, "HOUSE_7_1")
	r.join(cy, "HOUSE_7_2")
	drain(bo)
	drain(cy)
	r.hub.Disconnect(ada)
	if f := only(t, drain(bo), "home_out"); f["why"] != "owner_left" || bo.Street() != "" {
		t.Fatalf("Bo upstairs goes out: %v (%q)", f, bo.Street())
	}
	if cy.Street() != "HOUSE_7_2" {
		t.Fatalf("Cy has a key and stays upstairs: %q", cy.Street())
	}
	ada = r.connect(7, "Ada")
	drain(cy)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.keyProof(7, 11, false)})
	frames := drain(cy)
	if got := buddyKinds(frames); got != "home_key,home_out" || frames[1]["why"] != "revoked" || cy.Street() != "" {
		t.Fatalf("Cy's key taken back upstairs: %v (%q)", frames, cy.Street())
	}
}

// The owner's apartment (the game's js/apartment.js, Austin 2026-11-30) keeps the house's door rules:
// a key or the owner's word lets a visitor into APT_<owner>, a knock reaches an owner standing in it,
// and the owner going offline or a key taken back walks visitors out of it.
// aptHall is Gregarious Towers, floor 2: Ada holds its door 240 in the apartment tests.
const aptHall = "GDOBRNDMU2V2Q34"

// atAptDoor stands cl in the hall of owner's apartment, at its door (quarter.heldOn says they hold one there).
func (r *homesRig) atAptDoor(cl *Client, owner int64) {
	r.quart.held[aptHall+"#"+strconv.FormatInt(owner, 10)] = 240
	r.join(cl, aptHall)
	drain(cl)
}

func TestTheApartmentKeepsTheHousesDoor(t *testing.T) {
	for street, want := range map[string]int64{"APT_7": 7, "APT_07": 0, "APT_": 0, "APT_x": 0, "HOUSE_7": 0} {
		if got := apartmentOwner(street); got != want {
			t.Fatalf("apartmentOwner(%q) = %d, want %d", street, got, want)
		}
	}
	if o, house := homeOwner("APT_7"); o != 0 || house {
		t.Fatal("the apartment is no home street for drops, machines or summons")
	}
	r := newHomesRig(t)
	ada, bo, cy := r.connect(7, "Ada"), r.connect(9, "Bo"), r.connect(11, "Cy")
	r.join(ada, "APT_7")
	drain(ada)
	r.pass(bo, 7, "Ada", false)
	r.pass(cy, 7, "Ada", true)
	drain(bo)
	drain(cy)
	r.join(bo, "APT_7")
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("no key: %s", got)
	}
	// A house key is the house's (Glitch kept keys per place: inc_acl_keys.js acl_keys_player_has_key).
	r.join(cy, "APT_7")
	if got := buddyKinds(drain(cy)); got != "error:home_locked" {
		t.Fatalf("a house key does not open the apartment: %s", got)
	}
	r.atAptDoor(cy, 7)
	r.do(cy, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(cy), "home_knock_sent")
	only(t, drain(ada), "home_knocked")
	r.do(ada, map[string]any{"t": "home_answer", "id": 11, "allow": false})
	drain(cy)
	// Ada in her apartment is at home: Bo's knock at its door, in its hall, reaches her.
	r.atAptDoor(bo, 7)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	only(t, drain(ada), "home_knocked")
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	f := only(t, drain(bo), "home_let_in")
	if f["at"] != placeApartment {
		t.Fatalf("let into the apartment: %v", f)
	}
	if c := insideClaims(t, f["inside"].(string)); c.At != placeApartment || c.Sub != 9 || c.O != 7 {
		t.Fatalf("the site's proof names the apartment: %+v", c)
	}
	// A fresh pass while let in brings the apartment's proof, not the house's.
	r.pass(bo, 7, "Ada", false)
	if ok := only(t, drain(bo), "home_pass_ok"); ok["inside"] != nil || ok["insideApt"] == nil || insideClaims(t, ok["insideApt"].(string)).At != placeApartment {
		t.Fatalf("pass ok: %v", ok)
	}
	r.join(bo, "APT_7")
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("let in: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "joined" {
		t.Fatalf("a let-in visitor's coming in is no key-holder's: %s", got)
	}
	r.hub.Disconnect(ada)
	if got := buddyKinds(drain(bo)); got != "left,home_out" || bo.Street() != "" {
		t.Fatalf("Bo goes out of the apartment: %s (%q)", got, bo.Street())
	}
}

// A knock on the apartment's door finds its owner only in the apartment (houses_is_at_home: the place
// knocked on), never on the home street or in the house, where a yes would let a visitor into an empty
// apartment; and a knock on the house's door finds nobody home while the owner is in the apartment.
func TestAnApartmentKnockNeedsItsOwnerInside(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.atAptDoor(bo, 7)
	for _, street := range []string{home(7), house(7), "HOUSE_7_1"} {
		r.join(ada, street)
		drain(ada)
		r.now = r.now.Add(homeKnockEvery * 2) // past the knock rate limit
		r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
		if f := only(t, drain(bo), "home_refused"); f["why"] != "away" || f["text"] != "The owner of this location (Ada) is not at home right now" {
			t.Fatalf("Ada on %s: %v", street, f)
		}
		if got := buddyKinds(drain(ada)); got != "" {
			t.Fatalf("Ada on %s hears no knock: %s", street, got)
		}
	}
	r.join(ada, "APT_7")
	drain(ada)
	// The house's door (Bo on the home street) while Ada is in her apartment: nobody home.
	r.atDoor(bo, 7)
	r.now = r.now.Add(homeKnockEvery * 2)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("the house's door while Ada is in her apartment: %v", f)
	}
	r.atAptDoor(bo, 7)
	r.now = r.now.Add(homeKnockEvery * 2)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	only(t, drain(ada), "home_knocked")
}

// A yes opens the place knocked on only (house_auth per door): the house's let-in never opens the
// apartment, the apartment's never the house.
func TestALetInOpensOnlyThePlaceKnockedOn(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.join(ada, home(7))
	drain(ada)
	r.atDoor(bo, 7)
	drain(ada)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo), "home_knock_sent")
	only(t, drain(ada), "home_knocked")
	r.do(ada, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	if f := only(t, drain(bo), "home_let_in"); f["at"] != placeHouse || insideClaims(t, f["inside"].(string)).At != placeHouse {
		t.Fatalf("let into the house, its proof the house's: %v", f)
	}
	r.join(bo, house(7))
	if f := drain(bo); f[0]["t"] != "street" {
		t.Fatalf("the house opens: %v", f)
	}
	r.join(bo, "APT_7")
	if got := buddyKinds(drain(bo)); got != "error:home_locked" {
		t.Fatalf("the empty apartment stays shut: %s", got)
	}

	r2 := newHomesRig(t)
	ada2, bo2 := r2.connect(7, "Ada"), r2.connect(9, "Bo")
	r2.pass(bo2, 7, "Ada", false)
	r2.join(ada2, "APT_7")
	drain(ada2)
	r2.atAptDoor(bo2, 7)
	r2.do(bo2, map[string]any{"t": "home_knock", "owner": 7})
	only(t, drain(bo2), "home_knock_sent")
	only(t, drain(ada2), "home_knocked")
	r2.do(ada2, map[string]any{"t": "home_answer", "id": 9, "allow": true})
	only(t, drain(bo2), "home_let_in")
	r2.join(bo2, "APT_7")
	if f := drain(bo2); f[0]["t"] != "street" {
		t.Fatalf("the apartment opens: %v", f)
	}
	r2.join(bo2, house(7))
	if got := buddyKinds(drain(bo2)); got != "error:home_locked" {
		t.Fatalf("the house stays shut: %s", got)
	}
}

// The door is where the knocker stands, never what the knock says: "at":"apartment" from anywhere but the
// owner's apartment hall is no apartment knock (from elsewhere refused, from the home street the house's).
func TestAForgedDoorIsRefused(t *testing.T) {
	r := newHomesRig(t)
	ada, bo := r.connect(7, "Ada"), r.connect(9, "Bo")
	r.pass(bo, 7, "Ada", false)
	r.join(ada, "APT_7")
	drain(ada)
	for _, street := range []string{"GA5101HF7F429V5", aptHall} {
		r.join(bo, street) // the hall, but Ada holds no door there yet
		drain(bo)
		r.now = r.now.Add(homeKnockEvery * 2)
		r.do(bo, map[string]any{"t": "home_knock", "owner": 7, "at": "apartment"})
		if f := only(t, drain(bo), "home_refused"); f["why"] != "door" {
			t.Fatalf("a knock from %s: %v", street, f)
		}
	}
	r.atDoor(bo, 7)
	r.now = r.now.Add(homeKnockEvery * 2)
	r.do(bo, map[string]any{"t": "home_knock", "owner": 7, "at": "apartment"})
	if f := only(t, drain(bo), "home_refused"); f["why"] != "away" {
		t.Fatalf("from the home street it is the house's door, and Ada is in her apartment: %v", f)
	}
	if got := buddyKinds(drain(ada)); got != "" {
		t.Fatalf("Ada hears no forged knock: %s", got)
	}
}

// A pass says "key" as the site saw it when it signed it, good for up to homePassLife: once the owner
// takes the key back (home_key_tell), resending that older pass opens nothing; a key given again opens
// the door with a pass signed after it.
func TestAKeyTakenBackIsGoneWhateverAnOldPassSays(t *testing.T) {
	r := newHomesRig(t)
	ada, cy := r.connect(7, "Ada"), r.connect(11, "Cy")
	r.join(ada, house(7))
	drain(ada)
	old := r.passToken(11, 7, "Ada", true)
	r.do(cy, map[string]any{"t": "home_pass", "token": old})
	if ok := only(t, drain(cy), "home_pass_ok"); ok["key"] != true {
		t.Fatalf("the key: %v", ok)
	}
	r.join(cy, house(7))
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("a key opens the house: %v", f)
	}
	drain(ada)
	r.now = r.now.Add(time.Minute)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.keyProof(7, 11, false)})
	drain(cy)
	r.now = r.now.Add(homePassEvery * 2)
	r.do(cy, map[string]any{"t": "home_pass", "token": old})
	if ok := only(t, drain(cy), "home_pass_ok"); ok["key"] != false {
		t.Fatalf("the old pass's key after it was taken back: %v", ok)
	}
	r.join(cy, house(7))
	if got := buddyKinds(drain(cy)); got != "error:home_locked" {
		t.Fatalf("an old pass reopens nothing: %s", got)
	}
	// Given again: a pass signed since opens the door.
	r.now = r.now.Add(time.Minute)
	r.do(ada, map[string]any{"t": "home_key_tell", "token": r.keyProof(7, 11, true)})
	drain(cy)
	r.now = r.now.Add(time.Second)
	r.pass(cy, 7, "Ada", true)
	if ok := only(t, drain(cy), "home_pass_ok"); ok["key"] != true {
		t.Fatalf("a key given again: %v", ok)
	}
	r.join(cy, house(7))
	if f := drain(cy); f[0]["t"] != "street" {
		t.Fatalf("the new key opens the house: %v", f)
	}
}

// M2: blocking a visitor via buddies_watch or signed buddy_block (even when owner is offline)
// immediately clears authed/passes and evicts the visitor from HOME_, HOUSE_, APT_, TREE_, TOWER_.
func TestBlockingEvictsVisitorFromAllHomeStreetsImmediately(t *testing.T) {
	savedHomeSecret := homesSecretForTest
	savedBuddySecret := buddySecretForTest
	homesSecretForTest = homesTestSecret
	buddySecretForTest = homesTestSecret
	defer func() {
		homesSecretForTest = savedHomeSecret
		buddySecretForTest = savedBuddySecret
	}()

	now := time.Unix(1_700_000_000, 0)
	var hm *homes
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module { hm = newHomes(h).(*homes); return hm },
		newBuddies,
	}
	hub := NewHub(func() time.Time { return now })
	modules = saved
	defer hub.Shutdown()

	send := func(cl *Client, msg map[string]any) {
		(&buddyRig{hub: hub}).do(cl, msg)
	}
	passTok := func(visitor, owner int64) string {
		return signBuddy(homesTestSecret, map[string]any{
			"k": "home", "sub": visitor, "o": owner, "name": "Ada",
			"key": 1, "aptKey": 1, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		})
	}
	watchTok := func(owner int64, ign string) string {
		return signBuddy(homesTestSecret, map[string]any{
			"k": "buddies", "sub": owner, "b": "", "r": "", "i": ign,
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
		})
	}

	ada := hub.Connect(Claims{Sub: 7, Name: "Ada"})
	bo := hub.Connect(Claims{Sub: 9, Name: "Bo"})
	drain(ada)
	drain(bo)

	// 1. Live block via buddies_watch evicts Bo from HOME_, HOUSE_, APT_, TREE_, TOWER_.
	for _, st := range []string{"HOME_7", "HOUSE_7", "HOUSE_7_1", "APT_7", "TREE_7", "TOWER_7_0"} {
		now = now.Add(10 * time.Second)
		// Clear ignore first so Bo can enter.
		send(ada, map[string]any{"t": "buddies_watch", "token": watchTok(7, "")})
		drain(ada)
		send(bo, map[string]any{"t": "home_pass", "token": passTok(9, 7)})
		hub.mu.Lock()
		if hm.authed[7] == nil {
			hm.authed[7] = map[int64]map[string]bool{}
		}
		hm.authed[7][9] = map[string]bool{placeHouse: true}
		hub.mu.Unlock()
		send(bo, map[string]any{"t": "join", "street": st})
		if bo.Street() != st {
			t.Fatalf("Bo failed to join %s (got %q: %v)", st, bo.Street(), drain(bo))
		}
		drain(bo)

		// Now Ada blocks Bo (id 9 -> base36 "9") via buddies_watch.
		send(ada, map[string]any{"t": "buddies_watch", "token": watchTok(7, "9")})
		out := kinds(drain(bo), "home_out")
		if len(out) != 1 || out[0]["why"] != "blocked" || bo.Street() != "" {
			t.Fatalf("street %s: expected immediate blocked eviction, got out=%v street=%q", st, out, bo.Street())
		}
		hub.mu.Lock()
		if hm.authed[7][9] != nil || hm.passes[9][7] != nil {
			hub.mu.Unlock()
			t.Fatalf("street %s: authed and passes must be cleared", st)
		}
		hub.mu.Unlock()
	}

	// 2. Offline block via signed service call buddy_block (and buddy-block alias) evicts Bo immediately.
	now = now.Add(10 * time.Second)
	send(ada, map[string]any{"t": "buddies_watch", "token": watchTok(7, "")})
	hub.Disconnect(ada)
	send(bo, map[string]any{"t": "home_pass", "token": passTok(9, 7)})
	send(bo, map[string]any{"t": "join", "street": "HOME_7"})
	if bo.Street() != "HOME_7" {
		t.Fatalf("Bo should stand on HOME_7, got %q", bo.Street())
	}
	drain(bo)

	code, _ := serviceHandlers["buddy_block"](hub, []byte(`{"owner":7,"visitor":9}`))
	if code != 200 {
		t.Fatalf("buddy_block code = %d", code)
	}
	if out := kinds(drain(bo), "home_out"); len(out) != 1 || out[0]["why"] != "blocked" || bo.Street() != "" {
		t.Fatalf("offline buddy_block eviction failed: out=%v street=%q", out, bo.Street())
	}
	// Bo cannot re-enter with a fresh pass because buddies ignores state was updated even while owner was offline.
	now = now.Add(10 * time.Second)
	send(bo, map[string]any{"t": "home_pass", "token": passTok(9, 7)})
	drain(bo)
	send(bo, map[string]any{"t": "join", "street": "HOME_7"})
	if bo.Street() == "HOME_7" {
		t.Fatal("Bo must stay blocked after offline buddy_block")
	}
}
