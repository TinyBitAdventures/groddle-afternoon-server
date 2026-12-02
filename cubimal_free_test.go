package main

import (
	"encoding/json"
	"testing"
	"time"
)

// cubiFreeRig is a hub with only the free-and-name module and a manual clock.
type cubiFreeRig struct {
	hub *Hub
	now time.Time
}

func newCubiFreeRig(t *testing.T) *cubiFreeRig {
	r := &cubiFreeRig{now: time.Unix(1_700_000_000, 0)}
	saved := modules
	modules = []moduleFactory{newCubiFree}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	return r
}

func (r *cubiFreeRig) do(cl *Client, msg map[string]any) {
	b, _ := json.Marshal(msg)
	r.hub.Handle(cl, b)
}

func (r *cubiFreeRig) on(id int64, name, street string, x, y float64) *Client {
	cl := r.hub.Connect(Claims{Sub: id, Name: name})
	r.do(cl, map[string]any{"t": "join", "street": street, "x": x, "y": y})
	return cl
}

// R3 (#896 follow-up): a figure set free poofs in and flies off for the whole street, and a figure's new
// name is said to the street, as Glitch's location saw them (onConversation 855, setFree 1041,
// animal_naming.js 49). Before, only the owner's game knew.
func TestCubiFreeAndNameTheStreetSeesThem(t *testing.T) {
	r := newCubiFreeRig(t)
	ada := r.on(1, "Ada", "GIF154IEV872JTD", 512, -60)
	bo := r.on(2, "Bo", "GIF154IEV872JTD", 700, -60)
	cy := r.on(3, "Cy", "GA5A", 512, -60)
	drain(ada)
	drain(bo)
	drain(cy)

	r.do(ada, map[string]any{"t": "cubi_free", "c": "npc_cubimal_chick", "name": "shit Sprocket", "x": 592, "y": -120})
	if got := drain(ada); len(got) != 0 {
		t.Fatalf("the owner draws its own: %v", got)
	}
	if got := drain(cy); len(got) != 0 {
		t.Fatalf("another street hears nothing: %v", got)
	}
	free := cubiOne(t, drain(bo), "cubi_free")
	if free["owner"] != float64(1) || free["name"] != "Ada" || free["c"] != "npc_cubimal_chick" || free["label"] != "#!@$ Sprocket" ||
		free["x"] != float64(592) || free["y"] != float64(-120) {
		t.Fatalf("free %v", free)
	}

	// A name: the street hears it, filtered; an unnamed figure set free goes by its kind; a poof far from
	// its owner is put at the owner's feet.
	r.now = r.now.Add(2 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_named", "c": "npc_cubimal_chick", "name": "Mister Fuzz"})
	named := cubiOne(t, drain(bo), "cubi_named")
	if named["owner"] != float64(1) || named["name"] != "Ada" || named["label"] != "Mister Fuzz" {
		t.Fatalf("named %v", named)
	}
	r.do(ada, map[string]any{"t": "cubi_free", "c": "npc_cubimal_rook", "x": 5000, "y": -60})
	free = cubiOne(t, drain(bo), "cubi_free")
	if free["label"] != "Rook Cubimal" || free["x"] != float64(512) {
		t.Fatalf("free %v", free)
	}

	// Refused: too soon again, not a figure, no name, off a street.
	r.do(ada, map[string]any{"t": "cubi_free", "c": "npc_cubimal_chick"})
	r.now = r.now.Add(2 * time.Second)
	r.do(ada, map[string]any{"t": "cubi_free", "c": "apple"})
	r.do(ada, map[string]any{"t": "cubi_named", "c": "npc_cubimal_chick", "name": "<<>>"})
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("refusals reach nobody: %v", got)
	}
	var whys []string
	for _, e := range kinds(drain(ada), "error") {
		whys = append(whys, e["message"].(string))
	}
	if len(whys) != 3 || whys[0] != "slow_down" || whys[1] != "not a Cubimal" || whys[2] != "no name" {
		t.Fatalf("refusals %q", whys)
	}
}
