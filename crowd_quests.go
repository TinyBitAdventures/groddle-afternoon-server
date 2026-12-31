package main

// Quests that need a crowd (idea I787, Austin 2026-12-29: "smaller version", no quest's numbers
// change). A few of Glitch's quests need other players: ten others meditating at once, 25 hearers for
// 25 Musicblocks in a game day. Glitch had thousands online and no way to see who shared a quest; we
// have a few dozen. So the Quests window says how many others online have the same quest, and one
// button asks for company in Global Chat. The remake's own: nothing in GameServerJS does this.
//
// Client to server (only to a server whose hello says "crowd": true; an older one would answer
// bad_frame, which other parts of the game read as theirs):
//
//	{"t":"crowd_watch","quests":["play_musicblocks"],"look":true}   the crowd quests in your log now; look: the window is open, answer
//	{"t":"crowd_call","quest":"play_musicblocks"}                   say the quest's line in Global Chat, as you
//
// Server to client:
//
//	{"t":"crowd_quests","quests":{"play_musicblocks":{"n":3,"line":"…"}},"why":"","wait":0}
//	        n: others online with that quest, never who. line: the words crowd_call would say from where you are (its street goes out as a link).
//	        why: "" you may call; "wait" you called within crowdEvery (wait: ms left); "place" nobody could come to
//	        where you are; "global" you have not got Global Chat open; "suspended" the cone of silence.
//	{"t":"crowd_called","quest":"play_musicblocks","ok":true}       said (ok false: it was not; a crowd_quests with why follows either way)
//
// Which quests you have is your own game's word (quests live in the save): a false one could only add
// one to a number. The number leaves out you, a player with "Appear offline" on, and anyone where
// either of you blocks the other, as the drawer's count of players does (presence.go).
//
// The line is this server's, never the client's: the quest and the street come from here, and it goes
// out through channels.sayAs, so it is a line you said in every way: the word filter, the cone of
// silence, the chat's rate, the chat log, the history, the website's /chat/, deletion. One line in
// crowdEvery for an account, whichever quest and whichever of its characters; a refused line uses
// nothing up. The hour is kept in memory: a restart of this server forgets it.

import (
	"encoding/json"
	"strings"
	"time"
)

const (
	crowdEvery      = time.Hour
	crowdWatchBurst = 8
	crowdWatchEvery = 2 * time.Second
	crowdCallBurst  = 3
	crowdCallEvery  = 5 * time.Second
	crowdChannel    = "global"
)

// crowdLines are the quests that need a crowd and what a player asks for each ("%" is where they are).
// The game's js/crowd-quests.js CROWD_QUESTS lists the same ids (its test compares the two).
var crowdLines = map[string]string{
	"meditative_arts_with_friends":                           "Would anyone like to meditate together? My quest Multiply Your Meditation needs 10 others at the same time, each with a Focusing Orb. I'm %.",
	"transcendentalradiation_radiate_to_five_people":         "Could 5 people come and stand near me while I radiate? It's for my quest Sharing the Oneness. I'm %.",
	"play_musicblocks":                                       "Would anyone like to hear a Musicblock? My quest Blocks That Rock needs 25 different listeners in one game day, one at a time. I'm %.",
	"kindly_randomness":                                      "Is anyone at level 3, 4 or 5? I'd like to give you something for my quest A Kindly Act of Randomness. I'm %.",
	"teleportation_teleport_with_followers":                  "Could 3 people follow me while I teleport? It's for my quest Three's a Cloud. I'm %.",
	"watering_time":                                          "Would anyone like a soaking? My quest Super Soaker needs 5 different players. I'm %.",
	"bogspecialization_harvest_full_peat_bog_in_time_period": "Could some people with Shovels help me empty a full Peat Bog in 9 seconds? It's for my quest Peter out Peat. I'm %.",
}

func init() { modules = append(modules, newCrowdQuests) }

type crowdQuests struct {
	h      *Hub
	have   map[int64]map[string]bool
	called map[int64]time.Time // by account (Client.acct)
	rates  map[int64]*[2]bucket
}

func newCrowdQuests(h *Hub) Module {
	return &crowdQuests{h: h, have: map[int64]map[string]bool{}, called: map[int64]time.Time{}, rates: map[int64]*[2]bucket{}}
}

func (m *crowdQuests) Register(r *Registry) {
	r.Handle("crowd_watch", m.watch)
	r.Handle("crowd_call", m.call)
	r.OnDisconnect(func(cl *Client) {
		delete(m.have, cl.ID())
		delete(m.rates, cl.ID())
	})
}

