package main

// Street projects (G346): everyone on a street builds the same project, the
// Job Board's build-a-street and upgrade-this-street jobs, as in the
// original. The rules are GameServerJS quests/quest.js (requirements in
// buckets and groups, contributions in base cost, the winners),
// players/inc_jobs.js (each contributor's share of the rewards),
// items/include/jobs.js (work at one unit per 1,500 ms) and
// locations/inc_jobs.js (phases in order, the delay before the next one, the
// 30-minute rest after a street is built, the road it opens). The amounts are
// the remake's (js/street-jobs.js soloNeed: the source's over 50), from
// data/projects.json (the game's tools/build-realtime-projects.mjs).
//
// Client to server:
//
//	{"t":"project_give","job":"62","req":"r133","n":10,"option":"13"}   items for an item requirement
//	{"t":"project_give","job":"62","req":"r136","currants":400}         currants for a currants requirement
//	{"t":"project_work","job":"62","req":"r138","option":"13"}          one unit of work, done now
//	{"t":"project_ack","id":"…"}                                         you applied a project_given / project_reward and saved
//	{"t":"project_sync"}                                                 after a join (and on connect): the world, the featured project, this street, the first of what you are owed
//	{"t":"project_sync","mine":true}                                     the same, and every project you have put anything into (project_mine)
//	{"t":"project_bell","job":"62","on":true}                            tell me when it opens (project_bells.go)
//	{"t":"project_work_start",…} and {"t":"project_work_stop"}           a run of work began or ended: the street's tool bubbles (projects_crew.go)
//
// Server to client:
//
//	{"t":"project_world","now":ms,"built":{"62":{"at":ms,"option":""}},"rest":{"GLI…":ms}}   answering a sync: every finished project
//	     a finished street upgrade's entry adds "top":[{"name","cost"}], its last phase's top 3 (upgradeLeaders)
//	{"t":"project_built","now":ms,"job":"62","at":ms,"option":"","rest":{…}}                   a project finished (everyone); an upgrade's adds "top" too
//	{"t":"project_street","street":"GLI…","now":ms,"jobs":{"62":Row}}                          answering a sync: the street's projects
//	{"t":"project_mine","now":ms,"jobs":{"62":Row}}                                            answering a sync with mine: your projects, anywhere
//	{"t":"project_state","job":"62","now":ms,"row":Row}                                        a change (everyone on the board's street; a seasonal project's to everyone, and on every sync)
//	{"t":"project_given","id":"…","job":"62","req":"r133","cls":"…","phase":0,"items":{"ginger":10},"currants":0,"cost":40}
//	{"t":"project_worked","job":"62","req":"r138","cost":15,"left":5}                         your unit counted
//	{"t":"project_reward","id":"…","job":"62","phase":0,"cls":"…","final":true,"share":0.5912,
//	     "participation":59.12,"rewards":{…},"performance":{…},"winner":true,"top5":true,"phases":1,"option":"","readyAt":ms,
//	     "finisher":true,"shares":{"<phase class>":59.12},"overall":31.4}                         shares and overall on the last phase only;
//	     a contributor of an earlier phase only gets one too at the end, paying nothing ("complete":true)
//	{"t":"error","code":"project","message":"…"}
//
// Row is {"phase","got":{rid:n},"held":{rid:n},"mine":{class:cost},"started","ready","done",
// "option","votes":{option:cost},"top":[{"id","name","cost"}],"me":{"position","cost"},"count"}, and for a hall
// upgrade (kind "hallup") "begun":bool, "begunBy":"Ada", "begunAt":ms (group_hall_upgrades.go): mine is the
// reader's own contribution per phase class, top (the ten biggest), me (the reader's place) and count the
// current phase's (the last one once done).
//
// The Projects panel (ticket 81, Austin 2026-11-04): Glitch kept the projects each player joined
// (players/inc_jobs.js 1-16 jobs.todo and jobs.done, jobs_accept 111-121) and showed no list of
// them; the game's panel lists them, and asks for them with "mine" on a sync. The answer holds
// only projects the asker put something into, and each row is the one the board's street sees
// with the asker's own share. The flag rides on project_sync so a server without it simply
// answers the sync, and a client that never sends it is answered as before.
//
// Trust. The server owns each project (phases, the requirement totals, who put
// in how much, the delay and the rest) and never takes an amount from a
// client: an item or currant contribution counts only once the site's ledger
// (ledger.go, groddle-afternoon-site src/Ledger.php project) has confirmed the
// player held it and taken it out; while the site is asked, the amount is held
// against the requirement so two players never overfill it, and the ask is
// repeated with the same id until the site answers (it records each id once).
// A work unit is the client's word that it holds a working tool from the
// requirement's list and the skill, and had the energy: the server cannot see
// packs or skills (the same client-trusted line the economy doc draws for
// tools and skills). What it does check: the player stands on the board's
// street, the requirement is open, and the pace, one unit per 1,500 ms per
// player (items/include/jobs.js startJobWork unit_duration), so a forged client
// works no faster than an honest one.
//
// Rewards (players/inc_jobs.js jobs_familiar_turnin_do 228-258: my_contribution
// / job.getTotalBasecost(); quest.js getRewards 2033-2046, Math.round): each
// contributor's phase rewards are the class rewards times their share of the
// phase's total base cost, over the remake's 50 (as solo). The winners
// (quest.js getWinners 1617-1633: the top performance_percent of contributors,
// rounded up, else the top performance_cutoff) also get the performance
// rewards and a roll of each drop table; the top five get a job_phase_winner
// count (1715-1719). Currants and items go into the site's ledger through a
// signed call, once per phase per player (the call's id names the job, its
// run, the phase and the player); iMG, mood, energy, favor and badges are the
// client's to apply from the project_reward, which is sent until acked.
// Finishing a street project opens its road for everyone (project_built) and
// rests the streets that offered it for 30 minutes (locations/inc_jobs.js
// jobs_get_available); an upgrade takes the option with the most base cost
// voted for it in its last phase (quest.js addPlayerContribution 1415-1418,
// getWinningOption 2013-2031: the first of a tie).
//
// Persistence: a project outlives sessions, so the whole state (rows, gives
// waiting for the ledger, credits not yet made, messages not yet acked) is
// written to -projects-file after every change (a temp file, fsync, rename):
// a restart neither loses nor doubles a contribution or a reward.
//
// Departures: Hire a hand is solo only; an exempt or grandfathered road is the
// player's own (the save's).
//
// Restorations (kind "restore", lane HOMES3): a worn-out cultivation's
// project on a home street or in a back yard is shared by everyone the owner
// lets stand there (players/inc_jobs.js 420-470, quest.js type 5);
// home_projects.go makes each one from the site's signed word on the owner's
// save and has its rules.
//
// Group halls (G331, kind "hall"): a group claims one before anyone may put
// anything in, the claimed phase has a clock, and the hall is the group's at
// the end; group_halls.go has their rules, messages and the site's part.

import (
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

//go:embed data/projects.json
var projectsJSON []byte

const (
	ledgerRouteProject = "/groddle/v1/ledger/project"
	projectWorkSlack   = 250 * time.Millisecond // a unit may arrive this early, and a late one keeps this much of its lateness (work's pace rule)
	projectGiveEvery   = 250 * time.Millisecond
	projectTopFive     = 5  // quest.js getTopFive
	projectBoardSize   = 10 // items/include/jobs.js getJobLeaderboard 538: the top ten
	projectLeadSize    = 3  // locations/location.js getLoadingInfo 3209: the loading card's top 3 of an upgrade
	projectMaxN        = 1_000_000
	projectMaxID       = 40
	projectCapFraction             = 0.25           // Call #4: max 25% per player per requirement in each phase
	projectTowerCapFraction        = 0.15           // Tower restorations & tower cleanups: max 15% per player per requirement (7+ players per phase)
	projectStreetUpkeepCapFraction = 0.08           // Street cleanups: max 8% per player per requirement (13+ players per phase)
	projectCapMinNeed              = 4              // requirements smaller than 4 stay uncapped
	projectCapWindow               = 12 * time.Hour // cap lifts automatically 12 hours after a phase opens
)

// Words players read: js/street-jobs.js (the solo board's), main.js where marked, or ours.
const (
	projectTextNoJob      = "There is no such project here."                                   // ours
	projectTextNotHere    = "You need to be at the project board to do that."                  // ours
	projectTextDone       = "This project is finished."                                        // street-jobs.js canContribute
	projectTextDelayed    = "The next phase is not ready yet."                                 // street-jobs.js canContribute
	projectTextCooldown   = "This street just finished a project. The next one opens soon."    // street-jobs.js canContribute
	projectTextNoNeed     = "Nothing here needs that right now."                               // street-jobs.js contributeItems
	projectTextNoCurrants = "No currants are needed right now."                                // street-jobs.js contributeCurrants
	projectTextNoWork     = "There is no such work."                                           // street-jobs.js workCheck
	projectTextWorkDone   = "There's no more work left to do."                                 // street-jobs.js workCheck
	projectTextEarlier    = "Finish the earlier steps first."                                  // street-jobs.js workCheck
	projectTextNoItem     = "That item doesn't exist."                                         // main.js:6157 doJobContributeItem
	projectTextNotTaken   = "Didn't accept anything."                                          // main.js:6179 doJobContributeCurrants
	projectTextCounting   = "Your last contribution is still being counted."                   // ours
	projectTextPace       = "Work takes a moment a unit."                                      // ours
	projectTextNoLedger   = "Street projects are not set up on this server."                   // ours
	projectTextNotSaved   = "The project could not take that just now. Try again in a moment." // ours
)

var projectsFileFlag = flag.String("projects-file", "", "file that keeps street projects, the contributions waiting for the ledger and the rewards not yet applied (default: realtime-projects.json beside -secret-file; off: memory only)")

// projectsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var projectsFileForTest string

func init() { modules = append(modules, newProjects) }

// —— The table (data/projects.json) ——

type projReq struct {
	ID   string `json:"id"`
	B    string `json:"b"`
	G    int    `json:"g"`
	Type string `json:"type"`
	C    string `json:"c,omitempty"`
	Need int64  `json:"need"`
	Cost int64  `json:"cost"`
	// G1375: a seasonal project's amount kept at every size (the Glitchmas Tree's Bulbs; glitchmas_tree.go).
	Fixed bool `json:"fixed,omitempty"`
}

type projFavor struct {
	Giant  string  `json:"giant"`
	Points float64 `json:"points"`
}

type projRewards struct {
	XP       float64     `json:"xp"`
	Currants float64     `json:"currants"`
	Mood     float64     `json:"mood"`
	Energy   float64     `json:"energy"`
	Favor    []projFavor `json:"favor"`
}

type projPerf struct {
	XP     float64  `json:"xp"`
	Mood   float64  `json:"mood"`
	Energy float64  `json:"energy"`
	Drops  []string `json:"drops"`
}

type projClass struct {
	Reqs    []projReq   `json:"reqs"`
	Rewards projRewards `json:"rewards"`
	Perf    projPerf    `json:"perf"`
	Pct     int         `json:"pct"`
	Cut     int         `json:"cut"`
	MinPct  int         `json:"minPct,omitempty"`
}

type projPhaseDef struct {
	C     string `json:"c"`
	Delay int64  `json:"delay"`
}

type projJob struct {
	Kind       string         `json:"kind"`
	Street     string         `json:"street"`
	Offer      []string       `json:"offer"`
	Phases     []projPhaseDef `json:"phases"`
	Connecting []string       `json:"connecting"`
	Options    []string       `json:"options"`
	Divisor    int            `json:"divisor"`
	Claim      int64          `json:"claim,omitempty"`   // a group hall's claim currants (group_halls.go)
	Minutes    int64          `json:"minutes,omitempty"` // and the minutes its claimed phase has
	Owner      int64          `json:"owner,omitempty"`   // a restoration's home owner (home_projects.go)
	Proto      string         `json:"proto,omitempty"`   // and its worn-out cultivation
	Yard       string         `json:"yard,omitempty"`    // street | back
	Mult       float64        `json:"mult,omitempty"`    // the rewards' lifespan multiplier (quest.js:1762-1767)
	Built      bool           `json:"built,omitempty"`   // every world starts with it built (the game's tools/street-jobs-built-from-start.json)
	Label      string         `json:"label,omitempty"`   // the street's public name (the featured project's notices, projects_featured.go)
	Hub        string         `json:"hub,omitempty"`     // and its region
	Exempt     bool           `json:"exempt,omitempty"`  // every player counts it built (js/street-jobs.js isJobBuilt: a subway street, a road from the start)
	Hall       string         `json:"hall,omitempty"`    // a hall upgrade's hall job (kind "hallup", group_hall_upgrades.go)
	After      string         `json:"after,omitempty"`   // and the upgrade it needs built first
	Side       bool           `json:"side,omitempty"`    // a hall upgrade built beside the hall, not on it (the Library, group_hall_library.go): no level
	Scale      float64        `json:"scale,omitempty"`   // a seasonal project's size, set once at its spawn (glitchmas_tree.go)
	Tower      string         `json:"tower,omitempty"`   // an apartment tower's restoration: dormant until an admin starts it (apt_towers.go)
	Upkeep     string         `json:"upkeep,omitempty"`  // a cleanup's kind, tower | street: idle until upkeep.go runs it
	Of         string         `json:"of,omitempty"`      // and a tower cleanup's tower
}

type projDropRow struct {
	ClassID  string `json:"class_id"`
	Count    int64  `json:"count"`
	Currants int64  `json:"currants"`
}

// projDrop is one drop-table line: [cumulative %, rows].
type projDrop struct {
	Chance int
	Rows   []projDropRow
}

func (d *projDrop) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) != 2 {
		return errors.New("a drop line is [chance, rows]")
	}
	if err := json.Unmarshal(raw[0], &d.Chance); err != nil {
		return err
	}
	return json.Unmarshal(raw[1], &d.Rows)
}

