package main

// Greeters (Austin 2026-11-28, report #773): players who come and say hi to a
// new player. A new player waves the Greeter Twig (items/greeter_twig.js) and
// the server pages free greeters; the first to say "I am eager!" is moved
// beside the new player. Who is a greeter is the site's (groddle-afternoon-site
// src/Greeters.php): its signed groups list carries gr, "f" a full greeter or
// "t" one in training (channels.go), and an administrator's word (the signed
// call greeter below) stands over a list signed before it. This module never
// takes a client's word on who is a greeter.
//
// Client to server:
//
//	{"t":"greeter_mute","muted":false}             the badge's mute / unmute (an unmute counts only for a greeter, full or trainee)
//	{"t":"greeter_check"}                          the twig's check availability
//	{"t":"greeter_summon"}                         the twig's Yes
//	{"t":"greeter_answer","uid":"…","accept":true} a greeter's I am eager! (false: I am busy!, the timeout, or dead/held: their game says no unseen)
//	{"t":"greeter_backup"}                         the badge's request backup
//	{"t":"greeter_sync"}                           the twig's page, online again while it owes the twig back (R3)
//
// Server to client:
//
//	{"t":"greeter_state","gr":"f|t|","muted":true,"greeting":false}   after a mute, a change of status, entering or leaving a greeting location
//	                                               "muted" only once the player's game has said its saved mute on this socket
//	{"t":"greeter_refused","text":"You can ask for backup only where you are greeting."}
//	{"t":"greeter_available","free":2,"here":false}
//	{"t":"greeter_summon_refused","why":"here|street|open","text":"…"}
//	{"t":"greeter_asked","uid":"g-…","newbie":{"id":7,"name":"Ada"},"street":"GA5…","timeout":11}
//	{"t":"greeter_asked","uid":"b-…","backup":{"id":9,"name":"Cy"},"street":"GA5…","timeout":30}
//	{"t":"greeter_ask_gone","uid":"…"}
//	{"t":"greeter_go","uid":"…","newbie":{"id":7,"name":"Ada"},"street":"GA5…","x":250,"y":-80}
//	{"t":"greeter_late","text":"Oops, someone else beat you to it."}
//	{"t":"greeter_none","text":"Oops! Really sorry about this but it looks like all the greeters are occupied right now.","oid":"greeter_none:…"}
//	                                                 owed until owed_ack (owe.go); "why":"gone" when the summons ended because the new player went offline
//	{"t":"greeter_summon_status","open":false,"greeted":false}   the answer to greeter_sync: open while a summons or a greet runs;
//	                                                 greeted when this server sent the last summons a greeter (else the twig goes back)
//	{"t":"greeter_coming","greeter":{"id":9,"name":"Cy"}}
//	{"t":"greeter_arrived","greeter":{"id":9,"name":"Cy"},"token":"…"}
//	{"t":"greeter_rate","kind":"newbie|mentor","who":{"id":9,"name":"Cy"},"token":"…"}
//	{"t":"greeter_changed","gr":"t"}
//	{"t":"greeter_roster","ids":[9,12]}
//
// Site to server (signed, teleport.go serviceHandlers):
//
//	greeter {"player":7,"gr":"f"|"t"|""}   200 {"status":"sent"} | {"status":"offline"}
//
// Rules kept from the source (GameServerJS, CC0):
//   - A greeter is in the greeters' group and holds the badge (players/player.js
//     2776-2778 isGreeter): here gr f or t. A trainee is a greeter not yet
//     graduated (2803-2805 isGreeterTrainee).
//   - isFreeGreeter (player.js 2780-2801): a greeter, muted by default
//     (greeting_muted undefined is true), not dead, not in a game, not a guide on
//     duty, in the greeters' group chat, not in a greeting location, not in an
//     instance, not a trainee. Here: gr f or t (ours, below: trainees are paged
//     too), unmuted, the greeters room open
//     (channels.go), on a street that is no instance (a street id with "_",
//     but a home street, house or Tower floor, which the source's pols were not:
//     a race, a game, a quest instance, a Party Space) and is not a greeting
//     location, with no other page open to them (ours). Dead is the greeter's
//     game's to say: it answers a page no, unseen.
//   - The twig's check availability is disabled with "There is already a
//     Greeter here." when one stands on the street (greeter_twig.js 137,
//     location.js countGreeters 3911-3914).
//   - summonGreeters (location.js 3937-3998): nothing when a greeter is
//     already there; up to 3 free greeters not yet asked (getUnsummonedGreeters
//     3916-3935, shuffled) get "<name> is ready to be greeted in <street>. Can
//     you help?" with I am eager! / I am busy!, 11 s, the timeout and escape
//     answering no; again every 8 s; a round with nobody to ask tells the new
//     player "Oops! Really sorry about this but it looks like all the greeters
//     are occupied right now." (3985-3990).
//   - The first I am eager! (players/inc_prompts.js prompts_choice 150-185)
//     cancels the other pages (cancelGreeterSummons 4008-4018, prompt_remove),
//     says "I got <name>!" in the greeters' chat as the greeter (169), and moves
//     them 150 px left of the new player (172-180). A later one hears "Oops,
//     someone else beat you to it." (183); one for a new player who is gone
//     "Wait, where'd they go?" (166).
//   - A greeter arriving where the new player is (location.js 575-631):
//     the new player hears "Your greeter has arrived!" (the game's words); a
//     full greeter there with a trainee is asked, 5 s later, "How did <name> do
//     on this greet with you?" Great! / Meh. (586-611, prompts_add_delayed 5),
//     whichever of the two arrived last. The answer goes to the site (the token
//     below), which counts the trainee's Great!s (greeter_training_callback,
//     player.js 2817-2834: 3 graduate), the new player's too (ours, below).
//   - request backup (bag_greeter_badge.js 318-372): only in a greeting
//     location; every free greeter gets "<name> needs greeter backup in
//     <street>. Can you help?", 30 s; each who accepts goes beside the new
//     player (prompts_choice: the location's first non-greeter).
//   - Greeters summon each other in a greeting location, free and without
//     Teleportation V (main.js 3661-3720, 3879-3920): summon.go asks
//     greeters.freeSummon.
//
// Ours:
//   - Trainees are paged too (Austin 2026-12-01, report #868: "New players' Great
//     ratings count, trainees get called too"). Glitch never paged a trainee
//     (isFreeGreeter above; bag_greeter_badge.js 248-254 refused a trainee's
//     unmute with "You can't do that yet."), so a trainee graduated only beside a
//     full greeter, and the remake's only full greeters were Austin's two seeds.
//     Here a trainee may unmute and is free like a full greeter. Each round asks
//     full greeters first (shuffled) and fills the rest of its three places with
//     trainees (shuffled), so a new player gets a graduate whenever one is free
//     and nobody waits an extra round for a trainee; the first I am eager! still
//     wins. The new player's "Did <name> help?" token names the trainee who came,
//     and the site counts its Great! toward graduation (once a new player).
//   - Greeting locations: Glitch's were the newbie island class and fixed
//     instance streets (location.js 3837-3846, config greeting_locations). The
//     remake has neither for players online: a greeting location is the new
//     player's street while a summons or a greet for them is open.
//   - The greet token: what the site needs to trust a rating, signed with the
//     realtime secret as the site signs its own (RealtimeTicket::sign):
//     {"k":"greet","n":<16 hex>,"kind":"newbie"|"mentor","rater","greeter","newbie","iat","exp"},
//     seven days. The new player gets one when the greeter arrives (their game
//     records the greet at once: a greeter they then block or report loses the
//     badge) and is asked "Did <name> help?" with it when the greet ends: the
//     two apart greetApart, either offline, or greetMost after it began.
//   - The new player hears greeter_coming when one accepts.
//   - The roster of greeters online, for the game's free greeter summons.
//   - Rates, the request-backup gap, a page open to a greeter keeping them
//     from another.

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	mrand "math/rand"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	greeterRound      = 8 * time.Second    // location.js:3983 apiSetTimerX('summonGreeters', 8000)
	greeterAskWait    = 20 * time.Second   // raised from Glitch's 11 s (Austin 2027-01-02) so greeters have time to click Accept
	greeterAskGrace   = 2 * time.Second    // ours: the greeter's own timeout answer comes first
	greeterPerRound   = 3                  // location.js:3975 summon_count >= 3
	greeterBackupWait = 30 * time.Second   // bag_greeter_badge.js:359 timeout 30
	greeterBackupGap  = 60 * time.Second   // ours
	greeterSpotDX     = 150                // inc_prompts.js:176-180 pc.x-150
	greeterMentorWait = 5 * time.Second    // location.js:597, 609 prompts_add_delayed(…, 5)
	greetCheckEvery   = 10 * time.Second   // ours
	greetApart        = 60 * time.Second   // ours
	greetMost         = 30 * time.Minute   // ours
	greetTokenLife    = 7 * 24 * time.Hour // ours
	greeterEndedKeep  = 2 * time.Minute    // ours: how long a finished page still answers a late Yes
	greeterBurst      = 6
	greeterEvery      = 5 * time.Second

	greeterTextHere     = "There is already a Greeter here."                                                         // greeter_twig.js:137
	greeterTextStreet   = "You can't call a Greeter from here."                                                      // ours
	greeterTextNone     = "Oops! Really sorry about this but it looks like all the greeters are occupied right now." // location.js:3989
	greeterTextBeat     = "Oops, someone else beat you to it."                                                       // inc_prompts.js:183
	greeterTextGone     = "Wait, where'd they go?"                                                                   // inc_prompts.js:166
	greeterTextTimedOut = "That greeter call timed out."                                                             // ours
	greeterTextGot      = "I got %s!"                                                                                // inc_prompts.js:169
	greeterTextNoBackup = "You can ask for backup only where you are greeting."                                      // ours (the verb was hidden elsewhere)
)

