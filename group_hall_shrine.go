package main

// Group shrines (stage 2A of the group halls, lane hallshrine; asked for on the Ideas board's group
// hall thread). All ours: GameServerJS keeps no group favor (groups/*.js), and a Giant's favor in
// Glitch is each player's own (items/include/shrines.js). The game stands a shrine to the group's
// Giant on its hall's street (public/js/group-hall-shrine.js); this module keeps which Giant that
// is, the members' vote that picks it, the group's favor and the perks it unlocks.
//
//   - Who decides (Austin's default, stage 2): the founder or an officer opens a vote for the
//     group's Giant (the site checks the role and sends the signed hall_vote_open). Not while one is
//     open, and at most once in hallVoteEvery from the last opening. It runs hallVoteFor; each member
//     has one vote (the site checks membership: signed hall_vote) and may change it while it runs.
//     At its end the Giant with the most votes becomes the group's; a tie at the top, or no votes,
//     keeps the Giant the group had (none before its first Giant).
//   - Group favor: a member who donates at the hall's shrine sends hall_shrine_give with the favor
//     the donation earned them (the game's donateToShrine dailyFavor, Glitch's own donation values:
//     10% of the base cost, within the day's cap). It counts while they stand on the hall's street,
//     for the group's Giant, at most hallGiveMax a gift and hallGiveDaily a member a game day. Their
//     own favor is the game's as at any shrine. Group favor is kept per Giant (as Glitch's favor is),
//     so a new Giant starts at its own count and an old one keeps what it had.
//   - Perks (hallShrinePerks): at each threshold of the Giant's group favor. The blessing is asked
//     here (hall_shrine_bless: once a game day a member, on the hall's street); the others are the
//     game's to show (the emblem on the hall's sign, a second Machine Room bonus roll in the hall's
//     own machine room, the blessing's energy).
//
// State file -hall-shrine-file (default realtime-hall-shrines.json beside -secret-file; off: memory
// only), written at each change and on shutdown, as group_hall_social_persist.go keeps open houses.
//
// Site to server (signed, teleport.go serviceHandlers):
//
//	POST ?call=hall_shrine    {"job":"692","group":12,"me":7}                 200 {"status":"ok","shrine":{…}}
//	POST ?call=hall_vote_open {"job":"692","group":12,"by":"Ada"}             200 {"status":"opened","shrine":{…}} | 409 {"status":"refused","why":"open|week|group","text":"…"}
//	POST ?call=hall_vote      {"job":"692","group":12,"voter":7,"giant":"alph"} 200 {"status":"voted","shrine":{…}} | 409 {"status":"refused","why":"closed|giant|group","text":"…"}
//
// Client to server:
//
//	{"t":"hall_shrine_sync","job":"692"}
//	{"t":"hall_shrine_give","job":"692","giant":"alph","favor":40}
//	{"t":"hall_shrine_bless","job":"692"}
//
// Server to client:
//
//	{"t":"hall_shrine","job":"692","shrine":{…}}       the asker; after a change, every member on the hall's street
//	{"t":"hall_shrine_blessed","job":"692","giant":"alph","mood":25,"energy":0,"day":n,"again":false}   again: asked twice the same game day
//	{"t":"hall_shrine_refused","job":"692","why":"…","text":"…"}
//	{"t":"channel_note","channel":"group:12","text":"…"}  a vote opened or ended, a perk unlocked
//
// The shrine view: {"giant":"alph","favor":1200,"perks":["blessing"],"next":{"id":"emblem","favor":2500},
// "vote":{"ends":ms,"by":"Ada","tally":{"alph":2},"votes":2,"mine":"alph"}|null,"last":{"at":ms,"giant":"alph","kept":false}|null,
// "nextVote":ms,"blessed":false,"given":40,"daily":2000}

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	hallVoteFor     = 72 * time.Hour     // a vote runs three days (Austin's default: "a few days")
	hallVoteEvery   = 7 * 24 * time.Hour // officers may open one a week at most
	hallGiveMax     = 1000               // the most one donation adds (a whole emblem's favor)
	hallGiveDaily   = 2000               // the most one member adds in a game day (ours)
	hallBlessMood   = 25                 // the blessing: an emblem's Caress (emblem_*.js caress, +25 mood)
	hallBlessEnergy = 20                 // the stronger blessing adds an emblem's Consider (+20 energy)

	hallShrineTextMember  = "Only the group's members can do that at its shrine." // ours
	hallShrineTextAway    = "You need to be at your group's hall to do that."     // ours
	hallShrineTextNone    = "Your group hasn't chosen its Giant yet."             // ours
	hallShrineTextBless   = "Your group's favor hasn't reached the blessing yet." // ours
	hallShrineTextBlessed = "You've had today's blessing. Come back tomorrow."    // ours
	hallShrineTextOpen    = "A vote for the group's Giant is already open."       // ours
	hallShrineTextWeek    = "Your group can hold one vote for its Giant a week."  // ours
	hallShrineTextGroup   = "That group doesn't own this hall."                   // ours
	hallShrineTextClosed  = "There's no vote open right now."                     // ours
	hallShrineTextGiant   = "That isn't one of the Giants."                       // ours
	hallShrineTextOff     = "The hall's shrine can't be reached right now."       // ours

	hallShrineWhySpend = "hall_shrine"
	hallShrineKeepSeen = 20_000
	hallShrineMaxQty   = 9999
)