type projTable struct {
	Divisor    int                   `json:"divisor"`
	WorkUnitMs int64                 `json:"workUnitMs"`
	CooldownMs int64                 `json:"cooldownMs"`
	Jobs       map[string]projJob    `json:"jobs"`
	Classes    map[string]projClass  `json:"classes"`
	Drops      map[string][]projDrop `json:"drops"`
	// Restorations: proto class -> its project's phases, classes at divisor 1 (home_projects.go).
	Restorations map[string]projRestoration `json:"restorations"`
	// G1375: the seasonal projects' templates (kind "season"; glitchmas_tree.go makes each year's).
	Seasons map[string]projJob `json:"seasons,omitempty"`
	// Street tsid -> public name, for the featured project's notices (projects_featured.go).
	Names map[string]string `json:"names"`
	// The open-road rule's world (openroads.go, the game's js/open-roads.js): the starter street,
	// every signpost and door road (locked doors left out) and the free ways (teleporters).
	Start string              `json:"start,omitempty"`
	Roads map[string][]string `json:"roads,omitempty"`
	Free  map[string][]string `json:"free,omitempty"`
}

func (t *projTable) class(job projJob, phase int) (projClass, bool) {
	if phase < 0 || phase >= len(job.Phases) {
		return projClass{}, false
	}
	c, ok := t.Classes[job.Phases[phase].C+"/"+strconv.Itoa(job.Divisor)]
	if ok && job.Kind == "season" && job.Scale > 0 && job.Scale != 1 {
		c = c.scaled(job.Scale) // glitchmas_tree.go
	}
	return c, ok
}

// —— State ——

type projContrib struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Cost int64  `json:"cost"`
}

// projPhaseRec is who put in how much in one phase, in the order they first did (ties keep it).
type projPhaseRec struct {
	Mine  []projContrib    `json:"mine,omitempty"`
	Votes map[string]int64 `json:"votes,omitempty"`
}

type projRow struct {
	Phase   int              `json:"phase"`
	Got     map[string]int64 `json:"got,omitempty"`
	Per     []projPhaseRec   `json:"per"`
	Started     int64                      `json:"started,omitempty"`     // ms
	PhaseOpened int64                      `json:"phaseOpened,omitempty"` // ms: when the current phase opened (Call #4 cap clock)
	Ready       int64                      `json:"ready,omitempty"`       // ms: the current phase opens
	Done        int64                      `json:"done,omitempty"`        // ms
	Option      string                     `json:"option,omitempty"`
	Hall        *projHall                  `json:"hall,omitempty"` // a group hall's claim (group_halls.go)
	// A Tower floor's (kind "tower"): what each player put in, by class ("$" currants), so a cancel
	// gives it back to whoever gave it (home_projects.go towerCancel; Austin 2026-12-05).
	Gave map[int64]map[string]int64 `json:"gave,omitempty"`
	// A Tower floor made since gives are recorded from its start: a cancel gives back Gave alone.
	Recorded bool `json:"recorded,omitempty"`
	// G1375 slice 3: a seasonal tree's helpers' own ornaments, in the order they first helped (glitchmas_tree.go treeHang).
	Hung []treeOrnament `json:"hung,omitempty"`
	// A hall upgrade's start (kind "hallup", group_hall_upgrades.go): the founder or an officer
	// started it (stage 1, Austin 2026-12-07); nil until then.
	UpStart *hallUpStart `json:"upStart,omitempty"`
	// Call #4: units each player put into each requirement of the current phase (reqID -> playerID -> units).
	// Reset when the phase advances; persisted so restarts keep each player's share cap.
	ByReq map[string]map[int64]int64 `json:"byReq,omitempty"`
	held  map[string]int64           // asked of the ledger, not answered (from gives)
}

// projGive is an item or currant contribution the site has been asked to take out of a ledger.
type projGive struct {
	ID       string `json:"id"`
	Job      string `json:"job"`
	Phase    int    `json:"phase"`
	Req      string `json:"req"`
	Player   int64  `json:"player"`
	Name     string `json:"name"`
	Item     string `json:"item,omitempty"`
	N        int64  `json:"n"`
	Currants bool   `json:"currants,omitempty"`
	Cost     int64  `json:"cost"`
	Option   string `json:"option,omitempty"`
	Claim    string `json:"claim,omitempty"` // a group hall's claim it was given under: it counts only while that claim stands
	Run      int64  `json:"run,omitempty"`   // upkeep.go: the cleanup run's Since it was given under
	busy     bool
	tries    int
}

// goodsKey is the class a give put in, "$" for currants (projRow.Gave).
func (g *projGive) goodsKey() string {
	if g.Currants {
		return "$"
	}
	return g.Item
}

// noteGave records n of a class (or "$") put in by a player (projRow.Gave).
func (r *projRow) noteGave(player int64, key string, n int64) {
	if n <= 0 || key == "" {
		return
	}
	if r.Gave == nil {
		r.Gave = map[int64]map[string]int64{}
	}
	if r.Gave[player] == nil {
		r.Gave[player] = map[string]int64{}
	}
	r.Gave[player][key] += n
}

// noteReq records n units a player put into reqID during the current phase (projRow.ByReq).
func (r *projRow) noteReq(reqID string, player, n int64) {
	if n <= 0 || reqID == "" || player == 0 {
		return
	}
	if r.ByReq == nil {
		r.ByReq = map[string]map[int64]int64{}
	}
	if r.ByReq[reqID] == nil {
		r.ByReq[reqID] = map[int64]int64{}
	}
	r.ByReq[reqID][player] += n
}

func (g *projGive) goods() tradeGoods {
	if g.Currants {
		return tradeGoods{Items: []tradeItem{}, Currants: g.N}
	}
	return tradeGoods{Items: []tradeItem{{C: g.Item, N: int(g.N)}}}
}

// projCredit is a phase reward's currants and items, to go into a ledger.
type projCredit struct {
	ID     string          `json:"id"`
	Player int64           `json:"player"`
	Goods  tradeGoods      `json:"goods"`
	Msg    json.RawMessage `json:"msg,omitempty"`
	busy   bool
	tries  int
}

type projOwed struct {
	ID  string          `json:"id"`
	Msg json.RawMessage `json:"msg"`
}

type projState struct {
	Jobs    map[string]*projRow    `json:"jobs"`
	Rest    map[string]int64       `json:"rest"` // street -> ms its last project finished
	Gives   map[string]*projGive   `json:"gives"`
	Credits map[string]*projCredit `json:"credits"`
	Owed    map[int64][]projOwed   `json:"owed"`
	Halls   map[string]*hallAsk    `json:"halls,omitempty"` // group hall calls waiting for the site (group_halls.go)
	Homes   map[string]*projJob    `json:"homes,omitempty"` // restorations on home streets, made from the site's word (home_projects.go)
	// G1375: this season's seasonal projects (the Glitchmas Tree), made at the season's opening, and
	// the Global lines already said for them ("<job>/<moment>").
	Seasons    map[string]*projJob `json:"seasons,omitempty"`
	SeasonTold map[string]bool     `json:"seasonTold,omitempty"`
	// Lane upkeep: the cleanups' schedule (upkeep.go).
	Upkeep *upkeepState `json:"upkeep,omitempty"`
	// #883: finished restorations and Tower floors waiting for the site to write them to the owner's home (home_restored_site.go).
	HomeWrites map[string]*homeWrite `json:"homeWrites,omitempty"`
	// Tower floors their owner cancelled, kept until the owner's game acks the cancel (home_projects.go towerCancel): job -> the owed id.
	TowerCancels map[string]string `json:"towerCancels,omitempty"`
	Seq          int64             `json:"seq"`
	// G656: the one featured street project, kept until it is built (projects_featured.go).
	Featured *projFeatured `json:"featured,omitempty"`
	// Tower floors started before gives were recorded from the start whose one refund the old way
	// (the owner's start included) has happened: job -> when (Austin 2026-12-07, "legacy = once").
	TowerLegacy map[string]int64 `json:"towerLegacy,omitempty"`
	// Lane apttower: the apartment towers whose restoration an administrator started: tower -> when (apt_towers.go).
	Towers map[string]int64 `json:"towers,omitempty"`
	// I469: who asked to be told when a project opens (project_bells.go).
	Bells map[int64]*projBells `json:"bells,omitempty"`
}

func newProjState() *projState {
	return &projState{Jobs: map[string]*projRow{}, Rest: map[string]int64{}, Gives: map[string]*projGive{}, Credits: map[string]*projCredit{}, Owed: map[int64][]projOwed{}, Halls: map[string]*hallAsk{}, Homes: map[string]*projJob{}, HomeWrites: map[string]*homeWrite{}, TowerCancels: map[string]string{}, TowerLegacy: map[string]int64{}}
}

// projectLedger is the site's ledger for projects: take gave out, put got in, once per id.
type projectLedger interface {
	project(id string, user int64, gave, got tradeGoods) ledgerAnswer
}

func (l *httpLedger) project(id string, user int64, gave, got tradeGoods) ledgerAnswer {
	return l.call(ledgerRouteProject, map[string]any{"id": id, "user": user, "gave": goodsJSON(gave), "got": goodsJSON(got)})
}

