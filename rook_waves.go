package main

// The Rook's waves and what holds it (I720, I317): rook.go's fight with something to lose, and a second
// way to help. Ours but for the numbers marked with their source.
//
// The waves. The Rook's three wing beats hit harder each time: each thing and each player on the street
// is hit with rookWaveChance 0.5 (include/rook.js 35, every beat in the source), then 0.75, then 1. The
// third is a lost fight: everything rooked stays so until players revive it. The Rook never kills a
// tree (objects.go, patches_trees.go).
//
// A player who is hit is
//   - knocked down for rookDownFor (catalog_buffs.js "rooked", 10 s) when all of these hold: they were in
//     an orb that struck the Rook since it was last stunned or last landed a wave (inc_rook.js
//     doOrbAttack 803-811, the Rook's Wrath: only they were ever rooked), their ledger level is at least
//     rookDownLevel, someone else is there (rook_away.go), and their game knows about it (rook_sync "w":1);
//   - else dizzy: half speed and half jump for rookDizzyFor (catalog_buffs.js "rooked_recovery").
//
// Knocked down, a player can't use the fight's own messages (code "down"); everything else works. It ends
// by itself, or when a friend helps, or when the player leaves the street, disconnects or is on a new
// socket, or when the attack clears. It is only ever in memory. It costs nothing (rook_you "wing_beat"
// takes the same 20 energy and 20 mood from everyone, as before).
//
//	{"t":"rook_help","id":7}   help 7 up: they are up rookHelpFor later if the helper is still in reach
//	{"t":"rook_help","id":0}   stop helping
//
// One helper at a time for one player, never someone who is down. Nothing is paid for it.
//
// Hugs and kisses. Some seconds after the Rook is stunned a window opens once (loveSoon) for rookLoveFor
// (catalog_buffs.js "rook_vulnerability_hug" and "_kiss", 10 s), for hugs or for kisses. Each one given
// to an animal or plant of the street that is not rooked holds the stun rookLoveAdd longer: rookLoveEach
// a player, each thing once, rookLoveMax in all, so a stun ends after two and a half minutes at most.
//
//	{"t":"rook_hug","kind":"hug","key":"npc_piggy:0"}
//
// Server to client, beside the attack every message carries ("window", "held", and "down" at its side:
// [{"id":7,"name":"Ada","in":ms,"by":8,"byName":"Bo","done":ms}], by 0 while nobody helps):
//
//	ev wing_beat                       also "down":[ids],"dizzy":[ids],"dizzyFor":ms
//	ev depart                          "lost":true after the third wave
//	ev window{kind} window_end hug{by,name,kind,key,add,held}
//	ev up{id,name,by,byName} help_start{id,by} help_stop{id,by}
//	rook_you why "hug" (energy)        the bear's own cost (emotional_bear.js: hug 5, kiss 10)
//	rook_no  what "hug" | "help"
//
// Trust: the server does not know who carries an Emotional Bear or where a street's animals wander (each
// game moves its own), so a hug is the player's word; the limits above bound what a false one is worth.

import (
	"encoding/json"
	"math"
	"sort"
	"time"
)

const (
	rookDownFor   = 10 * time.Second // catalog_buffs.js rooked
	rookDizzyFor  = 30 * time.Second // catalog_buffs.js rooked_recovery
	rookDownLevel = 5                // ours: nobody below it is knocked down
	rookHelpFor   = 3 * time.Second  // ours
	rookHelpReach = 300              // main.js doVerb 2939-2967: the default verb reach

	rookLoveWaitMin = 5 * time.Second  // ours: the window opens this long after the stun
	rookLoveWaitMax = 20 * time.Second // ours
	rookLoveFor     = 10 * time.Second // catalog_buffs.js rook_vulnerability_hug, _kiss
	rookLoveAdd     = 5 * time.Second  // ours
	rookLoveEach    = 3                // ours: hugs or kisses a player's word counts for, each stun
	rookLoveMax     = 30 * time.Second // ours: all of them together, each stun
)

// rookLoveEnergy is emotional_bear.js: a hug costs 5 energy, a kiss 10.
var rookLoveEnergy = map[string]int{"hug": 5, "kiss": 10}

// rookWaveChance is how likely the nth wave hits each thing and player.
func rookWaveChance(n int) float64 {
	switch {
	case n <= 1:
		return 0.5
	case n == 2:
		return 0.75
	}
	return 1
}

// things is what the Rook can strike on a street, key -> class: its things as clients report them, and
// its shared Patch trees as the patches module has them now (G564 slice 2).
func (m *rook) things(s *rookStreet, tsid string) map[string]string {
	classes := make(map[string]string, len(s.keys))
	for key, class := range s.keys {
		if rookKeyRe.MatchString(key) {
			classes[key] = class
		}
	}
	if fn, ok := m.h.ProvidedLocked("patches.rookable").(func(string) map[string]string); ok {
		for key, class := range fn(tsid) {
			if rookableClasses[class] && rookKeyClass(key) == class {
				classes[key] = class
			}
		}
	}
	return classes
}

