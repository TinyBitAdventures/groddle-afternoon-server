package main

// Editing a channel or group chat line (or thread reply) by its author, with
// full revision history viewable by all readers of that room.
//
// The site validates ownership, room access, silence, and stores the revision
// in MySQL (groddle-afternoon-site src/ChatHistory.php editLine), then sends
// the signed service call here:
//
//	chat_edit {"lid":1730000000123,"rooms":"global","by":7,"by_name":"Ada",
//	           "text":"fixed typo","silence":"","room":"global","parent":0,
//	           "prev":"orginal typo","prev_at":1730000000000,"edited":1730000050000,
//	           "revisions":[{"text":"orginal typo","at":1730000000000,"replacedAt":1730000050000}]}
//	    200 {"status":"edited","room":"global","parent":0,"held":true,"text":"fixed typo","edited":1730000050000,"revisions":[…]}
//	    403 {"status":"not_yours"} | {"status":"banned"} | {"status":"silenced","message":"…"}
//	    429 {"status":"slow_down"}
//	    400 {"status":"bad"} | {"status":"unchanged"}
//	    404 {"status":"unknown"}
//
// When a message was just sent and has not reached MySQL yet (chatstore.go
// batches every few seconds), "room" is omitted: this server finds the line in
// memory, checks line.ID == c.By, updates it in memory, broadcasts chat_edited
// to every game and web reader in the room, logs the edited text to chatlog.go,
// and enqueues {"k":"edit",…} into chatstore.go right behind {"k":"line",…}.

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"testing"
)

func init() { serviceHandlers["chat_edit"] = chatEditService }

type chatEditCall struct {
	Lid       int64          `json:"lid"`
	Rooms     string         `json:"rooms"`
	By        int64          `json:"by"`
	ByName    string         `json:"by_name"`
	Text      string         `json:"text"`
	Silence   string         `json:"silence"`
	Room      string         `json:"room"`
	Parent    int64          `json:"parent"`
	At        int64          `json:"at"`
	Prev      string         `json:"prev"`
	PrevAt    int64          `json:"prev_at"`
	Edited    int64          `json:"edited"`
	Revisions []chatRevision `json:"revisions"`
}

var chatEditRooms = map[string]bool{"global": true, "help": true, "newbie": true, "trade": true, "greeters": true}

