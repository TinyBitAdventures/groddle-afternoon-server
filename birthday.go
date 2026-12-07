package main

// The birthday party (ours, Austin 2026-12-07): a one-time event an administrator runs from the
// console (groddle-afternoon-site src/AdminBirthday.php, manage_options only) for a player's
// birthday. It is a Party Space instance (party_spaces.go): one shared street PARTY_<ID>, drawn by
// the game as the birthday room (js/birthday-party.js, the Interrogation room's shell), with one
// clock (10 minutes unless the console picks 5, 15 or 30), a warning at one minute (and at five
// when the party is longer than that), and the end that puts everyone out.
// Glitch had no "summon everyone" (GSJS admin.js has broadcastGodMessage and per-player
// teleports, players/inc_admin.js adminTeleport); this is ours.
//
// Austin's rules (2026-12-07):
//   - Capture, not an offer: at the start every connected player is sent into the event
//     (bday_event capture:true), and while it runs anyone who connects is too, so a sign-in
//     arrives inside instead of on their saved street. The page follows: it goes in at once, or
//     as soon as it can travel (a player in the tutorial is never taken; one in a race, a game, a
//     quest room or another instance is taken when that ends, so nothing they were doing is lost).
//   - Leave (bday_leave: the room's door or Leave party) any time: they go back where they came
//     from and are out for good. This server keeps who left (the state file), so a reload or a
//     reconnect during the event leaves them out, and the street's gate refuses them.
//   - At the end everyone in it goes back where they came from (the page keeps that spot).
//   - The gifts table: each player takes each gift once. A take is this server's call to the
//     site's ledger (POST groddle/v1/ledger/event-gift, signed, idempotent by its op, which is
//     made from the event, the player and the class), and the gift arrives as an admin_give (the
//     console's give path: settled in the ledger, applied once by op, caught up on the next load).
//
// Site to server (signed, teleport.go serviceHandlers):
//
//	birthday_start {"name":"Flask","message":"…","gifts":[{"c":"pumpkin_pie","n":1}],"by":"Austin","minutes":10}
//	               200 {"status":"started","event":View,"captured":3} | {"status":"going","event":View}
//	birthday_end   {}  200 {"status":"ended"} | {"status":"none"}
//	birthday       {}  200 {"status":"ok","event":View|null,"inside":2,"guests":["Ada","Bo"],"left":1}
//
// Client to server:
//
//	{"t":"bday_leave"}
//	{"t":"bday_gift","c":"pumpkin_pie"}
//	{"t":"bday_sync"}                 a page that kept an event in its save asks how it stands
//	{"t":"bday_dev","expire_in":20}   QA only, GRODDLE_BDAY_DEV=1
//
// Server to client:
//
//	{"t":"bday_event","event":View|null,"capture":true,"left":false,"taken":["…"],"why":"started|connect|left|ended|warning"}
//	{"t":"bday_gift_refused","c":"…","why":"taken|gift|room|left|over|slow|ledger","text":"…"}
//	{"t":"admin_give","op":"admin-give-<16 hex>","items":[{"c":"…","n":1}],"currants":0,"text":"You took …"}
//
// View is {"id","street":"PARTY_<ID>","name","message","gifts":[{c,n}],"by","minutes","left_ms","warned":[300,60]}.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

const (
	bdayDuration   = 10 * time.Minute
	bdayNameMax    = 32
	bdayMessageMax = 140
	bdayGiftsMax   = 12
	bdayGiftEach   = 5

	ledgerRouteEventGift = "/groddle/v1/ledger/event-gift"

	bdayTextWarning5 = "The party ends in 5 minutes."
	bdayTextWarning1 = "The party ends in 1 minute."
	bdayTextLeft     = "You've already left the party. We hope you had a lovely time!"
	bdayTextTaken    = "You already took one. Leave some joy for the others!"
	bdayTextLedger   = "That did not go through. Try again in a moment."
)

var (
	bdayFileFlag    = flag.String("birthday-file", "", "file that keeps the running birthday party and who left it (default: realtime-birthday.json beside -secret-file; off: memory only)")
	bdayFileForTest string
	bdayWarnings    = []time.Duration{5 * time.Minute, time.Minute}
	bdayClassRe     = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
)

