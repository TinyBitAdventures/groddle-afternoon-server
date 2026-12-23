package main

// Group hall goals, stage 2B (lane hallgoals, 2026-12-08; players' ideas).
// Ours, all of it: Glitch's groups had no weekly goal and no shared seed. The model is Glitch's
// week-long world feats and street projects (GameServerJS groups/feat.js, quests/job_*.js): one
// shared counter the server keeps, everyone's part in it, a reward to everyone who put something in.
// The rules, the pool and the words are the game's public/js/hall-goals.js; its table comes from
// there (data/hall-goals.json, the game's tools/build-realtime-hall-goals.mjs).
//
//   - Giant's Request: each game week (eight game days, Hairday to Fabday: 32 real hours) a group
//     that owns a hall gets one request from a Giant, its chosen Giant's when it has one (lane
//     hallshrine offers Provide("hallshrine.giant"), func(group int64) string), else one picked by the
//     group and the week. Bring N of a class (the site's ledger spends it, why hall_request) or do N
//     of a verb (the client reports what it did, paced as feats.go paces acts). N scales with the
//     group's active members: those who asked for the goals in the last two weeks, 2 to 12. When it
//     is met every contributor gets favor with the Giant and mood (hall_goal_reward, the client's to
//     apply, kept until acked) and a few upgrade materials by mail (credits.put, why hall_goal), and
//     the hall's count of fulfilled requests goes up (the charter shows it).
//   - The mystery seed: with the hall's Community Garden built (hall<job>-garden done) a member on
//     the hall street plants the group's seed, one a week. Each of its four stages needs a water, a
//     fertilize and a song from at least two different members (one in a group of one) and 20 real
//     hours; at the last it is ready, and any member harvests it: every member who tended it gets a
//     share of its fruit by mail, more for more tending. What it grows into is the server's and stays
//     out of every answer until it is ready.
//
//   - #1548 (Austin 2026-12-18) / I555 (Austin Option A, 2026-12-20): a member's share of the week's
//     request is adaptively capped by active group size for the first 12 hours of the week (1 active:
//     uncapped; 2: 65%; 3: 50%; 4: 40%; 5-7: 30%; 8+: 15% (#1739/I735), matching projects.go projectCapWindow and
//     projectCapMinNeed); then the cap lifts so even a partially inactive group can finish. Counted
//     per character, as street projects count. A give or an act report past it is cut to what is left
//     of the share; a give's part in flight with the ledger counts toward it, so two gives at once
//     cannot pass it.
//
// On by default since v0.100.0 (Austin 2026-12-08: the Group Halls land in this release) while the
// hall work is on (hall_features.go); GRODDLE_HALL_GOALS=0 is its kill switch.
//
// Client to server:
//
//	{"t":"hall_goals_sync","group":12}                                   the goals, and you watch them while online
//	{"t":"hall_req_add","group":12,"act":"mine","n":1}                   an act request: what you did
//	{"t":"hall_req_give","group":12,"op":"hreq-<16 hex>","class":"plank","n":10}   a give request: the ledger spends it
//	{"t":"hall_seed_plant","group":12}                                   on the hall street
//	{"t":"hall_seed_tend","group":12,"verb":"water|fertilize|sing"}      on the hall street
//	{"t":"hall_seed_harvest","group":12}                                 on the hall street
//	{"t":"hall_goal_ack","id":"hgr-…"}                                   you applied a hall_goal_reward and saved
//
// Server to client:
//
//	{"t":"hall_goals","on":true,"group":12,"job":"692","week":{"n","start","end"},"active":n,"fulfilled":n,
//	     "req":{"id","giant","target","total","mine","done","by":[{"id","name","n"}],"cap","capLeft","capLiftsAt"(while the cap holds)}|null,
//	     "seed":{"stage","kind"(ready only),"planted","stageAt","growAt","helpers","tends":{"water":[uid]…},"by":[…],"harvested"}|null,
//	     "garden":bool,"canPlant":bool,"plantedWeek":bool}   answering a sync, and to every watcher on a change
//	{"t":"hall_goals","on":false,"group":12}                             the goals are off (or the group's hall is not yours)
//	{"t":"hall_goal_said","group":12,"ok":bool,"what":"add|give|plant|tend|harvest","op":"…","n":n,"why":"…","text":"…"}  to the asker
//	     (a give or an add cut to the share left: ok, "n" what counts, "capped":true, "text" the cap's words; none left: why "cap")
//	{"t":"hall_goal_reward","id":"hgr-…","group":12,"kind":"request|seed","giant":"…","favor":n,"mood":n,"items":[{"c","n"}],"label":"…"}
//
// The site's call (signed, teleport.go serviceHandlers): hall_goals {"group":12} answers the same
// goals without anyone's "mine" (src/HallGoals.php, the group page and the charter).
//
// Persistence: -hall-goals-file (default realtime-hall-goals.json beside -secret-file; off: memory
// only), written soon after every change, and on shutdown.

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

//go:embed data/hall-goals.json
var hallGoalsJSON []byte

// hallGoalsOn: the hall goals are switched on; on unless GRODDLE_HALL_GOALS=0.
var hallGoalsOn = hallSwitch("GRODDLE_HALL_GOALS")

var hallGoalsFileFlag = flag.String("hall-goals-file", "", "file that keeps the group halls' weekly requests and mystery seeds (default: realtime-hall-goals.json beside -secret-file; off: memory only)")

// hallGoalsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var hallGoalsFileForTest string

const (
	hallGoalsWhySpend  = "hall_request" // LedgerSpend.php's why for a give request
	hallGoalsWhyCredit = "hall_goal"    // LedgerCredits.php's why: the rewards' and the harvest's items, by mail
	hallGoalsKeepOps   = 400            // spend ids a group remembers
	hallGoalsGiveMax   = 500            // the most one give brings
	hallGoalsAddMax    = 100            // the most one act report counts
	hallGoalsKeepNames = 60             // contributors listed in an answer

	hallGoalsTextMembers = "Only members of the group can help with its request."                           // ours
	hallGoalsTextNoHall  = "Your group needs a built hall for that."                                        // ours
	hallGoalsTextDone    = "This week's request is already done."                                           // ours
	hallGoalsTextNotThat = "That isn't what this week's request asks for."                                  // ours
	hallGoalsTextPace    = "That's a lot at once. Give it a moment and it will count."                      // ours
	hallGoalsTextBad     = "That did not work. Try again in a moment."                                      // ours
	hallGoalsTextShort   = "You don't have that many."                                                      // ours
	hallGoalsTextStreet  = "You need to be on your group's hall street for that."                           // ours
	hallGoalsTextGarden  = "Your group needs its Community Garden built first."                             // ours
	hallGoalsTextWeek    = "Your group has planted its seed this week. Another can go in next week."        // ours
	hallGoalsTextGrowing = "Your group's mystery seed is already growing."                                  // ours
	hallGoalsTextNoSeed  = "There is no mystery seed growing."                                              // ours
	hallGoalsTextTended  = "You already did that at this stage. Someone else can."                          // ours
	hallGoalsTextNotYet  = "It isn't ready to harvest yet."                                                 // ours
	hallGoalsTextReady   = "It's ready to harvest: it needs no more tending."                               // ours
	hallGoalsTextGone    = "Someone has just harvested it."                                                 // ours
	hallGoalsTextOff     = "The hall's requests can't be used right now."                                   // ours
	hallGoalsTextSpend   = "Your things could not be taken just now, so nothing was used. Try again later." // ours
)