func init() {
	modules = append(modules, newGreeters)
	serviceHandlers["greeter"] = adminGreeter
}

type greeterWord struct {
	gr string
	at int64 // unix seconds the word was given
}

type greeterPerson struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// greeterSummons is one new player's open summons (location.js greeters_summoned).
type greeterSummons struct {
	newbie int64
	asked  map[int64]string      // every greeter asked in this summons -> uid
	open   map[int64]func() bool // asks still open -> their timeout's stop
	round  func() bool
}

// greeterBackup is one request for backup.
type greeterBackup struct {
	uid    string
	from   int64
	newbie int64
	open   map[int64]bool
	stop   func() bool
}

// greet is a greeter on the way to, or with, a new player.
type greet struct {
	newbie     int64
	newbieName string
	greeter    int64 // the one who accepted the summons
	name       string
	arrived    bool
	token      string            // the newbie token, made at arrival
	with       map[int64]bool    // greeters who have been with the new player in this greet
	mentored   map[[2]int64]bool // full greeter, trainee: asked already
	start      time.Time
	apartSince time.Time
	check      func() bool
}

type greeters struct {
	h      *Hub
	secret []byte

	override map[int64]greeterWord // the site's signed call
	unmuted  map[int64]bool        // this socket's unmute: the player's game says it from the save on connect
	heard    map[int64]bool        // the player's game has said its mute on this socket
	paged    map[int64]string      // greeter -> the uid of the page open to them
	summons  map[int64]*greeterSummons
	byUID    map[string]int64 // summons uid -> new player
	backups  map[string]*greeterBackup
	ended    map[string]endedPage
	greets   map[int64]*greet // new player -> greet
	lastBack map[int64]time.Time
	rates    map[int64]*bucket
	greeting map[int64]bool   // what each greeter was last told of their place
	sentGr   map[int64]string // what each player was last told of their status
	roster   string
	outcome  map[int64]string // new player -> how their last summons ended: "greeted" or "none" (greeter_sync)

	seq     int
	shuffle func([]int64)
	nonce   func() string
}