type bdayGift struct {
	C string `json:"c"`
	N int    `json:"n"`
}

type bdayEvent struct {
	ID      string     `json:"id"`
	Street  string     `json:"street"`
	Name    string     `json:"name"`
	Message string     `json:"message"`
	Gifts   []bdayGift `json:"gifts"`
	By      string     `json:"by"`
	Minutes int        `json:"minutes"`
	Expires time.Time  `json:"expires"`
	Warned  []int      `json:"warned"`
	// Left: who went out (never captured again); Taken: each player's gifts.
	Left  map[int64]bool            `json:"left"`
	Taken map[int64]map[string]bool `json:"taken"`
}

// bdayLedger is the site's ledger as the gifts table uses it (httpLedger; tests fake it).
type bdayLedger interface {
	call(route string, payload any) ledgerAnswer
}

type birthday struct {
	h       *Hub
	path    string
	ev      *bdayEvent
	timers  []func() bool
	pending map[int64]map[string]bool
	asks    map[int64]*bucket
	ledger  bdayLedger // nil: the server's word (-trade-ledger off)
	spawn   func(func())
	dev     bool
}

func init() {
	modules = append(modules, newBirthday)
	serviceHandlers["birthday_start"] = bdayStartService
	serviceHandlers["birthday_end"] = bdayEndService
	serviceHandlers["birthday"] = bdayStatusService
}

func newBirthday(h *Hub) Module {
	m := &birthday{h: h, pending: map[int64]map[string]bool{}, asks: map[int64]*bucket{}, spawn: func(fn func()) { go fn() }, dev: os.Getenv("GRODDLE_BDAY_DEV") == "1"}
	m.path = statePath(bdayFileForTest, bdayFileFlag, "realtime-birthday.json")
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.ledger = l
			}
		}
	}
	if m.path != "" {
		var file struct {
			Event *bdayEvent `json:"event"`
		}
		if ok, err := readStateFile("birthday", m.path, &file); err != nil {
			log.Printf("birthday %s: %v (kept in memory only)", m.path, err)
			m.path = ""
		} else if ok && file.Event != nil && file.Event.Expires.After(h.now()) {
			m.ev = file.Event
			m.fill()
		}
	}
	return m
}

func (m *birthday) Register(r *Registry) {
	r.Provide("birthday.self", m)
	r.Provide("birthday.owns", func(street string) bool { return m.ev != nil && street == m.ev.Street })
	r.Handle("bday_leave", m.leave)
	r.Handle("bday_gift", m.gift)
	// bday_sync: a page that kept an event in its save asks how it stands (none: it ended meanwhile).
	r.Handle("bday_sync", func(cl *Client, _ json.RawMessage) { m.tell(cl, "sync") })
	if m.dev {
		r.Handle("bday_dev", m.devExpire)
	}
	r.GateJoin(m.gate)
	r.OnConnect(m.connected)
	if m.ev != nil {
		m.schedule()
	}
}

func (m *birthday) fill() {
	if m.ev.Left == nil {
		m.ev.Left = map[int64]bool{}
	}
	if m.ev.Taken == nil {
		m.ev.Taken = map[int64]map[string]bool{}
	}
}

// —— Words ——