var hallShrineOpRe = regexp.MustCompile(`^hshrine-[0-9a-f]{16}$`)

type hallShrineSpender interface {
	spend(op string, id int64, gave tradeGoods, why string) ledgerAnswer
}

// hallShrineGiants are the eleven Giants (the game's js/shrines.js GIANT_IDS).
var hallShrineGiants = map[string]string{
	"alph": "Alph", "cosma": "Cosma", "friendly": "Friendly", "grendaline": "Grendaline", "humbaba": "Humbaba",
	"lem": "Lem", "mab": "Mab", "pot": "Pot", "spriggan": "Spriggan", "ti": "Tii", "zille": "Zille",
}

// hallShrinePerk is one perk and the group favor with the Giant that unlocks it (the game's
// js/group-hall-shrine.js HALL_SHRINE_PERKS; tests compare them).
type hallShrinePerk struct {
	ID    string
	Favor int64
	Note  string // the group chat line when it unlocks: %s is the Giant
}

var hallShrinePerks = []hallShrinePerk{
	{"blessing", 1000, "can receive %s's blessing at the hall's shrine once a day (+25 mood)"},
	{"emblem", 2500, "will see %s's emblem on the hall's sign"},
	{"bonus", 5000, "get a second Machine Room bonus in the hall's machine room"},
	{"blessing2", 10000, "get +20 energy with %s's blessing too"},
}

type hallVote struct {
	Opened  int64            `json:"opened"` // ms
	Ends    int64            `json:"ends"`   // ms
	By      string           `json:"by,omitempty"`
	Ballots map[int64]string `json:"ballots,omitempty"` // member -> giant
	stop    func() bool
}

type hallVoteLast struct {
	At    int64  `json:"at"`
	Giant string `json:"giant"`
	Kept  bool   `json:"kept,omitempty"` // a tie or no votes kept the Giant
}

type hallShrineDay struct {
	Day     int64 `json:"day"`
	Given   int64 `json:"given,omitempty"`
	Blessed bool  `json:"blessed,omitempty"`
}

// hallShrineRec is one hall's shrine.
type hallShrineRec struct {
	Group    int64                    `json:"group"`
	Giant    string                   `json:"giant,omitempty"`
	Favor    map[string]int64         `json:"favor,omitempty"` // giant -> the group's favor with it
	Vote     *hallVote                `json:"vote,omitempty"`
	LastOpen int64                    `json:"lastOpen,omitempty"` // ms the last vote opened
	Last     *hallVoteLast            `json:"last,omitempty"`
	Days     map[int64]*hallShrineDay `json:"days,omitempty"` // member -> today's gifts and blessing
}