type projects struct {
	h       *Hub
	t       projTable
	offer   map[string][]string // street -> job ids its board offers
	upJobs  map[string][]string // street -> its street-upgrade job ids (upgradeOn)
	st      *projState
	path    string // "" memory only
	boot    string
	ledger  projectLedger // nil: no ledger (see trusted)
	halls   hallSite      // the site's group halls (group_halls.go); nil with the ledger
	trusted bool          // -trade-ledger off: item and currant gives count as sent (development only)
	spawn   func(func())
	rng     func() float64
	workAt  map[int64]time.Time
	giveAt  map[int64]time.Time
	secret  []byte // the site's signing secret, for restorations' tokens (home_projects.go)
	// Who is working now, for the tool bubbles the street sees (projects_crew.go).
	crew     map[int64]*projWorker
	crewRate map[int64]*bucket
	// The featured project's live side: its notice waiting for Global, its throttled progress (projects_featured.go).
	feat featuredLive
	// What is owed goes owedBatch at a time, the next as acks come (owed_pace.go).
	pace *owedPacer
	// The Glitchmas Tree's season timers (glitchmas_tree.go).
	treeStarting, treeEnding func() bool
	// The cleanups' next morning (upkeep.go).
	upkeepTimer func() bool
	// I469: the timer for the next bell (when it is set for, ms), and each player's switch rate (project_bells.go).
	bellAt   int64
	bellOff  func() bool
	bellRate map[int64]*bucket
	// Call #4: per-player contribution cap per requirement in each phase on community street projects.
	// Production default: 0.25 (25%) for community projects, 0.15 (15%) for tower restorations/cleanups,
	// and 0.08 (8%) for daily street cleanups, for 12 hours after the phase opens. Setting capFrac <= 0 disables all.
	capFrac             float64
	towerCapFrac        float64
	streetUpkeepCapFrac float64
	capWindow           time.Duration
	saveAt       bool
	saveStop     func() bool
}

func newProjects(h *Hub) Module {
	var t projTable
	if err := json.Unmarshal(projectsJSON, &t); err != nil || len(t.Jobs) == 0 {
		panic(fmt.Sprintf("realtime: data/projects.json: %v", err))
	}
	path := projectsFileForTest
	if !testing.Testing() && projectsFileForTest == "" {
		path = *projectsFileFlag
		if path == "" {
			if f := flag.Lookup("secret-file"); f != nil && f.Value.String() != "" {
				path = filepath.Join(filepath.Dir(expandHome(f.Value.String())), "realtime-projects.json")
			}
		}
	}
	if path == "off" {
		path = ""
	}
	m := newProjectsWith(h, t, path)
	if !testing.Testing() {
		site, missing := newLedgerFromFlags()
		if hl, ok := site.(*httpLedger); ok && hl != nil {
			m.ledger = hl
			m.halls = hl
		}
		m.trusted = site == nil && !missing
		if f := flag.Lookup("secret-file"); f != nil {
			m.secret, _ = readSecret(expandHome(f.Value.String()))
		}
	}
	return m
}

func newProjectsWith(h *Hub, t projTable, path string) *projects {
	if t.Divisor <= 0 {
		t.Divisor = 50
	}
	if t.WorkUnitMs <= 0 {
		t.WorkUnitMs = 1500
	}
	if t.CooldownMs <= 0 {
		t.CooldownMs = 30 * 60 * 1000
	}
	m := &projects{h: h, t: t, offer: map[string][]string{}, upJobs: map[string][]string{}, st: newProjState(), path: path,
		boot: strconv.FormatInt(h.Now().UnixMilli(), 36), spawn: func(fn func()) { go fn() }, rng: rand.Float64,
		workAt: map[int64]time.Time{}, giveAt: map[int64]time.Time{}, secret: homesSecretForTest,
		capFrac: projectCapFraction, towerCapFrac: projectTowerCapFraction, streetUpkeepCapFrac: projectStreetUpkeepCapFraction, capWindow: projectCapWindow}
	m.pace = newOwedPacer(h, m.owedItems)
	ids := make([]string, 0, len(t.Jobs))
	for id := range t.Jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		for _, s := range t.Jobs[id].Offer {
			m.offer[s] = append(m.offer[s], id)
		}
		if job := t.Jobs[id]; (job.Kind == "upgrade" || job.Kind == "hallup") && job.Street != "" {
			m.upJobs[gStreet(job.Street)] = append(m.upJobs[gStreet(job.Street)], id)
		}
	}
	if path != "" {
		if err := m.load(); err != nil {
			log.Printf("projects %s: %v (street projects are kept in memory only)", path, err)
			m.path = ""
		} else {
			log.Printf("projects %s: %d projects, %d contributions waiting for the ledger, %d rewards to credit", path, len(m.st.Jobs), len(m.st.Gives), len(m.st.Credits))
		}
	}
	if opened := m.buildFromStart(); len(opened) > 0 {
		log.Printf("projects: built from the start %v", opened)
		m.save()
	}
	if closed := m.closeExempt(); len(closed) > 0 {
		log.Printf("projects: exempt closed %v", closed)
		m.save()
	}
	m.ensureFeatured() // projects_featured.go: one featured project, picked now when none stands
	m.featuredReopen() // and one waiting between phases is featured again once open (its timer)
	m.bellsCheck()     // project_bells.go: what opened while the server was down, and the next timer
	return m
}

