package main

// Two players swap homes (I1328, Austin 2026-12-30; ours, a Testers' Lab try-out). The site keeps the offers and makes
// the swap in one step (groddle-afternoon-site src/HomeSwap.php); this server only hears of it:
//
//	home_swap {"players":[7,8],"what":"offer"|"decline"|"withdraw"|"settled","lots":[the whole table],"freed":[{"id":7,"kind":"apartment","room":0,"last":true}]}
//
// Each of those players who is online is told {"t":"home_swap","what"}: their game reads its offers again from the site,
// which is where the outcome is kept, so a page that misses it reads the same when it next asks. After a swap the lots
// change hands here too: every block they are on hears its owners, and everyone else in a home that was boxed up walks
// out, as when it is sold (roomFreed). Homes swapped with everything left in place free no room.

import (
	"encoding/json"
	"net/http"
	"slices"
)

func init() { serviceHandlers["home_swap"] = homeSwapService }

type homeSwapFreed struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Room int    `json:"room"`
}

var homeSwapWhat = []string{"offer", "decline", "withdraw", "settled"}

func homeSwapService(h *Hub, body []byte) (int, any) {
	var c struct {
		Players []int64         `json:"players"`
		What    string          `json:"what"`
		Lots    []quarterRow    `json:"lots"`
		Freed   []homeSwapFreed `json:"freed"`
	}
	if json.Unmarshal(body, &c) != nil || len(c.Players) == 0 || len(c.Players) > 2 || len(c.Freed) > 2 || !slices.Contains(homeSwapWhat, c.What) {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if swapped, ok := h.ProvidedLocked("quarter.swapped").(func([]quarterRow, []homeSwapFreed)); ok && c.What == "settled" && c.Lots != nil {
		swapped(c.Lots, c.Freed)
	}
	for _, id := range c.Players {
		if cl := h.ClientLocked(id); cl != nil {
			h.SendLocked(cl, map[string]any{"t": "home_swap", "what": c.What})
		}
	}
	return http.StatusOK, statusOf("ok")
}

// swapped takes the site's table after a swap (Register provides it as quarter.swapped).
func (m *quarter) swapped(rows []quarterRow, freed []homeSwapFreed) {
	if !m.loaded {
		return // the table is on its way with the swap in it
	}
	changed := m.setTable(rows, true)
	for _, f := range freed {
		if !slices.Contains(quarterKinds, f.Kind) || (f.Kind == quarterKindLot && f.Room == 0) {
			continue
		}
		m.roomFreed(f.ID, quarterCall{Kind: f.Kind, room: f.Room}, true)
	}
	m.tellChanged(changed)
}

// tellChanged tells every block whose owners changed, and the treehouse blocks their listing.
func (m *quarter) tellChanged(changed []string) {
	trees := false
	for _, street := range changed {
		m.h.BroadcastStreetLocked(street, m.lotsMsg(street), 0)
		trees = trees || m.kindOf(street) == quarterKindTreehouse
	}
	if len(changed) > 0 {
		m.ownersChanged()
	}
	if trees {
		m.broadcastListing()
	}
}
