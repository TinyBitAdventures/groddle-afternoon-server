package main

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Group shrines (group_hall_shrine.go): the members' vote for the group's Giant, group favor from
// donations at the hall's shrine, the perks and the daily blessing.

type hallShrineRig struct {
	t      *testing.T
	hub    *Hub
	m      *hallShrines
	p      *projects
	ch     *channels
	lists  map[int64]map[int64]bool
	now    time.Time
	timers []*rigTimer
}

func newHallShrineRig(t *testing.T, path string, now time.Time) *hallShrineRig {
	r := &hallShrineRig{t: t, now: time.Unix(1_700_000_000, 0), lists: map[int64]map[int64]bool{hsMember: {hsGroup: true}, hsOther: {hsGroup: true}}}
	if !now.IsZero() {
		r.now = now
	}
	savedFile := hallShrineFileForTest
	hallShrineFileForTest = path
	defer func() { hallShrineFileForTest = savedFile }()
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
		func(h *Hub) Module { r.m = newHallShrines(h).(*hallShrines); return r.m },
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
	r.p.st.Jobs[hsJob] = &projRow{Hall: &projHall{Owned: true, Group: hallGroup{ID: hsGroup, Name: "Ada Pals"}}}
	r.hub.mu.Unlock()
	return r
}

func (r *hallShrineRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *hallShrineRig) at(id int64, name, street string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	r.do(cl, map[string]any{"t": "join", "street": street})
	drain(cl)
	return cl
}

func (r *hallShrineRig) call(fn func(*Hub, []byte) (int, any), body map[string]any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	code, answer := fn(r.hub, b)
	raw, _ := json.Marshal(answer)
	var out map[string]any
	json.Unmarshal(raw, &out)
	return code, out
}

// fireDue runs every live timer (the vote's end).
func (r *hallShrineRig) fireDue() {
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
}

func (r *hallShrineRig) notes() []string {
	r.hub.mu.Lock()
	defer r.hub.mu.Unlock()
	var out []string
	if rm := r.ch.rooms["group:12"]; rm != nil {
		for _, l := range rm.history {
			out = append(out, l.Text)
		}
	}
	return out
}

func shrineOf(t *testing.T, msgs []map[string]any) map[string]any {
	t.Helper()
	got := kinds(msgs, "hall_shrine")
	if len(got) == 0 {
		t.Fatalf("no hall_shrine in %v", msgs)
	}
	return got[len(got)-1]["shrine"].(map[string]any)
}

// choose runs a whole vote for giant (Ada and Bo vote) and returns the rig's clock after it.
func (r *hallShrineRig) choose(giant string) {
	r.t.Helper()
	if code, a := r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": hsGroup, "by": "Ada"}); code != http.StatusOK {
		r.t.Fatalf("open: %d %v", code, a)
	}
	for _, voter := range []int64{hsMember, hsOther} {
		if code, a := r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": voter, "giant": giant}); code != http.StatusOK {
			r.t.Fatalf("vote: %d %v", code, a)
		}
	}
	r.now = r.now.Add(hallVoteFor)
	r.fireDue()
}