var (
	hallGoalsOpRe   = regexp.MustCompile(`^hreq-[0-9a-f]{16}$`)
	hallGoalsAckRe  = regexp.MustCompile(`^hg[rs]-[0-9a-z-]{1,64}$`)
	hallGoalsVerbRe = regexp.MustCompile(`^[a-z_]{1,24}$`)
)

// —— The table (the game's public/js/hall-goals.js) ——

type hallReqDef struct {
	ID    string      `json:"id"`
	Giant string      `json:"giant"`
	Act   string      `json:"act,omitempty"`
	Give  string      `json:"give,omitempty"`
	Per   int64       `json:"per"`
	Favor int64       `json:"favor"`
	Mood  int64       `json:"mood"`
	Items []tradeItem `json:"items"`
}

type hallGoalsTable struct {
	V        int   `json:"v"`
	EpochMs  int64 `json:"epochMs"`
	DayMs    int64 `json:"dayMs"`
	YearMs   int64 `json:"yearMs"`
	ActiveMs int64 `json:"activeMs"`
	Members  struct {
		Min int64 `json:"min"`
		Max int64 `json:"max"`
	} `json:"members"`
	Giants []string `json:"giants"`
	Acts   map[string]struct {
		Pace  float64 `json:"pace"`  // a player's most in paceMs
		Burst float64 `json:"burst"` // held at most
	} `json:"acts"`
	PaceMs int64        `json:"paceMs"`
	Pool   []hallReqDef `json:"pool"`
	Seed   struct {
		Kinds   []string          `json:"kinds"`
		Fruit   map[string]string `json:"fruit"`
		Labels  map[string]string `json:"labels"`
		Ready   int               `json:"ready"`
		Tends   []string          `json:"tends"`
		Helpers int               `json:"helpers"`
		StageMs int64             `json:"stageMs"`
		Share   struct {
			Base int64 `json:"base"`
			Per  int64 `json:"per"`
			Max  int64 `json:"max"`
		} `json:"share"`
	} `json:"seed"`
}

// —— State ——

type hallHelper struct {
	Name string `json:"name"`
	N    int64  `json:"n"`
}

type hallReq struct {
	Week   int64                  `json:"week"`
	ID     string                 `json:"id"`
	Giant  string                 `json:"giant"`
	Target int64                  `json:"target"`
	Total  int64                  `json:"total"`
	By     map[string]*hallHelper `json:"by,omitempty"` // player id -> their part
	Done   int64                  `json:"done,omitempty"`
	held   map[int64]int64        // #1548: player id -> a give's part with the ledger now (counts toward the cap)
}

type hallSeed struct {
	Kind      string                 `json:"kind"`
	Week      int64                  `json:"week"`
	Planted   int64                  `json:"planted"`
	By        string                 `json:"by"`
	Stage     int                    `json:"stage"`
	StageAt   int64                  `json:"stageAt"`
	Tends     map[string][]int64     `json:"tends,omitempty"`   // this stage: verb -> who did it
	Tenders   map[string]*hallHelper `json:"tenders,omitempty"` // player id -> how often they tended
	Harvested int64                  `json:"harvested,omitempty"`
}

type hallGoalReward struct {
	ID    string      `json:"id"`
	Group int64       `json:"group"`
	Kind  string      `json:"kind"` // request | seed
	Giant string      `json:"giant,omitempty"`
	Favor int64       `json:"favor,omitempty"`
	Mood  int64       `json:"mood,omitempty"`
	Items []tradeItem `json:"items"`
	Label string      `json:"label,omitempty"`
}

type hallGoalCredit struct {
	ID    string     `json:"id"`
	User  int64      `json:"user"`
	Goods tradeGoods `json:"goods"`
}

type hallGoalGroup struct {
	Job        string                      `json:"job,omitempty"`
	Seen       map[string]int64            `json:"seen,omitempty"` // player id -> ms they last asked
	Req        *hallReq                    `json:"req,omitempty"`
	Fulfilled  int64                       `json:"fulfilled,omitempty"`
	Seed       *hallSeed                   `json:"seed,omitempty"`
	SeedWeek   int64                       `json:"seedWeek,omitempty"` // the week a seed was last planted, plus one (0: never)
	Owed       map[string][]hallGoalReward `json:"owed,omitempty"`     // player id -> rewards not yet acked
	Ops        map[string]int64            `json:"ops,omitempty"`      // give spend ids seen -> ms
	LastSeed   *hallSeed                   `json:"lastSeed,omitempty"` // the last one harvested (its kind shown)
	growTimer  func() bool
	growTimerA int64
}

type hallGoalsFile struct {
	V       int                       `json:"v"`
	Groups  map[string]*hallGoalGroup `json:"groups,omitempty"`
	Credits []hallGoalCredit          `json:"credits,omitempty"` // items the credits module has not yet taken
}

type hallGoalBucket struct {
	have float64
	at   time.Time
}

type hallGoals struct {
	h       *Hub
	t       hallGoalsTable
	byID    map[string]hallReqDef
	groups  map[int64]*hallGoalGroup
	credits []hallGoalCredit
	path    string
	spender spendLedger // nil: no ledger (see trusted)
	trusted bool        // -trade-ledger off: a give counts on the client's word (development only)
	spawn   func(func())
	watch   map[int64]map[int64]bool // group -> players watching it now
	buckets map[string]*hallGoalBucket
	saveAt  bool
	// #1548: a member's share of the week's request (projects.go's street project cap): capFrac of
	// the target for capWindow after the week's turn. capFrac <= 0 turns it off.
	capFrac   float64
	capWindow time.Duration
}

func init() { modules = append(modules, newHallGoals) }

