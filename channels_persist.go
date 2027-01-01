package main

// The channels' history file (#1613: "all of global chat disappeared" when a deploy restarted the
// server, 2026-12-20). The game clears a channel's lines on a reconnect and fills them from the
// channel_joined history, which a restart used to leave empty. -channels-file (default
// realtime-channels.json beside -secret-file; off: memory only) keeps the last chanHistory lines of
// each channel room (chanRooms: global, help, newbie, trade, greeters), never a group's chat, a
// party's or an IM. It is the whole state, written through writeStateSoon (statewrite.go) within
// chanHistorySaveEvery of a change, at once after a moderator deletes or purges lines (chatdelete.go,
// moderation.go: a line taken away is never brought back by a restart), and when the server stops.
//
// Each line keeps its lid, so reactions and thread replies to a line from before the restart still
// find it (threads.go known reads the history). The line's reactions are saved with it ("r", all of
// them, as the reactions module holds them) and handed back to the reactions module (reactions.go
// m.lines) the first time the history is read, so they show and take new reactions without asking the
// site. Thread summaries are not kept (threads.go holds them in memory; the site keeps every reply).
// On load a line older than chanHistoryKeepFor (the chat log's default retention, chatlog.go) is
// dropped, as is anything that is not a channel room or not a line the server could have said.

import (
	"bytes"
	"encoding/json"
	"flag"
	"log"
	"sort"
	"testing"
	"time"
)

const (
	chanHistorySaveEvery = 5 * time.Second
	chanHistoryKeepFor   = 0 // keep channel history regardless of age (0 = no age cutoff)
)

var chanHistoryFileFlag = flag.String("channels-file", "", "file that keeps each chat channel's last lines across a restart (default: realtime-channels.json beside -secret-file; off: memory only)")

// chanHistoryFileForTest lets a test give the module a state file; under go test the flag is ignored.
var chanHistoryFileForTest string

type chanHistoryFile struct {
	V     int                   `json:"v"`
	Rooms map[string][]chanLine `json:"rooms"` // each line's R is all its reactions here
}

// initHistory reads the state file into the channel rooms and, outside go test, saves on a timer.
func (m *channels) initHistory() {
	m.histPath = statePath(chanHistoryFileForTest, chanHistoryFileFlag, "realtime-channels.json")
	if m.histPath == "" {
		return
	}
	if err := m.loadHistory(); err != nil {
		log.Printf("channels %s: %v (channel history is kept in memory only)", m.histPath, err)
		m.histPath = ""
		return
	}
	if !testing.Testing() {
		var tick func()
		tick = func() {
			m.saveHistoryIfDirty()
			m.h.After(chanHistorySaveEvery, tick)
		}
		m.h.After(chanHistorySaveEvery, tick)
	}
}

func (m *channels) loadHistory() error {
	var f chanHistoryFile
	ok, err := readStateFile("channels", m.histPath, &f)
	if err != nil || !ok {
		return err
	}
	var cut int64
	if chanHistoryKeepFor > 0 {
		cut = m.h.Now().Add(-chanHistoryKeepFor).UnixMilli()
	}
	n := 0
	for room, lines := range f.Rooms {
		if !chanRooms[room] {
			continue
		}
		seen := map[int64]bool{}
		var kept []chanLine
		for _, l := range lines {
			// A player's line has its speaker and lid; the server's own note has neither.
			if (cut > 0 && l.At < cut) || l.Text == "" || (l.Note && (l.ID != 0 || l.Lid != 0)) || (!l.Note && (l.ID <= 0 || l.Lid <= 0)) || (l.Lid > 0 && seen[l.Lid]) {
				continue
			}
			if l.Lid > 0 {
				seen[l.Lid] = true
				if m.histRx == nil {
					m.histRx = map[int64]chanHistoryRx{}
				}
				m.histRx[l.Lid] = chanHistoryRx{room: room, author: l.ID, at: l.At, r: cleanSavedReactions(l.R)}
			}
			l.R, l.Th = nil, nil
			kept = append(kept, l)
		}
		if over := len(kept) - chanHistory; over > 0 {
			kept = kept[over:]
		}
		if len(kept) == 0 {
			continue
		}
		m.rooms[room] = &chanRoom{members: map[int64]bool{}, history: kept}
		n += len(kept)
	}
	m.histSaved, _ = m.historyBytes()
	log.Printf("channels %s: %d lines", m.histPath, n)
	return nil
}

// chanHistoryRx is a saved line waiting to be handed to the reactions module.
type chanHistoryRx struct {
	room   string
	author int64
	at     int64
	r      reactions
}

