package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Group Halls together (group_hall_social.go): the open house, the group cabinet and the members' shop.

const (
	hsJob    = "692"             // Archimedes Acres's hall
	hsHall   = "GA51318ODPB2UF7" // its street (the job's target_street)
	hsLot    = "GLI32N0F1UD114O" // Archimedes Acres, the lot's street (the job's offer)
	hsGroup  = int64(12)
	hsRoom   = "HALLCLUB_692"
	hsAway   = "GA5101HF7F429V5"
	hsMember = int64(1)
	hsOther  = int64(2)
)

type fakeHallStore struct {
	cabs   []hallCabinetCall
	buys   []hallSdbCall
	answer hallStoreAnswer
}

func (f *fakeHallStore) hallCabinet(c hallCabinetCall) hallStoreAnswer {
	f.cabs = append(f.cabs, c)
	return f.answer
}

func (f *fakeHallStore) hallSdb(c hallSdbCall) hallStoreAnswer {
	f.buys = append(f.buys, c)
	return f.answer
}

type hallSocialRig struct {
	t      *testing.T
	hub    *Hub
	m      *hallSocial
	p      *projects
	ch     *channels
	site   *fakeHallStore
	lists  map[int64]map[int64]bool
	now    time.Time
	timers []*rigTimer
}

func newHallSocialRig(t *testing.T) *hallSocialRig {
	return newHallSocialRigAt(t, "", time.Time{})
}

