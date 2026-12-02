package main

// A Cubimal set free and a Cubimal named, seen by the street (R3, the #896 follow-up). In GameServerJS
// npc_cubimal_base (line numbers from items/npc_cubimal_chick.js) onConversation 850-862 puts a new
// figure on the location with a poof (createItemStackWithPoof, pc.x + 80, pc.y - 60), and setFree
// 1041-1051 moves it 1000 px up over 1.5 s (apiMoveToXY, setAndBroadcastState('race')): everyone on
// the location saw the poof and the flight. Its goodbye (sendResponse 'set_free', item.js 1060-1066,
// sendBubble with the pc) went to its owner only, as did SPINACHJUMP (pc.announce_sound), so here
// they stay the owner's. Naming (include/animal_naming.js onInputBoxResponse 38-49) said
// 'And they shall call me "<name>"' over the figure to the whole location (sendBubble with no pc,
// location.apiSendMsg, item.js 562-599); the figure is in its owner's pack, so the street sees the
// bubble over its owner.
//
// The owner's game runs its own free and name as before (features/cubimal-race-feature.js) and tells
// the server, which tells the street; like the race message (cubimal_race.go) nothing here is
// decided by the server but who hears it and the name's words.
//
// Client to server:
//
//	{"t":"cubi_free","c":"npc_cubimal_chick","name":"Sprocket","x":592,"y":-120}   a figure set free, where it poofs in
//	{"t":"cubi_named","c":"npc_cubimal_chick","name":"Sprocket"}                    a figure named or renamed
//
// Server to client (to the street but the owner):
//
//	{"t":"cubi_free","owner":7,"name":"Ada","c":"npc_cubimal_chick","label":"Sprocket","x":592,"y":-120}
//	{"t":"cubi_named","owner":7,"name":"Ada","c":"npc_cubimal_chick","label":"Sprocket"}
//	{"t":"error","code":"cubi_free"|"cubi_named","message":"…"}   refused (slow_down, bad figure, not on a street)
//
// The name goes through the Cubimal name's rules and the word filter (cleanCopyName, copytags.go) as
// it goes to the street. Ours: one free and one name a player every cubiFreeGap (the source had no
// limit); a figure set free is put where its owner stands when the game says somewhere else.

import (
	"encoding/json"
	"math"
	"time"
)

const (
	cubiFreeGap = time.Second
	// cubiFreeNear: the poof is beside its owner (80 px ahead, 60 px up); further is put at the owner's feet.
	cubiFreeNear = 200.0
	cubiNameMax  = 32 // CUBIMAL_NAMING.maxLength, npc_cubimal_chick.js onInputBoxResponse 41
)

type cubiFree struct {
	h       *Hub
	labels  map[string]string
	freedAt map[int64]time.Time
	namedAt map[int64]time.Time
}

func init() { modules = append(modules, newCubiFree) }

func newCubiFree(h *Hub) Module {
	var t cubiRaceTable
	if err := json.Unmarshal(cubiBattleJSON, &t); err != nil || len(t.Labels) == 0 {
		panic("realtime: data/cubimal_battle.json has no figure labels (node tools/build-realtime-cubimal-battle.mjs)")
	}
	return &cubiFree{h: h, labels: t.Labels, freedAt: map[int64]time.Time{}, namedAt: map[int64]time.Time{}}
}

func (m *cubiFree) Register(r *Registry) {
	r.Handle("cubi_free", m.free)
	r.Handle("cubi_named", m.named)
	r.OnDisconnect(func(cl *Client) {
		delete(m.freedAt, cl.ID())
		delete(m.namedAt, cl.ID())
	})
}

type cubiFreeMsg struct {
	C    string   `json:"c"`
	Name string   `json:"name"`
	X    *float64 `json:"x"`
	Y    *float64 `json:"y"`
}

// check reads a message and says why it is refused ("" when it is fine), and the figure's label.
func (m *cubiFree) check(cl *Client, frame json.RawMessage, last map[int64]time.Time) (cubiFreeMsg, string, string) {
	var msg cubiFreeMsg
	if json.Unmarshal(frame, &msg) != nil {
		return msg, "", "bad message"
	}
	if cl.Street() == "" {
		return msg, "", "not on a street"
	}
	kind, ok := m.labels[msg.C]
	if !ok {
		return msg, "", "not a Cubimal"
	}
	now := m.h.Now()
	if at, ok := last[cl.ID()]; ok && now.Sub(at) < cubiFreeGap {
		return msg, "", "slow_down"
	}
	last[cl.ID()] = now
	label := cleanCopyName(msg.Name, cubiNameMax)
	if label == "" {
		label = kind
	}
	return msg, label, ""
}

func (m *cubiFree) owner(cl *Client) (int64, string) {
	name := cl.Name()
	if name == "" {
		name = unnamedPlayer
	}
	return cl.ID(), name
}

// free is onConversation's poof and setFree's flight, for the street.
func (m *cubiFree) free(cl *Client, frame json.RawMessage) {
	msg, label, why := m.check(cl, frame, m.freedAt)
	if why != "" {
		m.h.ErrorLocked(cl, "cubi_free", why)
		return
	}
	x, y := cl.Pos()
	if msg.X != nil && msg.Y != nil && math.Abs(*msg.X-x) <= cubiFreeNear && math.Abs(*msg.Y-y) <= cubiFreeNear {
		x, y = *msg.X, *msg.Y
	}
	id, name := m.owner(cl)
	m.h.BroadcastStreetLocked(cl.Street(), map[string]any{"t": "cubi_free", "owner": id, "name": name, "c": msg.C, "label": label,
		"x": math.Round(x), "y": math.Round(y)}, id)
}

// named is animal_naming.js's bubble for the location.
func (m *cubiFree) named(cl *Client, frame json.RawMessage) {
	msg, _, why := m.check(cl, frame, m.namedAt)
	if why != "" {
		m.h.ErrorLocked(cl, "cubi_named", why)
		return
	}
	label := cleanCopyName(msg.Name, cubiNameMax)
	if label == "" {
		m.h.ErrorLocked(cl, "cubi_named", "no name")
		return
	}
	id, name := m.owner(cl)
	m.h.BroadcastStreetLocked(cl.Street(), map[string]any{"t": "cubi_named", "owner": id, "name": name, "c": msg.C, "label": label}, id)
}
