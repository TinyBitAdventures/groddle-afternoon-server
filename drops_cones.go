package main

// Sno Cones on the shared ground (report #1023, root R50): a cone dropped on a public street, a home
// street, in a house or on a Tower floor is a shared stack (drops.go), and in the original two things
// happened to it that no pickup does:
//
//   - Bemoan (GameServerJS items/sno_cone_blue.js verbs.bemoan 64-100, and the other five colours):
//     anyone standing there may, "in_location"; the bemoaner gets the cone's bemoan iMG times the
//     count (19 for blue, stats_add_xp(19 * msg.count) 82) and the cone is gone
//     (parent_verb_sno_cone_base_bemoan 334-338, apiDelete).
//   - Melt (verbs.drop 149-165: a drop starts apiSetTimer('onMelt', 30 * 60 * 1000), 160; onMelt
//     388-390, apiDelete): 30 minutes after the drop the cone is gone, wherever it lies. A pickup
//     cancels the timer (onPickup 392-394), and only at home may a cone be picked up (verbs.pickup
//     113-116, the game's own rule).
//
// Here both take the stack off the site's ground as a street Piggy's bites do (POST
// groddle/v1/ledger/drop/eat, one at a time from the count this server holds: each bite is recorded
// once at the site, so asking again answers as recorded). The stack is in nobody's ledger, so nothing
// else moves; the iMG is not the ledger's: the bemoaner's game applies it once, by the op this sends
// (the trade slice's applied list, ledgerReceipt), as Math Mayhem's and Crowns' iMG are applied.
// While the site weighs a bemoan or a melt the stack is held (melting): nobody picks it up, a Piggy
// does not eat it and nobody else bemoans it, so one cone never gives two rewards.
//
// The drop time is the site's (groddle_drops created_at, sent as "at" when this server loads the
// ground), so a restart loses no melt: a cone older than 30 minutes melts as soon as it is loaded.
//
// Client to server:
//
//	{"t":"ground_bemoan","id":"drop-…","ox"?:640}
//
// Server to client:
//
//	{"t":"ground_bemoaned","op":"drop-…-b1","id":"drop-…","status":"settled"|"refused","why":"…","text":"…","c":"sno_cone_blue","n":1}
//	{"t":"ground_gone","id":"drop-…","by":{"id":9,"name":"Bo"}|null,"why":"bemoaned"|"melted"}   to the street
//	{"t":"ground_left","street":"…","id":"drop-…","n":2,"by":null}   a bemoan or melt the site stopped part way (rare): what is left

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"time"
)

// snoConeMelt is onMelt's timer (sno_cone_blue.js:160, 30 * 60 * 1000).
const snoConeMelt = 30 * time.Minute

// snoConeMeltAgain: a melt that found the stack busy (a pickup, a bite) or the site silent looks again.
const snoConeMeltAgain = 30 * time.Second

const (
	bemoanTextOnly = "Only a dropped sno cone can be bemoaned."                                        // ours
	bemoanTextFar  = "Oops. The %s got too far away for you to bemoan. Get closer and then try again." // main.js 2977, the verb's name
	bemoanTextBusy = "Someone is already busy with that sno cone."                                     // ours
	bemoanTextOff  = "You can't bemoan that right now."                                                // ours
)

// snoCones are the six cones with the bemoan verb and the melt timer (items/sno_cone_*.js).
var snoCones = map[string]bool{
	"sno_cone_blue": true, "sno_cone_green": true, "sno_cone_orange": true,
	"sno_cone_red": true, "sno_cone_purple": true, "sno_cone_rainbow": true,
}

// meltLater starts a cone's melt timer, or a Cup of Water's destroy timer (drops_cups.go), from its drop
// time (addRow: a drop, a load, a refresh). One past its time already (a load after a restart) goes now.
func (m *drops) meltLater(s *groundStack) {
	after, _, ok := groundTimer(s.C)
	if !ok {
		return
	}
	m.meltIn(s, max(0, s.At.Add(after).Sub(m.h.Now())))
}

// groundTimer is how long after its drop a class's timer takes it off the ground, and the ground_gone
// why it goes with: a Sno Cone's onMelt (30 minutes, "melted") or a Cup of Water's destroy (5 minutes,
// "destroyed").
func groundTimer(c string) (time.Duration, string, bool) {
	switch {
	case snoCones[c]:
		return snoConeMelt, "melted", true
	case c == cupOfWaterClass:
		return cupOfWaterGone, "destroyed", true
	}
	return 0, "", false
}

func (m *drops) meltIn(s *groundStack, d time.Duration) {
	m.h.After(d, func() { m.melt(s) })
}