type hallShrines struct {
	h            *Hub
	recs         map[string]*hallShrineRec // hall job -> its shrine
	rates        map[string]*bucket
	spender      hallShrineSpender
	requireSpend bool // when true and spender != nil, reject legacy favor-only frames lacking op/class/qty
	seenOps      map[string]bool
	spawn        func(func())

	path    string
	resumed bool
}

var hallShrineFileFlag = flag.String("hall-shrine-file", "", "file that keeps the group halls' shrines: each group's Giant, its vote and its favor (default: realtime-hall-shrines.json beside -secret-file; off: memory only)")

// hallShrineFileForTest lets a test give the module a state file; under go test the flag is ignored.
var hallShrineFileForTest string

type hallShrineFile struct {
	V    int                       `json:"v"`
	Recs map[string]*hallShrineRec `json:"halls,omitempty"`
}

func init() {
	modules = append(modules, newHallShrines)
	serviceHandlers["hall_shrine"] = hallShrineService
	serviceHandlers["hall_vote_open"] = hallVoteOpenService
	serviceHandlers["hall_vote"] = hallVoteService
}

func newHallShrines(h *Hub) Module {
	m := &hallShrines{
		h:       h,
		recs:    map[string]*hallShrineRec{},
		rates:   map[string]*bucket{},
		seenOps: map[string]bool{},
		spawn:   func(fn func()) { go fn() },
	}
	if !testing.Testing() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if hl, ok := site.(*httpLedger); ok && hl != nil {
				m.spender = hl
			}
		}
	}
	m.path = statePath(hallShrineFileForTest, hallShrineFileFlag, "realtime-hall-shrines.json")
	if m.path != "" {
		if err := m.load(); err != nil {
			log.Printf("hall shrines %s: %v (kept in memory only)", m.path, err)
			m.path = ""
		}
	}
	if !testing.Testing() && m.hasVotes() {
		h.After(time.Second, m.resume)
	}
	return m
}

func (m *hallShrines) Register(r *Registry) {
	r.Handle("hall_shrine_sync", func(cl *Client, raw json.RawMessage) {
		if hallFeatures {
			m.sync(cl, raw)
		}
	})
	r.Handle("hall_shrine_give", func(cl *Client, raw json.RawMessage) {
		if hallFeatures {
			m.give(cl, raw)
		}
	})
	r.Handle("hall_shrine_bless", func(cl *Client, raw json.RawMessage) {
		if hallFeatures {
			m.bless(cl, raw)
		}
	})
	r.OnConnect(func(*Client) { m.resume() })
	r.OnShutdown(func() { m.save() })
	r.Provide("hallshrines.self", m)
}

func (m *hallShrines) proj() *projects {
	p, _ := m.h.ProvidedLocked("projects.self").(*projects)
	return p
}

// hallShrineDayOf is the game day of ms (objects.go's game days, 4 hours).
func hallShrineDayOf(ms int64) int64 { return floorDiv(ms-gameEpochMs, gameDayMs) }

// owner is hall job's owning group (zero when it is not built and owned) and its street.
func (m *hallShrines) owner(job string) (hallGroup, string) {
	p := m.proj()
	if p == nil {
		return hallGroup{}, ""
	}
	r := p.st.Jobs[job]
	t, ok := p.t.Jobs[job]
	if !ok || t.Kind != "hall" || r == nil || r.Hall == nil || !r.Hall.Owned || r.Hall.Group.ID <= 0 {
		return hallGroup{}, ""
	}
	return r.Hall.Group, t.Street
}

// rec is hall job's shrine for group, made fresh when the hall has a new owner.
func (m *hallShrines) rec(job string, group int64) *hallShrineRec {
	r := m.recs[job]
	if r == nil || r.Group != group {
		if r != nil && r.Vote != nil && r.Vote.stop != nil {
			r.Vote.stop()
		}
		r = &hallShrineRec{Group: group}
		m.recs[job] = r
	}
	return r
}

func (m *hallShrines) allow(kind string, cl *Client, burst float64, every time.Duration) bool {
	key := kind + ":" + strconv.FormatInt(cl.ID(), 10)
	b := m.rates[key]
	if b == nil {
		b = &bucket{}
		m.rates[key] = b
	}
	if !b.take(m.h.Now(), burst, every) {
		m.h.ErrorLocked(cl, "slow_down", "Slow down a little.")
		return false
	}
	return true
}

