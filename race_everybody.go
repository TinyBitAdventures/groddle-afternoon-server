package main

// "Ask everybody online" (ours, Austin 2026-12-31): a Race Ticket's challenge is heard on its street, as in
// Glitch; the challenger may tick a box to have it heard by everybody online as well, at most now and then.
//
// Client to server:
//
//	{"t":"race_challenge","course":"canyon_run","ticket":"race_ticket","everybody":true}
//	{"t":"race_accept","from":7}                 the same accept, from any ordinary street
//
// Server to client:
//
//	hello … "raceAll":true                       this server takes "everybody" (an older one ignores it, so the
//	                                             game hides the box)
//	{"t":"race_call","from":{"id":7,"name":"Ada"},"course":"canyon_run","title":"Canyon Run","timeout":60}
//	                                             to everybody else in the game but the challenger's own street
//	                                             (they get race_challenged) and whoever blocks, or is blocked by, them
//	{"t":"race_refused","why":"everybody","text":"You asked everybody a little while ago. …"}
//
// The rules, all held here:
//   - One call a login each raceCallEach, one for the whole game each raceCallAll. Asked too soon, the
//     challenge is refused before the ticket is spent. The time runs from a call that went out.
//   - A player kept from chat, by a cone or a moderator, can't call everybody.
//   - A challenge that asks everybody needs nobody else on the street. Everything else about it is as it was: it
//     belongs to its street, lasts raceInviteTimeout, and gives the ticket back as any other (races.go).
//   - Somebody elsewhere may take it only from an ordinary street (farBlock). The race puts them in its own
//     street and their game brings them back, as it does every racer (record.returnTo), so anywhere a trip out
//     and back would lose something is refused: Hell, a race or another game, a quest room or a scene (no street
//     at all here), a party space or a hosted event, a home, a hall, a train, the Testers' Lab and the places
//     only it leads to. Their game refuses what only it knows (a Contraband run, a Rook's hold). It is asked
//     again when the race starts, five seconds on: a racer gone somewhere like that by then is left out, and the
//     race is called off with the ticket back, as when one croaks.

import (
	"fmt"
	"strings"
	"time"
)

const (
	raceCallEach = 10 * time.Minute // one call to everybody a player
	raceCallAll  = 2 * time.Minute  // one call to everybody in the whole game
)

const (
	raceCallChat  = "You can't ask everybody while you are kept from chat."
	raceFarQuiet  = "You can't join a race from here. Go out to a street first."
	raceFarRacing = "You are already in a game!"
)

// raceCalls is when everybody was last asked, and by whom (logins).
type raceCalls struct {
	all time.Time
	by  map[int64]time.Time
}

// raceWaitText is how long, in the words a player reads.
func raceWaitText(d time.Duration) string {
	if d <= time.Minute {
		return "in a minute"
	}
	return fmt.Sprintf("in %d minutes", int((d+time.Minute-1)/time.Minute))
}

// callBlock is why cl can't ask everybody now ("" when they can).
func (m *races) callBlock(cl *Client) (string, string) {
	if m.h.modConeLocked(cl.ID()) || m.h.modSilencedRoomLocked(cl.ID(), "global") {
		return "everybody", raceCallChat
	}
	now := m.h.Now()
	if at, ok := m.calls.by[cl.acct]; ok {
		if left := raceCallEach - now.Sub(at); left > 0 {
			return "everybody", "You asked everybody a little while ago. You can again " + raceWaitText(left) + ", or ask only this street."
		}
	}
	if !m.calls.all.IsZero() {
		if left := raceCallAll - now.Sub(m.calls.all); left > 0 {
			return "everybody", "Somebody else just asked everybody. Try again " + raceWaitText(left) + ", or ask only this street."
		}
	}
	return "", ""
}

// call tells everybody of a challenge just opened, and starts both waits.
func (m *races) call(cl *Client, inv *raceInvite) {
	now := m.h.Now()
	for k, at := range m.calls.by {
		if now.Sub(at) >= raceCallEach {
			delete(m.calls.by, k)
		}
	}
	m.calls.all, m.calls.by[cl.acct] = now, now
	noteRaceLocked(m.h, "race", inv.course, "asked")
	msg := map[string]any{"t": "race_call", "from": inv.from, "course": inv.course, "title": m.title(inv.course), "timeout": m.secondsLeft(inv)}
	for id, o := range m.h.clients {
		if id == cl.ID() || o.web || o.Street() == inv.street || blockedBetween(m.h, id, cl.ID()) {
			continue
		}
		m.h.SendLocked(o, msg)
	}
}

// farBlock is why a player on another street can't be taken into a race from where they stand ("" when they can).
func (m *races) farBlock(cl *Client) (string, string) {
	street := cl.Street()
	if inNaraka(street) {
		return "dead", raceTooDead
	}
	if strings.HasPrefix(street, "RACE_") || strings.HasPrefix(street, "CROWNS_") || strings.HasPrefix(street, "MAYHEM_") {
		return "busy", raceFarRacing
	}
	for _, game := range []string{"crowns.busy", "mayhem.busy"} {
		if in, _ := m.h.ProvidedLocked(game).(func(int64) bool); in != nil && in(cl.ID()) {
			return "busy", raceFarRacing
		}
	}
	key := gStreet(street)
	if !streetIndex[key] || streetRefused[key] != "" {
		return "street", raceFarQuiet
	}
	for _, tpl := range partyTemplates {
		if tpl.street == key {
			return "street", raceFarQuiet
		}
	}
	return "", ""
}
