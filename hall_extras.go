package main

// Group halls stage 3 (lane hallident, Austin 2026-12-08): a group's bank, the hall's hopper and the
// group's crest. The site keeps all three and settles every move in its own database (src/HallExtras.php:
// a deposit or a withdrawal is one transaction with the group's row locked, so two officers racing for
// one balance see each other); the realtime server only tells the group's members online at once:
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=hall_extra {"group":12,"kind":"bank|pool|crest","text":"Ada put 120 currants in the group's bank."}
//	        200 {"status":"ok"} | 400 {"status":"bad"} | 404 while stage 3 is off
//
//	server -> the group's members:
//	  {"t":"channel_note","channel":"group:12","text":…,"at":…} to everyone with its chat open (and kept in its history)
//	  {"t":"hall_extra","group":12,"kind":"bank"}                to every game socket whose signed list holds the group,
//	        so an open bank, hopper or crest is read again
//
// On by default since v0.100.0 (Austin 2026-12-08: the Group Halls land in this release):
// GRODDLE_HALL_EXTRAS=0 in the service's environment is its kill switch; the hello frame carries
// "hallExtras" so the game shows stage 3 only while it is on. The site keeps its own switch
// (GRODDLE_HALL_EXTRAS defined false in wp-config turns it off there).

import (
	"encoding/json"
	"net/http"
	"sort"
)

var hallExtras = hallSwitch("GRODDLE_HALL_EXTRAS")

func init() { serviceHandlers["hall_extra"] = hallExtraService }

type hallExtraCall struct {
	Group int64  `json:"group"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
}

func hallExtraService(h *Hub, body []byte) (int, any) {
	if !hallExtras || !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	var c hallExtraCall
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 || (c.Kind != "bank" && c.Kind != "pool" && c.Kind != "crest") {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	ch, _ := h.provided["channels.self"].(*channels)
	if ch == nil {
		return http.StatusServiceUnavailable, map[string]string{"status": "bad"}
	}
	if text := hallNoteText(c.Text); text != "" {
		ch.groupNote(c.Group, text)
	}
	ids := make([]int64, 0, len(ch.watch))
	for id, w := range ch.watch {
		if w.groups[c.Group] {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		ch.send(id, map[string]any{"t": "hall_extra", "group": c.Group, "kind": c.Kind})
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}
