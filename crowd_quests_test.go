package main

// I787: how many others online have your crowd quest, and one line an hour that asks for company
// in Global Chat (crowd_quests.go).
// Run: go test -run TestCrowd ./...

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	crowdStreet = "GLI3272LOTD1B1F" // where the Glitchmas Tree stands, a shared street
	crowdBlocks = "play_musicblocks"
	crowdOm     = "meditative_arts_with_friends"
)

type crowdRig struct {
	*chanRig
	c *crowdQuests
}

func newCrowdRig(t *testing.T) *crowdRig {
	r := &crowdRig{chanRig: &chanRig{t: t, now: time.Unix(1_700_000_000, 0)}}
	savedSecret, saved := chanSecretForTest, modules
	chanSecretForTest = chanTestSecret
	modules = []moduleFactory{
		func(h *Hub) Module { r.m = newChannels(h).(*channels); return r.m },
		newBuddies,
		func(h *Hub) Module { r.c = newCrowdQuests(h).(*crowdQuests); return r.c },
	}
	r.hub = NewHub(func() time.Time { return r.now })
	modules, chanSecretForTest = saved, savedSecret
	return r
}

// player is online on street with Global Chat open.
func (r *crowdRig) player(id int64, name, street string) *Client {
	cl := r.connect(id, name)
	r.watch(cl, nil, "global", "")
	r.send(cl, map[string]any{"t": "channel_join", "channel": "global"})
	r.send(cl, map[string]any{"t": "join", "street": street})
	drain(cl)
	return cl
}

func (r *crowdRig) has(cl *Client, look bool, quests ...string) map[string]any {
	r.t.Helper()
	r.send(cl, map[string]any{"t": "crowd_watch", "quests": quests, "look": look})
	got := chanKind(drain(cl), "crowd_quests")
	if !look {
		if len(got) != 0 {
			r.t.Fatalf("answered a list nobody is looking at: %v", got)
		}
		return nil
	}
	if len(got) != 1 {
		r.t.Fatalf("want one answer, got %v", got)
	}
	return got[0]
}

func crowdN(t *testing.T, msg map[string]any, q string) int {
	t.Helper()
	row, ok := msg["quests"].(map[string]any)[q].(map[string]any)
	if !ok {
		t.Fatalf("no %s in %v", q, msg)
	}
	return int(row["n"].(float64))
}

// call presses the button: what the caller was told, and the Global lines hearer got.
func (r *crowdRig) call(cl, hearer *Client, q string) (ok bool, why string, said []map[string]any) {
	r.t.Helper()
	r.send(cl, map[string]any{"t": "crowd_call", "quest": q})
	mine := drain(cl)
	res, st := chanKind(mine, "crowd_called"), chanKind(mine, "crowd_quests")
	if len(res) != 1 || len(st) != 1 {
		r.t.Fatalf("want an answer and the count, got %v", mine)
	}
	return res[0]["ok"] == true, st[0]["why"].(string), chanKind(drain(hearer), "channel_said")
}

func TestCrowdCountsOthersWithTheSameQuest(t *testing.T) {
	r := newCrowdRig(t)
	ada, bo, cy := r.player(1, "Ada", crowdStreet), r.player(2, "Bo", crowdStreet), r.player(3, "Cy", crowdStreet)
	r.has(bo, false, crowdBlocks, crowdOm)
	r.has(cy, false, crowdOm, "made_up_quest")
	got := r.has(ada, true, crowdBlocks, crowdOm, "made_up_quest")
	if crowdN(t, got, crowdBlocks) != 1 || crowdN(t, got, crowdOm) != 2 || len(got["quests"].(map[string]any)) != 2 {
		t.Fatalf("got %v", got)
	}
	for _, name := range []string{"Bo", "Cy"} {
		if strings.Contains(fmt.Sprint(got), name) {
			t.Fatalf("the answer names %s: %v", name, got)
		}
	}
	// Bo finishes one; Cy goes offline.
	r.has(bo, false, crowdOm)
	r.hub.Disconnect(cy)
	got = r.has(ada, true, crowdBlocks, crowdOm)
	if crowdN(t, got, crowdBlocks) != 0 || crowdN(t, got, crowdOm) != 1 {
		t.Fatalf("got %v", got)
	}
	// Bo turns "Appear offline" on: nobody can tell he is there.
	r.hub.mu.Lock()
	r.hub.off[2] = true
	r.hub.mu.Unlock()
	if got = r.has(ada, true, crowdOm); crowdN(t, got, crowdOm) != 0 {
		t.Fatalf("counts a player who appears offline: %v", got)
	}
}

