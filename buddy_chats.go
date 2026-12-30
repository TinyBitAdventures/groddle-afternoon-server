package main

// Private chats of up to ten buddies (I1344, Austin 2026-12-30: "Pick them, name it if you like, leave when you
// want. Private like IMs: nobody else reads it"). The site keeps them (groddle-afternoon-site src/BuddyChats.php:
// who is in each, its name) and signs them into a player's groups list with the groups they are in, as an id
// above buddyChatBase, so here each is a group's room: its lines, threads, edits, reactions, dots and history
// work as a group's do, for a game from before them too. What is different:
//
//   - nothing said in one is written to the moderation chat log (chatlog.go);
//   - a player whose IMs a moderator paused says nothing in one (moderation.go);
//   - nobody is told that somebody came online or went; the site says who was added and who left.
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=buddy_chat {"to":[7,9],"chat":1000000012,"what":"new|changed|out","by":7,"name":"Ada","note":"Ada added Bo."}
//	        200 {"status":"ok"} | 400 {"status":"bad"}
//	  POST ?call=group_out {"player":9,"group":12,"name":"Night Owls"}    they are in that group no longer, whatever
//	        their signed list says (I960: its administrator removed them)
//	        200 {"status":"ok"} | 400 {"status":"bad"}
//
//	server -> every window of the players named:
//	  {"t":"buddy_chat","chat":1000000012,"what":"new","by":7,"name":"Ada"}    ask the site for the list again
//	  {"t":"group_out","group":12,"name":"Night Owls"}                       you are not in it any more
//	and the note, as a channel_note, to the others who have the chat open.

import (
	"encoding/json"
	"net/http"
)

// buddyChatBase is what a buddy chat's id is above, and no group's (the site's BuddyChats::BASE).
const buddyChatBase = 1_000_000_000

const buddyChatMost = 10

func init() {
	serviceHandlers["buddy_chat"] = buddyChatService
	serviceHandlers["group_out"] = groupOutService
}

func isBuddyChat(room string) bool {
	id, ok := groupChannel(room)
	return ok && id > buddyChatBase
}

func buddyChatService(h *Hub, body []byte) (int, any) {
	var c struct {
		To   []int64 `json:"to"`
		Chat int64   `json:"chat"`
		What string  `json:"what"`
		By   int64   `json:"by"`
		Name string  `json:"name"`
		Note string  `json:"note"`
	}
	if json.Unmarshal(body, &c) != nil || c.Chat <= buddyChatBase || len(c.To) > 2*buddyChatMost || (c.What != "new" && c.What != "changed" && c.What != "out") {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	msg := map[string]any{"t": "buddy_chat", "chat": c.Chat, "what": c.What, "by": c.By, "name": c.Name}
	for _, id := range c.To {
		if c.What == "out" {
			h.groupOutLocked(id, c.Chat)
		}
		h.toPlayerLocked(id, msg, nil)
	}
	if m, _ := h.provided["channels.self"].(*channels); m != nil && c.Note != "" {
		room := groupRoom(c.Chat)
		m.broadcast(room, map[string]any{"t": "channel_note", "channel": room, "text": c.Note}, 0)
		m.webNote(room, c.Note, h.now().UnixMilli(), nil, 0)
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}

func groupOutService(h *Hub, body []byte) (int, any) {
	var c struct {
		Player int64  `json:"player"`
		Group  int64  `json:"group"`
		Name   string `json:"name"`
	}
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 || c.Group <= 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.groupOutLocked(c.Player, c.Group)
	h.toPlayerLocked(c.Player, map[string]any{"t": "group_out", "group": c.Group, "name": renameName(c.Name)}, nil)
	return http.StatusOK, map[string]string{"status": "ok"}
}

// groupOutLocked takes a group out of a player's lists here, and them out of its chat, in every window: a list
// the site signed before it is good for an hour. One signed since has the group only if they are back in it, and
// one signed before is read without it (channels.watchMsg, web_watch).
func (h *Hub) groupOutLocked(id, group int64) {
	if h.groupsOut == nil {
		h.groupsOut = map[[2]int64]int64{}
	}
	now := h.now().Unix()
	for k, at := range h.groupsOut {
		if now-at > 2*3600 {
			delete(h.groupsOut, k)
		}
	}
	h.groupsOut[[2]int64{id, group}] = now
	room := groupRoom(group)
	if m, _ := h.provided["channels.self"].(*channels); m != nil {
		if w := m.watch[id]; w != nil {
			delete(w.groups, group)
			delete(w.leads, group)
		}
		if r := m.rooms[room]; r != nil {
			delete(r.members, id) // so the chat is not told that they left
		}
		if cl := h.ClientLocked(id); cl != nil && m.open[id][room] == room {
			m.leaveRoom(cl, room, room, true)
		}
	}
	for _, web := range h.WebLocked(id) {
		if web.ww != nil {
			delete(web.ww.groups, group)
		}
	}
}

// groupsNowLocked takes out of a signed list the groups its player was taken out of after it was signed.
func (h *Hub) groupsNowLocked(id int64, groups map[int64]bool, iat int64) {
	for k, at := range h.groupsOut {
		if k[0] == id && iat <= at {
			delete(groups, k[1])
		}
	}
}
