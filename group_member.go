package main

// Somebody joined or left a group: the line its chat shows, as the site tells it (Groups::join, accept and leave,
// GroupRemovals::remove). Glitch said "Ada has joined" and "Ada has left" each time a member's chat window opened or
// closed (group.js chat_join, chat_leave), so a page with a poor connection read as leaving the group over and over
// (Austin 2027-01-01: "It shouldn't be saying this unless they actually left the group and re-joined"). Here the chat
// opening or closing says nothing, and this line, ours, is for the group itself and stays in the chat's history.
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=group_member {"group":12,"player":9,"name":"Ada","what":"joined"}   or "left"
//	        200 {"status":"ok"} | 400 {"status":"bad"}
//
//	server -> those with the group's chat open, here and on the website:
//	  {"t":"channel_note","channel":"group:12","text":"Ada joined the group.","at":…}

import (
	"encoding/json"
	"net/http"
)

// A player coming and going says at most groupMemberLines lines in a group's chat in groupMemberEvery seconds.
const (
	groupMemberLines = 4
	groupMemberEvery = 3600
)

func init() { serviceHandlers["group_member"] = groupMemberService }

func groupMemberService(h *Hub, body []byte) (int, any) {
	var c struct {
		Group  int64  `json:"group"`
		Player int64  `json:"player"`
		Name   string `json:"name"`
		What   string `json:"what"`
	}
	bad := map[string]string{"status": "bad"}
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 || c.Group > buddyChatBase || c.Player <= 0 || (c.What != "joined" && c.What != "left") {
		return http.StatusBadRequest, bad
	}
	name := renameName(c.Name)
	if name == "" {
		name = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["channels.self"].(*channels)
	if m == nil {
		return http.StatusServiceUnavailable, bad
	}
	if m.memberLineAllowed(c.Player, c.Group) {
		m.groupNote(c.Group, name+" "+c.What+" the group.")
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}

// memberLineAllowed counts a line for the player in the group, or answers false when they have had theirs.
func (m *channels) memberLineAllowed(player, group int64) bool {
	now := m.h.now().Unix()
	if m.memberLines == nil {
		m.memberLines = map[[2]int64][]int64{}
	}
	for k, at := range m.memberLines {
		if now-at[len(at)-1] >= groupMemberEvery {
			delete(m.memberLines, k)
		}
	}
	k := [2]int64{player, group}
	recent := []int64{}
	for _, at := range m.memberLines[k] {
		if now-at < groupMemberEvery {
			recent = append(recent, at)
		}
	}
	if len(recent) >= groupMemberLines {
		return false
	}
	m.memberLines[k] = append(recent, now)
	return true
}
