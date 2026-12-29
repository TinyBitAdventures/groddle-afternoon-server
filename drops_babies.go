package main

// #1986: Baby critters (piglet, chick, caterpillar) lying on the shared ground can be fed directly
// (items/piglet.js 151-272, items/chick.js 131-258, items/caterpillar.js 82-208: ok_states includes
// in_location). The server tracks each shared baby stack's fed count in s.fed and, when the final
// feed grows it into an adult, atomically consumes the stack off the site's ground
// (LedgerDrop::biteOf) so two players cannot double-grow one baby.
//
// Client to server:
//
//	{"t":"ground_feed_baby","id":"drop-...","food":"cabbage","ox"?:640}
//
// Server to client:
//
//	{"t":"ground_baby_fed","op"?:...,"id":"drop-...","status":"settled"|"refused","why":"...","text":"...","c":"piglet","fed":1,"need":3,"grew":false,"food":"cabbage","x":100,"y":620}

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
)

var babyFeedsNeed = map[string]int{
	"piglet":      3,
	"chick":       10,
	"caterpillar": 1,
}

var babyPigletFoods = map[string]bool{
	"broccoli":            true,
	"cabbage":             true,
	"carrot":              true,
	"corn":                true,
	"cucumber":            true,
	"onion":               true,
	"parsnip":             true,
	"potato":              true,
	"pumpkin":             true,
	"rice":                true,
	"spinach":             true,
	"tomato":              true,
	"zucchini":            true,
	"gandlevery":          true,
	"hairball_flower":     true,
	"purple_flower":       true,
	"rookswort":           true,
	"rubeweed":            true,
	"silvertongue":        true,
	"yellow_crumb_flower": true,
}

var babyCaterpillarFoods = map[string]bool{
	"plain_bubble": true,
	"tiny_bubble":  true,
	"blue_bubble":  true,
	"hard_bubble":  true,
}

func babyCanEat(baby, food string) bool {
	switch baby {
	case "chick":
		return food == "grain"
	case "piglet":
		return babyPigletFoods[food]
	case "caterpillar":
		return babyCaterpillarFoods[food]
	default:
		return false
	}
}

const (
	babyFeedTextOnly    = "That is not a baby critter you can feed."
	babyFeedTextNotFood = "That baby critter doesn't want to eat that."
	babyFeedTextFar     = "Oops. The %s got too far away for you to feed. Get closer and then try again."
	babyFeedTextBusy    = "Someone is already tending that baby critter."
	babyFeedTextOff     = "You can't feed that right now."
)

func (m *drops) refuseFeedBaby(cl *Client, id, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "ground_baby_fed", "id": id, "status": "refused", "why": why, "text": text})
}

