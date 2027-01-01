package main

// Slow mode, and a hidden line put back (I922, Austin 2026-12-30: "A few Greeters you choose can hide a line
// until you have looked, and slow a channel down for an hour. They cannot delete or ban."). The site decides who
// may (groddle-afternoon-site src/ChatHelpers.php) and says so with its signed call, so no socket message slows
// a channel; this server holds everybody to it, in the game and on the website alike.
//
//	site -> server (signed, teleport.go serviceHandlers):
//	  POST ?call=chat_slow {"rooms":["help","newbie"],"until":1730000000000,"note":true}   until 0: over now
//	        200 {"status":"ok"} | 400 {"status":"bad"}
//	  POST ?call=chat_restore {"room":"global","line":{"lid","id","name","text","at","web","edited"}}
//	        a line a helper hid and the team looked at: back in the room's history, for whoever opens the chat
//	        next (it was taken away by chat_delete, chatdelete.go). 200 {"status":"ok","held":bool} | 400
//
// A slow channel takes one line every chatSlowEvery from each player, replies in its threads too. The team and
// the helpers are not held to it: the site says so in the groups token ("free":1) and in web_say ("free":true).
// Both carry what is slow as well ("slow":"global:1730000000000"), so a restarted server learns it again from
// the first player who comes; what a helper ended since then stays ended.
// A line too soon is refused as any other is: the error "channels" with how long is left; web_say answers
// 429 {"status":"slow_mode","message":"…"}. Every line that is said is kept and logged as ever.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	chatSlowEvery = 30 * time.Second
	chatSlowMost  = time.Hour + time.Minute // the longest the site may ask for (an hour, and its clock)
	chatSlowOn    = "Slow mode is on for up to an hour: one line every 30 seconds each."
	chatSlowOff   = "Slow mode is over."
)

func init() {
	serviceHandlers["chat_slow"] = chatSlowService
	serviceHandlers["chat_restore"] = chatRestoreService
}

type chatSlow struct {
	until map[string]int64           // room -> when it ends (ms)
	ended map[string]int64           // room -> when the site last changed it (s): an older token's word is not taken
	last  map[string]map[int64]int64 // room -> player -> their last line (ms)
}

func newChatSlow() *chatSlow {
	return &chatSlow{until: map[string]int64{}, ended: map[string]int64{}, last: map[string]map[int64]int64{}}
}

// set is the site's word on a room; until in the past ends it.
func (s *chatSlow) set(room string, until, now int64) {
	s.ended[room] = now / 1000
	if until <= now {
		delete(s.until, room)
		delete(s.last, room)
		return
	}
	s.until[room] = until
}

// learn takes what a token or a web_say carries ("global:<ms>,help:<ms>"), signed at iat (s).
func (s *chatSlow) learn(words string, iat, now int64) {
	if words == "" || len(words) > 200 {
		return
	}
	for _, w := range strings.Split(words, ",") {
		room, ms, _ := strings.Cut(w, ":")
		until, err := strconv.ParseInt(ms, 10, 64)
		if err != nil || !chatDeleteRooms[room] || until <= now || until > now+chatSlowMost.Milliseconds() || iat <= s.ended[room] || s.until[room] >= until {
			continue
		}
		s.until[room] = until
	}
}

// wait is how long player id waits before a line in room (0: now), and takes the turn when it is now.
func (s *chatSlow) wait(room string, id, now int64) time.Duration {
	until, ok := s.until[room]
	if !ok {
		return 0
	}
	if until <= now {
		delete(s.until, room)
		delete(s.last, room)
		return 0
	}
	if s.last[room] == nil {
		s.last[room] = map[int64]int64{}
	}
	if left := s.last[room][id] + chatSlowEvery.Milliseconds() - now; left > 0 {
		return time.Duration(left) * time.Millisecond
	}
	s.last[room][id] = now
	return 0
}

// chatSlowText is what a player hears whose line came too soon.
func chatSlowText(left time.Duration) string {
	n := int((left + time.Second - 1) / time.Second)
	s := "s"
	if n == 1 {
		s = ""
	}
	return fmt.Sprintf("Slow mode is on here. You can say your next line in %d second%s.", n, s)
}

// slowWait is what a line of cl's in room waits (0: say it).
func (m *channels) slowWait(cl *Client, room string) time.Duration {
	if w := m.watch[cl.ID()]; w != nil && w.free {
		return 0
	}
	return m.slow.wait(room, cl.ID(), m.h.Now().UnixMilli())
}

func chatSlowService(h *Hub, body []byte) (int, any) {
	var c struct {
		Rooms []string `json:"rooms"`
		Until int64    `json:"until"`
		Note  bool     `json:"note"`
	}
	bad := map[string]string{"status": "bad"}
	if json.Unmarshal(body, &c) != nil || len(c.Rooms) == 0 || len(c.Rooms) > 2 || c.Until < 0 {
		return http.StatusBadRequest, bad
	}
	for _, r := range c.Rooms {
		if !chatDeleteRooms[r] {
			return http.StatusBadRequest, bad
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["channels.self"].(*channels)
	if m == nil {
		return http.StatusServiceUnavailable, bad
	}
	now := h.Now().UnixMilli()
	if c.Until > now+chatSlowMost.Milliseconds() {
		return http.StatusBadRequest, bad
	}
	for _, r := range c.Rooms {
		m.slow.set(r, c.Until, now)
		if c.Note {
			text := chatSlowOff
			if c.Until > now {
				text = chatSlowOn
			}
			m.notice(r, text)
		}
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}

func chatRestoreService(h *Hub, body []byte) (int, any) {
	var c struct {
		Room string   `json:"room"`
		Line chanLine `json:"line"`
	}
	bad := map[string]string{"status": "bad"}
	if json.Unmarshal(body, &c) != nil || !chatDeleteRooms[c.Room] || c.Line.Lid <= 0 || c.Line.ID <= 0 || c.Line.At <= 0 || c.Line.Text == "" || c.Line.Name == "" {
		return http.StatusBadRequest, bad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["channels.self"].(*channels)
	if m == nil {
		return http.StatusServiceUnavailable, bad
	}
	line := chanLine{ID: c.Line.ID, Name: c.Line.Name, Text: c.Line.Text, At: c.Line.At, Lid: c.Line.Lid, Web: c.Line.Web, Edited: c.Line.Edited}
	r := m.rooms[c.Room]
	held := false
	// Only among the lines still held here: older than all of them, the site alone has it.
	if r != nil && len(r.history) > 0 && r.history[0].At <= line.At {
		held = true
		for _, l := range r.history {
			if l.Lid == line.Lid {
				return http.StatusOK, map[string]any{"status": "ok", "held": true}
			}
		}
		i := sort.Search(len(r.history), func(i int) bool { return r.history[i].At > line.At })
		h2 := append(append(append([]chanLine{}, r.history[:i]...), line), r.history[i:]...)
		if over := len(h2) - chanHistory; over > 0 {
			h2 = h2[over:]
		}
		r.history = h2
		m.markHistoryDirty(c.Room)
	}
	return http.StatusOK, map[string]any{"status": "ok", "held": held}
}