// newHallSocialRigAt is newHallSocialRig with the open houses on state file path ("" none) and its
// clock at now (zero: the rig's own) from the start, so the file is read at that time.
func newHallSocialRigAt(t *testing.T, path string, now time.Time) *hallSocialRig {
	r := &hallSocialRig{t: t, now: time.Unix(1_700_000_000, 0), site: &fakeHallStore{}, lists: map[int64]map[int64]bool{hsMember: {hsGroup: true}}}
	if !now.IsZero() {
		r.now = now
	}
	savedFile := hallFileForTest
	hallFileForTest = path
	defer func() { hallFileForTest = savedFile }()
	saved := modules
	modules = []moduleFactory{
		func(h *Hub) Module {
			var table projTable
			if err := json.Unmarshal(projectsJSON, &table); err != nil {
				t.Fatal(err)
			}
			r.p = newProjectsWith(h, table, "")
			r.p.spawn = func(fn func()) { fn() }
			return r.p
		},
		func(h *Hub) Module {
			r.m = newHallSocial(h).(*hallSocial)
			r.m.site = r.site
			r.m.spawn = func(fn func()) { fn() }
			return r.m
		},
		func(h *Hub) Module { r.ch = newChannels(h).(*channels); return r.ch },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		tm := &rigTimer{d: d, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	r.hub.mu.Lock()
	r.hub.provided["channels.inGroup"] = func(id, group int64) bool { return r.lists[id][group] }
	// The hall is built and the group owns it (group_halls.go).
	r.p.st.Jobs[hsJob] = &projRow{Hall: &projHall{Owned: true, Group: hallGroup{ID: hsGroup, Name: "Ada Pals"}}}
	r.hub.mu.Unlock()
	return r
}

// settle runs the answers waiting (h.After(0)).
func (r *hallSocialRig) settle() {
	for i := 0; i < 10; i++ {
		fired := false
		for _, tm := range append([]*rigTimer{}, r.timers...) {
			if tm.d == 0 && !tm.stopped {
				tm.stopped = true
				tm.fn()
				fired = true
			}
		}
		if !fired {
			return
		}
	}
}

// fireDue runs every live timer due by now - start.
func (r *hallSocialRig) fireLong() {
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d > 0 && !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
}

func (r *hallSocialRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *hallSocialRig) at(id int64, name, street string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	r.do(cl, map[string]any{"t": "join", "street": street})
	drain(cl)
	return cl
}

func (r *hallSocialRig) service(fn func(*Hub, []byte) (int, any), body map[string]any) int {
	b, _ := json.Marshal(body)
	code, _ := fn(r.hub, b)
	return code
}

func (r *hallSocialRig) history(room string) []chanLine {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	var out []chanLine
	if rm := r.ch.rooms[room]; rm != nil {
		for _, l := range rm.history {
			// The featured street project's own notices (projects_featured.go) are not the hall's.
			if !strings.HasPrefix(l.Text, "The featured street project") {
				out = append(out, l)
			}
		}
	}
	return out
}

func TestHallOpenHouseLetsEveryoneInForAnHour(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	ada := r.at(hsMember, "Ada", hsLot)
	bo := r.at(hsOther, "Bo", hsLot)
	// Shut: Bo is kept out of the hall street and its room; Ada goes in.
	for _, street := range []string{hsHall, hsRoom} {
		r.do(bo, map[string]any{"t": "join", "street": street})
		if got := hallErrors(drain(bo), "hall_members"); len(got) != 1 || got[0] != "The location is the property of Ada Pals, and you are not a member." || bo.Street() != hsLot {
			t.Fatalf("shut %s: %v on %s", street, got, bo.Street())
		}
	}
	r.do(ada, map[string]any{"t": "join", "street": hsRoom})
	if ada.Street() != hsRoom {
		t.Fatalf("a member goes into the room: on %s", ada.Street())
	}
	drain(ada)

	// The site opens it for an hour and announces it.
	until := r.now.Add(time.Hour).UnixMilli()
	if code := r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": until, "by": "Ada", "announce": true}); code != http.StatusOK {
		t.Fatalf("hall_open: %d", code)
	}
	for _, cl := range []*Client{ada, bo} {
		got := kinds(drain(cl), "hall_open")
		if len(got) != 1 || got[0]["job"] != hsJob || int64(got[0]["until"].(float64)) != until || got[0]["announce"] != true || got[0]["name"] != "Ada Pals" || got[0]["by"] != "Ada" {
			t.Fatalf("hall_open to %s: %v", cl.Name(), got)
		}
	}
	if h := r.history("global"); len(h) != 1 || h[0].Text != "The Ada Pals hall is open: come visit!" || !h[0].Note {
		t.Fatalf("Global: %+v", h)
	}
	// Bo goes in now, the street and the room.
	r.do(bo, map[string]any{"t": "join", "street": hsHall})
	if bo.Street() != hsHall {
		t.Fatalf("open: Bo on %s", bo.Street())
	}
	r.now = r.now.Add(2 * time.Second)
	r.do(bo, map[string]any{"t": "join", "street": hsRoom})
	if bo.Street() != hsRoom {
		t.Fatalf("open: Bo in the room? %s %v", bo.Street(), drain(bo))
	}
	drain(ada)
	drain(bo)

	// Opened again within the hour: no second Global line.
	r.now = r.now.Add(10 * time.Minute)
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(time.Hour).UnixMilli(), "by": "Ada", "announce": true})
	if h := r.history("global"); len(h) != 1 {
		t.Fatalf("announced twice in an hour: %+v", h)
	}
	if got := kinds(drain(bo), "hall_open"); len(got) != 1 || got[0]["announce"] != false {
		t.Fatalf("second opening: %v", got)
	}
	drain(ada)

	// A new socket hears which halls are open.
	cy := r.hub.Connect(Claims{Sub: 3, Name: "Cy"})
	if got := kinds(drain(cy), "hall_open"); len(got) != 1 || got[0]["job"] != hsJob || got[0]["announce"] != false {
		t.Fatalf("connect replay: %v", got)
	}

	// The hour ends: Bo is walked out with the words, Ada stays.
	r.now = r.now.Add(61 * time.Minute)
	r.fireLong()
	msgs := drain(bo)
	if got := kinds(msgs, "hall_out"); len(got) != 1 || got[0]["text"] != "The open house is over." || got[0]["job"] != hsJob || bo.Street() != "" {
		t.Fatalf("walked out: %v on %q", msgs, bo.Street())
	}
	if got := kinds(msgs, "hall_open"); len(got) != 1 || got[0]["until"].(float64) != 0 {
		t.Fatalf("closed told: %v", got)
	}
	if ada.Street() != hsRoom || len(kinds(drain(ada), "hall_out")) != 0 {
		t.Fatalf("the member stays: %s", ada.Street())
	}
	// Shut again.
	r.do(bo, map[string]any{"t": "join", "street": hsHall})
	if got := hallErrors(drain(bo), "hall_members"); len(got) != 1 {
		t.Fatalf("shut again: %v on %s", got, bo.Street())
	}
	// A later opening (past the hour) is announced again.
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(time.Hour).UnixMilli(), "by": "Ada", "announce": true})
	if h := r.history("global"); len(h) != 2 {
		t.Fatalf("a later opening: %+v", h)
	}
}