type endedPage struct {
	text string
	at   time.Time
}

// greeterSecretForTest is the secret in tests (the flag is not parsed there).
var greeterSecretForTest []byte

func newGreeters(h *Hub) Module {
	secret := greeterSecretForTest
	if !testing.Testing() {
		path := ""
		if f := flag.Lookup("secret-file"); f != nil {
			path = expandHome(f.Value.String())
		}
		secret, _ = readSecret(path)
	}
	return &greeters{h: h, secret: secret, override: map[int64]greeterWord{}, unmuted: map[int64]bool{}, heard: map[int64]bool{}, paged: map[int64]string{},
		summons: map[int64]*greeterSummons{}, byUID: map[string]int64{}, backups: map[string]*greeterBackup{}, ended: map[string]endedPage{},
		greets: map[int64]*greet{}, lastBack: map[int64]time.Time{}, rates: map[int64]*bucket{}, greeting: map[int64]bool{}, sentGr: map[int64]string{}, outcome: map[int64]string{},
		shuffle: func(ids []int64) { mrand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] }) },
		nonce: func() string {
			var b [8]byte
			rand.Read(b[:])
			return hex.EncodeToString(b[:])
		}}
}

func (m *greeters) Register(r *Registry) {
	r.Handle("greeter_mute", m.mute)
	r.Handle("greeter_check", m.check)
	r.Handle("greeter_summon", m.summon)
	r.Handle("greeter_answer", m.answer)
	r.Handle("greeter_backup", m.backup)
	r.Handle("greeter_sync", m.sync)
	r.Handle("greeter_new_players", m.newPlayers) // greeters_new.go
	r.OnJoin(m.joined)
	r.OnLeave(func(cl *Client, street string) { m.refreshPlace(street) })
	r.OnDisconnect(m.disconnected)
	r.Provide("greeters.self", m)
	r.Provide("greeters.watched", m.watched)
	r.Provide("greeters.freeSummon", m.freeSummon)
}

// —— Who is a greeter ——

// gr is player id's status: the site's signed list, or an administrator's later word.
func (m *greeters) gr(id int64) string {
	wgr, wat, has := "", int64(0), false
	if fn, ok := m.h.ProvidedLocked("channels.greeter").(func(int64) (string, int64, bool)); ok {
		wgr, wat, has = fn(id)
	}
	if ov, ok := m.override[id]; ok && (!has || ov.at >= wat) {
		return ov.gr
	}
	return wgr
}

func (m *greeters) isGreeter(id int64) bool { return m.gr(id) != "" }

// known: the site's word on id has reached this server (a live signed list or an administrator's call).
func (m *greeters) known(id int64) bool {
	if _, ok := m.override[id]; ok {
		return true
	}
	fn, ok := m.h.ProvidedLocked("channels.greeter").(func(int64) (string, int64, bool))
	if !ok {
		return false
	}
	_, _, has := fn(id)
	return has
}