// perksOf are the perks group favor `favor` has unlocked, in order.
func hallShrinePerksOf(favor int64) []string {
	out := []string{}
	for _, p := range hallShrinePerks {
		if favor >= p.Favor {
			out = append(out, p.ID)
		}
	}
	return out
}

// view is the shrine as member `me` reads it (me 0: nobody's ballot or day).
func (m *hallShrines) view(r *hallShrineRec, me int64) map[string]any {
	now := m.h.Now().UnixMilli()
	favor := int64(0)
	if r.Giant != "" {
		favor = r.Favor[r.Giant]
	}
	out := map[string]any{"giant": r.Giant, "favor": favor, "perks": hallShrinePerksOf(favor), "next": nil, "vote": nil, "last": nil, "daily": hallGiveDaily}
	if r.Giant != "" {
		for _, p := range hallShrinePerks {
			if favor < p.Favor {
				out["next"] = map[string]any{"id": p.ID, "favor": p.Favor}
				break
			}
		}
	}
	if v := r.Vote; v != nil {
		tally := map[string]int{}
		for _, g := range v.Ballots {
			tally[g]++
		}
		out["vote"] = map[string]any{"opened": v.Opened, "ends": v.Ends, "by": v.By, "tally": tally, "votes": len(v.Ballots), "mine": v.Ballots[me]}
	}
	if r.Last != nil {
		out["last"] = r.Last
	}
	next := int64(0)
	if r.LastOpen > 0 {
		next = r.LastOpen + hallVoteEvery.Milliseconds()
	}
	if next < now {
		next = now
	}
	out["nextVote"] = next
	day := r.Days[me]
	today := hallShrineDayOf(now)
	out["blessed"] = day != nil && day.Day == today && day.Blessed
	given := int64(0)
	if day != nil && day.Day == today {
		given = day.Given
	}
	out["given"] = given
	return out
}

// frame is the hall_shrine message for member me.
func (m *hallShrines) frame(job string, r *hallShrineRec, me int64) map[string]any {
	return map[string]any{"t": "hall_shrine", "job": job, "group": r.Group, "shrine": m.view(r, me)}
}

// tell sends the shrine to every member standing on the hall's street.
func (m *hallShrines) tell(job string, r *hallShrineRec) {
	_, street := m.owner(job)
	p := m.proj()
	if street == "" || p == nil {
		return
	}
	told := map[int64]bool{}
	for _, name := range []string{"G" + street[1:], "L" + street[1:]} {
		for _, cl := range m.h.StreetLocked(name) {
			if told[cl.ID()] || !p.hallMember(cl.ID(), r.Group) {
				continue
			}
			told[cl.ID()] = true
			m.h.SendLocked(cl, m.frame(job, r, cl.ID()))
		}
	}
}

func (m *hallShrines) note(group int64, text string) {
	if ch, _ := m.h.ProvidedLocked("channels.self").(*channels); ch != nil && group > 0 && text != "" {
		ch.groupNote(group, text)
	}
}

func (m *hallShrines) refuse(cl *Client, job, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "hall_shrine_refused", "job": job, "why": why, "text": text})
}

// memberHere: cl is in hall job's group (the site's signed list) and, when `here`, on its street.
// Answers the group and its shrine, or refuses and answers nil.
func (m *hallShrines) memberHere(cl *Client, job string, here bool) (hallGroup, *hallShrineRec) {
	g, street := m.owner(job)
	p := m.proj()
	if g.ID <= 0 || p == nil {
		m.refuse(cl, job, "hall", hallTextNotBuilt)
		return hallGroup{}, nil
	}
	if !p.hallMember(cl.ID(), g.ID) {
		m.refuse(cl, job, "member", hallShrineTextMember)
		return hallGroup{}, nil
	}
	if here && !sameStreet(cl.Street(), street) {
		m.refuse(cl, job, "away", hallShrineTextAway)
		return hallGroup{}, nil
	}
	r := m.rec(job, g.ID)
	m.settle(job, r)
	return g, r
}