// buildFromStart marks done every street project the table says each world starts with built
// (projJob.Built: Austin's chosen roads, the game's tools/street-jobs-built-from-start.json), on a
// new world and on one saved before the list had it. It runs on every start and changes nothing the
// second time. A row already under way keeps what it was given and pays nothing out: Glitch's admins
// opened a street by unlocking it and left its job alone (locations/inc_admin.js
// admin_jobs_set_unlocked 431-439). Returns the jobs it marked.
func (m *projects) buildFromStart() []string {
	ids := make([]string, 0)
	for id, job := range m.t.Jobs {
		if job.Built && job.Kind == "street" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	opened := []string{}
	now := m.ms()
	for _, id := range ids {
		r := m.row(id)
		if r.Done > 0 {
			continue
		}
		r.Done = now
		opened = append(opened, id)
	}
	return opened
}

// closeExempt marks done every street project every player counts as built (projJob.Exempt: a
// subway street, a road from the starting street) that was started before it was exempt (#962:
// the subway streets since 2026-11-02 left Somewhat Sump and Tallish Crest open for good, their
// boards hidden by the game). Like buildFromStart it keeps the row, pays nothing out, starts no
// street rest and features nothing (what was given went back to the players by mail); a row
// never started stays absent. Runs on every start and changes nothing the second time. Returns
// the jobs it closed.
func (m *projects) closeExempt() []string {
	ids := make([]string, 0)
	for id, job := range m.t.Jobs {
		if r := m.st.Jobs[id]; job.Exempt && job.Kind == "street" && r != nil && r.Done <= 0 {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	now := m.ms()
	for _, id := range ids {
		m.row(id).Done = now
	}
	return ids
}

func (m *projects) Register(r *Registry) {
	r.Handle("project_give", m.give)
	r.Handle("project_work", m.work)
	r.Handle("project_ack", m.ack)
	r.Handle("project_sync", m.sync)
	r.Handle("project_claim", m.claim)
	r.Handle("project_home", m.homeJob)
	r.Handle("project_home_drop", m.homeDrop)
	// objects_upgrades.go: a street's built upgrade picks its layout.
	r.Provide("projects.upgrade", m.upgradeOn)
	// portals.go (I273): a door poured on a street still being built stays out of the chain.
	r.Provide("projects.locked", func(street string) bool { return m.closedStreets()[gStreet(street)] })
	// group_hall_streets.go (G1312): a finished hall's street lets in its group's members only.
	r.GateJoin(m.hallGate)
	r.Provide("projects.hallRecheck", m.hallRecheck)
	m.registerCrew(r)     // projects_crew.go: project_work_start, project_work_stop
	m.registerFeatured(r) // projects_featured.go: the featured project on connect, project_featured_dev
	m.registerTree(r)     // glitchmas_tree.go: the Glitchmas Tree's season (G1375)
	m.registerUpkeep(r)   // upkeep.go: a cleanup each morning (lane upkeep)
	m.registerBells(r)    // project_bells.go: project_bell, "Tell me when it opens" (I469)
	r.OnConnect(m.connected)
	r.OnConnect(m.hallsConnected)
	m.armHalls() // after the ledger is set: a claim that ran out while the server was down is told to the site
	r.OnDisconnect(func(cl *Client) {
		delete(m.workAt, cl.ID())
		delete(m.giveAt, cl.ID())
		m.pace.drop(cl)
	})
	r.OnShutdown(m.flushSave)
}

// —— Persistence ——

func (m *projects) load() error {
	flushStateWrites(m.path) // statewrite.go: a write still on its way lands first
	b, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	st := newProjState()
	if err := json.Unmarshal(b, st); err != nil {
		return err
	}
	if st.Homes == nil {
		st.Homes = map[string]*projJob{}
	}
	for id, j := range st.Homes {
		if j == nil || !m.homeJobOK(id, *j) {
			delete(st.Homes, id)
		}
	}
	for id, row := range st.Jobs {
		_, home := st.Homes[id]
		// A seasonal project's row (the Glitchmas Tree) is kept with its job in st.Seasons, not the table:
		// dropping it here lost every gift, helper and ornament at each restart in the season.
		season := st.Seasons[id] != nil
		if _, ok := m.t.Jobs[id]; (!ok && !home && !season) || row == nil {
			delete(st.Jobs, id)
			continue
		}
		if row.Got == nil {
			row.Got = map[string]int64{}
		}
		row.held = map[string]int64{}
	}
	for id, g := range st.Gives {
		if g == nil || !projIDOK(id) {
			delete(st.Gives, id)
			continue
		}
		if g.Run != 0 && (st.Upkeep == nil || st.Upkeep.Since != g.Run) {
			continue // a cleanup's give from an earlier run (even if restarted at Phase 0 before a crash): kept so staleUpkeep refunds it via giveBackShut
		}
		row := st.Jobs[g.Job]
		if row == nil && (g.Claim != "" || g.Run != 0) {
			continue // a hall's give whose claim ran out, or a cleanup's whose run changed: asked again, and returned once taken
		}
		if row == nil || row.Phase != g.Phase {
			delete(st.Gives, id)
			continue
		}
		row.held[g.Req] += g.N
	}
	if st.Rest == nil {
		st.Rest = map[string]int64{}
	}
	if st.Credits == nil {
		st.Credits = map[string]*projCredit{}
	}
	if st.Owed == nil {
		st.Owed = map[int64][]projOwed{}
	}
	if st.Gives == nil {
		st.Gives = map[string]*projGive{}
	}
	if st.Halls == nil {
		st.Halls = map[string]*hallAsk{}
	}
	if st.HomeWrites == nil {
		st.HomeWrites = map[string]*homeWrite{}
	}
	if st.TowerLegacy == nil {
		st.TowerLegacy = map[string]int64{}
	}
	if st.TowerCancels == nil {
		st.TowerCancels = map[string]string{}
	}
	for id, a := range st.Halls {
		if a == nil || !projIDOK(a.ID) {
			delete(st.Halls, id)
		}
	}
	m.st = st
	return nil
}

// saveSoon coalesces high-churn whole-state marshals/writes in production (work units, acks).
func (m *projects) saveSoon() {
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

func (m *projects) flushSave() {
	if m.saveStop != nil {
		m.saveStop()
		m.saveStop = nil
	}
	if m.saveAt {
		m.saveAt = false
		m.save()
	}
}

func cloneTradeGoods(g tradeGoods) tradeGoods {
	out := tradeGoods{Currants: g.Currants}
	if g.Items != nil {
		out.Items = make([]tradeItem, len(g.Items))
		for i, it := range g.Items {
			cp := tradeItem{C: it.C, N: it.N, T: slices.Clone(it.T)}
			if it.R != nil {
				r := *it.R
				cp.R = &r
			}
			out.Items[i] = cp
		}
	}
	return out
}

func cloneProjJob(j *projJob) *projJob {
	if j == nil {
		return nil
	}
	cp := *j
	cp.Offer = slices.Clone(j.Offer)
	cp.Phases = slices.Clone(j.Phases)
	cp.Connecting = slices.Clone(j.Connecting)
	cp.Options = slices.Clone(j.Options)
	return &cp
}

func cloneProjRow(r *projRow) *projRow {
	if r == nil {
		return nil
	}
	cp := *r
	cp.Got = maps.Clone(r.Got)
	cp.held = nil
	if r.Per != nil {
		cp.Per = make([]projPhaseRec, len(r.Per))
		for i, p := range r.Per {
			cp.Per[i] = projPhaseRec{
				Mine:  slices.Clone(p.Mine),
				Votes: maps.Clone(p.Votes),
			}
		}
	}
	if r.Hall != nil {
		h := *r.Hall
		cp.Hall = &h
	}
	if r.Gave != nil {
		cp.Gave = make(map[int64]map[string]int64, len(r.Gave))
		for k, v := range r.Gave {
			cp.Gave[k] = maps.Clone(v)
		}
	}
	cp.Hung = slices.Clone(r.Hung)
	if r.UpStart != nil {
		u := *r.UpStart
		cp.UpStart = &u
	}
	if r.ByReq != nil {
		cp.ByReq = make(map[string]map[int64]int64, len(r.ByReq))
		for k, v := range r.ByReq {
			cp.ByReq[k] = maps.Clone(v)
		}
	}
	return &cp
}

func cloneProjFeatured(f *projFeatured) *projFeatured {
	if f == nil {
		return nil
	}
	cp := *f
	cp.Back = cloneProjFeatured(f.Back)
	return &cp
}

func cloneProjState(st *projState) *projState {
	if st == nil {
		return nil
	}
	cp := &projState{
		Rest:         maps.Clone(st.Rest),
		SeasonTold:   maps.Clone(st.SeasonTold),
		TowerCancels: maps.Clone(st.TowerCancels),
		Seq:          st.Seq,
		Featured:     cloneProjFeatured(st.Featured),
		TowerLegacy:  maps.Clone(st.TowerLegacy),
		Towers:       maps.Clone(st.Towers),
	}
	if st.Jobs != nil {
		cp.Jobs = make(map[string]*projRow, len(st.Jobs))
		for k, v := range st.Jobs {
			cp.Jobs[k] = cloneProjRow(v)
		}
	}
	if st.Gives != nil {
		cp.Gives = make(map[string]*projGive, len(st.Gives))
		for k, v := range st.Gives {
			if v != nil {
				g := *v
				cp.Gives[k] = &g
			} else {
				cp.Gives[k] = nil
			}
		}
	}
	if st.Credits != nil {
		cp.Credits = make(map[string]*projCredit, len(st.Credits))
		for k, v := range st.Credits {
			if v != nil {
				c := *v
				c.Goods = cloneTradeGoods(v.Goods)
				c.Msg = slices.Clone(v.Msg)
				cp.Credits[k] = &c
			} else {
				cp.Credits[k] = nil
			}
		}
	}
	if st.Owed != nil {
		cp.Owed = make(map[int64][]projOwed, len(st.Owed))
		for k, list := range st.Owed {
			if list == nil {
				cp.Owed[k] = nil
				continue
			}
			out := make([]projOwed, len(list))
			for i, o := range list {
				out[i] = projOwed{ID: o.ID, Msg: slices.Clone(o.Msg)}
			}
			cp.Owed[k] = out
		}
	}
	if st.Halls != nil {
		cp.Halls = make(map[string]*hallAsk, len(st.Halls))
		for k, v := range st.Halls {
			if v != nil {
				a := *v
				a.names = nil
				if v.Back != nil {
					a.Back = make([]hallBack, len(v.Back))
					for i, b := range v.Back {
						a.Back[i] = hallBack{User: b.User, Items: maps.Clone(b.Items), Currants: b.Currants}
					}
				}
				cp.Halls[k] = &a
			} else {
				cp.Halls[k] = nil
			}
		}
	}
	if st.Homes != nil {
		cp.Homes = make(map[string]*projJob, len(st.Homes))
		for k, v := range st.Homes {
			cp.Homes[k] = cloneProjJob(v)
		}
	}
	if st.Seasons != nil {
		cp.Seasons = make(map[string]*projJob, len(st.Seasons))
		for k, v := range st.Seasons {
			cp.Seasons[k] = cloneProjJob(v)
		}
	}
	if st.Upkeep != nil {
		u := *st.Upkeep
		u.Last = maps.Clone(st.Upkeep.Last)
		cp.Upkeep = &u
	}
	if st.HomeWrites != nil {
		cp.HomeWrites = make(map[string]*homeWrite, len(st.HomeWrites))
		for k, v := range st.HomeWrites {
			if v != nil {
				w := *v
				cp.HomeWrites[k] = &w
			} else {
				cp.HomeWrites[k] = nil
			}
		}
	}
	if st.Bells != nil {
		cp.Bells = make(map[int64]*projBells, len(st.Bells))
		for k, v := range st.Bells {
			if v != nil {
				cp.Bells[k] = &projBells{On: maps.Clone(v.On), Rung: maps.Clone(v.Rung)}
			} else {
				cp.Bells[k] = nil
			}
		}
	}
	return cp
}

// save writes the whole state; false when it could not (it stays in memory).
func (m *projects) save() bool {
	if m.saveStop != nil {
		m.saveStop()
		m.saveStop = nil
	}
	m.saveAt = false
	if m.path == "" {
		return true
	}
	snap := cloneProjState(m.st)
	if err := writeStateFuncSoon(m.path, func() ([]byte, error) {
		return json.Marshal(snap)
	}); err != nil {
		log.Printf("projects %s: %v", m.path, err)
		return false
	}
	return true
}

func writeFileSynced(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// —— Rules ——

func gStreet(s string) string {
	if strings.HasPrefix(s, "L") {
		return "G" + s[1:]
	}
	return s
}

func projIDOK(id string) bool {
	if id == "" || len(id) > projectMaxID {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func (m *projects) ms() int64 { return m.h.Now().UnixMilli() }

func (m *projects) row(id string) *projRow {
	r := m.st.Jobs[id]
	if r == nil {
		r = &projRow{Got: map[string]int64{}, held: map[string]int64{}}
		m.st.Jobs[id] = r
	}
	if r.held == nil {
		r.held = map[string]int64{}
	}
	return r
}

// gate: may this player put anything into job now? ("" when yes)
func (m *projects) gate(cl *Client, jobID string) (projJob, string) {
	job, ok := m.job(jobID)
	if !ok || m.shut(jobID, job) { // apt_towers.go, upkeep.go: a tower's restoration not started, an idle cleanup, is no project
		return job, projectTextNoJob
	}
	here := gStreet(cl.Street())
	at := false
	for _, s := range job.Offer {
		if s == here {
			at = true
		}
	}
	if !at {
		return job, projectTextNotHere
	}
	// #962: an exempt road counts as built for everyone, so its board takes nothing (the game hides it).
	if job.Exempt && job.Kind == "street" {
		return job, projectTextDone
	}
	m.expireHalls()
	r := m.st.Jobs[jobID]
	now := m.ms()
	if r != nil && r.Done > 0 {
		return job, projectTextDone
	}
	// quest.js 1054-1086, JobDialog.as:383-385: a group hall takes nothing until it is claimed.
	if job.Kind == "hall" && (r == nil || r.Hall == nil) {
		return job, projectTextClaimFirst
	}
	// group_hall_rules.go: a hall whose group has ended takes nothing more.
	if job.Kind == "hall" && r.Hall.Orphan > 0 {
		return job, hallTextNoMembers
	}
	// A hall's upgrade (group_hall_upgrades.go): the hall owned, the upgrade before it built.
	if job.Kind == "hallup" {
		if why := m.hallUpgradeGate(jobID, job); why != "" {
			return job, why
		}
	}
	if r != nil && r.Ready > now {
		return job, projectTextDelayed
	}
	// locations/inc_jobs.js jobs_get_available 457-461: no street or upgrade job not yet done (type 1 or 2,
	// started or not) is offered for 30 minutes after the street's last such job finished.
	if job.Kind == "street" || job.Kind == "upgrade" {
		if last := m.st.Rest[here]; last > 0 && now-last < m.t.CooldownMs {
			return job, projectTextCooldown
		}
	}
	return job, ""
}

type reqView struct {
	projReq
	got, held  int64
	done, open bool
}

// reqs is the current phase's requirements with progress and the group gate (quest.js getCurrentReqGroup).
func (m *projects) reqs(job projJob, r *projRow) []reqView {
	phase := 0
	if r != nil {
		phase = r.Phase
	}
	cls, ok := m.t.class(job, phase)
	if !ok {
		return nil
	}
	out := make([]reqView, len(cls.Reqs))
	for i, q := range cls.Reqs {
		v := reqView{projReq: q}
		if r != nil {
			v.got = min(q.Need, r.Got[q.ID])
			v.held = r.held[q.ID]
		}
		v.done = v.got >= q.Need
		out[i] = v
	}
	open := map[string]int{}
	for _, b := range uniqueBuckets(out) {
		var groups []int
		seen := map[int]bool{}
		for _, v := range out {
			if v.B == b && !seen[v.G] {
				seen[v.G] = true
				groups = append(groups, v.G)
			}
		}
		sort.Ints(groups)
		at := 1
		for _, g := range groups {
			all := true
			for _, v := range out {
				if v.B == b && v.G == g && !v.done {
					all = false
				}
			}
			if all {
				at = g + 1
			}
		}
		open[b] = at
	}
	for i := range out {
		out[i].open = !out[i].done && out[i].G <= open[out[i].B]
	}
	return out
}

func uniqueBuckets(rs []reqView) []string {
	var out []string
	seen := map[string]bool{}
	for _, v := range rs {
		if !seen[v.B] {
			seen[v.B] = true
			out = append(out, v.B)
		}
	}
	return out
}

// upgradeOn is the option of a street's built street upgrade, "" when none is built: the game's
// js/street-jobs.js appliedUpgrade (its first upgrade job with doneAt, upgradeOption falling back to
// the first option), whose upgradeEcologyEntry moves the street's planned objects (objects_upgrades.go).
func (m *projects) upgradeOn(street string) string {
	// A hall's upgrades are built one on another: the last one built names the street's layout.
	best, level := "", 0
	for _, id := range m.upJobs[gStreet(street)] {
		r := m.st.Jobs[id]
		if r == nil || r.Done <= 0 {
			continue
		}
		job := m.t.Jobs[id]
		if job.Kind != "hallup" {
			return m.option(job, r.Option)
		}
		// The Library stands beside the hall (group_hall_library.go): the street's layout is its levels'.
		if job.Side {
			continue
		}
		if l := m.hallUpgradeLevel(id); l > level {
			best, level = m.option(job, r.Option), l
		}
	}
	return best
}

func (m *projects) option(job projJob, want string) string {
	if (job.Kind != "upgrade" && job.Kind != "hallup") || len(job.Options) == 0 {
		return ""
	}
	for _, o := range job.Options {
		if o == want {
			return o
		}
	}
	return job.Options[0]
}

// contribute counts base cost for a player in the row's current phase (quest.js addPlayerContribution).
func (m *projects) contribute(r *projRow, id int64, name string, cost int64, option string) {
	if cost <= 0 {
		return
	}
	if r.Started == 0 {
		r.Started = m.ms()
	}
	for len(r.Per) <= r.Phase {
		r.Per = append(r.Per, projPhaseRec{})
	}
	rec := &r.Per[r.Phase]
	found := false
	for i := range rec.Mine {
		if rec.Mine[i].ID == id {
			rec.Mine[i].Cost += cost
			rec.Mine[i].Name = name
			found = true
		}
	}
	if !found {
		rec.Mine = append(rec.Mine, projContrib{ID: id, Name: name, Cost: cost})
	}
	m.treeHang(r, id, name) // G1375 slice 3: a tree's helper hangs an ornament (none on other rows)
	if option != "" {
		if rec.Votes == nil {
			rec.Votes = map[string]int64{}
		}
		rec.Votes[option] += cost
	}
}

// isCommunityProject reports whether job is a shared community project subject to the per-player
// phase share cap (street builds, street/tower upgrades, and seasonal projects; NOT personal home
// restorations, personal Tower floors, or group hall projects).
func isCommunityProject(job projJob) bool {
	return job.Kind == "street" || job.Kind == "upgrade" || job.Kind == "season" || job.Kind == "upkeep"
}

// phaseOpenedAt is when r's current phase opened/started (ms), or 0 if phase 0 has no activity yet.
func (m *projects) phaseOpenedAt(r *projRow) int64 {
	if r == nil {
		return 0
	}
	if r.PhaseOpened > 0 {
		return r.PhaseOpened
	}
	if r.Phase > 0 && r.Ready > 0 {
		return r.Ready
	}
	return r.Started
}

// playerHeldForReq counts units of reqID currently held in-flight with the ledger for player.
func (m *projects) playerHeldForReq(jobID string, phase int, reqID string, player int64) int64 {
	var n int64
	for _, g := range m.st.Gives {
		if g.Job == jobID && g.Phase == phase && g.Req == reqID && g.Player == player {
			n += g.N
		}
	}
	return n
}

// capFractionFor returns the active per-player share fraction for job (0 disables the cap).
// Daily street cleanups use streetUpkeepCapFrac (8%) so 13+ players share each phase;
// tower restorations and tower cleanups use towerCapFrac (15%); regular community projects use capFrac (25%).
func (m *projects) capFractionFor(job projJob) float64 {
	if m.capFrac <= 0 || m.capFrac >= 1 {
		return 0
	}
	if job.Kind == "upkeep" && job.Upkeep == "street" && m.streetUpkeepCapFrac > 0 && m.streetUpkeepCapFrac < 1 {
		return m.streetUpkeepCapFrac
	}
	if (job.Tower != "" || job.Kind == "upkeep") && m.towerCapFrac > 0 && m.towerCapFrac < 1 {
		return m.towerCapFrac
	}
	return m.capFrac
}

// reqCap computes a player's per-requirement share cap for the current phase (Call #4).
// Returns active=false when the cap does not apply (non-community project, tiny requirement need < 4,
// finished project, disabled cap, or >= capWindow elapsed since the phase opened).
func (m *projects) reqCap(jobID string, job projJob, r *projRow, req projReq, player, now int64) (capMax, capLeft, liftsAt int64, active bool) {
	frac := m.capFractionFor(job)
	if frac <= 0 || !isCommunityProject(job) {
		return 0, 0, 0, false
	}
	if r != nil && r.Done > 0 {
		return 0, 0, 0, false
	}
	if req.Need < projectCapMinNeed {
		return 0, 0, 0, false
	}
	if m.capWindow <= 0 {
		return 0, 0, 0, false
	}
	opened := m.phaseOpenedAt(r)
	if opened > 0 {
		liftsAt = opened + m.capWindow.Milliseconds()
		if now >= liftsAt {
			return 0, 0, 0, false
		}
	}
	capMax = max(int64(1), int64(math.Ceil(float64(req.Need)*frac)))
	var used int64
	if player != 0 {
		phase := 0
		if r != nil {
			phase = r.Phase
			if r.ByReq != nil {
				used += r.ByReq[req.ID][player]
			}
		}
		used += m.playerHeldForReq(jobID, phase, req.ID, player)
	}
	if liftsAt == 0 && used > 0 {
		liftsAt = now + m.capWindow.Milliseconds()
	}
	capLeft = max(int64(0), capMax-used)
	return capMax, capLeft, liftsAt, true
}

// projectCapRefusal formats the friendly refusal message when a player has reached their phase share.
func projectCapRefusal(liftsAt, now int64) string {
	rem := time.Duration(max(int64(0), liftsAt-now)) * time.Millisecond
	if rem <= time.Minute {
		return "You have reached your share of this phase so other players can join in. The limit lifts in 1 minute."
	}
	if rem < time.Hour {
		mins := int(math.Ceil(rem.Minutes()))
		unit := "minutes"
		if mins == 1 {
			unit = "minute"
		}
		return fmt.Sprintf("You have reached your share of this phase so other players can join in. The limit lifts in %d %s.", mins, unit)
	}
	hours := int(math.Ceil(rem.Hours()))
	unit := "hours"
	if hours == 1 {
		unit = "hour"
	}
	return fmt.Sprintf("You have reached your share of this phase so other players can join in. The limit lifts in %d %s.", hours, unit)
}

// capJSON computes the active per-requirement cap snapshot for reader on jobID.
func (m *projects) capJSON(jobID string, job projJob, r *projRow, reader int64) (capMap, capLeftMap map[string]int64, liftsAt int64) {
	if reader == 0 || m.capFractionFor(job) <= 0 || !isCommunityProject(job) || (r != nil && r.Done > 0) {
		return nil, nil, 0
	}
	phase := 0
	if r != nil {
		phase = r.Phase
	}
	cls, ok := m.t.class(job, phase)
	if !ok {
		return nil, nil, 0
	}
	now := m.ms()
	for _, q := range cls.Reqs {
		cMax, cLeft, lift, active := m.reqCap(jobID, job, r, q, reader, now)
		if !active {
			continue
		}
		if capMap == nil {
			capMap = map[string]int64{}
			capLeftMap = map[string]int64{}
		}
		capMap[q.ID] = cMax
		capLeftMap[q.ID] = cLeft
		if lift > liftsAt {
			liftsAt = lift
		}
	}
	return capMap, capLeftMap, liftsAt
}

// —— Handlers ——

func (m *projects) refuse(cl *Client, text string) { m.h.ErrorLocked(cl, "project", text) }

func (m *projects) give(cl *Client, frame json.RawMessage) {
	var msg struct {
		Job      string `json:"job"`
		Req      string `json:"req"`
		N        int64  `json:"n"`
		Currants int64  `json:"currants"`
		Option   string `json:"option"`
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Job) > 16 || len(msg.Req) > 16 || len(msg.Option) > 16 {
		m.refuse(cl, projectTextNoJob)
		return
	}
	now := m.h.Now()
	if last, ok := m.giveAt[cl.ID()]; ok && now.Sub(last) < projectGiveEvery {
		m.refuse(cl, projectTextCounting)
		return
	}
	for _, g := range m.st.Gives {
		if g.Player == cl.ID() {
			m.refuse(cl, projectTextCounting)
			return
		}
	}
	job, why := m.gate(cl, msg.Job)
	if why != "" {
		m.refuse(cl, why)
		return
	}
	r := m.st.Jobs[msg.Job]
	var req *reqView
	for _, v := range m.reqs(job, r) {
		if v.ID == msg.Req {
			v := v
			req = &v
		}
	}
	currants := req != nil && req.Type == "currants"
	if req == nil || (req.Type != "item" && req.Type != "currants") {
		m.refuse(cl, projectTextNoNeed)
		return
	}
	if !req.open {
		if req.done {
			m.refuse(cl, projectTextNoNeed)
		} else {
			m.refuse(cl, projectTextEarlier)
		}
		return
	}
	want := msg.N
	if currants {
		want = msg.Currants
	}
	left := req.Need - req.got - req.held
	if want <= 0 || left <= 0 {
		if currants {
			m.refuse(cl, projectTextNoCurrants)
		} else {
			m.refuse(cl, projectTextNoNeed)
		}
		return
	}
	n := min(want, left, projectMaxN)
	if _, capLeft, liftsAt, capped := m.reqCap(msg.Job, job, r, req.projReq, cl.ID(), now.UnixMilli()); capped {
		if capLeft <= 0 {
			m.refuse(cl, projectCapRefusal(liftsAt, now.UnixMilli()))
			return
		}
		n = min(n, capLeft)
	}
	if m.ledger == nil && !m.trusted {
		m.refuse(cl, projectTextNoLedger)
		return
	}
	m.giveAt[cl.ID()] = now
	r = m.row(msg.Job)
	m.st.Seq++
	g := &projGive{ID: fmt.Sprintf("job-g-%s-%s", m.boot, strconv.FormatInt(m.st.Seq, 36)), Job: msg.Job, Phase: r.Phase, Req: req.ID, Player: cl.ID(), Name: cl.Name(),
		Item: req.C, N: n, Currants: currants, Cost: n * req.Cost, Option: m.option(job, msg.Option)}
	if r.Hall != nil {
		g.Claim = r.Hall.Claim
	}
	if job.Kind == "upkeep" && m.st.Upkeep != nil {
		g.Run = m.st.Upkeep.Since
	}
	if m.ledger == nil { // -trade-ledger off: the client's word (development only)
		m.counted(g)
		return
	}
	m.st.Gives[g.ID] = g
	r.held[g.Req] += g.N
	if !m.save() {
		delete(m.st.Gives, g.ID)
		r.held[g.Req] -= g.N
		m.refuse(cl, projectTextNotSaved)
		return
	}
	m.broadcast(msg.Job)
	m.askGive(g)
}

// askGive asks the site off the hub lock; the answer comes back under it.
func (m *projects) askGive(g *projGive) {
	g.busy = true
	site := m.ledger
	id, player, gave := g.ID, g.Player, g.goods()
	m.spawn(func() {
		a := site.project(id, player, gave, tradeGoods{Items: []tradeItem{}})
		m.h.After(0, func() { m.gaveAnswer(g, a) })
	})
}

func (m *projects) gaveAnswer(g *projGive, a ledgerAnswer) {
	g.busy = false
	if m.st.Gives[g.ID] != g {
		return
	}
	switch a.Status {
	case "settled":
		m.release(g)
		m.counted(g)
	case "refused", "void":
		m.release(g)
		m.saveSoon()
		log.Printf("project %s: give %s refused by the ledger (%d %s%s)", g.Job, g.ID, g.N, g.Item, map[bool]string{true: "currants"}[g.Currants])
		if cl := m.h.ClientLocked(g.Player); cl != nil {
			if g.Currants {
				m.refuse(cl, projectTextNotTaken)
			} else {
				m.refuse(cl, projectTextNoItem)
			}
		}
		m.broadcast(g.Job)
	default:
		// No answer: ask again with the same id (the site records it once), later and later.
		g.tries++
		wait := min(time.Minute, time.Second<<min(g.tries, 6))
		log.Printf("project %s: no ledger answer for give %s (try %d): again in %s", g.Job, g.ID, g.tries, wait)
		m.h.After(wait, func() {
			if m.st.Gives[g.ID] == g && !g.busy {
				m.askGive(g)
			}
		})
	}
}

func (m *projects) release(g *projGive) {
	delete(m.st.Gives, g.ID)
	if r := m.st.Jobs[g.Job]; r != nil {
		r.held[g.Req] -= g.N
		if r.held[g.Req] <= 0 {
			delete(r.held, g.Req)
		}
	}
}

// counted: the ledger took it (or the client's word, ledger off). It goes in, the giver hears, the street sees.
func (m *projects) counted(g *projGive) {
	job, ok := m.job(g.Job)
	// A job shut or restarted while the ledger call was in flight (e.g. an admin force-switched cleanups):
	// leave the shut row untouched, return what the ledger took, and tell the giver.
	staleUpkeep := g.Run != 0 && (m.st.Upkeep == nil || m.st.Upkeep.Since != g.Run)
	if !ok || m.shut(g.Job, job) || staleUpkeep {
		m.giveBackShut(g)
		return
	}
	// group_hall_rules.go: a give the ledger took after its hall's claim ran out goes back by mail.
	lost := g.Claim != "" && job.Kind == "hall"
	if r := m.st.Jobs[g.Job]; lost && r != nil && r.Hall != nil && r.Hall.Claim == g.Claim {
		lost = false
	}
	if lost {
		m.hallGiveBack(g)
	} else if r := m.row(g.Job); r.Phase == g.Phase && r.Done == 0 && (g.Claim == "" || (r.Hall != nil && r.Hall.Claim == g.Claim)) {
		r.Got[g.Req] += g.N
		r.noteReq(g.Req, g.Player, g.N)
		if r.PhaseOpened == 0 {
			r.PhaseOpened = m.ms()
		}
		m.contribute(r, g.Player, g.Name, g.Cost, g.Option)
		if job.Kind == "tower" || job.Kind == "hall" {
			r.noteGave(g.Player, g.goodsKey(), g.N) // a hall's: mailed back if its claim runs out (group_hall_rules.go)
		}
	}
	cls := ""
	if g.Phase < len(job.Phases) {
		cls = job.Phases[g.Phase].C
	}
	msg := map[string]any{"t": "project_given", "id": g.ID, "job": g.Job, "req": g.Req, "cls": cls, "phase": g.Phase, "cost": g.Cost, "items": map[string]int64{}, "currants": int64(0)}
	if g.Currants {
		msg["currants"] = g.N
	} else {
		msg["items"] = map[string]int64{g.Item: g.N}
	}
	m.owe(g.Player, g.ID, msg)
	log.Printf("project %s: %s gave %d %s (base cost %d)", g.Job, g.Name, g.N, map[bool]string{true: "currants", false: g.Item}[g.Currants], g.Cost)
	m.settleIfComplete(g.Job, g.Player)
	m.saveSoon()
	m.broadcast(g.Job)
}

// giveBackShut: a give settled in the ledger after its job disappeared, shut or restarted (e.g. an admin
// force-switched cleanups mid-give). Leave the shut row untouched, credit what the ledger took back (no
// project_given is sent, so the client still holds the items in its pack), and refuse the giver.
func (m *projects) giveBackShut(g *projGive) {
	log.Printf("project %s: give %s by %s settled after job shut; returning %d %s", g.Job, g.ID, g.Name, g.N, map[bool]string{true: "currants", false: g.Item}[g.Currants])
	if cl := m.h.ClientLocked(g.Player); cl != nil {
		m.refuse(cl, projectTextNoJob)
	}
	var c *projCredit
	if m.ledger != nil {
		cid := "job-r-b" + strings.TrimPrefix(g.ID, "job-g-")
		c = &projCredit{ID: cid, Player: g.Player, Goods: g.goods()}
		m.st.Credits[cid] = c
	}
	m.save()
	if c != nil {
		m.askCredit(c)
	}
}

func (m *projects) work(cl *Client, frame json.RawMessage) {
	var msg struct {
		Job    string `json:"job"`
		Req    string `json:"req"`
		Option string `json:"option"`
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Job) > 16 || len(msg.Req) > 16 || len(msg.Option) > 16 {
		m.refuse(cl, projectTextNoWork)
		return
	}
	job, why := m.gate(cl, msg.Job)
	if why != "" {
		m.refuse(cl, why)
		return
	}
	var req *reqView
	for _, v := range m.reqs(job, m.st.Jobs[msg.Job]) {
		if v.ID == msg.Req && v.Type == "work" {
			v := v
			req = &v
		}
	}
	if req == nil {
		m.refuse(cl, projectTextNoWork)
		return
	}
	if !req.open {
		if req.done {
			m.refuse(cl, projectTextWorkDone)
		} else {
			m.refuse(cl, projectTextEarlier)
		}
		return
	}
	if req.Need-req.got-req.held <= 0 {
		m.refuse(cl, projectTextWorkDone)
		return
	}
	now := m.h.Now()
	if _, capLeft, liftsAt, capped := m.reqCap(msg.Job, job, m.st.Jobs[msg.Job], req.projReq, cl.ID(), now.UnixMilli()); capped && capLeft <= 0 {
		m.refuse(cl, projectCapRefusal(liftsAt, now.UnixMilli()))
		return
	}
	// items/include/jobs.js startJobWork: one unit every 1,500 ms. The pace rule: workAt is when
	// the next unit is due, and a unit may come up to projectWorkSlack before it. Each unit moves
	// workAt on by one unit from where it was, never from earlier than now less the slack. So a
	// late unit (a slow phone network) keeps up to the slack of its lateness, and the next unit,
	// sent on time but arriving quicker, may be up to twice the slack early (#594: resetting to
	// now refused it and ended the run). A cheater gains nothing: workAt only ever moves on by a
	// whole unit per unit taken, so over any run the units come no faster than one per 1,500 ms,
	// ahead of that by at most twice the slack in all.
	unit := time.Duration(m.t.WorkUnitMs) * time.Millisecond
	next, ok := m.workAt[cl.ID()]
	if ok && now.Before(next.Add(-projectWorkSlack)) {
		m.refuse(cl, projectTextPace)
		return
	}
	if floor := now.Add(-projectWorkSlack); !ok || next.Before(floor) {
		next = floor
	}
	m.workAt[cl.ID()] = next.Add(unit)
	r := m.row(msg.Job)
	r.Got[req.ID]++
	r.noteReq(req.ID, cl.ID(), 1)
	if r.PhaseOpened == 0 {
		r.PhaseOpened = m.ms()
	}
	m.contribute(r, cl.ID(), cl.Name(), req.Cost, m.option(job, msg.Option))
	m.h.SendLocked(cl, map[string]any{"t": "project_worked", "job": msg.Job, "req": req.ID, "cost": req.Cost, "left": req.Need - req.got - 1})
	m.crewUnit(cl) // projects_crew.go: the bubble stays while units count
	m.settleIfComplete(msg.Job, cl.ID())
	m.saveSoon()
	m.broadcast(msg.Job)
}

func (m *projects) ack(cl *Client, frame json.RawMessage) {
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
			m.saveSoon()
			break
		}
	}
	m.pace.acked(cl, msg.ID) // the next of what is owed takes the freed slot
}

// owe keeps a message for a player until they ack it, and sends it now when they are online
// (behind any older ones still owed: owed_pace.go).
func (m *projects) owe(player int64, id string, msg map[string]any) {
	b, _ := json.Marshal(msg)
	for _, o := range m.st.Owed[player] {
		if o.ID == id {
			return
		}
	}
	m.st.Owed[player] = append(m.st.Owed[player], projOwed{ID: id, Msg: b})
	if cl := m.h.ClientLocked(player); cl != nil {
		m.pace.now(cl, owedItem{ID: id, Msg: b})
	}
}

// owedItems is everything owed to a player, oldest first (owed_pace.go reads it at each top-up).
func (m *projects) owedItems(player int64) []owedItem {
	list := m.st.Owed[player]
	out := make([]owedItem, len(list))
	for i, o := range list {
		out[i] = owedItem{ID: o.ID, Msg: o.Msg}
	}
	return out
}

// —— Finishing a phase ——

// jsRound is Math.round: halves go up.
func jsRound(x float64) int64 { return int64(math.Floor(x + 0.5)) }

// sharePercent is a share as quest.js expandText 261 printed {job_participation}: Math.round(x * 10000) / 100.
func sharePercent(share float64) float64 { return float64(jsRound(share*10000)) / 100 }

// sharesOf is one player's share of each phase they put anything into, by phase class (players/inc_jobs.js
// 485-499 "You contributed {job_participation}% of the work!"), two decimals.
func (m *projects) sharesOf(job projJob, r *projRow, player int64) map[string]float64 {
	out := map[string]float64{}
	for i, p := range r.Per {
		if i >= len(job.Phases) {
			break
		}
		var mine int64
		for _, c := range p.Mine {
			if c.ID == player {
				mine += c.Cost
			}
		}
		if mine <= 0 {
			continue
		}
		cls, ok := m.t.class(job, i)
		if !ok {
			continue
		}
		var total int64
		for _, q := range cls.Reqs {
			total += q.Need * q.Cost
		}
		share := 1.0
		if total > 0 {
			share = math.Min(1, float64(mine)/float64(total))
		}
		out[job.Phases[i].C] = sharePercent(share)
	}
	return out
}

// overallShare is one player's share of all the work on a project: what they put into every phase over
// every phase's total, so each phase counts by its size (each phase's part capped at its total).
func overallShare(mine, totals []int64) float64 {
	var got, all int64
	for i, t := range totals {
		if t <= 0 {
			continue
		}
		all += t
		if i < len(mine) {
			got += min(max(mine[i], 0), t)
		}
	}
	if all <= 0 {
		return 0
	}
	return float64(got) / float64(all)
}

// overallShareOf is overallShare over a project's phases (quest.js getTotalBasecost each). G1109 (Austin
// 2026-11-21): the street's completion line "You did {job_participation}% of the work" names this.
// Glitch filled it from the last phase only (quest.js expandText 261), so a player who built phases 1
// and 2 and missed the last read 0%.
func (m *projects) overallShareOf(job projJob, r *projRow, player int64) float64 {
	mine := make([]int64, len(job.Phases))
	totals := make([]int64, len(job.Phases))
	for i := range job.Phases {
		if cls, ok := m.t.class(job, i); ok {
			for _, q := range cls.Reqs {
				totals[i] += q.Need * q.Cost
			}
		}
		if i < len(r.Per) {
			for _, c := range r.Per[i].Mine {
				if c.ID == player {
					mine[i] += c.Cost
				}
			}
		}
	}
	return overallShare(mine, totals)
}

func (m *projects) rollDrop(table []projDrop) *projDropRow {
	roll := int(math.Floor(m.rng()*100)) + 1
	for _, d := range table {
		if roll <= d.Chance && len(d.Rows) > 0 {
			row := d.Rows[int(math.Floor(m.rng()*float64(len(d.Rows))))%len(d.Rows)]
			return &row
		}
	}
	return nil
}

// winningOption: quest.js getWinningOption, the most base cost voted, the first of a tie.
func winningOption(job projJob, votes map[string]int64) string {
	if len(job.Options) == 0 {
		return ""
	}
	best, at := job.Options[0], int64(-1)
	for _, o := range job.Options {
		if votes[o] > at {
			best, at = o, votes[o]
		}
	}
	return best
}

// settleIfComplete closes the current phase once every requirement is met. by names the player whose
// contribution finished it (quest.js onJobComplete(pc)): a restoration counts for them (finisher).
func (m *projects) settleIfComplete(jobID string, by ...int64) {
	job, _ := m.job(jobID)
	r := m.st.Jobs[jobID]
	if r == nil || r.Done > 0 {
		return
	}
	reqs := m.reqs(job, r)
	if len(reqs) == 0 {
		return
	}
	for _, v := range reqs {
		if !v.done {
			return
		}
	}
	cls, _ := m.t.class(job, r.Phase)
	var total int64
	for _, q := range cls.Reqs {
		total += q.Need * q.Cost // quest.js getTotalBasecost
	}
	for len(r.Per) <= r.Phase {
		r.Per = append(r.Per, projPhaseRec{})
	}
	rec := r.Per[r.Phase]
	sorted := append([]projContrib(nil), rec.Mine...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Cost > sorted[b].Cost })
	nWin := cls.Cut
	if cls.Pct > 0 {
		nWin = int(math.Ceil(float64(cls.Pct) / 100 * float64(len(sorted))))
	}
	winners, top := map[int64]bool{}, map[int64]bool{}
	for i, c := range sorted {
		// quest.js 1671: a type 5 job (a restoration, a Tower floor) has no winners and no top five.
		if isHomeKind(job.Kind) {
			break
		}
		// Minimum contribution share floor (e.g. daily cleanups: 3% share required to win performance rewards).
		if cls.MinPct > 0 && total > 0 && c.Cost*100 < total*int64(cls.MinPct) {
			continue
		}
		if i < nWin {
			winners[c.ID] = true
		}
		if i < projectTopFive {
			top[c.ID] = true
		}
	}
	phase := r.Phase
	final := phase >= len(job.Phases)-1
	now := m.ms()
	option := ""
	if final && job.Kind == "upgrade" {
		option = winningOption(job, rec.Votes)
	}
	divisor := float64(job.Divisor)
	if divisor <= 0 {
		divisor = float64(m.t.Divisor)
	}
	var next int64
	if !final {
		if d := job.Phases[phase+1].Delay; d > 0 {
			next = now + d*1000
		}
	}
	type credit struct {
		c   *projCredit
		msg map[string]any
	}
	var credits []credit
	for _, c := range rec.Mine {
		share := 1.0
		if total > 0 {
			share = math.Min(1, float64(c.Cost)/float64(total))
		}
		mult := share / divisor
		if job.Kind == "restore" && job.Mult > 0 {
			mult *= job.Mult // quest.js:1762-1767, players/inc_jobs.js:437-438
		}
		rw := cls.Rewards
		favor := []map[string]any{}
		for _, f := range rw.Favor {
			favor = append(favor, map[string]any{"giant": f.Giant, "points": jsRound(f.Points * mult)})
		}
		rewards := map[string]any{"xp": jsRound(rw.XP * mult), "currants": jsRound(rw.Currants * mult), "mood": jsRound(rw.Mood * mult), "energy": jsRound(rw.Energy * mult), "favor": favor}
		goods := tradeGoods{Items: []tradeItem{}, Currants: jsRound(rw.Currants * mult)}
		perf := map[string]any{"xp": 0, "mood": 0, "energy": 0, "currants": int64(0), "items": []map[string]any{}, "favor": []any{}}
		if winners[c.ID] {
			perf["xp"], perf["mood"], perf["energy"] = cls.Perf.XP, cls.Perf.Mood, cls.Perf.Energy
			var items []map[string]any
			var cur int64
			for _, id := range cls.Perf.Drops {
				d := m.rollDrop(m.t.Drops[id])
				switch {
				case d == nil:
				case d.ClassID != "":
					n := max(1, d.Count)
					items = append(items, map[string]any{"c": d.ClassID, "n": n})
					goods.Items = append(goods.Items, tradeItem{C: d.ClassID, N: int(n)})
				case d.Currants > 0:
					cur += d.Currants
				}
			}
			if items == nil {
				items = []map[string]any{}
			}
			perf["items"], perf["currants"] = items, cur
			goods.Currants += cur
		}
		phases := 0
		for _, p := range r.Per {
			for _, o := range p.Mine {
				if o.ID == c.ID && o.Cost > 0 {
					phases++
				}
			}
		}
		id := fmt.Sprintf("job-r-%s-%d-%s-%d", jobID, phase, strconv.FormatInt(r.Started, 36), c.ID)
		msg := map[string]any{"t": "project_reward", "id": id, "job": jobID, "phase": phase, "cls": job.Phases[phase].C, "final": final,
			"share": share, "participation": sharePercent(share), "rewards": rewards, "performance": perf, "winner": winners[c.ID], "top5": top[c.ID],
			"phases": phases, "option": option, "readyAt": next, "count": len(rec.Mine), "cost": c.Cost, "total": total,
			"finisher": len(by) > 0 && by[0] == c.ID}
		if final {
			msg["shares"] = m.sharesOf(job, r, c.ID)
			msg["overall"] = sharePercent(m.overallShareOf(job, r, c.ID))
		}
		if isHomeKind(job.Kind) {
			m.homeReward(msg, job, c.ID, share)
		}
		credits = append(credits, credit{c: &projCredit{ID: id, Player: c.ID, Goods: goods}, msg: msg})
		log.Printf("project %s phase %d: %s put in %d of %d (%.1f%%): %d iMG, %d currants%s", jobID, phase+1, c.Name, c.Cost, total, share*100, rewards["xp"], goods.Currants, map[bool]string{true: ", a winner"}[winners[c.ID]])
	}
	// quest.js onJobComplete 1734-1773: at the end every contributor of every phase, not only the last
	// one's, gets jobs_familiar_job_complete (players/inc_jobs.js 357-500): the "Hooray!" card with each
	// phase's share, the Teleportation Script to the new street and the Participant count. Those who put
	// nothing into the last phase get it here, as a project_reward that pays nothing (no ledger part).
	var completes []map[string]any
	if final && !isHomeKind(job.Kind) {
		inLast := map[int64]bool{}
		for _, c := range rec.Mine {
			inLast[c.ID] = true
		}
		told := map[int64]bool{}
		for i := 0; i < phase && i < len(r.Per); i++ {
			for _, c := range r.Per[i].Mine {
				if c.Cost <= 0 || inLast[c.ID] || told[c.ID] {
					continue
				}
				told[c.ID] = true
				phases := 0
				for _, p := range r.Per {
					for _, o := range p.Mine {
						if o.ID == c.ID && o.Cost > 0 {
							phases++
						}
					}
				}
				id := fmt.Sprintf("job-r-%s-%d-%s-%d", jobID, phase, strconv.FormatInt(r.Started, 36), c.ID)
				nothing := map[string]any{"xp": 0, "currants": 0, "mood": 0, "energy": 0, "favor": []any{}}
				noPerf := map[string]any{"xp": 0, "mood": 0, "energy": 0, "currants": 0, "items": []any{}, "favor": []any{}}
				msg := map[string]any{"t": "project_reward", "id": id, "job": jobID, "phase": phase, "cls": job.Phases[phase].C, "final": true}
				msg["share"], msg["participation"], msg["rewards"], msg["performance"] = 0, 0, nothing, noPerf
				msg["winner"], msg["top5"], msg["phases"], msg["option"], msg["readyAt"] = false, false, phases, option, 0
				msg["count"], msg["cost"], msg["total"], msg["finisher"] = len(rec.Mine), 0, total, false
				msg["shares"], msg["complete"], msg["player"] = m.sharesOf(job, r, c.ID), true, c.ID
				msg["overall"] = sharePercent(m.overallShareOf(job, r, c.ID))
				completes = append(completes, msg)
			}
		}
	}
	// Advance the project (locations/inc_jobs.js): the next phase after its delay, or done.
	if final && job.Kind == "hall" {
		// quest.js doJobEffects 1831-1863: the group gets its hall (or, owning one by now, the job resets).
		r.Done = now
		m.hallBuilt(jobID, r)
	} else if final && job.Kind == "restore" {
		r.Done = now
		var finisher int64
		if len(by) > 0 {
			finisher = by[0]
		}
		m.homeRestored(jobID, job, finisher)
	} else if final && job.Kind == "tower" {
		r.Done = now
		m.towerBuilt(jobID, job) // home_projects.go, G795
	} else if final && job.Kind == "upkeep" {
		// Lane upkeep: a cleanup opens no road and rests no street; Global thanks everyone and the featured slot frees (upkeep.go).
		r.Done = now
		m.toAll(map[string]any{"t": "project_built", "now": now, "job": jobID, "at": now, "option": "", "rest": map[string]int64{}})
		log.Printf("project %s done: upkeep %s", jobID, job.Street)
		m.featuredBuilt(jobID)
	} else if final && job.Kind == "season" {
		// G1375: the Glitchmas Tree is lit; no road, no street rest, not the featured slot (glitchmas_tree.go).
		r.Done = now
		m.toAll(map[string]any{"t": "project_built", "now": now, "job": jobID, "at": now, "option": "", "rest": map[string]int64{}})
		log.Printf("project %s done: season %s", jobID, job.Street)
		m.seasonPhaseDone(jobID, phase, true)
	} else if final {
		r.Done = now
		r.Option = option
		rest := map[string]int64{}
		if job.Kind == "street" {
			for _, s := range job.Connecting {
				m.st.Rest[s] = now
				rest[s] = now
			}
		} else if job.Street != "" {
			m.st.Rest[job.Street] = now
			rest[job.Street] = now
		}
		msg := map[string]any{"t": "project_built", "now": now, "job": jobID, "at": now, "option": option, "rest": rest}
		if top := upgradeLeaders(job, r); len(top) > 0 {
			msg["top"] = top // #1568: as project_world's, so a loading card later this session names them
		}
		m.toAll(msg)
		log.Printf("project %s done: %s %s", jobID, job.Kind, job.Street)
		m.featuredBuilt(jobID) // projects_featured.go: thanks in Global, and the next one
	} else {
		r.Phase = phase + 1
		r.Got = map[string]int64{}
		r.ByReq = nil
		r.Ready = next
		if next > 0 {
			r.PhaseOpened = next
		} else {
			r.PhaseOpened = now
		}
		if r.Hall != nil {
			r.Hall.Until = 0 // quest.js onJobTimeout 1359: only the claimed phase has the clock
			r.Gave = nil     // group_hall_rules.go: what goes back by mail is the current phase's
		}
		m.featuredPhaseWait(jobID) // projects_featured.go: a waiting featured project steps aside (G1140)
		if job.Kind == "season" {
			m.seasonPhaseDone(jobID, phase, false) // glitchmas_tree.go: Global's line
		}
	}
	for _, msg := range completes {
		player := msg["player"].(int64)
		delete(msg, "player")
		m.owe(player, msg["id"].(string), msg)
	}
	for _, cr := range credits {
		cr.c.Msg, _ = json.Marshal(cr.msg)
		if m.ledger == nil {
			m.owe(cr.c.Player, cr.c.ID, cr.msg)
			continue
		}
		m.st.Credits[cr.c.ID] = cr.c
	}
	m.bellsCheck() // project_bells.go: the next phase opens now or later, or the project is done
	m.save()
	for _, cr := range credits {
		if c := m.st.Credits[cr.c.ID]; c != nil {
			m.askCredit(c)
		}
	}
}

func (m *projects) askCredit(c *projCredit) {
	c.busy = true
	site := m.ledger
	id, player, goods := c.ID, c.Player, c.Goods
	m.spawn(func() {
		a := site.project(id, player, tradeGoods{Items: []tradeItem{}}, goods)
		m.h.After(0, func() { m.credited(c, a) })
	})
}

func (m *projects) credited(c *projCredit, a ledgerAnswer) {
	c.busy = false
	if m.st.Credits[c.ID] != c {
		return
	}
	switch a.Status {
	case "settled", "refused", "void":
		var msg map[string]any
		_ = json.Unmarshal(c.Msg, &msg)
		delete(m.st.Credits, c.ID)
		if msg != nil {
			if a.Status != "settled" {
				// A credit takes nothing out, so this is not expected: keep the rest of the reward, without the ledger's part.
				log.Printf("project reward %s: the ledger said %s; sent without currants and items", c.ID, a.Status)
				if rw, ok := msg["rewards"].(map[string]any); ok {
					rw["currants"] = 0
				}
				if pf, ok := msg["performance"].(map[string]any); ok {
					pf["currants"], pf["items"] = 0, []any{}
				}
				if msg["t"] == "project_refund" {
					msg["items"], msg["currants"] = map[string]any{}, 0
				}
			}
			m.owe(c.Player, c.ID, msg)
		} else if a.Status != "settled" {
			log.Printf("project refund %s: the ledger said %s", c.ID, a.Status)
		}
		m.save()
	default:
		c.tries++
		wait := min(time.Minute, time.Second<<min(c.tries, 6))
		log.Printf("project reward %s: no ledger answer (try %d): again in %s", c.ID, c.tries, wait)
		m.h.After(wait, func() {
			if m.st.Credits[c.ID] == c && !c.busy {
				m.askCredit(c)
			}
		})
	}
}

// toAll sends one message to every character online.
func (m *projects) toAll(msg any) {
	b, _ := json.Marshal(msg)
	for _, cl := range m.h.clients {
		m.h.pushLocked(cl, b)
	}
}

// —— What players see ——

func (m *projects) rowJSON(jobID string, r *projRow, reader int64) map[string]any {
	job, _ := m.job(jobID)
	out := map[string]any{"phase": 0, "got": map[string]int64{}, "held": map[string]int64{}, "mine": map[string]int64{}, "started": int64(0), "ready": int64(0), "done": int64(0), "option": "", "votes": map[string]int64{}, "top": []projContrib{}, "count": 0}
	if job.Kind == "hall" {
		out["hall"] = m.hallJSON(jobID, job, r)
	}
	if job.Kind == "hallup" {
		hallUpgradeJSON(out, r) // group_hall_upgrades.go: begun, by whom, when
	}
	if job.Kind == "season" {
		out["scale"] = seasonScaleOf(job) // glitchmas_tree.go: the game sizes its board from it
		treeRowJSON(out, r)               // and hangs the top helpers' ornaments
	}
	if capMap, capLeftMap, liftsAt := m.capJSON(jobID, job, r, reader); len(capMap) > 0 {
		out["cap"] = capMap
		out["capLeft"] = capLeftMap
		if liftsAt > 0 {
			out["capLiftsAt"] = liftsAt
		}
	}
	if r == nil {
		return out
	}
	mine := map[string]int64{}
	for i, p := range r.Per {
		for _, c := range p.Mine {
			if c.ID == reader && i < len(job.Phases) {
				mine[job.Phases[i].C] += c.Cost
			}
		}
	}
	// The current phase's contributors (the last phase's once done).
	at := r.Phase
	if r.Done > 0 {
		at = len(r.Per) - 1
	}
	top := []projContrib{}
	votes := map[string]int64{}
	count := 0
	if at >= 0 && at < len(r.Per) {
		rec := r.Per[at]
		sorted := append([]projContrib(nil), rec.Mine...)
		sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Cost > sorted[b].Cost })
		top = sorted[:min(projectBoardSize, len(sorted))]
		count = len(sorted)
		// getJobLeaderboard 548-554: the reader's own place and contribution.
		for i, c := range sorted {
			if c.ID == reader && reader != 0 {
				out["me"] = map[string]any{"position": i + 1, "cost": c.Cost}
			}
		}
		for k, v := range rec.Votes {
			votes[k] = v
		}
	}
	got := map[string]int64{}
	for k, v := range r.Got {
		got[k] = v
	}
	held := map[string]int64{}
	for k, v := range r.held {
		if v > 0 {
			held[k] = v
		}
	}
	out["phase"], out["got"], out["held"], out["mine"] = r.Phase, got, held, mine
	out["started"], out["ready"], out["done"], out["option"] = r.Started, r.Ready, r.Done, r.Option
	out["votes"], out["top"], out["count"] = votes, top, count
	return out
}

// broadcast sends a project's row to everyone at its board, each with their own share.
func (m *projects) broadcast(jobID string) {
	job, ok := m.job(jobID)
	if !ok {
		return
	}
	r := m.st.Jobs[jobID]
	now := m.ms()
	m.featuredTouched(jobID) // projects_featured.go: everyone's featured row follows its progress
	seen := map[int64]bool{}
	// glitchmas_tree.go seasonEveryone: this season's tree reaches every player online, wherever they stand.
	if m.st.Seasons[jobID] != nil {
		for _, cl := range m.seasonEveryone() {
			m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": jobID, "now": now, "row": m.rowJSON(jobID, r, cl.ID())})
		}
		return
	}
	for _, s := range job.Offer {
		for _, street := range []string{s, "L" + strings.TrimPrefix(s, "G")} {
			for _, cl := range m.h.StreetLocked(street) {
				if seen[cl.ID()] {
					continue
				}
				seen[cl.ID()] = true
				m.h.SendLocked(cl, map[string]any{"t": "project_state", "job": jobID, "now": now, "row": m.rowJSON(jobID, r, cl.ID())})
			}
		}
	}
}

// sync answers project_sync: the finished projects, this street's board and the oldest messages owed
// (owedBatch of them, the rest as those are acked: owed_pace.go), and with "mine" the asker's own
// projects (project_mine, mine below).
func (m *projects) sync(cl *Client, frame json.RawMessage) {
	var ask struct {
		Mine bool `json:"mine"`
	}
	_ = json.Unmarshal(frame, &ask)
	m.expireHalls()
	running := m.upkeepRunning()
	built := map[string]any{}
	for id, r := range m.st.Jobs {
		if _, home := m.st.Homes[id]; home {
			continue // a restoration is its home's, not the world's
		}
		if r.Done > 0 && (r.Hall == nil || r.Hall.Owned) && (m.t.Jobs[id].Kind != "upkeep" || id == running) { // upkeep.go: only the shown cleanup, so arriving players see it clean before project_street
			b := map[string]any{"at": r.Done, "option": r.Option}
			if top := upgradeLeaders(m.t.Jobs[id], r); len(top) > 0 {
				b["top"] = top // #1568: the loading card's "Led by" on a first visit, before project_street
			}
			built[id] = b
		}
	}
	m.h.SendLocked(cl, map[string]any{"t": "project_world", "now": m.ms(), "built": built, "rest": m.st.Rest, "bells": m.bellsOf(cl.ID()), "bellMax": projectBellMax})
	m.featuredReopen()                  // projects_featured.go: Back, once open (G1140)
	m.h.SendLocked(cl, m.featuredMsg()) // projects_featured.go
	if cl.Street() != "" {
		jobs := map[string]any{}
		for _, id := range m.offer[gStreet(cl.Street())] {
			if m.shut(id, m.t.Jobs[id]) {
				continue // apt_towers.go, upkeep.go: not started or idle, offered nowhere
			}
			jobs[id] = m.rowJSON(id, m.st.Jobs[id], cl.ID())
		}
		for _, id := range m.homeOffer(cl.Street()) {
			jobs[id] = m.rowJSON(id, m.st.Jobs[id], cl.ID())
		}
		for _, id := range m.seasonOffer(cl.Street()) { // glitchmas_tree.go
			jobs[id] = m.rowJSON(id, m.st.Jobs[id], cl.ID())
		}
		m.h.SendLocked(cl, map[string]any{"t": "project_street", "street": cl.Street(), "now": m.ms(), "jobs": jobs})
	}
	m.seasonSync(cl) // glitchmas_tree.go: this season's tree, wherever the asker stands
	m.pace.start(cl, nil)
	m.bellsSync(cl) // project_bells.go: what opened while they were away
	if ask.Mine {
		m.mine(cl)
	}
}

// mine sends project_mine: every project the player has put anything into, on any street, each
// row with the player's own share (rowJSON). A home's restoration is its home's (home_projects.go)
// and stays out, as it does from project_world; a group hall that ran out of time has no row left.
// One they only have a bell on comes too (project_bells.go), so its card is there to turn it off.
func (m *projects) mine(cl *Client) {
	jobs := map[string]any{}
	for id, r := range m.st.Jobs {
		if _, home := m.st.Homes[id]; home || !contributedTo(r, cl.ID()) {
			continue
		}
		jobs[id] = m.rowJSON(id, r, cl.ID())
	}
	for _, id := range m.bellsOf(cl.ID()) {
		if jobs[id] == nil {
			jobs[id] = m.rowJSON(id, m.st.Jobs[id], cl.ID())
		}
	}
	m.h.SendLocked(cl, map[string]any{"t": "project_mine", "now": m.ms(), "jobs": jobs})
}

// projLead is one leader of a finished upgrade on the loading card: the name the board's leaderboard
// already shows to anyone at it (rowJSON "top") and the base cost put in. No player id goes out.
type projLead struct {
	Name string `json:"name"`
	Cost int64  `json:"cost"`
}

// upgradeLeaders is a finished street upgrade's top 3 for the loading card's "Led by" (#1568; GSJS
// locations/location.js getLoadingInfo 3201-3229: the top 3 of getJobLeaderboard, the last phase's
// contributors by base cost, as rowJSON's "top" once done). Sent with the world list (project_world)
// and project_built, so the card has them on a first visit, before the street's project_street row.
// Nil for anything but a done upgrade, and for one nobody contributed to (built from the start).
// Austin 2026-12-19, Explainer dec-19-afternoon-check call 4 (A).
func upgradeLeaders(job projJob, r *projRow) []projLead {
	if job.Kind != "upgrade" || r == nil || r.Done <= 0 || len(r.Per) == 0 {
		return nil
	}
	sorted := append([]projContrib(nil), r.Per[len(r.Per)-1].Mine...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Cost > sorted[b].Cost })
	var out []projLead
	for _, c := range sorted {
		if len(out) == projectLeadSize {
			break
		}
		if c.Cost > 0 {
			out = append(out, projLead{Name: c.Name, Cost: c.Cost})
		}
	}
	return out
}

// contributedTo: did player put any base cost into any phase of the row?
func contributedTo(r *projRow, player int64) bool {
	if r == nil {
		return false
	}
	for _, p := range r.Per {
		for _, c := range p.Mine {
			if c.ID == player && c.Cost > 0 {
				return true
			}
		}
	}
	return false
}

// connected: asks from before a restart (or that got no answer) go again now that this player is here.
func (m *projects) connected(cl *Client) {
	if m.ledger == nil {
		return
	}
	for _, g := range m.st.Gives {
		if g.Player == cl.ID() && !g.busy {
			m.askGive(g)
		}
	}
	for _, c := range m.st.Credits {
		if c.Player == cl.ID() && !c.busy {
			m.askCredit(c)
		}
	}
	m.askHomeWrites()
}
