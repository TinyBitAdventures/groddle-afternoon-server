package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// A Group Hall's Community Machine Room (ours, Austin 2026-12-02; the game's
// public/js/group-hall-room.js): "GHALLROOM00692", behind the hall's hut door,
// keeps the hall's gate (inc_pols.js pols_canEnter 286-349), so only the
// group's members stand in it, see each other there and read or pin its
// Notice Board (data/boards.json lists each built hall's room).

const (
	hallRoom694 = "GHALLROOM00694"
	hallJob692  = "692"
	hallLot692  = "GLI32N0F1UD114O" // Archimedes Acres
	hallRoom692 = "GHALLROOM00692"
)

func TestHallRoomIsItsHallsPlace(t *testing.T) {
	hallFeaturesFor(t)
	r, _ := newHallRig(t, "", time.Unix(1_700_000_000, 0))
	for street, want := range map[string]string{
		hallRoom694:           hallJob,
		"L" + hallRoom694[1:]: hallJob,
		"GHALLROOM00692":      "692",
		"GHALLROOM00697":      "697",
		"GHALLROOM00062":      "", // a street project, no hall
		"GHALLROOM09999":      "",
		"GHALLROOM":           "",
		hallBoard:             "",
	} {
		if got := r.m.hallStreetJob(street); got != want {
			t.Errorf("%s: %q, want %q", street, got, want)
		}
	}
}

func TestHallRoomLetsInMembersOnly(t *testing.T) {
	hallFeaturesFor(t)
	r, _ := newHallRig(t, "", time.Unix(1_700_000_000, 0))
	lists := map[int64]map[int64]bool{1: {hallGroup1: true}}
	hallMembers(r, lists)
	a := r.player(1, "Ada", hallBoard)
	drain(a)
	// Not built: its room stays shut, as its street does.
	r.do(a, map[string]any{"t": "join", "street": hallRoom694})
	if got := hallErrors(drain(a), "hall_members"); len(got) != 1 || got[0] != hallTextNotBuilt || a.Street() != hallBoard {
		t.Fatalf("unbuilt hall's room: %v on %s", got, a.Street())
	}
	r.ownHall(a)
	drain(a)
	b := r.player(2, "Bo", hallBoard)
	c := r.player(3, "Cy", hallBoard)
	drain(b)
	drain(c)
	lists[3] = map[int64]bool{hallGroup1: true}
	// Two members go in, and each sees the other there.
	r.do(a, map[string]any{"t": "join", "street": hallStreet694})
	r.do(a, map[string]any{"t": "join", "street": hallRoom694})
	drain(a)
	r.do(c, map[string]any{"t": "join", "street": hallRoom694})
	if got := hallErrors(drain(c), "hall_members"); len(got) != 0 || c.Street() != hallRoom694 || a.Street() != hallRoom694 {
		t.Fatalf("members: %v; Ada on %s, Cy on %s", got, a.Street(), c.Street())
	}
	joined := kinds(drain(a), "joined")
	if len(joined) != 1 || fmt.Sprint(joined[0]["player"].(map[string]any)["id"]) != "3" {
		t.Fatalf("Ada sees Cy come in: %v", joined)
	}
	// Anyone else hears Glitch's words and stays where they were; nobody in the room sees them.
	r.do(b, map[string]any{"t": "join", "street": hallRoom694})
	want := "The location is the property of Ada Pals, and you are not a member."
	if got := hallErrors(drain(b), "hall_members"); len(got) != 1 || got[0] != want || b.Street() != hallBoard {
		t.Fatalf("non-member: %v on %s", got, b.Street())
	}
	if got := kinds(drain(a), "joined"); len(got) != 0 {
		t.Fatalf("a refused join reached the room: %v", got)
	}
	// Leaving the group walks Cy out of the room too.
	lists[3] = map[int64]bool{}
	r.hub.mu.Lock()
	r.m.hallRecheck(c)
	r.hub.mu.Unlock()
	out := kinds(drain(c), "hall_out")
	if len(out) != 1 || out[0]["job"] != hallJob || out[0]["text"] != want || c.Street() != "" {
		t.Fatalf("left the group: %v on %q", out, c.Street())
	}
}

