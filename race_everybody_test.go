package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// callStreets are three ordinary streets of the game's index.
func callStreets(t *testing.T) (string, string, string) {
	t.Helper()
	var out []string
	for s := range streetIndex {
		if streetRefused[s] != "" || inNaraka(s) {
			continue
		}
		party := false
		for _, tpl := range partyTemplates {
			party = party || tpl.street == s
		}
		if !party {
			out = append(out, s)
		}
		if len(out) == 3 {
			return out[0], out[1], out[2]
		}
	}
	t.Fatal("three streets")
	return "", "", ""
}

type callRig struct {
	*raceRig
	a, b, c     string
	ada, bo, cy *Client
	log         *raceLog
}

func newCallRig(t *testing.T) *callRig {
	r := &callRig{raceRig: newRaceRig(t)}
	r.a, r.b, r.c = callStreets(t)
	r.log = &raceLog{h: r.hub, sums: map[raceLogKey]int{}, since: "2023-11-14"}
	r.hub.provided["races.log"] = r.log
	r.ada = r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	r.bo = r.hub.Connect(Claims{Sub: 2, Name: "Bo"})
	r.cy = r.hub.Connect(Claims{Sub: 3, Name: "Cy"})
	r.at(r.ada, r.a, 0, 0)
	r.at(r.bo, r.b, 0, 0)
	r.at(r.cy, r.c, 0, 0)
	r.clear()
	return r
}

func (r *callRig) clear() { drain(r.ada); drain(r.bo); drain(r.cy) }

func (r *callRig) ask(cl *Client) {
	r.do(cl, map[string]any{"t": "race_challenge", "course": "canyon_run", "everybody": true})
}

func TestEverybodyHearsAChallengeThatAsksThem(t *testing.T) {
	r := newCallRig(t)
	r.hub.provided["buddies.ignoring"] = func(ignorer, other int64) bool { return ignorer == 3 && other == 1 }
	dee := r.hub.Connect(Claims{Sub: 4, Name: "Dee"})
	r.at(dee, r.a, 0, 0)
	r.clear()
	drain(dee)
	r.ask(r.ada)
	if w := one(t, drain(r.ada), "race_waiting"); w["everybody"] != true {
		t.Fatalf("waiting %v", w)
	}
	call := one(t, drain(r.bo), "race_call")
	if call["title"] != "Canyon Run" || call["from"].(map[string]any)["name"] != "Ada" {
		t.Fatalf("call %v", call)
	}
	if k := kinds(drain(r.cy), "race_call"); len(k) != 0 {
		t.Fatal("whoever blocks the challenger hears nothing")
	}
	here := drain(dee)
	one(t, here, "race_challenged")
	if len(kinds(here, "race_call")) != 0 {
		t.Fatal("the challenger's street has its own line")
	}
	// An ordinary challenge stays on its street.
	r2 := newCallRig(t)
	r2.at(r2.cy, r2.a, 0, 0)
	r2.clear()
	r2.do(r2.ada, map[string]any{"t": "race_challenge", "course": "canyon_run"})
	if len(kinds(drain(r2.bo), "race_call")) != 0 {
		t.Fatal("nobody elsewhere hears one that did not ask")
	}
	r2.do(r2.bo, map[string]any{"t": "race_accept", "from": 1})
	if got := one(t, drain(r2.bo), "race_refused"); got["why"] != "street" {
		t.Fatalf("elsewhere, not asked: %v", got)
	}
}

func TestSomebodyElsewhereJoinsAndRaces(t *testing.T) {
	r := newCallRig(t)
	r.ask(r.ada)
	r.clear()
	r.do(r.bo, map[string]any{"t": "race_accept", "from": 1})
	one(t, drain(r.bo), "race_starting")
	r.fire(raceStartDelay)
	match := one(t, drain(r.bo), "race_match")
	if one(t, drain(r.ada), "race_match")["street"] != match["street"] {
		t.Fatal("one race for both")
	}
	r.run(r.ada, r.bo, match)
	rows := r.log.rows(1)
	if len(rows) != 1 || rows[0].Asked != 1 || rows[0].Far != 1 || rows[0].Won != 0 {
		t.Fatalf("rows %+v", rows)
	}
}

func TestEverybodyIsAskedNowAndThenOnly(t *testing.T) {
	r := newCallRig(t)
	r.ask(r.ada)
	r.fire(raceInviteTimeout)
	if f := one(t, drain(r.ada), "race_failed"); f["refund"] != true {
		t.Fatalf("the ticket comes back as ever: %v", f)
	}
	r.clear()
	r.now = r.now.Add(time.Minute)
	r.ask(r.bo) // the whole game's two minutes
	if got := one(t, drain(r.bo), "race_refused"); got["why"] != "everybody" || !strings.Contains(got["text"].(string), "in a minute") {
		t.Fatalf("somebody else just asked: %v", got)
	}
	r.now = r.now.Add(time.Minute)
	r.ask(r.ada) // her own ten
	if got := one(t, drain(r.ada), "race_refused"); got["why"] != "everybody" || !strings.Contains(got["text"].(string), "in 8 minutes") {
		t.Fatalf("her own wait: %v", got)
	}
	r.ask(r.bo)
	one(t, drain(r.bo), "race_waiting")
	if len(r.m.invites) != 1 {
		t.Fatal("one challenge open")
	}
	// Another character of the same login waits too.
	r.now = r.now.Add(3 * time.Minute)
	alt := r.hub.Connect(Claims{Sub: 9, Name: "Alt", Acct: 1})
	r.at(alt, r.c, 0, 0)
	drain(alt)
	r.ask(alt)
	if got := one(t, drain(alt), "race_refused"); got["why"] != "everybody" {
		t.Fatalf("the login waits, not the character: %v", got)
	}
}

