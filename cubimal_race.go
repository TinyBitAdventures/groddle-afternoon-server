package main

// Cubimal races everyone on a street sees (#896, register G947). In GameServerJS
// npc_cubimal_base (line numbers from items/npc_cubimal_chick.js) verbs.race 488
// puts the figure on the location at its owner's feet (apiPutItemIntoPosition),
// onRaceStart 950 sends it right along the street at randInt(15, 85) for
// randInt(2, 10) s (apiFindPath + setAndBroadcastState('race'): server NPC
// movement every player there sees), isSwarm 624 counts every racing figure on
// the location and grants The Swarm to each owner at 31, and onRaceEnd 928
// tells the whole location "<owner>'s Chick Cubimal went 7.24 planks before
// stopping." (location.js sendActivity 4068-4080). Three seconds later the
// figure goes back to its owner's pack (returnToPack 966).
//
// The owner's game rolls the speed and the time (as solo always has) and walks
// the figure over its street; the server checks the roll is one the source
// could make, tells the street, counts The Swarm from every figure out on the
// street, and turns the owner's stopping point into the planks line after
// holding it to what that speed and time can reach. The numbers and the words
// are the game's (data/cubimal_battle.json "race", tools/build-realtime-cubimal-battle.mjs).
//
// Client to server:
//
//	{"t":"cubi_race","ref":3,"c":"npc_cubimal_chick","name":"Sprocket","x":512,"y":-60,"speed":40,"secs":6}   set a figure down to race (ref: the game's own number for it)
//	{"t":"cubi_race_end","ref":3,"x":990}                                                                       it stopped there
//
// Server to client:
//
//	{"t":"cubi_race","race":Race}                   to the street but its owner: a figure set down to race
//	{"t":"cubi_races","street":"…","races":[Race…]}  on joining a street with figures racing: those
//	{"t":"cubi_race_end","id":"7-3","x":990,"planks":4.78,"text":"Ada's Chick Cubimal went 4.78 planks before stopping."}   to the street but its owner
//	{"t":"cubi_race_gone","id":"7-3"}               to the street but its owner: the figure was taken off (its owner left, or it never stopped)
//	{"t":"cubi_swarm","grant":["the_swarm"],"count":31}   to each owner with a figure out when the street reaches 31
//	{"t":"error","code":"cubi_race","message":"…"}   refused (slow_down, too_many, bad figure, not on a street)
//
// Race: {"id":"7-3","owner":7,"name":owner's name,"c":class,"label":figure name or kind,"x":…,"y":…,"speed":40,"secs":6,"ago":ms since set down}
//
// Ours: a player sets down at most one figure every raceGap and has at most
// racePerPlayer out (the source had neither limit); a street holds at most
// racePerStreet; a figure whose owner leaves the street or goes offline comes
// off the street at once (in the source it finished its run); a figure whose
// owner never says where it stopped comes off quietly endGrace after its time.

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"time"
)

type cubiRaceTable struct {
	Race struct {
		WindUpMs   int64   `json:"windUpMs"`
		SpeedMin   int     `json:"speedMin"`
		SpeedMax   int     `json:"speedMax"`
		SecsMin    int     `json:"secsMin"`
		SecsMax    int     `json:"secsMax"`
		PxPerSpeed float64 `json:"pxPerSpeed"`
		PlankPx    float64 `json:"plankPx"`
		ReturnMs   int64   `json:"returnMs"`
		SwarmSize  int     `json:"swarmSize"`
		Swarm      string  `json:"swarmAchievement"`
		Went       string  `json:"went"`
	} `json:"race"`
	Labels map[string]string `json:"labels"`
}

const (
	cubiRaceGap       = 250 * time.Millisecond
	cubiRacePerPlayer = 50
	cubiRacePerStreet = 200
	// cubiRaceNear: a figure is set down where its owner stands; a start further than this from
	// where the server last saw the owner is put at the owner's feet instead.
	cubiRaceNear = 200.0
	// cubiRaceEndGrace: how long after its time the server waits for the owner's stopping point.
	cubiRaceEndGrace = 5 * time.Second
	// cubiRaceSlack: the owner's clock started before the server heard of the race.
	cubiRaceSlack = time.Second
)

type cubiRacer struct {
	id        string
	owner     int64
	ownerName string
	ref       int64
	street    string
	class     string
	label     string
	x, y      float64
	dir       int // 1 right (default), -1 left (#1775)
	speed     int
	secs      int
	placedAt  time.Time
	ended     bool
	gone      bool
}

type cubiRaces struct {
	h        *Hub
	t        cubiRaceTable
	races    map[string]*cubiRacer
	placedAt map[int64]time.Time
	swarmed  map[int64]bool // owners told of The Swarm (once a run of the server)
}

