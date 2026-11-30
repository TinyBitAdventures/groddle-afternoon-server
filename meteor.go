package main

// Meteor showers and lone shooting stars in the night sky (Austin 2026-11-27; the game's
// js/meteor-shower.js and features/meteor-shower-feature.js). Ours: Glitch had neither (the game's
// inventions register, meteor-shower).
//
// One shower a Glitch night (Austin 2026-11-28, in chat: "once randomly per Glitch night"): night n
// is the one that starts on game day n's evening. Its shower is picked from n alone (meteorNightly:
// a hash of n gives the start, the length and the seed), so the game's solo pages pick the very same
// one (js/meteor-shower.js nightlyMeteor) and a restart neither skips nor doubles it. It starts on a
// whole game minute from 21:30 to 4:00 on Ur's clock (meteorNightFrom, meteorNightSpan: never in the
// sky's first or last quarter hour of full night, 21:15 to 4:45, and a 4 real minute shower ends by
// 4:24), and one game hour (10 real minutes, meteorWarnLead) before it starts the event goes to
// every game online, which also answers meteor_sync from then until the shower is over. The game
// shows the night's own shower without a word (Austin 2026-11-29: it comes quietly, no warning line). The timer (wake) is armed by the first
// player online and after each night's frame.
//
// An administrator can still start one by hand from the site's console (groddle-afternoon-site
// src/AdminSky.php), which makes the signed call meteor (admin.go's X-Groddle-Service, POST
// /ws?call=meteor). A hand-started shower that starts in the same night's sky (17:15 to 8:15, when
// the clock's sky shows streaks at all; meteorInNightSky) before that night's own one takes its
// place: the night's random one is off ("replaced"). Stop on the night's own one turns it off for
// the night ("stopped"). A lone star never changes the night's shower. That one fact (the night
// turned off and why) is the only state kept (-meteor-file), so a restart in that night does not
// bring it back; a hand-started event itself is kept in memory only (a restart ends it).
//
// The server picks a hand-started event's seed and length and sends it to every game socket
// online; each game draws the same streaks from the seed at the same moment on this server's clock
// (the frame carries now). One event at a time (a hand-started one while it runs, else the night's
// from its warning to its end), and a game asks for it as it comes online (meteor_sync), so a player
// who connects mid-shower joins it in progress, and one who connects in the two minutes before a
// hinted shower gets the hint too.
//
//	meteor {"op":"shower","lead":0|120}   200 {"status":"started","event":Event,"players":n} | {"status":"busy","event":Event}
//	meteor {"op":"star"}                  200 the same, a lone star (no lead)
//	meteor {"op":"stop"}                  200 {"status":"stopped","event":Event,"players":n} | {"status":"none"}
//	meteor {"op":"status"}                200 {"status":"ok","event":Event|null,"now":ms,"tonight":Tonight}
//	any other body                        400 {"status":"bad"}
//
//	Event: {"id":"mt-<16 hex>","kind":"shower"|"star","seed":1..2^31-2,"start":ms,"dur":ms,"hint":bool[,"nightly":true]}
//	lead (seconds, 0..meteorLeadMax): the shower starts that long after the call, and hint is true
//	(the game's activity feed says the sky feels restless as the frame comes). nightly: the night's
//	own shower (hint false; the game draws it without any line).
//	Tonight: {"night":n,"start":ms,"dur":ms,"warn":ms,"state":"due"|"warned"|"on"|"over"|"replaced"|"stopped"}
//	the night whose sky (8:15 to 8:15) holds now: by day, the coming night.
//
// Server to the game (game sockets only, never the website's):
//
//	{"t":"meteor","id":…,"kind":"shower","seed":…,"start":ms,"dur":ms,"hint":true,"now":ms}   started, and to meteor_sync while one is on or coming
//	{"t":"meteor","id":…,"kind":"stop","now":ms}                                                an administrator stopped it
//
// Client to server:
//
//	{"t":"meteor_sync"}   asks for the event on or coming (nothing when there is none)

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"time"
)

