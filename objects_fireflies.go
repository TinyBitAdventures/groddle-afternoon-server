package main

// Fireflies on a street are the street's (report #930). In Glitch a Firefly was one npc_firefly item
// on the street, so everyone there saw it:
//
//   - The street's own (a spawner's, spawner.js spawn_class npc_firefly) are shared resource nodes,
//     node:npc_firefly:<n>, as the Salmon are: the one a player's open jar drew in went into that jar
//     (firefly_jar.js addFirefly 237-262, npc_firefly.js attracting_onMsg 204-236: apiDelete) and was
//     gone for everyone until the spawner put another out 10 s later (spawn_interval). The page asks
//     with obj_act "catch" when one reaches its jar (rules "verbs": ["catch"], the game's
//     js/street-objects.js SERVER_NODE_VERBS); the first catch takes it, a later one is "not_ready".
//   - The ones let out of a jar (firefly_jar.js removeFirefly 444-470: a new npc_firefly at the player,
//     escaping to the nearest spawner, npc_firefly.js escaping_onEnter 261-288) were new items on the
//     street, everyone's, with no spawner: one caught was gone for good. They stayed until caught,
//     except that whenever a player came onto a street holding 50 or more Fireflies each one went
//     with chance 0.5 (wandering_onMsg player_enter 440-443). The server keeps them here, by street,
//     each at the middle of the box it wanders (box_center), and the state file keeps them.
//
// Client to server:
//
//	{"t":"obj_ffly","req":7,"do":"out","x":1210,"y":-420,"fx":980,"fy":-210}  one let out of your jar at
//	                                                      fx,fy (over your head), escaping to the box at x,y
//	{"t":"obj_ffly","req":8,"do":"catch","n":12}          let-out Firefly 12 reached your open jar
//	{"t":"obj_ffly","req":9,"do":"keep","flies":[[x,y],…]} the ones you let out here before the street
//	                                                      shared them (your save's), up to fflyKeepMax
//
// Server to client:
//
//	{"t":"obj_ok","req":7,"id":"ffly:12","verb":"out","n":12}    it is the street's, number 12
//	{"t":"obj_ok","req":8,"id":"ffly:12","verb":"catch","n":12}  it is yours (into the jar)
//	{"t":"obj_ok","req":9,"id":"ffly:0","verb":"keep","ns":[13,14,0]}  the street's now (0: no room)
//	{"t":"obj_no","req":8,"id":"ffly:12","verb":"catch","code":"gone","message":"…"}  someone was first
//	{"t":"obj_fflies","street":"…","add":[{"n":12,"x":0,"y":0,"fx":0,"fy":0}],"by":7,"now":…}  to the others
//	{"t":"obj_fflies","street":"…","gone":[12],"by":7,"now":…}                                 to the others
//
// The obj_sync snapshot carries the street's let-out Fireflies, "flies":[[n,x,y],…] (its presence
// says this server shares them). Ours: at most fflyMax lie on one street (a let-out past it is
// refused and stays the player's own on their page); a let-out is taken from where the player stands
// (the jar's contents are the player's save, as a jar given away or sold carries them).

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"
)

const (
	fireflyClass = "npc_firefly"
	// fflyThinAt: wandering_onMsg player_enter, num_fireflies >= 50 (the street's own counted too).
	fflyThinAt = 50
	// fflyThinChance: is_chance(0.50).
	fflyThinChance = 0.5
	// fflyMax: ours, the let-out Fireflies one street keeps.
	fflyMax = 200
	// fflyReach: how far from the player a Firefly may be let out (over the player's head) or caught
	// (the whistle draws from 500 px, firefly_jar.js findCloseStack radius, each in its 200 px box).
	fflyReach = 1000.0
	// fflyFar: how far a box may lie (ours: the nearest spawner may be anywhere on the street).
	fflyFar = 60000.0
	// fflyKeepMax: a save's let-out Fireflies handed over in one keep.
	fflyKeepMax = 50
	// The let-out and catch budget per player, beside the objects' own (seven let out 0.3 s apart and
	// seven caught in one whistle).
	fflyBurst = 16.0
	fflyEvery = 8.0
)

const (
	fflyGoneText = "That Firefly is gone."
	fflyFullText = "There are lots of Fireflies here already."
)