// The room's Notice Board, with the projects and boards modules on one hub.
type hallRoomRig struct {
	*projRig
	b    *boards
	site *fakeBoardSite
	hall *fakeHallSite
	wait []func()
}

func newHallRoomRig(t *testing.T) *hallRoomRig {
	led := newFakeProjectLedger()
	r := &hallRoomRig{projRig: &projRig{t: t, led: led, now: time.Unix(1_700_000_000, 0)}, site: newFakeBoardSite()}
	r.hall = newFakeHallSite(led)
	r.hall.members[hallGroup1] = map[int64]bool{1: true}
	r.hall.names[hallGroup1] = "Ada Pals"
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module {
			var table projTable
			if err := json.Unmarshal(projectsJSON, &table); err != nil {
				t.Fatal(err)
			}
			r.m = newProjectsWith(h, table, "")
			r.m.ledger = led
			r.m.halls = r.hall
			r.m.spawn = func(fn func()) { fn() }
			r.m.rng = func() float64 { return 0.01 }
			return r.m
		},
		func(h *Hub) Module { r.b = newBoards(h).(*boards); return r.b },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.b.site = r.site
	r.b.spawn = func(fn func()) { r.wait = append(r.wait, fn) }
	n := 0
	r.b.newID = func() string { n++; return fmt.Sprintf("%016x", n) }
	r.b.load()
	r.boards()
	return r
}

// boards runs the boards module's site calls waiting, and the hub's answers to them.
func (r *hallRoomRig) boards() {
	for i := 0; i < 20 && (len(r.wait) > 0 || r.hasDue()); i++ {
		w := r.wait
		r.wait = nil
		for _, fn := range w {
			fn()
		}
		r.settle()
	}
}

func (r *hallRoomRig) hasDue() bool {
	for _, tm := range r.timers {
		if tm.d == 0 && !tm.stopped {
			return true
		}
	}
	return false
}

// ownHall692 claims and builds Archimedes Acres's hall (job 692) for hallGroup1 by player a.
func (r *hallRoomRig) ownHall692(a *Client) {
	r.t.Helper()
	r.led.currants[a.ID()] += 1000
	r.do(a, map[string]any{"t": "project_claim", "job": hallJob692, "group": hallGroup1})
	r.settle()
	for i := 0; i < 6; i++ {
		row := r.m.st.Jobs[hallJob692]
		if row != nil && row.Hall != nil && row.Hall.Owned {
			return
		}
		r.fill(a, hallJob692)
		r.now = r.now.Add(301 * time.Second)
		r.settle()
	}
	r.t.Fatalf("hall 692 not owned: %+v", r.m.st.Jobs[hallJob692])
}

func boardStates(msgs []map[string]any, street string) []map[string]any {
	var out []map[string]any
	for _, m := range kinds(msgs, "board_state") {
		if m["street"] == street {
			out = append(out, m)
		}
	}
	return out
}

