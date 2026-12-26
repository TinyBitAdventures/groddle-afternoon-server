package main

// Visitors (I829, Austin 2026-12-26): the Rube, a Juju Bandit, the AFLC mail Frog and the Smuggler come
// to one player, and everybody on the street sees them.
//
// In Glitch each was an item stack on the location (GameServerJS locations/inc_npcs.js spawn_rube
// 76-93, players/inc_special_locations.js 291, players/inc_mail.js answer_mail_prompt 328-343,
// locations/inc_smuggling.js 43), and every player there was told of it. Here the visited player's game
// runs the visitor (its walk, its deal, its rewards), so that game says where it stands and what it is
// doing, and this module passes it on to the others, keeps it for whoever arrives later, and says when
// it is gone. Nothing here gives, takes or trades anything: a visitor is a picture with a name on it.
//
// One of them Glitch kept from the others' eyes: npc_smuggler.js buildState 236-248 answers
// 'visible:false' to everybody but the player he came for, as npc_deimaginator.js 373 sets
// only_visible_to. Everyone seeing the Smuggler is ours (Austin, I829); the Deimaginator stays hidden.
// Taking "smuggler" out of visitorKinds hides him again: the games are told the kinds and send no other.
//
// Client to server (the visited player's game; at most a few a second, only on a change):
//
//	{"t":"visitor","kind":"rube","look":"","clip":"walk","x":812,"y":640,"dir":1}
//	{"t":"visitor","kind":"juju","look":"red_blue","clip":"idle1",…,"say":"steal3","item":"paper"}
//	{"t":"visitor_end","kind":"rube"}
//
// Server to client:
//
//	{"t":"visitors","street":"G…","kinds":["rube","frog","smuggler"],"list":[Visitor…]}   after each join of a street
//	                             visitors may come to: the kinds it takes there, and who is there now. A server
//	                             without this module never sends it, so a game that has not heard it says nothing.
//	{"t":"visitor","street":"G…","id":7,"name":"Ada","kind":"rube","look":"","clip":"walk","x":812,"y":640,"dir":1}
//	                             with "say" and "item" when it says a line aloud
//	{"t":"visitor_gone","street":"G…","id":7,"kind":"rube","why":"done"}   done: it ended; left: its player went
//	                             (the games play its way out); old: it stood visitorLife
//
// What bounds it, whatever a changed game sends:
//   - the kind, its look, its clip and its line are words of visitorKinds (the game's
//     js/street-visitors.js holds the same lists; tests/street-visitors.test.js compares them). No text of
//     a player's travels: the games hold the words of each line, and a line's item is an item class.
//   - whose visitor it is, and the name on it, are this server's (the socket's own), never the frame's.
//   - one of each kind a player, visitorEvery apart; frames past visitorBurst / visitorPace are dropped,
//     and lines past sayBurst / sayPace lose their line.
//   - only on a street of data/visitors.json (the game's tools/build-realtime-visitors.mjs) and of a kind
//     that street has: never at home, in Hell, in a quest room or an instance, a Juju Bandit only in
//     the Savanna, the Rube not in his banned hubs.
//   - inside the street (its size is in the same table); the Frog may fly frogMargin past its edges.
//   - not between players where either blocks the other (blockedBetween), as the typing mark (hub.go).
//   - gone when its player leaves the street or the game, and after visitorLife (ours) at the latest;
//     the same visitor sends nothing more until its game has ended it.

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed data/visitors.json
var visitorsJSON []byte

const (
	visitorBurst = 16
	visitorPace  = 100 * time.Millisecond
	visitorEvery = 5 * time.Second
	visitorLife  = 15 * time.Minute
	sayBurst     = 3
	sayPace      = 2 * time.Second
	// The Frog comes from 500 px beside and 400 px over its player and leaves 600 px off and 575 px up
	// (npc_yoga_frog.js leave 472-511).
	frogMargin = 800
)