func TestHallShrineVotePicksTheGroupsGiant(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallShrineRig(t, "", time.Time{})
	ada := r.at(hsMember, "Ada", hsHall)
	bo := r.at(hsOther, "Bo", hsHall)

	// No Giant yet; the site asks for the shrine.
	code, a := r.call(hallShrineService, map[string]any{"job": hsJob, "group": hsGroup, "me": hsMember})
	if code != http.StatusOK || a["shrine"].(map[string]any)["giant"] != "" || a["shrine"].(map[string]any)["vote"] != nil {
		t.Fatalf("shrine: %d %v", code, a)
	}
	// Another group's call is refused.
	if code, a := r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": 99, "by": "Mal"}); code != http.StatusConflict || a["why"] != "group" {
		t.Fatalf("other group: %d %v", code, a)
	}
	// The founder opens it; both members on the street hear; the group's chat says so.
	if code, a := r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": hsGroup, "by": "Ada"}); code != http.StatusOK || a["status"] != "opened" {
		t.Fatalf("open: %d %v", code, a)
	}
	for _, cl := range []*Client{ada, bo} {
		v := shrineOf(t, drain(cl))["vote"].(map[string]any)
		if int64(v["ends"].(float64)) != r.now.Add(hallVoteFor).UnixMilli() || v["by"] != "Ada" {
			t.Fatalf("vote to %s: %v", cl.Name(), v)
		}
	}
	if n := r.notes(); len(n) != 1 || !strings.HasPrefix(n[0], "Ada opened a vote for the group's Giant.") {
		t.Fatalf("notes: %v", n)
	}
	if code, a := r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": hsGroup, "by": "Bo"}); code != http.StatusConflict || a["why"] != "open" {
		t.Fatalf("second open: %d %v", code, a)
	}
	// Ballots: a bad Giant refused; Ada changes her mind; each sees only their own.
	if code, a := r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsMember, "giant": "glitch"}); code != http.StatusConflict || a["why"] != "giant" {
		t.Fatalf("bad giant: %d %v", code, a)
	}
	r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsMember, "giant": "lem"})
	r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsMember, "giant": "cosma"})
	_, a = r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsOther, "giant": "cosma"})
	v := a["shrine"].(map[string]any)["vote"].(map[string]any)
	if v["mine"] != "cosma" || v["votes"].(float64) != 2 || v["tally"].(map[string]any)["cosma"].(float64) != 2 {
		t.Fatalf("tally: %v", v)
	}
	// Three days on, Cosma is the group's Giant.
	r.now = r.now.Add(hallVoteFor)
	r.fireDue()
	s := shrineOf(t, drain(ada))
	if s["giant"] != "cosma" || s["vote"] != nil || s["last"].(map[string]any)["giant"] != "cosma" {
		t.Fatalf("after: %v", s)
	}
	if n := r.notes(); len(n) != 2 || n[1] != "The vote for the group's Giant is over: the group's Giant is Cosma. Its shrine stands in the hall." {
		t.Fatalf("notes: %v", n)
	}
	// Once a week: refused 3 days after the last opening, allowed after 7.
	if code, a := r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": hsGroup, "by": "Ada"}); code != http.StatusConflict || a["why"] != "week" {
		t.Fatalf("week: %d %v", code, a)
	}
	r.now = r.now.Add(4 * 24 * time.Hour)
	r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": hsGroup, "by": "Ada"})
	// A tie keeps Cosma.
	r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsMember, "giant": "alph"})
	r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsOther, "giant": "ti"})
	r.now = r.now.Add(hallVoteFor)
	_, a = r.call(hallShrineService, map[string]any{"job": hsJob, "group": hsGroup, "me": hsMember})
	s = a["shrine"].(map[string]any)
	if s["giant"] != "cosma" || s["last"].(map[string]any)["kept"] != true {
		t.Fatalf("tie: %v", s)
	}
}

func TestHallVoteWinner(t *testing.T) {
	for _, c := range []struct {
		ballots map[int64]string
		current string
		want    string
		kept    bool
	}{
		{nil, "", "", true},
		{map[int64]string{1: "alph"}, "", "alph", false},
		{map[int64]string{1: "alph", 2: "lem", 3: "lem"}, "alph", "lem", false},
		{map[int64]string{1: "alph", 2: "lem"}, "ti", "ti", true},
		{map[int64]string{1: "alph", 2: "lem"}, "", "", true},
		{map[int64]string{1: "nobody"}, "pot", "pot", true},
	} {
		if got, kept := hallVoteWinner(c.ballots, c.current); got != c.want || kept != c.kept {
			t.Fatalf("%v %q: %q %v", c.ballots, c.current, got, kept)
		}
	}
}

