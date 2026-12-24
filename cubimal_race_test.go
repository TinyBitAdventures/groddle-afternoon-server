package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// cubiRaceRig is a hub with only the race module, a manual clock and timers that run in time order.
type cubiRaceRig struct {
	t      *testing.T
	hub    *Hub
	m      *cubiRaces
	now    time.Time
	timers []*cubiTimer
}

func newCubiRaceRig(t *testing.T) *cubiRaceRig {
	r := &cubiRaceRig{t: t, now: time.Unix(1_700_000_000, 0)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { r.m = newCubiRaces(h).(*cubiRaces); return r.m }}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	seq := 0
	r.hub.afterFunc = func(d time.Duration, fn func()) func() bool {
		seq++
		tm := &cubiTimer{due: r.now.Add(d), seq: seq, fn: fn}
		r.timers = append(r.timers, tm)
		return func() bool { was := !tm.stopped; tm.stopped = true; return was }
	}
	return r
}

func (r *cubiRaceRig) advance(d time.Duration) {
	end := r.now.Add(d)
	for {
		var next *cubiTimer
		for _, tm := range r.timers {
			if tm.stopped || tm.due.After(end) {
				continue
			}
			if next == nil || tm.due.Before(next.due) || (tm.due.Equal(next.due) && tm.seq < next.seq) {
				next = tm
			}
		}
		if next == nil {
			break
		}
		next.stopped = true
		if next.due.After(r.now) {
			r.now = next.due
		}
		next.fn()
	}
	r.now = end
}

func (r *cubiRaceRig) connect(id int64, name string) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	drain(cl)
	return cl
}

func (r *cubiRaceRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *cubiRaceRig) join(cl *Client, street string, x, y float64) {
	r.do(cl, map[string]any{"t": "join", "street": street, "x": x, "y": y})
}

func (r *cubiRaceRig) race(cl *Client, ref int, class string, x, y float64, speed, secs int) {
	r.do(cl, map[string]any{"t": "cubi_race", "ref": ref, "c": class, "name": "", "x": x, "y": y, "speed": speed, "secs": secs})
}

// Two players on Tejj Trades (#896): each sees the other's figure set down and its planks line.
func TestCubiRaceTheStreetSeesItAndItsPlanks(t *testing.T) {
	r := newCubiRaceRig(t)
	ada, bo, cy := r.connect(1, "Ada"), r.connect(2, "Bo"), r.connect(3, "Cy")
	r.join(ada, "GIF154IEV872JTD", 300, 500)
	r.join(bo, "GIF154IEV872JTD", 600, 500)
	r.join(cy, "GA5A", 300, 500)
	drain(ada)
	drain(bo)
	drain(cy)

	r.race(ada, 1, "npc_cubimal_trisor", 302, 500, 85, 6)
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("the owner draws its own figure: %v", got)
	}
	if got := drain(cy); len(got) != 0 {
		t.Fatalf("another street hears nothing: %v", got)
	}
	race := cubiOne(t, drain(bo), "cubi_race")["race"].(map[string]any)
	if race["id"] != "1-1" || race["owner"] != float64(1) || race["name"] != "Ada" || race["c"] != "npc_cubimal_trisor" ||
		race["label"] != "Trisor Cubimal" || race["x"] != float64(302) || race["speed"] != float64(85) || race["secs"] != float64(6) {
		t.Fatalf("race %v", race)
	}

	// Its game says it stopped 1020 px on (85 x 2 px/s x 6 s), after the wind-up and the run.
	r.advance(8 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_race_end", "ref": 1, "x": 302 + 1020})
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("the owner writes its own line: %v", got)
	}
	end := cubiOne(t, drain(bo), "cubi_race_end")
	if end["text"] != "Ada's Trisor Cubimal went 10.2 planks before stopping." || end["x"] != float64(1322) || end["planks"] != 10.2 {
		t.Fatalf("end %v", end)
	}
	// Three seconds on it is back in the pack: a newcomer sees nothing.
	r.advance(3 * time.Second)
	if len(r.m.races) != 0 {
		t.Fatalf("still out: %v", r.m.races)
	}
}