func TestHallOpenHouseClosedEarlyAndBadCalls(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	bo := r.at(hsOther, "Bo", hsLot)
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(time.Hour).UnixMilli(), "by": "Ada"})
	if h := r.history("global"); len(h) != 0 {
		t.Fatalf("not announced: %+v", h)
	}
	r.do(bo, map[string]any{"t": "join", "street": hsRoom})
	if bo.Street() != hsRoom {
		t.Fatalf("open: %s", bo.Street())
	}
	drain(bo)
	r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": 0, "by": "Ada"})
	if got := kinds(drain(bo), "hall_out"); len(got) != 1 || bo.Street() != "" {
		t.Fatalf("closed early: %v on %q", got, bo.Street())
	}
	for _, body := range []map[string]any{
		{"group": 0, "job": hsJob, "until": 1},
		{"group": hsGroup, "job": "62", "until": r.now.Add(time.Hour).UnixMilli()}, // not a hall
		{"group": hsGroup, "job": "x'", "until": 1},
	} {
		if code := r.service(hallOpenService, body); code != http.StatusBadRequest {
			t.Fatalf("%v: %d", body, code)
		}
	}
	if code := r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "nope"}); code != http.StatusBadRequest {
		t.Fatalf("bad kind: %d", code)
	}
}

func TestHallCabinetIsTheMembersInTheRoom(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	ada := r.at(hsMember, "Ada", hsHall)
	op := "hcab-0123456789abcdef"
	frame := map[string]any{"t": "hall_cabinet_move", "group": hsGroup, "op": op, "kind": "put", "class": "apple", "n": 3}
	// On the hall street, not in its room.
	r.do(ada, frame)
	if got := kinds(drain(ada), "hall_cabinet_moved"); len(got) != 1 || got[0]["why"] != "away" || got[0]["text"] != "You need to be in the hall's room to do that." {
		t.Fatalf("away: %v", got)
	}
	// Bad frames.
	for _, bad := range []map[string]any{
		{"t": "hall_cabinet_move", "group": hsGroup, "op": "cab-0123456789abcdef", "kind": "put", "class": "apple", "n": 3},
		{"t": "hall_cabinet_move", "group": hsGroup, "op": op, "kind": "steal", "class": "apple", "n": 3},
		{"t": "hall_cabinet_move", "group": int64(99), "op": op, "kind": "put", "class": "apple", "n": 3},
	} {
		r.now = r.now.Add(2 * time.Second)
		r.do(ada, bad)
		if got := kinds(drain(ada), "hall_cabinet_moved"); len(got) != 1 || got[0]["why"] != "bad" {
			t.Fatalf("bad %v: %v", bad, got)
		}
	}
	if len(r.site.cabs) != 0 {
		t.Fatalf("site asked: %v", r.site.cabs)
	}
	r.do(ada, map[string]any{"t": "join", "street": hsRoom})
	bo := r.at(hsOther, "Bo", hsLot)
	r.lists[hsOther] = map[int64]bool{hsGroup: true}
	r.do(bo, map[string]any{"t": "join", "street": hsRoom})
	drain(ada)
	drain(bo)
	slot := int64(2)
	r.site.answer = hallStoreAnswer{Status: "settled", Kind: "put", Class: "apple", N: 3, Slot: &slot, Contents: json.RawMessage(`[null,null,{"classTsid":"apple","count":3}]`), Note: "Ada put 3 Apples in the group cabinet."}
	r.now = r.now.Add(2 * time.Second)
	r.do(ada, frame)
	r.settle()
	if len(r.site.cabs) != 1 || r.site.cabs[0].Actor != hsMember || r.site.cabs[0].Group != hsGroup || r.site.cabs[0].Op != op || r.site.cabs[0].Kind != "put" {
		t.Fatalf("site call: %+v", r.site.cabs)
	}
	got := kinds(drain(ada), "hall_cabinet_moved")
	if len(got) != 1 || got[0]["status"] != "settled" || got[0]["class"] != "apple" || got[0]["n"].(float64) != 3 || got[0]["slot"].(float64) != 2 || got[0]["contents"] == nil {
		t.Fatalf("settled: %v", got)
	}
	other := kinds(drain(bo), "hall_cabinet")
	if len(other) != 1 || other[0]["job"] != hsJob || other[0]["contents"] == nil {
		t.Fatalf("the room told: %v", other)
	}
	if h := r.history("group:12"); len(h) != 1 || h[0].Text != "Ada put 3 Apples in the group cabinet." {
		t.Fatalf("Activity line: %+v", h)
	}
	// The site refuses: the actor hears its words, nobody else, no line.
	r.site.answer = hallStoreAnswer{Status: "refused", Why: "member", Text: "Only the group's members can use its cabinet."}
	r.now = r.now.Add(2 * time.Second)
	r.do(ada, map[string]any{"t": "hall_cabinet_move", "group": hsGroup, "op": "hcab-1123456789abcdef", "kind": "take", "class": "apple", "n": 1})
	r.settle()
	if got := kinds(drain(ada), "hall_cabinet_moved"); len(got) != 1 || got[0]["status"] != "refused" || got[0]["why"] != "member" {
		t.Fatalf("refused: %v", got)
	}
	if len(kinds(drain(bo), "hall_cabinet")) != 0 || len(r.history("group:12")) != 1 {
		t.Fatalf("a refusal told the room")
	}
	// No ledger: off.
	r.m.site = nil
	r.now = r.now.Add(2 * time.Second)
	r.do(ada, map[string]any{"t": "hall_cabinet_move", "group": hsGroup, "op": "hcab-2123456789abcdef", "kind": "take", "class": "apple", "n": 1})
	if got := kinds(drain(ada), "hall_cabinet_moved"); len(got) != 1 || got[0]["why"] != "off" {
		t.Fatalf("off: %v", got)
	}
}

