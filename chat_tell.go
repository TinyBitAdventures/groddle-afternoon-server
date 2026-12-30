package main

// What the site has to tell everybody who has a chat open (I1345, Austin 2026-12-30): the pins and the polls of
// a channel or a group's chat changed. The site keeps them and decides who may change them (groddle-afternoon-site
// src/ChatExtras.php); nothing is kept here, and a page or a game that opens the chat asks the site.
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=chat_tell {"rooms":["group:5"],"t":"chat_poll","by":7,"body":{…}}   200 {"status":"ok"} | 400 {"status":"bad"}
//	  rooms: the rooms of one chat (Live Help is help and newbie); by: whose it is (0: nobody's), so nobody
//	  hears of a poll by a player they block
//
//	server -> the games and web sockets with that chat open:
//	  {"t":"chat_pins","channel":"group:5","pins":[…]}
//	  {"t":"chat_poll","channel":"group:5","poll":{…}}

import (
	"encoding/json"
	"net/http"
)

// chatTellMost is the longest body passed on: five pinned lines of a thousand characters.
const chatTellMost = 32 << 10

// chatTells are the kinds the site may send, and the one field each has.
var chatTells = map[string]string{"chat_pins": "pins", "chat_poll": "poll"}

func init() { serviceHandlers["chat_tell"] = chatTellService }

func chatTellService(h *Hub, body []byte) (int, any) {
	var c struct {
		Rooms []string                   `json:"rooms"`
		T     string                     `json:"t"`
		By    int64                      `json:"by"`
		Body  map[string]json.RawMessage `json:"body"`
	}
	bad := map[string]string{"status": "bad"}
	if len(body) > chatTellMost || json.Unmarshal(body, &c) != nil || chatTells[c.T] == "" || len(c.Rooms) == 0 || len(c.Rooms) > 2 {
		return http.StatusBadRequest, bad
	}
	if len(c.Body[chatTells[c.T]]) == 0 {
		return http.StatusBadRequest, bad
	}
	for _, room := range c.Rooms {
		if _, group := groupChannel(room); !group && !chatDeleteRooms[room] {
			return http.StatusBadRequest, bad
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["channels.self"].(*channels)
	if m == nil {
		return http.StatusServiceUnavailable, bad
	}
	for _, room := range c.Rooms {
		name := room
		if room == "newbie" {
			name = "help" // the game names Live Help "help" whichever room it is (channels.go roomFor)
		}
		msg := map[string]any{"t": "chat_pins", "channel": name, "pins": c.Body["pins"]}
		if c.T == "chat_poll" {
			msg = map[string]any{"t": "chat_poll", "channel": name, "poll": c.Body["poll"]}
		}
		if r := m.rooms[room]; r != nil {
			for id := range r.members {
				if c.By == 0 || !h.ignoringLocked(id, c.By) {
					m.send(id, msg)
				}
			}
		}
		h.webRoomLocked(room, msg, c.By)
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}
