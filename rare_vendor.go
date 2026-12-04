package main

// The Extremely Rare Items Vendor out in the world (#949, Austin 2026-12-04, ours).
//
// Glitch's staff set these vendors down on streets by hand for a limited sale (the Glitchlog,
// 2012-09-24: "Having unloaded their wares, the Extremely Rare Item Vendors have decamped to
// hidey spots"); GSJS spawns npc_rare_item_vendor nowhere (only the Smuggle the Smuggler quests'
// end_npcs). A player's photo shows him on Haqiq Cedony. Here he stands at that one spot of
// Haqiq Cedony during the game's night and is gone by day, for every player alike: the game's
// night (js/game-day.js daylightState) is before 5:00 or from 21:00 Dametime, and this server's
// clock decides it. The game draws him and sells store 25 (js/rare-vendor.js); this module only
// says whether he is there.
//
// Protocol:
//   server -> client  {"t":"rare_vendor","street":"GDO…","here":true,"until":<unix ms>,"now":<unix ms>}
//                     on joining his street, to everyone on it when night begins or ends, and as
//                     the answer to a sync. `until` is when `here` next flips.
//   client -> server  {"t":"rare_vendor_sync"} asks again (the page's feature on arrival).

import (
	"encoding/json"
	"time"
)

const (
	rareVendorStreet = "GDORIA62TLQ2HOH" // Haqiq Cedony, Folivoria
	gameHourMs       = gameDayMs / 24
	// js/game-day.js daylightState: phase 'night' while the hour is under 5 or from 21.
	rareVendorNightEnd   = 5 * gameHourMs
	rareVendorNightStart = 21 * gameHourMs
)

// rareVendorAt says whether the vendor stands on his street at t, and when that next changes.
func rareVendorAt(t time.Time) (here bool, until time.Time) {
	ms := t.UnixMilli() - gameEpochMs
	day := floorDiv(ms, gameDayMs)
	start := gameEpochMs + day*gameDayMs
	switch into := ms - day*gameDayMs; {
	case into < rareVendorNightEnd:
		return true, time.UnixMilli(start + rareVendorNightEnd)
	case into < rareVendorNightStart:
		return false, time.UnixMilli(start + rareVendorNightStart)
	default:
		return true, time.UnixMilli(start + gameDayMs + rareVendorNightEnd)
	}
}

type rareVendor struct {
	h     *Hub
	armed bool // a flip timer is waiting
}

func init() { modules = append(modules, newRareVendor) }

func newRareVendor(h *Hub) Module { return &rareVendor{h: h} }

func (m *rareVendor) Register(r *Registry) {
	r.OnJoin(func(cl *Client) {
		if cl.Street() == rareVendorStreet {
			m.tell(cl)
		}
	})
	r.Handle("rare_vendor_sync", func(cl *Client, _ json.RawMessage) {
		if cl.Street() == rareVendorStreet {
			m.tell(cl)
		}
	})
}

func (m *rareVendor) frame(now time.Time) map[string]any {
	here, until := rareVendorAt(now)
	return map[string]any{"t": "rare_vendor", "street": rareVendorStreet, "here": here, "until": until.UnixMilli(), "now": now.UnixMilli()}
}

func (m *rareVendor) tell(cl *Client) {
	now := m.h.Now()
	m.h.SendLocked(cl, m.frame(now))
	m.arm(now)
}

// arm waits for the next dusk or dawn while someone is on his street, then tells them all.
func (m *rareVendor) arm(now time.Time) {
	if m.armed {
		return
	}
	m.armed = true
	_, until := rareVendorAt(now)
	m.h.After(until.Sub(now), func() {
		m.armed = false
		if len(m.h.StreetLocked(rareVendorStreet)) == 0 {
			return
		}
		// A timer can fire a moment early: judge from the boundary itself.
		at := m.h.Now()
		if at.Before(until) {
			at = until
		}
		m.h.BroadcastStreetLocked(rareVendorStreet, m.frame(at), 0)
		m.arm(at)
	})
}