func newHallGoals(h *Hub) Module {
	var t hallGoalsTable
	if err := json.Unmarshal(hallGoalsJSON, &t); err != nil || len(t.Pool) == 0 || t.DayMs <= 0 || t.YearMs <= 0 {
		panic(fmt.Sprintf("realtime: data/hall-goals.json: %v", err))
	}
	m := newHallGoalsWith(h, t, statePath(hallGoalsFileForTest, hallGoalsFileFlag, "realtime-hall-goals.json"))
	if !testing.Testing() {
		site, missing := newLedgerFromFlags()
		if hl, ok := site.(*httpLedger); ok && hl != nil {
			m.spender = hl
		}
		m.trusted = site == nil && !missing
	}
	return m
}

func newHallGoalsWith(h *Hub, t hallGoalsTable, path string) *hallGoals {
	m := &hallGoals{h: h, t: t, byID: map[string]hallReqDef{}, groups: map[int64]*hallGoalGroup{}, path: path,
		spawn: func(fn func()) { go fn() }, watch: map[int64]map[int64]bool{}, buckets: map[string]*hallGoalBucket{},
		capFrac: projectCapFraction, capWindow: projectCapWindow}
	for _, d := range t.Pool {
		m.byID[d.ID] = d
	}
	if path != "" {
		if err := m.load(); err != nil {
			log.Printf("hall goals %s: %v (kept in memory only)", path, err)
			m.path = ""
		}
	}
	return m
}

func (m *hallGoals) Register(r *Registry) {
	on := func(fn func(*Client, json.RawMessage)) func(*Client, json.RawMessage) {
		return func(cl *Client, raw json.RawMessage) {
			if hallFeatures && hallGoalsOn {
				fn(cl, raw)
				return
			}
			var c struct {
				Group int64 `json:"group"`
			}
			json.Unmarshal(raw, &c)
			m.h.SendLocked(cl, map[string]any{"t": "hall_goals", "on": false, "group": c.Group})
		}
	}
	r.Handle("hall_goals_sync", on(m.sync))
	r.Handle("hall_req_add", on(m.add))
	r.Handle("hall_req_give", on(m.give))
	r.Handle("hall_seed_plant", on(m.plant))
	r.Handle("hall_seed_tend", on(m.tend))
	r.Handle("hall_seed_harvest", on(m.harvest))
	r.Handle("hall_goal_ack", on(m.ack))
	r.OnDisconnect(m.disconnected)
	r.OnShutdown(func() { m.saveNow() })
	r.Provide("hallgoals.self", m)
	if !testing.Testing() {
		// Seeds whose stage is due while nobody is about still grow; credits left from before a restart go out.
		h := m.h
		h.After(2*time.Second, m.resume)
	}
}

// —— The week ——

// weekdayCount is the game's weekday rotation count (js/game-day.js dametimeParts: dayOfYear + 307 * year).
func (m *hallGoals) weekdayCount(ms int64) int64 {
	elapsed := ms - m.t.EpochMs
	year := floorDiv(elapsed, m.t.YearMs)
	day := floorDiv(elapsed-year*m.t.YearMs, m.t.DayMs)
	return day + 307*year
}

func (m *hallGoals) dayStart(ms int64) int64 {
	return m.t.EpochMs + floorDiv(ms-m.t.EpochMs, m.t.DayMs)*m.t.DayMs
}

// week is the game week ms falls in, its start and end (ms): js/hall-goals.js gameWeek.
func (m *hallGoals) week(ms int64) (n, start, end int64) {
	n = floorDiv(m.weekdayCount(ms), 8)
	start = m.dayStart(ms)
	for i := 0; i < 10 && floorDiv(m.weekdayCount(start-m.t.DayMs), 8) == n; i++ {
		start -= m.t.DayMs
	}
	end = m.dayStart(ms) + m.t.DayMs
	for i := 0; i < 10 && floorDiv(m.weekdayCount(end), 8) == n; i++ {
		end += m.t.DayMs
	}
	return
}

func (m *hallGoals) ms() int64 { return m.h.Now().UnixMilli() }

// hallGoalHash is js/hall-goals.js goalHash (FNV-1a over the bytes).
func hallGoalHash(s string) uint32 {
	h := uint32(0x811c9dc5)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 0x01000193
	}
	return h
}

// pick is js/hall-goals.js pickRequest.
func (m *hallGoals) pick(group, week int64, chosen string) (hallReqDef, string) {
	giant := ""
	for _, g := range m.t.Giants {
		if g == chosen {
			giant = g
		}
	}
	if giant == "" {
		giant = m.t.Giants[hallGoalHash(fmt.Sprintf("giant:%d:%d", group, week))%uint32(len(m.t.Giants))]
	}
	var theirs []hallReqDef
	for _, d := range m.t.Pool {
		if d.Giant == giant {
			theirs = append(theirs, d)
		}
	}
	if len(theirs) == 0 {
		theirs = m.t.Pool
	}
	return theirs[hallGoalHash(fmt.Sprintf("req:%d:%d", group, week))%uint32(len(theirs))], giant
}

// target is js/hall-goals.js requestTarget.
func (m *hallGoals) target(d hallReqDef, active int64) int64 {
	n := min(max(active, m.t.Members.Min), m.t.Members.Max)
	return max(1, d.Per*n)
}

// —— Groups and halls ——

func (m *hallGoals) proj() *projects {
	p, _ := m.h.ProvidedLocked("projects.self").(*projects)
	return p
}

