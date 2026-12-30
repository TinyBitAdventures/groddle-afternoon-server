package main

import (
	"fmt"
	"testing"
	"time"
)

// atLevel connects a player of a level, no greeter, on street.
func (r *greeterRig) atLevel(id int64, name string, level int, street string) *Client {
	cl := r.player(id, name, "")
	cl.lvl = level
	r.at(cl, street, 0, 0)
	drain(cl)
	return cl
}

func (r *greeterRig) askNew(cl *Client) []map[string]any {
	r.t.Helper()
	drain(cl)
	r.now = r.now.Add(6 * time.Second) // past the rate
	r.do(cl, map[string]any{"t": "greeter_new_players"})
	var out []map[string]any
	for _, p := range greeterOne(r.t, drain(cl), "greeter_new_players")["players"].([]any) {
		out = append(out, p.(map[string]any))
	}
	return out
}

func newNames(list []map[string]any) string {
	s := ""
	for _, p := range list {
		s += fmt.Sprintf("%v:%v@%v ", p["name"], p["level"], p["street"])
	}
	return s
}

func TestGreeterNewPlayersOnlyForGreeters(t *testing.T) {
	r := newGreeterRig(t)
	r.atLevel(7, "Ada", 2, "GA1")
	bo := r.atLevel(8, "Bo", 30, "GA1")
	drain(bo)
	r.do(bo, map[string]any{"t": "greeter_new_players"})
	msgs := drain(bo)
	if len(kinds(msgs, "greeter_new_players")) != 0 {
		t.Fatalf("no names for a player who is no greeter: %v", msgs)
	}
	if e := greeterOne(t, msgs, "error"); e["code"] != "not_greeter" {
		t.Fatalf("says why: %v", e)
	}
	for _, gr := range []string{"f", "t"} {
		g := r.player(map[string]int64{"f": 9, "t": 10}[gr], "Cy"+gr, gr)
		if got := newNames(r.askNew(g)); got != "Ada:2@GA1 " {
			t.Fatalf("greeter %s: %q", gr, got)
		}
	}
	// The site takes the badge away: no more names.
	g := r.hub.ClientLocked(9)
	r.g.override[9] = greeterWord{gr: "", at: r.now.Unix() + 10}
	drain(g)
	r.now = r.now.Add(6 * time.Second)
	r.do(g, map[string]any{"t": "greeter_new_players"})
	if msgs := drain(g); len(kinds(msgs, "greeter_new_players")) != 0 {
		t.Fatalf("a greeter no more: %v", msgs)
	}
}

func TestGreeterNewPlayersWhoIsListed(t *testing.T) {
	r := newGreeterRig(t)
	g := r.player(9, "Cy", "f")
	g.lvl = 3 // never yourself, whatever your level
	r.player(11, "Otto", "t").lvl = 4
	r.atLevel(1, "Five", 5, "GA5")
	r.atLevel(2, "Six", 6, "GA5")
	r.atLevel(3, "One", 1, "GA2")
	r.atLevel(4, "Unknown", 0, "GA2")
	r.atLevel(5, "Hidden", 1, "GA2")
	r.hub.off[5] = true
	r.atLevel(6, "Blocks", 1, "GA2")
	r.ign.ign[[2]int64{6, 9}] = true
	r.atLevel(7, "Blocked", 1, "GA2")
	r.ign.ign[[2]int64{9, 7}] = true
	r.atLevel(8, "Quest", 4, "QUEST_12")
	if got := newNames(r.askNew(g)); got != "One:1@GA2 Quest:4@<nil> Five:5@GA5 " {
		t.Fatalf("got %q", got)
	}
	// A home is nobody's business, whoever's it is.
	for _, street := range []string{homeStreetPrefix + "3", houseStreetPrefix + "3", towerStreetPrefix + "3_1"} {
		if s := r.hub.ClientLocked(8); s != nil {
			s.street = street
		}
		for _, p := range r.askNew(g) {
			if p["name"] == "Quest" && p["street"] != nil {
				t.Fatalf("%s told", street)
			}
		}
	}
	r.hub.Disconnect(r.hub.ClientLocked(3))
	if got := newNames(r.askNew(g)); got != "Quest:4@<nil> Five:5@GA5 " {
		t.Fatalf("one who left: %q", got)
	}
}

func TestGreeterNewPlayersLevelUpAndRate(t *testing.T) {
	r := newGreeterRig(t)
	lv := newLevels(r.hub).(*levels)
	g := r.player(9, "Cy", "f")
	r.atLevel(1, "Five", 5, "GA5")
	lv.last[1] = 6
	r.hub.provided["levels.reached"] = func(id int64) int { return lv.last[id] }
	if got := newNames(r.askNew(g)); got != "" {
		t.Fatalf("reached 6 since they came: %q", got)
	}
	drain(g)
	for i := 0; i < greeterBurst+4; i++ {
		r.do(g, map[string]any{"t": "greeter_new_players"})
	}
	if n := len(kinds(drain(g), "greeter_new_players")); n > greeterBurst {
		t.Fatalf("%d answers at once", n)
	}
}