func (m *crowdQuests) watch(cl *Client, frame json.RawMessage) {
	var msg struct {
		Quests []string `json:"quests"`
		Look   bool     `json:"look"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	set := map[string]bool{}
	for _, q := range msg.Quests {
		if crowdLines[q] != "" {
			set[q] = true
		}
	}
	if len(set) == 0 {
		delete(m.have, cl.ID())
	} else {
		m.have[cl.ID()] = set
	}
	// The list is always taken; only the answer is held to a rate (the window asks again by itself).
	if msg.Look && m.rate(cl)[0].take(m.h.Now(), crowdWatchBurst, crowdWatchEvery) {
		m.answer(cl)
	}
}

func (m *crowdQuests) rate(cl *Client) *[2]bucket {
	b := m.rates[cl.ID()]
	if b == nil {
		b = &[2]bucket{}
		m.rates[cl.ID()] = b
	}
	return b
}

// others is how many players viewer could know are online have quest q.
func (m *crowdQuests) others(viewer int64, q string) int {
	n := 0
	for id, set := range m.have {
		if id == viewer || !set[q] || m.h.ClientLocked(id) == nil || m.h.OffLocked(id) || m.h.ignoringLocked(viewer, id) || m.h.ignoringLocked(id, viewer) {
			continue
		}
		n++
	}
	return n
}

// crowdPlace is where cl tells others to come ("at Hechey Track in Groddle Forest"), "" where nobody
// could simply walk or teleport to: a house, a hall, a race, a quest's room. Your own home street
// takes visitors.
func crowdPlace(cl *Client) string {
	if homeOf(cl.Street()) == cl.ID() {
		return "on my home street"
	}
	key := gStreet(cl.Street())
	if place := streetPlaces[key]; place != "" && streetRefused[key] == "" {
		return "at " + place
	}
	return ""
}

func crowdLine(cl *Client, q string) string {
	place := crowdPlace(cl)
	if place == "" {
		return ""
	}
	return strings.Replace(crowdLines[q], "%", place, 1)
}

// crowdSaid is crowdLine as it goes out (I1363): the street is a link that opens the Map there, the wire text of
// the game's own Create Link for Chat (js/chat-game-links.js gameLinkMarkup). The words read the same.
func crowdSaid(cl *Client, q string) string {
	line, key := crowdLine(cl, q), gStreet(cl.Street())
	place, hub := streetPlaces[key], streetHubs[key]
	if place == "" || hub == "" || len(place) > 80 || strings.ContainsAny(place, "|!") {
		return line
	}
	return strings.Replace(line, "at "+place, "at !##TS##!location|"+hub+"#"+key+"|"+place+"!##TS##!", 1)
}

// mayCall is why cl may not call now ("" when they may), and how long until the hour is up.
func (m *crowdQuests) mayCall(cl *Client) (string, time.Duration) {
	if at, ok := m.called[cl.acct]; ok {
		if left := crowdEvery - m.h.Now().Sub(at); left > 0 {
			return "wait", left
		}
	}
	audience, _ := m.h.ProvidedLocked("channels.audience").(func(string, int64) ([]int64, string))
	if audience == nil {
		return "global", 0
	}
	switch _, why := audience(crowdChannel, cl.ID()); why {
	case "":
	case chanSuspended:
		return "suspended", 0
	default:
		return "global", 0
	}
	if crowdPlace(cl) == "" {
		return "place", 0
	}
	return "", 0
}

func (m *crowdQuests) answer(cl *Client) {
	quests := map[string]any{}
	for q := range m.have[cl.ID()] {
		quests[q] = map[string]any{"n": m.others(cl.ID(), q), "line": crowdLine(cl, q)}
	}
	why, left := m.mayCall(cl)
	m.h.SendLocked(cl, map[string]any{"t": "crowd_quests", "quests": quests, "why": why, "wait": left.Milliseconds()})
}

func (m *crowdQuests) call(cl *Client, frame json.RawMessage) {
	var msg struct {
		Quest string `json:"quest"`
	}
	if json.Unmarshal(frame, &msg) != nil || crowdLines[msg.Quest] == "" {
		return
	}
	if !m.rate(cl)[1].take(m.h.Now(), crowdCallBurst, crowdCallEvery) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return
	}
	ok := false
	if why, _ := m.mayCall(cl); why == "" && m.have[cl.ID()][msg.Quest] {
		say, _ := m.h.ProvidedLocked("channels.sayAs").(func(*Client, string, string) bool)
		if ok = say != nil && say(cl, crowdChannel, crowdSaid(cl, msg.Quest)); ok {
			now := m.h.Now()
			for acct, at := range m.called {
				if now.Sub(at) >= crowdEvery {
					delete(m.called, acct)
				}
			}
			m.called[cl.acct] = now
		}
	}
	m.h.SendLocked(cl, map[string]any{"t": "crowd_called", "quest": msg.Quest, "ok": ok})
	m.answer(cl)
}