// visitorKind is what one kind may look like, do and say.
type visitorKind struct {
	letter byte    // its letter in data/visitors.json
	margin float64 // px past the street's edges it may be
	looks  map[string]bool
	clips  map[string]bool
	says   map[string]bool
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

var visitorKinds = map[string]*visitorKind{
	"rube": {letter: 'r', looks: map[string]bool{"": true},
		clips: wordSet("spawn_in walk walk_end talk offer_trade offer_accept offer_reject fade_out"),
		says:  wordSet("hello")},
	"juju": {letter: 'j', looks: wordSet("red_blue red_black red_red green_blue green_black green_red yellow_blue yellow_black yellow_red"),
		clips: wordSet("spawn walk walk_end idle1 idle2 swipe shrink"),
		says:  wordSet("offer0 offer1 offer2 offer3 offer4 offer5 offer6 steal0 steal1 steal2 steal3 steal4 steal5 steal6 steal7 quit got")},
	"frog": {letter: 'f', margin: frogMargin, looks: wordSet("blue_box blue_none red_box red_none"),
		clips: wordSet("idle moveStart move moveEnd talk treePoseIn treePose treePoseOut dancerPoseIn dancerPose dancerPoseOut warriorPoseIn warriorPose warriorPoseOut")},
	"smuggler": {letter: 's', looks: wordSet("red_1 red_2 green_1 green_2"),
		clips: wordSet("arriveWithBox arriveNoBox idleWithBox idleNoBox talkWithBox talkNoBox giveBox takeBox exitWithBox exitNoBox")},
}

var visitorItemRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

type visitorStreet struct {
	w, h  float64
	kinds []string // of visitorKinds, sorted
}

var visitorStreets = func() map[string]visitorStreet {
	var t struct {
		Streets map[string]json.RawMessage `json:"streets"`
	}
	if err := json.Unmarshal(visitorsJSON, &t); err != nil || len(t.Streets) == 0 {
		panic("realtime: data/visitors.json: not a street table")
	}
	out := make(map[string]visitorStreet, len(t.Streets))
	for tsid, raw := range t.Streets {
		var row [3]any
		if json.Unmarshal(raw, &row) != nil {
			panic("realtime: data/visitors.json: " + tsid)
		}
		w, _ := row[0].(float64)
		h, _ := row[1].(float64)
		letters, _ := row[2].(string)
		s := visitorStreet{w: w, h: h, kinds: []string{}}
		for name, k := range visitorKinds {
			if strings.IndexByte(letters, k.letter) >= 0 {
				s.kinds = append(s.kinds, name)
			}
		}
		sort.Strings(s.kinds)
		out[tsid] = s
	}
	return out
}()

func (s visitorStreet) has(kind string) bool {
	for _, k := range s.kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// visitor is one on a street, as its player's game last said it.
type visitor struct {
	kind, look, clip string
	x, y             float64
	dir              int
	at               time.Time // when it came
	over             bool      // stood visitorLife: nobody sees it, and its game's frames are dropped
	says             bucket
	stop             func() bool // the visitorLife timer
}

type visitors struct {
	h     *Hub
	of    map[int64]map[string]*visitor
	pace  map[int64]*bucket
	began map[int64]map[string]time.Time // when each kind last came to a player on this street
}

func init() { modules = append(modules, newVisitors) }

func newVisitors(h *Hub) Module {
	return &visitors{h: h, of: map[int64]map[string]*visitor{}, pace: map[int64]*bucket{}, began: map[int64]map[string]time.Time{}}
}

func (m *visitors) Register(r *Registry) {
	r.Handle("visitor", m.say)
	r.Handle("visitor_end", m.end)
	r.OnJoin(m.joined)
	r.OnLeave(func(cl *Client, street string) {
		for kind := range m.of[cl.ID()] {
			m.drop(cl.ID(), street, kind, "left")
		}
		delete(m.of, cl.ID())
		delete(m.began, cl.ID())
	})
	r.OnDisconnect(func(cl *Client) { delete(m.pace, cl.ID()) })
}

func (m *visitors) frame(cl *Client, v *visitor) map[string]any {
	return map[string]any{"t": "visitor", "street": cl.Street(), "id": cl.ID(), "name": cl.Name(), "kind": v.kind, "look": v.look, "clip": v.clip, "x": v.x, "y": v.y, "dir": v.dir}
}

// joined tells an arrival which kinds may come here and which are here now, the first come first.
func (m *visitors) joined(cl *Client) {
	s, ok := visitorStreets[gStreet(cl.Street())]
	if !ok {
		return
	}
	type here struct {
		cl *Client
		v  *visitor
	}
	var all []here
	for _, o := range m.h.StreetLocked(cl.Street()) {
		if o.ID() == cl.ID() || blockedBetween(m.h, cl.ID(), o.ID()) {
			continue
		}
		for _, v := range m.of[o.ID()] {
			if !v.over {
				all = append(all, here{o, v})
			}
		}
	}
	sort.Slice(all, func(a, b int) bool {
		if !all[a].v.at.Equal(all[b].v.at) {
			return all[a].v.at.Before(all[b].v.at)
		}
		if all[a].cl.ID() != all[b].cl.ID() {
			return all[a].cl.ID() < all[b].cl.ID()
		}
		return all[a].v.kind < all[b].v.kind
	})
	list := make([]map[string]any, 0, len(all))
	for _, one := range all {
		list = append(list, m.frame(one.cl, one.v))
	}
	m.h.SendLocked(cl, map[string]any{"t": "visitors", "street": cl.Street(), "kinds": s.kinds, "list": list})
}

// say is the visited player's game telling where its visitor is and what it does.
func (m *visitors) say(cl *Client, frame json.RawMessage) {
	var f struct {
		Kind string   `json:"kind"`
		Look string   `json:"look"`
		Clip string   `json:"clip"`
		X    *float64 `json:"x"`
		Y    *float64 `json:"y"`
		Dir  int      `json:"dir"`
		Say  string   `json:"say"`
		Item string   `json:"item"`
	}
	if json.Unmarshal(frame, &f) != nil || f.X == nil || f.Y == nil {
		return
	}
	s, ok := visitorStreets[gStreet(cl.Street())]
	k := visitorKinds[f.Kind]
	if !ok || k == nil || !s.has(f.Kind) || !k.looks[f.Look] || !k.clips[f.Clip] {
		return
	}
	x, y := coord(f.X), coord(f.Y)
	if x < -k.margin || x > s.w+k.margin || y < -k.margin || y > s.h+k.margin {
		return
	}
	id, now := cl.ID(), m.h.Now()
	pace := m.pace[id]
	if pace == nil {
		pace = &bucket{}
		m.pace[id] = pace
	}
	if !pace.take(now, visitorBurst, visitorPace) {
		return
	}
	v := m.of[id][f.Kind]
	fresh := v == nil
	if fresh {
		if at, was := m.began[id][f.Kind]; was && now.Sub(at) < visitorEvery {
			return
		}
		v = &visitor{kind: f.Kind, at: now}
		if m.of[id] == nil {
			m.of[id] = map[string]*visitor{}
		}
		if m.began[id] == nil {
			m.began[id] = map[string]time.Time{}
		}
		m.of[id][f.Kind] = v
		m.began[id][f.Kind] = now
		v.stop = m.h.After(visitorLife, func() {
			if m.of[id][v.kind] != v || v.over {
				return
			}
			v.over = true
			if o := m.h.ClientLocked(id); o != nil && o.Street() != "" {
				m.gone(id, o.Street(), v.kind, "old")
			}
		})
	}
	if v.over {
		return
	}
	stepped := !fresh && v.look == f.Look && v.clip == f.Clip
	v.look, v.clip, v.x, v.y, v.dir = f.Look, f.Clip, x, y, sign(f.Dir)
	msg := m.frame(cl, v)
	if k.says[f.Say] && v.says.take(now, sayBurst, sayPace) {
		msg["say"] = f.Say
		if visitorItemRe.MatchString(f.Item) {
			msg["item"] = f.Item
		}
		stepped = false
	}
	b, _ := json.Marshal(msg)
	m.h.beginBroadcastLocked()
	for _, o := range m.h.StreetLocked(cl.Street()) {
		if o.ID() == id || blockedBetween(m.h, id, o.ID()) {
			continue
		}
		if stepped {
			m.h.pushEphemeralLocked(o, b) // only a step of its walk: a slow reader may miss it, as "moved"
		} else {
			m.h.pushLocked(o, b)
		}
	}
	m.h.endBroadcastLocked()
}

func (m *visitors) end(cl *Client, frame json.RawMessage) {
	var f struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(frame, &f) == nil && cl.Street() != "" {
		m.drop(cl.ID(), cl.Street(), f.Kind, "done")
	}
}

// drop forgets a player's visitor and tells the street, unless its time was already up.
func (m *visitors) drop(id int64, street, kind, why string) {
	v := m.of[id][kind]
	if v == nil {
		return
	}
	delete(m.of[id], kind)
	v.stop()
	if !v.over {
		m.gone(id, street, kind, why)
	}
}

// gone goes to everyone but its player, blocked or not: one who blocked them meanwhile still draws it.
func (m *visitors) gone(id int64, street, kind, why string) {
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "visitor_gone", "street": street, "id": id, "kind": kind, "why": why}, id)
}
