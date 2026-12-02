package main

// An invitation to a group, as the site tells it (Austin 2026-12-02): a member invited a player
// (the site's Groups::inviteSomeone, which checked the group, the member and blocks, and stored the
// invitation). Until now the invitee only learned of it when their game next asked the site for the
// groups list (at load, or every 30 minutes). This tells their game at once, as a group's new name
// is told (group_rename.go):
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=group_invite {"player":7,"group":12,"name":"Zebra Club","by":"Ada"}
//	        200 {"status":"ok"} (told) | 200 {"status":"offline"} (not connected) | 400 {"status":"bad"}
//
//	server -> the invitee's game:
//	  {"t":"group_invited","group":12,"name":"Zebra Club","by":"Ada"}
//	        the game asks the site for the list again and shows the invitation (a toast, an Activity
//	        line, a count on the Menu button)
//
// Glitch told the invitee too (groups/group.js 1203-1235 invite: invitee.groups_invited(this), and
// the website's callbacks/groups_invite.php feed notice).

import (
	"encoding/json"
	"net/http"
)

func init() { serviceHandlers["group_invite"] = groupInviteService }

type groupInviteCall struct {
	Player int64  `json:"player"`
	Group  int64  `json:"group"`
	Name   string `json:"name"`
	By     string `json:"by"`
}

func groupInviteService(h *Hub, body []byte) (int, any) {
	var c groupInviteCall
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 || c.Group <= 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	name := renameName(c.Name)
	if name == "" {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	cl := h.ClientLocked(c.Player)
	if cl == nil {
		return http.StatusOK, map[string]string{"status": "offline"}
	}
	h.SendLocked(cl, map[string]any{"t": "group_invited", "group": c.Group, "name": name, "by": by})
	return http.StatusOK, map[string]string{"status": "ok"}
}