const (
	// A shower's length, picked in this range (js/meteor-shower.js METEOR.showerMinMs, showerMaxMs).
	meteorShowerMin = 180 * time.Second
	meteorShowerMax = 240 * time.Second
	// A lone star's event (METEOR.starDurMs): its one streak and the fade.
	meteorStarDur = 6 * time.Second
	// The furthest ahead a shower may be started (the console offers 2 minutes).
	meteorLeadMax = 300
	// A finished event is still answered to meteor_sync this long, for a streak's last fade.
	meteorTail = 4 * time.Second
	// The seed's range (Park-Miller, js/sky-clock.js starRandom).
	meteorSeedMax = 2147483646

	// The night's own shower (js/meteor-shower.js NIGHTLY): Ur's game minute in real ms; the earliest
	// start after the game day's start (21:30); how many game minutes later it may start (to 4:00 the
	// next day); the warning's lead (one game hour); the hash's salt.
	meteorGameMinuteMs = 10_000
	meteorNightFrom    = (21*60 + 30) * meteorGameMinuteMs
	meteorNightSpan    = 390
	meteorWarnLead     = 60 * meteorGameMinuteMs * time.Millisecond
	meteorNightSalt    = 0x6d657465
	// The clock's sky shows streaks (js/sky-clock.js SKY_KEYS: not wholly day) from 17:15 to 8:15;
	// a night's sky runs from its evening's 17:15 to the next morning's 8:15.
	meteorSkyFrom = (17*60 + 15) * meteorGameMinuteMs
	meteorSkyTo   = (8*60 + 15) * meteorGameMinuteMs
	// The timer never sleeps longer than this (it wakes, finds nothing due and sleeps again).
	meteorWakeMax = 30 * time.Minute
)

var meteorFileFlag = flag.String("meteor-file", "", "file that keeps the night whose own meteor shower an administrator turned off (default: realtime-meteor.json beside -secret-file; off: memory only)")

// meteorFileForTest lets a test give the module a state file; under go test the flag is ignored.
var meteorFileForTest string

// meteorMix is murmur3's 32-bit finaliser (js/meteor-shower.js mix32, with Math.imul).
func meteorMix(x uint32) uint32 {
	x ^= x >> 16
	x *= 0x85ebca6b
	x ^= x >> 13
	x *= 0xc2b2ae35
	x ^= x >> 16
	return x
}

// meteorNightDraw is night n's k-th pick (0 the start, 1 the length, 2 the seed, 3 the id).
func meteorNightDraw(n int64, k uint32) uint32 {
	return meteorMix((uint32(n)*4 + k) ^ meteorNightSalt)
}

// meteorNightly is night n's own shower, from n alone: the same on every server and every solo page.
func meteorNightly(n int64) *meteorEvent {
	minute := int64(meteorNightDraw(n, 0) % (meteorNightSpan + 1))
	span := uint32((meteorShowerMax - meteorShowerMin) / time.Second)
	return &meteorEvent{
		ID:      fmt.Sprintf("mt-%08x%08x", uint32(n), meteorNightDraw(n, 3)),
		Kind:    "shower",
		Seed:    int64(meteorNightDraw(n, 2)%meteorSeedMax) + 1,
		Start:   time.UnixMilli(gameEpochMs + n*gameDayMs + meteorNightFrom + minute*meteorGameMinuteMs),
		Dur:     meteorShowerMin + time.Duration(meteorNightDraw(n, 1)%(span+1))*time.Second,
		Nightly: true,
		Night:   n,
	}
}

// meteorDay is the game day t falls on.
func meteorDay(t time.Time) int64 { return floorDiv(t.UnixMilli()-gameEpochMs, gameDayMs) }

// meteorNightOf is the night whose sky t falls in, counting a night from 8:15 to 8:15 (by day, the coming night).
func meteorNightOf(t time.Time) int64 {
	return floorDiv(t.UnixMilli()-gameEpochMs-meteorSkyTo, gameDayMs)
}

// meteorInNightSky: the clock's sky shows streaks at t (17:15 to 8:15 on Ur's clock).
func meteorInNightSky(t time.Time) bool {
	within := t.UnixMilli() - gameEpochMs - meteorDay(t)*gameDayMs
	return within >= meteorSkyFrom || within < meteorSkyTo
}

type meteorEvent struct {
	ID    string
	Kind  string
	Seed  int64
	Start time.Time
	Dur   time.Duration
	Hint  bool
	// Nightly: the night's own shower (meteorNightly), night Night.
	Nightly bool
	Night   int64
}

func (e *meteorEvent) out() map[string]any {
	out := map[string]any{"id": e.ID, "kind": e.Kind, "seed": e.Seed, "start": e.Start.UnixMilli(), "dur": e.Dur.Milliseconds(), "hint": e.Hint}
	if e.Nightly {
		out["nightly"] = true
	}
	return out
}

