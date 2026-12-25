package main

// A player deletes their own chat line in the first minutes (Austin 2026-12-24: "It leaves everyone's
// screen. You still see it in the console."). The remake's own: Glitch's channels had no deletion.
//
// The site knows who is signed in (groddle-afternoon-site src/ChatHistory.php deleteOwnLine) and asks here
// with its signed call, as chat_edit does; no socket message deletes anything:
//
//	chat_delete_own {"lid":1730000000123,"rooms":"help,newbie","by":7,"by_name":"Ada",
//	                 "room":"newbie","parent":0,"author":7,"at":1730000000000,"text":"d/leave"}
//	    200 {"status":"deleted","room":"newbie","parent":0,"held":true}
//	    403 {"status":"not_yours"} | {"status":"banned"} | {"status":"too_late"}
//	    409 {"status":"answered"}   somebody else has replied to it
//	    429 {"status":"slow_down"}
//	    400 {"status":"bad"}
//	    404 {"status":"unknown"}   neither the site (no "room") nor this server has that line
//
// room, parent, author, at and text are the site's kept row, left out for a line that has not reached it yet
// (chatstore.go batches every few seconds). This server's own copy of the line decides when it has one: who
// said it, and when it was said (never when it was edited). Ten minutes after that the call answers too_late.
//
// A line somebody else has replied to stays (Austin 2026-12-25): their replies would go with it. Your own
// replies under it do not keep it, and an administrator's delete (chat_delete) takes any line.
//
// Rooms: those an author may edit in (chatEditRooms, or one group's chat alone), thread replies too. A
// silenced player may still take their own words back; a banned one does nothing, as everywhere.
//
// What happens then is chat_delete's (chatdelete.go takeLineAwayLocked): the line and its earlier versions
// leave the history, its thread and everyone's screen (chat_deleted), a first line taking its replies with
// it (its author's own). The evidence stays: the chat log keeps every version as written, marked deleted by its author
// (deleted.jsonl "own": true), and the site keeps the row (deleted_by is the author) and its revisions.

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"testing"
	"time"
)

func init() { serviceHandlers["chat_delete_own"] = chatDeleteOwnService }

// chatDeleteOwnFor is how long after saying a line its author may delete it
// (the site's ChatHistory::DELETE_OWN_MS, the game's js/chat-edit.js DELETE_OWN_MS).
const chatDeleteOwnFor = 10 * time.Minute

func chatDeleteOwnService(h *Hub, body []byte) (int, any) {
	var c chatDeleteCall
	if json.Unmarshal(body, &c) != nil || c.Lid <= 0 || c.By <= 0 || c.Parent < 0 || c.Author < 0 || c.At < 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	rooms, ok := chanWords(c.Rooms, chatEditRooms)
	if _, group := groupChannel(c.Rooms); group {
		rooms, ok = map[string]bool{c.Rooms: true}, true
	}
	if !ok || len(rooms) == 0 || (c.Room != "" && !rooms[c.Room]) {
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
	rx, _ := h.provided["reactions.self"].(*reacts)

	found := ch.findLineLocked(th, rx, rooms, c.Lid, c.Parent)
	room, parent := found.room, found.parent
	author, said, text := c.Author, c.At, c.Text // the site's row
	switch {
	case found.line != nil:
		author, said, text = found.line.ID, found.line.At, found.line.Text
	case found.react != nil:
		author, said = found.react.author, found.react.at.UnixMilli()
	case c.Room == "":
		return http.StatusNotFound, map[string]string{"status": "unknown"}
	}
	if !found.held {
		room, parent = c.Room, c.Parent
	}
	if author != c.By {
		return http.StatusForbidden, map[string]string{"status": "not_yours"}
	}
	if said <= 0 || h.Now().UnixMilli()-said > chatDeleteOwnFor.Milliseconds() {
		return http.StatusForbidden, map[string]string{"status": "too_late"}
	}
	if th.answeredBy(c.Lid, c.By) {
		return http.StatusConflict, map[string]string{"status": "answered"}
	}
	if !ch.webAllow(c.By) {
		return http.StatusTooManyRequests, map[string]string{"status": "slow_down"}
	}

	d := chatDeletion{Where: room, Lid: c.Lid, ID: author, LineAt: said, Text: text, By: c.By, ByName: byName, Own: true}
	h.takeLineAwayLocked(ch, th, rx, room, parent, c.Lid)
	h.logDeletionLocked(d)
	h.storeChatLocked(chatEntry{K: "delete", Lid: c.Lid, By: c.By, At: h.Now().UnixMilli()})
	if !testing.Testing() {
		log.Printf("chat: line %d in %s deleted by its author %d", c.Lid, room, c.By) // never the words
	}
	return http.StatusOK, map[string]any{"status": "deleted", "room": room, "parent": parent, "held": found.held}
}

// answeredBy is whether somebody but author has replied to line lid. Replies past threadKeep are not held
// here, so a thread that long counts as answered.
func (m *threads) answeredBy(lid, author int64) bool {
	if m == nil || m.threads[lid] == nil {
		return false
	}
	t := m.threads[lid]
	for i := range t.replies {
		if t.replies[i].ID != author {
			return true
		}
	}
	return t.n > len(t.replies)
}