func TestNobodyJoinsFromAPlaceARaceWouldSpoil(t *testing.T) {
	r := newCallRig(t)
	r.ask(r.ada)
	refused := func(street, why string) {
		t.Helper()
		r.at(r.bo, street, 0, 0)
		if r.bo.Street() != street {
			t.Fatalf("stands on %q, not %q", r.bo.Street(), street)
		}
		drain(r.bo)
		r.now = r.now.Add(time.Second)
		r.do(r.bo, map[string]any{"t": "race_accept", "from": 1})
		if got := one(t, drain(r.bo), "race_refused"); got["why"] != why {
			t.Fatalf("%s: %v", street, got)
		}
	}
	refused("GA5PPFP86NF2FOS", "dead")
	for _, tpl := range partyTemplates {
		refused(tpl.street, "street")
		break
	}
	refused("LAB_TESTERS", "street")
	refused("PARTY_AB12", "street")
	refused("HOUSE_2", "street")
	refused("TRAIN_1", "street")
	refused("CROWNS_0000000000000001", "busy")
	for s, why := range streetRefused {
		if why == "lab" || why == "lab_home" || why == "quest" {
			refused(s, "street")
		}
	}
	// No street at all: a quest room or a scene.
	r.do(r.bo, map[string]any{"t": "leave"})
	drain(r.bo)
	r.now = r.now.Add(time.Second)
	r.do(r.bo, map[string]any{"t": "race_accept", "from": 1})
	if got := one(t, drain(r.bo), "race_refused"); got["why"] != "street" {
		t.Fatalf("no street: %v", got)
	}
	r.at(r.bo, r.b, 0, 0)
	r.now = r.now.Add(time.Second)
	r.do(r.bo, map[string]any{"t": "race_accept", "from": 1})
	one(t, drain(r.bo), "race_starting")
}

func TestARacerFromElsewhereWhoWentSomewhereHeldIsLeftOut(t *testing.T) {
	r := newCallRig(t)
	r.ask(r.ada)
	r.do(r.bo, map[string]any{"t": "race_accept", "from": 1})
	r.at(r.bo, "PARTY_AB12", 0, 0)
	r.clear()
	r.fire(raceStartDelay)
	if f := one(t, drain(r.ada), "race_failed"); f["refund"] != true {
		t.Fatalf("the challenger's ticket: %v", f)
	}
	if f := one(t, drain(r.bo), "race_failed"); f["refund"] != false {
		t.Fatalf("the one who left: %v", f)
	}
	if len(r.m.matches) != 0 || r.m.busy(1) || r.m.busy(2) {
		t.Fatal("no race")
	}
}

func TestAPlayerKeptFromChatCannotAskEverybody(t *testing.T) {
	r := newCallRig(t)
	r.hub.mu.Lock()
	r.hub.setConeLocked(1, true, r.now.Unix()+5)
	r.hub.mu.Unlock()
	r.ask(r.ada)
	if got := one(t, drain(r.ada), "race_refused"); got["why"] != "everybody" || got["text"] != raceCallChat {
		t.Fatalf("kept from chat: %v", got)
	}
}

func TestTheRaceRecordOutlivesARestartAndHoldsNoPlayer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "races.jsonl")
	raceLogFileForTest = path
	defer func() { raceLogFileForTest = "" }()
	now := time.Date(2026, 12, 30, 23, 0, 0, 0, time.UTC)
	hub := func() *Hub {
		saved := modules
		modules = []moduleFactory{newRaceLog}
		defer func() { modules = saved }()
		return NewHub(func() time.Time { return now })
	}
	h := hub()
	h.mu.Lock()
	noteRaceLocked(h, "race", "canyon_run", "won")
	noteRaceLocked(h, "race", "canyon_run", "won")
	noteRaceLocked(h, "race", "canyon_run", "nobody")
	now = now.Add(2 * time.Hour)
	noteRaceLocked(h, "crowns", "it_game", "off")
	h.mu.Unlock()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"d":"2026-12-`) // a write cut short
	f.Close()
	code, out := raceLogService(hub(), []byte(`{"days":2}`))
	got := out.(map[string]any)
	rows := got["rows"].([]raceLogRow)
	if code != 200 || got["since"] != "2026-12-30" || len(rows) != 2 || rows[0].Kind != "crowns" || rows[0].Off != 1 || rows[1].Won != 2 || rows[1].Nobody != 1 {
		t.Fatalf("%d %+v", code, out)
	}
	if _, out := raceLogService(hub(), []byte(`{"days":1}`)); len(out.(map[string]any)["rows"].([]raceLogRow)) != 1 {
		t.Fatal("today alone")
	}
	if code, _ := raceLogService(hub(), []byte(`{"days":0}`)); code != 400 {
		t.Fatal("no days")
	}
	// A long file is rewritten to its sums when the server starts.
	h = hub()
	h.mu.Lock()
	for i := 0; i < raceLogCompact+5; i++ {
		noteRaceLocked(h, "cubimal", "cubimal", "won")
	}
	h.mu.Unlock()
	l := hub().provided["races.log"].(*raceLog)
	b, _ := os.ReadFile(path)
	if n := strings.Count(string(b), "\n"); n != 5 || l.sums[raceLogKey{"2026-12-31", "cubimal", "cubimal", "won"}] != raceLogCompact+5 {
		t.Fatalf("%d lines, %v", n, l.sums)
	}
}
