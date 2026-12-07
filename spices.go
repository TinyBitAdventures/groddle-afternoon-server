package main

// Spice stacks lying on their streets, shared (#777, after the door keys in keys.go). The December
// 2012 location files list spice stacks on the ground of East Spice (three Camphor, an Allspice and
// an Old(er) Spice) and Flipside (two Turmeric), streets that also list a `spawner` (GameServerJS
// items/spawner.js 22-32: spawn_count 1, max_count 1; interval and position lost). Online there is
// ONE stack on each spot for everyone on the street: the first to pick it up has it, it is gone for
// everyone, and it comes back one game day (4 real hours) after the pickup. The game day is the
// game's choice (inventions spice-stack-spots): Glitch's spawner timers were lost.
//
// The spots (street, feet x/y in the street's screen space, class, count) are the game's table
// (groddle-afternoon public/js/spice-stacks.js SPICE_STACKS, from tools/build-spice-stacks.mjs), in
// data/spice-stacks.json written by its tools/build-realtime-spice-stacks.mjs; a spot's id is its
// index there. The pickup reach is the source's verb_radius, 800 px (config_prod.js:37, as
// keys.go). A pickup is credited to the site's ledger as an item taken from the street
// (credits.go "take").
//
// What lies where is kept in memory only: after a restart every stack is back.
//
// Client to server:
//
//	{"t":"spice_sync","street":"GM…"}               after a join: the stacks on this street, please
//	{"t":"spice_take","street":"GM…","i":2}         Pick up on spot 2's stack
//
// Server to client:
//
//	{"t":"spices","street":"GM…","spices":[{"i":2,"c":"camphor","n":1,"x":2950,"y":1775,"here":true}]}
//	    the answer to spice_sync ("spices":[] for a street with none); "back": ms until a taken stack returns
//	{"t":"spice_got","street":"GM…","i":2,"c":"camphor","n":1,"oid":"spice_got:…"}   to the taker: into the pack; owed until owed_ack (owe.go)
//	{"t":"spice_taken","street":"GM…","i":2,"id":7,"name":"Ada"} to everyone else on the street
//	{"t":"spice_back","street":"GM…","i":2}                      to everyone on the street: it lies there again
//	{"t":"spice_refused","street":"GM…","i":2,"why":"gone|far|street|unknown|slow"}
//
// QA: GRODDLE_SPICES_RESPAWN=<seconds> (env, lane servers only) shortens the respawn for a test; the
// shipped value is the data's 14400.

import (
	_ "embed"
	"encoding/json"
	"log"
	"math"
	"os"
	"strconv"
	"time"
)

//go:embed data/spice-stacks.json
var spiceStacksJSON []byte

const (
	spiceReach       = 800.0 // config_prod.js:37 verb_radius, as keys.go keyReach
	spiceTakesPerSec = 4
)

type spiceSpot struct {
	Street string
	X, Y   float64
	Class  string
	Count  int
}

type spiceData struct {
	Respawn int
	spots   []spiceSpot
	byStr   map[string][]int
}

