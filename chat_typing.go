package main

// The dots while somebody writes in a small chat (Austin 2026-12-30, "A round of small things"): a group's
// chat and an IM. Local chat has Glitch's own mark over the writer (hub.go "typing"); the open channels have
// none, where somebody is always writing. No words are ever sent before they are said.
//
// Client to server, from the game or a web socket, at most one each chatTypingEvery while a line is being written:
//
//	{"t":"chat_typing","channel":"group:5"}
//	{"t":"chat_typing","with":9}
//
// Server to client, to the others in the group who have it open or on the website, and to the other side of
// the IM; shown for a few seconds, or until that player's line comes:
//
//	{"t":"chat_typing","channel":"group:5","id":7,"name":"Ada"}
//	{"t":"chat_typing","with":7,"id":7,"name":"Ada"}
//
// Nobody hears it from a player who appears offline, who may not speak there, or whom either side blocks. An
// IM's goes only where the two already have a conversation. groups_status and web_status say "typing": true:
// a client sends none to a server that does not.

import (
	"encoding/json"
	"time"
)

const (
	chatTypingBurst = 3
	chatTypingEvery = 2 * time.Second
)

func init() { modules = append(modules, newChatTyping) }

type chatTyping struct {
	h     *Hub
	rates map[int64]*bucket
}

func newChatTyping(h *Hub) Module { return &chatTyping{h: h, rates: map[int64]*bucket{}} }

func (m *chatTyping) Register(r *Registry) {
	r.Handle("chat_typing", m.typing)
	r.OnDisconnect(func(cl *Client) { delete(m.rates, cl.ID()) })
}

func (m *chatTyping) typing(cl *Client, frame json.RawMessage) {
	var msg struct {
		Channel string `json:"channel"`
		With    int64  `json:"with"`
	}
	id := cl.ID()
	if json.Unmarshal(frame, &msg) != nil || m.h.OffLocked(id) {
		return
	}
	b := m.rates[id]
	if b == nil {
		b = &bucket{}
		m.rates[id] = b
	}
	if !b.take(m.h.Now(), chatTypingBurst, chatTypingEvery) {
		return
	}
	said := map[string]any{"t": "chat_typing", "id": id, "name": cl.Name()}
	if msg.With > 0 {
		im, _ := m.h.ProvidedLocked("ims.self").(*ims)
		if im == nil || msg.With == id || im.convs[pairOf(id, msg.With)] == nil || blockedBetween(m.h, id, msg.With) || m.h.modIMRestrictedLocked(id, msg.With) {
			return
		}
		said["with"] = id
		m.h.toPlayerLocked(msg.With, said, nil)
		return
	}
	if !isGroupRoom(msg.Channel) {
		return
	}
	room := m.h.socketRoomLocked(cl, msg.Channel)
	if room == "" || m.h.modSilencedRoomLocked(id, room) {
		return
	}
	said["channel"] = room
	if cm, _ := m.h.ProvidedLocked("channels.self").(*channels); cm != nil && cm.rooms[room] != nil {
		for who := range cm.rooms[room].members {
			if who != id && !blockedBetween(m.h, id, who) {
				cm.send(who, said)
			}
		}
	}
	m.h.webRoomSkipLocked(room, said, id, id)
}

// toPlayerLocked sends msg to every window of a player, the game and the website's, but except.
func (h *Hub) toPlayerLocked(id int64, msg any, except *Client) {
	if game := h.ClientLocked(id); game != nil && game != except {
		h.SendLocked(game, msg)
	}
	for _, web := range h.WebLocked(id) {
		if web != except && !web.closed && web.ww != nil {
			h.queueLocked(web, msg)
		}
	}
}
