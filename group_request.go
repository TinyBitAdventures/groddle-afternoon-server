package main

// I804: somebody asks to join a group that is by request, or was let in, as the site tells it (the site's
// Groups::askToJoin and Groups::accept, which checked and stored it). Glitch told them too: the group's
// people when somebody applied, and the player when they were accepted (groups/group.js 1473-1560 apply,
// admin_accept_application; players/inc_groups.js groups_applied, groups_joined).
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=group_request {"what":"asked","players":[1,4],"group":12,"name":"Night Owls","by":"Fig"}
//	        players: who hears it. "asked": the group's administrator and officers; "accepted": who asked
//	        200 {"status":"ok","told":1} | 400 {"status":"bad"}
//
//	server -> each of their games that is connected:
//	  {"t":"group_request","what":"asked","group":12,"name":"Night Owls","by":"Fig"}
//	        the game asks the site for its groups again and says so
//
// A decline is told to nobody.

import (
	"encoding/json"
	"net/http"
)

func init() { serviceHandlers["group_request"] = groupRequestService }

// groupRequestMax is the most players one call names: a group's administrator and officers.
const groupRequestMax = 200

func groupRequestService(h *Hub, body []byte) (int, any) {
	var c struct {
		What    string  `json:"what"`
		Players []int64 `json:"players"`
		Group   int64   `json:"group"`
		Name    string  `json:"name"`
		By      string  `json:"by"`
	}
	bad := map[string]string{"status": "bad"}
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 || (c.What != "asked" && c.What != "accepted") || len(c.Players) == 0 || len(c.Players) > groupRequestMax {
		return http.StatusBadRequest, bad
	}
	name := renameName(c.Name)
	if name == "" {
		return http.StatusBadRequest, bad
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	told := 0
	for _, id := range c.Players {
		if id <= 0 {
			continue
		}
		if cl := h.ClientLocked(id); cl != nil {
			h.SendLocked(cl, map[string]any{"t": "group_request", "what": c.What, "group": c.Group, "name": name, "by": by})
			told++
		}
	}
	return http.StatusOK, map[string]any{"status": "ok", "told": told}
}
