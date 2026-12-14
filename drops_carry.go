package main

// What lay on the house stays on it when the house changes (lane roofkeep, R50).
//
// In the original a house was a piece of furniture and a style change a furniture upgrade: GameServerJS
// items/include/furniture.js applyUpgrade 15-80 took every item whose closest line below was one of the old
// style's plats and set it on the new style's top line at the same x. The game now does that with the stacks
// its save holds (js/house-carry.js: on the home street, indoors on the one-floor house's roof and attic, and
// a new floor takes the old top floor's roof and attic stacks up to its own attic). The shared stacks (G1190)
// are this server's and the site's: the owner's game, standing where they lie, works out where each goes
// (only it knows the house's lines) and sends the moves, and the site moves them all in one transaction:
//
//	{"t":"ground_carry","moves":[{"id":"drop-…","x":900,"y":-66,"to"?:"HOUSE_7_1"}],"ox":750}
//	{"t":"ground_carried","op":"carry-…","status":"settled"|"refused","why":"…","text":"…","n":2}
//	then ground_state to each place whose stacks moved
//
// Only the owner, on their home street or a floor of their house, moving stacks lying there; x and y as
// the game draws them (x from the house's x on the home street and the house's ground floor, "ox", as every
// drop; an upper floor's from its own 0). "to" is another floor of the same house (a floor built over this
// one), only from a floor of the house. The site moves each stack still on the ground there, once per op
// (LedgerDrop::carryStacks, POST groddle/v1/ledger/drop/carry), and answers where each one lies now; this
// server then moves its own copies. A lost answer is asked again with the same op until it comes; while it
// waits nothing is dropped or moved on those places (busy), and it waits for the drops and moves already on
// their way to land, as a shift does (drops_shift.go). A game from before sends none: its shared stacks lie
// where they were, drawn settled onto the house as it stands.

import (
	"encoding/json"
	"log"
	"math"
	"regexp"
)

const (
	ledgerRouteDropCarry = "/groddle/v1/ledger/drop/carry"

	carryMax = 60 // ours: a house's roof never holds more stacks than a street (dropStreetMax)
)

var carryOpRe = regexp.MustCompile(`^carry-[0-9a-f]{16}$`)

// carryCall is one carry as the site is asked it.
type carryCall struct {
	Op     string      `json:"op"`
	ID     int64       `json:"id"`
	Street string      `json:"street"`
	Moves  []carryMove `json:"moves"`
}

// carryMove is one stack and where it goes (the site's street names).
type carryMove struct {
	Drop   string `json:"drop"`
	Street string `json:"street"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
}

// carriedRow is a stack the site carried and where it lies now.
type carriedRow struct {
	ID     string `json:"id"`
	Street string `json:"street"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
}

func (l *httpLedger) dropCarry(c carryCall) dropAnswer {
	body, _ := json.Marshal(c)
	return l.dropAsk(ledgerRouteDropCarry, body)
}

func (m *drops) refuseCarry(cl *Client, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "ground_carried", "status": "refused", "why": why, "text": text, "n": 0})
}

// carryTo is where a stack on `street` may be carried for `owner`: the same place, or (from a floor of their
// house) another floor of it; "" for anywhere else.
func carryTo(street, to string, owner int64) string {
	if to == "" || to == street {
		return street
	}
	if o, _ := houseFloorOwner(street); o != owner {
		return ""
	}
	if o, _ := houseFloorOwner(to); o != owner {
		return ""
	}
	return to
}