// hallOf is the hall job group owns ("" none).
func (m *hallGoals) hallOf(group int64) string {
	p := m.proj()
	if p == nil {
		return ""
	}
	ids := make([]string, 0, 4)
	for id, row := range p.st.Jobs {
		if row != nil && row.Hall != nil && row.Hall.Owned && row.Hall.Group.ID == group {
			if job, ok := p.t.Jobs[id]; ok && job.Kind == "hall" {
				ids = append(ids, id)
			}
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return ""
	}
	return ids[0]
}

// hallStreet is hall job's street (G…), "" none.
func (m *hallGoals) hallStreet(job string) string {
	if p := m.proj(); p != nil {
		if j, ok := p.t.Jobs[job]; ok {
			return j.Street
		}
	}
	return ""
}

// gardenBuilt: hall job's Community Garden is built (group_hall_upgrades.go).
func (m *hallGoals) gardenBuilt(job string) bool {
	p := m.proj()
	if p == nil {
		return false
	}
	r := p.st.Jobs["hall"+job+"-garden"]
	return r != nil && r.Done > 0
}

func (m *hallGoals) member(cl *Client, group int64) bool {
	fn, ok := m.h.ProvidedLocked("channels.inGroup").(func(id, group int64) bool)
	return ok && group > 0 && fn(cl.ID(), group)
}

// onHallStreet: cl stands on job's street (G or L).
func (m *hallGoals) onHallStreet(cl *Client, job string) bool {
	s := m.hallStreet(job)
	st := cl.Street()
	return len(s) > 1 && len(st) > 1 && st[1:] == s[1:]
}

// chosenGiant is the group's Giant when it has chosen one (lane hallshrine), else "".
func (m *hallGoals) chosenGiant(group int64) string {
	if fn, ok := m.h.ProvidedLocked("hallshrine.giant").(func(int64) string); ok {
		return fn(group)
	}
	return ""
}

func (m *hallGoals) group(id int64) *hallGoalGroup {
	g := m.groups[id]
	if g == nil {
		g = &hallGoalGroup{}
		m.groups[id] = g
	}
	return g
}

// active is how many members asked for the goals in the last ActiveMs (at least 1).
func (g *hallGoalGroup) active(now, within int64) int64 {
	n := int64(0)
	for _, at := range g.Seen {
		if now-at < within {
			n++
		}
	}
	return max(1, n)
}

// roll makes the week's request when the week has turned (the old one, done or not, goes).
func (m *hallGoals) roll(id int64, g *hallGoalGroup) {
	now := m.ms()
	wk, _, _ := m.week(now)
	if g.Req != nil && g.Req.Week == wk {
		return
	}
	d, giant := m.pick(id, wk, m.chosenGiant(id))
	g.Req = &hallReq{Week: wk, ID: d.ID, Giant: giant, Target: m.target(d, g.active(now, m.t.ActiveMs)), By: map[string]*hallHelper{}}
	m.saveSoon()
}

// —— Answers ——

func (m *hallGoals) helpers(by map[string]*hallHelper) []map[string]any {
	type row struct {
		id int64
		h  *hallHelper
	}
	rows := make([]row, 0, len(by))
	for k, h := range by {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil && h != nil && h.N > 0 {
			rows = append(rows, row{id, h})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].h.N != rows[j].h.N {
			return rows[i].h.N > rows[j].h.N
		}
		return rows[i].id < rows[j].id
	})
	out := make([]map[string]any, 0, min(len(rows), hallGoalsKeepNames))
	for i, r := range rows {
		if i >= hallGoalsKeepNames {
			break
		}
		out = append(out, map[string]any{"id": r.id, "name": r.h.Name, "n": r.h.N})
	}
	return out
}

// growAt is when a fully tended stage grows (0: not fully tended yet).
func (m *hallGoals) growAt(s *hallSeed, helpers int) int64 {
	if s == nil || s.Stage >= m.t.Seed.Ready || !m.tended(s, helpers) {
		return 0
	}
	return s.StageAt + m.t.Seed.StageMs
}

// tended is js/hall-goals.js stageTended.
func (m *hallGoals) tended(s *hallSeed, helpers int) bool {
	who := map[int64]bool{}
	for _, v := range m.t.Seed.Tends {
		list := s.Tends[v]
		if len(list) == 0 {
			return false
		}
		for _, u := range list {
			who[u] = true
		}
	}
	return len(who) >= helpers
}

func (m *hallGoals) helpersNeeded(g *hallGoalGroup) int {
	if g.active(m.ms(), m.t.ActiveMs) <= 1 {
		return 1
	}
	return max(1, m.t.Seed.Helpers)
}

// state is the goals as group id's members read them (you: the reader, 0 the site).
func (m *hallGoals) state(id int64, g *hallGoalGroup, you int64) map[string]any {
	now := m.ms()
	wk, start, end := m.week(now)
	active := g.active(now, m.t.ActiveMs)
	out := map[string]any{"t": "hall_goals", "on": true, "group": id, "job": g.Job, "week": map[string]any{"n": wk, "start": start, "end": end},
		"active": active, "fulfilled": g.Fulfilled, "req": nil, "seed": nil}
	if g.Req != nil {
		r := map[string]any{"id": g.Req.ID, "giant": g.Req.Giant, "target": g.Req.Target, "total": g.Req.Total, "done": g.Req.Done, "by": m.helpers(g.Req.By)}
		if you > 0 {
			mine := int64(0)
			if h := g.Req.By[strconv.FormatInt(you, 10)]; h != nil {
				mine = h.N
			}
			r["mine"] = mine
			if capMax, capLeft, liftsAt, capped := m.reqCap(g.Req, active, you, now); capped {
				r["cap"], r["capLeft"], r["capLiftsAt"] = capMax, capLeft, liftsAt
			}
		}
		out["req"] = r
	}
	helpers := m.helpersNeeded(g)
	if s := g.Seed; s != nil {
		tends := map[string][]int64{}
		for _, v := range m.t.Seed.Tends {
			tends[v] = append([]int64{}, s.Tends[v]...)
		}
		seed := map[string]any{"stage": s.Stage, "planted": s.Planted, "stageAt": s.StageAt, "growAt": m.growAt(s, helpers), "helpers": helpers, "tends": tends, "by": m.helpers(s.Tenders), "plantedBy": s.By}
		if s.Stage >= m.t.Seed.Ready {
			seed["kind"] = s.Kind // a mystery until it is ready
		}
		out["seed"] = seed
	}
	if s := g.LastSeed; s != nil {
		out["lastSeed"] = map[string]any{"kind": s.Kind, "harvested": s.Harvested}
	}
	garden := g.Job != "" && m.gardenBuilt(g.Job)
	out["garden"] = garden
	out["plantedWeek"] = g.SeedWeek == wk+1
	out["canPlant"] = garden && g.Seed == nil && g.SeedWeek != wk+1
	return out
}

// tell sends the group's goals to everyone watching them (each their own "mine").
func (m *hallGoals) tell(id int64, g *hallGoalGroup) {
	for uid := range m.watch[id] {
		if cl := m.h.ClientLocked(uid); cl != nil {
			m.h.SendLocked(cl, m.state(id, g, uid))
		} else {
			delete(m.watch[id], uid)
		}
	}
}

func (m *hallGoals) said(cl *Client, group int64, what string, ok bool, extra map[string]any) {
	msg := map[string]any{"t": "hall_goal_said", "group": group, "what": what, "ok": ok}
	for k, v := range extra {
		msg[k] = v
	}
	m.h.SendLocked(cl, msg)
}

