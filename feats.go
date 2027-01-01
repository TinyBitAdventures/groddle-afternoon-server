package main

// Feats between real players (G345): one Feat at a time that everyone playing
// works toward together for a day, as in the original. The rules are
// GameServerJS groups/feat.js (the counter, goal, stretch_goal1 and
// stretch_goal2, increment 24-61 with its cap commented out so a Feat keeps
// counting past its goals, get_status 67-79), players/inc_feats.js
// (feats_get 15-35: open from the Feat's game_day for 24 real hours, one at a
// time as feats_get_current 295-309; feats_increment 37-113: the first
// contribution's feats:contributed, epics_contributed:<epic>,
// epics_completed:<epic>, quick_on_your_feat inside 30 minutes of the start
// and the vog_text with {remaining}; adminFeatsGiveRewards 129-151: place <=
// 26 counts feats:top_26, places 27 to 30 get the_cigar;
// feats_gather_rewards 255-283: feats:contributed_to once per reward) and
// main.js 7692-7733 doBreakIt, the one reward the source still shows. The
// blog (2012-10-12 "The Epic of Feats") has the rest: every Feat lasts
// exactly 24 hours, a minimum goal unlocks a bonus goal and then a
// supermegabonus goal, a Feat that misses its minimum has failed, the reward
// pool scales with what was done, everyone gets a small petrified rock and
// the top contributors in tiers larger ones. Goals were the web side's, so
// the amounts, the schedule and the reward tiers are the remake's, from
// data/feats.json (the game's tools/build-realtime-feats.mjs from
// js/feats-mp.js and js/solo-feats.js; the rules are stated there).
//
// Goals scale with yesterday's active players (register G656, report #180
// "Perhaps the goals on the feats need to be increased"; Austin: "Scale with
// yesterday's active players"; 11-10's Animal Love reached 2,794 against a
// minimum of 150). The module keeps, per UTC day, the distinct players whose
// game socket signed in (or was still signed in when the day turned, or
// contributed), a few days of them, in the state file. When a run starts
// (runGoals) its minimum is the Feat's share (one sitting, the solo personal
// goal: the table's minimum over 3) times the players of the UTC day before
// the run's start, at most goalPlayersMax players, and never below the
// table's minimum (a quiet day is never easier than the table); the bonus and
// supermegabonus keep the table's ratios to the minimum (2x, 3x). With no
// full day counted (the first day after a deploy, or no data) the table's
// goals stand. The goals are the run's (kept in the state file, so a restart
// mid-run keeps them) and go to players in feat_state; the reward pool's
// scale is min(total, supermegabonus) over the run's minimum.
//
// Client to server:
//
//	{"t":"feat_add","feat":"animal_love","n":1}                       a contribution the client made
//	{"t":"feat_add","feat":"streaking","n":1,"act":"streak","street":"GA5…"}   a Feat whose reports name the act
//	{"t":"feat_add","feat":"donate_sparkly","n":189,"op":"fdon-…","c":"sparkly"}   a donation the ledger confirms (below)
//	{"t":"feat_add","id":"fo-…","feat":"animal_love","n":4}           any of the above with a report id (G968, below)
//	{"t":"feat_ack","id":"feat-r-…"}                                  you applied a feat_first / feat_reward and saved
//	{"t":"feat_sync"}                                                  on connect: the Feat, and what you are owed
//	{"t":"feat_dev","end_in":30,"feat":"tottlys_toys"}                QA only, GRODDLE_FEATS_DEV=1
//	{"t":"feat_board","which":"run"|"last"}                            #1526: everyone who contributed, in place order (board)
//
// Server to client:
//
//	{"t":"feat_state","now":ms,"run":n,"feat":"…","start":ms,"end":ms,"total":n,"goal":n,"bonus":n,"super":n,"basis":n,
//	     "tier":0-3,"count":n,"mine":n,"place":n,"top":[{"id","name","n"}],"last":Last|null}   answering a sync, and to everyone when a Feat begins
//	     (goal, bonus, super: the run's goals; basis: yesterday's players they came from, -1 the table's)
//	{"t":"feat_progress","run":n,"feat":"…","total":n,"tier":n,"count":n,"top":[…]}               to everyone, at most once a second
//	{"t":"feat_counted","feat":"…","run":n,"n":n,"total":n,"mine":n,"place":n,"reason":"…"}      to the contributor (n 0 and a reason when nothing counted)
//	     (a report with an id: "id", "done" what that id has counted in all, "want" its whole amount; reason "dup": done already)
//	{"t":"feat_goal","run":n,"feat":"…","tier":1-3,"total":n}                                     to everyone: a goal was met
//	{"t":"feat_ended","run":n,"feat":"…","total":n,"goal":n,"tier":0-3,"count":n,"top":[…]}       to everyone: the day is over (tier 0: failed)
//	{"t":"feat_board","which":"run"|"last","run":n,"feat":"…","count":n,"rows":[…],"partial":bool}  to the asker: the whole list (board)
//	{"t":"feat_first","id":"feat-f-<feat>-<player>","feat":"…","run":n,"counters":[{"counter","n"}],"grants":[…],"remaining":n|-1}
//	{"t":"feat_run_first","id":"feat-f-<run>-<feat>-<player>","feat":"…","run":n,"counters":[{"counter","n"}],"grants":[…],"remaining":n|-1}   #1120/#2286: the first count this run of a Feat put into before (owed, counts feats:contributed per run)
//	{"t":"feat_reward","id":"feat-r-<run>-<feat>-<player>","feat":"…","run":n,"place":n,"count":n,"tier":n,"total":n,"goal":n,"mine":n,"scale":x,
//	     "rewards":{"xp","currants","mood","energy","favor":[…]},"items":[{"c","n"}],"counters":[…],"grants":[…]}
//
// feat_first and feat_reward are kept until the player acks them (sent again on
// every sync), so a badge or a reward survives a dropped socket or a restart.
//
// Trust. The server owns the schedule, the totals, who put in how much, the
// goals, the ranks and the rewards. A contribution is the player's own client
// saying what it did (the server cannot see animals, packs or quests): the
// server takes the amount from its table where the source fixes one (acts),
// caps a report at the Feat's burst and lets each player add to each Feat at
// most pace.n every pace.everyMs (a bucket), so a forged client counts no
// faster than an honest one; a streak counts once per street per game day
// (location.js 1041-1055). A qurazy quoin (G754) counts at no pace the first
// time a street is credited for a player, ever (location.js 213-217: a first
// visit always spawns one), and after that within the pace (location.js:255,
// five a game day, which only limits repeat visits), each street at most once
// a game day (location.js 248-253: not where one was found lately). Other
// modules that see a contribution themselves count it through
// Provide("feats.count") with no pace.
//
// Donations (G786, #361): Glitch counted every chunk given (groups/feat.js
// increment adds the full amount, its clamp at line 29 commented out;
// players/inc_feats.js feats_increment passes it through; the donate_sparkly
// vog_text counts each chunk). A Feat whose table names a "donate" class
// takes a report with a spend id ("op":"fdon-<16 hex>","c":"sparkly"): the
// server spends that many of the class from the player's ledger (the site's
// ledger/spend, why feat_donation, LedgerSpend.php), and a settled spend
// counts all of it at once, at no pace. What the ledger cannot confirm (a
// refusal, no answer, a report without a spend) counts at the pace, and the
// rest is carried over at the pace (the run's carry, drained while the player
// is online) rather than dropped. Each spend id counts once.
//
// Rewards (the Feat met its minimum goal): every contributor gets the
// doBreakIt reward times the pool's scale, min(total, supermegabonus) over the
// minimum goal, Math.round, and a Small Petrified Rock; places 1 to 13 also a
// Large one (petrified_rock_large.js:8 "drawn to the 13 who contributed the
// most awe"), 14 to 26 a Medium one. Places rank by amount, then by who reached
// it first. The currants go into the site's ledger through a signed call
// (POST groddle/v1/ledger/feat, idempotent per id); the rest (iMG, mood,
// energy, favor, the rocks, which are not tradeable, and the badges) is the
// client's to apply from the feat_reward.
//
// Report ids (G968, root R10): the game keeps every counted report owed in its
// save until the server answers it, and asks again after a failed send, a
// dropped socket or a pace refusal. A report may carry an id ("fo-" and 8 to
// 32 of [a-z0-9]); the run remembers, per player, the last featKeepIds ids
// with what each has counted (done) of its whole amount (want), in the state
// file with the count it went with, so a report asked again after its answer
// was lost (or after a restart) never counts twice: done already answers
// "dup", and a report the pace took part of counts only the rest. The burst
// still caps what one ask counts; the id carries the remainder across asks. A
// report without an id counts as before (one ask, the rest dropped).
//
// Persistence: the Feat outlives sessions, so the state (the run, who has
// contributed to which Feat and been rewarded, credits not yet made,
// messages not yet acked) is written to -feats-file (a temp file, fsync,
// rename): at once for anything of value, within a second for a contribution.
//
// The Incantations (W149, feats_chain.go): the server hears the three lines in street chat itself and
// counts each player's line once a street a run, as locations/location.js 4522-4570.
//
// Night Lights (I282, feats_night.go): a Feat outside the order, on the days -night-lights names, off without it.
//
// Departures: the Feats take turns (the source ran each once, on its own
// game_day); there is no make-up Feat after a failed one; the Conch gate
// (inc_feats.js:43 has_blown_conch) is not applied, as in solo.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"
)