// cleanSavedReactions keeps the saved reactions the game still has, each with its players.
func cleanSavedReactions(rs []reaction) reactions {
	var out reactions
	for _, r := range rs {
		if !validReaction(r.E) {
			continue
		}
		var by []reactBy
		for _, b := range r.By {
			if b.ID > 0 {
				by = append(by, b)
			}
		}
		if len(by) > 0 {
			out = append(out, reaction{E: r.E, By: by})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return reactionOrder(out[i].E) < reactionOrder(out[j].E) })
	return out
}

// adoptHistory hands the loaded lines to the reactions module once (a line it already holds, one
// reacted to since through the site, stays as it is), and keeps its next line id past theirs.
func (m *channels) adoptHistory() {
	if m.histRx == nil {
		return
	}
	rx, _ := m.h.ProvidedLocked("reactions.self").(*reacts)
	if rx == nil {
		return
	}
	pending := m.histRx
	m.histRx = nil
	touched := map[string]bool{}
	for lid, p := range pending {
		if lid > rx.seq {
			rx.seq = lid
		}
		if rx.lines[lid] != nil || !m.holds(p.room, lid) {
			continue
		}
		rx.lines[lid] = &reactLine{kind: "channel", where: p.room, author: p.author, at: timeOf(p.at), r: p.r}
		key := "channel:" + p.room
		rx.places[key] = append(rx.places[key], lid)
		touched[key] = true
	}
	for key := range touched {
		ids := rx.places[key]
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for len(ids) > reactKeep {
			delete(rx.lines, ids[0])
			ids = ids[1:]
		}
		rx.places[key] = ids
	}
	rx.prune(true)
}

// holds: room's history still has line lid (not deleted or purged since the load).
func (m *channels) holds(room string, lid int64) bool {
	if r := m.rooms[room]; r != nil {
		for _, l := range r.history {
			if l.Lid == lid {
				return true
			}
		}
	}
	return false
}

// historyBytes is the state file's content now: every channel room's lines with all their reactions.
func (m *channels) historyBytes() ([]byte, error) {
	f := chanHistoryFile{V: 1, Rooms: map[string][]chanLine{}}
	rx, _ := m.h.ProvidedLocked("reactions.self").(*reacts)
	for room, r := range m.rooms {
		if !chanRooms[room] || len(r.history) == 0 {
			continue
		}
		lines := make([]chanLine, 0, len(r.history))
		for _, l := range r.history {
			l.R, l.Th = nil, nil
			if l.Lid > 0 {
				if rx != nil && rx.lines[l.Lid] != nil {
					l.R = rx.lines[l.Lid].r
				} else if p, ok := m.histRx[l.Lid]; ok {
					l.R = p.r
				}
			}
			lines = append(lines, l)
		}
		f.Rooms[room] = lines
	}
	return json.Marshal(f)
}

// markHistoryDirty notes that a persisted channel room's lines or reactions changed.
func (m *channels) markHistoryDirty(room string) {
	if chanRooms[room] {
		m.histDirty = true
	}
}

// markChannelHistoryDirtyLocked notifies the channels module when another module mutates a
// channel room's persisted history or reactions.
func (h *Hub) markChannelHistoryDirtyLocked(room string) {
	if ch, _ := h.provided["channels.self"].(*channels); ch != nil {
		ch.markHistoryDirty(room)
	}
}

// saveHistoryIfDirty skips marshaling on the 5 s timer when no channel room changed.
func (m *channels) saveHistoryIfDirty() bool {
	if m.histPath == "" || !m.histDirty {
		return true
	}
	return m.saveHistory()
}

// saveHistory writes the channels' lines when they changed since the last save; false when it could not.
func (m *channels) saveHistory() bool {
	if m.histPath == "" {
		return true
	}
	m.adoptHistory()
	b, err := m.historyBytes()
	if err == nil && bytes.Equal(b, m.histSaved) {
		m.histDirty = false
		return true
	}
	if err == nil {
		err = writeStateSoon(m.histPath, b)
	}
	if err != nil {
		log.Printf("channels %s: %v", m.histPath, err)
		return false
	}
	m.histSaved = b
	m.histDirty = false
	return true
}

// saveChannelHistoryLocked writes the channels' lines now (chatdelete.go, moderation.go: a line a
// moderator took away must not come back with a restart).
func (h *Hub) saveChannelHistoryLocked() {
	if ch, _ := h.provided["channels.self"].(*channels); ch != nil {
		ch.saveHistory()
	}
}