func TestHallShopSellsAtTheHallsFront(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	bo := r.at(hsOther, "Bo", hsAway)
	ada := r.at(hsMember, "Ada", hsHall)
	op := "hsdb-0123456789abcdef"
	frame := map[string]any{"t": "hall_sdb_buy", "group": hsGroup, "uid": 2, "op": op, "count": 3, "price": 12}
	r.do(bo, frame)
	if got := kinds(drain(bo), "hall_sdb_bought"); len(got) != 1 || got[0]["why"] != "away" || got[0]["text"] != "You need to be at the hall's front to buy that." {
		t.Fatalf("away: %v", got)
	}
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, map[string]any{"t": "hall_sdb_buy", "group": hsGroup, "uid": 9, "op": op, "count": 3, "price": 12})
	if got := kinds(drain(bo), "hall_sdb_bought"); len(got) != 1 || got[0]["why"] != "bad" {
		t.Fatalf("no such box: %v", got)
	}
	// On the lot street (the L name of the street works too).
	r.do(bo, map[string]any{"t": "join", "street": "L" + hsLot[1:]})
	watcher := r.at(5, "Di", hsLot)
	drain(bo)
	drain(ada)
	r.site.answer = hallStoreAnswer{Status: "settled", Class: "apple", UID: 2, N: 3, Price: 12, Total: 36, Stock: 7, Note: "Bo bought 3 Apples from the hall's shop for 36 currants."}
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, frame)
	r.settle()
	if len(r.site.buys) != 1 || r.site.buys[0].Buyer != hsOther || r.site.buys[0].Group != hsGroup || r.site.buys[0].UID != 2 || r.site.buys[0].Count != 3 || r.site.buys[0].Price != 12 {
		t.Fatalf("site: %+v", r.site.buys)
	}
	msgs := drain(bo)
	if got := kinds(msgs, "hall_sdb_bought"); len(got) != 1 || got[0]["status"] != "settled" || got[0]["total"].(float64) != 36 || got[0]["stock"].(float64) != 7 {
		t.Fatalf("bought: %v", got)
	}
	for _, cl := range []*Client{watcher, ada} {
		if got := kinds(drain(cl), "hall_shop"); len(got) != 1 || got[0]["uid"].(float64) != 2 || got[0]["stock"].(float64) != 7 || got[0]["job"] != hsJob {
			t.Fatalf("hall_shop to %s: %v", cl.Name(), got)
		}
	}
	if h := r.history("group:12"); len(h) != 1 || h[0].Text != "Bo bought 3 Apples from the hall's shop for 36 currants." {
		t.Fatalf("Activity line: %+v", h)
	}
	// A member on the hall street buys too.
	r.now = r.now.Add(5 * time.Second)
	r.do(ada, map[string]any{"t": "hall_sdb_buy", "group": hsGroup, "uid": 2, "op": "hsdb-1123456789abcdef", "count": 1, "price": 12})
	r.settle()
	if got := kinds(drain(ada), "hall_sdb_bought"); len(got) != 1 || got[0]["status"] != "settled" {
		t.Fatalf("from the hall street: %v", got)
	}
}