func hallShrineJob(raw json.RawMessage) string {
	var msg struct {
		Job string `json:"job"`
	}
	if json.Unmarshal(raw, &msg) != nil || !hallJobRe.MatchString(msg.Job) {
		return ""
	}
	return msg.Job
}

// sync answers the shrine to a member, anywhere; to anyone else only its Giant and perks.
func (m *hallShrines) sync(cl *Client, raw json.RawMessage) {
	if !m.allow("hallshrine", cl, 6, 2*time.Second) {
		return
	}
	job := hallShrineJob(raw)
	if job == "" {
		return
	}
	g, _ := m.owner(job)
	p := m.proj()
	if g.ID <= 0 || p == nil {
		return
	}
	r := m.rec(job, g.ID)
	m.settle(job, r)
	if !p.hallMember(cl.ID(), g.ID) {
		// Anyone may see the Giant and its perks (the emblem on the hall's sign by its public lot).
		m.h.SendLocked(cl, map[string]any{"t": "hall_shrine", "job": job, "group": r.Group, "shrine": m.publicView(r)})
		return
	}
	m.h.SendLocked(cl, m.frame(job, r, cl.ID()))
}

// publicView is the shrine as anyone outside the group sees it: the Giant and its perks.
func (m *hallShrines) publicView(r *hallShrineRec) map[string]any {
	favor := int64(0)
	if r.Giant != "" {
		favor = r.Favor[r.Giant]
	}
	return map[string]any{"giant": r.Giant, "favor": favor, "perks": hallShrinePerksOf(favor), "public": true}
}

// give counts a member's donation at the hall's shrine toward the group's favor with its Giant.
func (m *hallShrines) give(cl *Client, raw json.RawMessage) {
	if !m.allow("hallgive", cl, 4, 2*time.Second) {
		return
	}
	var msg struct {
		Job   string `json:"job"`
		Giant string `json:"giant"`
		Favor int64  `json:"favor"`
		Class string `json:"class"`
		Qty   int    `json:"qty"`
		Op    string `json:"op"`
	}
	if json.Unmarshal(raw, &msg) != nil || !hallJobRe.MatchString(msg.Job) || msg.Favor <= 0 {
		return
	}
	g, r := m.memberHere(cl, msg.Job, true)
	if r == nil {
		return
	}
	if r.Giant == "" {
		m.refuse(cl, msg.Job, "giant", hallShrineTextNone)
		return
	}
	if msg.Giant != r.Giant {
		// A shrine drawn before the vote's end: the gift is the member's own, not the group's.
		m.h.SendLocked(cl, m.frame(msg.Job, r, cl.ID()))
		return
	}
	hasSpendFields := msg.Op != "" || msg.Class != "" || msg.Qty != 0
	if hasSpendFields || (m.spender != nil && m.requireSpend) {
		if !hallShrineOpRe.MatchString(msg.Op) || !itemClassRe.MatchString(msg.Class) || msg.Qty <= 0 || msg.Qty > hallShrineMaxQty {
			m.refuse(cl, msg.Job, "invalid", "That donation could not be verified.")
			return
		}
		if m.seenOps[msg.Op] {
			m.refuse(cl, msg.Job, "already", "That donation was already counted.")
			return
		}
		if len(m.seenOps) >= hallShrineKeepSeen {
			m.seenOps = map[string]bool{}
		}
		m.seenOps[msg.Op] = true
		if m.spender != nil {
			id, name, job, giant, favor, op, class, qty := cl.ID(), cl.Name(), msg.Job, msg.Giant, msg.Favor, msg.Op, msg.Class, msg.Qty
			site := m.spender
			gave := tradeGoods{Items: []tradeItem{{C: class, N: qty}}}
			m.spawn(func() {
				a := site.spend(op, id, gave, hallShrineWhySpend)
				m.h.After(0, func() { m.givenSpent(id, name, job, giant, favor, op, a) })
			})
			return
		}
	}
	m.applyGive(cl.ID(), cl.Name(), msg.Job, g.ID, r, msg.Favor)
}