func TestHallRoomBoardIsForMembersOnly(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallRoomRig(t)
	if !r.b.hasBoard(hallRoom692) || !r.b.hasBoard("GHALLROOM00697") {
		t.Fatal("data/boards.json hangs a Notice Board in each built hall's room")
	}
	lists := map[int64]map[int64]bool{7: {hallGroup1: true}, 9: {hallGroup1: true}}
	hallMembers(r.projRig, lists)
	r.hall.members[hallGroup1] = map[int64]bool{7: true, 9: true}
	ada := r.player(7, "Ada", hallLot692)
	r.ownHall692(ada)
	bo := r.player(9, "Bo", hallLot692)
	cy := r.player(11, "Cy", hallLot692)
	drain(ada)
	drain(bo)
	drain(cy)
	r.do(ada, map[string]any{"t": "join", "street": hallRoom692, "x": 100, "y": -100})
	r.do(bo, map[string]any{"t": "join", "street": hallRoom692, "x": 300, "y": -100})
	if got := boardStates(drain(ada), hallRoom692); len(got) != 1 || ada.Street() != hallRoom692 {
		t.Fatalf("a member in the room reads its board: %v on %s", got, ada.Street())
	}
	if got := boardStates(drain(bo), hallRoom692); len(got) != 1 {
		t.Fatalf("the other member reads it too: %v", got)
	}
	// A member pins a note; the other member in the room sees it go up.
	r.do(ada, map[string]any{"t": "board_pin", "ref": "r1", "board": 0, "note": map[string]any{"title": "Fuel", "body": "Fuelmaker is full."}})
	r.boards()
	if got := kinds(drain(bo), "board_added"); len(got) != 1 || got[0]["street"] != hallRoom692 {
		t.Fatalf("Bo sees Ada's note: %v", got)
	}
	if n := r.site.count(hallRoom692); n != 1 {
		t.Fatalf("the site keeps the room's note: %d", n)
	}
	drain(ada)
	// Someone not in the group never gets in, so never reads the board, and cannot pin from outside.
	r.do(cy, map[string]any{"t": "join", "street": hallRoom692, "x": 100, "y": -100})
	msgs := drain(cy)
	if got := hallErrors(msgs, "hall_members"); len(got) != 1 || cy.Street() != hallLot692 {
		t.Fatalf("non-member: %v on %s", got, cy.Street())
	}
	if got := boardStates(msgs, hallRoom692); len(got) != 0 {
		t.Fatalf("a non-member read the room's board: %v", got)
	}
	r.do(cy, map[string]any{"t": "board_pin", "ref": "r2", "board": 0, "note": map[string]any{"title": "Hi", "body": "Let me in."}})
	r.boards()
	if n := r.site.count(hallRoom692); n != 1 {
		t.Fatalf("a non-member's pin reached the room's board: %d", n)
	}
	if got := kinds(drain(ada), "board_added"); len(got) != 0 {
		t.Fatalf("the room saw a non-member's note: %v", got)
	}
}

// —— Hall upgrades (group_hall_upgrades.go; the game's js/group-hall-upgrades.js) ——

const hallStreet692 = "GA51318ODPB2UF7"

func TestHallUpgradesWaitForTheHallAndEachOther(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallRoomRig(t)
	garden, mining := r.m.t.Jobs["hall692-garden"], r.m.t.Jobs["hall692-mining"]
	if garden.Kind != "hallup" || garden.Hall != hallJob692 || garden.After != "" || len(garden.Offer) != 1 || garden.Offer[0] != hallStreet692 {
		t.Fatalf("data/projects.json garden: %+v", garden)
	}
	if mining.Kind != "hallup" || mining.After != "hall692-garden" {
		t.Fatalf("data/projects.json mining: %+v", mining)
	}
	// Not owned: nothing goes in.
	if why := r.m.hallUpgradeGate("hall692-garden", garden); why != hallUpTextNoHall {
		t.Fatalf("unowned: %q", why)
	}
	hallMembers(r.projRig, map[int64]map[int64]bool{7: {hallGroup1: true}})
	r.hall.members[hallGroup1] = map[int64]bool{7: true}
	ada := r.player(7, "Ada", hallLot692)
	r.ownHall692(ada)
	r.do(ada, map[string]any{"t": "join", "street": hallStreet692, "x": 100, "y": -100})
	if ada.Street() != hallStreet692 {
		t.Fatalf("member on the hall street: %s", ada.Street())
	}
	drain(ada)
	// The Mining Area waits for the garden.
	if _, why := r.m.gate(ada, "hall692-mining"); why != hallUpTextAfter {
		t.Fatalf("mining first: %q", why)
	}
	// The garden waits for the founder or an officer to start it (the site's hall_upgrade_start).
	if _, why := r.m.gate(ada, "hall692-garden"); why != hallUpTextStart {
		t.Fatalf("garden before its start: %q", why)
	}
	r.startUpgrade("garden", http.StatusOK)
	if _, why := r.m.gate(ada, "hall692-garden"); why != "" {
		t.Fatalf("garden: %q", why)
	}
	if got := r.m.upgradeOn(hallStreet692); got != "" {
		t.Fatalf("nothing built yet: %q", got)
	}
	r.hub.mu.Lock()
	r.m.row("hall692-garden")
	r.hub.mu.Unlock()
	r.fill(ada, "hall692-garden")
	if row := r.m.st.Jobs["hall692-garden"]; row == nil || row.Done <= 0 {
		t.Fatalf("garden not built: %+v", row)
	}
	if got := r.m.upgradeOn(hallStreet692); got != "garden" {
		t.Fatalf("the street's layout after the garden: %q", got)
	}
	if _, why := r.m.gate(ada, "hall692-mining"); why != hallUpTextStart {
		t.Fatalf("mining after the garden, before its start: %q", why)
	}
	r.startUpgrade("mining", http.StatusOK)
	if _, why := r.m.gate(ada, "hall692-mining"); why != "" {
		t.Fatalf("mining after the garden: %q", why)
	}
	r.hub.mu.Lock()
	r.m.row("hall692-mining")
	r.hub.mu.Unlock()
	built := r.fill(ada, "hall692-mining")
	if got := r.m.upgradeOn(hallStreet692); got != "mining" {
		t.Fatalf("the street's layout after the mining area: %q", got)
	}
	// Everyone is told (project_built), as for a street project.
	if got := kinds(built, "project_built"); len(got) == 0 {
		t.Fatal("no project_built")
	}
	// Doon Way's hall is untouched.
	if got := r.m.upgradeOn("GA947SLPDPB22IF"); got != "" {
		t.Fatalf("697: %q", got)
	}
}

