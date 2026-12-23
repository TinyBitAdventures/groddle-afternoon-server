package main

// "Play where I am" (a player's idea, I375; Austin 2026-12-06). Ours: Glitch had no radio a player
// could own. A home owner whose Vine Radio or House Radio is set to "Play where I am" lets the
// visitors on their home hear the music the owner is hearing now, wherever the owner is. The game
// decides when to send (game repo js/play-where.js, features/vine-radio-feature.js); this module
// only holds the latest word and hands it to the owner's visitors.
//
// Client to server:
//
//	{"t":"listen_set","track":"assets/audio/ambient/X.mp3","pos":12345}   the owner: now playing, pos ms into it
//	{"t":"listen_set","track":""}                                         the owner: silent, at home, or no radio on it
//	{"t":"listen_ask","owner":7}                                          a visitor standing on owner's home asks again
//
// Server to client (a visitor on the owner's home street, any floor of the house, or the apartment):
//
//	{"t":"listen_now","owner":7,"track":"…","at":1730000000000,"now":1730000000500}
//	{"t":"listen_now","owner":7,"track":""}                                nothing to follow: the radio's own music
//
// at is when the track started on this server's clock (now minus pos when the owner sent it), now is
// this server's clock as the message goes, so a visitor starts the track (now - at) ms in, whatever
// their own clock says. Sent on joining one of those streets, to a listen_ask from there, and to
// everyone there when the owner's music changes, goes quiet or the owner goes offline.
//
// Privacy (Austin 2026-12-06: the region is never shown). The owner's game sends a track and a
// position, never a street, region or tsid, and nothing here reads the owner's street: a message
// carries only the owner's id (the visitor is standing in their home already), the track and two
// times. A track is a sound file the game ships. Nothing is kept on disk: the word lives in memory
// while the owner is connected and goes, with a "" to the visitors, when they disconnect. An owner
// with "Appear offline" on (presence.go) is never followed: their visitors hear "" as for an owner
// offline, and switching it is told at once (presence.go calls listen.visibility). Buddy presence is
// unchanged by any of this.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	listenBurst   = 6
	listenEvery   = 2 * time.Second
	listenMaxPos  = 24 * time.Hour         // a position past this is taken as 0
	listenSameGap = 1500 * time.Millisecond // the same track restarted closer than this is no change
)

// listenTrackRe: a sound file the game ships (assets/audio/...mp3), nothing else.
var listenTrackRe = regexp.MustCompile(`^assets/audio/[A-Za-z0-9_][A-Za-z0-9_./-]{0,150}\.mp3$`)

func init() { modules = append(modules, newListen) }

type listenNow struct {
	track string
	at    time.Time
}

type listen struct {
	h       *Hub
	playing map[int64]listenNow // owner -> now playing, while connected
	rates   map[int64]*bucket
}

func newListen(h *Hub) Module {
	return &listen{h: h, playing: map[int64]listenNow{}, rates: map[int64]*bucket{}}
}

func (m *listen) Register(r *Registry) {
	r.Handle("listen_set", m.set)
	r.Handle("listen_ask", m.ask)
	r.OnJoin(m.joined)
	r.OnConnect(m.connected)
	r.OnDisconnect(m.disconnected)
	// presence.go: owner switched "Appear offline": their visitors follow, or stop following, at once.
	r.Provide("listen.visibility", func(owner int64) { m.push(owner) })
}

// listenTrack is a clean track id, or "".
func listenTrack(s string) string {
	if !listenTrackRe.MatchString(s) || strings.Contains(s, "..") || strings.Contains(s, "//") {
		return ""
	}
	return s
}

// listenHomeOwner is whose home a street is (the home street, any floor of the house, any
// apartment), or 0. The Tower has no radio.
func listenHomeOwner(street string) int64 {
	if o, _ := homeOwner(street); o > 0 {
		return o
	}
	return apartmentOwner(street)
}

// listenStreets are the streets of owner's home a radio plays on.
func listenStreets(h *Hub, owner int64) []string {
	out := []string{homeStreetPrefix + strconv.FormatInt(owner, 10)}
	out = append(out, houseStreets(owner)...)
	return append(out, homeRoomStreets(h, apartmentStreetPrefix, owner)...)
}

// message is what a visitor is told about owner now.
func (m *listen) message(owner int64) map[string]any {
	now, ok := m.playing[owner]
	if !ok || m.h.ClientLocked(owner) == nil || m.h.OffLocked(owner) {
		return map[string]any{"t": "listen_now", "owner": owner, "track": ""}
	}
	return map[string]any{"t": "listen_now", "owner": owner, "track": now.track, "at": now.at.UnixMilli(), "now": m.h.Now().UnixMilli()}
}

// push tells everyone on owner's home (not the owner) what owner is playing now.
func (m *listen) push(owner int64) {
	msg := m.message(owner)
	for _, street := range listenStreets(m.h, owner) {
		for _, cl := range m.h.StreetLocked(street) {
			if cl.ID() != owner {
				m.h.SendLocked(cl, msg)
			}
		}
	}
}

func (m *listen) set(cl *Client, frame json.RawMessage) {
	var msg struct {
		Track string  `json:"track"`
		Pos   float64 `json:"pos"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	id := cl.ID()
	b := m.rates[id]
	if b == nil {
		b = &bucket{}
		m.rates[id] = b
	}
	if !b.take(m.h.Now(), listenBurst, listenEvery) {
		return
	}
	track := listenTrack(msg.Track)
	old, had := m.playing[id]
	if track == "" {
		if !had {
			return
		}
		delete(m.playing, id)
		m.push(id)
		return
	}
	pos := time.Duration(msg.Pos) * time.Millisecond
	if pos < 0 || pos > listenMaxPos || msg.Pos != msg.Pos {
		pos = 0
	}
	at := m.h.Now().Add(-pos)
	if had && old.track == track {
		gap := at.Sub(old.at)
		if gap < listenSameGap && gap > -listenSameGap {
			return
		}
	}
	m.playing[id] = listenNow{track: track, at: at}
	m.push(id)
}

func (m *listen) ask(cl *Client, frame json.RawMessage) {
	var msg struct {
		Owner int64 `json:"owner"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.Owner <= 0 || msg.Owner == cl.ID() {
		return
	}
	// Only from the owner's home: nobody else learns anything about the owner here.
	if listenHomeOwner(cl.Street()) != msg.Owner {
		return
	}
	m.h.SendLocked(cl, m.message(msg.Owner))
}

// joined: arriving on someone's home, the visitor hears what to follow there (or "").
func (m *listen) joined(cl *Client) {
	owner := listenHomeOwner(cl.Street())
	if owner <= 0 || owner == cl.ID() {
		return
	}
	m.h.SendLocked(cl, m.message(owner))
}

// connected: a new socket may carry a new "Appear offline"; the visitors hear the result.
func (m *listen) connected(cl *Client) {
	if _, ok := m.playing[cl.ID()]; ok {
		m.push(cl.ID())
	}
}

// disconnected: held only while connected.
func (m *listen) disconnected(cl *Client) {
	id := cl.ID()
	delete(m.rates, id)
	if _, ok := m.playing[id]; !ok {
		return
	}
	delete(m.playing, id)
	m.push(id)
}