// bdayClean is a dedication field as shown: controls and markup characters dropped, spaces folded,
// at most max characters (the game's js/birthday-party.js cleanText, the site's AdminBirthday::clean).
func bdayClean(s string, max int) string {
	var b strings.Builder
	space := false
	n := 0
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r' || unicode.IsSpace(r):
			space = b.Len() > 0
			continue
		case unicode.IsControl(r), r >= 0x200b && r <= 0x200f, r >= 0x2028 && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			continue
		case strings.ContainsRune("<>&\"`\\", r):
			continue
		}
		if n >= max {
			break
		}
		if space {
			b.WriteRune(' ')
			n++
			space = false
			if n >= max {
				break
			}
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func bdayCleanGifts(list []bdayGift) []bdayGift {
	out := []bdayGift{}
	seen := map[string]bool{}
	for _, g := range list {
		if !bdayClassRe.MatchString(g.C) || seen[g.C] {
			continue
		}
		seen[g.C] = true
		out = append(out, bdayGift{C: g.C, N: min(bdayGiftEach, max(1, g.N))})
		if len(out) >= bdayGiftsMax {
			break
		}
	}
	return out
}

// —— Views and sending ——

func (m *birthday) view() map[string]any {
	ev := m.ev
	left := ev.Expires.Sub(m.h.Now())
	if left < 0 {
		left = 0
	}
	warned := ev.Warned
	if warned == nil {
		warned = []int{}
	}
	return map[string]any{"id": ev.ID, "street": ev.Street, "name": ev.Name, "message": ev.Message, "gifts": ev.Gifts,
		"by": ev.By, "minutes": ev.Minutes, "left_ms": left.Milliseconds(), "warned": warned}
}

// tell is bday_event to one player: the event as they stand in it (captured unless they left).
func (m *birthday) tell(cl *Client, why string) {
	if m.ev == nil {
		m.h.SendLocked(cl, map[string]any{"t": "bday_event", "event": nil, "why": why})
		return
	}
	id := cl.ID()
	taken := []string{}
	for c := range m.ev.Taken[id] {
		taken = append(taken, c)
	}
	sort.Strings(taken)
	left := m.ev.Left[id]
	m.h.SendLocked(cl, map[string]any{"t": "bday_event", "event": m.view(), "capture": !left, "left": left, "taken": taken, "why": why})
}

func (m *birthday) tellAll(why string) int {
	n := 0
	for _, cl := range m.h.clients {
		if cl == nil || cl.closed {
			continue
		}
		m.tell(cl, why)
		if m.ev != nil && !m.ev.Left[cl.ID()] {
			n++
		}
	}
	return n
}

// —— Lifecycle ——

func (m *birthday) start(name, message, by string, gifts []bdayGift, minutes int) (map[string]any, bool) {
	if m.ev != nil {
		return map[string]any{"status": "going", "event": m.view()}, false
	}
	dur := bdayDuration
	if bdayLengthOK(minutes) {
		dur = time.Duration(minutes) * time.Minute
	}
	b := make([]byte, 8)
	rand.Read(b)
	id := hex.EncodeToString(b)
	m.ev = &bdayEvent{ID: id, Street: partySpaceStreet + strings.ToUpper(id), Name: name, Message: message, Gifts: gifts, By: by,
		Minutes: int(dur / time.Minute), Expires: m.h.Now().Add(dur)}
	m.fill()
	m.schedule()
	n := m.tellAll("started")
	log.Printf("birthday %s: %s started %s's party (%d gifts, %s); %d captured", m.ev.Street, by, name, len(gifts), dur, n)
	m.save()
	return map[string]any{"status": "started", "event": m.view(), "captured": n}, true
}

func (m *birthday) schedule() {
	m.stopTimers()
	ev := m.ev
	left := ev.Expires.Sub(m.h.Now())
	for _, w := range bdayWarnings {
		secs := int(w / time.Second)
		// The five-minute warning is for a party longer than five minutes (a 5-minute one starts there).
		if left <= w || containsInt(ev.Warned, secs) || (ev.Minutes > 0 && w >= time.Duration(ev.Minutes)*time.Minute) {
			continue
		}
		m.timers = append(m.timers, m.h.After(left-w, func() {
			if m.ev != ev {
				return
			}
			ev.Warned = append(ev.Warned, secs)
			m.warn(secs)
			m.save()
		}))
	}
	m.timers = append(m.timers, m.h.After(max(0, left), func() {
		if m.ev == ev {
			m.end("ended")
		}
	}))
}

func (m *birthday) stopTimers() {
	for _, stop := range m.timers {
		stop()
	}
	m.timers = nil
}

func (m *birthday) warn(secs int) {
	text := bdayTextWarning5
	if secs <= 60 {
		text = bdayTextWarning1
	}
	for _, cl := range m.h.StreetLocked(m.ev.Street) {
		m.h.SendLocked(cl, map[string]any{"t": "bday_event", "event": m.view(), "capture": false, "left": false, "taken": m.takenOf(cl.ID()), "why": "warning", "text": text})
	}
}

// end is the Party Space end (delete_space): everyone is told, everyone in it is put out.
func (m *birthday) end(why string) {
	ev := m.ev
	if ev == nil {
		return
	}
	m.stopTimers()
	m.ev = nil
	in := m.h.StreetLocked(ev.Street)
	for _, cl := range m.h.clients {
		if cl != nil && !cl.closed {
			m.h.SendLocked(cl, map[string]any{"t": "bday_event", "event": nil, "why": why})
		}
	}
	for _, o := range in {
		m.h.leaveLocked(o)
	}
	log.Printf("birthday %s: %s (%d in the room, %d left early)", ev.Street, why, len(in), len(ev.Left))
	m.save()
}

func (m *birthday) takenOf(id int64) []string {
	out := []string{}
	if m.ev != nil {
		for c := range m.ev.Taken[id] {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

// —— Hooks ——

// connected: a sign-in or a reconnect during the event is captured (unless they left).
func (m *birthday) connected(cl *Client) {
	if m.ev != nil {
		m.tell(cl, "connect")
	}
}

// gate keeps the event's street to players who have not left it.
func (m *birthday) gate(cl *Client, street string) (bool, string, string) {
	if m.ev == nil || street != m.ev.Street {
		return true, "", ""
	}
	if m.ev.Left[cl.ID()] {
		return false, "bday_left", bdayTextLeft
	}
	return true, "", ""
}

func (m *birthday) leave(cl *Client, _ json.RawMessage) {
	if m.ev == nil {
		m.tell(cl, "ended")
		return
	}
	id := cl.ID()
	if !m.ev.Left[id] {
		m.ev.Left[id] = true
		log.Printf("birthday %s: %s (%d) left", m.ev.Street, cl.Name(), id)
		m.save()
	}
	if cl.Street() == m.ev.Street {
		m.h.leaveLocked(cl)
	}
	m.tell(cl, "left")
}

func (m *birthday) refuseGift(cl *Client, c, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "bday_gift_refused", "c": c, "why": why, "text": text})
}

// bdayGiftOp is a take's ledger op: one per event, player and class, so the site gives it once.
func bdayGiftOp(event string, id int64, c string) string {
	sum := sha256.Sum256([]byte("groddle-birthday-gift/1|" + event + "|" + strconv.FormatInt(id, 10) + "|" + c))
	return "admin-give-" + hex.EncodeToString(sum[:8])
}

func (m *birthday) gift(cl *Client, frame json.RawMessage) {
	var msg struct {
		C string `json:"c"`
	}
	if json.Unmarshal(frame, &msg) != nil || !bdayClassRe.MatchString(msg.C) {
		m.h.ErrorLocked(cl, "bad_bday_gift", "No gift named")
		return
	}
	c := msg.C
	id := cl.ID()
	ev := m.ev
	switch {
	case ev == nil:
		m.refuseGift(cl, c, "over", "")
		return
	case ev.Left[id]:
		m.refuseGift(cl, c, "left", bdayTextLeft)
		return
	case cl.Street() != ev.Street:
		m.refuseGift(cl, c, "room", "")
		return
	case ev.Taken[id][c] || m.pending[id][c]:
		m.refuseGift(cl, c, "taken", bdayTextTaken)
		return
	}
	var row *bdayGift
	for i := range ev.Gifts {
		if ev.Gifts[i].C == c {
			row = &ev.Gifts[i]
		}
	}
	if row == nil {
		m.refuseGift(cl, c, "gift", "")
		return
	}
	b := m.asks[id]
	if b == nil {
		b = &bucket{}
		m.asks[id] = b
	}
	if !b.take(m.h.Now(), 6, time.Second) {
		m.refuseGift(cl, c, "slow", "")
		return
	}
	if m.pending[id] == nil {
		m.pending[id] = map[string]bool{}
	}
	m.pending[id][c] = true
	op := bdayGiftOp(ev.ID, id, c)
	n := row.N
	done := func(a ledgerAnswer) {
		delete(m.pending[id], c)
		if a.Status != "settled" {
			if to := m.h.ClientLocked(id); to != nil {
				m.refuseGift(to, c, "ledger", bdayTextLedger)
			}
			return
		}
		if m.ev == ev {
			if ev.Taken[id] == nil {
				ev.Taken[id] = map[string]bool{}
			}
			ev.Taken[id][c] = true
			m.save()
		}
		if to := m.h.ClientLocked(id); to != nil {
			m.h.SendLocked(to, map[string]any{"t": "admin_give", "op": op, "items": []map[string]any{{"c": c, "n": n}}, "currants": 0,
				"text": "You took a gift from " + ev.Name + "'s birthday table."})
			m.tell(to, "gift")
		}
	}
	if m.ledger == nil {
		done(ledgerAnswer{Status: "settled"})
		return
	}
	site := m.ledger
	m.spawn(func() {
		a := site.call(ledgerRouteEventGift, map[string]any{"op": op, "id": id, "event": ev.ID, "c": c, "n": n})
		m.h.After(0, func() { done(a) })
	})
}

func (m *birthday) devExpire(cl *Client, frame json.RawMessage) {
	var msg struct {
		ExpireIn int `json:"expire_in"`
	}
	if m.ev == nil || json.Unmarshal(frame, &msg) != nil || msg.ExpireIn <= 0 {
		return
	}
	m.ev.Expires = m.h.Now().Add(time.Duration(msg.ExpireIn) * time.Second)
	m.ev.Warned = nil
	m.schedule()
	m.tellAll("dev")
}

// —— State file ——

func (m *birthday) save() {
	if m.path == "" {
		return
	}
	b, _ := json.Marshal(map[string]any{"event": m.ev})
	if err := writeStateSoon(m.path, b); err != nil {
		log.Printf("birthday %s: %v", m.path, err)
	}
}

// —— Service calls ——

func (h *Hub) birthdayOf() *birthday {
	m, _ := h.provided["birthday.self"].(*birthday)
	return m
}

func bdayStartService(h *Hub, body []byte) (int, any) {
	var c struct {
		Name    string     `json:"name"`
		Message string     `json:"message"`
		By      string     `json:"by"`
		Gifts   []bdayGift `json:"gifts"`
		Minutes int        `json:"minutes"`
	}
	if json.Unmarshal(body, &c) != nil {
		return http.StatusBadRequest, adminBad
	}
	name := bdayClean(c.Name, bdayNameMax)
	if name == "" || c.Minutes < 0 {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.birthdayOf()
	if m == nil {
		return http.StatusBadRequest, adminBad
	}
	out, _ := m.start(name, bdayClean(c.Message, bdayMessageMax), bdayClean(c.By, 60), bdayCleanGifts(c.Gifts), c.Minutes)
	return http.StatusOK, out
}

func bdayEndService(h *Hub, body []byte) (int, any) {
	if !json.Valid(body) {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.birthdayOf()
	if m == nil || m.ev == nil {
		return http.StatusOK, statusOf("none")
	}
	m.end("closed")
	return http.StatusOK, statusOf("ended")
}

func bdayStatusService(h *Hub, body []byte) (int, any) {
	if !json.Valid(body) {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.birthdayOf()
	if m == nil || m.ev == nil {
		return http.StatusOK, map[string]any{"status": "ok", "event": nil}
	}
	room := h.StreetLocked(m.ev.Street)
	guests := make([]string, 0, len(room))
	for _, cl := range room {
		guests = append(guests, cl.Name())
	}
	sort.Strings(guests)
	return http.StatusOK, map[string]any{"status": "ok", "event": m.view(), "inside": len(room), "guests": guests, "left": len(m.ev.Left)}
}

// bdayLengths: the console's choices (minutes); anything else is the 10-minute default.
var bdayLengths = []int{5, 10, 15, 30}

func bdayLengthOK(minutes int) bool {
	return containsInt(bdayLengths, minutes)
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