//go:embed data/feats.json
var featsJSON []byte

const (
	ledgerRouteFeat = "/groddle/v1/ledger/feat"
	featTop         = 5     // the top contributors players see
	featBoardMax    = 2_000 // report #1538's neighbour #1526: the most rows a feat_board carries (and featLast keeps)
	featBoardGapMs  = 1_000 // one feat_board of each kind a second per player
	featMaxN        = 100_000
	featKeepSeen    = 20_000
	featKeepFirst   = 4_000   // the streets kept per player for first-street (the archive has 1,422)
	featKeepIds     = 256     // G968: the report ids a run keeps per player (the game sends one at a time)
	featKeepDays    = 4       // UTC days of active players kept
	featDayMax      = 100_000 // the most players one day keeps (a bound)

	featDonationWhy = "feat_donation" // LedgerSpend.php's why for a donation Feat's spend

	// Pace end-of-Feat ledger payouts so 100+ contributor Feats do not burst Kinsta into HTTP 429s.
	featCreditMaxInFlight = 2
	featCreditPace        = 250 * time.Millisecond
)

// featDonationRe is a donation's spend id (LedgerSpend.php opId; the game's feats-mp.js donationOp).
var featDonationRe = regexp.MustCompile(`^fdon-[0-9a-f]{16}$`)

// featReportRe is a report id (G968; the game's js/feat-owed.js owedId).
var featReportRe = regexp.MustCompile(`^fo-[a-z0-9]{8,32}$`)

var featsFileFlag = flag.String("feats-file", "", "file that keeps the shared Feat, who contributed and was rewarded, and the rewards not yet applied (default: realtime-feats.json beside -secret-file; off: memory only)")

// featsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var featsFileForTest string

func init() { modules = append(modules, newFeats) }

// —— The table (data/feats.json) ——

type featPace struct {
	N       int64 `json:"n"`
	EveryMs int64 `json:"everyMs"`
	Burst   int64 `json:"burst"`
}

type featAct struct {
	N      int64  `json:"n"`
	Dedupe string `json:"dedupe"` // "street" (once per Feat) | "street-day" (once per game day) | "first-street" (see firstStreet) | ""
}

type featDef struct {
	Title     string             `json:"title"`
	Epic      int                `json:"epic"`
	Goal      int64              `json:"goal"` // the table's goals: the floor, and the goals when yesterday is unknown
	Bonus     int64              `json:"bonus"`
	Super     int64              `json:"super"`
	Share     int64              `json:"share"` // one player's share of the minimum (one sitting)
	Pace      featPace           `json:"pace"`
	Acts      map[string]featAct `json:"acts"`
	Elsewhere bool               `json:"elsewhere"` // the game counts its first feats:contributed itself
	Donate    string             `json:"donate"`    // G786: the class a donation Feat counts, spent through the ledger
}

type featRewardDef struct {
	XP          float64     `json:"xp"`
	Currants    float64     `json:"currants"`
	Mood        float64     `json:"mood"`
	Energy      float64     `json:"energy"`
	Favor       []projFavor `json:"favor"`
	Small       string      `json:"small"`
	Medium      string      `json:"medium"`
	Large       string      `json:"large"`
	LargePlaces int         `json:"largePlaces"`
	TopPlaces   int         `json:"topPlaces"`
	CigarPlaces int         `json:"cigarPlaces"`
}

type featTable struct {
	EpochMs    int64              `json:"epochMs"`
	RunMs      int64              `json:"runMs"`
	GameDayMs  int64              `json:"gameDayMs"`
	QuickMs    int64              `json:"quickMs"`
	PlayersMax int64              `json:"goalPlayersMax"` // yesterday's players count toward the goals up to this many (0: no cap)
	Order      []string           `json:"order"`
	Feats      map[string]featDef `json:"feats"`
	Epics      map[string]int     `json:"epics"`
	Reward     featRewardDef      `json:"reward"`
}

// —— State ——

type featEntry struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	N     int64  `json:"n"`
	At    int64  `json:"at"` // ms it reached N (ties rank by who got there first)
	First int64  `json:"first"`
}

type featRun struct {
	Run     int64           `json:"run"`
	Feat    string          `json:"feat"`
	Start   int64           `json:"start"`
	End     int64           `json:"end"`
	Total   int64           `json:"total"`
	Tier    int             `json:"tier"`
	Goal    int64           `json:"goal,omitempty"` // the run's goals (runGoals); 0 (a run kept from before G656): the table's
	Bonus   int64           `json:"bonus,omitempty"`
	Super   int64           `json:"super,omitempty"`
	Basis   int64           `json:"basis,omitempty"` // yesterday's active players the goals came from, -1 unknown (0 with no goals: the table's)
	Players []*featEntry    `json:"players"`
	Seen    map[string]bool `json:"seen,omitempty"` // dedupe keys (streets streaked, qurazy streets, donation spend ids)
	// Carry (G786): per player, a donation Feat's amount reported but not yet counted, counted at the pace.
	Carry map[int64]int64 `json:"carry,omitempty"`
	// Ids (G968): per player, the last featKeepIds report ids and what each has counted.
	Ids map[int64][]*featReport `json:"ids,omitempty"`
	// W149 (feats_chain.go): this run counts the incantations from the street's own chat, a player's line
	// once a street (Said); Steps is the last line of each chain going. A run begun before has no Chain.
	Chain bool               `json:"chain,omitempty"`
	Said  map[string][]int64 `json:"said,omitempty"`
	Steps map[string]int     `json:"steps,omitempty"`
	idx   map[int64]*featEntry
}

// featReport is one report id: done of want counted so far (done >= want: settled).
type featReport struct {
	ID   string `json:"id"`
	Done int64  `json:"done"`
	Want int64  `json:"want"`
}

// featAsk is what a feat_counted answers: the report's street and id, and the id's done and want.
type featAsk struct {
	Street string
	ID     string
	Done   int64
	Want   int64
}

// report is the player's report id, nil when this run has not counted it.
func (r *featRun) report(player int64, id string) *featReport {
	for _, rep := range r.Ids[player] {
		if rep.ID == id {
			return rep
		}
	}
	return nil
}

// remember keeps a report id for the player (the oldest goes past featKeepIds).
func (r *featRun) remember(player int64, id string, want int64) *featReport {
	if r.Ids == nil {
		r.Ids = map[int64][]*featReport{}
	}
	rep := &featReport{ID: id, Want: want}
	list := append(r.Ids[player], rep)
	if len(list) > featKeepIds {
		list = slices.Clone(list[len(list)-featKeepIds:])
	}
	r.Ids[player] = list
	return rep
}

// settle marks a report id counted in full (a donation the server has taken on), on the ask too.
func (r *featRun) settle(player int64, a *featAsk, n int64) {
	if a.ID == "" {
		return
	}
	rep := r.report(player, a.ID)
	if rep == nil {
		rep = r.remember(player, a.ID, n)
	}
	rep.Done = max(rep.Done, rep.Want)
	a.Done, a.Want = rep.Done, rep.Want
}

type featTopRow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	N    int64  `json:"n"`
}

// featLast is the Feat that ended last, for the panel.
type featLast struct {
	Run   int64        `json:"run"`
	Feat  string       `json:"feat"`
	Total int64        `json:"total"`
	Goal  int64        `json:"goal"`
	Tier  int          `json:"tier"`
	Count int          `json:"count"`
	Top   []featTopRow `json:"top"`
	// All (#1526): every contributor in place order (at most featBoardMax), for feat_board "last".
	// A Feat that ended before it was kept has none: the board then has only Top.
	All []featTopRow `json:"all,omitempty"`
}

type featCredit struct {
	ID       string          `json:"id"`
	Player   int64           `json:"player"`
	Currants int64           `json:"currants"`
	Msg      json.RawMessage `json:"msg"`
	busy     bool
	tries    int
}

type featOwed struct {
	ID  string          `json:"id"`
	Msg json.RawMessage `json:"msg"`
}