func (m *drops) feedBabyFrame(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID   string   `json:"id"`
		Food string   `json:"food"`
		Ox   *float64 `json:"ox"`
	}
	if json.Unmarshal(frame, &msg) != nil || !dropOpRe.MatchString(msg.ID) || msg.Food == "" {
		if m.allow(cl) {
			m.refuseFeedBaby(cl, msg.ID, "bad", pickTextGone)
		}
		return
	}
	if !m.allow(cl) {
		m.refuseFeedBaby(cl, msg.ID, "slow", "Slow down a little.")
		return
	}
	s := m.stacks[msg.ID]
	if s == nil || s.Street != cl.Street() {
		m.refuseFeedBaby(cl, msg.ID, "gone", pickTextGone)
		return
	}
	if ownerOnlyStack(s.Street, s.X, s.Y) && cl.ID() != dropHomeOwner(s.Street) {
		m.refuseFeedBaby(cl, s.ID, "locked", pickTextLocked)
		return
	}
	if m.rareOf(s) && s.By != cl.ID() {
		m.refuseFeedBaby(cl, s.ID, "rare", pickTextRare)
		return
	}
	need, ok := babyFeedsNeed[s.C]
	if !ok || s.N != 1 {
		m.refuseFeedBaby(cl, s.ID, "type", babyFeedTextOnly)
		return
	}
	if !babyCanEat(s.C, msg.Food) {
		m.refuseFeedBaby(cl, s.ID, "not_food", babyFeedTextNotFood)
		return
	}
	if s.picking != 0 || s.eating || s.melting {
		m.refuseFeedBaby(cl, s.ID, "busy", babyFeedTextBusy)
		return
	}
	ox := dropOrigin(s.Street, msg.Ox)
	px, py := cl.Pos()
	if dropHomeOwner(s.Street) != cl.ID() && math.Hypot(s.X-(px-ox), s.Y-py) > dropReach {
		name := s.C
		if c, ok := m.table.Items[s.C]; ok && c.Name != "" {
			name = c.Name
		}
		m.refuseFeedBaby(cl, s.ID, "far", fmt.Sprintf(babyFeedTextFar, name))
		return
	}
	finish := func(use map[string]any, code, message string) {
		s.eating = false
		if code != "" {
			if c := m.h.ClientLocked(cl.ID()); c != nil {
				m.refuseFeedBaby(c, s.ID, code, message)
			}
			return
		}
		if m.stacks[s.ID] != s {
			if use != nil && m.uses != nil {
				m.uses.giveBack(use, cl.ID())
			}
			if c := m.h.ClientLocked(cl.ID()); c != nil {
				m.refuseFeedBaby(c, s.ID, "gone", pickTextGone)
			}
			return
		}
		next := s.fed + 1
		if next < need {
			s.fed = next
			m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_added", "stack": s.view()}, 0)
			if c := m.h.ClientLocked(cl.ID()); c != nil {
				out := map[string]any{
					"t": "ground_baby_fed", "id": s.ID, "status": "settled",
					"c": s.C, "fed": next, "need": need, "grew": false, "food": msg.Food,
					"x": s.X + ox, "y": s.Y,
				}
				if use != nil {
					out["use"] = use
				}
				m.h.SendLocked(c, out)
			}
			return
		}
		if m.site == nil {
			if use != nil && m.uses != nil {
				m.uses.giveBack(use, cl.ID())
			}
			if c := m.h.ClientLocked(cl.ID()); c != nil {
				m.refuseFeedBaby(c, s.ID, "off", babyFeedTextOff)
			}
			return
		}
		m.growBaby(s, cl, msg.Food, next, need, ox, use)
	}
	if m.uses != nil {
		s.eating = true
		m.uses.ask(cl, msg.Food, 1, finish)
		return
	}
	finish(nil, "", "")
}

func (m *drops) growBaby(s *groundStack, cl *Client, food string, fed, need int, ox float64, use map[string]any) {
	s.melting = true
	by, name := cl.ID(), cl.Name()
	site := m.site
	m.spawn(func() {
		a := site.dropEat(s.ID, 1)
		m.h.After(0, func() {
			s.melting = false
			here := m.stacks[s.ID] == s
			if a.Status != "settled" {
				if use != nil && m.uses != nil {
					m.uses.giveBack(use, by)
				}
				gone := a.Why == "gone"
				if gone && here {
					m.remove(s)
					m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_gone", "id": s.ID, "by": nil, "why": "picked"}, 0)
				}
				if c := m.h.ClientLocked(by); c != nil {
					text := babyFeedTextOff
					why := "off"
					if gone {
						text = pickTextGone
						why = "gone"
					}
					m.refuseFeedBaby(c, s.ID, why, text)
				}
				return
			}
			log.Printf("drops: %s grew %s on %s (%s)", name, s.C, s.Street, s.ID)
			if c := m.h.ClientLocked(by); c != nil {
				out := map[string]any{
					"t": "ground_baby_fed", "op": fmt.Sprintf("%s-g1", s.ID), "id": s.ID, "status": "settled",
					"c": s.C, "fed": fed, "need": need, "grew": true, "food": food,
					"x": s.X + ox, "y": s.Y,
				}
				if use != nil {
					out["use"] = use
				}
				m.h.SendLocked(c, out)
			}
			if here {
				m.remove(s)
				m.h.BroadcastStreetLocked(s.Street, map[string]any{
					"t": "ground_gone", "id": s.ID, "by": map[string]any{"id": by, "name": name}, "why": "grew",
				}, 0)
			}
		})
	})
}