func init() { modules = append(modules, newCubiRaces) }

func newCubiRaces(h *Hub) Module {
	m := &cubiRaces{h: h, races: map[string]*cubiRacer{}, placedAt: map[int64]time.Time{}, swarmed: map[int64]bool{}}
	if err := json.Unmarshal(cubiBattleJSON, &m.t); err != nil {
		panic("realtime: data/cubimal_battle.json race: " + err.Error())
	}
	if m.t.Race.SpeedMax <= 0 || m.t.Race.SecsMax <= 0 || m.t.Race.Went == "" {
		panic("realtime: data/cubimal_battle.json has no race table (node tools/build-realtime-cubimal-battle.mjs)")
	}
	return m
}

func (m *cubiRaces) Register(r *Registry) {
	r.Handle("cubi_race", m.place)
	r.Handle("cubi_race_end", m.end)
	r.OnConnect(func(cl *Client) { m.leave(cl.ID()) })
	r.OnJoin(m.joined)
	r.OnLeave(func(cl *Client, _ string) { m.leave(cl.ID()) })
	r.OnDisconnect(func(cl *Client) { delete(m.placedAt, cl.ID()) })
}

func (m *cubiRaces) refuse(cl *Client, message string) { m.h.ErrorLocked(cl, "cubi_race", message) }

func (m *cubiRaces) view(r *cubiRacer) map[string]any {
	return map[string]any{"id": r.id, "owner": r.owner, "name": r.ownerName, "c": r.class, "label": r.label,
		"x": math.Round(r.x), "y": math.Round(r.y), "dir": r.dir, "speed": r.speed, "secs": r.secs,
		"ago": m.h.Now().Sub(r.placedAt).Milliseconds()}
}

func (m *cubiRaces) count(pred func(r *cubiRacer) bool) int {
	n := 0
	for _, r := range m.races {
		if !r.gone && pred(r) {
			n++
		}
	}
	return n
}