func (m *hallShrines) givenSpent(id int64, name, job, giant string, favor int64, op string, a ledgerAnswer) {
	cl := m.h.ClientLocked(id)
	if a.Status != "settled" {
		if a.Status == "" {
			delete(m.seenOps, op)
		}
		if cl != nil {
			why, text := "off", hallShrineTextOff
			if a.Status == "refused" || a.Status == "void" {
				why, text = "refused", refusedText(&a, "That donation could not be settled.")
			}
			m.refuse(cl, job, why, text)
		}
		return
	}
	g, _ := m.owner(job)
	p := m.proj()
	if g.ID <= 0 || p == nil || !p.hallMember(id, g.ID) {
		return
	}
	r := m.rec(job, g.ID)
	m.settle(job, r)
	if r.Giant != giant {
		if cl != nil {
			m.h.SendLocked(cl, m.frame(job, r, id))
		}
		return
	}
	m.applyGive(id, name, job, g.ID, r, favor)
}

func (m *hallShrines) applyGive(id int64, name, job string, groupID int64, r *hallShrineRec, favor int64) {
	now := m.h.Now().UnixMilli()
	today := hallShrineDayOf(now)
	if r.Days == nil {
		r.Days = map[int64]*hallShrineDay{}
	}
	day := r.Days[id]
	if day == nil || day.Day != today {
		day = &hallShrineDay{Day: today}
		r.Days[id] = day
	}
	add := favor
	if add > hallGiveMax {
		add = hallGiveMax
	}
	if room := hallGiveDaily - day.Given; add > room {
		add = room
	}
	if add > 0 {
		if r.Favor == nil {
			r.Favor = map[string]int64{}
		}
		before := r.Favor[r.Giant]
		r.Favor[r.Giant] = before + add
		day.Given += add
		giant := hallShrineGiants[r.Giant]
		for _, p := range hallShrinePerks {
			if before < p.Favor && before+add >= p.Favor {
				m.note(groupID, name+"'s gift to "+giant+" brought the group's favor to "+commas(p.Favor)+": members "+strings.ReplaceAll(p.Note, "%s", giant)+".")
			}
		}
		m.save()
	}
	m.tell(job, r) // the giver stands there too
}

// bless gives a member the Giant's blessing, once a game day, once the group's favor has it.
func (m *hallShrines) bless(cl *Client, raw json.RawMessage) {
	if !m.allow("hallbless", cl, 3, 2*time.Second) {
		return
	}
	job := hallShrineJob(raw)
	if job == "" {
		return
	}
	_, r := m.memberHere(cl, job, true)
	if r == nil {
		return
	}
	if r.Giant == "" {
		m.refuse(cl, job, "giant", hallShrineTextNone)
		return
	}
	favor := r.Favor[r.Giant]
	perks := hallShrinePerksOf(favor)
	if len(perks) == 0 {
		m.refuse(cl, job, "favor", hallShrineTextBless)
		return
	}
	today := hallShrineDayOf(m.h.Now().UnixMilli())
	if r.Days == nil {
		r.Days = map[int64]*hallShrineDay{}
	}
	day := r.Days[cl.ID()]
	if day == nil || day.Day != today {
		day = &hallShrineDay{Day: today}
		r.Days[cl.ID()] = day
	}
	energy := 0
	if favor >= hallShrinePerks[len(hallShrinePerks)-1].Favor {
		energy = hallBlessEnergy
	}
	// Asked again the same game day (a page that lost the answer): the same answer, marked again;
	// the page applies one blessing a game day (its own record of the day).
	again := day.Blessed
	if !again {
		day.Blessed = true
		m.save()
	}
	m.h.SendLocked(cl, map[string]any{"t": "hall_shrine_blessed", "job": job, "giant": r.Giant, "mood": hallBlessMood, "energy": energy, "day": today, "again": again})
	m.h.SendLocked(cl, m.frame(job, r, cl.ID()))
}

