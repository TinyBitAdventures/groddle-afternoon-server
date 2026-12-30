package main

// New players a Greeter can go and say hello to (Austin 2026-12-30: "Maybe the Greeters get access to
// see level 5 and under?"). Ours: Glitch's Greeters waited to be called (greeters.go), as ours did; a new
// player who does not know the Greeter Twig was never found.
//
// Client to server:
//
//	{"t":"greeter_new_players"}
//
// Server to client:
//
//	{"t":"greeter_new_players","players":[{"id":7,"name":"Ada","level":2,"street":"GA5…"},…]}
//
// Only a Greeter (greeters.go gr, full or in training: the site's word) is answered; anyone else gets
// {"t":"error","code":"not_greeter"} and no names. Listed: players in the game at newPlayerLevel or under,
// lowest level first, newPlayersMost at most. Never listed: the Greeter themselves, who appears offline
// (presence.go), who blocks the Greeter or is blocked by them, another Greeter, and who has no level on
// their ticket (a site from before Claims.Lvl). `street` is left out in a home, a quest or any other place
// that is no street, so nobody is told whose house someone is in.
//
// The level is the ledger's when they came online (Claims.Lvl), or a higher one they reached since
// (levels.go): saying a higher level only takes you off the list.

import (
	"encoding/json"
	"sort"
	"strings"
)

const (
	newPlayerLevel = 5
	newPlayersMost = 50
)

type newPlayer struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Level  int    `json:"level"`
	Street string `json:"street,omitempty"`
}

func (m *greeters) newPlayers(cl *Client, _ json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	if !m.isGreeter(cl.ID()) {
		m.h.ErrorLocked(cl, "not_greeter", "Only Greeters can see that.")
		return
	}
	m.h.SendLocked(cl, map[string]any{"t": "greeter_new_players", "players": m.newPlayersFor(cl.ID())})
}

// newPlayersFor is who greeter may be shown now.
func (m *greeters) newPlayersFor(greeter int64) []newPlayer {
	h := m.h
	since, _ := h.ProvidedLocked("levels.reached").(func(int64) int)
	out := []newPlayer{}
	for id, cl := range h.clients {
		if id == greeter || cl.closed || cl.lvl < 1 || h.off[id] || m.isGreeter(id) || blockedBetween(h, greeter, id) {
			continue
		}
		level := cl.lvl
		if since != nil {
			level = max(level, since(id))
		}
		if level > newPlayerLevel {
			continue
		}
		p := newPlayer{ID: id, Name: cl.Name(), Level: level}
		if s := cl.Street(); !strings.Contains(s, "_") {
			p.Street = s
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Level != b.Level {
			return a.Level < b.Level
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.ID < b.ID
	})
	return out[:min(len(out), newPlayersMost)]
}