func (m *hallGoals) refuse(cl *Client, group int64, what, why, text string, extra map[string]any) {
	if extra == nil {
		extra = map[string]any{}
	}
	extra["why"], extra["text"] = why, text
	m.said(cl, group, what, false, extra)
}

// —— Handlers ——

type hallGoalAsk struct {
	Group int64  `json:"group"`
	Act   string `json:"act"`
	N     int64  `json:"n"`
	Op    string `json:"op"`
	Class string `json:"class"`
	Verb  string `json:"verb"`
	ID    string `json:"id"`
}

// ready checks a member's ask: the group, its hall, the week's request. nil when refused (said so).
func (m *hallGoals) ready(cl *Client, raw json.RawMessage, what string) (*hallGoalAsk, *hallGoalGroup) {
	var c hallGoalAsk
	if json.Unmarshal(raw, &c) != nil || c.Group <= 0 {
		m.refuse(cl, 0, what, "bad", hallGoalsTextBad, nil)
		return nil, nil
	}
	if !m.member(cl, c.Group) {
		m.refuse(cl, c.Group, what, "member", hallGoalsTextMembers, nil)
		return nil, nil
	}
	job := m.hallOf(c.Group)
	if job == "" {
		m.refuse(cl, c.Group, what, "hall", hallGoalsTextNoHall, nil)
		return nil, nil
	}
	g := m.group(c.Group)
	g.Job = job
	if g.Seen == nil {
		g.Seen = map[string]int64{}
	}
	g.Seen[strconv.FormatInt(cl.ID(), 10)] = m.ms()
	m.roll(c.Group, g)
	return &c, g
}

func (m *hallGoals) sync(cl *Client, raw json.RawMessage) {
	var c hallGoalAsk
	if json.Unmarshal(raw, &c) != nil || c.Group <= 0 {
		return
	}
	if !m.member(cl, c.Group) || m.hallOf(c.Group) == "" {
		m.h.SendLocked(cl, map[string]any{"t": "hall_goals", "on": false, "group": c.Group, "why": "member"})
		return
	}
	_, g := m.ready(cl, raw, "sync")
	if g == nil {
		return
	}
	if m.watch[c.Group] == nil {
		m.watch[c.Group] = map[int64]bool{}
	}
	m.watch[c.Group][cl.ID()] = true
	m.growDue(c.Group, g)
	m.h.SendLocked(cl, m.state(c.Group, g, cl.ID()))
	for _, rw := range g.Owed[strconv.FormatInt(cl.ID(), 10)] {
		m.h.SendLocked(cl, rewardMsg(rw))
	}
	m.saveSoon()
}

func (m *hallGoals) disconnected(cl *Client) {
	for _, w := range m.watch {
		delete(w, cl.ID())
	}
}

// take spends up to n of a player's pace for act (feats.go take): what may count now.
func (m *hallGoals) take(id int64, group int64, act string, n int64) int64 {
	a, ok := m.t.Acts[act]
	if !ok || a.Pace <= 0 {
		return 0
	}
	key := fmt.Sprintf("%d|%d|%s", group, id, act)
	now := m.h.Now()
	b := m.buckets[key]
	if b == nil {
		b = &hallGoalBucket{have: a.Burst, at: now}
		m.buckets[key] = b
	}
	every := time.Duration(max(m.t.PaceMs, 1)) * time.Millisecond
	b.have = min(a.Burst, b.have+a.Pace*float64(now.Sub(b.at))/float64(every))
	b.at = now
	got := min(float64(n), b.have)
	if got < 1 {
		return 0
	}
	k := int64(got)
	b.have -= float64(k)
	return k
}

func (m *hallGoals) add(cl *Client, raw json.RawMessage) {
	c, g := m.ready(cl, raw, "add")
	if g == nil {
		return
	}
	d := m.byID[g.Req.ID]
	switch {
	case g.Req.Done > 0:
		m.refuse(cl, c.Group, "add", "done", hallGoalsTextDone, nil)
		return
	case d.Act == "" || c.Act != d.Act:
		m.refuse(cl, c.Group, "add", "not_that", hallGoalsTextNotThat, nil)
		return
	case c.N <= 0 || c.N > hallGoalsAddMax:
		m.refuse(cl, c.Group, "add", "bad", hallGoalsTextBad, nil)
		return
	}
	now := m.ms()
	active := g.active(now, m.t.ActiveMs)
	want, cut := c.N, false
	if _, capLeft, liftsAt, capped := m.reqCap(g.Req, active, cl.ID(), now); capped {
		if capLeft <= 0 {
			m.refuse(cl, c.Group, "add", "cap", hallGoalsCapText(liftsAt, now), map[string]any{"n": 0})
			return
		}
		if capLeft < want {
			want, cut = capLeft, true
		}
	}
	n := m.take(cl.ID(), c.Group, c.Act, want)
	if n <= 0 {
		m.refuse(cl, c.Group, "add", "pace", hallGoalsTextPace, map[string]any{"n": 0})
		return
	}
	m.count(c.Group, g, cl.ID(), cl.Name(), n)
	extra := map[string]any{"n": n, "act": c.Act}
	m.capNote(g, cl.ID(), cut, extra)
	m.said(cl, c.Group, "add", true, extra)
}