type featState struct {
	Run       *featRun               `json:"run"`
	Last      *featLast              `json:"last,omitempty"`
	Shift     int64                  `json:"shift,omitempty"`     // QA (feat_dev): ms the schedule runs ahead
	FeatShift int64                  `json:"featShift,omitempty"` // QA: turns the order runs ahead
	Ever      map[int64][]string     `json:"ever"`                // Feats a player has contributed to (feats_has_contributed)
	Rewarded  map[int64][]string     `json:"rewarded"`            // Feats a player was rewarded for (feats.feats)
	Credits   map[string]*featCredit `json:"credits"`
	Owed      map[int64][]featOwed   `json:"owed"`
	// Days: per UTC day ("2026-11-10"), the players whose game socket was signed in that day (G656).
	// DaysSince: ms the count began; a day before it is unknown (a partial day would undercount).
	Days      map[string][]int64 `json:"days,omitempty"`
	DaysSince int64              `json:"daysSince,omitempty"`
	// FirstStreets: per player, the streets whose first-visit Qurazy was credited (dedupe "first-street", G754), any run.
	FirstStreets map[int64][]string `json:"firstStreets,omitempty"`
	// Flies (I282, feats_night.go): per player, the Fireflies they caught that have not counted and are not let out yet.
	Flies map[int64]int64 `json:"flies,omitempty"`
}

// featGoals is a run's three goals.
type featGoals struct{ Goal, Bonus, Super int64 }

func newFeatState() *featState {
	return &featState{Ever: map[int64][]string{}, Rewarded: map[int64][]string{}, Credits: map[string]*featCredit{}, Owed: map[int64][]featOwed{}, FirstStreets: map[int64][]string{}}
}

// featLedger is the site's ledger for Feat rewards: put got in, once per id.
type featLedger interface {
	feat(id string, user int64, got tradeGoods) ledgerAnswer
}

// featSpender is the site's ledger/spend for a donation Feat (party_spaces.go httpLedger.spend).
type featSpender interface {
	spend(op string, id int64, gave tradeGoods, why string) ledgerAnswer
}

func (l *httpLedger) feat(id string, user int64, got tradeGoods) ledgerAnswer {
	return l.call(ledgerRouteFeat, map[string]any{"id": id, "user": user, "got": goodsJSON(got)})
}

type featBucket struct {
	have float64
	at   time.Time
}

type feats struct {
	pace    *owedPacer // what is owed goes owedBatch at a time (owed_pace.go)
	h       *Hub
	t       featTable
	st      *featState
	path    string
	ledger  featLedger  // nil: no ledger (see trusted)
	spender featSpender // nil: no ledger; a donation counts at the pace (or in full when trusted)
	trusted bool        // -trade-ledger off: rewards' currants are the client's (development only)
	spawn   func(func())
	dev     bool
	night   *nightDays // Night Lights' days (feats_night.go), nil: off

	buckets    map[int64]map[string]*featBucket
	endStop    func() bool
	carryAt    bool             // a drain of the carry is due (G786)
	progressAt  bool             // a feat_progress is due
	saveAt      bool             // a save is due
	saveStop    func() bool
	dayAt       string           // the UTC day players were last counted for (noteDay)
	boardAt     map[string]int64 // #1526: "<player>:<which>" -> ms of the last feat_board answered
	// Paced payout queue for end-of-Feat currant credits so large Feats never burst the site's rate limit.
	creditInFlight    int
	creditMaxInFlight int
	creditQueue       []*featCredit
	creditQueued      map[string]bool
	creditNextAt      time.Time
	creditTimer       func() bool
	creditPace        time.Duration
}

func newFeats(h *Hub) Module {
	var t featTable
	if err := json.Unmarshal(featsJSON, &t); err != nil || len(t.Order) == 0 {
		panic(fmt.Sprintf("realtime: data/feats.json: %v", err))
	}
	path := featsFileForTest
	if !testing.Testing() && featsFileForTest == "" {
		path = *featsFileFlag
		if path == "" {
			if f := flag.Lookup("secret-file"); f != nil && f.Value.String() != "" {
				path = filepath.Join(filepath.Dir(expandHome(f.Value.String())), "realtime-feats.json")
			}
		}
	}
	if path == "off" {
		path = ""
	}
	m := newFeatsWith(h, t, path)
	m.dev = os.Getenv("GRODDLE_FEATS_DEV") == "1"
	if !testing.Testing() {
		m.setNight(*nightLightsFlag)
		site, missing := newLedgerFromFlags()
		if hl, ok := site.(*httpLedger); ok && hl != nil {
			m.ledger = hl
			m.spender = hl
		}
		m.trusted = site == nil && !missing
	}
	return m
}

func newFeatsWith(h *Hub, t featTable, path string) *feats {
	if t.RunMs <= 0 {
		t.RunMs = 24 * 60 * 60 * 1000
	}
	if t.GameDayMs <= 0 {
		t.GameDayMs = 4 * 60 * 60 * 1000
	}
	pace := featCreditPace
	maxInFlight := featCreditMaxInFlight
	if testing.Testing() {
		pace = 0
		maxInFlight = 0
	}
	m := &feats{h: h, t: t, st: newFeatState(), path: path, spawn: func(fn func()) { go fn() }, buckets: map[int64]map[string]*featBucket{}, creditQueued: map[string]bool{}, creditPace: pace, creditMaxInFlight: maxInFlight}
	m.pace = newOwedPacer(h, m.owedItems)
	if path != "" {
		if err := m.load(); err != nil {
			log.Printf("feats %s: %v (the Feat is kept in memory only)", path, err)
			m.path = ""
		} else if m.st.Run != nil {
			log.Printf("feats %s: %s run %d, %d contributors, %d rewards to credit", path, m.st.Run.Feat, m.st.Run.Run, len(m.st.Run.Players), len(m.st.Credits))
		}
	}
	return m
}

func (m *feats) Register(r *Registry) {
	r.Handle("feat_add", m.add)
	r.Handle("feat_ack", m.ack)
	r.Handle("feat_sync", m.sync)
	r.Handle("feat_dev", m.devMsg)
	r.Handle("feat_board", m.board)
	r.OnConnect(m.connected)
	r.OnChat(m.chainSaid) // W149 (feats_chain.go)
	r.OnJoin(m.chainJoined)
	r.OnDisconnect(func(cl *Client) {
		for _, k := range []string{"run", "last"} {
			delete(m.boardAt, fmt.Sprintf("%d:%s", cl.ID(), k))
		}
		m.forgetFullBuckets(cl.ID()) // a reload never refills the pace (R3): only a bucket already full goes
		m.pace.drop(cl)
	})
	r.OnShutdown(m.flushSave)
	// G1375: yesterday's players (UTC day), for a seasonal project's size at its spawn (glitchmas_tree.go); false when unknown.
	r.Provide("feats.yesterday", func() (int64, bool) { return m.yesterday(m.h.Now().UnixMilli()) })
	// A module that sees a contribution itself (a hi sign landing, a package left with a Butler) counts it here, at no pace.
	r.Provide("feats.count", func(id int64, name, feat string, n int64) int64 {
		run := m.current()
		if run == nil || feat != run.Feat || n <= 0 {
			return 0
		}
		n = min(n, featMaxN)
		m.count(run, id, name, n)
		return n
	})
	// I282 (feats_night.go): a street's Firefly went into a jar, or came out of one.
	r.Provide("feats.firefly.caught", m.nightCaught)
	r.Provide("feats.firefly.out", m.nightLetOut)
}

// —— Persistence ——

func (m *feats) load() error {
	flushStateWrites(m.path) // statewrite.go: a write still on its way lands first
	b, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st := newFeatState()
	if err := json.Unmarshal(b, st); err != nil {
		return err
	}
	if st.Ever == nil {
		st.Ever = map[int64][]string{}
	}
	if st.Rewarded == nil {
		st.Rewarded = map[int64][]string{}
	}
	if st.Credits == nil {
		st.Credits = map[string]*featCredit{}
	}
	if st.Owed == nil {
		st.Owed = map[int64][]featOwed{}
	}
	if st.FirstStreets == nil {
		st.FirstStreets = map[int64][]string{}
	}
	if r := st.Run; r != nil {
		if _, ok := m.t.Feats[r.Feat]; !ok {
			st.Run = nil
		} else {
			r.idx = map[int64]*featEntry{}
			kept := r.Players[:0]
			for _, e := range r.Players {
				if e != nil && e.ID > 0 {
					r.idx[e.ID] = e
					kept = append(kept, e)
				}
			}
			r.Players = kept
			if r.Seen == nil {
				r.Seen = map[string]bool{}
			}
			for id, list := range r.Ids {
				r.Ids[id] = slices.DeleteFunc(list, func(rep *featReport) bool { return rep == nil })
			}
		}
	}
	m.st = st
	return nil
}

