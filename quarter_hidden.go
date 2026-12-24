package main

// A home whose owner hides their name (Austin 2026-12-01, and 2026-12-24: the game is not told which player
// it is either). Everyone on a block is told who holds each lot (quarter.go lotsMsg); a hidden lot's row
// carries a stand-in number made of the street and the lot alone, the same one the site's own answer carries
// (groddle-afternoon-site src/Quarter.php standIn), and `hidden`. The site's groddle/v1/homes/{stand-in}
// finds the owner from the lot, so a visit works without the game being told first.
//
// The site calls quarter_look {"street","lot","owner","name"} when an owner shows or hides their name
// (name "" hidden), so the table here follows at once instead of at the next claim.

import (
	"encoding/json"
	"hash/crc32"
	"net/http"
)

// quarterStandInBase is far above any player's number (src/Quarter.php STAND_IN).
const quarterStandInBase int64 = 100_000_000_000_000

func init() { serviceHandlers["quarter_look"] = quarterLookService }

// quarterStandIn is the number a hidden lot is told by: the street and the lot, nothing of the owner.
func quarterStandIn(street string, lot int) int64 {
	return quarterStandInBase + int64(crc32.ChecksumIEEE([]byte(street)))*10000 + int64(lot)
}

// told is a lot's owner as its block hears of them. A hidden name comes from the site as "", kept as unnamedPlayer.
func (h *quarterHold) told(street string, lot int) map[string]any {
	if h.name == unnamedPlayer {
		return map[string]any{"id": quarterStandIn(street, lot), "name": h.name, "hidden": true}
	}
	return map[string]any{"id": h.owner, "name": h.name}
}

// look takes an owner's choice for one lot (Register provides it as quarter.look) and tells the block when it changed.
func (m *quarter) look(street string, lot int, owner int64, name string) {
	h := m.lots[street][lot]
	if h == nil || h.owner != owner {
		return
	}
	if name == "" {
		name = unnamedPlayer
	}
	if h.name == name {
		return
	}
	h.name = name
	m.h.BroadcastStreetLocked(street, m.lotsMsg(street), 0)
}

func quarterLookService(h *Hub, body []byte) (int, any) {
	var c struct {
		Street string `json:"street"`
		Lot    int    `json:"lot"`
		Owner  int64  `json:"owner"`
		Name   string `json:"name"`
	}
	if json.Unmarshal(body, &c) != nil || c.Street == "" || c.Lot <= 0 || c.Owner <= 0 {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if look, ok := h.ProvidedLocked("quarter.look").(func(string, int, int64, string)); ok {
		look(c.Street, c.Lot, c.Owner, c.Name)
	}
	return http.StatusOK, statusOf("ok")
}
