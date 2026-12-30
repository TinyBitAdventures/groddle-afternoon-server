package main

// A few words of status beside a name (I1346, Austin 2026-12-30): "cooking", "looking for help with the
// tower". The site keeps them, filters them and says when they end (groddle-afternoon-site
// src/StatusWords.php), and is asked for all of them when a game or a chat page opens; this only tells
// everybody already online:
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=status_words {"player":7,"text":"cooking","until":1730000000000}   200 {"status":"ok"} | 400 {"status":"bad"}
//	  text "" takes them away; until is Unix ms
//
//	server -> every game and web socket:
//	  {"t":"status_words","id":7,"text":"cooking","until":1730000000000}
//
// A player who appears offline is told alone: words that change would give them away. Nothing is kept here.

import (
	"encoding/json"
	"net/http"
	"unicode/utf8"
)

// statusWordsMax is the longest status, in characters (StatusWords::MAX).
const statusWordsMax = 60

func init() { serviceHandlers["status_words"] = statusWordsService }

func statusWordsService(h *Hub, body []byte) (int, any) {
	var c struct {
		Player int64  `json:"player"`
		Text   string `json:"text"`
		Until  int64  `json:"until"`
	}
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 || utf8.RuneCountInString(c.Text) > statusWordsMax || (c.Text != "" && c.Until <= 0) {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	msg := map[string]any{"t": "status_words", "id": c.Player, "text": c.Text, "until": c.Until}
	if h.OffLocked(c.Player) {
		h.toPlayerLocked(c.Player, msg, nil)
	} else {
		h.tellAllLocked(msg)
		for _, set := range h.webs {
			for cl := range set {
				h.queueLocked(cl, msg)
			}
		}
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}