func TestHallNoteRoutesToTheRightStreets(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	ada := r.at(hsMember, "Ada", hsRoom)
	bo := r.at(hsOther, "Bo", hsLot)
	r.lists[3] = map[int64]bool{hsGroup: true}
	cy := r.at(3, "Cy", hsHall)
	r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "decor", "rev": 4})
	if got := kinds(drain(ada), "hall_decor"); len(got) != 1 || got[0]["rev"].(float64) != 4 {
		t.Fatalf("decor to the room: %v", got)
	}
	if len(kinds(drain(bo), "hall_decor")) != 0 {
		t.Fatal("decor reached the lot street")
	}
	r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "shop", "uid": 3, "text": "Ada put 5 Apples in the hall's shop."})
	if got := kinds(drain(bo), "hall_shop"); len(got) != 1 || got[0]["uid"].(float64) != 3 {
		t.Fatalf("shop to the lot street: %v", got)
	}
	if len(kinds(drain(ada), "hall_shop")) != 0 {
		t.Fatal("shop reached the room")
	}
	drain(cy)
	r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "cabinet"})
	if got := kinds(drain(ada), "hall_cabinet"); len(got) != 1 {
		t.Fatalf("cabinet to the room: %v", got)
	}
	if code := r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "board_notes"}); code != http.StatusOK {
		t.Fatalf("board_notes status: %d", code)
	}
	if got := kinds(drain(cy), "hall_board_notes"); len(got) != 1 || got[0]["job"] != hsJob || got[0]["group"].(float64) != float64(hsGroup) {
		t.Fatalf("board_notes to the hall street: %v", got)
	}
	if len(kinds(drain(ada), "hall_board_notes")) != 0 || len(kinds(drain(bo), "hall_board_notes")) != 0 {
		t.Fatal("board_notes reached room or lot street")
	}
	if code := r.service(hallNoteService, map[string]any{"group": hsGroup, "job": hsJob, "kind": "board_motions"}); code != http.StatusOK {
		t.Fatalf("board_motions status: %d", code)
	}
	if got := kinds(drain(cy), "hall_board_motions"); len(got) != 1 || got[0]["job"] != hsJob || got[0]["group"].(float64) != float64(hsGroup) {
		t.Fatalf("board_motions to the hall street: %v", got)
	}
	if len(kinds(drain(ada), "hall_board_motions")) != 0 || len(kinds(drain(bo), "hall_board_motions")) != 0 {
		t.Fatal("board_motions reached room or lot street")
	}
	if h := r.history("group:12"); len(h) != 1 || h[0].Text != "Ada put 5 Apples in the hall's shop." {
		t.Fatalf("Activity line: %+v", h)
	}
}

// A hall whose group ends (its last member left: it has no members, its grace begins) closes its open house.
func TestHallOpenHouseEndsWithItsGroup(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallSocialRig(t)
	bo := r.at(hsOther, "Bo", hsLot)
	drain(bo)
	if code := r.service(hallOpenService, map[string]any{"group": hsGroup, "job": hsJob, "name": "Ada Pals", "until": r.now.Add(time.Hour).UnixMilli(), "by": "Ada", "announce": false}); code != http.StatusOK {
		t.Fatalf("hall_open: %d", code)
	}
	drain(bo)
	r.hub.mu.Lock()
	r.p.st.Jobs[hsJob].Hall.Claim = "job-g-1"
	orphaned := r.p.hallOrphaned(hsJob, "job-g-1", r.now.UnixMilli())
	open := r.m.isOpen(hsJob)
	r.hub.mu.Unlock()
	if !orphaned || open {
		t.Fatalf("orphaned %v, still open %v", orphaned, open)
	}
	if got := kinds(drain(bo), "hall_open"); len(got) != 1 || got[0]["until"].(float64) != 0 {
		t.Fatalf("closed told: %v", got)
	}
}