func (m *hallGoals) give(cl *Client, raw json.RawMessage) {
	c, g := m.ready(cl, raw, "give")
	if g == nil {
		return
	}
	d := m.byID[g.Req.ID]
	extra := map[string]any{"op": c.Op, "class": c.Class, "n": c.N}
	switch {
	case g.Req.Done > 0:
		m.refuse(cl, c.Group, "give", "done", hallGoalsTextDone, extra)
		return
	case d.Give == "" || c.Class != d.Give:
		m.refuse(cl, c.Group, "give", "not_that", hallGoalsTextNotThat, extra)
		return
	case !hallGoalsOpRe.MatchString(c.Op) || c.N <= 0 || c.N > hallGoalsGiveMax:
		m.refuse(cl, c.Group, "give", "bad", hallGoalsTextBad, extra)
		return
	}
	if _, seen := g.Ops[c.Op]; seen {
		m.refuse(cl, c.Group, "give", "already", hallGoalsTextBad, extra)
		return
	}
	// #1548 / I555: past the member's adaptive share it is cut to what is left (only that much is taken); none left, refused.
	now := m.ms()
	active := g.active(now, m.t.ActiveMs)
	n, cut := c.N, false
	if _, capLeft, liftsAt, capped := m.reqCap(g.Req, active, cl.ID(), now); capped {
		if capLeft <= 0 {
			m.refuse(cl, c.Group, "give", "cap", hallGoalsCapText(liftsAt, now), extra)
			return
		}
		if capLeft < n {
			n, cut = capLeft, true
			extra["n"] = n
		}
	}
	if g.Ops == nil {
		g.Ops = map[string]int64{}
	}
	g.Ops[c.Op] = now
	m.trimOps(g)
	id, name, group, week, op, req := cl.ID(), cl.Name(), c.Group, g.Req.Week, c.Op, g.Req
	if m.spender == nil {
		if m.trusted {
			m.count(group, g, id, name, n) // -trade-ledger off: the client's word (development only)
			m.capNote(g, id, cut, extra)
			m.said(cl, group, "give", true, extra)
		} else {
			m.refuse(cl, group, "give", "off", hallGoalsTextSpend, extra)
		}
		return
	}
	// Held toward the giver's share until the ledger answers: a second give meanwhile sees it.
	if req.held == nil {
		req.held = map[int64]int64{}
	}
	req.held[id] += n
	site := m.spender
	gave := tradeGoods{Items: []tradeItem{{C: c.Class, N: int(n)}}}
	m.spawn(func() {
		a := site.spend(op, id, gave, hallGoalsWhySpend)
		if a.Status != "settled" && a.Status != "refused" {
			// No answer: it may have been taken all the same; give it back so nothing is lost.
			site.refundSpend(op, id)
		}
		m.h.After(0, func() {
			if req.held[id] -= n; req.held[id] <= 0 {
				delete(req.held, id)
			}
			m.given(group, week, id, name, n, a, extra, cut)
		})
	})
}

// given is the ledger's answer to a give: settled counts it all (even past the goal, as feats do).
func (m *hallGoals) given(group, week, id int64, name string, n int64, a ledgerAnswer, extra map[string]any, cut bool) {
	g := m.groups[group]
	cl := m.h.ClientLocked(id)
	if a.Status != "settled" {
		if cl != nil {
			why, text := "later", hallGoalsTextSpend
			if a.Status == "refused" {
				why, text = "short", hallGoalsTextShort
			}
			m.refuse(cl, group, "give", why, text, extra)
		}
		return
	}
	if g == nil || g.Req == nil || g.Req.Week != week {
		// The week turned while the ledger answered: it counts toward nothing, so it goes back.
		if site := m.spender; site != nil {
			op, _ := extra["op"].(string)
			m.spawn(func() { site.refundSpend(op, id) })
		}
		if cl != nil {
			m.refuse(cl, group, "give", "week", hallGoalsTextDone, extra)
		}
		return
	}
	m.count(group, g, id, name, n)
	if cl != nil {
		m.capNote(g, id, cut, extra)
		m.said(cl, group, "give", true, extra)
	}
}

// —— #1548 / I555: a member's adaptive share (projects.go reqCap, adapted to group size) ——

// hallGoalsCapPercent returns the per-member share cap as a percentage of the target for a group
// with `active` active members (I555, Austin Option A):
//   - <= 1 active: 0 (uncapped, so a solo hall never waits 12 hours)
//   - 2 active:    65%
//   - 3 active:    50%
//   - 4 active:    40%
//   - 5-7 active:  30%
//   - 8+ active:   15% (#1739 / I735, Austin Option A 2026-12-22)
func hallGoalsCapPercent(active int64) int64 {
	switch {
	case active <= 1:
		return 0
	case active == 2:
		return 65
	case active == 3:
		return 50
	case active == 4:
		return 40
	case active <= 7:
		return 30
	default:
		return 15
	}
}

// reqCap is player's adaptive share of req now: the most they may put in (capMax), what is left of
// it (capLeft: their part so far and a give with the ledger now taken off) and when it lifts.
// capped false: no cap (off, done, solo hall, a request under projectCapMinNeed, or capWindow past
// the week's turn).
func (m *hallGoals) reqCap(req *hallReq, active, player, now int64) (capMax, capLeft, liftsAt int64, capped bool) {
	if req == nil || req.Done > 0 || m.capFrac <= 0 || m.capFrac >= 1 || m.capWindow <= 0 || req.Target < projectCapMinNeed {
		return 0, 0, 0, false
	}
	pct := hallGoalsCapPercent(active)
	if pct <= 0 || pct >= 100 {
		return 0, 0, 0, false
	}
	wk, start, _ := m.week(now)
	if wk != req.Week {
		return 0, 0, 0, false
	}
	liftsAt = start + m.capWindow.Milliseconds()
	if now >= liftsAt {
		return 0, 0, 0, false
	}
	capMax = min(req.Target, max(int64(1), (req.Target*pct+99)/100))
	used := req.held[player]
	if h := req.By[strconv.FormatInt(player, 10)]; h != nil {
		used += h.N
	}
	return capMax, max(int64(0), capMax-used), liftsAt, true
}

// hallGoalsCapText is the street projects' words (projects.go projectCapRefusal) for a request.
func hallGoalsCapText(liftsAt, now int64) string {
	return strings.Replace(projectCapRefusal(liftsAt, now), "your share of this phase", "your share of this request", 1)
}

// capNote marks an answer cut to the share left: capped, and the words.
func (m *hallGoals) capNote(g *hallGoalGroup, player int64, cut bool, extra map[string]any) {
	if !cut || g == nil {
		return
	}
	now := m.ms()
	_, _, liftsAt, active := m.reqCap(g.Req, g.active(now, m.t.ActiveMs), player, now)
	if !active { // that met the request (or the cap lifted meanwhile): nothing to say
		return
	}
	extra["capped"] = true
	extra["text"] = hallGoalsCapText(liftsAt, now)
}

func (m *hallGoals) trimOps(g *hallGoalGroup) {
	if len(g.Ops) <= hallGoalsKeepOps {
		return
	}
	type kv struct {
		k string
		v int64
	}
	all := make([]kv, 0, len(g.Ops))
	for k, v := range g.Ops {
		all = append(all, kv{k, v})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].v < all[j].v })
	for _, e := range all[:len(all)-hallGoalsKeepOps] {
		delete(g.Ops, e.k)
	}
}

// count adds n of player id's to the week's request; the goal met pays everyone who helped.
func (m *hallGoals) count(group int64, g *hallGoalGroup, id int64, name string, n int64) {
	key := strconv.FormatInt(id, 10)
	if g.Req.By == nil {
		g.Req.By = map[string]*hallHelper{}
	}
	h := g.Req.By[key]
	if h == nil {
		h = &hallHelper{}
		g.Req.By[key] = h
	}
	h.Name, h.N = name, h.N+n
	g.Req.Total += n
	if g.Req.Done == 0 && g.Req.Total >= g.Req.Target {
		m.fulfil(group, g)
	}
	m.saveSoon()
	m.tell(group, g)
}