// ---------------------------------------------------------------------------
// Knocked down
// ---------------------------------------------------------------------------

// rookDown is one player knocked down on a street, and who is helping them up.
type rookDown struct {
	id       int64
	name     string
	until    time.Time
	stop     func() bool
	by       int64
	byName   string
	done     time.Time
	stopHelp func() bool
}

// strikePlayers is the wave on the players there; it fills in the wing_beat event.
func (m *rook) strikePlayers(a *rookAttack, chance float64, ev map[string]any) {
	s := m.streets[a.street]
	here := m.h.StreetLocked(a.street)
	sort.Slice(here, func(i, j int) bool { return here[i].ID() < here[j].ID() })
	alone := m.fighters(a) <= 1 // nobody there to help them up
	down, dizzy := []int64{}, []int64{}
	for _, cl := range here {
		id := cl.ID()
		if s.down[id] != nil || m.roll() >= chance {
			continue
		}
		if a.marked[id] && m.aware[id] && !alone && cl.Level() >= rookDownLevel {
			m.knockDown(a.street, s, cl)
			down = append(down, id)
		} else {
			dizzy = append(dizzy, id)
		}
	}
	a.marked = map[int64]bool{}
	ev["down"], ev["dizzy"], ev["dizzyFor"] = down, dizzy, rookDizzyFor.Milliseconds()
}

func (m *rook) knockDown(tsid string, s *rookStreet, cl *Client) {
	m.stopHelping(tsid, s, cl.ID()) // whoever is down helps nobody
	d := &rookDown{id: cl.ID(), name: cl.Name(), until: m.h.Now().Add(rookDownFor)}
	s.down[d.id] = d
	d.stop = m.h.After(rookDownFor, func() {
		if s.down[d.id] == d {
			m.getUp(tsid, s, d, 0, "")
		}
	})
}

// drop forgets a knock down and its timers.
func (s *rookStreet) drop(d *rookDown) {
	d.stop()
	if d.stopHelp != nil {
		d.stopHelp()
	}
	delete(s.down, d.id)
}

func (m *rook) getUp(tsid string, s *rookStreet, d *rookDown, by int64, byName string) {
	s.drop(d)
	m.broadcast(tsid, map[string]any{"type": "up", "id": d.id, "name": d.name, "by": by, "byName": byName})
	m.tidy(tsid)
}

// allUp is the attack ending: nobody stays down.
func (s *rookStreet) allUp() {
	for _, d := range s.down {
		s.drop(d)
	}
}

func (m *rook) downState(s *rookStreet) []map[string]any {
	out := []map[string]any{}
	if s == nil {
		return out
	}
	now := m.h.Now()
	for _, d := range s.down {
		row := map[string]any{"id": d.id, "name": d.name, "in": rookMsLeft(now, d.until), "by": d.by, "byName": d.byName}
		if d.by != 0 {
			row["done"] = rookMsLeft(now, d.done)
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["id"].(int64) < out[j]["id"].(int64) })
	return out
}

// isDown refuses the fight's own messages from a player who is knocked down.
func (m *rook) isDown(cl *Client, what string) bool {
	s := m.streets[cl.Street()]
	if s == nil || s.down[cl.ID()] == nil {
		return false
	}
	m.no(cl, what, "down", "You are knocked down.")
	return true
}

// leftDown is a player leaving the street, however they went: up, and helping nobody there.
func (m *rook) leftDown(cl *Client, tsid string, s *rookStreet) {
	m.stopHelping(tsid, s, cl.ID())
	if d := s.down[cl.ID()]; d != nil {
		m.getUp(tsid, s, d, 0, "")
	}
}

// stopHelping ends the help a player is giving, if any.
func (m *rook) stopHelping(tsid string, s *rookStreet, by int64) {
	for _, d := range s.down {
		if d.by != by {
			continue
		}
		d.stopHelp()
		d.by, d.byName, d.stopHelp = 0, "", nil
		m.broadcast(tsid, map[string]any{"type": "help_stop", "id": d.id, "by": by})
	}
}

func (m *rook) inReach(a, b *Client) bool {
	ax, ay := a.Pos()
	bx, by := b.Pos()
	return math.Hypot(ax-bx, ay-by) <= rookHelpReach
}