func (m *greeters) inRoom(id int64) bool {
	fn, ok := m.h.ProvidedLocked("channels.inRoom").(func(string, int64) bool)
	return ok && fn("greeters", id)
}

// greeterInstance: no street, or an instance (a street id with "_" that is no home street, house or Tower floor).
func greeterInstance(street string) bool {
	if street == "" {
		return true
	}
	if strings.HasPrefix(street, homeStreetPrefix) || strings.HasPrefix(street, houseStreetPrefix) || strings.HasPrefix(street, towerStreetPrefix) {
		return false
	}
	return strings.Contains(street, "_")
}

// greetingStreet: a new player with an open summons or greet stands on street.
func (m *greeters) greetingStreet(street string) bool {
	if street == "" {
		return false
	}
	for id := range m.summons {
		if cl := m.h.ClientLocked(id); cl != nil && cl.Street() == street {
			return true
		}
	}
	for id := range m.greets {
		if cl := m.h.ClientLocked(id); cl != nil && cl.Street() == street {
			return true
		}
	}
	return false
}

// isFree is isFreeGreeter (player.js 2780-2801), as the server can see it.
func (m *greeters) isFree(cl *Client) bool {
	if cl == nil || cl.closed {
		return false
	}
	id := cl.ID()
	return m.gr(id) != "" && m.unmuted[id] && m.inRoom(id) && !greeterInstance(cl.Street()) && !m.greetingStreet(cl.Street()) && m.paged[id] == ""
}

// greeterHere: a greeter other than skip stands on street (countGreeters).
func (m *greeters) greeterHere(street string, skip int64) bool {
	for _, o := range m.h.StreetLocked(street) {
		if o.ID() != skip && m.isGreeter(o.ID()) {
			return true
		}
	}
	return false
}