func TestCrowdCallIsOneLineAnHour(t *testing.T) {
	r := newCrowdRig(t)
	ada, bo := r.player(1, "Ada", crowdStreet), r.player(2, "Bo", crowdStreet)
	got := r.has(ada, true, crowdBlocks, crowdOm)
	line := got["quests"].(map[string]any)[crowdBlocks].(map[string]any)["line"].(string)
	if got["why"] != "" || !strings.HasSuffix(line, "I'm at "+streetPlaces[crowdStreet]+".") {
		t.Fatalf("got %v", got)
	}
	ok, why, said := r.call(ada, bo, crowdBlocks)
	if !ok || why != "wait" || len(said) != 1 || said[0]["text"] != strings.Replace(line, streetPlaces[crowdStreet], "!##TS##!location|"+streetHubs[crowdStreet]+"#"+crowdStreet+"|"+streetPlaces[crowdStreet]+"!##TS##!", 1) || streetHubs[crowdStreet] == "" || said[0]["name"] != "Ada" || said[0]["channel"] != "global" {
		t.Fatalf("ok %v why %q said %v", ok, why, said)
	}
	// Twice (a retry, a double press), and the other quest: nothing more is said in the hour.
	for _, q := range []string{crowdBlocks, crowdOm} {
		if ok, why, said = r.call(ada, bo, q); ok || why != "wait" || len(said) != 0 {
			t.Fatalf("%s: ok %v why %q said %v", q, ok, why, said)
		}
	}
	// Going offline and back does not start the hour again.
	r.hub.Disconnect(ada)
	r.now = r.now.Add(59 * time.Minute)
	ada = r.player(1, "Ada", crowdStreet)
	if got = r.has(ada, true, crowdOm); got["why"] != "wait" || got["wait"].(float64) != float64(time.Minute.Milliseconds()) {
		t.Fatalf("got %v", got)
	}
	r.now = r.now.Add(time.Minute)
	r.has(ada, true, crowdOm)
	if ok, _, said = r.call(ada, bo, crowdOm); !ok || len(said) != 1 {
		t.Fatalf("after an hour: ok %v said %v", ok, said)
	}
	// A quest you do not have calls nobody.
	r.has(bo, true, crowdOm)
	if ok, _, said = r.call(bo, ada, crowdBlocks); ok || len(said) != 0 {
		t.Fatalf("called for a quest not in the log: %v", said)
	}
}

func TestCrowdCallHourIsTheAccounts(t *testing.T) {
	r := newCrowdRig(t)
	bo := r.player(2, "Bo", crowdStreet)
	as := func(id int64, name string) *Client {
		cl := r.hub.Connect(Claims{Sub: id, Name: name, Acct: 50})
		r.watch(cl, nil, "global", "")
		r.send(cl, map[string]any{"t": "channel_join", "channel": "global"})
		r.send(cl, map[string]any{"t": "join", "street": crowdStreet})
		drain(cl)
		r.has(cl, false, crowdOm)
		return cl
	}
	if ok, _, _ := r.call(as(5, "Eve"), bo, crowdOm); !ok {
		t.Fatal("the first call was not said")
	}
	if ok, why, said := r.call(as(6, "Fay"), bo, crowdOm); ok || why != "wait" || len(said) != 0 {
		t.Fatalf("the account's other character called too: %v %q %v", ok, why, said)
	}
}

func TestCrowdCallKeepsChatsRules(t *testing.T) {
	r := newCrowdRig(t)
	bo := r.player(2, "Bo", crowdStreet)
	// Global Chat not open.
	ada := r.connect(1, "Ada")
	r.send(ada, map[string]any{"t": "join", "street": crowdStreet})
	r.has(ada, false, crowdOm)
	if ok, why, said := r.call(ada, bo, crowdOm); ok || why != "global" || len(said) != 0 {
		t.Fatalf("no Global Chat: %v %q %v", ok, why, said)
	}
	// Under the cone of silence.
	cy := r.connect(3, "Cy")
	r.watch(cy, nil, "global", "chat")
	r.send(cy, map[string]any{"t": "channel_join", "channel": "global"})
	r.send(cy, map[string]any{"t": "join", "street": crowdStreet})
	drain(cy)
	r.has(cy, false, crowdOm)
	if ok, why, said := r.call(cy, bo, crowdOm); ok || why != "suspended" || len(said) != 0 {
		t.Fatalf("silenced: %v %q %v", ok, why, said)
	}
	// Somewhere nobody can come to; then on your own home street. The refusal used no hour up.
	dee := r.player(4, "Dee", "HOUSE_4")
	r.has(dee, false, crowdOm)
	if ok, why, said := r.call(dee, bo, crowdOm); ok || why != "place" || len(said) != 0 {
		t.Fatalf("in a house: %v %q %v", ok, why, said)
	}
	r.now = r.now.Add(time.Minute)
	r.send(dee, map[string]any{"t": "join", "street": "HOME_4"})
	drain(dee)
	if ok, _, said := r.call(dee, bo, crowdOm); !ok || !strings.HasSuffix(said[0]["text"].(string), "I'm on my home street.") {
		t.Fatalf("on the home street: %v %v", ok, said)
	}
	// Someone else's home street is not yours to call people to.
	if got := crowdPlace(r.player(5, "Eve", "HOME_4")); got != "" {
		t.Fatalf("another's home: %q", got)
	}
}

func TestCrowdLinesReadWell(t *testing.T) {
	if streetPlaces[crowdStreet] == "" || len(streetPlaces) < 1400 {
		t.Fatalf("%d places, %q", len(streetPlaces), streetPlaces[crowdStreet])
	}
	for q, line := range crowdLines {
		if strings.Count(line, "%") != 1 || strings.ContainsAny(line, "—–") || strings.Contains(line, "Glitch") {
			t.Errorf("%s: %s", q, line)
		}
		if filterWords(line) != line {
			t.Errorf("%s: the word filter changes it: %s", q, filterWords(line))
		}
	}
	for s, place := range streetPlaces {
		if streetRefused[s] != "" || !streetIndex[s] {
			t.Errorf("%s has a place but the gate refuses it", s)
		}
		if filterWords(place) != place {
			t.Errorf("the word filter changes a street's name: %s", place)
		}
	}
}
