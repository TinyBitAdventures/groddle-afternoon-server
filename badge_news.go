package main

// Badges told to the street (I820). GameServerJS players/inc_achievements.js 314-315: when a player gets a
// badge everyone else in the location reads "<name> just got the <badge> badge!" (sendLocationActivity),
// except the players the earner ignores (buddies_get_ignoring_tsids).
//
// Client to server, one frame for the badges earned together (a returning player's save can earn many):
//
//	{"t":"badge_news","ids":["piggy_nibbler", ...]}
//
// Server to client, to everyone else on the street who neither blocks nor is blocked by the earner:
//
//	{"t":"badge_news","id":7,"name":"Ada","ids":["piggy_nibbler"],"n":1}
//
// Badges are the player's own save's, so the server keeps the street's word honest in size only: each badge
// once a character while the server runs, badgeNewsNamed of them by id and the rest as a number, and a
// limit on how often. The game knows the badges' names and which are secret, and says nothing of an id it
// does not know (js/features/badge-news-mp-feature.js).

import (
	"encoding/json"
	"regexp"
	"time"
)

const (
	badgeNewsMax   = 60 // ids read from one frame
	badgeNewsNamed = 3  // ids passed on; the rest are counted
	badgeNewsKept  = 1200
	badgeNewsBurst = 3
	badgeNewsEvery = 10 * time.Second
)

var badgeIDRe = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)

func init() { modules = append(modules, newBadgeNews) }

type badgeNews struct {
	h     *Hub
	told  map[int64]map[string]bool // the badges each character has announced
	rates map[int64]*bucket
}

func newBadgeNews(h *Hub) Module {
	return &badgeNews{h: h, told: map[int64]map[string]bool{}, rates: map[int64]*bucket{}}
}

func (m *badgeNews) Register(r *Registry) { r.Handle("badge_news", m.earned) }

func (m *badgeNews) earned(cl *Client, frame json.RawMessage) {
	var msg struct {
		IDs []string `json:"ids"`
	}
	street := cl.Street()
	if json.Unmarshal(frame, &msg) != nil || street == "" || len(msg.IDs) == 0 || len(msg.IDs) > badgeNewsMax {
		return
	}
	id := cl.ID()
	told := m.told[id]
	if told == nil {
		told = map[string]bool{}
		m.told[id] = told
	}
	b := m.rates[id]
	if b == nil {
		b = &bucket{}
		m.rates[id] = b
	}
	if !b.take(m.h.Now(), badgeNewsBurst, badgeNewsEvery) {
		return
	}
	var fresh []string
	for _, a := range msg.IDs {
		if len(told) < badgeNewsKept && badgeIDRe.MatchString(a) && !told[a] {
			told[a] = true
			fresh = append(fresh, a)
		}
	}
	if len(fresh) == 0 {
		return
	}
	out := map[string]any{"t": "badge_news", "id": id, "name": cl.Name(), "ids": fresh[:min(len(fresh), badgeNewsNamed)], "n": len(fresh)}
	for _, o := range m.h.StreetLocked(street) {
		if o.ID() != id && !blockedBetween(m.h, id, o.ID()) {
			m.h.SendLocked(o, out)
		}
	}
}