// melt is onMelt (or a cup's destroy): the stack is gone for everyone.
func (m *drops) melt(s *groundStack) {
	if m.stacks[s.ID] != s || m.site == nil || s.Open { // I1613: set out on a table for guests, it keeps as it did there
		return
	}
	if s.picking != 0 || s.eating || s.melting {
		m.meltIn(s, snoConeMeltAgain)
		return
	}
	_, why, _ := groundTimer(s.C)
	m.consume(s, nil, why)
}

func (m *drops) refuseBemoan(cl *Client, id, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "ground_bemoaned", "id": id, "status": "refused", "why": why, "text": text})
}

// bemoanFrame is the bemoan verb on a cone lying here: anyone within reach, the whole stack.
func (m *drops) bemoanFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		ID string   `json:"id"`
		Ox *float64 `json:"ox"`
	}
	if json.Unmarshal(frame, &msg) != nil || !dropOpRe.MatchString(msg.ID) {
		m.refuseBemoan(cl, msg.ID, "bad", pickTextGone)
		return
	}
	s := m.stacks[msg.ID]
	if s == nil || s.Street != cl.Street() || s.N < 1 {
		m.refuseBemoan(cl, msg.ID, "gone", pickTextGone)
		return
	}
	if !snoCones[s.C] {
		m.refuseBemoan(cl, s.ID, "type", bemoanTextOnly)
		return
	}
	if m.site == nil {
		m.refuseBemoan(cl, s.ID, "off", bemoanTextOff)
		return
	}
	if s.picking != 0 || s.eating || s.melting {
		m.refuseBemoan(cl, s.ID, "busy", bemoanTextBusy)
		return
	}
	// config.verb_radius (main.js 2970-2979), as a pickup; the owner at home reaches anywhere there.
	ox := dropOrigin(s.Street, msg.Ox)
	px, py := cl.Pos()
	if dropHomeOwner(s.Street) != cl.ID() && math.Hypot(s.X-(px-ox), s.Y-py) > dropReach {
		name := s.C
		if c, ok := m.table.Items[s.C]; ok && c.Name != "" {
			name = c.Name
		}
		m.refuseBemoan(cl, s.ID, "far", fmt.Sprintf(bemoanTextFar, name))
		return
	}
	m.consume(s, cl, "bemoaned")
}

// consume takes the whole stack off the site's ground, one bite at a time from the count held here
// (LedgerDrop::biteOf), and tells the street; a bemoan (cl) also answers the bemoaner with how many
// went, which is what their iMG is for. Nothing went: refused, and the stack stays.
func (m *drops) consume(s *groundStack, cl *Client, why string) {
	s.melting = true
	from := s.N
	var by int64
	var name string
	if cl != nil {
		by, name = cl.ID(), cl.Name()
	}
	site := m.site
	m.spawn(func() {
		left, gone := from, false
		var last dropAnswer
		for left > 0 {
			a := site.dropEat(s.ID, left)
			last = a
			if a.Status != "settled" {
				gone = a.Why == "gone" && left == from
				break
			}
			next := left - 1
			if a.N != nil {
				next = max(0, *a.N)
			}
			if next >= left {
				break
			}
			left = next
		}
		m.h.After(0, func() {
			s.melting = false
			went := from - left
			here := m.stacks[s.ID] == s
			if went == 0 {
				if gone && here {
					// The site has no such stack on the ground: nobody can have it from here either.
					m.remove(s)
					m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_gone", "id": s.ID, "by": nil, "why": "picked"}, 0)
				} else if cl == nil && here {
					m.meltIn(s, snoConeMeltAgain)
				}
				if cl != nil {
					text := bemoanTextOff
					if gone {
						text = pickTextGone
					}
					log.Printf("drops: %s's %s of %s refused: %q %s", name, why, s.ID, last.Status, last.Why)
					if c := m.h.ClientLocked(by); c != nil {
						m.refuseBemoan(c, s.ID, map[bool]string{true: "gone", false: "off"}[gone], text)
					}
				}
				return
			}
			log.Printf("drops: %d %s on %s %s (%s)", went, s.C, s.Street, why, s.ID)
			if cl != nil {
				if c := m.h.ClientLocked(by); c != nil {
					m.h.SendLocked(c, map[string]any{"t": "ground_bemoaned", "op": fmt.Sprintf("%s-b%d", s.ID, from), "id": s.ID, "status": "settled", "c": s.C, "n": went})
				}
			}
			if !here {
				return
			}
			s.N = left
			if left > 0 {
				// The site stopped part way: what is left stays for everyone, and melts on its own time.
				m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_left", "street": s.Street, "id": s.ID, "n": left, "by": nil}, 0)
				if cl == nil {
					m.meltIn(s, snoConeMeltAgain)
				}
				return
			}
			m.remove(s)
			var who any
			if cl != nil {
				who = map[string]any{"id": by, "name": name}
			}
			m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_gone", "id": s.ID, "by": who, "why": why}, 0)
		})
	})
}