func TestHallShrineGiftsBuildGroupFavorAndPerks(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallShrineRig(t, "", time.Time{})
	ada := r.at(hsMember, "Ada", hsHall)
	bo := r.at(hsOther, "Bo", hsLot)
	mal := r.at(3, "Mal", hsLot)

	// Outsiders asking see the Giant and its perks only.
	r.do(mal, map[string]any{"t": "hall_shrine_sync", "job": hsJob})
	if s := shrineOf(t, drain(mal)); s["public"] != true || s["vote"] != nil || s["given"] != nil {
		t.Fatalf("public: %v", s)
	}
	// Before a Giant: refused.
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 50})
	if got := kinds(drain(ada), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "giant" {
		t.Fatalf("no giant: %v", got)
	}
	r.choose("alph")
	drain(ada)
	// Bo away from the hall and Mal outside the group count nothing.
	r.do(bo, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 50})
	if got := kinds(drain(bo), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "away" {
		t.Fatalf("away: %v", got)
	}
	r.do(mal, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 50})
	if got := kinds(drain(mal), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "member" {
		t.Fatalf("outsider: %v", got)
	}
	// Another Giant's favor is the member's own: nothing for the group.
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "lem", "favor": 50})
	if s := shrineOf(t, drain(ada)); s["favor"].(float64) != 0 {
		t.Fatalf("lem: %v", s)
	}
	// Ada's gifts: one gift at most 1000, 2000 a game day.
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 1500})
	s := shrineOf(t, drain(ada))
	if s["favor"].(float64) != 1000 || s["given"].(float64) != 1000 || strings.Join(toStrings(s["perks"]), ",") != "blessing" || s["next"].(map[string]any)["id"] != "emblem" {
		t.Fatalf("first: %v", s)
	}
	if n := r.notes(); n[len(n)-1] != "Ada's gift to Alph brought the group's favor to 1,000: members can receive Alph's blessing at the hall's shrine once a day (+25 mood)." {
		t.Fatalf("perk note: %v", n)
	}
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 900})
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 900})
	if s := shrineOf(t, drain(ada)); s["favor"].(float64) != 2000 || s["given"].(float64) != 2000 {
		t.Fatalf("daily cap: %v", s)
	}
	// The next game day she gives again; Bo comes in and gives too: the emblem.
	r.now = r.now.Add(time.Duration(gameDayMs) * time.Millisecond)
	r.do(bo, map[string]any{"t": "join", "street": hsHall})
	drain(bo)
	r.do(bo, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 600})
	for _, cl := range []*Client{ada, bo} {
		if s := shrineOf(t, drain(cl)); s["favor"].(float64) != 2600 || strings.Join(toStrings(s["perks"]), ",") != "blessing,emblem" {
			t.Fatalf("to %s: %v", cl.Name(), s)
		}
	}
	// A new Giant starts at its own favor; Alph's is kept.
	r.now = r.now.Add(hallVoteEvery)
	r.choose("ti")
	_, a := r.call(hallShrineService, map[string]any{"job": hsJob, "group": hsGroup, "me": hsMember})
	if s := a["shrine"].(map[string]any); s["giant"] != "ti" || s["favor"].(float64) != 0 {
		t.Fatalf("ti: %v", s)
	}
	r.hub.mu.Lock()
	alph := r.m.recs[hsJob].Favor["alph"]
	r.hub.mu.Unlock()
	if alph != 2600 {
		t.Fatalf("alph kept: %d", alph)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestHallShrineBlessingOnceAGameDay(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallShrineRig(t, "", time.Time{})
	ada := r.at(hsMember, "Ada", hsHall)
	r.choose("mab")
	drain(ada)
	r.do(ada, map[string]any{"t": "hall_shrine_bless", "job": hsJob})
	if got := kinds(drain(ada), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "favor" {
		t.Fatalf("before the perk: %v", got)
	}
	r.hub.mu.Lock()
	r.m.recs[hsJob].Favor = map[string]int64{"mab": 1000}
	r.hub.mu.Unlock()
	r.do(ada, map[string]any{"t": "hall_shrine_bless", "job": hsJob})
	msgs := drain(ada)
	if got := kinds(msgs, "hall_shrine_blessed"); len(got) != 1 || got[0]["mood"].(float64) != 25 || got[0]["energy"].(float64) != 0 || got[0]["giant"] != "mab" || got[0]["again"] != false {
		t.Fatalf("blessed: %v", msgs)
	}
	if shrineOf(t, msgs)["blessed"] != true {
		t.Fatalf("view: %v", msgs)
	}
	// Asked again the same game day: the same answer, marked again (the page gives it once a day).
	r.do(ada, map[string]any{"t": "hall_shrine_bless", "job": hsJob})
	if got := kinds(drain(ada), "hall_shrine_blessed"); len(got) != 1 || got[0]["again"] != true {
		t.Fatalf("twice: %v", got)
	}
	// The next game day, with the stronger blessing.
	r.now = r.now.Add(time.Duration(gameDayMs) * time.Millisecond)
	r.hub.mu.Lock()
	r.m.recs[hsJob].Favor["mab"] = 10000
	r.hub.mu.Unlock()
	r.do(ada, map[string]any{"t": "hall_shrine_bless", "job": hsJob})
	if got := kinds(drain(ada), "hall_shrine_blessed"); len(got) != 1 || got[0]["energy"].(float64) != 20 {
		t.Fatalf("next day: %v", got)
	}
}

func TestHallShrineSurvivesARestart(t *testing.T) {
	hallFeaturesFor(t)
	path := filepath.Join(t.TempDir(), "shrines.json")
	r := newHallShrineRig(t, path, time.Time{})
	ada := r.at(hsMember, "Ada", hsHall)
	r.choose("grendaline")
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "grendaline", "favor": 400})
	r.now = r.now.Add(hallVoteEvery)
	r.call(hallVoteOpenService, map[string]any{"job": hsJob, "group": hsGroup, "by": "Ada"})
	r.call(hallVoteService, map[string]any{"job": hsJob, "group": hsGroup, "voter": hsMember, "giant": "humbaba"})
	r.hub.Shutdown()

	r2 := newHallShrineRig(t, path, r.now.Add(time.Hour))
	_, a := r2.call(hallShrineService, map[string]any{"job": hsJob, "group": hsGroup, "me": hsMember})
	s := a["shrine"].(map[string]any)
	if s["giant"] != "grendaline" || s["favor"].(float64) != 400 || s["vote"].(map[string]any)["mine"] != "humbaba" {
		t.Fatalf("after restart: %v", s)
	}
	// Its end still comes.
	r2.now = r2.now.Add(hallVoteFor)
	r2.fireDue()
	_, a = r2.call(hallShrineService, map[string]any{"job": hsJob, "group": hsGroup, "me": hsMember})
	if s := a["shrine"].(map[string]any); s["giant"] != "humbaba" || s["vote"] != nil {
		t.Fatalf("ended: %v", s)
	}
}