// fulfil: the request is met. Every contributor's reward is owed until acked; the items go by mail.
func (m *hallGoals) fulfil(group int64, g *hallGoalGroup) {
	g.Req.Done = m.ms()
	g.Fulfilled++
	d := m.byID[g.Req.ID]
	log.Printf("hall goals: group %d fulfilled %s (%d of %d, %d helpers)", group, g.Req.ID, g.Req.Total, g.Req.Target, len(g.Req.By))
	for key, h := range g.Req.By {
		uid, err := strconv.ParseInt(key, 10, 64)
		if err != nil || h == nil || h.N <= 0 {
			continue
		}
		rw := hallGoalReward{ID: fmt.Sprintf("hgr-%d-%d-%d", group, g.Req.Week, uid), Group: group, Kind: "request", Giant: g.Req.Giant, Favor: d.Favor, Mood: d.Mood, Items: append([]tradeItem{}, d.Items...)}
		m.owe(g, uid, rw)
	}
	if ch, _ := m.h.ProvidedLocked("channels.self").(*channels); ch != nil {
		ch.groupNote(group, "This week's Giant's Request is fulfilled. Thank you, everyone who helped!")
	}
	m.payOut()
}

// owe keeps a reward for player uid until acked, queues its items' credit and sends it when online.
func (m *hallGoals) owe(g *hallGoalGroup, uid int64, rw hallGoalReward) {
	if g.Owed == nil {
		g.Owed = map[string][]hallGoalReward{}
	}
	key := strconv.FormatInt(uid, 10)
	for _, o := range g.Owed[key] {
		if o.ID == rw.ID {
			return
		}
	}
	g.Owed[key] = append(g.Owed[key], rw)
	if len(rw.Items) > 0 {
		m.credits = append(m.credits, hallGoalCredit{ID: "cr-" + rw.ID, User: uid, Goods: tradeGoods{Items: append([]tradeItem{}, rw.Items...)}})
	}
	if cl := m.h.ClientLocked(uid); cl != nil {
		m.h.SendLocked(cl, rewardMsg(rw))
	}
}

func rewardMsg(rw hallGoalReward) map[string]any {
	items := rw.Items
	if items == nil {
		items = []tradeItem{}
	}
	return map[string]any{"t": "hall_goal_reward", "id": rw.ID, "group": rw.Group, "kind": rw.Kind, "giant": rw.Giant, "favor": rw.Favor, "mood": rw.Mood, "items": items, "label": rw.Label}
}

// payOut hands waiting items to the credits module (the site mails them); what it does not take waits.
func (m *hallGoals) payOut() {
	if len(m.credits) == 0 {
		return
	}
	put, ok := m.h.ProvidedLocked("credits.put").(func(id string, user int64, why string, got tradeGoods) bool)
	if !ok {
		return
	}
	kept := m.credits[:0]
	for _, c := range m.credits {
		if !put(c.ID, c.User, hallGoalsWhyCredit, c.Goods) {
			kept = append(kept, c)
		}
	}
	if len(kept) > 0 {
		// #1166: refusals were silent, so 15 rewards waited unseen for a day.
		log.Printf("hall goals: %d reward(s) the credits module did not take yet (first %s); they wait", len(kept), kept[0].ID)
	}
	m.credits = kept
	m.saveSoon()
}

func (m *hallGoals) ack(cl *Client, raw json.RawMessage) {
	var c hallGoalAsk
	if json.Unmarshal(raw, &c) != nil || !hallGoalsAckRe.MatchString(c.ID) {
		return
	}
	key := strconv.FormatInt(cl.ID(), 10)
	for _, g := range m.groups {
		list := g.Owed[key]
		for i, rw := range list {
			if rw.ID == c.ID {
				g.Owed[key] = append(list[:i:i], list[i+1:]...)
				if len(g.Owed[key]) == 0 {
					delete(g.Owed, key)
				}
				m.saveSoon()
				return
			}
		}
	}
}

// —— The mystery seed ——

func (m *hallGoals) onStreet(cl *Client, c *hallGoalAsk, g *hallGoalGroup, what string) bool {
	if !m.onHallStreet(cl, g.Job) {
		m.refuse(cl, c.Group, what, "street", hallGoalsTextStreet, nil)
		return false
	}
	return true
}

func (m *hallGoals) plant(cl *Client, raw json.RawMessage) {
	c, g := m.ready(cl, raw, "plant")
	if g == nil || !m.onStreet(cl, c, g, "plant") {
		return
	}
	wk, _, _ := m.week(m.ms())
	switch {
	case !m.gardenBuilt(g.Job):
		m.refuse(cl, c.Group, "plant", "garden", hallGoalsTextGarden, nil)
		return
	case g.Seed != nil:
		m.refuse(cl, c.Group, "plant", "growing", hallGoalsTextGrowing, nil)
		return
	case g.SeedWeek == wk+1:
		m.refuse(cl, c.Group, "plant", "week", hallGoalsTextWeek, nil)
		return
	}
	kinds := m.t.Seed.Kinds
	now := m.ms()
	g.Seed = &hallSeed{Kind: kinds[hallGoalHash(fmt.Sprintf("seed:%d:%d", c.Group, wk))%uint32(len(kinds))], Week: wk, Planted: now, By: cl.Name(), StageAt: now, Tends: map[string][]int64{}, Tenders: map[string]*hallHelper{}}
	g.SeedWeek = wk + 1
	log.Printf("hall goals: group %d planted its mystery seed (%s)", c.Group, g.Seed.Kind)
	m.said(cl, c.Group, "plant", true, nil)
	m.saveSoon()
	m.tell(c.Group, g)
}