func chatEditService(h *Hub, body []byte) (int, any) {
	var c chatEditCall
	if json.Unmarshal(body, &c) != nil || c.Lid <= 0 || c.By <= 0 || c.Parent < 0 || c.At < 0 || c.PrevAt < 0 || c.Edited < 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	rawText := cleanChatLines(c.Text)
	if rawText == "" {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	rooms, ok := chanWords(c.Rooms, chatEditRooms)
	if _, group := groupChannel(c.Rooms); group {
		rooms, ok = map[string]bool{c.Rooms: true}, true
	}
	silence, okS := chanWords(c.Silence, map[string]bool{"chat": true, "help": true})
	if !ok || !okS || len(rooms) == 0 || (c.Room != "" && !rooms[c.Room]) {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	byName := strings.TrimSpace(cleanChat(c.ByName))
	if r := []rune(byName); len(r) > 64 {
		byName = string(r[:64])
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	ch, _ := h.provided["channels.self"].(*channels)
	if ch == nil {
		return http.StatusServiceUnavailable, map[string]string{"status": "bad"}
	}
	if h.adminOf().isBannedLocked(c.By) {
		return http.StatusForbidden, map[string]string{"status": "banned"}
	}
	th, _ := h.provided["threads.self"].(*threads)

	// Locate the line in memory (channel history or thread replies).
	room, parent, held := "", int64(0), false
	var line *chanLine
	for r := range rooms {
		if cr := ch.rooms[r]; cr != nil {
			for i := range cr.history {
				if cr.history[i].Lid == c.Lid {
					room, held, line = r, true, &cr.history[i]
					break
				}
			}
		}
		if held {
			break
		}
	}
	if th != nil && !held {
		if p := th.replyOf[c.Lid]; p != 0 {
			if t := th.threads[p]; t != nil && rooms[t.room] {
				for i := range t.replies {
					if t.replies[i].Lid == c.Lid {
						room, parent, held, line = t.room, p, true, &t.replies[i]
						break
					}
				}
			}
		}
	}
	if !held {
		if c.Room == "" {
			return http.StatusNotFound, map[string]string{"status": "unknown"}
		}
		room, parent = c.Room, c.Parent
	}

	// Silence and rate checks (shared with channel_say / web_say).
	if ((room == "global" || room == "trade") && silence["chat"]) || ((room == "help" || room == "newbie") && silence["help"]) || h.modSilencedRoomLocked(c.By, room) {
		h.logChatAsLocked("channel", room, c.By, byName, rawText, "silenced", nil)
		return http.StatusForbidden, map[string]string{"status": "silenced", "message": chanSuspended}
	}
	if !ch.webAllow(c.By) {
		h.logChatAsLocked("channel", room, c.By, byName, rawText, "slow_down", nil)
		return http.StatusTooManyRequests, map[string]string{"status": "slow_down"}
	}

	filtered, loose := filterWords(rawText), looseWords(rawText)
	editedAt := c.Edited
	if editedAt <= 0 {
		editedAt = h.Now().UnixMilli()
	}

	var prevText string
	var prevAt int64
	var revs []chatRevision

	if line != nil {
		if line.ID != c.By {
			return http.StatusForbidden, map[string]string{"status": "not_yours"}
		}
		if line.Text == filtered {
			return http.StatusBadRequest, map[string]string{"status": "unchanged"}
		}
		prevText = line.Text
		prevAt = line.Edited
		if prevAt <= 0 {
			prevAt = line.At
		}
		if len(c.Revisions) > len(line.Revisions) {
			line.Revisions = append([]chatRevision(nil), c.Revisions...)
		} else {
			line.Revisions = append(line.Revisions, chatRevision{Text: prevText, At: prevAt, ReplacedAt: editedAt})
		}
		if len(line.Revisions) > 50 {
			line.Revisions = append([]chatRevision(nil), line.Revisions[len(line.Revisions)-50:]...)
		}
		line.Text, line.loose = filtered, loose
		line.Edited = editedAt
		revs = append([]chatRevision(nil), line.Revisions...)
		ch.markHistoryDirty(room)
	} else {
		prevText = c.Prev
		prevAt = c.PrevAt
		if prevAt <= 0 {
			prevAt = c.At
		}
		revs = append([]chatRevision(nil), c.Revisions...)
		if len(revs) == 0 && prevText != "" {
			revs = []chatRevision{{Text: prevText, At: prevAt, ReplacedAt: editedAt}}
		}
	}

	// Broadcast to every online viewer in the game and on /chat/.
	name := room
	if room == "newbie" {
		name = "help" // the game names Live Help "help" whichever room it is (channels.go roomFor)
	}
	msg := map[string]any{
		"t":         "chat_edited",
		"channel":   name,
		"lid":       c.Lid,
		"text":      filtered,
		"edited":    editedAt,
		"revisions": revs,
	}
	if parent > 0 {
		msg["parent"] = parent
	}
	ch.broadcastSaid(room, msg, 0, loose)
	h.webRoomLocked(room, msg, 0)

	// Audit log + idempotent site persistence (catches edits of fresh lines still in the store queue).
	if cl := h.ClientLocked(c.By); cl != nil && cl.Name() != "" {
		byName = cl.Name()
	}
	h.logChatLineLocked("channel", room, c.By, byName, rawText, "", nil, c.Lid)
	h.storeChatLocked(chatEntry{
		K:      "edit",
		Lid:    c.Lid,
		Prev:   prevText,
		PrevAt: prevAt,
		Text:   filtered,
		At:     editedAt,
	})
	if !testing.Testing() {
		log.Printf("chat: line %d in %s edited by %d", c.Lid, room, c.By) // never the words
	}
	return http.StatusOK, map[string]any{
		"status":    "edited",
		"room":      room,
		"parent":    parent,
		"held":      held,
		"text":      filtered,
		"edited":    editedAt,
		"revisions": revs,
	}
}