// startUpgrade sends the site's hall_upgrade_start for Archimedes Acres's hall's upgrade key, by its group.
func (r *hallRoomRig) startUpgrade(key string, want int) map[string]string {
	r.t.Helper()
	b, _ := json.Marshal(map[string]any{"job": hallJob692, "key": key, "group": hallGroup1, "by": "Ada"})
	code, ans := hallUpgradeStartService(r.hub, b)
	if code != want {
		r.t.Fatalf("hall_upgrade_start %s: %d %v, want %d", key, code, ans, want)
	}
	out, _ := ans.(map[string]string)
	return out
}

// The founder or an officer starts each upgrade (stage 1, Austin 2026-12-07): the site's signed call
// opens it, the hall street hears the row's "begun", and a start survives a restart (projects-file).
func TestHallUpgradeStartsBeforeItTakesAnything(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallRoomRig(t)
	// Not owned yet: refused with the gate's words.
	if a := r.startUpgrade("garden", http.StatusConflict); a["message"] != hallUpTextNoHall {
		t.Fatalf("unowned: %v", a)
	}
	hallMembers(r.projRig, map[int64]map[int64]bool{7: {hallGroup1: true}})
	r.hall.members[hallGroup1] = map[int64]bool{7: true}
	ada := r.player(7, "Ada", hallLot692)
	r.ownHall692(ada)
	r.do(ada, map[string]any{"t": "join", "street": hallStreet692, "x": 100, "y": -100})
	drain(ada)
	// Bad calls; another group; the mining area before the garden.
	for _, body := range []string{`{}`, `{"job":"692","key":"pool","group":1,"by":"Ada"}`, `{"job":"692","key":"garden","group":0}`, `nope`} {
		if code, _ := hallUpgradeStartService(r.hub, []byte(body)); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	b, _ := json.Marshal(map[string]any{"job": hallJob692, "key": "garden", "group": hallGroup1 + 99, "by": "Bo"})
	if code, ans := hallUpgradeStartService(r.hub, b); code != http.StatusConflict || ans.(map[string]string)["message"] != hallUpTextNotOurs {
		t.Fatalf("another group: %d %v", code, ans)
	}
	if a := r.startUpgrade("mining", http.StatusConflict); a["message"] != hallUpTextAfter {
		t.Fatalf("mining first: %v", a)
	}
	// Started: the hall street hears the row begun, by whom.
	if a := r.startUpgrade("garden", http.StatusOK); a["status"] != "started" || a["upgrade"] != "hall692-garden" {
		t.Fatalf("start: %v", a)
	}
	var row map[string]any
	for _, f := range kinds(drain(ada), "project_state") {
		if f["job"] == "hall692-garden" {
			row, _ = f["row"].(map[string]any)
		}
	}
	if row == nil || row["begun"] != true || row["begunBy"] != "Ada" || row["begunAt"] == nil || row["started"].(float64) != 0 {
		t.Fatalf("the begun row: %v", row)
	}
	// Twice is once.
	if a := r.startUpgrade("garden", http.StatusOK); a["status"] != "already" {
		t.Fatalf("again: %v", a)
	}
	// Kept in the projects state file.
	r.hub.mu.Lock()
	saved, err := json.Marshal(r.m.st)
	r.hub.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var back projState
	if err := json.Unmarshal(saved, &back); err != nil || !hallUpgradeStarted(back.Jobs["hall692-garden"]) || back.Jobs["hall692-garden"].UpStart.By != "Ada" {
		t.Fatalf("the start in the state file: %v %+v", err, back.Jobs["hall692-garden"])
	}
	// An upgrade from before starts were asked (given to already) counts as begun.
	if !hallUpgradeStarted(&projRow{Started: 1}) || !hallUpgradeStarted(&projRow{Done: 1}) || hallUpgradeStarted(&projRow{}) || hallUpgradeStarted(nil) {
		t.Fatal("old rows")
	}
	// A row of another kind carries no "begun".
	if _, ok := r.m.rowJSON(hallJob692, nil, 0)["begun"]; ok {
		t.Fatal("a hall row has begun")
	}
}

func TestHallGardenOpensOnceItsUpgradeIsBuilt(t *testing.T) {
	hallFeaturesFor(t)
	r := newGardenRig(t, false)
	if !gardenWorldData.upgraded[hallStreet692] || gardenWorldData.streets[hallStreet692]["default"] == nil {
		t.Fatal("data/gardens.json: the hall's garden bed, shut until built")
	}
	built := ""
	r.hub.mu.Lock()
	r.hub.provided["projects.upgrade"] = func(street string) string {
		if street == hallStreet692 {
			return built
		}
		return ""
	}
	r.hub.mu.Unlock()
	b := gardenWorldData.streets[hallStreet692]["default"]
	a := r.player(7, "Ada", hallStreet692, b.x, b.y)
	drain(a)
	r.send(a, map[string]any{"t": "garden_sync"})
	if got := kinds(drain(a), "gardens"); len(got) != 1 || got[0]["none"] != true {
		t.Fatalf("before the garden is built: %v", got)
	}
	r.send(a, map[string]any{"t": "garden_act", "req": 1, "id": "default:0-0", "verb": "hoe"})
	if got := kinds(drain(a), "garden_done"); len(got) == 1 && got[0]["status"] != "refused" {
		t.Fatalf("an act on a garden not built: %v", got)
	}
	built = "garden"
	r.send(a, map[string]any{"t": "garden_sync"})
	got := kinds(drain(a), "gardens")
	if len(got) != 1 || got[0]["none"] == true || got[0]["beds"] == nil {
		t.Fatalf("once built: %v", got)
	}
	// It stays open with the Mining Area built on it.
	built = "mining"
	r.send(a, map[string]any{"t": "garden_sync"})
	if got := kinds(drain(a), "gardens"); len(got) != 1 || got[0]["none"] == true {
		t.Fatalf("after the mining area: %v", got)
	}
}

// The charter wall's upgrades (hall_upgrades, the site's signed call): a hall's finished upgrades
// with when each was finished, oldest first; none before any is built.
func TestHallUpgradesServiceListsFinishedUpgrades(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallRoomRig(t)
	call := func(body string) (int, map[string]any) {
		code, out := serviceHandlers["hall_upgrades"](r.hub, []byte(body))
		b, _ := json.Marshal(out)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return code, m
	}
	if code, _ := call(`{"job":""}`); code != 400 {
		t.Fatalf("no job: %d", code)
	}
	if code, out := call(`{"job":"692"}`); code != 200 || len(out["upgrades"].([]any)) != 0 {
		t.Fatalf("nothing built: %d %v", code, out)
	}
	r.hub.mu.Lock()
	r.m.row("hall692-mining").Done = 2000
	r.m.row("hall692-garden").Done = 1000
	r.m.row("hall697-garden").Done = 1500
	r.hub.mu.Unlock()
	_, out := call(`{"job":"692"}`)
	ups := out["upgrades"].([]any)
	if len(ups) != 2 {
		t.Fatalf("692's two upgrades: %v", ups)
	}
	first, second := ups[0].(map[string]any), ups[1].(map[string]any)
	if first["id"] != "garden" || first["job"] != "hall692-garden" || first["at"] != float64(1000) || second["id"] != "mining" || second["at"] != float64(2000) {
		t.Fatalf("oldest first, with ids and dates: %v", ups)
	}
}
