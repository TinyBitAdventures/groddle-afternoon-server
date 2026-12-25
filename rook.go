package main

// Group Rook attacks (multiplayer phase 4): a Rook over a street is one shared
// event that everyone on the street fights together, as in the original. The
// server owns each street's attack: when it starts, its phase timeline, the
// Rook's health and stun, every Focusing Orb and primed shrine, the wing beats
// and what they rook, the outcome, each player's contribution and the
// aftermath (which critters and trees are rooked, and the revive doses given).
// Each player's own rewards and costs (iMG, energy, mood, favor, offerings out
// of the pack) are sent to that player and applied by their client. None of
// them is currants or a tradeable item, so the site's ledger is told nothing
// (credits.go; the source pays a Rook fight in iMG, energy, mood and favor
// only: groups/rook_attack.js, items/include/shrines.js launchAttack). An
// offering out of the pack is a loss the player's save shows.
//
// The rules are GameServerJS groups/rook_attack.js, locations/inc_rook.js,
// items/include/rook.js, items/focusing_orb.js stun_attack and
// items/include/shrines.js + npc_shrine_*.js prime / donate_to (cited below).
//
// Client to server:
//
//	{"t":"rook_sync","keys":["npc_piggy:0","trant_bean:2"],"objs":{"trant_bean:2":"tree:1"}}
//	                                       after a join: the street's attack, please; keys are the
//	                                       rookable things this client has here, objs pairs a tree's
//	                                       key with its shared object (objects.go), so a rooked tree
//	                                       loses its fruit for everyone and waits for reviving
//	{"t":"rook_orb"}                        start a stun attack (Focusing Orb)
//	{"t":"rook_orb_join","by":7}            focus your imagination on player 7's orb
//	{"t":"rook_prime","bonus":1}            prime the street's shrine (bonus: your Shrine On card, 0-2)
//	{"t":"rook_strike","item":"plank","count":40}  offer to the primed shrine
//	{"t":"rook_revive","key":"npc_piggy:0","balm":false}  one revive dose (balm: a full revive)
//	{"t":"rook_revive_start","key":"npc_piggy:0"}  a dose's 10 s began (startRevive: in_progress)
//	{"t":"rook_revive_stop","key":"npc_piggy:0"}   it was cancelled (doReviveCancel)
//	{"t":"rook_hug","kind":"hug","key":"npc_piggy:0"}  the Emotional Bear on a thing nearby, in the window (rook_waves.go)
//	{"t":"rook_help","id":7}               get a knocked down player up sooner (rook_waves.go)
//	{"t":"rook_dev","do":"start"}           start | attack | wingbeat | stun; only with GRODDLE_ROOK_DEV=1
//	A rook_sync with "w":1 is from a game that knows being knocked down (rook_waves.go).
//
// Server to client:
//
//	{"t":"rook","street":"GA5…","snap":true,"attack":Attack|null,"rooked":{key:Rooked}}
//	                                        the answer to rook_sync, and every change to everyone on the
//	                                        street, with "ev":{"type":"…",…} naming what happened
//	                                        "down":[Down] beside "rooked": who is knocked down (rook_waves.go)
//	{"t":"rook_you","why":"strike","xp":40,"energy":0,"mood":0,"favor":0,…}  your own share, to apply
//	{"t":"rook_no","what":"orb","code":"…","message":"…"}  a refusal
//
// Attack: {"phase":"herald|build_up|angry|stunned|dead|departed","angry":"angry1|angry2|angry3",
// "health","maxHealth","stun","maxStun","crowd","wingBeats","clock":ms to the phase's next turn,
// "orbs":[{"by":7,"name":"Ada","joiners":[8],"in":ms}],"primed":{"by":7,"name":"Ada","in":ms}|null,
// "shrine":{"x":865.6,"y":940.6,"giant":"spriggan"},"window":{"kind":"hug","in":ms}|null,"held":ms,"away":[8]}
// (the hug or kiss window and the stun time hugs have added: rook_waves.go; away: the players on the
// street who do not count, rook_away.go).
// Rooked: {"class":"npc_piggy","doses":1,"by":[7],"busy":[8]} (busy: doses in progress, G605).
//
// ev types: herald_warning{n}, attack_start, angry2, angry3, wing_beat{n,hit:[keys]}, depart,
// orb_start{by,name}, orb_join{by,id,name,count}, orb_leave{by,id,count} (a joiner left the
// street), orb_cancel{by}, stun{by,name,joiners,damage,stunned,first,text},
// stun_failed{by,name,broke,first,text}, stun_recovery, primed{by,name},
// prime_end{by}, strike{by,name,damage,beam,health,text}, defeated, clear{defeated},
// revive{key,by,name,doses,done,balm}, rooked{n} (a sync added keys after a wing beat: none yet),
// unrooked{key} (a rooked tree in a shared Patch died, patches_trees.go: it is rooked no more).
// The waves' own events (window, window_end, hug, up, help_start, help_stop, and wing_beat's down and
// dizzy) are in rook_waves.go; a game that does not know them draws the attack that comes with them.
//
// Trees grown in shared street Patches (G564 slice 2): keyed "<class>:p<plot key>" (rookPatchKeyRe), learned
// from the patches module at each wing beat ("patches.rookable") and stripped there ("patches.rookTree");
// clients never send them in rook_sync, but revive them with rook_revive as any other key.
//
// rook_you why: orb_start{energy}, orb_join{energy,xp}, stun_lead{xp}, stun_assist{xp,damage},
// stun_fail{xp,mood,broke}, wing_beat{energy,mood}, prime{energy}, prime_done{xp,damage},
// strike{xp,damage,item,count}, defeat_help{xp}, defeat_witness{xp},
// revive{xp,energy,mood,favor,key,doses,done,balm}. Rook Armor is the player's own buff, so the
// client applies it to the costs (focusing_orb.js:590, 609; npc_shrine_*.js prime 216;
// include/rook.js 15-21; inc_rook.js:794).
//
// What is the remake's own, not the source's (players are few; the source fight was tuned for a
// hub-wide crowd and its rook_attack group ran until somebody killed the Rook):
//   - The Rook's health and full stun scale with the crowd on the street when it arrives (and grow
//     when more arrive): health 100 per player up to the source default 1000 at ten
//     (groups/rook_attack.js:105-109; config_prod.js:62 rook_attack_strength 5000 was the hub-wide
//     prod figure), full stun five orbs of the biggest orb the crowd can make, 1000 at seven or more
//     (rook_attack.js:15). The source has no such scaling.
//   - A 30 s herald (the Forehorseman, items/npc_forehorseman.js, and the 2011 "Der Rook iz Coming!"
//     warning) comes before the Rook, as in solo.
//   - The crowd is the players who are there: anyone away does not count (rook_away.go, Austin 2026-12-24).
//   - A player alone on the street (ticket 19, 2026-11-01) fights as in solo: the street's un-rooked
//     critters and trees and its shrine join their orb (rookStreetJoiners), and the game lets them
//     start the orb and prime the shrine without Martial Imagination or Piety. With anyone else
//     there the source rules stand.
//   - The three waves hit harder each time, players can be knocked down, hugs and kisses hold a stun,
//     and the Rook never kills a tree: rook_waves.go.
//   - After three wing beats the Rook flies off, and a recovery from a stun re-arms the 10-minute
//     wing beat (rook_attack.js stunRecovery 466-473 leaves none), so an abandoned fight still ends.
//   - An administrator can send the Rook off from the console (rook_admin.go rook_end): the same
//     departure, nothing paid (Glitch's /kill_rook was a defeat with its rewards).
//   - One scheduled Rook a day in the whole world (Austin 2026-11-04: with our few players the hourly
//     turn of every hub, admin.js createRookAttack's setSchedule(60, 60), still felt too often). The
//     source gives each hub its own timer (groups/rook_attack.js setAttackTimer 79-97); here one
//     world clock does: after a scheduled attack starts (its herald begins, so a fight's length or
//     an administrator's End attack does not move it), the next scheduled attack may not start for
//     24 hours, in any hub. The time is kept in the state file (rook_persist.go), so a restart or a
//     deploy does not reset it; a server that finds no time kept (a state file from before this
//     rule, no file yet, or -rook-file off as on lane and QA servers, where rook_dev starts one)
//     counts the 24 hours from its own start, so a deploy brings no Rook straight away. Once they are
//     up and someone is on a rookable street, the Rook comes a random 3 to 20 minutes later
//     (rookDelayMin/Max) to a street picked from every hub's streets that qualify then; if none
//     does, it tries again a random 3 to 20 minutes after that, and with nobody on a rookable street
//     it waits for the next arrival. A player counts for a street only after 2 minutes on it
//     (rookSettle), so the Rook never comes the moment someone logs in or walks onto a street.
//   - Attacks come to a street with someone on it (newLocation 30-66 picks any rookable street of
//     the hub), and a street rests an hour after one before the Rook can come back (the source only
//     skips the last location of its hub, line 50, which is kept per hub here too).
//   - A player who has just met a Rook is left alone for 6 hours, in any hub (Austin 2026-10-31: with
//     few players every attack landed on the one street someone was on, so the Rook seemed to follow
//     them). Everyone on the street when a scheduled attack starts (its herald begins), and anyone
//     who arrives there while that Rook is out, has met it; the 6 hours run from that moment and are
//     kept by user id, so reconnecting does not reset them. A street is picked only if at least one
//     player on it is not resting (and has been there 2 minutes); when no street qualifies, the
//     world waits its next try. A street with one resting and one fresh player can still be picked,
//     and the resting one is in the fight. Under the daily clock this rest and the street's hour
//     rarely matter; they stay for a clock moved by hand. rook_dev starts (QA) neither check nor
//     set the daily clock, nor check or give the rest; neither does the console's End attack.
//   - An offering too small to hurt the Rook is refused and kept (shrines.js launchAttack 1036-1038
//     would take it for nothing).
//
// What the Rook rooked (until it is revived), a street's hour of rest, each player's 6 hours and
// the time the next scheduled attack may start outlive a restart of the server (rook_persist.go,
// -rook-file); a fight under way does not.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed data/rook.json
var rookJSON []byte