func parseSpiceData(b []byte) (*spiceData, error) {
	var raw struct {
		Respawn int                  `json:"respawn"`
		Spots   [][5]json.RawMessage `json:"spots"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	d := &spiceData{Respawn: raw.Respawn, byStr: map[string][]int{}}
	for _, r := range raw.Spots {
		var s spiceSpot
		if json.Unmarshal(r[0], &s.Street) != nil || json.Unmarshal(r[1], &s.X) != nil || json.Unmarshal(r[2], &s.Y) != nil ||
			json.Unmarshal(r[3], &s.Class) != nil || json.Unmarshal(r[4], &s.Count) != nil || s.Class == "" || s.Count <= 0 {
			// A bad row keeps its index (ids are indexes) but lies nowhere.
			d.spots = append(d.spots, spiceSpot{})
			continue
		}
		d.byStr[s.Street] = append(d.byStr[s.Street], len(d.spots))
		d.spots = append(d.spots, s)
	}
	return d, nil
}

type spicesModule struct {
	h       *Hub
	data    *spiceData
	respawn time.Duration
	// gone[i]: spot i's stack was taken; it comes back at due.
	gone map[int]keyTaken
	// takes: per player, requests in the current second.
	takes map[int64]*keyRate
}

func init() { modules = append(modules, newSpices) }

func newSpices(h *Hub) Module {
	d, err := parseSpiceData(spiceStacksJSON)
	if err != nil {
		panic("realtime: data/spice-stacks.json: " + err.Error())
	}
	return newSpicesWith(h, d)
}

func newSpicesWith(h *Hub, d *spiceData) *spicesModule {
	respawn := time.Duration(d.Respawn) * time.Second
	if respawn <= 0 {
		respawn = 4 * time.Hour
	}
	if s, err := strconv.Atoi(os.Getenv("GRODDLE_SPICES_RESPAWN")); err == nil && s > 0 {
		respawn = time.Duration(s) * time.Second
		log.Printf("spices: GRODDLE_SPICES_RESPAWN: spice stacks come back %v after a pickup (QA)", respawn)
	}
	return &spicesModule{h: h, data: d, respawn: respawn, gone: map[int]keyTaken{}, takes: map[int64]*keyRate{}}
}

func (m *spicesModule) Register(r *Registry) {
	r.Handle("spice_sync", m.sync)
	r.Handle("spice_take", m.take)
	r.OnDisconnect(func(cl *Client) { delete(m.takes, cl.ID()) })
}

// slow counts a request against the player's per-second allowance.
func (m *spicesModule) slow(cl *Client) bool {
	now := m.h.Now()
	r := m.takes[cl.ID()]
	if r == nil {
		r = &keyRate{}
		m.takes[cl.ID()] = r
	}
	if now.Sub(r.window) >= time.Second {
		r.window, r.n = now, 0
	}
	r.n++
	return r.n > spiceTakesPerSec
}

func (m *spicesModule) sync(cl *Client, frame json.RawMessage) {
	var msg struct {
		Street string `json:"street"`
	}
	if json.Unmarshal(frame, &msg) != nil || cl.Street() == "" || msg.Street != cl.Street() || m.slow(cl) {
		return
	}
	now := m.h.Now()
	list := []map[string]any{}
	for _, i := range m.data.byStr[msg.Street] {
		s := m.data.spots[i]
		k := map[string]any{"i": i, "c": s.Class, "n": s.Count, "x": s.X, "y": s.Y, "here": true}
		if g, ok := m.gone[i]; ok {
			k["here"] = false
			k["back"] = max(int64(0), g.due.Sub(now).Milliseconds())
		}
		list = append(list, k)
	}
	m.h.SendLocked(cl, map[string]any{"t": "spices", "street": msg.Street, "spices": list})
}

func (m *spicesModule) refuse(cl *Client, street string, i int, why string) {
	m.h.SendLocked(cl, map[string]any{"t": "spice_refused", "street": street, "i": i, "why": why})
}

func (m *spicesModule) take(cl *Client, frame json.RawMessage) {
	var msg struct {
		Street string `json:"street"`
		I      *int   `json:"i"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.I == nil || !streetRe.MatchString(msg.Street) {
		m.h.ErrorLocked(cl, "bad_spice", "That pickup did not make sense.")
		return
	}
	i := *msg.I
	if m.slow(cl) {
		m.refuse(cl, msg.Street, i, "slow")
		return
	}
	street := cl.Street()
	if street == "" || msg.Street != street {
		m.refuse(cl, msg.Street, i, "street")
		return
	}
	if i < 0 || i >= len(m.data.spots) || m.data.spots[i].Street != street {
		m.refuse(cl, street, i, "unknown")
		return
	}
	if _, gone := m.gone[i]; gone {
		m.refuse(cl, street, i, "gone")
		return
	}
	s := m.data.spots[i]
	px, py := cl.Pos()
	if math.Hypot(s.X-px, s.Y-py) > spiceReach {
		m.refuse(cl, street, i, "far")
		return
	}
	// First to ask has it: gone for everyone, back a game day later.
	due := m.h.Now().Add(m.respawn)
	m.gone[i] = keyTaken{due: due, stop: m.h.After(m.respawn, func() { m.back(i) })}
	// Owed until the taker's page saves it (owe.go, R3): the ledger has it from here on.
	m.h.OweLocked(cl.ID(), "spice_got", street+"-"+strconv.Itoa(i)+"-"+strconv.FormatInt(m.h.Now().UnixMilli(), 10), map[string]any{"street": street, "i": i, "c": s.Class, "n": s.Count})
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "spice_taken", "street": street, "i": i, "id": cl.ID(), "name": cl.Name()}, cl.ID())
	creditLocked(m.h, cl.ID(), "take", creditItem(s.Class, s.Count))
}

func (m *spicesModule) back(i int) {
	if _, ok := m.gone[i]; !ok {
		return
	}
	delete(m.gone, i)
	street := m.data.spots[i].Street
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "spice_back", "street": street, "i": i}, 0)
}
