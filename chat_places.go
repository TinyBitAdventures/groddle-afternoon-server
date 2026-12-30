package main

// Where each player has read to in the channels and group chats (I1341, Austin 2026-12-30: "Remember it
// on the account. A count that lasts, and a "New since you were here" line to start reading from. The same
// place in the game and on the website."). IMs keep their own marks (im.go im_read).
//
// The game and the website's /chat/ both say how far a chat was on screen; the furthest one wins, the
// player's other windows hear it at once, and the site keeps it (chatstore.go entry "read",
// groddle-afternoon-site src/ChatPlaces.php), where the counts are made. A place is told to nobody else.
//
// Client to server, from the game or a web socket (after its web_watch):
//
//	{"t":"channel_read","channel":"global","lid":1730000000123}   the newest line that was on screen
//
// Server to client:
//
//	{"t":"channel_places","places":{"global":1730000000123}}   after each groups_watch and web_watch: what this
//	        server holds (the site has the rest). A client that never hears it is on a server from before this,
//	        and sends no channel_read.
//	{"t":"channel_read","channel":"global","lid":…}            to the player's other sockets: read that far elsewhere

import (
	"encoding/json"
	"time"
)

const (
	placeBurst     = 12
	placeEvery     = time.Second
	placeSaveAfter = 5 * time.Second // the places that moved go to the chat store together, this long after the first
)

func init() { modules = append(modules, newChatPlaces) }

type chatPlaces struct {
	h     *Hub
	at    map[int64]map[string]int64 // player -> room -> the line they have read to
	dirty map[int64]map[string]bool  // not handed to the chat store yet
	rates map[int64]*bucket
	timer bool
}

func newChatPlaces(h *Hub) Module {
	return &chatPlaces{h: h, at: map[int64]map[string]int64{}, dirty: map[int64]map[string]bool{}, rates: map[int64]*bucket{}}
}

func (m *chatPlaces) Register(r *Registry) {
	r.Handle("channel_read", m.read)
	r.OnDisconnect(func(cl *Client) { m.gone(cl.ID()) })
	r.OnWeb(func(cl *Client, event string) {
		if event == "watch" {
			m.tell(cl)
		} else if event == "disconnect" {
			m.gone(cl.ID())
		}
	})
	r.OnShutdown(m.flush)
	r.Provide("places.tell", m.tell)
}

// roomOf is the room behind the chat a socket names, when that socket may read it; "" otherwise.
func (m *chatPlaces) roomOf(cl *Client, ch string) string {
	cm, _ := m.h.ProvidedLocked("channels.self").(*channels)
	if cm == nil || !knownChannel(ch) {
		return ""
	}
	w := cm.watchFor(cl)
	if cl.web {
		if cl.ww == nil || cl.ww.exp.Before(m.h.Now()) {
			return ""
		}
		w = &chanWatch{rooms: cl.ww.rooms, groups: cl.ww.groups}
	}
	if w == nil {
		return ""
	}
	room, _ := cm.roomFor(w, ch)
	return room
}

// chatName is a room as a player names it: Live Help's two rooms are both "help".
func chatName(room string) string {
	if room == "newbie" {
		return "help"
	}
	return room
}

func (m *chatPlaces) read(cl *Client, frame json.RawMessage) {
	var msg struct {
		Channel string `json:"channel"`
		Lid     int64  `json:"lid"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.Lid <= 0 {
		return
	}
	id := cl.ID()
	b := m.rates[id]
	if b == nil {
		b = &bucket{}
		m.rates[id] = b
	}
	room := m.roomOf(cl, msg.Channel)
	if room == "" || !b.take(m.h.Now(), placeBurst, placeEvery) {
		return // nothing to say: the next place says this one too
	}
	// Never past the newest line there can be: a line's number starts from the clock (reactions.go).
	if top := m.h.Now().Add(time.Minute).UnixMilli(); msg.Lid > top {
		return
	}
	if m.at[id][room] >= msg.Lid {
		return
	}
	if m.at[id] == nil {
		m.at[id] = map[string]int64{}
	}
	m.at[id][room] = msg.Lid
	if m.dirty[id] == nil {
		m.dirty[id] = map[string]bool{}
	}
	m.dirty[id][room] = true
	said := map[string]any{"t": "channel_read", "channel": chatName(room), "lid": msg.Lid}
	if game := m.h.ClientLocked(id); game != nil && game != cl {
		m.h.SendLocked(game, said)
	}
	for _, web := range m.h.WebLocked(id) {
		if web != cl && !web.closed && web.ww != nil {
			m.h.queueLocked(web, said)
		}
	}
	if !m.timer {
		m.timer = true
		m.h.After(placeSaveAfter, m.flush)
	}
}

// tell gives a socket the places held here, after its list is in.
func (m *chatPlaces) tell(cl *Client) {
	places := map[string]int64{}
	for room, lid := range m.at[cl.ID()] {
		if ch := chatName(room); m.roomOf(cl, ch) == room {
			places[ch] = lid
		}
	}
	m.h.SendLocked(cl, map[string]any{"t": "channel_places", "places": places})
}

// flush hands every place that moved to the chat store, one entry a chat however often it moved.
func (m *chatPlaces) flush() {
	m.timer = false
	for id := range m.dirty {
		m.store(id)
	}
}

func (m *chatPlaces) store(id int64) {
	for room := range m.dirty[id] {
		m.h.storeChatLocked(chatEntry{K: "read", ID: id, Room: room, Lid: m.at[id][room]})
	}
	delete(m.dirty, id)
}

// gone: a socket closed. The site gets what moved; a player with no other window is forgotten here
// a little later, once the site has it.
func (m *chatPlaces) gone(id int64) {
	m.store(id)
	m.h.After(time.Minute, func() {
		if m.h.ClientLocked(id) == nil && len(m.h.webs[id]) == 0 && m.dirty[id] == nil {
			delete(m.at, id)
			delete(m.rates, id)
		}
	})
}