// streetFly is one Firefly let out on a street: its number, the middle of its box and whether it has
// yet to count for Night Lights (feats_night.go; false whenever that Feat is off).
type streetFly struct {
	N   int     `json:"n"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
	New bool    `json:"new,omitempty"`
}

// streetFlies is one street's let-out Fireflies and the last number given.
type streetFlies struct {
	Seq  int         `json:"seq"`
	List []streetFly `json:"list"`
}

type fflyMsg struct {
	Req int64   `json:"req"`
	Do  string  `json:"do"`
	N   int     `json:"n"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
	FX  float64 `json:"fx"`
	FY  float64 `json:"fy"`
	// Flies: a keep's boxes.
	Flies [][2]float64 `json:"flies"`
}

func fflyID(n int) string { return "ffly:" + strconv.Itoa(n) }

// fflyAllow is the let-out and catch budget (objects.allow's bucket, its own numbers).
func (o *objects) fflyAllow(cl *Client) bool {
	now := o.h.Now()
	if o.fflyLimits == nil {
		o.fflyLimits = map[int64]*objBucket{}
	}
	b := o.fflyLimits[cl.ID()]
	if b == nil {
		b = &objBucket{tokens: fflyBurst, at: now}
		o.fflyLimits[cl.ID()] = b
	}
	b.tokens = math.Min(fflyBurst, b.tokens+now.Sub(b.at).Seconds()*fflyEvery)
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// ownFireflies counts the street's own Fireflies (its npc_firefly spots).
func ownFireflies(spots map[string]*objSpot) int {
	n := 0
	for _, spot := range spots {
		if spot.kind == "node" && spot.class == fireflyClass {
			n++
		}
	}
	return n
}

// fliesSnapshot is the snapshot's "flies": [[n,x,y],…] in number order.
func (o *objects) fliesSnapshot(street string) [][3]float64 {
	out := make([][3]float64, 0)
	if sf := o.flies[street]; sf != nil {
		for _, f := range sf.List {
			out = append(out, [3]float64{float64(f.N), f.X, f.Y})
		}
	}
	return out
}

// thinFlies is player_enter (npc_firefly.js 440-443) for a player who came onto the street: with 50
// or more Fireflies there, each let-out one goes with chance 0.5. The others there hear which went.
func (o *objects) thinFlies(cl *Client, street string, spots map[string]*objSpot) {
	sf := o.flies[street]
	if sf == nil || len(sf.List)+ownFireflies(spots) < fflyThinAt {
		return
	}
	kept := make([]streetFly, 0, len(sf.List))
	gone := make([]int, 0)
	for _, f := range sf.List {
		if o.roll() < fflyThinChance {
			gone = append(gone, f.N)
			continue
		}
		kept = append(kept, f)
	}
	sf.List = kept
	if len(gone) > 0 {
		o.h.BroadcastStreetLocked(street, map[string]any{"t": "obj_fflies", "street": street, "gone": gone, "now": o.h.Now().UnixMilli()}, cl.ID())
		o.saveSoon()
	}
}

func (o *objects) handleFirefly(cl *Client, frame json.RawMessage) {
	var m fflyMsg
	if json.Unmarshal(frame, &m) != nil || m.Req < 1 || m.Req > 1<<31 || (m.Do != "out" && m.Do != "catch" && m.Do != "keep") || len(m.Flies) > fflyKeepMax {
		o.h.ErrorLocked(cl, "bad_obj", "That object message did not check out.")
		return
	}
	id := fflyID(m.N)
	no := func(code, message string) {
		o.h.SendLocked(cl, map[string]any{"t": "obj_no", "req": m.Req, "id": id, "verb": m.Do, "code": code, "message": message})
	}
	if !o.fflyAllow(cl) {
		no("slow_down", "Slow down a little.")
		return
	}
	street := cl.Street()
	if street == "" || o.spots(street) == nil {
		no("unknown", "That is not something here.")
		return
	}
	px, py := cl.Pos()
	near := func(x, y float64) bool { return math.Abs(px-x) <= fflyReach && math.Abs(py-y) <= fflyReach }
	now := o.h.Now().UnixMilli()
	bad := func(vs ...float64) bool {
		for _, v := range vs {
			if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > fflyFar {
				return true
			}
		}
		return false
	}
	room := func() *streetFlies {
		sf := o.flies[street]
		if sf == nil {
			sf = &streetFlies{}
			o.flies[street] = sf
		}
		return sf
	}
	add := func(sf *streetFlies, x, y float64) streetFly {
		sf.Seq++
		f := streetFly{N: sf.Seq, X: math.Round(x), Y: math.Round(y)}
		sf.List = append(sf.List, f)
		return f
	}
	switch m.Do {
	case "out":
		id = fflyID(0)
		if bad(m.X, m.Y, m.FX, m.FY) {
			no("bad", "That is not something here.")
			return
		}
		if !near(m.FX, m.FY) {
			no("far", objTextFar)
			return
		}
		sf := room()
		if len(sf.List) >= fflyMax {
			o.fireflyLetOut(cl, street) // it flew off all the same (I282)
			no("full", fflyFullText)
			return
		}
		f := add(sf, m.X, m.Y)
		id = fflyID(f.N)
		// Set where the list keeps it (its last): sf.List holds values.
		if o.fireflyLetOut(cl, street) {
			sf.List[len(sf.List)-1].New = true
		}
		o.h.SendLocked(cl, map[string]any{"t": "obj_ok", "req": m.Req, "id": id, "verb": "out", "n": f.N})
		row := map[string]any{"n": f.N, "x": f.X, "y": f.Y, "fx": math.Round(m.FX), "fy": math.Round(m.FY)}
		o.h.BroadcastStreetLocked(street, map[string]any{"t": "obj_fflies", "street": street, "add": []any{row}, "by": cl.ID(), "now": now}, cl.ID())
		return
	case "keep":
		// Ones a player let out here before the street shared them (their save's): the street's now,
		// where they wander (no escape to draw).
		id = fflyID(0)
		sf := room()
		ns := make([]int, 0, len(m.Flies))
		rows := make([]any, 0, len(m.Flies))
		for _, xy := range m.Flies {
			if bad(xy[0], xy[1]) || len(sf.List) >= fflyMax {
				ns = append(ns, 0)
				continue
			}
			f := add(sf, xy[0], xy[1])
			ns = append(ns, f.N)
			rows = append(rows, map[string]any{"n": f.N, "x": f.X, "y": f.Y})
		}
		o.h.SendLocked(cl, map[string]any{"t": "obj_ok", "req": m.Req, "id": id, "verb": "keep", "ns": ns})
		if len(rows) > 0 {
			o.h.BroadcastStreetLocked(street, map[string]any{"t": "obj_fflies", "street": street, "add": rows, "by": cl.ID(), "now": now}, cl.ID())
		}
		return
	}
	sf := o.flies[street]
	at := -1
	if sf != nil {
		at = sort.Search(len(sf.List), func(i int) bool { return sf.List[i].N >= m.N })
		if at >= len(sf.List) || sf.List[at].N != m.N {
			at = -1
		}
	}
	if at < 0 {
		no("gone", fflyGoneText)
		return
	}
	f := sf.List[at]
	if !near(f.X, f.Y) {
		no("far", objTextFar)
		return
	}
	if f.New {
		o.fireflyCaught(cl.ID(), street)
	}
	sf.List = append(sf.List[:at], sf.List[at+1:]...)
	o.h.SendLocked(cl, map[string]any{"t": "obj_ok", "req": m.Req, "id": id, "verb": "catch", "n": m.N})
	o.h.BroadcastStreetLocked(street, map[string]any{"t": "obj_fflies", "street": street, "gone": []int{m.N}, "by": cl.ID(), "now": now}, cl.ID())
}

// fliesRecord is the state file's let-out Fireflies (a Party Space's live as long as the space).
func (o *objects) fliesRecord() map[string]*streetFlies {
	out := map[string]*streetFlies{}
	for street, sf := range o.flies {
		if sf == nil || partyInstance(street) || (len(sf.List) == 0 && sf.Seq == 0) {
			continue
		}
		out[street] = &streetFlies{Seq: sf.Seq, List: append([]streetFly(nil), sf.List...)}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// fliesLoad takes the file's let-out Fireflies on the streets the layout still has, in number order.
func (o *objects) fliesLoad(rec map[string]*streetFlies) {
	for street, sf := range rec {
		if sf == nil || partyInstance(street) || o.w.streets[street] == nil {
			continue
		}
		list := make([]streetFly, 0, len(sf.List))
		seq := sf.Seq
		for _, f := range sf.List {
			if f.N < 1 || math.IsNaN(f.X) || math.IsNaN(f.Y) || math.Abs(f.X) > fflyFar || math.Abs(f.Y) > fflyFar {
				continue
			}
			list = append(list, f)
			seq = max(seq, f.N)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].N < list[j].N })
		if len(list) > fflyMax {
			list = list[len(list)-fflyMax:]
		}
		o.flies[street] = &streetFlies{Seq: seq, List: list}
	}
}