func cloneFeatRun(r *featRun) *featRun {
	if r == nil {
		return nil
	}
	cp := *r
	cp.idx = nil
	if r.Players != nil {
		cp.Players = make([]*featEntry, len(r.Players))
		for i, e := range r.Players {
			if e != nil {
				ce := *e
				cp.Players[i] = &ce
			}
		}
	}
	cp.Seen = maps.Clone(r.Seen)
	cp.Carry = maps.Clone(r.Carry)
	if r.Ids != nil {
		cp.Ids = make(map[int64][]*featReport, len(r.Ids))
		for k, list := range r.Ids {
			if list == nil {
				cp.Ids[k] = nil
				continue
			}
			out := make([]*featReport, len(list))
			for i, rep := range list {
				if rep != nil {
					cr := *rep
					out[i] = &cr
				}
			}
			cp.Ids[k] = out
		}
	}
	if r.Said != nil {
		cp.Said = make(map[string][]int64, len(r.Said))
		for k, v := range r.Said {
			cp.Said[k] = slices.Clone(v)
		}
	}
	cp.Steps = maps.Clone(r.Steps)
	return &cp
}

func cloneFeatState(st *featState) *featState {
	if st == nil {
		return nil
	}
	cp := &featState{
		Run:       cloneFeatRun(st.Run),
		Shift:     st.Shift,
		FeatShift: st.FeatShift,
		DaysSince: st.DaysSince,
		Flies:     maps.Clone(st.Flies),
	}
	if st.Last != nil {
		l := *st.Last
		l.Top = slices.Clone(st.Last.Top)
		l.All = slices.Clone(st.Last.All)
		cp.Last = &l
	}
	if st.Ever != nil {
		cp.Ever = make(map[int64][]string, len(st.Ever))
		for k, v := range st.Ever {
			cp.Ever[k] = slices.Clone(v)
		}
	}
	if st.Rewarded != nil {
		cp.Rewarded = make(map[int64][]string, len(st.Rewarded))
		for k, v := range st.Rewarded {
			cp.Rewarded[k] = slices.Clone(v)
		}
	}
	if st.Credits != nil {
		cp.Credits = make(map[string]*featCredit, len(st.Credits))
		for k, v := range st.Credits {
			if v != nil {
				c := *v
				c.Msg = slices.Clone(v.Msg)
				cp.Credits[k] = &c
			} else {
				cp.Credits[k] = nil
			}
		}
	}
	if st.Owed != nil {
		cp.Owed = make(map[int64][]featOwed, len(st.Owed))
		for k, list := range st.Owed {
			if list == nil {
				cp.Owed[k] = nil
				continue
			}
			out := make([]featOwed, len(list))
			for i, o := range list {
				out[i] = featOwed{ID: o.ID, Msg: slices.Clone(o.Msg)}
			}
			cp.Owed[k] = out
		}
	}
	if st.Days != nil {
		cp.Days = make(map[string][]int64, len(st.Days))
		for k, v := range st.Days {
			cp.Days[k] = slices.Clone(v)
		}
	}
	if st.FirstStreets != nil {
		cp.FirstStreets = make(map[int64][]string, len(st.FirstStreets))
		for k, v := range st.FirstStreets {
			cp.FirstStreets[k] = slices.Clone(v)
		}
	}
	return cp
}

// save writes the whole state now; false when it could not (it stays in memory).
func (m *feats) save() bool {
	if m.saveStop != nil {
		m.saveStop()
		m.saveStop = nil
	}
	m.saveAt = false
	if m.path == "" {
		return true
	}
	snap := cloneFeatState(m.st)
	if err := writeStateFuncSoon(m.path, func() ([]byte, error) {
		return json.Marshal(snap)
	}); err != nil {
		log.Printf("feats %s: %v", m.path, err)
		return false
	}
	return true
}

func (m *feats) flushSave() {
	if m.saveStop != nil {
		m.saveStop()
		m.saveStop = nil
	}
	if m.saveAt {
		m.saveAt = false
		m.save()
	}
}

// saveSoon writes within a second (contributions come often; one a second is plenty).
func (m *feats) saveSoon() {
	if m.path == "" || m.saveAt {
		return
	}
	m.saveAt = true
	m.saveStop = m.h.After(time.Second, func() {
		m.saveAt = false
		m.saveStop = nil
		m.save()
	})
}

// saveDebounced coalesces high-churn ack/reward saves in production while keeping test writes immediate.
func (m *feats) saveDebounced() {
	if m.path == "" {
		return
	}
	if stateSaveDebounce <= 0 {
		m.save()
		return
	}
	if m.saveAt {
		return
	}
	m.saveAt = true
	m.saveStop = m.h.After(stateSaveDebounce, func() {
		m.saveAt = false
		m.saveStop = nil
		m.save()
	})
}

// —— Yesterday's active players and the run's goals (G656) ——

func featDay(ms int64) string { return time.UnixMilli(ms).UTC().Format("2006-01-02") }

// noteDay: on the first note of a new UTC day, everyone still signed in counts for it too.
func (m *feats) noteDay() {
	day := featDay(m.ms())
	if m.dayAt == day {
		return
	}
	m.dayAt = day
	for id := range m.h.clients {
		m.addActive(day, id)
	}
}

// noteActive counts a player as active today.
func (m *feats) noteActive(id int64) {
	m.noteDay()
	m.addActive(featDay(m.ms()), id)
}

func (m *feats) addActive(day string, id int64) {
	if id <= 0 || slices.Contains(m.st.Days[day], id) || len(m.st.Days[day]) >= featDayMax {
		return
	}
	if m.st.Days == nil {
		m.st.Days = map[string][]int64{}
	}
	if m.st.DaysSince == 0 {
		m.st.DaysSince = m.ms()
	}
	m.st.Days[day] = append(m.st.Days[day], id)
	// Keep the newest featKeepDays days (the keys sort as dates).
	if len(m.st.Days) > featKeepDays {
		days := make([]string, 0, len(m.st.Days))
		for d := range m.st.Days {
			days = append(days, d)
		}
		sort.Strings(days)
		for _, d := range days[:len(days)-featKeepDays] {
			delete(m.st.Days, d)
		}
	}
	m.saveSoon()
}

// yesterday is the active players of the UTC day before the one at ms; false when that day was not wholly counted.
func (m *feats) yesterday(ms int64) (int64, bool) {
	t := time.UnixMilli(ms).UTC()
	from := time.Date(t.Year(), t.Month(), t.Day()-1, 0, 0, 0, 0, time.UTC)
	if m.st.DaysSince <= 0 || m.st.DaysSince > from.UnixMilli() {
		return 0, false
	}
	return int64(len(m.st.Days[from.Format("2006-01-02")])), true
}

// runGoals are the goals of a run of def starting at start: the share times yesterday's
// players (at most PlayersMax), never below the table's minimum; the bonus and supermegabonus
// keep the table's ratios. basis is yesterday's players, -1 when unknown (the table's goals).
func (m *feats) runGoals(def featDef, start int64) (featGoals, int64) {
	table := featGoals{def.Goal, def.Bonus, def.Super}
	n, ok := m.yesterday(start)
	if !ok {
		return table, -1
	}
	if def.Share <= 0 || def.Goal <= 0 {
		return table, n
	}
	players := n
	if m.t.PlayersMax > 0 {
		players = min(players, m.t.PlayersMax)
	}
	goal := def.Share * players
	if goal <= def.Goal {
		return table, n
	}
	return featGoals{goal, goal * def.Bonus / def.Goal, goal * def.Super / def.Goal}, n
}

// goalsOf is a run's goals; a run kept from before it had its own has the table's.
func (m *feats) goalsOf(r *featRun) featGoals {
	if r.Goal > 0 {
		return featGoals{r.Goal, r.Bonus, r.Super}
	}
	def := m.t.Feats[r.Feat]
	return featGoals{def.Goal, def.Bonus, def.Super}
}

// —— The schedule ——

func (m *feats) ms() int64 { return m.h.Now().UnixMilli() }

func floorDiv(a, b int64) int64 {
	q := a / b
	if (a%b != 0) && ((a < 0) != (b < 0)) {
		q--
	}
	return q
}

// schedule is the run open at now: inc_feats.js feats_get, one Feat for runMs from its start, in turns.
func (m *feats) schedule(now int64) (n, start, end int64, feat string) {
	n = floorDiv(now+m.st.Shift-m.t.EpochMs, m.t.RunMs)
	start = m.t.EpochMs + n*m.t.RunMs - m.st.Shift
	k := int64(len(m.t.Order))
	feat = m.t.Order[((n+m.st.FeatShift)%k+k)%k]
	if m.nightRun(n) {
		feat = nightLightsFeat
	}
	return n, start, start + m.t.RunMs, feat
}

