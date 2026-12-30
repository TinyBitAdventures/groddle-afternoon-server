package main

// The colour a player picked for their name in chat (I1309, Austin 2026-12-30: one of the six the chat
// already uses, or none, which is the game's own choice by player id). The site keeps the pick and is
// asked for all of them when a game or a chat page opens (groddle-afternoon-site src/NameColour.php);
// this only tells everybody already online, so the names change at once:
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=name_colour {"player":7,"c":3}      200 {"status":"ok"} | 400 {"status":"bad"}
//	  c is 0 to 5; null goes back to the game's own choice
//
//	server -> every game and web socket:
//	  {"t":"name_colour","id":7,"c":3}   c null: the game's own choice again
//
// Nothing is kept here.

import (
	"encoding/json"
	"net/http"
)

// nameColours is how many colours there are (the game's js/name-colours.js NAME_PALETTE).
const nameColours = 6

func init() { serviceHandlers["name_colour"] = nameColourService }

func nameColourService(h *Hub, body []byte) (int, any) {
	var c struct {
		Player int64           `json:"player"`
		C      json.RawMessage `json:"c"`
	}
	bad := map[string]string{"status": "bad"}
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 || len(c.C) == 0 {
		return http.StatusBadRequest, bad
	}
	var slot *int
	if json.Unmarshal(c.C, &slot) != nil || (slot != nil && (*slot < 0 || *slot >= nameColours)) {
		return http.StatusBadRequest, bad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	msg := map[string]any{"t": "name_colour", "id": c.Player, "c": slot}
	h.tellAllLocked(msg)
	for _, set := range h.webs {
		for cl := range set {
			h.queueLocked(cl, msg)
		}
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}
