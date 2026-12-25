package main

import (
	"slices"
	"time"
)

// Who counts in a Rook fight (Austin 2026-12-24): the players on the street who are there, not the ones
// who are away. The Rook's strength (arrive, grow), the lone fighter's orb (fireOrb) and who can be
// knocked down (strikePlayers) go by fighters. The source had no lone rule and never asked is_afk here
// (inc_rook.js doOrbAttack 684-812); only its quoin shards did (quoin.js 106).
//
// Away is what the player's page says, or its silence (quoins.go away). Whatever it says, a player who
// did something in the fight in the last rookActFor is there, and so is one who is knocked down.
//
// Everyone on the street, away or not, still hears the fight, is struck by its waves, rests from the
// Rook after it and has the iMG for seeing it beaten, as in the source (getActivePlayers: whoever is on
// the street).

const (
	rookActFor     = awayAfter        // as long as a page takes to call its player away
	rookCountEvery = 15 * time.Second // ours: how often the street hears who has gone away
)

// there is whether a player on the attack's street counts in the fight.
func (m *rook) there(a *rookAttack, cl *Client) bool {
	if at, ok := a.actedAt[cl.ID()]; ok && m.h.Now().Sub(at) < rookActFor {
		return true
	}
	if s := m.streets[a.street]; s != nil && s.down[cl.ID()] != nil {
		return true
	}
	away, ok := m.h.ProvidedLocked("quoins.away").(func(*Client) bool)
	return !ok || !away(cl)
}

// away is the players on the attack's street who do not count, by id.
func (m *rook) away(a *rookAttack) []int64 {
	out := []int64{}
	for _, cl := range m.h.StreetLocked(a.street) {
		if !m.there(a, cl) {
			out = append(out, cl.ID())
		}
	}
	slices.Sort(out)
	return out
}

// fighters is the crowd the Rook faces: one at least.
func (m *rook) fighters(a *rookAttack) int {
	return max(1, len(m.h.StreetLocked(a.street))-len(m.away(a)))
}

// acted is a player doing something in the fight.
func (m *rook) acted(cl *Client) {
	if _, a := m.here(cl); a != nil {
		a.actedAt[cl.ID()] = m.h.Now()
		m.recount(a.street)
	}
}

// recount looks at the crowd again: the Rook grows with whoever arrived or came back, and the street
// hears when who is away has changed. Going away takes no strength off, as walking off does not.
func (m *rook) recount(tsid string) {
	s := m.streets[tsid]
	if s == nil || !rookRunning(s.attack) {
		return
	}
	a := s.attack
	before := a.crowd
	m.grow(a)
	if a.crowd != before {
		m.broadcast(tsid, map[string]any{"type": "crowd", "crowd": a.crowd})
	} else if !slices.Equal(m.away(a), a.awayTold) {
		m.broadcast(tsid, nil)
	}
}

// keepCount recounts now and then: nothing is heard from a page that has stopped.
func (m *rook) keepCount(a *rookAttack) {
	m.after(a, "count", rookCountEvery, func() {
		m.recount(a.street)
		m.keepCount(a)
	})
}
