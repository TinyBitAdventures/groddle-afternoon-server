package main

// #964 (Austin 2026-12-04, "wear the tool it uses, as Glitch"): the owner's Crafty Bot used a tool lying
// on their shared floor (their house, a Tower floor or their home street: since G1190, G1313 and G627 the
// owner's drops there lie on the shared ground), and the tool it held wears, as in Glitch
// (npc_crafty_bot.js wearTool 3143-3186: points_remaining goes down by the wear; at 0 the tool is marked
// broken and stays where it lies, never deleted). The bot runs in its owner's game, so the owner's game
// asks:
//
//	{"t":"ground_wear","id":"drop-…","wear":21}
//	{"t":"ground_worn","id":"drop-…","status":"settled"|"refused","why":"…","r":79}
//	and the street hears the stack's new wear as ground_added (the same stack, its new "r").
//
// Only the owner of the place, only on their own floor (the street they stand in), only a tool (a class
// with a points capacity), and wear only goes down, stopping at 0. The site keeps the points
// (LedgerDrop::wear), so a pickup or a restart has them.

import (
	"encoding/json"
	"log"
)

const ledgerRouteDropWear = "/groddle/v1/ledger/drop/wear"

// dropWearCall is a wear as the site is asked it (LedgerDrop::wear): the points go from From to R.
type dropWearCall struct {
	Op   string `json:"op"`
	ID   int64  `json:"id"`
	From int    `json:"from"`
	R    int    `json:"r"`
}

func (l *httpLedger) dropWear(c dropWearCall) dropAnswer {
	body, _ := json.Marshal(c)
	return l.dropAsk(ledgerRouteDropWear, body)
}

func (m *drops) refuseWear(cl *Client, id, why string) {
	m.h.SendLocked(cl, map[string]any{"t": "ground_worn", "id": id, "status": "refused", "why": why})
}

// wearFrame wears a tool on the owner's shared floor by the owner's Crafty Bot.
func (m *drops) wearFrame(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	var msg struct {
		ID   string `json:"id"`
		Wear int    `json:"wear"`
	}
	if json.Unmarshal(frame, &msg) != nil || !dropOpRe.MatchString(msg.ID) || msg.Wear < 1 {
		m.refuseWear(cl, msg.ID, "bad")
		return
	}
	s := m.stacks[msg.ID]
	if s == nil || s.Street != cl.Street() {
		m.refuseWear(cl, msg.ID, "gone")
		return
	}
	if owner := dropHomeOwner(s.Street); owner <= 0 || owner != cl.ID() {
		m.refuseWear(cl, s.ID, "place")
		return
	}
	cls := m.table.Items[s.C]
	if cls.Pts <= 0 {
		m.refuseWear(cl, s.ID, "tool")
		return
	}
	if m.site == nil {
		m.refuseWear(cl, s.ID, "off")
		return
	}
	if s.picking != 0 || s.eating || s.melting {
		m.refuseWear(cl, s.ID, "busy")
		return
	}
	from := cls.Pts
	if s.R != nil {
		from = min(*s.R, cls.Pts)
	}
	if from <= 0 {
		// Already broken: nothing more to wear (wearTool sets 0 and stops).
		m.h.SendLocked(cl, map[string]any{"t": "ground_worn", "id": s.ID, "status": "settled", "why": "", "r": 0})
		return
	}
	r := max(0, from-msg.Wear)
	by := cl.ID()
	s.picking = by // nobody takes it while the site records the wear
	site := m.site
	m.spawn(func() {
		a := site.dropWear(dropWearCall{Op: s.ID, ID: by, From: from, R: r})
		m.h.After(0, func() {
			if s.picking == by {
				s.picking = 0
			}
			if a.Status != "settled" {
				if a.Status == "" {
					a.Why = "off"
				}
				// The site's points moved since (a restart, another wear): the street takes the site's.
				if a.Why == "stale" && a.R != nil && *a.R >= 0 && m.stacks[s.ID] == s {
					v := *a.R
					s.R = &v
					m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_added", "stack": s.view()}, 0)
				}
				if c := m.h.ClientLocked(by); c != nil {
					m.refuseWear(c, s.ID, a.Why)
				}
				return
			}
			if c := m.h.ClientLocked(by); c != nil {
				m.h.SendLocked(c, map[string]any{"t": "ground_worn", "id": s.ID, "status": "settled", "why": "", "r": r})
			}
			if m.stacks[s.ID] != s {
				return
			}
			s.R = &r
			log.Printf("drops: %d's Crafty Bot wore %s (%s) to %d on %s", by, s.ID, s.C, r, s.Street)
			m.h.BroadcastStreetLocked(s.Street, map[string]any{"t": "ground_added", "stack": s.view()}, 0)
		})
	})
}