func (m *hallGoals) tend(cl *Client, raw json.RawMessage) {
	c, g := m.ready(cl, raw, "tend")
	if g == nil || !m.onStreet(cl, c, g, "tend") {
		return
	}
	s := g.Seed
	extra := map[string]any{"verb": c.Verb}
	known := false
	for _, v := range m.t.Seed.Tends {
		known = known || v == c.Verb
	}
	switch {
	case s == nil:
		m.refuse(cl, c.Group, "tend", "none", hallGoalsTextNoSeed, extra)
		return
	case !hallGoalsVerbRe.MatchString(c.Verb) || !known:
		m.refuse(cl, c.Group, "tend", "bad", hallGoalsTextBad, extra)
		return
	case s.Stage >= m.t.Seed.Ready:
		m.refuse(cl, c.Group, "tend", "ready", hallGoalsTextReady, extra)
		return
	}
	for _, u := range s.Tends[c.Verb] {
		if u == cl.ID() {
			m.refuse(cl, c.Group, "tend", "tended", hallGoalsTextTended, extra)
			return
		}
	}
	if s.Tends == nil {
		s.Tends = map[string][]int64{}
	}
	if s.Tenders == nil {
		s.Tenders = map[string]*hallHelper{}
	}
	s.Tends[c.Verb] = append(s.Tends[c.Verb], cl.ID())
	key := strconv.FormatInt(cl.ID(), 10)
	t := s.Tenders[key]
	if t == nil {
		t = &hallHelper{}
		s.Tenders[key] = t
	}
	t.Name, t.N = cl.Name(), t.N+1
	m.said(cl, c.Group, "tend", true, extra)
	m.growDue(c.Group, g)
	m.saveSoon()
	m.tell(c.Group, g)
}

// growDue grows group id's seed a stage when it is fully tended and its time is up, else arms a
// timer for that time.
func (m *hallGoals) growDue(id int64, g *hallGoalGroup) {
	s := g.Seed
	if s == nil {
		return
	}
	at := m.growAt(s, m.helpersNeeded(g))
	if at == 0 {
		return
	}
	if now := m.ms(); now < at {
		if g.growTimer == nil || g.growTimerA != at {
			if g.growTimer != nil {
				g.growTimer()
			}
			g.growTimerA = at
			g.growTimer = m.h.After(time.Duration(at-now)*time.Millisecond, func() {
				g.growTimer = nil
				m.growDue(id, g)
			})
		}
		return
	}
	s.Stage++
	s.StageAt = m.ms()
	s.Tends = map[string][]int64{}
	log.Printf("hall goals: group %d's mystery seed grew to stage %d", id, s.Stage)
	m.saveSoon()
	m.tell(id, g)
}

func (m *hallGoals) harvest(cl *Client, raw json.RawMessage) {
	c, g := m.ready(cl, raw, "harvest")
	if g == nil || !m.onStreet(cl, c, g, "harvest") {
		return
	}
	s := g.Seed
	switch {
	case s == nil && g.LastSeed != nil && m.ms()-g.LastSeed.Harvested < 60_000:
		m.refuse(cl, c.Group, "harvest", "gone", hallGoalsTextGone, nil)
		return
	case s == nil:
		m.refuse(cl, c.Group, "harvest", "none", hallGoalsTextNoSeed, nil)
		return
	case s.Stage < m.t.Seed.Ready:
		m.refuse(cl, c.Group, "harvest", "not_yet", hallGoalsTextNotYet, nil)
		return
	}
	fruit := m.t.Seed.Fruit[s.Kind]
	label := m.t.Seed.Labels[s.Kind]
	sh := m.t.Seed.Share
	for key, t := range s.Tenders {
		uid, err := strconv.ParseInt(key, 10, 64)
		if err != nil || t == nil || t.N <= 0 || fruit == "" {
			continue
		}
		n := min(sh.Max, sh.Base+sh.Per*t.N)
		m.owe(g, uid, hallGoalReward{ID: fmt.Sprintf("hgs-%d-%d-%d", c.Group, s.Planted, uid), Group: c.Group, Kind: "seed", Items: []tradeItem{{C: fruit, N: int(n)}}, Label: label})
	}
	s.Harvested = m.ms()
	g.LastSeed = s
	g.Seed = nil
	log.Printf("hall goals: group %d harvested its mystery seed (%s, %d tenders)", c.Group, s.Kind, len(s.Tenders))
	m.said(cl, c.Group, "harvest", true, map[string]any{"kind": s.Kind})
	m.payOut()
	m.saveSoon()
	m.tell(c.Group, g)
}

// resume (once, after a start): seeds due grow, credits waiting go out.
func (m *hallGoals) resume() {
	ids := make([]int64, 0, len(m.groups))
	for id := range m.groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		m.growDue(id, m.groups[id])
	}
	m.payOut()
}

// —— The site's call ——

func init() { serviceHandlers["hall_goals"] = hallGoalsService }

// hallGoalsService: hall_goals {"group":12} -> 200 the goals (no "mine"), 404 while they are off.
// It reads nothing about who asks: the site checks the group's members.
func hallGoalsService(h *Hub, body []byte) (int, any) {
	if !hallFeatures || !hallGoalsOn {
		return hallFeaturesOffAnswer()
	}
	var c struct {
		Group int64 `json:"group"`
	}
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 {
		return http.StatusBadRequest, adminBad
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m, _ := h.provided["hallgoals.self"].(*hallGoals)
	if m == nil {
		return http.StatusServiceUnavailable, adminBad
	}
	job := m.hallOf(c.Group)
	if job == "" {
		return http.StatusOK, map[string]any{"status": "none", "group": c.Group}
	}
	g := m.group(c.Group)
	g.Job = job
	m.roll(c.Group, g)
	m.growDue(c.Group, g)
	out := m.state(c.Group, g, 0)
	delete(out, "t")
	out["status"] = "ok"
	return http.StatusOK, out
}

// —— Persistence ——

func (m *hallGoals) load() error {
	var f hallGoalsFile
	ok, err := readStateFile("hall goals", m.path, &f)
	if err != nil || !ok {
		return err
	}
	for k, g := range f.Groups {
		id, err := strconv.ParseInt(k, 10, 64)
		if err != nil || id <= 0 || g == nil {
			continue
		}
		if g.Req != nil {
			if _, known := m.byID[g.Req.ID]; !known {
				g.Req = nil // a request the table no longer has: the week's next pick replaces it
			}
		}
		m.groups[id] = g
	}
	m.credits = f.Credits
	log.Printf("hall goals %s: %d groups", m.path, len(m.groups))
	return nil
}

func (m *hallGoals) saveSoon() {
	if m.path == "" || m.saveAt {
		return
	}
	m.saveAt = true
	m.h.After(time.Second, func() {
		m.saveAt = false
		m.saveNow()
	})
}

func (m *hallGoals) saveNow() bool {
	if m.path == "" {
		return true
	}
	f := hallGoalsFile{V: 1, Groups: map[string]*hallGoalGroup{}, Credits: m.credits}
	for id, g := range m.groups {
		f.Groups[strconv.FormatInt(id, 10)] = g
	}
	b, err := json.Marshal(f)
	if err == nil {
		err = writeStateSoon(m.path, b)
	}
	if err != nil {
		log.Printf("hall goals %s: %v", m.path, err)
		return false
	}
	return true
}