// current is the open run, ending the last one and starting the next when its day is over.
func (m *feats) current() *featRun {
	n, start, end, feat := m.schedule(m.ms())
	r := m.st.Run
	// Night Lights turned on or off in the middle of a run waits for the next one (feats_night.go).
	if r != nil && r.Run == n && (r.Feat == feat || r.Feat == nightLightsFeat || feat == nightLightsFeat) {
		if m.endStop == nil {
			m.arm(r)
		}
		return r
	}
	if r != nil {
		m.end(r)
	}
	if !m.nightOpen() {
		m.st.Flies = nil // Night Lights is over, or off (feats_night.go)
	}
	m.noteDay()
	g, basis := m.runGoals(m.t.Feats[feat], start)
	r = &featRun{Run: n, Feat: feat, Start: start, End: end, Goal: g.Goal, Bonus: g.Bonus, Super: g.Super, Basis: basis, Chain: feat == incantationFeat, Seen: map[string]bool{}, idx: map[int64]*featEntry{}}
	m.st.Run = r
	m.save()
	log.Printf("feat run %d: %s until %s, goals %d/%d/%d (yesterday's players %d)", n, feat, time.UnixMilli(end).UTC().Format(time.RFC3339), g.Goal, g.Bonus, g.Super, basis)
	m.arm(r)
	for _, cl := range m.h.clients {
		m.h.SendLocked(cl, m.stateJSON(r, cl.ID()))
	}
	return r
}

// arm wakes the module when the run's day is over, so the end is told on time.
func (m *feats) arm(r *featRun) {
	if m.endStop != nil {
		m.endStop()
	}
	wait := time.Duration(r.End-m.ms())*time.Millisecond + 50*time.Millisecond
	if wait < 0 {
		wait = 0
	}
	run := r.Run
	m.endStop = m.h.After(wait, func() {
		m.endStop = nil
		if m.st.Run != nil && m.st.Run.Run == run {
			m.current()
		}
	})
}

func (m *feats) tierOf(g featGoals, total int64) int {
	tier := 0
	for _, g := range []int64{g.Goal, g.Bonus, g.Super} {
		if g > 0 && total >= g {
			tier++
		}
	}
	return tier
}

// ranked is the run's contributors by amount, then by who reached it first.
func ranked(r *featRun) []*featEntry {
	out := append([]*featEntry(nil), r.Players...)
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].N != out[b].N {
			return out[a].N > out[b].N
		}
		if out[a].At != out[b].At {
			return out[a].At < out[b].At
		}
		return out[a].ID < out[b].ID
	})
	return out
}

// boardRows is every contributor in place order (place = index + 1), at most featBoardMax.
func boardRows(sorted []*featEntry) []featTopRow {
	out := make([]featTopRow, 0, min(featBoardMax, len(sorted)))
	for _, e := range sorted[:min(featBoardMax, len(sorted))] {
		out = append(out, featTopRow{ID: e.ID, Name: e.Name, N: e.N})
	}
	return out
}

// board answers feat_board (#1526, "it would be nice to have the option to see everyone there"): the
// whole ranked list of today's Feat ({"which":"run"}, the default) or of the one that ended last
// ({"which":"last"}), only to the player who asked and only when asked (the panel's Show all), so the
// once-a-second feat_progress stays the top five. One of each a second per player; more are dropped.
//
//	{"t":"feat_board","which":"run"|"last","run":n,"feat":"…","count":n,"rows":[{"id","name","n"}],"partial":bool}
//
// Names are the ones the top five already shows (the name each player had when they last contributed).
func (m *feats) board(cl *Client, frame json.RawMessage) {
	var msg struct {
		Which string `json:"which"`
	}
	_ = json.Unmarshal(frame, &msg)
	which := "run"
	if msg.Which == "last" {
		which = "last"
	}
	now := m.h.Now().UnixMilli()
	key := fmt.Sprintf("%d:%s", cl.ID(), which)
	if at, ok := m.boardAt[key]; ok && now-at < featBoardGapMs {
		return
	}
	if m.boardAt == nil {
		m.boardAt = map[string]int64{}
	}
	m.boardAt[key] = now
	out := map[string]any{"t": "feat_board", "which": which, "run": int64(0), "feat": "", "count": 0, "rows": []featTopRow{}}
	if which == "last" {
		if l := m.st.Last; l != nil {
			rows, partial := l.All, false
			if len(rows) == 0 && len(l.Top) > 0 {
				rows, partial = l.Top, true
			}
			out["run"], out["feat"], out["count"], out["rows"] = l.Run, l.Feat, l.Count, rows
			if partial || l.Count > len(rows) {
				out["partial"] = true
			}
		}
	} else if r := m.current(); r != nil {
		sorted := ranked(r)
		out["run"], out["feat"], out["count"], out["rows"] = r.Run, r.Feat, len(sorted), boardRows(sorted)
		if len(sorted) > featBoardMax {
			out["partial"] = true
		}
	}
	m.h.SendLocked(cl, out)
}

func topRows(sorted []*featEntry) []featTopRow {
	out := []featTopRow{}
	for _, e := range sorted[:min(featTop, len(sorted))] {
		out = append(out, featTopRow{ID: e.ID, Name: e.Name, N: e.N})
	}
	return out
}

// —— Contributions ——

// reply is the feat_counted answer; the report's street and id go back, so the game knows which report it answers.
func (m *feats) reply(cl *Client, run *featRun, feat string, n int64, reason string, a featAsk) {
	msg := map[string]any{"t": "feat_counted", "feat": feat, "n": n, "run": int64(0), "total": int64(0), "mine": int64(0), "place": 0}
	if a.Street != "" {
		msg["street"] = a.Street
	}
	if a.ID != "" {
		msg["id"], msg["done"], msg["want"] = a.ID, a.Done, a.Want
	}
	if run != nil {
		msg["run"], msg["total"] = run.Run, run.Total
		if e := run.idx[cl.ID()]; e != nil {
			msg["mine"] = e.N
			msg["place"] = m.place(run, cl.ID())
		}
	}
	if reason != "" {
		msg["reason"] = reason
	}
	m.h.SendLocked(cl, msg)
}

func (m *feats) place(r *featRun, id int64) int {
	for i, e := range ranked(r) {
		if e.ID == id {
			return i + 1
		}
	}
	return 0
}

// forgetFullBuckets drops a player's pace buckets that have refilled by now (a new one starts as
// full), keeping the rest: the pace is the character's, not the socket's, so a reload or a second
// browser counts no more than one page would (location.js:255, five repeat quoins a game day).
func (m *feats) forgetFullBuckets(id int64) {
	byFeat := m.buckets[id]
	now := m.h.Now()
	for feat, b := range byFeat {
		def, ok := m.t.Feats[feat]
		p := def.Pace
		if !ok || p.N <= 0 || p.EveryMs <= 0 || p.Burst <= 0 {
			delete(byFeat, feat)
			continue
		}
		if b.have+float64(now.Sub(b.at).Milliseconds())*float64(p.N)/float64(p.EveryMs) >= float64(p.Burst) {
			delete(byFeat, feat)
		}
	}
	if len(byFeat) == 0 {
		delete(m.buckets, id)
	}
}

// take spends up to n from the player's bucket for this Feat: n every everyMs, at most burst held.
func (m *feats) take(id int64, feat string, def featDef, n int64) int64 {
	p := def.Pace
	if p.N <= 0 || p.EveryMs <= 0 || p.Burst <= 0 {
		return n
	}
	byFeat := m.buckets[id]
	if byFeat == nil {
		byFeat = map[string]*featBucket{}
		m.buckets[id] = byFeat
	}
	now := m.h.Now()
	b := byFeat[feat]
	if b == nil {
		b = &featBucket{have: float64(p.Burst), at: now}
		byFeat[feat] = b
	}
	rate := float64(p.N) / float64(p.EveryMs) // per ms
	b.have = math.Min(float64(p.Burst), b.have+float64(now.Sub(b.at).Milliseconds())*rate)
	b.at = now
	got := min(n, int64(math.Floor(b.have+1e-9)))
	if got <= 0 {
		return 0
	}
	b.have -= float64(got)
	return got
}