// rookSingle is each rookable class's name_single (items/npc_piggy.js 5 and the others), for the
// revive refusals every one of them words the same (npc_piggy.js revive conditions 236-240).
var rookSingle = map[string]string{
	"npc_piggy": "Piggy", "npc_chicken": "Chicken", "npc_butterfly": "Butterfly", "npc_batterfly": "Batterfly",
	"npc_kitty_chicken": "Heli Kitty", "trant_fruit": "Fruit Tree", "trant_bean": "Bean Tree", "trant_bubble": "Bubble Tree",
	"trant_egg": "Egg Plant", "trant_gas": "Gas Plant", "trant_spice": "Spice Plant", "wood_tree": "Wood Tree", "paper_tree": "Paper Tree",
}

func rookSingleOf(class string) string {
	if s := rookSingle[class]; s != "" {
		return s
	}
	return "one"
}

// rookReviveDone and rookReviveFull: npc_piggy.js 236-240 (one dose a player; three at most).
func rookReviveDone(class string) string {
	return "You have already helped revive this " + rookSingleOf(class) + ". Now others need to help!"
}

func rookReviveFull(class string) string {
	return "Enough people are already helping to revive this " + rookSingleOf(class) + "."
}

// rookTextBalming: ours, while a balm on the same rooked thing waits for the ledger.
const rookTextBalming = "Someone is already applying a balm to this one."

const (
	// Ours (Austin 2026-11-04): one scheduled attack in the whole world per this long, counted from
	// its start (header). The source's admin.js createRookAttack 398 set each hub to setSchedule(60, 60).
	rookDaily = 24 * time.Hour
	// Ours: once the day is up, the Rook comes this long after someone is on a rookable street (and
	// tries again as long when no street qualifies).
	rookDelayMin = 3 * time.Minute
	rookDelayMax = 20 * time.Minute
	// Ours: a player counts for picking a street only after this long on it.
	rookSettle = 2 * time.Minute
	// Ours: a street rests this long after an attack clears.
	rookStreetRest = 60 * time.Minute
	// Ours (Austin 2026-10-31): a player who has met a Rook is not picked again for this long, in
	// any hub (header).
	rookPlayerRest = 6 * time.Hour

	rookHerald     = 30 * time.Second // ours (js/rook-attack.js ROOK_SOLO.heraldMs)
	rookHeraldWarn = 15 * time.Second // ours (ROOK_SOLO.heraldWarnEveryMs)

	rookWingBeat      = 10 * time.Minute // rook_attack.js:115, 198
	rookAngryWingBeat = 2 * time.Minute  // doAngry 401
	rookAngry2After   = 60 * time.Second // doAngry 402
	rookAngry3After   = 30 * time.Second // nextAngryState 385
	rookStunRecovery  = 2 * time.Minute  // doStunned 413
	rookClearAfter    = 15 * time.Second // completeAttack 305
	rookFailWingBeat  = 1 * time.Second  // completeStun 365
	rookMaxFailures   = 5                // setup 16
	rookMaxWingBeats  = 3                // ours (ROOK_SOLO.maxWingBeats)
	rookDepartClear   = 6 * time.Second  // ours (ROOK_SOLO.departMs)
	rookOrbWindow     = 15 * time.Second // focusing_orb.js stun_attack 604
	rookMaxOrbs       = 3                // inc_rook.js addOrb 337
	rookOrbBreak      = 9                // orbAddPlayer 586, 600
	rookPrimeTime     = 10 * time.Second // shrines.js primeStart 930
	rookStrikeEvery   = 3 * time.Second  // shrineAttack 967: the donate overlay comes back after 3 s
	rookTunedCrowd    = 10               // ours: the crowd the source numbers were tuned for
	rookReachX        = 500              // how close to the shrine a primer or striker stands
	rookReachY        = 400
	rookMaxKeys       = 128 // rookable keys remembered per street
	rookOrbJoinMax    = 8   // ours: the street joins a lone player's orb up to this many (ROOK_SOLO.maxJoiners)
	rookMaxCount      = 999 // one offering's count

	rookStunEnergy   = 50  // focusing_orb.js stun_attack 607
	rookJoinEnergy   = 25  // onOverlayClicked 1720
	rookJoinXp       = 10  // 1722: under 8 joined
	rookAssistXp     = 25  // inc_rook.js 762-763
	rookFailXp       = 5   // 792
	rookFailMood     = 5   // 795
	rookPrimeEnergy  = 10  // npc_shrine_*.js prime 216
	rookEmblemDamage = 250 // shrines.js launchAttack 1036
	rookWingEnergy   = 20  // include/rook.js 15-21 (the comment's 20; the code's armor test is inverted)
	rookWingMood     = 20
	rookWitnessXp    = 50  // inc_rook.js:201
	rookDefeatBaseXp = 50  // 198: damage * 2 + 50
	rookReviveXp     = 25  // include/rook.js doReviveComplete 157
	rookBalmXp       = 200 // 166 force_full_revive
	rookReviveFinal  = 25  // 194
	rookReviveFavor  = 10  // 199
	rookReviveEnergy = 25  // 187
	rookReviveMood   = 25  // 188
	rookHealers      = 3   // 178, canRevive 365-372

	rookBurst = 6.0
	rookEvery = 4.0
)

// rookStun is doOrbAttack's table (inc_rook.js 713-737): joiners -> stun, initiator iMG.
func rookStun(joiners int) (damage, xp int) {
	switch {
	case joiners == 1:
		return 25, 10
	case joiners == 2:
		return 40, 20
	case joiners == 3:
		return 60, 20
	case joiners == 4:
		return 85, 30
	case joiners == 5:
		return 130, 30
	case joiners >= 6 && joiners <= 8:
		return 200, 50
	}
	return 0, 0
}

// rookScale is the remake's crowd scaling (header): max health and max stun for n players.
func rookScale(n int) (health, stun int) {
	n = max(1, min(n, rookTunedCrowd))
	health = 1000 * n / rookTunedCrowd
	d, _ := rookStun(min(n-1, 8))
	stun = min(1000, max(125, 5*d))
	return
}

// Rookable classes (classes that include items/include/rook.js; players excluded, rook_wrath was retired).
var rookableClasses = map[string]bool{
	"trant_fruit": true, "trant_egg": true, "trant_bean": true, "trant_bubble": true, "trant_spice": true, "trant_gas": true,
	"wood_tree": true, "paper_tree": true, "npc_piggy": true, "npc_chicken": true, "npc_butterfly": true, "npc_kitty_chicken": true,
}

var (
	rookKeyRe  = regexp.MustCompile(`^([a-z_]{1,24}):(\d{1,3})$`)
	rookItemRe = regexp.MustCompile(`^[a-z0-9_]{1,48}$`)
	// A tree grown in a shared street Patch (G564 slice 2, patches_trees.go): its class and plot key,
	// "<class>:p<plot key>" (js/rook-attack.js rookKeyFor). The Rook learns these from the patches
	// module at each wing beat, never from a client's sync.
	rookPatchKeyRe = regexp.MustCompile(`^(trant_[a-z]{1,8}|wood_tree):p((?:patch|patch_dark|trant_[a-z]{1,8}_dead):\d{1,2}|tree:\d{1,2})$`)
)

// rookKeyClass is the class a Rook key names ("" when it is not a key: a street thing's or a Patch tree's).
func rookKeyClass(key string) string {
	if sm := rookKeyRe.FindStringSubmatch(key); sm != nil {
		return sm[1]
	}
	if sm := rookPatchKeyRe.FindStringSubmatch(key); sm != nil {
		return sm[1]
	}
	return ""
}

// ---------------------------------------------------------------------------
// Data (data/rook.json, tools/build-realtime-rook.mjs)
// ---------------------------------------------------------------------------

type rookSpot struct {
	hub   string
	x, y  float64
	giant string
}

type rookWorld struct {
	streets map[string]rookSpot
	// upgrades: a street's shrine once a street upgrade is built, by option id (only where the shrine
	// differs from the street's own, or the upgrade gives the street one: rook.spot).
	upgrades map[string]map[string]rookSpot
	order    []string // every street, sorted (the world's schedule walks them in this order)
	hubs     map[string][]string
	values   map[string]float64
	refused  map[string]bool
}