func (m *cubiRaces) place(cl *Client, frame json.RawMessage) {
	var msg struct {
		Ref   int64    `json:"ref"`
		C     string   `json:"c"`
		Name  string   `json:"name"`
		X     *float64 `json:"x"`
		Y     *float64 `json:"y"`
		Dir   int      `json:"dir"`
		Speed float64  `json:"speed"`
		Secs  float64  `json:"secs"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		m.refuse(cl, "bad message")
		return
	}
	street := cl.Street()
	if street == "" {
		m.refuse(cl, "not on a street")
		return
	}
	kind, ok := m.t.Labels[msg.C]
	if !ok {
		m.refuse(cl, "not a figure that races")
		return
	}
	speed, secs := int(msg.Speed), int(msg.Secs)
	if float64(speed) != msg.Speed || float64(secs) != msg.Secs ||
		speed < m.t.Race.SpeedMin || speed > m.t.Race.SpeedMax || secs < m.t.Race.SecsMin || secs > m.t.Race.SecsMax {
		m.refuse(cl, "not a race the figure can run")
		return
	}
	id := fmt.Sprintf("%d-%d", cl.ID(), msg.Ref)
	if msg.Ref <= 0 || m.races[id] != nil {
		m.refuse(cl, "bad ref")
		return
	}
	now := m.h.Now()
	if at, ok := m.placedAt[cl.ID()]; ok && now.Sub(at) < cubiRaceGap {
		m.refuse(cl, "slow_down")
		return
	}
	if m.count(func(r *cubiRacer) bool { return r.owner == cl.ID() }) >= cubiRacePerPlayer ||
		m.count(func(r *cubiRacer) bool { return r.street == street }) >= cubiRacePerStreet {
		m.refuse(cl, "too_many")
		return
	}
	m.placedAt[cl.ID()] = now
	x, y := cl.Pos()
	if msg.X != nil && msg.Y != nil && math.Abs(*msg.X-x) <= cubiRaceNear && math.Abs(*msg.Y-y) <= cubiRaceNear {
		x, y = *msg.X, *msg.Y
	}
	label := cleanCopyName(msg.Name, 32)
	if label == "" {
		label = kind
	}
	dir := 1
	if msg.Dir < 0 {
		dir = -1
	}
	r := &cubiRacer{id: id, owner: cl.ID(), ownerName: cl.Name(), ref: msg.Ref, street: street, class: msg.C, label: label,
		x: x, y: y, dir: dir, speed: speed, secs: secs, placedAt: now}
	m.races[id] = r
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "cubi_race", "race": m.view(r)}, cl.ID())
	windUp := time.Duration(m.t.Race.WindUpMs) * time.Millisecond
	m.h.After(windUp, func() { m.started(r) })
	m.h.After(windUp+time.Duration(secs)*time.Second+cubiRaceEndGrace, func() {
		if m.races[r.id] == r && !r.ended {
			m.takeOff(r)
		}
	})
}

// started is onRaceStart's isSwarm 624: every figure out racing on the street counts, every owner gets it.
func (m *cubiRaces) started(r *cubiRacer) {
	if m.races[r.id] != r || r.gone {
		return
	}
	n := m.count(func(o *cubiRacer) bool { return o.street == r.street })
	if n < m.t.Race.SwarmSize || m.t.Race.Swarm == "" {
		return
	}
	owners := map[int64]bool{}
	for _, o := range m.races {
		if !o.gone && o.street == r.street {
			owners[o.owner] = true
		}
	}
	ids := make([]int64, 0, len(owners))
	for id := range owners {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if m.swarmed[id] {
			continue
		}
		if cl := m.h.ClientLocked(id); cl != nil {
			m.swarmed[id] = true
			m.h.SendLocked(cl, map[string]any{"t": "cubi_swarm", "grant": []string{m.t.Race.Swarm}, "count": n})
		}
	}
}

// planksText is onRaceEnd 930-931: (x - start_point) / 100, from whole pixels as the game shows it.
func planksText(planks float64) string { return strconv.FormatFloat(planks, 'f', -1, 64) }

// end is onRaceEnd: the owner's stopping point, held to what the roll and the time could reach.
func (m *cubiRaces) end(cl *Client, frame json.RawMessage) {
	var msg struct {
		Ref int64   `json:"ref"`
		X   float64 `json:"x"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		m.refuse(cl, "bad message")
		return
	}
	r := m.races[fmt.Sprintf("%d-%d", cl.ID(), msg.Ref)]
	if r == nil || r.ended || r.gone {
		return // already off the street (it left with its owner, or ran out of time): nothing to say
	}
	r.ended = true
	noteRaceLocked(m.h, "cubimal", "cubimal", "won") // race_log.go
	full := float64(r.speed) * m.t.Race.PxPerSpeed * float64(r.secs)
	run := m.h.Now().Sub(r.placedAt) - time.Duration(m.t.Race.WindUpMs)*time.Millisecond + cubiRaceSlack
	byTime := float64(r.speed) * m.t.Race.PxPerSpeed * math.Max(0, run.Seconds())
	signed := (msg.X - r.x) * float64(r.dir)
	dx := math.Round(math.Max(0, math.Min(signed, math.Min(full, byTime))))
	if math.IsNaN(dx) {
		dx = 0
	}
	planks := dx / m.t.Race.PlankPx
	endX := r.x + dx*float64(r.dir)
	text := fmt.Sprintf(m.t.Race.Went, r.ownerName+"'s", m.t.Labels[r.class], planksText(planks))
	m.h.BroadcastStreetLocked(r.street, map[string]any{"t": "cubi_race_end", "id": r.id, "x": endX, "planks": planks, "text": text}, r.owner)
	// isSwarm counts it until returnToPack, three seconds on.
	m.h.After(time.Duration(m.t.Race.ReturnMs)*time.Millisecond, func() {
		if m.races[r.id] == r {
			delete(m.races, r.id)
		}
	})
}

// takeOff takes a figure off the street now.
func (m *cubiRaces) takeOff(r *cubiRacer) {
	if m.races[r.id] != r {
		return
	}
	delete(m.races, r.id)
	r.gone = true
	if !r.ended {
		noteRaceLocked(m.h, "cubimal", "cubimal", "off") // race_log.go
	}
	m.h.BroadcastStreetLocked(r.street, map[string]any{"t": "cubi_race_gone", "id": r.id}, r.owner)
}

// leave takes every figure a player has out off its street (its game puts them back in its pack).
func (m *cubiRaces) leave(id int64) {
	var mine []*cubiRacer
	for _, r := range m.races {
		if r.owner == id {
			mine = append(mine, r)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].ref < mine[j].ref })
	for _, r := range mine {
		m.takeOff(r)
	}
}

func (m *cubiRaces) joined(cl *Client) {
	street := cl.Street()
	var list []*cubiRacer
	for _, r := range m.races {
		if r.street == street && !r.gone && !r.ended && r.owner != cl.ID() {
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].owner != list[j].owner {
			return list[i].owner < list[j].owner
		}
		return list[i].ref < list[j].ref
	})
	out := make([]map[string]any, 0, len(list))
	for _, r := range list {
		out = append(out, m.view(r))
	}
	m.h.SendLocked(cl, map[string]any{"t": "cubi_races", "street": street, "races": out})
}