func (m *feats) add(cl *Client, frame json.RawMessage) {
	var msg struct {
		Feat   string `json:"feat"`
		N      int64  `json:"n"`
		Act    string `json:"act"`
		Street string `json:"street"`
		Op     string `json:"op"`
		C      string `json:"c"`
		ID     string `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Feat) > 40 || len(msg.Act) > 16 || len(msg.Op) > 40 || len(msg.C) > 40 {
		m.reply(cl, nil, "", 0, "bad", featAsk{})
		return
	}
	ask := featAsk{}
	if streetRe.MatchString(msg.Street) {
		ask.Street = msg.Street
	}
	if featReportRe.MatchString(msg.ID) {
		ask.ID = msg.ID
	}
	street := ask.Street
	run := m.current()
	if msg.Feat != run.Feat {
		m.reply(cl, run, msg.Feat, 0, "not_today", ask)
		return
	}
	if run.Chain || run.Feat == nightLightsFeat { // W149: the server hears the lines itself; I282: and sees the Fireflies
		m.reply(cl, run, msg.Feat, 0, "already", ask)
		return
	}
	// G968: a report asked again. Counted in full: say so and count nothing; counted in part: only the rest.
	var rep *featReport
	if ask.ID != "" {
		if rep = run.report(cl.ID(), ask.ID); rep != nil {
			ask.Done, ask.Want = rep.Done, rep.Want
			if rep.Done >= rep.Want {
				m.reply(cl, run, msg.Feat, 0, "dup", ask)
				return
			}
		}
	}
	def := m.t.Feats[run.Feat]
	if def.Donate != "" {
		m.donation(cl, run, def, msg.N, msg.Op, msg.C, ask)
		return
	}
	n := msg.N
	key := ""
	paced := true
	first := ""
	if len(def.Acts) > 0 {
		a, ok := def.Acts[msg.Act]
		if !ok {
			m.reply(cl, run, msg.Feat, 0, "act", ask)
			return
		}
		n = a.N
		if a.Dedupe != "" {
			if street == "" {
				m.reply(cl, run, msg.Feat, 0, "street", ask)
				return
			}
			switch a.Dedupe {
			case "street-day", "first-street":
				key = fmt.Sprintf("%d|%d|%s", cl.ID(), floorDiv(m.ms()-m.t.EpochMs, m.t.GameDayMs), gStreet(street))
			default:
				key = fmt.Sprintf("%d|%s", cl.ID(), gStreet(street))
			}
			// A report counted in part holds its street already: the rest is its own.
			if run.Seen[key] && rep == nil {
				m.reply(cl, run, msg.Feat, 0, "already", ask)
				return
			}
			if a.Dedupe == "first-street" && m.firstStreet(run, cl.ID(), gStreet(street)) {
				paced, first = false, gStreet(street)
			}
		}
	}
	// What the report asks in all; one ask counts at most the burst (an id carries the rest to the next ask).
	want := min(n, featMaxN)
	if rep != nil {
		want = rep.Want
		n = want - rep.Done
	}
	if def.Pace.Burst > 0 {
		n = min(n, def.Pace.Burst)
	}
	n = min(n, featMaxN)
	if n <= 0 {
		m.reply(cl, run, msg.Feat, 0, "amount", ask)
		return
	}
	if paced {
		n = m.take(cl.ID(), run.Feat, def, n)
	}
	if n <= 0 {
		if ask.ID != "" && rep == nil {
			ask.Want = want
		}
		m.reply(cl, run, msg.Feat, 0, "pace", ask)
		return
	}
	if key != "" && len(run.Seen) < featKeepSeen {
		run.Seen[key] = true
	}
	if first != "" {
		m.st.FirstStreets[cl.ID()] = append(m.st.FirstStreets[cl.ID()], first)
	}
	// The id is kept before the count, so the save the count makes holds both (a restart keeps them together).
	if ask.ID != "" {
		if rep == nil {
			rep = run.remember(cl.ID(), ask.ID, want)
		}
		rep.Done += n
		ask.Done, ask.Want = rep.Done, rep.Want
	}
	m.count(run, cl.ID(), cl.Name(), n)
	m.reply(cl, run, msg.Feat, n, "", ask)
}

// donation is a report on a donation Feat (G786): a spend the ledger settles counts in full, at no
// pace; anything the server cannot confirm counts at the pace and the rest is carried over. Either
// way the server has taken the whole report on, so its id (G968) is settled at once.
func (m *feats) donation(cl *Client, run *featRun, def featDef, n int64, op, class string, ask featAsk) {
	n = min(n, featMaxN)
	if n <= 0 {
		m.reply(cl, run, run.Feat, 0, "amount", ask)
		return
	}
	run.settle(cl.ID(), &ask, n)
	if !featDonationRe.MatchString(op) || class != def.Donate {
		if m.spender != nil {
			m.reply(cl, run, run.Feat, 0, "invalid", ask)
			return
		}
		m.paced(cl, run, def, n, ask)
		return
	}
	key := "don|" + op
	if run.Seen[key] {
		m.reply(cl, run, run.Feat, 0, "already", ask)
		return
	}
	if len(run.Seen) < featKeepSeen {
		run.Seen[key] = true
	}
	if m.spender == nil {
		if m.trusted {
			m.count(run, cl.ID(), cl.Name(), n) // -trade-ledger off: the client's word (development only)
			m.reply(cl, run, run.Feat, n, "", ask)
		} else {
			m.paced(cl, run, def, n, ask)
		}
		return
	}
	id, name, runN, feat := cl.ID(), cl.Name(), run.Run, run.Feat
	gave := tradeGoods{Items: []tradeItem{{C: class, N: int(n)}}}
	site := m.spender
	m.spawn(func() {
		a := site.spend(op, id, gave, featDonationWhy)
		m.h.After(0, func() { m.donated(id, name, runN, feat, n, a, ask) })
	})
}

// donated is the ledger's answer to a donation's spend: settled counts all of it.
func (m *feats) donated(id int64, name string, runN int64, feat string, n int64, a ledgerAnswer, ask featAsk) {
	run := m.current()
	cl := m.h.ClientLocked(id)
	if run == nil || run.Run != runN || run.Feat != feat {
		if cl != nil {
			m.reply(cl, run, feat, 0, "not_today", ask)
		}
		return
	}
	if a.Status == "settled" {
		m.count(run, id, name, n)
		if cl != nil {
			m.reply(cl, run, feat, n, "", ask)
		}
		return
	}
	if a.Status == "refused" || a.Status == "void" {
		if cl != nil {
			m.reply(cl, run, feat, 0, "refused", ask)
		}
		return
	}
	log.Printf("feat run %d: donation for %d: no answer from the ledger, counted at the pace", runN, id)
	if cl == nil {
		m.carry(run, id, n)
		return
	}
	m.paced(cl, run, m.t.Feats[feat], n, ask)
}

// paced counts what the bucket allows now and carries the rest over (G786: never dropped).
func (m *feats) paced(cl *Client, run *featRun, def featDef, n int64, ask featAsk) {
	got := m.take(cl.ID(), run.Feat, def, n)
	if got > 0 {
		m.count(run, cl.ID(), cl.Name(), got)
	}
	m.carry(run, cl.ID(), n-got)
	reason := ""
	if got <= 0 {
		reason = "carried"
	}
	m.reply(cl, run, run.Feat, got, reason, ask)
}

// carry keeps n of a donation Feat for a player to count at the pace (drainCarry).
func (m *feats) carry(run *featRun, id int64, n int64) {
	if n <= 0 {
		return
	}
	if run.Carry == nil {
		run.Carry = map[int64]int64{}
	}
	run.Carry[id] = min(run.Carry[id]+n, featMaxN)
	m.saveSoon()
	m.carrySoon(run)
}

// carrySoon drains the carry once the pace has let one more through.
func (m *feats) carrySoon(run *featRun) {
	if m.carryAt || len(run.Carry) == 0 {
		return
	}
	every := m.t.Feats[run.Feat].Pace.EveryMs
	if every <= 0 {
		every = 1000
	}
	m.carryAt = true
	m.h.After(time.Duration(every)*time.Millisecond, func() {
		m.carryAt = false
		m.drainCarry()
	})
}

// drainCarry counts what each online player's pace lets through of their carry; an offline one's waits.
func (m *feats) drainCarry() {
	run := m.current()
	if run == nil || len(run.Carry) == 0 {
		return
	}
	def := m.t.Feats[run.Feat]
	ids := make([]int64, 0, len(run.Carry))
	for id := range run.Carry {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		cl := m.h.ClientLocked(id)
		if cl == nil {
			continue
		}
		got := m.take(id, run.Feat, def, run.Carry[id])
		if got <= 0 {
			continue
		}
		m.count(run, id, cl.Name(), got)
		if run.Carry[id] -= got; run.Carry[id] <= 0 {
			delete(run.Carry, id)
		}
		m.reply(cl, run, run.Feat, got, "", featAsk{})
	}
	m.saveSoon()
	if m.anyOnlineCarry(run) {
		m.carrySoon(run)
	}
}

func (m *feats) anyOnlineCarry(run *featRun) bool {
	for id := range run.Carry {
		if m.h.ClientLocked(id) != nil {
			return true
		}
	}
	return false
}

// firstStreet: dedupe "first-street" (G754), true when this player has never been credited for this street,

// in any run. location.js 213-217: the first visit to a street always spawns a Qurazy (the five-a-day
// cap, location.js:255, only limits repeat visits), so that credit takes nothing from the pace; a street
// pays it once ever, which keeps a forged client's total bounded by the streets there are.
func (m *feats) firstStreet(run *featRun, id int64, street string) bool {
	had := m.st.FirstStreets[id]
	if slices.Contains(had, street) || len(had) >= featKeepFirst {
		return false
	}
	// A run from before G754 kept a credited street as id|street (dedupe "street").
	return !run.Seen[fmt.Sprintf("%d|%s", id, street)]
}

// count adds n for a player (groups/feat.js increment), tells the goals met and the first contribution.
func (m *feats) count(run *featRun, id int64, name string, n int64) {
	now := m.ms()
	def := m.t.Feats[run.Feat]
	m.noteActive(id)
	run.Total += n
	e := run.idx[id]
	firstThisRun := e == nil
	if e == nil {
		e = &featEntry{ID: id, Name: name, First: now}
		run.idx[id] = e
		run.Players = append(run.Players, e)
	}
	e.N += n
	e.At = now
	e.Name = name
	if tier := m.tierOf(m.goalsOf(run), run.Total); tier > run.Tier {
		run.Tier = tier
		m.toAll(map[string]any{"t": "feat_goal", "run": run.Run, "feat": run.Feat, "tier": tier, "total": run.Total})
		log.Printf("feat run %d: %s met goal %d at %d", run.Run, run.Feat, tier, run.Total)
	}
	if !slices.Contains(m.st.Ever[id], run.Feat) {
		m.first(run, id, def, now)
		m.save()
	} else if firstThisRun {
		m.runFirst(run, id, now)
		m.save()
	} else {
		m.saveSoon()
	}
	m.progressSoon()
}

// runFirst (#1120, #2286): a player's first count in a repeat run of a Feat they have put into before.
// Keeps Ever/Rewarded gating epics_contributed and epics_completed in first(), while counting
// feats:contributed once per run (and quick_on_your_feat inside 30 minutes) through an owed run-scoped
// feat_run_first so rotating-Feat players can earn Feater of Glory (17) through Famous Featologist (253).
// Even def.Elsewhere (makeup_feat_redux) counts here on repeat runs, since game.js only counts it once ever.
func (m *feats) runFirst(run *featRun, id int64, now int64) {
	counters := []map[string]any{{"counter": "feats:contributed", "n": 1}}
	grants := []string{}
	if now-run.Start <= m.t.QuickMs {
		grants = append(grants, "quick_on_your_feat")
	}
	fid := fmt.Sprintf("feat-f-%s-%d-%d", strconv.FormatInt(run.Run, 36), m.featIndex(run.Feat), id)
	m.owe(id, fid, map[string]any{
		"t":         "feat_run_first",
		"id":        fid,
		"feat":      run.Feat,
		"run":       run.Run,
		"counters":  counters,
		"grants":    grants,
		"remaining": m.vogRemaining(run),
	})
}

// vogRemaining is what the vog_text says is left (inc_feats.js 76-79: said while the total is at or
// under the goal), or -1 past it.
func (m *feats) vogRemaining(run *featRun) int64 {
	if goal := m.goalsOf(run).Goal; run.Total <= goal {
		return goal - run.Total
	}
	return -1
}

// first: inc_feats.js 53-84, the first contribution a player ever makes to this Feat.
func (m *feats) first(run *featRun, id int64, def featDef, now int64) {
	m.st.Ever[id] = append(m.st.Ever[id], run.Feat)
	counters := []map[string]any{}
	if !def.Elsewhere {
		counters = append(counters, map[string]any{"counter": "feats:contributed", "n": 1})
	}
	if def.Epic != 0 {
		epic := strconv.Itoa(def.Epic)
		counters = append(counters, map[string]any{"counter": "epics_contributed:" + epic, "n": 1})
		// 58-69: this Feat and every rewarded one of the epic.
		done := 1
		for _, f := range m.st.Rewarded[id] {
			if f != run.Feat && m.t.Feats[f].Epic == def.Epic {
				done++
			}
		}
		if done == m.t.Epics[epic] {
			counters = append(counters, map[string]any{"counter": "epics_completed:" + epic, "n": 1})
		}
	}
	grants := []string{}
	if now-run.Start <= m.t.QuickMs {
		grants = append(grants, "quick_on_your_feat")
	}
	// 76-79: the vog_text while the value is at or under the goal.
	remaining := m.vogRemaining(run)
	fid := fmt.Sprintf("feat-f-%d-%d", m.featIndex(run.Feat), id) // once per Feat ever
	m.owe(id, fid, map[string]any{"t": "feat_first", "id": fid, "feat": run.Feat, "run": run.Run, "counters": counters, "grants": grants, "remaining": remaining})
}

func (m *feats) progressSoon() {
	if m.progressAt {
		return
	}
	m.progressAt = true
	m.h.After(time.Second, func() {
		m.progressAt = false
		r := m.st.Run
		if r == nil {
			return
		}
		m.progressToEach(r)
	})
}

// progressToEach is feat_progress with each player's own amount and place (#683: a place told only on a
// contribution or a sync went stale as others passed you). Players with nothing in share one frame.
func (m *feats) progressToEach(r *featRun) {
	sorted := ranked(r)
	place := make(map[int64]int, len(sorted))
	mine := make(map[int64]int64, len(sorted))
	for i, e := range sorted {
		place[e.ID], mine[e.ID] = i+1, e.N
	}
	msg := map[string]any{"t": "feat_progress", "run": r.Run, "feat": r.Feat, "total": r.Total, "tier": r.Tier, "count": len(sorted), "top": topRows(sorted), "mine": int64(0), "place": 0}
	none, _ := json.Marshal(msg)
	for _, cl := range m.h.clients {
		at := place[cl.ID()]
		if at == 0 {
			m.h.pushLocked(cl, none)
			continue
		}
		msg["mine"], msg["place"] = mine[cl.ID()], at
		b, _ := json.Marshal(msg)
		m.h.pushLocked(cl, b)
	}
}

// —— The end of a Feat's day ——

func (m *feats) end(r *featRun) {
	g := m.goalsOf(r)
	sorted := ranked(r)
	tier := m.tierOf(g, r.Total)
	m.st.Last = &featLast{Run: r.Run, Feat: r.Feat, Total: r.Total, Goal: g.Goal, Tier: tier, Count: len(sorted), Top: topRows(sorted), All: boardRows(sorted)}
	m.st.Run = nil
	m.toAll(map[string]any{"t": "feat_ended", "run": r.Run, "feat": r.Feat, "total": r.Total, "goal": g.Goal, "tier": tier, "count": len(sorted), "top": topRows(sorted)})
	if tier == 0 || g.Goal <= 0 {
		log.Printf("feat run %d: %s failed at %d of %d (%d contributors)", r.Run, r.Feat, r.Total, g.Goal, len(sorted))
		m.save()
		return
	}
	// The pool scales with what was done (blog 2012-10-12), up to the supermegabonus: 1 to super/goal (3).
	scale := float64(min(r.Total, max(g.Super, g.Goal))) / float64(g.Goal)
	rw := m.t.Reward
	var asks []*featCredit
	for i, e := range sorted {
		place := i + 1
		favor := []map[string]any{}
		for _, f := range rw.Favor {
			favor = append(favor, map[string]any{"giant": f.Giant, "points": jsRound(f.Points * scale)})
		}
		currants := jsRound(rw.Currants * scale)
		rewards := map[string]any{"xp": jsRound(rw.XP * scale), "currants": currants, "mood": jsRound(rw.Mood * scale), "energy": jsRound(rw.Energy * scale), "favor": favor}
		items := []map[string]any{{"c": rw.Small, "n": 1}}
		switch {
		case place <= rw.LargePlaces:
			items = append(items, map[string]any{"c": rw.Large, "n": 1})
		case place <= rw.TopPlaces:
			items = append(items, map[string]any{"c": rw.Medium, "n": 1})
		}
		// inc_feats.js 139-144 and 281.
		counters := []map[string]any{{"counter": "feats:contributed_to", "n": 1}}
		grants := []string{}
		if place <= rw.TopPlaces {
			counters = append(counters, map[string]any{"counter": "feats:top_26", "n": 1})
		} else if place <= rw.CigarPlaces {
			grants = append(grants, "the_cigar")
		}
		if !slices.Contains(m.st.Rewarded[e.ID], r.Feat) {
			m.st.Rewarded[e.ID] = append(m.st.Rewarded[e.ID], r.Feat)
		}
		id := fmt.Sprintf("feat-r-%s-%d-%d", strconv.FormatInt(r.Run, 36), m.featIndex(r.Feat), e.ID)
		msg := map[string]any{"t": "feat_reward", "id": id, "feat": r.Feat, "run": r.Run, "place": place, "count": len(sorted), "tier": tier,
			"total": r.Total, "goal": g.Goal, "mine": e.N, "scale": scale, "rewards": rewards, "items": items, "counters": counters, "grants": grants}
		log.Printf("feat run %d: %s placed %d of %d with %d: %d iMG, %d currants", r.Run, e.Name, place, len(sorted), e.N, rewards["xp"], currants)
		if m.ledger == nil || currants <= 0 {
			if m.ledger == nil && !m.trusted && currants > 0 {
				rewards["currants"] = int64(0) // no ledger to put them in
			}
			m.owe(e.ID, id, msg)
			continue
		}
		b, _ := json.Marshal(msg)
		c := &featCredit{ID: id, Player: e.ID, Currants: currants, Msg: b}
		m.st.Credits[id] = c
		asks = append(asks, c)
	}
	m.save()
	for _, c := range asks {
		m.enqueueCredit(c)
	}
}

func (m *feats) enqueueCredit(c *featCredit) {
	if c == nil || c.busy || m.st.Credits[c.ID] != c {
		return
	}
	if m.creditQueued == nil {
		m.creditQueued = map[string]bool{}
	}
	if m.creditQueued[c.ID] {
		return
	}
	m.creditQueued[c.ID] = true
	m.creditQueue = append(m.creditQueue, c)
	m.drainCredits()
}

func (m *feats) drainCredits() {
	for (m.creditMaxInFlight <= 0 || m.creditInFlight < m.creditMaxInFlight) && len(m.creditQueue) > 0 {
		c := m.creditQueue[0]
		if c == nil || c.busy || m.st.Credits[c.ID] != c {
			m.creditQueue = m.creditQueue[1:]
			if c != nil {
				delete(m.creditQueued, c.ID)
			}
			continue
		}
		if m.creditPace > 0 {
			now := m.h.Now()
			if now.Before(m.creditNextAt) {
				if m.creditTimer == nil {
					wait := m.creditNextAt.Sub(now)
					m.creditTimer = m.h.After(wait, func() {
						m.creditTimer = nil
						m.drainCredits()
					})
				}
				return
			}
			m.creditNextAt = now.Add(m.creditPace)
		}
		m.creditQueue = m.creditQueue[1:]
		delete(m.creditQueued, c.ID)
		m.creditInFlight++
		m.askCredit(c)
	}
}

func (m *feats) askCredit(c *featCredit) {
	c.busy = true
	site := m.ledger
	id, player, got := c.ID, c.Player, tradeGoods{Items: []tradeItem{}, Currants: c.Currants}
	m.spawn(func() {
		a := site.feat(id, player, got)
		m.h.After(0, func() { m.credited(c, a) })
	})
}

func (m *feats) credited(c *featCredit, a ledgerAnswer) {
	c.busy = false
	if m.creditInFlight > 0 {
		m.creditInFlight--
	}
	defer m.drainCredits()
	if m.st.Credits[c.ID] != c {
		return
	}
	switch a.Status {
	case "settled", "refused", "void":
		var msg map[string]any
		json.Unmarshal(c.Msg, &msg)
		if a.Status != "settled" {
			log.Printf("feat reward %s: the ledger said %s; sent without currants", c.ID, a.Status)
			if rw, ok := msg["rewards"].(map[string]any); ok {
				rw["currants"] = 0
			}
		}
		delete(m.st.Credits, c.ID)
		m.owe(c.Player, c.ID, msg)
		m.saveDebounced()
	default:
		c.tries++
		wait := min(time.Minute, time.Second<<min(c.tries, 6)) + time.Duration(c.Player%5)*300*time.Millisecond
		log.Printf("feat reward %s: no ledger answer (try %d): again in %s", c.ID, c.tries, wait)
		m.h.After(wait, func() {
			if m.st.Credits[c.ID] == c && !c.busy {
				m.enqueueCredit(c)
			}
		})
	}
}

// —— Owed messages ——

// owe keeps a message for a player until they ack it, and sends it now when they are online.
func (m *feats) owe(player int64, id string, msg map[string]any) {
	for _, o := range m.st.Owed[player] {
		if o.ID == id {
			return
		}
	}
	b, _ := json.Marshal(msg)
	m.st.Owed[player] = append(m.st.Owed[player], featOwed{ID: id, Msg: b})
	if cl := m.h.ClientLocked(player); cl != nil {
		m.pace.now(cl, owedItem{ID: id, Msg: b})
	}
}

// owedItems is everything owed to a player, oldest first (owed_pace.go reads it at each top-up).
func (m *feats) owedItems(player int64) []owedItem {
	list := m.st.Owed[player]
	out := make([]owedItem, len(list))
	for i, o := range list {
		out[i] = owedItem{ID: o.ID, Msg: o.Msg}
	}
	return out
}

func (m *feats) ack(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil || !projIDOK(msg.ID) {
		return
	}
	list := m.st.Owed[cl.ID()]
	for i, o := range list {
		if o.ID == msg.ID {
			list = append(list[:i:i], list[i+1:]...)
			if len(list) == 0 {
				delete(m.st.Owed, cl.ID())
			} else {
				m.st.Owed[cl.ID()] = list
			}
			m.saveDebounced()
			break
		}
	}
	m.pace.acked(cl, msg.ID) // the next of what is owed takes the freed slot
}

// —— What players see ——

func (m *feats) toAll(msg any) {
	b, _ := json.Marshal(msg)
	for _, cl := range m.h.clients {
		m.h.pushLocked(cl, b)
	}
}

func (m *feats) stateJSON(r *featRun, reader int64) map[string]any {
	g := m.goalsOf(r)
	basis := r.Basis
	if r.Goal <= 0 {
		basis = -1
	}
	sorted := ranked(r)
	mine, place := int64(0), 0
	for i, e := range sorted {
		if e.ID == reader {
			mine, place = e.N, i+1
		}
	}
	var last any
	if m.st.Last != nil {
		l := *m.st.Last
		l.All = nil // the whole list goes only to who asks (feat_board), never with every feat_state
		last = &l
	}
	state := map[string]any{"t": "feat_state", "now": m.ms(), "run": r.Run, "feat": r.Feat, "start": r.Start, "end": r.End, "total": r.Total,
		"goal": g.Goal, "bonus": g.Bonus, "super": g.Super, "basis": basis, "tier": r.Tier, "count": len(sorted), "mine": mine, "place": place, "top": topRows(sorted), "last": last}
	if ev := m.nightEvent(); ev != nil {
		state["event"] = ev
	}
	if r.Chain { // W149: where the reader's street is in its chain (feats_chain.go)
		street := ""
		if cl := m.h.ClientLocked(reader); cl != nil {
			street = cl.Street()
		}
		state["chain"] = r.chainState(street, reader)
	}
	return state
}

func (m *feats) sync(cl *Client, _ json.RawMessage) {
	before := m.st.Run
	r := m.current()
	if r == before { // a new run was just told to everyone
		m.h.SendLocked(cl, m.stateJSON(r, cl.ID()))
	}
	m.pace.start(cl, nil) // the oldest owedBatch; the rest as they are acked (owed_pace.go)
}

// connected: rewards that got no answer (or came before a restart) are asked again now this player is here.
// connected also counts the player as active today (G656).
func (m *feats) connected(cl *Client) {
	m.noteActive(cl.ID())
	// G786: a donation carried over while away counts on at the pace now.
	if r := m.st.Run; r != nil && r.Carry[cl.ID()] > 0 {
		m.carrySoon(r)
	}
	if m.ledger == nil {
		return
	}
	for _, c := range m.st.Credits {
		if c.Player == cl.ID() && !c.busy {
			m.enqueueCredit(c)
		}
	}
}

// devMsg (GRODDLE_FEATS_DEV=1) brings the end near, or opens another Feat now, for QA.
func (m *feats) devMsg(cl *Client, frame json.RawMessage) {
	if !m.dev {
		return
	}
	var msg struct {
		EndIn float64 `json:"end_in"`
		Feat  string  `json:"feat"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	r := m.current()
	if want := int64(slices.Index(m.t.Order, msg.Feat)); want >= 0 && msg.Feat != r.Feat {
		k := int64(len(m.t.Order))
		m.st.FeatShift = ((want-r.Run)%k + k) % k
		r = m.current()
		r.Start = m.ms() // QA: the new Feat starts now (quick_on_your_feat's 30 minutes)
		m.save()
	}
	if e := int64(msg.EndIn * 1000); e > 0 && e < m.t.RunMs {
		at := m.ms() + e
		m.st.Shift += r.End - at
		r.End = at
		m.save()
		m.arm(r)
	}
	log.Printf("feat dev: %s run %d now ends %s", r.Feat, r.Run, time.UnixMilli(r.End).UTC().Format(time.RFC3339))
	for _, o := range m.h.clients {
		m.h.SendLocked(o, m.stateJSON(r, o.ID()))
	}
}