// free lists the free greeters who could go to newbie (not newbie, not blocked either way), by id.
func (m *greeters) free(newbie int64) []int64 {
	var out []int64
	for id, cl := range m.h.clients {
		if id != newbie && m.isFree(cl) && !blockedBetween(m.h, id, newbie) {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (m *greeters) send(id int64, msg any) {
	if cl := m.h.ClientLocked(id); cl != nil {
		m.h.SendLocked(cl, msg)
	}
}

func (m *greeters) person(id int64) greeterPerson {
	name := unnamedPlayer
	if cl := m.h.ClientLocked(id); cl != nil {
		name = cl.Name()
	}
	return greeterPerson{ID: id, Name: name}
}

func (m *greeters) allow(cl *Client) bool {
	b := m.rates[cl.ID()]
	if b == nil {
		b = &bucket{}
		m.rates[cl.ID()] = b
	}
	if !b.take(m.h.Now(), greeterBurst, greeterEvery) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return false
	}
	return true
}

func (m *greeters) uid(prefix string, id int64) string {
	m.seq++
	return prefix + "-" + strconv.FormatInt(id, 10) + "-" + strconv.Itoa(m.seq)
}

// state tells cl their status, mute and place. The mute is the player's setting, kept in their save:
// until their game has said it on this socket, the server has no word on it and sends none (a
// default "muted" here once overwrote an unmuted badge on every reload).
func (m *greeters) state(cl *Client) {
	id := cl.ID()
	g := m.greetingStreet(cl.Street())
	m.greeting[id] = g
	msg := map[string]any{"t": "greeter_state", "gr": m.gr(id), "greeting": g}
	if m.heard[id] {
		msg["muted"] = !m.unmuted[id]
	}
	m.h.SendLocked(cl, msg)
}

// refreshPlace tells each greeter on street whose place changed (a greeting location or not).
func (m *greeters) refreshPlace(street string) {
	if street == "" {
		return
	}
	g := m.greetingStreet(street)
	for _, o := range m.h.StreetLocked(street) {
		if m.isGreeter(o.ID()) && m.greeting[o.ID()] != g {
			m.state(o)
		}
	}
}

// statusChanged re-reads id's status: someone who is no greeter is muted, and they and the roster hear of it.
func (m *greeters) statusChanged(id int64) {
	gr := m.gr(id)
	if gr == "" {
		delete(m.unmuted, id)
	}
	if cl := m.h.ClientLocked(id); cl != nil && m.sentGr[id] != gr {
		m.sentGr[id] = gr
		m.state(cl)
		if gr == "" {
			m.h.SendLocked(cl, map[string]any{"t": "greeter_roster", "ids": []int64{}})
		}
	}
	m.sendRoster()
}

// watched runs after a new groups list (channels.go).
func (m *greeters) watched(cl *Client) { m.statusChanged(cl.ID()) }

// sendRoster tells every greeter online who the greeters online are, when that changed.
func (m *greeters) sendRoster() {
	ids := []int64{}
	for id, cl := range m.h.clients {
		if !cl.closed && m.isGreeter(id) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	key := ""
	for _, id := range ids {
		key += strconv.FormatInt(id, 10) + ","
	}
	if key == m.roster {
		return
	}
	m.roster = key
	for _, id := range ids {
		m.send(id, map[string]any{"t": "greeter_roster", "ids": ids})
	}
}

// —— The badge ——

func (m *greeters) mute(cl *Client, frame json.RawMessage) {
	var msg struct {
		Muted *bool `json:"muted"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.Muted == nil || !m.allow(cl) {
		return
	}
	id := cl.ID()
	m.heard[id] = true
	if *msg.Muted {
		delete(m.unmuted, id)
	} else {
		switch m.gr(id) {
		case "f", "t":
			m.unmuted[id] = true
		case "":
			// A game says its saved unmute as the socket opens, often before the groups list: kept
			// until the list comes (statusChanged drops it for anyone the list makes no greeter).
			if !m.known(id) {
				m.unmuted[id] = true
			}
		}
	}
	m.sentGr[id] = m.gr(id)
	m.state(cl)
}

// —— The twig ——

func (m *greeters) check(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	m.h.SendLocked(cl, map[string]any{"t": "greeter_available", "free": len(m.free(cl.ID())), "here": m.greeterHere(cl.Street(), cl.ID())})
}

func (m *greeters) summon(cl *Client, frame json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	id := cl.ID()
	switch {
	case m.summons[id] != nil:
		m.h.SendLocked(cl, map[string]any{"t": "greeter_summon_refused", "why": "open", "text": ""})
		return
	case greeterInstance(cl.Street()):
		m.h.SendLocked(cl, map[string]any{"t": "greeter_summon_refused", "why": "street", "text": greeterTextStreet})
		return
	case m.greeterHere(cl.Street(), id):
		m.h.SendLocked(cl, map[string]any{"t": "greeter_summon_refused", "why": "here", "text": greeterTextHere})
		return
	}
	s := &greeterSummons{newbie: id, asked: map[int64]string{}, open: map[int64]func() bool{}}
	m.summons[id] = s
	log.Printf("greeters: %d (%s) called for a greeter on %s", id, cl.Name(), cl.Street())
	m.refreshPlace(cl.Street())
	m.runRound(s)
}

// runRound is one summonGreeters (location.js 3937-3998).
func (m *greeters) runRound(s *greeterSummons) {
	s.round = nil
	if m.summons[s.newbie] != s {
		return
	}
	nb := m.h.ClientLocked(s.newbie)
	if nb == nil {
		m.endSummons(s, greeterTextGone)
		return
	}
	if m.greeterHere(nb.Street(), s.newbie) {
		// 3940: if (this.countGreeters()) return;
		m.endSummons(s, greeterTextBeat)
		return
	}
	// Ours (#868): full greeters first, then trainees fill the round's places.
	var full, trainees []int64
	for _, g := range m.free(s.newbie) {
		if _, was := s.asked[g]; was {
			continue
		}
		if m.gr(g) == "f" {
			full = append(full, g)
		} else {
			trainees = append(trainees, g)
		}
	}
	m.shuffle(full)
	m.shuffle(trainees)
	fresh := append(full, trainees...)
	asked := 0
	for _, g := range fresh {
		if asked >= greeterPerRound {
			break
		}
		asked++
		uid := m.uid("g", s.newbie)
		s.asked[g] = uid
		m.paged[g] = uid
		m.byUID[uid] = s.newbie
		g := g
		s.open[g] = m.h.After(greeterAskWait+greeterAskGrace, func() {
			if s.open[g] == nil {
				return
			}
			delete(s.open, g)
			m.unpage(g, uid)
			m.ended[uid] = endedPage{text: greeterTextTimedOut, at: m.h.Now()}
			m.send(g, map[string]any{"t": "greeter_ask_gone", "uid": uid, "why": "timeout", "text": greeterTextTimedOut})
		})
		m.send(g, map[string]any{"t": "greeter_asked", "uid": uid, "newbie": greeterPerson{ID: s.newbie, Name: nb.Name()}, "street": nb.Street(), "timeout": int(greeterAskWait / time.Second)})
	}
	if asked == 0 && len(s.open) == 0 {
		m.endSummons(s, greeterTextTimedOut)
		m.oweNone(s, "", greeterTextNone)
		return
	}
	s.round = m.h.After(greeterRound, func() { m.runRound(s) })
}

// oweNone tells the new player their summons ended with no greeter: owed until their page acks it
// (owe.go), so the twig the page took comes back on whatever socket they have next.
func (m *greeters) oweNone(s *greeterSummons, why, text string) {
	m.outcome[s.newbie] = "none"
	m.seq++
	msg := map[string]any{"text": text}
	if why != "" {
		msg["why"] = why
	}
	m.h.OweLocked(s.newbie, "greeter_none", fmt.Sprintf("%d-%d-%d", s.newbie, m.h.Now().UnixMilli(), m.seq), msg)
}

// sync answers a page that owes the twig back (its save says twigOwed) as it comes online.
func (m *greeters) sync(cl *Client, _ json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	id := cl.ID()
	m.h.SendLocked(cl, map[string]any{"t": "greeter_summon_status", "open": m.summons[id] != nil || m.greets[id] != nil, "greeted": m.outcome[id] == "greeted"})
}

// unpage frees greeter g of page uid.
func (m *greeters) unpage(g int64, uid string) {
	if m.paged[g] == uid {
		delete(m.paged, g)
	}
}

// endSummons closes a summons (cancelGreeterSummons 4008-4018): the pages still open are removed,
// and a late Yes to one hears late.
func (m *greeters) endSummons(s *greeterSummons, late string, who ...string) {
	if m.summons[s.newbie] != s {
		return
	}
	delete(m.summons, s.newbie)
	if s.round != nil {
		s.round()
		s.round = nil
	}
	now := m.h.Now()
	by, newbieName := "", ""
	if len(who) > 0 {
		by = who[0]
	}
	if len(who) > 1 {
		newbieName = who[1]
	}
	for g, uid := range s.asked {
		delete(m.byUID, uid)
		m.ended[uid] = endedPage{text: late, at: now}
		if stop := s.open[g]; stop != nil {
			stop()
			gone := map[string]any{"t": "greeter_ask_gone", "uid": uid, "text": late}
			if by != "" {
				gone["by"] = by
			}
			if newbieName != "" {
				gone["newbie"] = newbieName
			}
			m.send(g, gone)
		}
		m.unpage(g, uid)
	}
	s.open = map[int64]func() bool{}
	for uid, e := range m.ended {
		if now.Sub(e.at) > greeterEndedKeep {
			delete(m.ended, uid)
		}
	}
	if nb := m.h.ClientLocked(s.newbie); nb != nil {
		m.refreshPlace(nb.Street())
	}
}

func (m *greeters) answer(cl *Client, frame json.RawMessage) {
	var msg struct {
		UID    string `json:"uid"`
		Accept bool   `json:"accept"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.UID == "" || len(msg.UID) > 64 {
		return
	}
	g := cl.ID()
	if b := m.backups[msg.UID]; b != nil {
		m.answerBackup(cl, b, msg.Accept)
		return
	}
	newbie, ok := m.byUID[msg.UID]
	s := m.summons[newbie]
	if !ok || s == nil || s.asked[g] != msg.UID || s.open[g] == nil {
		if e, was := m.ended[msg.UID]; was && msg.Accept {
			m.h.SendLocked(cl, map[string]any{"t": "greeter_late", "text": e.text})
		}
		return
	}
	s.open[g]()
	delete(s.open, g)
	m.unpage(g, msg.UID)
	if !msg.Accept {
		return
	}
	nb := m.h.ClientLocked(newbie)
	if nb == nil || nb.Street() == "" {
		// inc_prompts.js:164-167: the new player has gone missing.
		m.endSummons(s, greeterTextGone)
		m.h.SendLocked(cl, map[string]any{"t": "greeter_late", "text": greeterTextGone})
		return
	}
	gr := &greet{newbie: newbie, newbieName: nb.Name(), greeter: g, name: cl.Name(), with: map[int64]bool{}, mentored: map[[2]int64]bool{}, start: m.h.Now()}
	if old := m.greets[newbie]; old != nil {
		m.endGreet(old, false)
	}
	m.greets[newbie] = gr
	m.armCheck(gr)
	m.endSummons(s, greeterTextBeat, cl.Name(), nb.Name())
	if fn, ok := m.h.ProvidedLocked("channels.sayAs").(func(*Client, string, string) bool); ok {
		fn(cl, "greeters", strings.Replace(greeterTextGot, "%s", nb.Name(), 1))
	}
	m.outcome[newbie] = "greeted"
	m.send(newbie, map[string]any{"t": "greeter_coming", "greeter": greeterPerson{ID: g, Name: cl.Name()}})
	log.Printf("greeters: %d (%s) goes to greet %d (%s)", g, cl.Name(), newbie, nb.Name())
	m.goTo(cl, msg.UID, nb)
	m.refreshPlace(nb.Street())
}

// goTo moves greeter cl beside new player nb (inc_prompts.js 171-180: pc.x-150, pc.y).
func (m *greeters) goTo(cl *Client, uid string, nb *Client) {
	x, y := nb.Pos()
	m.h.SendLocked(cl, map[string]any{"t": "greeter_go", "uid": uid, "newbie": greeterPerson{ID: nb.ID(), Name: nb.Name()}, "street": nb.Street(), "x": x - greeterSpotDX, "y": y})
}

// —— Backup ——

func (m *greeters) backup(cl *Client, frame json.RawMessage) {
	id := cl.ID()
	if !m.isGreeter(id) || !m.allow(cl) {
		return
	}
	var gr *greet
	for _, g := range m.greets {
		if nb := m.h.ClientLocked(g.newbie); nb != nil && nb.Street() != "" && nb.Street() == cl.Street() {
			gr = g
			break
		}
	}
	if gr == nil {
		m.h.SendLocked(cl, map[string]any{"t": "greeter_refused", "text": greeterTextNoBackup})
		return
	}
	if last, ok := m.lastBack[id]; ok && m.h.Now().Sub(last) < greeterBackupGap {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return
	}
	m.lastBack[id] = m.h.Now()
	b := &greeterBackup{uid: m.uid("b", id), from: id, newbie: gr.newbie, open: map[int64]bool{}}
	m.backups[b.uid] = b
	// bag_greeter_badge.js:368 apiSendToAllByCondition(msg, 'isFreeGreeter').
	for _, g := range m.free(gr.newbie) {
		if g == id {
			continue
		}
		b.open[g] = true
		m.paged[g] = b.uid
		m.send(g, map[string]any{"t": "greeter_asked", "uid": b.uid, "backup": greeterPerson{ID: id, Name: cl.Name()}, "street": cl.Street(), "timeout": int(greeterBackupWait / time.Second)})
	}
	log.Printf("greeters: %d (%s) asked %d greeters for backup", id, cl.Name(), len(b.open))
	b.stop = m.h.After(greeterBackupWait+greeterAskGrace, func() { m.endBackup(b) })
}

func (m *greeters) endBackup(b *greeterBackup) {
	if m.backups[b.uid] != b {
		return
	}
	delete(m.backups, b.uid)
	for g := range b.open {
		m.unpage(g, b.uid)
		m.send(g, map[string]any{"t": "greeter_ask_gone", "uid": b.uid})
	}
	m.ended[b.uid] = endedPage{text: greeterTextGone, at: m.h.Now()}
}

func (m *greeters) answerBackup(cl *Client, b *greeterBackup, accept bool) {
	g := cl.ID()
	if !b.open[g] {
		return
	}
	delete(b.open, g)
	m.unpage(g, b.uid)
	if !accept {
		return
	}
	nb := m.h.ClientLocked(b.newbie)
	if nb == nil || nb.Street() == "" || m.greets[b.newbie] == nil {
		m.h.SendLocked(cl, map[string]any{"t": "greeter_late", "text": greeterTextGone})
		return
	}
	m.goTo(cl, b.uid, nb)
}

// —— The greet ——

// joined runs after anyone joins a street: a greeter reaching a new player they greet, a new
// player reaching their greeter, and who now stands in a greeting location.
func (m *greeters) joined(cl *Client) {
	id := cl.ID()
	street := cl.Street()
	if gr := m.greets[id]; gr != nil {
		// The new player walked to where the greeters are.
		for _, o := range m.h.StreetLocked(street) {
			if o.ID() != id && m.isGreeter(o.ID()) {
				m.arrive(gr, o)
			}
		}
	}
	if m.isGreeter(id) {
		for _, gr := range m.greets {
			if nb := m.h.ClientLocked(gr.newbie); nb != nil && nb.ID() != id && nb.Street() == street {
				m.arrive(gr, cl)
			}
		}
	}
	m.refreshPlace(street)
}

// arrive is a greeter with the new player of gr (location.js 575-631).
func (m *greeters) arrive(gr *greet, g *Client) {
	gid := g.ID()
	if gid == gr.greeter && !gr.arrived {
		gr.arrived = true
		gr.token = m.token("newbie", gr.newbie, gid, gr.newbie)
		m.send(gr.newbie, map[string]any{"t": "greeter_arrived", "greeter": greeterPerson{ID: gid, Name: g.Name()}, "token": gr.token})
	}
	if gr.with[gid] {
		return
	}
	gr.with[gid] = true
	nb := m.h.ClientLocked(gr.newbie)
	if nb == nil {
		return
	}
	// 586-611: a trainee and a full greeter together; the full one is asked about the trainee.
	for _, o := range m.h.StreetLocked(nb.Street()) {
		oid := o.ID()
		if oid == gid || oid == gr.newbie || !m.isGreeter(oid) {
			continue
		}
		gr.with[oid] = true
		full, trainee := int64(0), int64(0)
		switch {
		case m.gr(gid) == "t" && m.gr(oid) == "f":
			full, trainee = oid, gid
		case m.gr(gid) == "f" && m.gr(oid) == "t":
			full, trainee = gid, oid
		default:
			continue
		}
		pair := [2]int64{full, trainee}
		if gr.mentored[pair] {
			continue
		}
		gr.mentored[pair] = true
		m.h.After(greeterMentorWait, func() {
			if m.greets[gr.newbie] != gr || m.h.ClientLocked(full) == nil || m.h.ClientLocked(trainee) == nil {
				return
			}
			m.send(full, map[string]any{"t": "greeter_rate", "kind": "mentor", "who": m.person(trainee), "token": m.token("mentor", full, trainee, gr.newbie)})
		})
	}
}

// armCheck looks at a greet every greetCheckEvery: it ends when the two are apart greetApart, or
// greetMost after it began.
func (m *greeters) armCheck(gr *greet) {
	gr.check = m.h.After(greetCheckEvery, func() {
		gr.check = nil
		if m.greets[gr.newbie] != gr {
			return
		}
		now := m.h.Now()
		nb, g := m.h.ClientLocked(gr.newbie), m.h.ClientLocked(gr.greeter)
		if nb == nil || g == nil {
			m.endGreet(gr, nb != nil)
			return
		}
		if now.Sub(gr.start) >= greetMost {
			m.endGreet(gr, true)
			return
		}
		if gr.arrived && (nb.Street() == "" || nb.Street() != g.Street()) {
			if gr.apartSince.IsZero() {
				gr.apartSince = now
			} else if now.Sub(gr.apartSince) >= greetApart {
				m.endGreet(gr, true)
				return
			}
		} else {
			gr.apartSince = time.Time{}
		}
		m.armCheck(gr)
	})
}

// endGreet closes a greet; ask: the new player is asked "Did <name> help?" (when the greeter arrived).
func (m *greeters) endGreet(gr *greet, ask bool) {
	if m.greets[gr.newbie] != gr {
		return
	}
	delete(m.greets, gr.newbie)
	if gr.check != nil {
		gr.check()
		gr.check = nil
	}
	if ask && gr.arrived && gr.token != "" {
		m.send(gr.newbie, map[string]any{"t": "greeter_rate", "kind": "newbie", "who": greeterPerson{ID: gr.greeter, Name: gr.name}, "token": gr.token})
	}
	if nb := m.h.ClientLocked(gr.newbie); nb != nil {
		m.refreshPlace(nb.Street())
	}
}

// token is a greet token the site trusts (RealtimeTicket::sign's shape, k "greet"): "" without a secret.
func (m *greeters) token(kind string, rater, greeter, newbie int64) string {
	if len(m.secret) == 0 {
		return ""
	}
	now := m.h.Now().Unix()
	raw, _ := json.Marshal(map[string]any{"k": "greet", "n": m.nonce(), "kind": kind, "rater": rater, "greeter": greeter, "newbie": newbie, "iat": now, "exp": now + int64(greetTokenLife/time.Second)})
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(body))
	return body + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// —— Summons between greeters (summon.go) ——

// freeSummon: from may summon to free of Teleportation V (main.js 3661, 3879): both greeters, from in a greeting location.
func (m *greeters) freeSummon(from, to int64) bool {
	cl := m.h.ClientLocked(from)
	return cl != nil && m.isGreeter(from) && m.isGreeter(to) && m.greetingStreet(cl.Street())
}

// —— Going ——

func (m *greeters) disconnected(cl *Client) {
	id := cl.ID()
	if s := m.summons[id]; s != nil {
		m.endSummons(s, greeterTextGone)
		// The page took the twig (greeter_twig.js modal_callback); a reload or a dropped socket ends the
		// summons here, so the next page is owed the twig back (R3; Glitch kept the summons on the
		// location, location.js 3937-4018, and lost nothing either).
		m.oweNone(s, "gone", "")
	}
	if gr := m.greets[id]; gr != nil {
		m.endGreet(gr, false)
	}
	for _, gr := range m.greets {
		if gr.greeter == id {
			m.endGreet(gr, true)
		}
	}
	for _, s := range m.summons {
		if stop := s.open[id]; stop != nil {
			stop()
			delete(s.open, id)
		}
	}
	for _, b := range m.backups {
		delete(b.open, id)
	}
	delete(m.paged, id)
	delete(m.unmuted, id)
	delete(m.heard, id)
	delete(m.rates, id)
	delete(m.greeting, id)
	delete(m.sentGr, id)
	delete(m.lastBack, id)
	m.sendRoster()
}

// —— The site's word ——

// setOverride is the site's greeter call: id's status from now on, over any list signed before.
func (m *greeters) setOverride(id int64, gr string) bool {
	m.override[id] = greeterWord{gr: gr, at: m.h.Now().Unix()}
	cl := m.h.ClientLocked(id)
	if cl != nil {
		m.h.SendLocked(cl, map[string]any{"t": "greeter_changed", "gr": gr})
	}
	m.statusChanged(id)
	return cl != nil
}

// adminGreeter is the site's greeter {"player":7,"gr":"f"|"t"|""}: 200 {"status":"sent"|"offline"}.
func adminGreeter(h *Hub, body []byte) (int, any) {
	var c struct {
		Player int64   `json:"player"`
		Gr     *string `json:"gr"`
	}
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 || c.Gr == nil || !chanGreeterWords[*c.Gr] {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["greeters.self"].(*greeters)
	if m == nil {
		return http.StatusOK, statusOf("offline")
	}
	if m.setOverride(c.Player, *c.Gr) {
		return http.StatusOK, statusOf("sent")
	}
	return http.StatusOK, statusOf("offline")
}