func loadRookWorld(raw []byte) (*rookWorld, error) {
	var file struct {
		Streets  map[string][]any            `json:"streets"`
		Upgrades map[string]map[string][]any `json:"upgrades"`
		Values   map[string]float64          `json:"values"`
		Refused  []string                    `json:"refused"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, err
	}
	w := &rookWorld{streets: map[string]rookSpot{}, upgrades: map[string]map[string]rookSpot{}, hubs: map[string][]string{}, values: file.Values, refused: map[string]bool{}}
	parse := func(what string, row []any) (rookSpot, error) {
		if len(row) < 4 {
			return rookSpot{}, fmt.Errorf("%s: bad street %v", what, row)
		}
		hub, ok1 := row[0].(string)
		x, ok2 := row[1].(float64)
		y, ok3 := row[2].(float64)
		giant, ok4 := row[3].(string)
		if !(ok1 && ok2 && ok3 && ok4) || giant == "" {
			return rookSpot{}, fmt.Errorf("%s: bad street %v", what, row)
		}
		return rookSpot{hub: hub, x: x, y: y, giant: giant}, nil
	}
	for tsid, row := range file.Streets {
		spot, err := parse(tsid, row)
		if err != nil {
			return nil, err
		}
		w.streets[tsid] = spot
	}
	for tsid, opts := range file.Upgrades {
		w.upgrades[tsid] = map[string]rookSpot{}
		for option, row := range opts {
			spot, err := parse(tsid+" upgrade "+option, row)
			if err != nil {
				return nil, err
			}
			w.upgrades[tsid][option] = spot
		}
	}
	// Every street that has a shrine or may get one (an upgrade's, not built yet: rook.spot says).
	for tsid := range w.upgrades {
		if _, own := w.streets[tsid]; !own {
			for _, spot := range w.upgrades[tsid] {
				w.hubs[spot.hub] = append(w.hubs[spot.hub], tsid)
				break
			}
			w.order = append(w.order, tsid)
		}
	}
	for tsid, spot := range w.streets {
		w.hubs[spot.hub] = append(w.hubs[spot.hub], tsid)
		w.order = append(w.order, tsid)
	}
	for _, list := range w.hubs {
		sort.Strings(list)
	}
	sort.Strings(w.order)
	for _, id := range file.Refused {
		w.refused[id] = true
	}
	return w, nil
}

var rookData *rookWorld

// known is whether a street has a shrine or a street upgrade may give it one (the state file's streets).
func (w *rookWorld) known(tsid string) bool {
	_, own := w.streets[tsid]
	return own || w.upgrades[tsid] != nil
}

// spot is the street's shrine now, false when it has none (G960 left: rook.go did not know built
// upgrades). A built street upgrade (the projects module's "projects.upgrade", the game's
// js/street-jobs.js appliedUpgrade) plans the street from upgradeEcologyEntry, which can give it a
// shrine or another Giant's (Sylvan Grove's Piggy & Patch Place: a Shrine to Tii), as game.js
// streetShrineGiant reads it; so the Rook may come, the shrine stands there and its Giant's emblem
// does the 250 damage. Otherwise the street's own, as objects_upgrades.go lays out its objects.
func (m *rook) spot(tsid string) (rookSpot, bool) {
	if ups := m.w.upgrades[tsid]; ups != nil {
		if fn, _ := m.h.ProvidedLocked("projects.upgrade").(func(string) string); fn != nil {
			if s, ok := ups[fn(tsid)]; ok {
				return s, true
			}
		}
	}
	s, ok := m.w.streets[tsid]
	return s, ok
}

func init() {
	w, err := loadRookWorld(rookJSON)
	if err != nil {
		panic("realtime: data/rook.json: " + err.Error())
	}
	rookData = w
	modules = append(modules, newRook)
}

// ---------------------------------------------------------------------------
// State
// ---------------------------------------------------------------------------

type rookOrb struct {
	by      int64
	name    string
	joiners []int64
	fireAt  time.Time
	stop    func() bool
}

type rookPrime struct {
	by    int64
	name  string
	bonus float64
	until time.Time
	total int
	stop  func() bool
}

type rookAttack struct {
	street     string
	phase      string
	angry      string
	health     int
	maxHealth  int
	stun       int
	maxStun    int
	crowd      int
	failures   int
	wingBeats  int
	warnings   int
	clockAt    time.Time // the phase's next turn, for clients' clocks
	wingAt     time.Time
	timers     map[string]*rookTimer
	marked     map[int64]bool // who the next wave can knock down (rook_waves.go, rook_wrath)
	love       rookLove       // the hug or kiss window of this stun (rook_waves.go)
	orbs       map[int64]*rookOrb
	inOrb      map[int64]int64 // player -> the initiator of the orb they are in
	primed     *rookPrime
	attackers  map[int64]int // strike damage per player (completeAttack 290-298)
	lastStrike map[int64]time.Time
	rests      bool      // the schedule started it: whoever meets it rests rookPlayerRest (rook_dev starts do not)
	arrivedAt  time.Time // the Rook arrived (arrive): the alerts' since (rook_alert.go)

	actedAt  map[int64]time.Time // when each player last did something in the fight (rook_away.go)
	awayTold []int64             // who the street was last told is away
}

// rookTimer is one named timer of an attack; a fired timer runs only while it is still the one named.
type rookTimer struct{ stop func() bool }

type rookedThing struct {
	class   string
	healers []int64
	// reviving: doses in progress, each until its hold runs out (include/rook.js startRevive 128-133
	// in_progress, canRevive 359-375 counts them with the successful ones).
	reviving map[int64]time.Time
}

// rookReviveHold is how long a started dose counts without landing: the source's 10 s
// (getReviveEffects seconds 10) and slack for the landing frame (ours).
const rookReviveHold = 15 * time.Second

// busy is who is giving a dose now (not yet landed), oldest first; expired ones are dropped.
func (r *rookedThing) busy(now time.Time) []int64 {
	out := []int64{}
	for id, until := range r.reviving {
		if !until.After(now) || slices.Contains(r.healers, id) {
			delete(r.reviving, id)
			continue
		}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

type rookStreet struct {
	attack    *rookAttack
	rooked    map[string]*rookedThing
	keys      map[string]string   // key -> class, as clients report them
	objs      map[string]string   // key -> the shared tree it is (objects.go id), as clients pair them
	down      map[int64]*rookDown // players knocked down here (rook_waves.go)
	restUntil time.Time
}

type rook struct {
	h       *Hub
	w       *rookWorld
	roll    func() float64
	dev     bool
	streets map[string]*rookStreet
	last    map[string]string // hub -> its last street (newLocation 50: never the last location again)
	limits  map[int64]*objBucket
	path    string              // the state file (rook_persist.go); "": memory only
	met     map[int64]time.Time // player (user id) -> resting from the Rook until (rookPlayerRest)
	// The world's one schedule (Austin 2026-11-04, header): the next scheduled attack may not start
	// before next (kept in the state file); timer is its one timer, arrived when each player came
	// onto their street (rookSettle).
	next    time.Time
	timer   *rookTimer
	arrived map[int64]time.Time
	// A Rook Balm's full revive uses one of the balm's charges through the site's ledger first
	// (G335 slice 5, objects_uses.go); balming holds the rooked thing while it waits.
	uses    *useAsker
	balming map[string]bool // street + "|" + key
	// alertSig is the attacks under way last told to everyone (rook_alert.go alertChanged).
	alertSig string
	// aware: players whose game knows being knocked down (rook_sync "w", rook_waves.go).
	aware map[int64]bool
}

func newRook(h *Hub) Module {
	m := &rook{h: h, w: rookData, roll: rand.Float64, dev: os.Getenv("GRODDLE_ROOK_DEV") == "1",
		streets: map[string]*rookStreet{}, last: map[string]string{}, limits: map[int64]*objBucket{}, balming: map[string]bool{},
		met: map[int64]time.Time{}, arrived: map[int64]time.Time{}, aware: map[int64]bool{}}
	m.uses = newUseAsker(h, "rook: Rook Balm")
	if m.dev {
		log.Printf("rook: GRODDLE_ROOK_DEV=1, rook_dev messages are on (QA only)")
	}
	if m.path = statePath(rookFileForTest, rookFileFlag, "realtime-rook.json"); m.path != "" {
		if err := m.load(); err != nil {
			log.Printf("rook %s: %v (rooked things are kept in memory only)", m.path, err)
			m.path = ""
		}
	}
	// No time kept (a state file from before the daily rule, none yet, or memory only): the day
	// counts from now, so a deploy brings no Rook straight away. A time past a day away is a bad
	// clock: a day from now too.
	if now := h.Now(); m.next.IsZero() || m.next.After(now.Add(rookDaily)) {
		m.next = now.Add(rookDaily)
		m.save()
	}
	return m
}

func (m *rook) Register(r *Registry) {
	r.Handle("rook_sync", m.handleSync)
	r.Handle("rook_orb", m.handleOrb)
	r.Handle("rook_orb_join", m.handleOrbJoin)
	r.Handle("rook_prime", m.handlePrime)
	r.Handle("rook_strike", m.handleStrike)
	r.Handle("rook_revive", m.handleRevive)
	r.Handle("rook_revive_start", m.handleReviveStart)
	r.Handle("rook_revive_stop", m.handleReviveStop)
	r.Handle("rook_hug", m.handleHug)   // rook_waves.go
	r.Handle("rook_help", m.handleHelp) // rook_waves.go
	r.Handle("rook_dev", m.handleDev)
	r.Handle("rook_attacks", m.handleAttacks) // rook_alert.go
	r.OnJoin(m.joined)
	r.OnLeave(m.left)
	r.OnDisconnect(func(cl *Client) { delete(m.limits, cl.ID()); delete(m.arrived, cl.ID()); delete(m.aware, cl.ID()) })
	r.OnShutdown(func() { m.save() }) // rook_persist.go
	r.Provide("rook.treeRooked", m.treeRooked)
	r.Provide("rook.thingRooked", m.thingRooked)
	r.Provide("rook.unrook", m.unrook)
	r.Provide("rook.self", m)            // the console's calls (rook_admin.go)
	r.Provide("rook.recount", m.recount) // rook_away.go
}

// treeRooked is whether the shared tree id on a street is rooked now (objects.go asks before a harvest).
func (m *rook) treeRooked(street, id string) bool {
	s := m.streets[street]
	if s == nil {
		return false
	}
	for key, obj := range s.objs {
		if obj == id && s.rooked[key] != nil {
			return true
		}
	}
	return false
}

// thingRooked is whether the thing a key names on a street is rooked now (objects.go asks for a shared
// Chicken or Butterfly, whose path stops while it is: objects_creatures.go rookHoldCreature).
func (m *rook) thingRooked(street, key string) bool {
	s := m.streets[street]
	return s != nil && s.rooked[key] != nil
}

// unrook is a Patch tree gone (patches_trees.go: it died): its key is rooked no more, so a tree grown
// in the plot later starts clean. Everyone on the street hears the rooked things as they stand.
func (m *rook) unrook(street, key string) {
	s := m.streets[street]
	if s == nil || s.rooked[key] == nil {
		return
	}
	delete(s.rooked, key)
	m.save()
	m.broadcast(street, map[string]any{"type": "unrooked", "key": key})
	m.tidy(street)
}

// rookCreatureKinds is the street objects' kind for each animal class the Rook stops for everyone.
var rookCreatureKinds = map[string]string{
	"npc_chicken":       "chicken",
	"npc_butterfly":     "butterfly",
	"npc_piggy":         "pig",   // js/street-objects.js pigId
	"npc_kitty_chicken": "kitty", // G593: heli-kitties-feature kittyKey
}

// rookCreature tells the shared street objects a Chicken, Butterfly, Piggy or Heli Kitty was rooked or
// revived, so it lies where it was struck for everyone and goes on from there (objects_creatures.go
// rookCreature).
func (m *rook) rookCreature(street, key string) {
	sm := rookKeyRe.FindStringSubmatch(key)
	if sm == nil {
		return
	}
	kind := rookCreatureKinds[sm[1]]
	if kind == "" {
		return
	}
	if fn, ok := m.h.ProvidedLocked("objects.rookCreature").(func(string, string) bool); ok {
		fn(street, kind+":"+sm[2])
	}
}

func (m *rook) allow(cl *Client) bool {
	now := m.h.Now()
	b := m.limits[cl.ID()]
	if b == nil {
		b = &objBucket{tokens: rookBurst, at: now}
		m.limits[cl.ID()] = b
	}
	b.tokens = math.Min(rookBurst, b.tokens+now.Sub(b.at).Seconds()*rookEvery)
	b.at = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (m *rook) street(tsid string) *rookStreet {
	s := m.streets[tsid]
	if s == nil {
		s = &rookStreet{rooked: map[string]*rookedThing{}, keys: map[string]string{}, objs: map[string]string{}, down: map[int64]*rookDown{}}
		m.streets[tsid] = s
	}
	return s
}

// tidy forgets a street with nothing left to remember.
func (m *rook) tidy(tsid string) {
	s := m.streets[tsid]
	if s != nil && s.attack == nil && len(s.rooked) == 0 && !s.restUntil.After(m.h.Now()) && len(m.h.StreetLocked(tsid)) == 0 {
		delete(m.streets, tsid)
	}
}

func (m *rook) here(cl *Client) (*rookStreet, *rookAttack) {
	s := m.streets[cl.Street()]
	if s == nil {
		return nil, nil
	}
	return s, s.attack
}

func (m *rook) no(cl *Client, what, code, message string) {
	m.h.SendLocked(cl, map[string]any{"t": "rook_no", "what": what, "code": code, "message": message})
}

func (m *rook) you(cl *Client, why string, fields map[string]any) {
	msg := map[string]any{"t": "rook_you", "why": why, "street": cl.Street()}
	for k, v := range fields {
		msg[k] = v
	}
	m.h.SendLocked(cl, msg)
}

func (m *rook) youID(id int64, street, why string, fields map[string]any) {
	if cl := m.h.ClientLocked(id); cl != nil && cl.Street() == street {
		m.you(cl, why, fields)
	}
}

func rookMsLeft(now, t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return max(1, t.Sub(now).Milliseconds())
}

func (m *rook) attackState(a *rookAttack) map[string]any {
	if a == nil {
		return nil
	}
	now := m.h.Now()
	orbs := make([]map[string]any, 0, len(a.orbs))
	for _, o := range a.orbs {
		j := append([]int64{}, o.joiners...)
		orbs = append(orbs, map[string]any{"by": o.by, "name": o.name, "joiners": j, "in": rookMsLeft(now, o.fireAt)})
	}
	sort.Slice(orbs, func(i, j int) bool { return orbs[i]["by"].(int64) < orbs[j]["by"].(int64) })
	var primed any
	if p := a.primed; p != nil {
		primed = map[string]any{"by": p.by, "name": p.name, "in": rookMsLeft(now, p.until)}
	}
	spot, _ := m.spot(a.street)
	return map[string]any{
		"phase": a.phase, "angry": a.angry, "health": a.health, "maxHealth": a.maxHealth,
		"stun": min(a.stun, a.maxStun), "maxStun": a.maxStun, "crowd": a.crowd, "wingBeats": a.wingBeats,
		"clock": rookMsLeft(now, a.clockAt), "orbs": orbs, "primed": primed,
		"shrine": map[string]any{"x": spot.x, "y": spot.y, "giant": spot.giant},
		"window": a.love.state(now), "held": a.love.held.Milliseconds(),
		"away": m.away(a),
	}
}

func (m *rook) rookedState(s *rookStreet) map[string]any {
	out := map[string]any{}
	if s == nil {
		return out
	}
	for key, r := range s.rooked {
		out[key] = map[string]any{"class": r.class, "doses": len(r.healers), "by": append([]int64{}, r.healers...), "busy": r.busy(m.h.Now())}
	}
	return out
}

func (m *rook) message(tsid string, ev map[string]any) map[string]any {
	s := m.streets[tsid]
	var a *rookAttack
	if s != nil {
		a = s.attack
	}
	msg := map[string]any{"t": "rook", "street": tsid, "attack": m.attackState(a), "rooked": m.rookedState(s), "down": m.downState(s)}
	if ev != nil {
		msg["ev"] = ev
	}
	return msg
}

func (m *rook) broadcast(tsid string, ev map[string]any) {
	msg := m.message(tsid, ev)
	if at, _ := msg["attack"].(map[string]any); at != nil {
		m.streets[tsid].attack.awayTold = at["away"].([]int64)
	}
	m.h.BroadcastStreetLocked(tsid, msg, 0)
	m.alertChanged() // every change to an attack goes by here: the Butlers' list (rook_alert.go)
}

// ---------------------------------------------------------------------------
// Timers
// ---------------------------------------------------------------------------

// after runs fn under the lock in d, as long as a is still the street's attack.
func (m *rook) after(a *rookAttack, name string, d time.Duration, fn func()) {
	m.cancel(a, name)
	t := &rookTimer{}
	a.timers[name] = t
	t.stop = m.h.After(d, func() {
		s := m.streets[a.street]
		if s == nil || s.attack != a || a.timers[name] != t {
			return
		}
		delete(a.timers, name)
		fn()
	})
}

func (m *rook) cancel(a *rookAttack, name string) {
	if t := a.timers[name]; t != nil {
		t.stop()
		delete(a.timers, name)
	}
}

// scheduleWingBeat is rook_attack.js 168-184: a sooner wing beat replaces a later one.
func (m *rook) scheduleWingBeat(a *rookAttack, d time.Duration) {
	at := m.h.Now().Add(d)
	if a.timers["wing"] != nil && !at.Before(a.wingAt) {
		return
	}
	a.wingAt = at
	m.after(a, "wing", d, func() { m.wingBeat(a) })
}

func (m *rook) cancelWingBeat(a *rookAttack) {
	m.cancel(a, "wing")
	a.wingAt = time.Time{}
}

// ---------------------------------------------------------------------------
// Schedule (groups/rook_attack.js setAttackTimer 79-97, newLocation 30-66): one for the whole
// world, a day between scheduled attacks (Austin 2026-11-04, header)
// ---------------------------------------------------------------------------

// arm keeps the world's one schedule timer: before m.next it waits for m.next; after it, once
// someone is on a rookable street, it fires a random rookDelayMin to rookDelayMax later. With
// nobody on a rookable street nothing is armed: the next arrival (joined) arms it.
func (m *rook) arm() {
	if m.timer != nil {
		return
	}
	now := m.h.Now()
	wait := m.next.Sub(now)
	due := wait <= 0
	if due {
		if !m.anyoneOut() {
			return
		}
		wait = rookDelayMin + time.Duration(m.roll()*float64(rookDelayMax-rookDelayMin))
	}
	t := &rookTimer{}
	m.timer = t
	t.stop = m.h.After(wait, func() {
		if m.timer != t {
			return
		}
		m.timer = nil
		if due {
			m.fire()
		} else {
			m.arm()
		}
	})
}

// anyoneOut is whether anyone is on a rookable street.
func (m *rook) anyoneOut() bool {
	for _, tsid := range m.w.order {
		if _, ok := m.spot(tsid); ok && len(m.h.StreetLocked(tsid)) > 0 {
			return true
		}
	}
	return false
}

// fire picks a street for the day's attack among every hub's streets that qualify now, or tries
// again a few minutes on.
func (m *rook) fire() {
	now := m.h.Now()
	if now.Before(m.next) {
		m.arm()
		return
	}
	var candidates []string
	for _, tsid := range m.w.order {
		if len(m.h.StreetLocked(tsid)) == 0 {
			continue
		}
		spot, ok := m.spot(tsid)
		if !ok {
			continue
		}
		s := m.streets[tsid]
		if s != nil && (s.attack != nil || s.restUntil.After(now)) {
			continue
		}
		if tsid == m.last[spot.hub] || !m.anyFresh(tsid, now) {
			continue
		}
		candidates = append(candidates, tsid)
	}
	if len(candidates) == 0 {
		m.arm() // nobody settled and fresh yet: a few minutes on (or, with nobody out, the next arrival)
		return
	}
	tsid := candidates[min(len(candidates)-1, int(m.roll()*float64(len(candidates))))]
	if a := m.start(tsid, true); a != nil {
		a.rests = true
		m.next = now.Add(rookDaily)
		m.meet(m.h.StreetLocked(tsid)...)
		m.save()
		log.Printf("rook: the day's attack on %s (%d there); the next may come from %s", tsid, len(m.h.StreetLocked(tsid)), m.next.UTC().Format(time.RFC3339))
	}
	m.arm()
}

// anyFresh is whether someone on the street is not resting from a Rook (rookPlayerRest) and has
// been on it rookSettle.
func (m *rook) anyFresh(tsid string, now time.Time) bool {
	for _, cl := range m.h.StreetLocked(tsid) {
		if !m.met[cl.ID()].After(now) && !m.arrived[cl.ID()].After(now.Add(-rookSettle)) {
			return true
		}
	}
	return false
}

// meet marks players as having met a Rook: they rest rookPlayerRest from now (never shortened),
// and the state file keeps it.
func (m *rook) meet(cls ...*Client) {
	until := m.h.Now().Add(rookPlayerRest)
	changed := false
	for _, cl := range cls {
		if until.After(m.met[cl.ID()]) {
			m.met[cl.ID()] = until
			changed = true
		}
	}
	if changed {
		m.save()
	}
}

// start begins an attack on a street (the herald first, unless herald is false).
func (m *rook) start(tsid string, herald bool) *rookAttack {
	s := m.street(tsid)
	if s.attack != nil {
		return nil
	}
	a := &rookAttack{street: tsid, timers: map[string]*rookTimer{}, orbs: map[int64]*rookOrb{}, inOrb: map[int64]int64{},
		attackers: map[int64]int{}, lastStrike: map[int64]time.Time{}, marked: map[int64]bool{}, actedAt: map[int64]time.Time{}}
	s.attack = a
	if m.dev {
		log.Printf("rook: attack on %s (herald %v, %d there)", tsid, herald, len(m.h.StreetLocked(tsid)))
	}
	spot, _ := m.spot(tsid)
	m.last[spot.hub] = tsid
	if !herald {
		m.arrive(a, nil)
		return a
	}
	a.phase = "herald"
	a.clockAt = m.h.Now().Add(rookHerald)
	m.after(a, "attack", rookHerald, func() { m.arrive(a, map[string]any{"type": "attack_start"}) })
	m.heraldWarning(a)
	return a
}

func (m *rook) heraldWarning(a *rookAttack) {
	a.warnings++
	m.broadcast(a.street, map[string]any{"type": "herald_warning", "n": a.warnings})
	if left := a.clockAt.Sub(m.h.Now()); left > rookHeraldWarn {
		m.after(a, "warn", rookHeraldWarn, func() { m.heraldWarning(a) })
	}
}

// arrive is startAttack 99-128: the Rook over the street in build_up, health at full.
func (m *rook) arrive(a *rookAttack, ev map[string]any) {
	m.cancel(a, "warn")
	a.crowd = m.fighters(a)
	a.maxHealth, a.maxStun = rookScale(a.crowd)
	a.health, a.stun, a.phase = a.maxHealth, 0, "build_up"
	a.arrivedAt = m.h.Now()
	m.scheduleWingBeat(a, rookWingBeat)
	a.clockAt = a.wingAt
	m.keepCount(a)
	if ev == nil {
		ev = map[string]any{"type": "attack_start"}
	}
	m.broadcast(a.street, ev)
}

// grow raises the Rook's strength when the crowd on its street grows (ours, header): someone arrives,
// or comes back from away.
func (m *rook) grow(a *rookAttack) {
	if a.phase != "build_up" && a.phase != "angry" && a.phase != "stunned" {
		return
	}
	n := m.fighters(a)
	if n <= a.crowd || a.crowd >= rookTunedCrowd {
		return
	}
	a.crowd = min(n, rookTunedCrowd)
	h, st := rookScale(a.crowd)
	a.health += h - a.maxHealth
	a.maxHealth = h
	a.maxStun = st
	if a.phase == "stunned" {
		a.stun = st
	}
}

// ---------------------------------------------------------------------------
// The attack's own turns
// ---------------------------------------------------------------------------

// stateChange is inc_rook.js rookStateChange 173-215: orbs fold, and on build_up or dead the
// shrines close (a primed one completes, shrines.js closeRookAttack 741-748).
func (m *rook) stateChange(a *rookAttack, state string) {
	for by := range a.orbs {
		m.dropOrb(a, by)
	}
	if state == "build_up" || state == "dead" {
		m.primeComplete(a)
	}
}

// wingBeat is doWingBeat 194-236 with rookWingBeat 248-278.
func (m *rook) wingBeat(a *rookAttack) {
	if a.phase != "build_up" && a.phase != "angry" {
		return
	}
	m.cancelWingBeat(a)
	m.scheduleWingBeat(a, rookWingBeat)
	m.stateChange(a, "build_up")
	s := m.streets[a.street]
	// Each rookable thing has the wave's chance (rookWaveChance; include/rook.js:35 gave every wave the
	// first one's 50%); one already rooked stays as it is.
	chance := rookWaveChance(a.wingBeats + 1)
	classes := m.things(s, a.street)
	keys := make([]string, 0, len(classes))
	for key := range classes {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	hit := []string{}
	for _, key := range keys {
		if s.rooked[key] != nil {
			continue
		}
		if m.roll() < chance {
			s.rooked[key] = &rookedThing{class: classes[key]}
			hit = append(hit, key)
			// A Patch tree: stripped for everyone (patches_trees.go rookTree).
			if sm := rookPatchKeyRe.FindStringSubmatch(key); sm != nil {
				if strip, ok := m.h.ProvidedLocked("patches.rookTree").(func(string, string) bool); ok {
					strip(a.street, sm[2])
				}
				continue
			}
			// A rooked tree loses its fruit and health for everyone (objects.go rookTree).
			if id := s.objs[key]; id != "" {
				if strip, ok := m.h.ProvidedLocked("objects.rookTree").(func(string, string) bool); ok {
					strip(a.street, id)
				}
			}
			// A rooked Chicken or Butterfly lies where it was struck, for everyone.
			m.rookCreature(a.street, key)
		}
	}
	if len(hit) > 0 {
		m.save()
	}
	a.stun, a.phase, a.angry, a.failures = 0, "build_up", "", 0
	m.cancel(a, "angry")
	a.wingBeats++
	// Every player there loses 20 energy and 20 mood (include/rook.js 15-21).
	for _, cl := range m.h.StreetLocked(a.street) {
		m.you(cl, "wing_beat", map[string]any{"energy": -rookWingEnergy, "mood": -rookWingMood})
	}
	ev := map[string]any{"type": "wing_beat", "n": a.wingBeats, "hit": hit}
	m.strikePlayers(a, chance, ev) // rook_waves.go: knocked down, or dizzy and slow
	if a.wingBeats >= rookMaxWingBeats {
		m.cancelWingBeat(a)
		a.phase = "departed"
		a.clockAt = m.h.Now().Add(rookDepartClear)
		m.broadcast(a.street, ev)
		m.departLocked(a, map[string]any{"type": "depart", "lost": true})
		return
	}
	a.clockAt = a.wingAt
	m.broadcast(a.street, ev)
}

// departLocked is the Rook flying off (ours, header): departed, then the clear in rookDepartClear.
// The third wing beat ends a fight this way, and so does an administrator (rook_admin.go).
func (m *rook) departLocked(a *rookAttack, ev map[string]any) {
	a.phase = "departed"
	a.clockAt = m.h.Now().Add(rookDepartClear)
	m.after(a, "clear", rookDepartClear, func() { m.clear(a) })
	m.broadcast(a.street, ev)
}

// angryOn is doAngry 396-403.
func (m *rook) angryOn(a *rookAttack) {
	a.phase, a.angry = "angry", "angry1"
	m.scheduleWingBeat(a, rookAngryWingBeat)
	a.clockAt = a.wingAt
	m.after(a, "angry", rookAngry2After, func() {
		if a.phase != "angry" {
			return
		}
		a.angry = "angry2"
		m.broadcast(a.street, map[string]any{"type": "angry2"})
		m.after(a, "angry", rookAngry3After, func() {
			if a.phase != "angry" {
				return
			}
			a.angry = "angry3" // "ATTACK IMMINENT!" (nextAngryState 389)
			m.broadcast(a.street, map[string]any{"type": "angry3"})
		})
	})
}

// stunnedOn is doStunned 405-416.
func (m *rook) stunnedOn(a *rookAttack) {
	a.phase, a.angry, a.stun = "stunned", "", a.maxStun
	m.cancelWingBeat(a)
	m.cancel(a, "angry")
	m.stateChange(a, "stunned")
	a.marked = map[int64]bool{} // stunned in time: nobody is a target any more
	a.clockAt = m.h.Now().Add(rookStunRecovery)
	m.armRecovery(a)
	m.loveSoon(a) // rook_waves.go: the hug or kiss window
}

// armRecovery runs the stun out at a.clockAt (hugs and kisses move it, rook_waves.go).
func (m *rook) armRecovery(a *rookAttack) {
	m.after(a, "recovery", a.clockAt.Sub(m.h.Now()), func() {
		// stunRecovery 466-473, plus our re-armed wing beat.
		a.phase, a.stun = "build_up", 0
		m.endLove(a)
		m.stateChange(a, "build_up")
		m.scheduleWingBeat(a, rookWingBeat)
		a.clockAt = a.wingAt
		m.broadcast(a.street, map[string]any{"type": "stun_recovery"})
	})
}

// clear is stopAttack 428-451 and rookClear 280-296: the street rests, the world's schedule goes on.
func (m *rook) clear(a *rookAttack) {
	s := m.streets[a.street]
	if s == nil || s.attack != a {
		return
	}
	for name := range a.timers {
		m.cancel(a, name)
	}
	defeated := a.phase == "dead"
	if m.dev {
		log.Printf("rook: %s clear (defeated %v, wing beats %d, health %d/%d)", a.street, defeated, a.wingBeats, a.health, a.maxHealth)
	}
	s.attack = nil
	s.allUp() // rook_waves.go
	s.restUntil = m.h.Now().Add(rookStreetRest)
	m.save()
	m.broadcast(a.street, map[string]any{"type": "clear", "defeated": defeated})
	m.arm()
	m.tidy(a.street)
}

// ---------------------------------------------------------------------------
// Focusing Orbs (inc_rook.js addOrb 330-379, orbAddPlayer 583-619, doOrbAttack 684-812)
// ---------------------------------------------------------------------------

func rookCanStun(a *rookAttack) bool {
	return a != nil && (a.phase == "build_up" || a.phase == "angry")
}

func (m *rook) handleOrb(cl *Client, _ json.RawMessage) {
	if !m.allow(cl) {
		m.no(cl, "orb", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	_, a := m.here(cl)
	if m.isDown(cl, "orb") {
		return
	}
	if !rookCanStun(a) {
		m.no(cl, "orb", "wait", "You'll have to wait until the right time to unleash the awesome power of Martial Imagination.") // focusing_orb.js:585
		return
	}
	if _, in := a.inOrb[cl.ID()]; in {
		m.no(cl, "orb", "busy", "You are already focused on an orb.")
		return
	}
	if len(a.orbs) >= rookMaxOrbs {
		m.no(cl, "orb", "full", "Several people here are already trying to stun the Rook. Help them first!") // inc_rook.js:338
		return
	}
	o := &rookOrb{by: cl.ID(), name: cl.Name(), fireAt: m.h.Now().Add(rookOrbWindow)}
	a.orbs[o.by] = o
	a.inOrb[o.by] = o.by
	stop := m.h.After(rookOrbWindow, func() {
		if s := m.streets[a.street]; s == nil || s.attack != a || a.orbs[o.by] != o {
			return
		}
		m.fireOrb(a, o)
	})
	o.stop = stop
	m.you(cl, "orb_start", map[string]any{"energy": -rookStunEnergy})
	m.broadcast(a.street, map[string]any{"type": "orb_start", "by": o.by, "name": o.name})
}

func (m *rook) handleOrbJoin(cl *Client, frame json.RawMessage) {
	var msg struct {
		By int64 `json:"by"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.By < 1 {
		m.no(cl, "orb_join", "bad", "That orb message did not check out.")
		return
	}
	if !m.allow(cl) {
		m.no(cl, "orb_join", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	_, a := m.here(cl)
	if m.isDown(cl, "orb_join") {
		return
	}
	if a == nil || a.orbs[msg.By] == nil {
		m.no(cl, "orb_join", "gone", "That orb has already been released.")
		return
	}
	o := a.orbs[msg.By]
	// orbCanAddPlayer 576-581: not twice, not while in an orb of your own.
	if _, in := a.inOrb[cl.ID()]; in || msg.By == cl.ID() {
		m.no(cl, "orb_join", "busy", "You are already focused on an orb.")
		return
	}
	if len(o.joiners) >= rookOrbBreak {
		return
	}
	o.joiners = append(o.joiners, cl.ID())
	a.inOrb[cl.ID()] = o.by
	n := len(o.joiners)
	xp := 0
	if n < 8 {
		xp = rookJoinXp
	}
	m.you(cl, "orb_join", map[string]any{"energy": -rookJoinEnergy, "xp": xp, "by": o.by})
	m.broadcast(a.street, map[string]any{"type": "orb_join", "by": o.by, "id": cl.ID(), "name": cl.Name(), "count": n})
	if n >= rookOrbBreak {
		m.fireOrb(a, o) // pushed past the breaking point at once (600-603)
	}
}

// dropOrb is removeOrb 531-566: the orb and its players' focus are gone, nothing fires.
func (m *rook) dropOrb(a *rookAttack, by int64) {
	o := a.orbs[by]
	if o == nil {
		return
	}
	if o.stop != nil {
		o.stop()
	}
	delete(a.orbs, by)
	delete(a.inOrb, by)
	for _, id := range o.joiners {
		delete(a.inOrb, id)
	}
}

// rookStreetJoiners is ours (ticket 19, 2026-11-01): a player alone on the street fights the Rook
// as in solo (the game's js/rook-attack.js ROOK_SOLO): the street's un-rooked critters and trees
// and its shrine join the orb, at most rookOrbJoinMax. With others there the source rule stands:
// an orb is only as strong as the players who focus on it (doOrbAttack 684-812).
func (m *rook) rookStreetJoiners(a *rookAttack) int {
	s := m.streets[a.street]
	if s == nil {
		return 0
	}
	n := 0
	for key := range s.keys {
		if s.rooked[key] == nil {
			n++
		}
	}
	if _, ok := m.spot(a.street); ok {
		n++ // the street's shrine
	}
	return min(n, rookOrbJoinMax)
}

func (m *rook) fireOrb(a *rookAttack, o *rookOrb) {
	n := len(o.joiners)
	if n == 0 && m.fighters(a) <= 1 {
		n = m.rookStreetJoiners(a)
	}
	first := a.phase == "build_up" // doOrbAttack 691: FIRST STUN ATTEMPT!
	players := append([]int64{o.by}, o.joiners...)
	m.dropOrb(a, o.by)
	if n >= 1 {
		// inc_rook.js doOrbAttack 803-811: everyone who got in on the attack gets the Rook's Wrath.
		for _, id := range players {
			a.marked[id] = true
		}
	}
	if n >= 1 && n <= 8 {
		damage, xp := rookStun(n)
		m.youID(o.by, a.street, "stun_lead", map[string]any{"xp": xp})
		for _, id := range players {
			m.youID(id, a.street, "stun_assist", map[string]any{"xp": rookAssistXp, "damage": damage})
		}
		m.completeStun(a, o, n, damage, first)
		return
	}
	broke := n > 8
	for _, id := range players {
		m.youID(id, a.street, "stun_fail", map[string]any{"xp": rookFailXp, "mood": -rookFailMood, "broke": broke})
	}
	ev := map[string]any{"type": "stun_failed", "by": o.by, "name": o.name, "broke": broke, "first": first}
	if broke {
		// 807-808: a broken orb counts as a failed stun (it angers the Rook); a lone one does not.
		m.completeStun(a, o, n, 0, first)
		return
	}
	ev["text"] = rookStunText(o.name, 0, 0, a.stun, a.maxStun)
	m.broadcast(a.street, ev)
}

// stunText is completeStun 336-348.
func rookStunText(label string, assists, damage, stun, maxStun int) string {
	assist := ""
	if assists > 0 {
		assist = "and " + rookPlural(assists, "other", "others")
	}
	attempt := "attempted to stun the Rook, but failed."
	if damage > 0 {
		attempt = fmt.Sprintf("led an attack against the Rook, stunning it for %d points", damage)
	}
	text := strings.Join(strings.Fields(label+" "+assist+" "+attempt), " ")
	if damage > 0 {
		if stun < maxStun {
			text += fmt.Sprintf(". %d remaining to stun the Rook.", maxStun-stun)
		} else {
			text += ", stunning it."
		}
	}
	return text
}

func rookPlural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// completeStun is rook_attack.js 327-375 (the source waits a second in processAttacks; this does not).
func (m *rook) completeStun(a *rookAttack, o *rookOrb, assists, damage int, first bool) {
	if !rookCanStun(a) {
		return
	}
	a.stun += damage
	text := rookStunText(o.name, assists, damage, min(a.stun, a.maxStun), a.maxStun)
	stunned := false
	if a.stun >= a.maxStun {
		damage -= a.stun - a.maxStun
		stunned = true
	}
	ev := map[string]any{"type": "stun", "by": o.by, "name": o.name, "joiners": assists, "damage": damage, "stunned": stunned, "first": first, "text": text}
	if damage == 0 {
		ev["type"] = "stun_failed"
		ev["broke"] = true
	}
	if stunned {
		m.stunnedOn(a)
	} else if a.phase != "angry" {
		m.angryOn(a)
	}
	if damage == 0 {
		a.failures++
		if a.failures >= rookMaxFailures {
			m.scheduleWingBeat(a, rookFailWingBeat)
			if a.phase == "angry" {
				a.clockAt = a.wingAt
			}
		}
	}
	m.broadcast(a.street, ev)
}

// ---------------------------------------------------------------------------
// Shrines (items/include/shrines.js primeStart 881-925, primeComplete 927-958, launchAttack 1031-1102)
// ---------------------------------------------------------------------------

func rookCanStrike(a *rookAttack) bool { return a != nil && a.phase == "stunned" && a.health > 0 }

func (m *rook) atShrine(cl *Client) bool {
	spot, ok := m.spot(cl.Street())
	if !ok {
		return false
	}
	x, y := cl.Pos()
	return math.Abs(x-spot.x) <= rookReachX && math.Abs(y-spot.y) <= rookReachY
}

func (m *rook) handlePrime(cl *Client, frame json.RawMessage) {
	var msg struct {
		Bonus int `json:"bonus"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.Bonus < 0 || msg.Bonus > 2 {
		m.no(cl, "prime", "bad", "That shrine message did not check out.")
		return
	}
	if !m.allow(cl) {
		m.no(cl, "prime", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	if m.isDown(cl, "prime") {
		return
	}
	_, a := m.here(cl)
	if a == nil || a.phase == "herald" || a.phase == "dead" || a.phase == "departed" {
		m.no(cl, "prime", "not_rooked", "You can prime a shrine only in the presence of enemies of imagination.") // npc_shrine_*.js:197
		return
	}
	if !rookCanStrike(a) {
		m.no(cl, "prime", "not_stunned", "You must stun the Rook using your Focusing Orb before it is vulnerable to shrine attacks.") // :200
		return
	}
	if a.primed != nil {
		m.no(cl, "prime", "primed", "This shrine is already primed.")
		return
	}
	if !m.atShrine(cl) {
		m.no(cl, "prime", "far", "You need to be closer.")
		return
	}
	p := &rookPrime{by: cl.ID(), name: cl.Name(), bonus: []float64{0, 0.25, 0.5}[msg.Bonus], until: m.h.Now().Add(rookPrimeTime)}
	a.primed = p
	p.stop = m.h.After(rookPrimeTime, func() {
		if s := m.streets[a.street]; s == nil || s.attack != a || a.primed != p {
			return
		}
		m.primeComplete(a)
		m.broadcast(a.street, map[string]any{"type": "prime_end", "by": p.by})
	})
	m.you(cl, "prime", map[string]any{"energy": -rookPrimeEnergy})
	m.broadcast(a.street, map[string]any{"type": "primed", "by": p.by, "name": p.name})
}

// primeComplete pays the primer half the damage dealt through the shrine (937).
func (m *rook) primeComplete(a *rookAttack) {
	p := a.primed
	if p == nil {
		return
	}
	a.primed = nil
	if p.stop != nil {
		p.stop()
	}
	m.youID(p.by, a.street, "prime_done", map[string]any{"xp": int(math.Round(float64(p.total) / 2)), "damage": p.total})
}

// strikeDamage is launchAttack 1034-1046 with the primer's Shrine On bonus.
func (m *rook) strikeDamage(item string, count int, giant string, bonus float64) (int, bool, string) {
	emblem := item == "emblem_"+giant
	if !emblem && (m.w.refused[item] || strings.HasPrefix(item, "emblem_") || strings.HasPrefix(item, "bag_")) {
		return 0, false, "The shrine will not take that."
	}
	var damage int
	if emblem {
		damage = rookEmblemDamage * count
	} else {
		value := m.w.values[item]
		if value <= 0 {
			value = 1 // js/shrines.js donationValueFor's floor
		}
		damage = int(value * float64(count) * 0.1)
	}
	if damage > 0 && bonus > 0 {
		damage += int(math.Round(float64(damage) * bonus))
	}
	if damage <= 0 {
		return 0, emblem, "That offering is too small to hurt the Rook."
	}
	return damage, emblem, ""
}

func (m *rook) handleStrike(cl *Client, frame json.RawMessage) {
	var msg struct {
		Item  string `json:"item"`
		Count int    `json:"count"`
	}
	if json.Unmarshal(frame, &msg) != nil || !rookItemRe.MatchString(msg.Item) || msg.Count < 1 || msg.Count > rookMaxCount {
		m.no(cl, "strike", "bad", "That offering did not check out.")
		return
	}
	if !m.allow(cl) {
		m.no(cl, "strike", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	if m.isDown(cl, "strike") {
		return
	}
	_, a := m.here(cl)
	if a == nil || a.phase == "herald" || a.phase == "departed" || a.phase == "dead" {
		m.no(cl, "strike", "not_rooked", "There is no Rook here to strike.")
		return
	}
	if !rookCanStrike(a) {
		m.no(cl, "strike", "blocked", "Interference from the Rook is blocking donations.") // npc_shrine_*.js:338
		return
	}
	if a.primed == nil {
		m.no(cl, "strike", "not_primed", "This shrine must be primed in order to attack the Rook.") // :340
		return
	}
	if !m.atShrine(cl) {
		m.no(cl, "strike", "far", "You need to be closer.")
		return
	}
	now := m.h.Now()
	if last, ok := a.lastStrike[cl.ID()]; ok && now.Sub(last) < rookStrikeEvery {
		m.no(cl, "strike", "recharging", "The shrine is still recharging.")
		return
	}
	spot, _ := m.spot(a.street)
	damage, emblem, why := m.strikeDamage(msg.Item, msg.Count, spot.giant, a.primed.bonus)
	if why != "" {
		m.no(cl, "strike", "refused", why)
		return
	}
	a.lastStrike[cl.ID()] = now
	damage = min(damage, a.health) // 1048-1051
	a.primed.total += damage
	// completeAttack 281-325.
	a.health -= damage
	a.attackers[cl.ID()] += damage
	beam := 1 // shrine_laser_beam_1/2/3 (1061-1067)
	if emblem {
		beam = 3
	} else if damage >= 100 {
		beam = 2
	}
	text := fmt.Sprintf("%s attacked the Rook for %d damage. %d health remaining.", cl.Name(), damage, a.health)
	if a.health <= 0 {
		text = fmt.Sprintf("%s attacked the Rook for %d damage, defeating it.", cl.Name(), damage)
	}
	m.you(cl, "strike", map[string]any{"xp": damage, "damage": damage, "item": msg.Item, "count": msg.Count})
	m.broadcast(a.street, map[string]any{"type": "strike", "by": cl.ID(), "name": cl.Name(), "damage": damage, "beam": beam, "health": a.health, "text": text})
	if a.health <= 0 {
		m.defeat(a)
	}
}

// defeat is completeAttack 300-309 and rookStateChange('dead') 187-206.
func (m *rook) defeat(a *rookAttack) {
	a.health, a.phase, a.angry = 0, "dead", ""
	m.cancel(a, "recovery")
	m.endLove(a)
	m.cancelWingBeat(a)
	m.stateChange(a, "dead")
	// The XP is owed until each page saves it (owe.go, R3): a socket that dropped as the Rook fell, or
	// was replaced, still gets it. Who counts is who stood there at that moment, as completeAttack.
	at := strconv.FormatInt(m.h.Now().UnixMilli(), 10)
	for _, cl := range m.h.StreetLocked(a.street) {
		msg := map[string]any{"why": "defeat_witness", "street": a.street, "xp": rookWitnessXp}
		if dealt := a.attackers[cl.ID()]; dealt > 0 {
			msg = map[string]any{"why": "defeat_help", "street": a.street, "xp": dealt*2 + rookDefeatBaseXp, "damage": dealt}
		}
		m.h.OweLocked(cl.ID(), "rook_you", "defeat-"+a.street+"-"+at, msg)
	}
	a.clockAt = m.h.Now().Add(rookClearAfter)
	m.after(a, "clear", rookClearAfter, func() { m.clear(a) })
	m.broadcast(a.street, map[string]any{"type": "defeated"})
}

// ---------------------------------------------------------------------------
// Rooked things (items/include/rook.js startRevive 106-133, doReviveComplete 151-223)
// ---------------------------------------------------------------------------

func (m *rook) handleRevive(cl *Client, frame json.RawMessage) {
	var msg struct {
		Key  string `json:"key"`
		Balm bool   `json:"balm"`
		K    *int   `json:"k"` // the tube poured: its place among the player's Rook Balms in the pack (objects_uses.go copyOf)
	}
	if json.Unmarshal(frame, &msg) != nil || rookKeyClass(msg.Key) == "" {
		m.no(cl, "revive", "bad", "That revive did not check out.")
		return
	}
	if !m.allow(cl) {
		m.no(cl, "revive", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	if m.isDown(cl, "revive") {
		return
	}
	s := m.streets[cl.Street()]
	if s == nil || s.rooked[msg.Key] == nil {
		m.no(cl, "revive", "not_rooked", "That is not rooked any more.")
		return
	}
	r := s.rooked[msg.Key]
	hold := cl.Street() + "|" + msg.Key
	if m.balming[hold] {
		m.no(cl, "revive", "busy", rookTextBalming)
		return
	}
	if msg.Balm && m.uses.ledger != nil {
		// G335 slice 5: the balm is the ledger's to confirm and use (potion_rook_balm.js:25
		// points_capacity 5, tool_base use(1) at 570 and 631; the fifth pour consumes it).
		// Each tube keeps its own pours (2026-11-04): k names the one poured.
		street := cl.Street()
		m.balming[hold] = true
		m.uses.askCopy(cl, useBalm, 0, copyOf(msg.K), func(use map[string]any, code, message string) {
			delete(m.balming, hold)
			if code != "" {
				m.no(cl, "revive", code, message)
				return
			}
			s := m.streets[street]
			if s == nil || s.rooked[msg.Key] == nil {
				// Held while it waited, so only a clearing can have taken it: the charge is used all the same.
				log.Printf("rook: a balm on %s %s by %d was paid for, but it was no longer rooked", street, msg.Key, cl.ID())
				m.no(cl, "revive", "not_rooked", "That is not rooked any more.")
				return
			}
			m.revive(cl, street, s, msg.Key, true, use)
		})
		return
	}
	if !msg.Balm {
		// 112: one dose per player; canRevive 365-372: three at most.
		for _, id := range r.healers {
			if id == cl.ID() {
				m.no(cl, "revive", "done", rookReviveDone(r.class))
				return
			}
		}
		// canRevive 365-372: the successful and the ones in progress, three at most; this player's
		// own dose in progress is the one landing.
		if busy := r.busy(m.h.Now()); len(r.healers)+len(busy)-boolInt(slices.Contains(busy, cl.ID())) >= rookHealers {
			m.no(cl, "revive", "full", rookReviveFull(r.class))
			return
		}
	}
	m.revive(cl, cl.Street(), s, msg.Key, msg.Balm, nil)
}

// handleReviveStart is a dose's 10 s beginning (include/rook.js startRevive 111-134): refused when
// this player already gave one (112-121) or three are given or under way (canRevive 359-375);
// else it counts as in progress for everyone until it lands, is stopped or its hold runs out.
func (m *rook) handleReviveStart(cl *Client, frame json.RawMessage) {
	var msg struct {
		Key string `json:"key"`
	}
	if json.Unmarshal(frame, &msg) != nil || rookKeyClass(msg.Key) == "" {
		m.no(cl, "revive_start", "bad", "That revive did not check out.")
		return
	}
	if !m.allow(cl) {
		m.no(cl, "revive_start", "slow_down", "Slow down a little.")
		return
	}
	m.acted(cl)
	if m.isDown(cl, "revive_start") {
		return
	}
	street := cl.Street()
	s := m.streets[street]
	if s == nil || s.rooked[msg.Key] == nil {
		m.no(cl, "revive_start", "not_rooked", "That is not rooked any more.")
		return
	}
	r := s.rooked[msg.Key]
	if slices.Contains(r.healers, cl.ID()) {
		m.no(cl, "revive_start", "done", rookReviveDone(r.class))
		return
	}
	now := m.h.Now()
	busy := r.busy(now)
	if !slices.Contains(busy, cl.ID()) && len(r.healers)+len(busy) >= rookHealers {
		m.no(cl, "revive_start", "full", rookReviveFull(r.class))
		return
	}
	if r.reviving == nil {
		r.reviving = map[int64]time.Time{}
	}
	r.reviving[cl.ID()] = now.Add(rookReviveHold)
	m.broadcast(street, map[string]any{"type": "revive_start", "key": msg.Key, "by": cl.ID()})
	// When the hold runs out without a landing, the street hears the dose is no longer under way.
	key := msg.Key
	id := cl.ID()
	m.h.After(rookReviveHold+10*time.Millisecond, func() {
		s := m.streets[street]
		if s == nil || s.rooked[key] == nil {
			return
		}
		if until, ok := s.rooked[key].reviving[id]; ok && !until.After(m.h.Now()) {
			delete(s.rooked[key].reviving, id)
			m.broadcast(street, map[string]any{"type": "revive_stop", "key": key, "by": id})
		}
	})
}

// handleReviveStop is a dose cancelled before it landed (doReviveCancel 138-151).
func (m *rook) handleReviveStop(cl *Client, frame json.RawMessage) {
	var msg struct {
		Key string `json:"key"`
	}
	if json.Unmarshal(frame, &msg) != nil || rookKeyClass(msg.Key) == "" {
		return
	}
	street := cl.Street()
	s := m.streets[street]
	if s == nil || s.rooked[msg.Key] == nil {
		return
	}
	if _, ok := s.rooked[msg.Key].reviving[cl.ID()]; !ok {
		return
	}
	delete(s.rooked[msg.Key].reviving, cl.ID())
	m.broadcast(street, map[string]any{"type": "revive_stop", "key": msg.Key, "by": cl.ID()})
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// revive is one dose (or a balm's full revive) landing on a rooked thing; use is the ledger's word on
// the balm's charge (nil without a ledger, or for a dose).
func (m *rook) revive(cl *Client, street string, s *rookStreet, key string, balm bool, use map[string]any) {
	r := s.rooked[key]
	delete(r.reviving, cl.ID())
	r.healers = append(r.healers, cl.ID())
	doses := len(r.healers)
	done := balm || doses >= rookHealers
	xp := rookReviveXp
	if balm {
		xp += rookBalmXp
	}
	favor := 0
	if done {
		delete(s.rooked, key)
		xp += rookReviveFinal
		favor = rookReviveFavor
		doses = rookHealers
	}
	m.save()
	if done {
		// It goes on from where it lay (unRook 82-92, onRevived), for everyone.
		m.rookCreature(street, key)
	}
	you := map[string]any{"xp": xp, "energy": -rookReviveEnergy, "mood": -rookReviveMood, "favor": favor, "key": key, "doses": doses, "done": done, "balm": balm, "class": r.class}
	if use != nil {
		you["use"] = use
	}
	m.you(cl, "revive", you)
	m.broadcast(street, map[string]any{"type": "revive", "key": key, "by": cl.ID(), "name": cl.Name(), "doses": doses, "done": done, "balm": balm, "class": r.class})
	m.tidy(street)
}

// ---------------------------------------------------------------------------
// Sync, arrivals, departures, dev
// ---------------------------------------------------------------------------

func (m *rook) handleSync(cl *Client, frame json.RawMessage) {
	var msg struct {
		Keys []string          `json:"keys"`
		Objs map[string]string `json:"objs"` // key -> shared tree id (js/street-objects.js treeId)
		W    int               `json:"w"`    // 1: this game knows being knocked down (rook_waves.go)
	}
	if json.Unmarshal(frame, &msg) != nil || len(msg.Keys) > 64 || len(msg.Objs) > 64 {
		m.no(cl, "sync", "bad", "That rook message did not check out.")
		return
	}
	tsid := cl.Street()
	if tsid == "" || !m.allow(cl) {
		return
	}
	m.aware[cl.ID()] = msg.W >= 1
	_, rookable := m.spot(tsid)
	if rookable || m.streets[tsid] != nil {
		s := m.street(tsid)
		for _, key := range msg.Keys {
			sm := rookKeyRe.FindStringSubmatch(key)
			if sm == nil || !rookableClasses[sm[1]] || len(s.keys) >= rookMaxKeys {
				continue
			}
			s.keys[key] = sm[1]
		}
		// A key keeps the first tree it was paired with, and only one of its own class (objects.go says).
		treeClass, _ := m.h.ProvidedLocked("objects.treeClass").(func(string, string) string)
		for key, id := range msg.Objs {
			if treeClass == nil || s.keys[key] == "" || s.objs[key] != "" || treeClass(tsid, id) != s.keys[key] {
				continue
			}
			s.objs[key] = id
		}
	}
	snap := m.message(tsid, nil)
	snap["snap"] = true
	if !rookable {
		snap["none"] = true
	}
	m.h.SendLocked(cl, snap)
	m.tidy(tsid)
}

func (m *rook) joined(cl *Client) {
	tsid := cl.Street()
	if _, rookable := m.spot(tsid); !rookable {
		return
	}
	m.arrived[cl.ID()] = m.h.Now() // rookSettle
	m.arm()
	if s := m.streets[tsid]; s != nil && s.attack != nil {
		if s.attack.rests {
			m.meet(cl) // arriving while the Rook is out is meeting it (header)
		}
		m.recount(tsid)
	}
}

func (m *rook) left(cl *Client, tsid string) {
	s := m.streets[tsid]
	if s == nil {
		return
	}
	m.leftDown(cl, tsid, s) // rook_waves.go: leaving always ends a knock down
	// A dose in progress ends with its player leaving (checkConversations 330-346 cancels a healer gone).
	for key, r := range s.rooked {
		if _, ok := r.reviving[cl.ID()]; ok {
			delete(r.reviving, cl.ID())
			m.broadcast(tsid, map[string]any{"type": "revive_stop", "key": key, "by": cl.ID()})
		}
	}
	if a := s.attack; a != nil {
		// An orb's initiator who walks off takes the orb along, a joiner leaves it; a primer's shrine completes.
		if a.orbs[cl.ID()] != nil {
			m.dropOrb(a, cl.ID())
			m.broadcast(tsid, map[string]any{"type": "orb_cancel", "by": cl.ID()})
		} else if by, in := a.inOrb[cl.ID()]; in {
			// A joiner who walks off no longer focuses on the orb, so it fires without them (ours:
			// GSJS has no exit hook and doOrbAttack 695 counted a player wherever they had gone).
			if o := a.orbs[by]; o != nil {
				o.joiners = slices.DeleteFunc(o.joiners, func(id int64) bool { return id == cl.ID() })
				m.broadcast(tsid, map[string]any{"type": "orb_leave", "by": by, "id": cl.ID(), "count": len(o.joiners)})
			}
			delete(a.inOrb, cl.ID())
		}
		if a.primed != nil && a.primed.by == cl.ID() {
			p := a.primed
			m.primeComplete(a)
			m.broadcast(tsid, map[string]any{"type": "prime_end", "by": p.by})
		}
	}
	m.tidy(tsid)
}

// handleDev is main.js /rook_attack 2667-2675, /stun_rook 2681-2684 and a wing beat on demand, for QA.
func (m *rook) handleDev(cl *Client, frame json.RawMessage) {
	if !m.dev {
		m.h.ErrorLocked(cl, "bad_frame", "That message kind is not one the server knows.")
		return
	}
	var msg struct {
		Do string `json:"do"`
	}
	_ = json.Unmarshal(frame, &msg)
	tsid := cl.Street()
	if _, ok := m.spot(tsid); !ok {
		m.no(cl, "dev", "not_rookable", "Failed to Rook this location: Location cannot be rooked.")
		return
	}
	s := m.street(tsid)
	switch msg.Do {
	case "start", "attack":
		if s.attack != nil {
			m.no(cl, "dev", "rooked", "Failed to Rook this location: Location is already rooked.")
			return
		}
		m.start(tsid, msg.Do == "start")
	case "wingbeat":
		if s.attack == nil {
			return
		}
		m.wingBeat(s.attack)
	case "stun":
		if rookCanStun(s.attack) {
			m.completeStun(s.attack, &rookOrb{by: cl.ID(), name: cl.Name()}, 1, s.attack.maxStun, false)
		}
	case "mark": // the next wave can knock this player down, as after an orb
		if s.attack != nil {
			s.attack.marked[cl.ID()] = true
		}
	default:
		m.no(cl, "dev", "bad", "start, attack, wingbeat, stun or mark")
	}
}
