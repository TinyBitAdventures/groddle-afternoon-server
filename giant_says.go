package main

import (
	"encoding/json"
	"log"
	"math"
	"net/http"
	"regexp"
	"time"
)

// Speak as a Giant (I928): an administrator picks one of the 11 Giants and a few words, and everyone
// online sees the Giant's screen once what they are doing is over. Only the site can ask for it, with a
// signed call: POST /ws?call=giant_says (groddle-afternoon-site src/AdminGiantSays.php, administrators
// only). No socket message does it, so a game page that sends one gets bad_frame.

const (
	// giantSaysGap is the least time between two messages, whichever Giant speaks.
	giantSaysGap = 10 * time.Minute
	// giantSaysMax caps the words, in characters (the site's AdminGiantSays::MAX says the same).
	giantSaysMax = 140
)

// giantNames are the Giants as the game writes them (js/giant-love.js GIANT_SCREEN): Ti's page says Tii.
var giantNames = map[string]string{
	"alph": "Alph", "cosma": "Cosma", "friendly": "Friendly", "grendaline": "Grendaline",
	"humbaba": "Humbaba", "lem": "Lem", "mab": "Mab", "pot": "Pot", "spriggan": "Spriggan",
	"ti": "Tii", "zille": "Zille",
}

var giantSaysIDRe = regexp.MustCompile(`^gs-[0-9a-f]{16}$`)

func init() {
	modules = append(modules, func(h *Hub) Module { return &giantSays{h: h} })
	serviceHandlers["giant_says"] = adminGiantSays
}

type giantSays struct {
	h    *Hub
	last time.Time // when a Giant last spoke, guarded by h.mu
	id   string    // that message, so a call the site sends twice reaches nobody twice
	sent int       // how many pages it went to
}

func (m *giantSays) Register(r *Registry) { r.Provide("giant_says.self", m) }

// wait is how many whole seconds until a Giant may speak again.
func (m *giantSays) wait(now time.Time) int {
	if m.last.IsZero() {
		return 0
	}
	return max(0, int(math.Ceil((giantSaysGap - now.Sub(m.last)).Seconds())))
}

// adminGiantSays answers { op: "status" } with who is online and the wait left, and
// { op: "say", id, giant, text } by sending the words to every game page and one line to Global Chat.
// With nobody online nothing is sent and the wait does not start.
func adminGiantSays(h *Hub, body []byte) (int, any) {
	bad := func() (int, any) { return http.StatusBadRequest, map[string]string{"status": "bad"} }
	var c struct {
		Op    string `json:"op"`
		ID    string `json:"id"`
		Giant string `json:"giant"`
		Text  string `json:"text"`
	}
	if json.Unmarshal(body, &c) != nil {
		return bad()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.ProvidedLocked("giant_says.self").(*giantSays)
	if m == nil {
		return http.StatusInternalServerError, map[string]string{"status": "bad"}
	}
	now := h.Now()
	targets := make([]*Client, 0, len(h.clients))
	for _, cl := range h.clients {
		if !cl.web && !cl.closed {
			targets = append(targets, cl)
		}
	}
	if c.Op == "status" {
		return http.StatusOK, map[string]any{"status": "ok", "players": len(targets), "wait": m.wait(now)}
	}
	name := giantNames[c.Giant]
	text := cleanLine(c.Text)
	if c.Op != "say" || name == "" || text == "" || len([]rune(text)) > giantSaysMax || !giantSaysIDRe.MatchString(c.ID) {
		return bad()
	}
	if c.ID == m.id {
		return http.StatusOK, map[string]any{"status": "sent", "players": m.sent, "wait": m.wait(now)}
	}
	if w := m.wait(now); w > 0 {
		return http.StatusOK, map[string]any{"status": "wait", "wait": w}
	}
	if len(targets) == 0 {
		return http.StatusOK, map[string]any{"status": "nobody", "players": 0}
	}
	m.last, m.id, m.sent = now, c.ID, len(targets)
	b, _ := json.Marshal(map[string]any{"t": "giant_says", "id": c.ID, "giant": c.Giant, "text": text, "at": now.UnixMilli()})
	h.beginBroadcastLocked()
	for _, cl := range targets {
		h.pushLocked(cl, b)
	}
	h.endBroadcastLocked()
	if post, _ := h.ProvidedLocked("channels.notice").(func(string, string)); post != nil {
		post("global", name+" says: "+text)
	}
	log.Printf("giant says: an administrator spoke as %s (%s, %d characters) to %d online", name, c.ID, len([]rune(text)), len(targets))
	return http.StatusOK, map[string]any{"status": "sent", "players": len(targets), "wait": m.wait(now)}
}