func TestHallShrineOffWithTheHallWork(t *testing.T) {
	hallFeaturesOff(t)
	r := newHallShrineRig(t, "", time.Time{})
	ada := r.at(hsMember, "Ada", hsLot)
	for _, fn := range []func(*Hub, []byte) (int, any){hallShrineService, hallVoteOpenService, hallVoteService} {
		if code, _ := r.call(fn, map[string]any{"job": hsJob, "group": hsGroup, "by": "Ada", "voter": 1, "giant": "alph"}); code != http.StatusNotFound {
			t.Fatalf("off: %d", code)
		}
	}
	r.do(ada, map[string]any{"t": "hall_shrine_sync", "job": hsJob})
	if msgs := drain(ada); len(kinds(msgs, "hall_shrine")) != 0 || len(kinds(msgs, "hall_shrine_refused")) != 0 {
		t.Fatalf("off answers: %v", msgs)
	}
}

// M1: when op/class/qty are provided (or requireSpend is enabled) with a spend ledger, hall_shrine_give
// settles the item spend via the ledger and rejects invalid/duplicate/refused spends with 0 favor.
func TestHallShrineGiveLedgerVerification(t *testing.T) {
	hallFeaturesFor(t)
	r := newHallShrineRig(t, "", time.Time{})
	led := &fakeDonationLedger{held: map[int64]map[string]int{hsMember: {"apple": 5}}, seen: map[string]string{}}
	r.m.spender = led
	r.m.spawn = func(fn func()) { fn() }

	ada := r.at(hsMember, "Ada", hsHall)
	r.choose("alph")
	drain(ada)

	// Valid item spend settled by ledger -> favor credited.
	op1 := "hshrine-0000000000000001"
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 120, "class": "apple", "qty": 3, "op": op1})
	r.fireDue()
	if s := shrineOf(t, drain(ada)); s["favor"].(float64) != 120 || led.held[hsMember]["apple"] != 2 {
		t.Fatalf("settled spend: shrine=%v held=%v", s, led.held[hsMember])
	}

	// Duplicate op rejected ("already"), favor unchanged.
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 120, "class": "apple", "qty": 1, "op": op1})
	if got := kinds(drain(ada), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "already" {
		t.Fatalf("duplicate op: %v", got)
	}

	// Refused spend (only 2 apples left, asks 5) -> rejected ("refused"), favor unchanged.
	r.now = r.now.Add(5 * time.Second)
	op2 := "hshrine-0000000000000002"
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 200, "class": "apple", "qty": 5, "op": op2})
	r.fireDue()
	if got := kinds(drain(ada), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "refused" {
		t.Fatalf("refused spend: %v", got)
	}

	// Malformed op / partial spend fields -> rejected ("invalid"), favor unchanged.
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 50, "class": "apple", "qty": 1, "op": "bad"})
	if got := kinds(drain(ada), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "invalid" {
		t.Fatalf("bad op: %v", got)
	}

	// With requireSpend enabled, legacy favor-only frames without op/class/qty are rejected ("invalid").
	r.now = r.now.Add(5 * time.Second)
	r.m.requireSpend = true
	r.do(ada, map[string]any{"t": "hall_shrine_give", "job": hsJob, "giant": "alph", "favor": 50})
	if got := kinds(drain(ada), "hall_shrine_refused"); len(got) != 1 || got[0]["why"] != "invalid" {
		t.Fatalf("requireSpend legacy frame: %v", got)
	}
	r.hub.mu.Lock()
	favor := r.m.recs[hsJob].Favor["alph"]
	r.hub.mu.Unlock()
	if favor != 120 {
		t.Fatalf("favor must stay 120 after refusals, got %d", favor)
	}
}