func (m *rook) handleHelp(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.ID < 0 {
		m.no(cl, "help", "bad", "That message did not check out.")
		return
	}
	tsid := cl.Street()
	s := m.streets[tsid]
	if msg.ID == 0 {
		if s != nil {
			m.stopHelping(tsid, s, cl.ID())
		}
		return
	}
	if !m.allow(cl) {
		m.no(cl, "help", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	if m.isDown(cl, "help") {
		return
	}
	var d *rookDown
	if s != nil {
		d = s.down[msg.ID]
	}
	them := m.h.ClientLocked(msg.ID)
	if d == nil || them == nil || them.Street() != tsid || blockedBetween(m.h, cl.ID(), msg.ID) {
		m.no(cl, "help", "not_down", "They are up again.")
		return
	}
	if d.by == cl.ID() {
		return
	}
	if d.by != 0 {
		m.no(cl, "help", "busy", "Someone is already helping them up.")
		return
	}
	if !m.inReach(cl, them) {
		m.no(cl, "help", "far", "Get closer to help them up.")
		return
	}
	m.stopHelping(tsid, s, cl.ID()) // one at a time
	id, name := cl.ID(), cl.Name()
	d.by, d.byName, d.done = id, name, m.h.Now().Add(rookHelpFor)
	d.stopHelp = m.h.After(rookHelpFor, func() {
		if s.down[d.id] != d || d.by != id {
			return
		}
		friend, them := m.h.ClientLocked(id), m.h.ClientLocked(d.id)
		if friend == nil || them == nil || friend.Street() != tsid || !m.inReach(friend, them) {
			m.stopHelping(tsid, s, id)
			if friend != nil && friend.Street() == tsid {
				m.no(friend, "help", "far", "Get closer to help them up.")
			}
			return
		}
		m.getUp(tsid, s, d, id, name)
	})
	m.broadcast(tsid, map[string]any{"type": "help_start", "id": d.id, "by": id})
}

// ---------------------------------------------------------------------------
// Hugs and kisses
// ---------------------------------------------------------------------------

// rookLove is a stun's window: what it is for, until when, and what has been given.
type rookLove struct {
	kind  string
	until time.Time // zero: not open
	held  time.Duration
	by    map[int64]int
	used  map[string]bool
}

func (l *rookLove) state(now time.Time) any {
	if l.kind == "" || !l.until.After(now) {
		return nil
	}
	return map[string]any{"kind": l.kind, "in": rookMsLeft(now, l.until)}
}

// loveSoon starts a stun's one window, a little after the stun.
func (m *rook) loveSoon(a *rookAttack) {
	m.endLove(a)
	kind := "hug"
	if m.roll() >= 0.5 {
		kind = "kiss"
	}
	wait := rookLoveWaitMin + time.Duration(m.roll()*float64(rookLoveWaitMax-rookLoveWaitMin))
	m.after(a, "love", wait, func() { m.openLove(a, kind) })
}

func (m *rook) openLove(a *rookAttack, kind string) {
	if a.phase != "stunned" {
		return
	}
	a.love = rookLove{kind: kind, until: m.h.Now().Add(rookLoveFor), by: map[int64]int{}, used: map[string]bool{}}
	m.after(a, "love", rookLoveFor, func() {
		a.love.until = time.Time{}
		m.broadcast(a.street, map[string]any{"type": "window_end"})
	})
	m.broadcast(a.street, map[string]any{"type": "window", "kind": kind})
}

func (m *rook) endLove(a *rookAttack) {
	m.cancel(a, "love")
	a.love = rookLove{}
}

func (m *rook) handleHug(cl *Client, frame json.RawMessage) {
	var msg struct {
		Kind string `json:"kind"`
		Key  string `json:"key"`
	}
	if json.Unmarshal(frame, &msg) != nil || rookLoveEnergy[msg.Kind] == 0 || rookKeyClass(msg.Key) == "" {
		m.no(cl, "hug", "bad", "That message did not check out.")
		return
	}
	if !m.allow(cl) {
		m.no(cl, "hug", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	if m.isDown(cl, "hug") {
		return
	}
	s, a := m.here(cl)
	if a == nil || a.phase != "stunned" || a.love.kind != msg.Kind || !a.love.until.After(m.h.Now()) {
		m.no(cl, "hug", "closed", "The moment has passed.")
		return
	}
	l := &a.love
	switch {
	case m.things(s, a.street)[msg.Key] == "":
		m.no(cl, "hug", "bad", "That is not here.")
		return
	case s.rooked[msg.Key] != nil:
		m.no(cl, "hug", "rooked", "It is rooked. It needs reviving first.")
		return
	case l.used[msg.Key]:
		m.no(cl, "hug", "used", "That one has had its turn. Try another.")
		return
	case l.by[cl.ID()] >= rookLoveEach:
		m.no(cl, "hug", "enough", "You have done your part. Let the others have a turn.")
		return
	case l.held >= rookLoveMax:
		m.no(cl, "hug", "full", "The Rook will not hold still any longer than this.")
		return
	}
	l.used[msg.Key] = true
	l.by[cl.ID()]++
	l.held += rookLoveAdd
	a.clockAt = a.clockAt.Add(rookLoveAdd)
	m.armRecovery(a)
	m.you(cl, "hug", map[string]any{"energy": -rookLoveEnergy[msg.Kind], "kind": msg.Kind, "key": msg.Key})
	m.broadcast(a.street, map[string]any{"type": "hug", "by": cl.ID(), "name": cl.Name(), "kind": msg.Kind, "key": msg.Key,
		"add": rookLoveAdd.Milliseconds(), "held": l.held.Milliseconds()})
}