// commas writes n with thousands commas ("10,000").
func commas(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// —— The vote ——

// settle ends hall job's vote once its time is up: the Giant with the most votes, a tie keeping the Giant.
func (m *hallShrines) settle(job string, r *hallShrineRec) {
	v := r.Vote
	if v == nil || m.h.Now().UnixMilli() < v.Ends {
		return
	}
	if v.stop != nil {
		v.stop()
	}
	r.Vote = nil
	winner, kept := hallVoteWinner(v.Ballots, r.Giant)
	r.Giant = winner
	r.Last = &hallVoteLast{At: v.Ends, Giant: winner, Kept: kept}
	m.note(r.Group, hallVoteEndText(winner, kept))
	m.save()
	m.tell(job, r)
}

// hallVoteWinner is the Giant with the most ballots; a tie at the top, or none, keeps `current`.
func hallVoteWinner(ballots map[int64]string, current string) (string, bool) {
	tally := map[string]int{}
	for _, g := range ballots {
		if hallShrineGiants[g] != "" {
			tally[g]++
		}
	}
	best, top, tie := "", 0, false
	ids := make([]string, 0, len(tally))
	for g := range tally {
		ids = append(ids, g)
	}
	sort.Strings(ids)
	for _, g := range ids {
		switch n := tally[g]; {
		case n > top:
			best, top, tie = g, n, false
		case n == top:
			tie = true
		}
	}
	if best == "" || tie {
		return current, true
	}
	return best, false
}

func hallVoteEndText(winner string, kept bool) string {
	name := hallShrineGiants[winner]
	switch {
	case winner == "":
		return "The vote for the group's Giant is over with no Giant chosen: a tie, or no votes."
	case kept:
		return "The vote for the group's Giant is over: a tie, or no votes, so the group's Giant stays " + name + "."
	default:
		return "The vote for the group's Giant is over: the group's Giant is " + name + ". Its shrine stands in the hall."
	}
}

// armVote ends vote v of hall job at its end.
func (m *hallShrines) armVote(job string, r *hallShrineRec) {
	v := r.Vote
	if v == nil {
		return
	}
	if v.stop != nil {
		v.stop()
	}
	wait := time.Duration(v.Ends-m.h.Now().UnixMilli()) * time.Millisecond
	if wait < 0 {
		wait = 0
	}
	v.stop = m.h.After(wait, func() {
		if cur := m.recs[job]; cur == r && r.Vote == v {
			m.settle(job, r)
		}
	})
}

func (m *hallShrines) hasVotes() bool {
	for _, r := range m.recs {
		if r != nil && r.Vote != nil {
			return true
		}
	}
	return false
}

// resume arms the end of every vote the state file brought back, once (or settles one that ended).
func (m *hallShrines) resume() {
	if m.resumed {
		return
	}
	m.resumed = true
	jobs := make([]string, 0, len(m.recs))
	for job := range m.recs {
		jobs = append(jobs, job)
	}
	sort.Strings(jobs)
	for _, job := range jobs {
		r := m.recs[job]
		if r == nil || r.Vote == nil || r.Vote.stop != nil {
			continue
		}
		if m.h.Now().UnixMilli() >= r.Vote.Ends {
			m.settle(job, r)
			continue
		}
		m.armVote(job, r)
	}
}

// —— The site's calls ——

type hallShrineCall struct {
	Job   string `json:"job"`
	Group int64  `json:"group"`
	Me    int64  `json:"me"`
	Voter int64  `json:"voter"`
	Giant string `json:"giant"`
	By    string `json:"by"`
}

// hallShrineCallRec reads a site call: the hall's shrine under the hub lock (held by the caller),
// or the answer to give.
func hallShrineCallRec(h *Hub, body []byte) (*hallShrines, *hallShrineCall, *hallShrineRec, int, any) {
	var c hallShrineCall
	if json.Unmarshal(body, &c) != nil || !hallJobRe.MatchString(c.Job) || c.Group <= 0 {
		return nil, nil, nil, http.StatusBadRequest, adminBad
	}
	m, _ := h.provided["hallshrines.self"].(*hallShrines)
	if m == nil {
		return nil, nil, nil, http.StatusServiceUnavailable, map[string]string{"status": "refused", "why": "off", "text": hallShrineTextOff}
	}
	m.resume()
	g, _ := m.owner(c.Job)
	if g.ID != c.Group {
		return nil, nil, nil, http.StatusConflict, map[string]string{"status": "refused", "why": "group", "text": hallShrineTextGroup}
	}
	r := m.rec(c.Job, c.Group)
	m.settle(c.Job, r)
	return m, &c, r, 0, nil
}

func hallShrineService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, c, r, code, answer := hallShrineCallRec(h, body)
	if m == nil {
		return code, answer
	}
	return http.StatusOK, map[string]any{"status": "ok", "shrine": m.view(r, c.Me)}
}