// carryFrame is the owner's house change: the shared stacks on the old house go where their game says.
func (m *drops) carryFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		Moves []struct {
			ID string   `json:"id"`
			X  *float64 `json:"x"`
			Y  *float64 `json:"y"`
			To string   `json:"to"`
		} `json:"moves"`
		Ox *float64 `json:"ox"`
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Moves) == 0 || len(msg.Moves) > carryMax {
		m.refuseCarry(cl, "bad", pickTextOff)
		return
	}
	street := cl.Street()
	owner, _ := homeOwner(street)
	if owner == 0 || owner != cl.ID() {
		m.refuseCarry(cl, "place", moveTextPlace)
		return
	}
	if m.site == nil || !m.loaded {
		m.refuseCarry(cl, "off", pickTextOff)
		return
	}
	call := carryCall{ID: cl.ID(), Street: dropSiteStreet(street)}
	streets := []string{street}
	seen := map[string]bool{}
	for _, mv := range msg.Moves {
		s := m.stacks[mv.ID]
		to := carryTo(street, mv.To, owner)
		if !dropOpRe.MatchString(mv.ID) || seen[mv.ID] || mv.X == nil || mv.Y == nil || math.IsNaN(*mv.X) || math.IsNaN(*mv.Y) || math.Abs(*mv.X) > 1e6 || math.Abs(*mv.Y) > 1e6 || to == "" {
			m.refuseCarry(cl, "bad", pickTextOff)
			return
		}
		if s == nil || s.Street != street {
			m.refuseCarry(cl, "gone", pickTextGone)
			return
		}
		if s.picking != 0 || s.eating || s.melting {
			m.refuseCarry(cl, "busy", pickTextBusy)
			return
		}
		seen[mv.ID] = true
		x := math.Round(*mv.X - dropOrigin(to, msg.Ox))
		call.Moves = append(call.Moves, carryMove{Drop: s.ID, Street: dropSiteStreet(to), X: int(x), Y: int(math.Round(*mv.Y))})
		if to != street && !seen[to] {
			seen[to] = true
			streets = append(streets, to)
		}
	}
	for _, s := range streets {
		if m.shifting[s] != "" {
			m.refuseCarry(cl, "busy", dropTextBusy)
			return
		}
	}
	call.Op = "carry-" + m.newID()
	if m.shifting == nil {
		m.shifting = map[string]string{}
	}
	for _, s := range streets {
		m.shifting[s] = call.Op
	}
	m.carryWhenStill(call, streets, 0)
}

// carryWhenStill asks the site once no drop or move is on its way to those places (as shiftWhenStill).
func (m *drops) carryWhenStill(call carryCall, streets []string, waited int) {
	if waited < shiftWaits {
		for _, s := range streets {
			if m.placing[s] > 0 {
				m.h.After(shiftWait, func() { m.carryWhenStill(call, streets, waited+1) })
				return
			}
		}
	}
	m.askCarry(call, streets, 0)
}

// askCarry sends the carry to the site; with no answer it asks again, the same op, until it answers.
func (m *drops) askCarry(call carryCall, streets []string, tries int) {
	site := m.site
	m.spawn(func() {
		a := site.dropCarry(call)
		m.h.After(0, func() {
			if a.Status == "" && tries < shiftRetries {
				log.Printf("drops: carry %s for %d: no answer, again in %s", call.Op, call.ID, dropLoadRetry)
				m.h.After(dropLoadRetry, func() { m.askCarry(call, streets, tries+1) })
				return
			}
			for _, s := range streets {
				if m.shifting[s] == call.Op {
					delete(m.shifting, s)
				}
			}
			if a.Status == "" {
				a.Status, a.Why, a.Text = "refused", "off", pickTextOff
			}
			out := map[string]any{"t": "ground_carried", "op": call.Op, "status": a.Status, "why": a.Why, "text": a.Text, "n": 0}
			if a.Status != "settled" {
				log.Printf("drops: carry %s for %d refused: %s", call.Op, call.ID, a.Why)
				if c := m.h.ClientLocked(call.ID); c != nil {
					m.h.SendLocked(c, out)
				}
				return
			}
			on := map[string]bool{}
			for _, s := range streets {
				on[s] = true
			}
			moved := map[string]bool{}
			for _, row := range a.Carried {
				s := m.stacks[row.ID]
				to := dropStreetFromSite(row.Street)
				if s == nil || !on[s.Street] || !on[to] {
					continue
				}
				moved[s.Street] = true
				if to != s.Street {
					m.remove(s)
					s.Street = to
					m.stacks[s.ID] = s
					if m.byStreet[to] == nil {
						m.byStreet[to] = map[string]*groundStack{}
					}
					m.byStreet[to][s.ID] = s
				}
				s.X, s.Y = float64(row.X), float64(row.Y)
				moved[to] = true
			}
			out["n"] = len(a.Carried)
			if c := m.h.ClientLocked(call.ID); c != nil {
				m.h.SendLocked(c, out)
			}
			log.Printf("drops: %d's house changed: %d stacks carried (%s)", call.ID, len(a.Carried), call.Op)
			for _, s := range streets {
				if moved[s] {
					m.h.BroadcastStreetLocked(s, m.stateMsg(s), 0)
				}
			}
		})
	})
}