func (e *meteorEvent) frame(now time.Time) map[string]any {
	f := e.out()
	f["t"] = "meteor"
	f["now"] = now.UnixMilli()
	return f
}

type meteors struct {
	h   *Hub
	now *meteorEvent // the hand-started event
	// random fills b (crypto/rand; a test makes it fixed).
	random func(b []byte)
	// off: the night whose own shower is off, and why ("replaced" by a hand-started shower, "stopped").
	off   meteorSaved
	told  int64 // the night whose frame went to everyone online (told+1, so 0 is none)
	timer func() bool
	path  string
}

// meteorSaved is -meteor-file: the one night turned off (Why "" for none).
type meteorSaved struct {
	Night int64  `json:"night"`
	Why   string `json:"why"`
}

func init() {
	modules = append(modules, newMeteors)
	serviceHandlers["meteor"] = adminMeteor
}

func newMeteors(h *Hub) Module {
	m := &meteors{h: h, random: func(b []byte) { _, _ = rand.Read(b) }}
	if m.path = statePath(meteorFileForTest, meteorFileFlag, "realtime-meteor.json"); m.path != "" {
		var s meteorSaved
		if ok, err := readStateFile("meteor", m.path, &s); err != nil {
			log.Printf("meteor %s: %v (kept in memory only)", m.path, err)
			m.path = ""
		} else if ok && (s.Why == "replaced" || s.Why == "stopped") {
			m.off = s
		}
	}
	return m
}

func (m *meteors) Register(r *Registry) {
	r.Provide("meteor.self", m)
	r.Handle("meteor_sync", func(cl *Client, _ json.RawMessage) { m.sync(cl) })
	// The night's timer starts with the first player online (and after a restart).
	r.OnConnect(func(*Client) { m.wake() })
}

// isOff: night n's own shower was turned off.
func (m *meteors) isOff(n int64) bool { return m.off.Why != "" && m.off.Night == n }

// turnOff turns night n's own shower off and saves it.
func (m *meteors) turnOff(n int64, why string) {
	m.off = meteorSaved{Night: n, Why: why}
	if m.path == "" {
		return
	}
	b, _ := json.Marshal(m.off)
	if err := writeStateSoon(m.path, b); err != nil {
		log.Printf("meteor %s: %v", m.path, err)
	}
}

// nightlyNow is the night's own shower from its warning to its end (and last fade), nil otherwise.
func (m *meteors) nightlyNow(now time.Time) *meteorEvent {
	day := meteorDay(now)
	for _, n := range []int64{day - 1, day} {
		if m.isOff(n) {
			continue
		}
		e := meteorNightly(n)
		if !now.Before(e.Start.Add(-meteorWarnLead)) && now.Before(e.Start.Add(e.Dur+meteorTail)) {
			return e
		}
	}
	return nil
}

// wake sends the night's frame to everyone online once it is due (its warning time; also late, while
// it runs, after a restart or a late timer: a game takes the same id once) and arms the timer for
// the next warning.
func (m *meteors) wake() {
	now := m.h.now()
	if e := m.nightlyNow(now); e != nil && m.told != e.Night+1 && now.Before(e.Start.Add(e.Dur)) {
		m.told = e.Night + 1
		n := m.everyone(e.frame(now))
		log.Printf("meteor: tonight's shower (%s, seed %d, %ds) starts in %ds; told %d online", e.ID, e.Seed, int(e.Dur/time.Second), int(e.Start.Sub(now)/time.Second), n)
	}
	if m.timer != nil {
		return
	}
	wait := meteorWakeMax
	day := meteorDay(now)
	for _, n := range []int64{day - 1, day, day + 1} {
		if at := meteorNightly(n).Start.Add(-meteorWarnLead); at.After(now) && !m.isOff(n) && at.Sub(now) < wait {
			wait = at.Sub(now)
		}
	}
	m.timer = m.h.After(wait, func() {
		m.timer = nil
		m.wake()
	})
}

// tonight is the night whose sky holds now (by day the coming one): its shower and how it stands.
func (m *meteors) tonight(now time.Time) map[string]any {
	n := meteorNightOf(now)
	e := meteorNightly(n)
	warn := e.Start.Add(-meteorWarnLead)
	state := "over"
	switch {
	case m.isOff(n):
		state = m.off.Why
	case now.Before(warn):
		state = "due"
	case now.Before(e.Start):
		state = "warned"
	case now.Before(e.Start.Add(e.Dur)):
		state = "on"
	}
	return map[string]any{"night": n, "start": e.Start.UnixMilli(), "dur": e.Dur.Milliseconds(), "warn": warn.UnixMilli(), "state": state}
}