func hallVoteOpenService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, c, r, code, answer := hallShrineCallRec(h, body)
	if m == nil {
		return code, answer
	}
	now := m.h.Now().UnixMilli()
	if r.Vote != nil {
		return http.StatusConflict, map[string]string{"status": "refused", "why": "open", "text": hallShrineTextOpen}
	}
	if r.LastOpen > 0 && now < r.LastOpen+hallVoteEvery.Milliseconds() {
		return http.StatusConflict, map[string]string{"status": "refused", "why": "week", "text": hallShrineTextWeek}
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	r.Vote = &hallVote{Opened: now, Ends: now + hallVoteFor.Milliseconds(), By: by, Ballots: map[int64]string{}}
	r.LastOpen = now
	m.armVote(c.Job, r)
	m.note(r.Group, by+" opened a vote for the group's Giant. Every member has one vote, at the hall's shrine or in Groups, for the next three days.")
	m.save()
	m.tell(c.Job, r)
	return http.StatusOK, map[string]any{"status": "opened", "shrine": m.view(r, c.Me)}
}

func hallVoteService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, c, r, code, answer := hallShrineCallRec(h, body)
	if m == nil {
		return code, answer
	}
	if c.Voter <= 0 {
		return http.StatusBadRequest, adminBad
	}
	if hallShrineGiants[c.Giant] == "" {
		return http.StatusConflict, map[string]string{"status": "refused", "why": "giant", "text": hallShrineTextGiant}
	}
	if r.Vote == nil {
		return http.StatusConflict, map[string]string{"status": "refused", "why": "closed", "text": hallShrineTextClosed}
	}
	if r.Vote.Ballots == nil {
		r.Vote.Ballots = map[int64]string{}
	}
	r.Vote.Ballots[c.Voter] = c.Giant
	m.save()
	m.tell(c.Job, r)
	return http.StatusOK, map[string]any{"status": "voted", "shrine": m.view(r, c.Voter)}
}

// —— The state file ——

func (m *hallShrines) load() error {
	var f hallShrineFile
	ok, err := readStateFile("hall shrines", m.path, &f)
	if err != nil || !ok {
		return err
	}
	today := hallShrineDayOf(m.h.Now().UnixMilli())
	for job, r := range f.Recs {
		if r == nil || r.Group <= 0 || !hallJobRe.MatchString(job) {
			continue
		}
		if r.Giant != "" && hallShrineGiants[r.Giant] == "" {
			r.Giant = ""
		}
		for id, d := range r.Days {
			if d == nil || d.Day != today {
				delete(r.Days, id)
			}
		}
		m.recs[job] = r
	}
	m.resumed = !m.hasVotes()
	log.Printf("hall shrines %s: %d halls", m.path, len(m.recs))
	return nil
}

// save writes the shrines now; false when it could not.
func (m *hallShrines) save() bool {
	if m.path == "" {
		return true
	}
	today := hallShrineDayOf(m.h.Now().UnixMilli())
	f := hallShrineFile{V: 1, Recs: map[string]*hallShrineRec{}}
	for job, r := range m.recs {
		if r == nil {
			continue
		}
		cp := *r
		cp.Days = map[int64]*hallShrineDay{}
		for id, d := range r.Days {
			if d != nil && d.Day == today {
				cp.Days[id] = d
			}
		}
		f.Recs[job] = &cp
	}
	b, err := json.Marshal(f)
	if err == nil {
		err = writeStateSoon(m.path, b)
	}
	if err != nil {
		log.Printf("hall shrines %s: %v", m.path, err)
		return false
	}
	return true
}