func TestCubiRaceHoldsThePlanksToTheRoll(t *testing.T) {
	r := newCubiRaceRig(t)
	ada, bo := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.join(ada, "GA5A", 100, 0)
	r.join(bo, "GA5A", 100, 0)
	drain(ada)
	drain(bo)
	r.race(ada, 1, "npc_cubimal_chick", 100, 0, 15, 2) // at most 15 x 2 x 2 = 60 px
	r.advance(8 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_race_end", "ref": 1, "x": 5000})
	end := cubiOne(t, drain(bo), "cubi_race_end")
	if end["text"] != "Ada's Chick Cubimal went 0.6 planks before stopping." {
		t.Fatalf("held to its roll: %v", end)
	}
	// Ending at once after the wind-up: no further than a second of running.
	r.advance(3 * time.Second)
	r.race(ada, 2, "npc_cubimal_chick", 100, 0, 85, 10)
	r.advance(2 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_race_end", "ref": 2, "x": 1800})
	if end := cubiOne(t, drain(bo), "cubi_race_end"); end["text"] != "Ada's Chick Cubimal went 1.7 planks before stopping." {
		t.Fatalf("held to its time: %v", end)
	}
	// Backwards is no planks.
	r.advance(3 * time.Second)
	r.race(ada, 3, "npc_cubimal_chick", 100, 0, 50, 5)
	r.advance(4 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_race_end", "ref": 3, "x": 40})
	if end := cubiOne(t, drain(bo), "cubi_race_end"); end["text"] != "Ada's Chick Cubimal went 0 planks before stopping." {
		t.Fatalf("never backwards: %v", end)
	}
}

func TestCubiRaceRefusals(t *testing.T) {
	r := newCubiRaceRig(t)
	ada := r.connect(1, "Ada")
	r.race(ada, 1, "npc_cubimal_chick", 0, 0, 40, 10)
	if e := cubiOne(t, drain(ada), "error"); e["code"] != "cubi_race" || e["message"] != "not on a street" {
		t.Fatalf("%v", e)
	}
	r.join(ada, "GA5A", 100, 0)
	drain(ada)
	r.race(ada, 1, "npc_piggy", 100, 0, 40, 10)
	if e := cubiOne(t, drain(ada), "error"); e["message"] != "not a figure that races" {
		t.Fatalf("%v", e)
	}
	for _, roll := range [][2]float64{{14, 5}, {86, 5}, {40, 1}, {40, 11}, {40.5, 5}} {
		r.do(ada, map[string]any{"t": "cubi_race", "ref": 1, "c": "npc_cubimal_chick", "x": 100, "y": 0, "speed": roll[0], "secs": roll[1]})
		if e := cubiOne(t, drain(ada), "error"); e["message"] != "not a race the figure can run" {
			t.Fatalf("%v: %v", roll, e)
		}
	}
	r.race(ada, 0, "npc_cubimal_chick", 100, 0, 40, 10)
	if e := cubiOne(t, drain(ada), "error"); e["message"] != "bad ref" {
		t.Fatalf("%v", e)
	}
	r.race(ada, 1, "npc_cubimal_chick", 100, 0, 40, 10)
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	r.race(ada, 2, "npc_cubimal_rook", 100, 0, 40, 10)
	if e := cubiOne(t, drain(ada), "error"); e["message"] != "slow_down" {
		t.Fatalf("%v", e)
	}
	r.advance(cubiRaceGap)
	r.race(ada, 1, "npc_cubimal_rook", 100, 0, 40, 10)
	if e := cubiOne(t, drain(ada), "error"); e["message"] != "bad ref" {
		t.Fatalf("a ref in use: %v", e)
	}
	// A start far from where the owner stands is put at its feet.
	r.race(ada, 2, "npc_cubimal_rook", 5000, 0, 40, 10)
	if got := r.m.races["1-2"]; got == nil || got.x != 100 {
		t.Fatalf("at its owner's feet: %+v", got)
	}
	// At most cubiRacePerPlayer out at once.
	for i := 3; i <= cubiRacePerPlayer; i++ {
		r.advance(cubiRaceGap)
		r.race(ada, i, "npc_cubimal_chick", 100, 0, 40, 10)
	}
	drain(ada)
	r.advance(cubiRaceGap)
	r.race(ada, cubiRacePerPlayer+1, "npc_cubimal_chick", 100, 0, 40, 10)
	if e := cubiOne(t, drain(ada), "error"); e["message"] != "too_many" {
		t.Fatalf("%v", e)
	}
}

func TestCubiRaceJoinerSeesFiguresOutAndLeavingTakesThemOff(t *testing.T) {
	r := newCubiRaceRig(t)
	ada, bo := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.join(ada, "GA5A", 100, 0)
	drain(ada)
	r.do(ada, map[string]any{"t": "cubi_race", "ref": 4, "c": "npc_cubimal_chick", "name": "Sprocket", "x": 100, "y": 0, "speed": 40, "secs": 5})
	r.advance(1500 * time.Millisecond)
	r.join(bo, "GA5A", 400, 0)
	races := cubiOne(t, drain(bo), "cubi_races")
	list := races["races"].([]any)
	if races["street"] != "GA5A" || len(list) != 1 {
		t.Fatalf("races %v", races)
	}
	one := list[0].(map[string]any)
	if one["label"] != "Sprocket" || one["ago"] != float64(1500) || one["id"] != "1-4" {
		t.Fatalf("race %v", one)
	}
	// Ada goes: her figure comes off the street for Bo.
	r.join(ada, "GA5B", 0, 0)
	if g := cubiOne(t, drain(bo), "cubi_race_gone"); g["id"] != "1-4" || len(r.m.races) != 0 {
		t.Fatalf("gone %v", g)
	}
	// A figure whose owner never says where it stopped comes off after its time.
	r.join(ada, "GA5A", 100, 0)
	drain(ada)
	drain(bo)
	r.advance(time.Second)
	r.race(ada, 5, "npc_cubimal_chick", 100, 0, 40, 5)
	drain(bo)
	r.advance(2*time.Second + 5*time.Second + cubiRaceEndGrace - time.Millisecond)
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("not yet: %v", got)
	}
	r.advance(time.Millisecond)
	if g := cubiOne(t, drain(bo), "cubi_race_gone"); g["id"] != "1-5" {
		t.Fatalf("gone %v", g)
	}
	// A late stopping point says nothing.
	r.do(ada, map[string]any{"t": "cubi_race_end", "ref": 5, "x": 200})
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("late: %v", got)
	}
}

// isSwarm 624: 31 figures racing on one street grant The Swarm to every owner with one out.
func TestCubiRaceSwarmCountsEveryPlayersFigures(t *testing.T) {
	r := newCubiRaceRig(t)
	ada, bo, cy := r.connect(1, "Ada"), r.connect(2, "Bo"), r.connect(3, "Cy")
	for _, cl := range []*Client{ada, bo, cy} {
		r.join(cl, "GA5A", 100, 0)
	}
	drain(ada)
	drain(bo)
	drain(cy)
	// Ada 16, Bo 15: 31 on the street, none of them alone enough. Cy only watches.
	for i := 1; i <= 16; i++ {
		r.race(ada, i, "npc_cubimal_chick", 100, 0, 40, 10)
		if i <= 15 {
			r.race(bo, i, "npc_cubimal_rook", 100, 0, 40, 10)
		}
		r.advance(cubiRaceGap)
	}
	if n := len(r.m.races); n != 31 {
		t.Fatalf("out %d", n)
	}
	r.advance(2 * time.Second)
	for _, who := range []struct {
		cl   *Client
		want int
	}{{ada, 1}, {bo, 1}, {cy, 0}} {
		got := kinds(drain(who.cl), "cubi_swarm")
		if len(got) != who.want {
			t.Fatalf("%s: %v", who.cl.Name(), got)
		}
		if who.want == 1 {
			if g := got[0]["grant"].([]any); len(g) != 1 || g[0] != "the_swarm" || got[0]["count"] != float64(31) {
				t.Fatalf("swarm %v", got[0])
			}
		}
	}
	// Told once.
	r.race(ada, 99, "npc_cubimal_chick", 100, 0, 40, 10)
	r.advance(3 * time.Second)
	if got := kinds(drain(ada), "cubi_swarm"); len(got) != 0 {
		t.Fatalf("again: %v", got)
	}
}

func TestCubiRaceTableIsTheGames(t *testing.T) {
	r := newCubiRaceRig(t)
	R := r.m.t.Race
	if R.WindUpMs != 2000 || R.SpeedMin != 15 || R.SpeedMax != 85 || R.SecsMin != 2 || R.SecsMax != 10 || R.SwarmSize != 31 || R.Swarm != "the_swarm" {
		t.Fatalf("race %+v", R)
	}
	if got := fmt.Sprintf(R.Went, "Ada's", "Chick Cubimal", planksText(7.24)); got != "Ada's Chick Cubimal went 7.24 planks before stopping." {
		t.Fatal(got)
	}
	if len(r.m.t.Labels) != 43 {
		t.Fatalf("labels %d", len(r.m.t.Labels))
	}
}

func TestCubiRaceLeftDirection(t *testing.T) {
	r := newCubiRaceRig(t)
	ada, bo := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.join(ada, "GA5A", 1400, 500)
	r.join(bo, "GA5A", 600, 500)
	drain(ada)
	drain(bo)

	r.do(ada, map[string]any{"t": "cubi_race", "ref": 1, "c": "npc_cubimal_chick", "name": "", "x": 1400, "y": 500, "dir": -1, "speed": 50, "secs": 5})
	race := cubiOne(t, drain(bo), "cubi_race")["race"].(map[string]any)
	if race["dir"] != float64(-1) {
		t.Fatalf("expected dir -1, got %v", race["dir"])
	}
	// Runs left 50 * 2 * 5 = 500 px -> x = 900 -> 5 planks.
	r.advance(7 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_race_end", "ref": 1, "x": 900})
	end := cubiOne(t, drain(bo), "cubi_race_end")
	if end["x"] != float64(900) || end["planks"] != 5.0 || end["text"] != "Ada's Chick Cubimal went 5 planks before stopping." {
		t.Fatalf("left end %v", end)
	}
}