func (h *Hub) meteorsOf() *meteors {
	m, _ := h.provided["meteor.self"].(*meteors)
	return m
}

// current is the event on or coming, nil once it (and its last fade) is over: a hand-started one,
// else the night's own from its warning.
func (m *meteors) current() *meteorEvent {
	now := m.h.now()
	if e := m.now; e != nil {
		if now.Before(e.Start.Add(e.Dur + meteorTail)) {
			return e
		}
		m.now = nil
	}
	return m.nightlyNow(now)
}

func (m *meteors) sync(cl *Client) {
	if cl == nil || cl.web {
		return
	}
	if e := m.current(); e != nil {
		m.h.SendLocked(cl, e.frame(m.h.now()))
	}
}

// everyone sends msg to every game socket online and says how many.
func (m *meteors) everyone(msg map[string]any) int {
	b, _ := json.Marshal(msg)
	n := 0
	for _, cl := range m.h.clients {
		if !cl.web && !cl.closed {
			m.h.pushLocked(cl, b)
			n++
		}
	}
	return n
}

func (m *meteors) start(kind string, lead int) *meteorEvent {
	var b [12]byte
	m.random(b[:])
	seed := int64(binary.BigEndian.Uint32(b[8:12])%meteorSeedMax) + 1
	dur := meteorStarDur
	if kind == "shower" {
		span := uint32((meteorShowerMax - meteorShowerMin) / time.Second)
		dur = meteorShowerMin + time.Duration(binary.BigEndian.Uint32(b[0:4])%(span+1))*time.Second
	}
	now := m.h.now()
	e := &meteorEvent{ID: "mt-" + hex.EncodeToString(b[:8]), Kind: kind, Seed: seed, Start: now.Add(time.Duration(lead) * time.Second), Dur: dur, Hint: lead > 0}
	m.now = e
	// A hand-started shower in a night's sky, before that night's own has come, takes its place.
	if kind == "shower" && meteorInNightSky(e.Start) {
		if night := meteorNightOf(e.Start); !m.isOff(night) && meteorNightly(night).Start.After(now) {
			m.turnOff(night, "replaced")
			log.Printf("meteor: a hand-started shower replaces night %d's own", night)
		}
	}
	return e
}

func adminMeteor(h *Hub, body []byte) (int, any) {
	var c struct {
		Op   string `json:"op"`
		Lead *int   `json:"lead"`
	}
	if json.Unmarshal(body, &c) != nil {
		return http.StatusBadRequest, adminBad
	}
	lead := 0
	if c.Lead != nil {
		lead = *c.Lead
	}
	if lead < 0 || lead > meteorLeadMax || (c.Op == "star" && lead != 0) {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.meteorsOf()
	if m == nil {
		return http.StatusBadRequest, adminBad
	}
	switch c.Op {
	case "status":
		var ev any
		if e := m.current(); e != nil {
			ev = e.out()
		}
		m.wake()
		return http.StatusOK, map[string]any{"status": "ok", "event": ev, "now": h.now().UnixMilli(), "tonight": m.tonight(h.now())}
	case "shower", "star":
		if e := m.current(); e != nil {
			return http.StatusOK, map[string]any{"status": "busy", "event": e.out()}
		}
		e := m.start(c.Op, lead)
		n := m.everyone(e.frame(h.now()))
		log.Printf("meteor: an administrator started a %s (%s, seed %d, %ds, in %ds) for %d online", e.Kind, e.ID, e.Seed, int(e.Dur/time.Second), lead, n)
		return http.StatusOK, map[string]any{"status": "started", "event": e.out(), "players": n}
	case "stop":
		e := m.current()
		if e == nil {
			return http.StatusOK, statusOf("none")
		}
		if e.Nightly {
			m.turnOff(e.Night, "stopped")
		} else {
			m.now = nil
		}
		n := m.everyone(map[string]any{"t": "meteor", "id": e.ID, "kind": "stop", "now": h.now().UnixMilli()})
		log.Printf("meteor: an administrator stopped %s (%s) for %d online", e.ID, e.Kind, n)
		return http.StatusOK, map[string]any{"status": "stopped", "event": e.out(), "players": n}
	}
	return http.StatusBadRequest, adminBad
}
