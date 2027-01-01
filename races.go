package main

// Races and games between real players (multiplayer phase 4): a Race Ticket
// challenges the street, the players who accept race each other in one
// private instance, and the server referees. First game: Grab 'Em Good
// (shared_instances.quoin_grab); the seven finish-line races (race) run on
// the same machinery.
//
// The rules are GameServerJS's ticket games:
//   - items/race_ticket.js verbs.activate 116-158: activating needs at least
//     one other player on the street ("You need at least one other player
//     here.", 121); the ticket is spent (150) and games_invite_create runs.
//   - players/inc_games.js games_invite_create 2387-2419: the street hears
//     "<name> is looking for a challenger for <game>." (2392), the
//     challenger waits ("Waiting for other players...", 60 s, 2396-2409).
//     games_invite_timeout 2421-2454: nobody came, "Not enough players
//     accepted your challenge. Try again later?" and the ticket back
//     (2448-2450). games_accept 2456-2477 and games_add_opponent 2496-2580:
//     min_players-1 opponents fill it ("Sorry, you were not quite fast
//     enough to join <name> for <game>.", 2467); full, everyone gets
//     "Starting <game> between <a> and <b> in 5 seconds!" (2530, pretty_list
//     common.js:765) and 5 s later (2559) games_invite_start 2597-2617 puts
//     them all in one new instance (shared_instance_manager.js
//     playerJoinInstance, force_uid).
//   - config_prod.js:1279-1287 shared_instances: quoin_grab and race are
//     min_players 2, max_players 2, can_retry false.
//   - groups/shared_instance_manager.js: on entering, the splash with Click
//     to Start, and games_auto_leave after 2 min unclicked (210, inc_games.js
//     2301-2306 "You were removed from the game due to inactivity.");
//     dismissOverlaysAndStart 231-342: "You must wait for more players
//     before this game can begin." (261), "is ready to play. Need N more."
//     (336) or "... Just waiting on a few more slackers to HIT THE START
//     BUTTON." (339); once can_start_game (instance.js 579-602: at least
//     min ready, nobody unready) "is ready to play. LET'S GO!" (278),
//     "YAY! THE GAME IS STARTING SOON." for 5 s (276, 308), then
//     startCountdown 646-689 (the 4000 ms 321_countdown) and startGame.
//   - groups/global_game.js quoin_grab_get_quoin 447-476: a grab scores one;
//     remaining = the instance's quoins less every score; the grabber wins
//     when their lead over everyone beats the quoins left, or the last one
//     is gone. race_set_winner 381-386: the first across the line wins.
//     playerLeft 797-828: a player leaving a running race or quoin grab
//     (logout too: instance.js player_logout 380-394) cancels it for
//     everyone, with no winner (inc_games.js games_end_quoin_grab 1587-1610:
//     the logo splash, no reward).
//   - items/quoin.js onPlayerCollision 156-310: in a game a quoin skips the
//     daily limit (159), pays its benefit times the grabber's multiplier
//     (161-174), still shards the Glitches within 300 px (165, 83-154: the
//     same rule as quoins.go) and never respawns (305).
//   - inc_games.js games_end_quoin_grab 1529-1600 / games_end_race 1330-1390:
//     the winner gets +50 iMG and +100 currants (achievements won), everyone
//     else nothing (achievements lost). Each client applies its own (the
//     save is the client's in this phase); the server says who won, and
//     credits the winner's 100 currants to the site's ledger (credits.go).
//   - A dead player (G334): items/race_ticket.js conditions 118-119 disable
//     the ticket (119: "You are too dead to be racing around."), and nobody
//     dead plays: games_invite_start's playerJoinInstance
//     (shared_instance_manager.js 565-577, inc_instances.js instances_enter
//     71-111) teleports them in, location.js onPlayerEnter 85-89 sends a
//     dead player straight back to Hell, and instance.js
//     player_exited_location 343-363 takes them out of the game
//     (playerLeavingInstance, playerLeft). The server reads a player on a
//     Naraka street (inNaraka) as dead: refused a challenge, and left out of
//     a game that fills while they croak. The source then left the live
//     racer alone in the instance until games_auto_leave; ours calls a game
//     left under min_players off at once, as for a racer gone offline, and
//     the ticket comes back to a challenger whose game never began.
//
// The ticket (G734): race_ticket.js:150 spends it at activation, so the site's
// ledger takes it (objects_uses.go, one whole item of the course's Ticket or
// a Race Ticket, raceTicket) before the street hears the challenge, and
// race_waiting carries "use" and "ticket" for the challenger's page to take it
// from the pack once by its op. A player the ledger holds none for is refused
// (why "no_item"); a challenge that never becomes a game gives it back as a
// credit (refundTicket, why "race"), which covers the page putting it back.
//
// Ours: a challenger may ask everybody online too, and then somebody on another street
// may take it (race_everybody.go); how many races are played is counted (race_log.go);
// an open challenge belongs to the street it was made on (leaving that
// street or going offline withdraws it, and the ticket comes back);
// accepting needs you on that street too; a member who drops has raceGrace
// to come back before it counts as leaving; before GO, anyone leaving calls
// the game off for the rest (in the source the others waited on, but nobody
// else can ever join a ticket instance), and when that was not the ticket
// holder's doing their ticket comes back (I1605, ticketBack); the countdown runs the full 4 s
// overlay (startCountdown starts the game at 3 s, 688, under a 4 s overlay;
// the remake's countdown shows READY? 3 2 1 GO over 4 s); a match ends by
// itself after raceMaxLife.
//
// Client to server:
//
//	{"t":"race_challenge","course":"grab_em_good","ticket":"race_ticket"}  activated a ticket for that course (ticket: which; none: the course's own)
//	  … "everybody":true                             and ask everybody online too (race_everybody.go)
//	{"t":"race_accept","from":7}                    accept player 7's challenge
//	{"t":"race_ready","match":"…"}                  Click to Start
//	{"t":"race_grab","match":"…","i":3}             touched game quoin 3 (Grab 'Em Good)
//	{"t":"race_finish","match":"…"}                 touched the finish (a finish-line race)
//	{"t":"race_leave","match":"…"}                  Leave race / Leave the Game
//
// Server to client:
//
//	{"t":"race_challenged","from":{"id":7,"name":"Ada"},"course":"…","title":"…","text":"…","timeout":60,"got":0,"need":1[,"update":true]}
//	{"t":"race_unchallenged","from":7,"text":"…"}   that challenge is gone (filled, expired, withdrawn)
//	{"t":"race_waiting","from":7,"course":"…","title":"…","text":"Waiting for other players...","timeout":60,"got":0,"need":1}
//
// got and need are the challenge's count as crowns.go sends them (inc_requests.js 16-60, 227-244):
// need is min_players-1 and fixed, got is how many have accepted; the page draws "got/need joined"
// (glitch-client ActionRequestUI.as:91).
//	{"t":"race_failed","course":"…","text":"…","refund":true}   your challenge expired or was withdrawn
//	{"t":"race_refused","why":"alone|busy|full|gone|street|course|slow|dead|no_item|no_answer|slow_down","text":"…"}
//	{"t":"race_starting","course":"…","title":"…","text":"Starting … in 5 seconds!","in":5000,"players":[…]}
//	{"t":"race_match","match":"…","street":"RACE_…","course":"…","title":"…","game":"quoin_grab","kind":"quoins",
//	    "slot":0,"spawn":[x,y],"players":[{"id","name","slot"}],"total":71,"quoins":[[x,y]…] | "finish":[x,y],"autoLeave":120}
//	{"t":"race_ready_state","match":"…","ready":[7],"need":1,"text":"Ada is ready to play. Need 1 more."}
//	{"t":"race_soon","match":"…","in":5000,"text":"YAY! THE GAME IS STARTING SOON."}
//	{"t":"race_countdown","match":"…","in":4000}
//	{"t":"race_go","match":"…"}
//	{"t":"race_grabbed","match":"…","i":3,"id":7,"name":"Ada","x":0,"y":0,"base":10,"crowd":2,
//	    "scores":[{"id":7,"name":"Ada","score":1}],"remaining":70,"shards":[{"id":8,"x":0,"y":0,"pct":0.31}]}
//	{"t":"race_grab_refused","match":"…","i":3,"why":"gone|far|street|unknown|slow|state"}
//	{"t":"race_end","match":"…","winner":{"id":7,"name":"Ada"}|null,"why":"won|left|idle|timeout|short|restart","prize":true|false (a win: paid, or past the pair's daily count, prizes.go),
//	    "left":{"id":8,"name":"Bo"},"scores":[…],"remaining":0,"total":71,"oid":"race_end:…"}   owed to each racer still in it until owed_ack (owe.go)
//	  … "refund":true,"ticket":"race_ticket"          to the ticket's holder alone: it ended before GO and not through them (I1605)
//
// A shard's amount is max(round(base * the receiver's own multiplier * pct), 1)
// (quoin.js 107-118), worked out by the receiver as the rest of its rewards.

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

//go:embed data/races.json
var racesJSON []byte

const (
	raceInviteTimeout = 60 * time.Second        // inc_games.js 2398 prompt timeout 60, 2409 events_add 60
	raceStartDelay    = 5 * time.Second         // inc_games.js 2559 games_invite_start after 5*1000
	raceAutoLeave     = 2 * time.Minute         // shared_instance_manager.js:210 games_auto_leave
	raceSoon          = 5 * time.Second         // shared_instance_manager.js:276 startWithMinimumPlayers in 5
	raceCountdown     = 4000 * time.Millisecond // shared_instance_manager.js:674 the 4000 ms 321_countdown
	raceGrace         = 15 * time.Second        // ours: a dropped racer's time to come back
	raceMaxLife       = 30 * time.Minute        // ours
	raceLinger        = 5 * time.Minute         // ours: a finished match is forgotten after this
	raceQuoinBenefit  = 10                      // js/races.js QUOIN_GRAB_QUOIN: mood, benefit 10

	// races-feature.js quoinTick: a racer touches a game quoin when it is
	// within 40 px across and between 118 px above and 18 px below the
	// feet. Moves arrive at most every 100 ms, so some travel on top.
	raceQuoinReachX = 40.0
	raceQuoinAbove  = 118.0
	raceQuoinBelow  = 18.0
	raceSlack       = 120.0
	// races-feature.js raceTick: the finish is within 52 px across, from
	// 150 px above to 8 px below it.
	raceFinishReachX = 52.0
	raceFinishAbove  = 150.0
	raceFinishBelow  = 8.0

	raceGrabsPerSec = 8
	raceAsksBurst   = 6
	raceAsksEvery   = time.Second

	// M8: movement speed/bounds validation during running races (generous lag/jump slack).
	raceMaxSpeed   = 1400.0                 // px/s
	raceBurstSlack = 400.0                  // px burst slack for lag/jump arcs
	raceMinFinish  = 500 * time.Millisecond // minimum elapsed time from race_go before race_finish
)

// raceGame is one config_prod.js shared_instances row (1279-1287).
type raceGame struct {
	min, max int
	name     string
}

var raceGames = map[string]raceGame{
	"quoin_grab":   {min: 2, max: 2, name: "Grab 'Em Good"},
	"race":         {min: 2, max: 2, name: "Race"},
	"hogtie_piggy": {min: 2, max: 2, name: "The Great Hog Haul"}, // config_prod.js:1286
}

var (
	courseRe = regexp.MustCompile(`^[a-z_]{1,32}$`)
	matchRe  = regexp.MustCompile(`^[0-9a-f]{16}$`)
)

type raceCourse struct {
	Title  string       `json:"title"`
	Game   string       `json:"game"`
	Kind   string       `json:"kind"`
	Spawns [][2]float64 `json:"spawns"`
	Quoins [][2]float64 `json:"quoins"`
	Finish *[2]float64  `json:"finish"`
	// The Great Hog Haul (kind "pigs", hoghaul.go): the street the clients draw, the pen, the sacks and the Piggies.
	Home  string       `json:"street,omitempty"`
	Goal  int          `json:"goal,omitempty"`
	Pen   *[2]float64  `json:"pen,omitempty"`
	Baits [][2]float64 `json:"baits,omitempty"`
	Pigs  [][3]float64 `json:"pigs,omitempty"`
}

func parseRaceData(b []byte) (map[string]*raceCourse, error) {
	var raw struct {
		Courses map[string]*raceCourse `json:"courses"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	out := map[string]*raceCourse{}
	for id, c := range raw.Courses {
		if c == nil || len(c.Spawns) < 2 {
			continue
		}
		if _, ok := raceGames[c.Game]; !ok {
			continue
		}
		if (c.Kind == "quoins" && len(c.Quoins) > 0) || (c.Kind == "finish" && c.Finish != nil) {
			out[id] = c
		}
	}
	return out, nil
}

type raceRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// raceInvite is one open challenge (inc_games.js this.games_invite).
type raceInvite struct {
	from      raceRef
	course    string
	ticket    string         // the ticket class the challenge spent (raceTicket)
	use       map[string]any // the ledger's word on it (nil: no ledger, the client's word)
	street    string
	opponents []raceRef
	full      bool
	at        time.Time
	stop      func() bool
	everybody bool           // asked everybody online (race_everybody.go)
	far       map[int64]bool // who took it from another street
	unmet     bool           // nobody came in time (race_log.go)
}

type raceMember struct {
	raceRef
	slot      int
	ready     bool
	gone      bool
	autoLeave func() bool
	grace     func() bool
	validPos  bool
	validX    float64
	validY    float64
	validAt   time.Time
}

type raceMatch struct {
	id, street, courseID string
	course               *raceCourse
	game                 raceGame
	members              []*raceMember
	status               string // waiting, soon, countdown, running, done
	startedAt            time.Time
	taken                map[int]bool
	scores               map[int64]int
	timers               []func() bool
	life                 func() bool
	ticket               *raceInvite // the challenge whose ticket bought it, until GO or the end (I1605, ticketBack)
	madeAt               time.Time
	// The Great Hog Haul: what each racer carries ("bait", "pig"), and the sacks and Piggies gone.
	carry      map[int64]string
	baitsTaken map[int]bool
	pigsTaken  map[int]bool
}

// raceFate is what became of a player's own challenge, kept for a page that
// went away before it heard (G349): refund when it never became a game
// (inc_games.js games_invite_timeout 2448-2450), not when a match was made
// (race_ticket.js:150 spent the ticket at activation).
type raceFate struct {
	course string
	refund bool
	at     time.Time
}

type raceAsk struct {
	tokens float64
	at     time.Time
	window time.Time
	grabs  int
}

type races struct {
	h       *Hub
	courses map[string]*raceCourse
	invites map[int64]*raceInvite // by challenger
	joined  map[int64]int64       // opponent -> the challenger whose invite they accepted
	matches map[string]*raceMatch
	matchOf map[int64]*raceMatch
	asks    map[int64]*raceAsk
	fates   map[int64]raceFate
	newID   func() string
	uses    *useAsker // the tickets, through the site's ledger (objects_uses.go)
	calls   raceCalls // when everybody was last asked (race_everybody.go)
}

func init() { modules = append(modules, newRaces) }

func newRaces(h *Hub) Module {
	c, err := parseRaceData(racesJSON)
	if err != nil {
		panic("realtime: data/races.json: " + err.Error())
	}
	if hog, err := parseHogHaul(hogHaulJSON); err != nil {
		panic("realtime: data/hoghaul.json: " + err.Error())
	} else if hog != nil {
		c[hogHaulCourse] = hog
	}
	return newRacesWith(h, c)
}

func newRacesWith(h *Hub, courses map[string]*raceCourse) *races {
	return &races{
		h:       h,
		courses: courses,
		invites: map[int64]*raceInvite{},
		joined:  map[int64]int64{},
		matches: map[string]*raceMatch{},
		matchOf: map[int64]*raceMatch{},
		asks:    map[int64]*raceAsk{},
		fates:   map[int64]raceFate{},
		uses:    newUseAsker(h, "races: tickets"),
		calls:   raceCalls{by: map[int64]time.Time{}},
		newID: func() string {
			b := make([]byte, 8)
			rand.Read(b)
			return hex.EncodeToString(b)
		},
	}
}

func (m *races) Register(r *Registry) {
	r.Handle("race_challenge", m.challenge)
	r.Handle("race_accept", m.accept)
	r.Handle("race_ready", m.ready)
	r.Handle("race_grab", m.grab)
	r.Handle("race_finish", m.finish)
	r.Handle("race_leave", m.leave)
	r.OnRestart(func() {
		for from := range m.invites { // the ones that would start in the notice too
			m.withdraw(from, restartOffText)
		}
		// I1605: a race still waiting for Click to Start can't have one now (ready), so it is off too.
		for _, mt := range m.matches {
			if mt.status == "waiting" {
				m.end(mt, nil, "restart", nil)
			}
		}
	})
	r.Handle("race_pending", m.pending)
	r.Handle("race_bait", m.hogBait)
	r.Handle("race_pig", m.hogPig)
	r.Handle("race_pen", m.hogPen)
	r.OnJoin(m.onJoin)
	r.OnLeave(m.onLeave)
	r.OnDisconnect(m.onDisconnect)
	r.GateJoin(m.gate)
}

// gate keeps a match's instance to its racers: a RACE_ street is joined only by a member of the match
// that owns it (shared_instance_manager.js: an instance is entered only through its game's invite).
func (m *races) gate(cl *Client, street string) (bool, string, string) {
	if !strings.HasPrefix(street, "RACE_") {
		return true, "", ""
	}
	if mt := m.matchOf[cl.ID()]; mt != nil && mt.street == street {
		return true, "", ""
	}
	return false, "private_street", "That race is not yours."
}

// RaceStreet is the hub street a match's racers share: unguessable, so
// nobody outside the match stumbles in.
func raceStreet(id string) string { return "RACE_" + strings.ToUpper(id) }

func refOf(cl *Client) raceRef { return raceRef{ID: cl.ID(), Name: cl.Name()} }

func (m *races) allow(cl *Client) bool {
	a := m.asks[cl.ID()]
	now := m.h.Now()
	if a == nil {
		a = &raceAsk{tokens: raceAsksBurst, at: now}
		m.asks[cl.ID()] = a
	}
	a.tokens = math.Min(raceAsksBurst, a.tokens+now.Sub(a.at).Seconds()/raceAsksEvery.Seconds())
	a.at = now
	if a.tokens < 1 {
		return false
	}
	a.tokens--
	return true
}

func (m *races) refuse(cl *Client, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "race_refused", "why": why, "text": text})
}

func (m *races) busy(id int64) bool {
	if _, ok := m.invites[id]; ok {
		return true
	}
	if _, ok := m.joined[id]; ok {
		return true
	}
	return m.matchOf[id] != nil
}

func (m *races) title(courseID string) string {
	if c := m.courses[courseID]; c != nil {
		return c.Title
	}
	return "the race"
}

func (m *races) secondsLeft(inv *raceInvite) int {
	left := raceInviteTimeout - m.h.Now().Sub(inv.at)
	return int(math.Max(1, math.Ceil(left.Seconds())))
}

func (m *races) challengedMsg(inv *raceInvite) map[string]any {
	return map[string]any{
		"t": "race_challenged", "from": inv.from, "course": inv.course, "title": m.title(inv.course),
		"text":    inv.from.Name + " is looking for a challenger for " + m.title(inv.course) + ".",
		"timeout": m.secondsLeft(inv),
		"got":     len(inv.opponents), "need": m.need(inv),
	}
}

// need is the challenge's fixed count, min_players-1 (inc_games.js 2392).
func (m *races) need(inv *raceInvite) int { return raceGames[m.courses[inv.course].Game].min - 1 }

func (m *races) waitingMsg(inv *raceInvite) map[string]any {
	return map[string]any{"t": "race_waiting", "from": inv.from.ID, "course": inv.course, "title": m.title(inv.course),
		"text": "Waiting for other players...", "timeout": m.secondsLeft(inv), "got": len(inv.opponents), "need": m.need(inv)}
}

// count is updateActionRequest(null, got) (inc_requests.js 227-244) after games_add_opponent 2568 or
// games_remove_opponent 2592, as crowns.go count: the whole street hears the new got.
func (m *races) count(inv *raceInvite, skip int64) {
	in := map[int64]bool{skip: true}
	for _, id := range append([]int64{inv.from.ID}, refIDs(inv.opponents)...) {
		in[id] = true
		if oc := m.h.ClientLocked(id); oc != nil {
			m.h.SendLocked(oc, m.waitingMsg(inv))
		}
	}
	upd := m.challengedMsg(inv)
	upd["update"] = true
	for _, oc := range m.h.StreetLocked(inv.street) {
		if !in[oc.ID()] {
			m.h.SendLocked(oc, upd)
		}
	}
}

// —— Challenges ——

// raceTicket is the ticket class a challenge for course spends: the course's own Ticket, or a Race
// Ticket, which may roll any of them (js/races.js GENERIC_RACE_IDS). A page that names none spent the
// course's own.
func raceTicket(course, ticket string) (string, bool) {
	own := "race_ticket_" + course
	switch ticket {
	case "", own:
		return own, true
	case "race_ticket":
		return ticket, true
	}
	return "", false
}

func (m *races) challenge(cl *Client, frame json.RawMessage) {
	var msg struct {
		Course    string `json:"course"`
		Ticket    string `json:"ticket"`
		Everybody bool   `json:"everybody"`
	}
	if json.Unmarshal(frame, &msg) != nil || !courseRe.MatchString(msg.Course) || m.courses[msg.Course] == nil {
		m.refuse(cl, "course", "That race is not in this remake yet.")
		return
	}
	ticket, ok := raceTicket(msg.Course, msg.Ticket)
	if !ok {
		m.refuse(cl, "course", "That ticket is not for that race.")
		return
	}
	if !m.allow(cl) {
		m.refuse(cl, "slow", "Slow down a little.")
		return
	}
	street := cl.Street()
	if why, text := m.challengeBlock(cl, street, msg.Everybody); why != "" {
		m.refuse(cl, why, text)
		return
	}
	// race_ticket.js:150: activating spends the ticket. The site's ledger takes it first (objects_uses.go,
	// one whole item), so only a ticket the player holds opens a challenge; a refusal keeps it.
	m.uses.ask(cl, ticket, 1, func(use map[string]any, code, message string) {
		if code != "" {
			if cl.Online() {
				m.refuse(cl, code, message)
			}
			return
		}
		if why, text := m.challengeBlock(cl, street, msg.Everybody); why != "" || cl.Street() != street {
			// Moved, croaked or busy while the site answered: the ticket goes back, nothing happened.
			m.uses.giveBack(use, cl.ID())
			if cl.Online() {
				if why == "" {
					why, text = "street", "You cannot start a race from here."
				}
				m.refuse(cl, why, text)
			}
			return
		}
		m.open(cl, msg.Course, street, ticket, use, msg.Everybody)
	})
}

// inOtherGame reports whether cl is in a Game of Crowns or Math Mayhem match.
func (m *races) inOtherGame(cl *Client, street string) bool {
	if strings.HasPrefix(street, "CROWNS_") || strings.HasPrefix(street, "MAYHEM_") {
		return true
	}
	for _, game := range []string{"crowns.busy", "mayhem.busy"} {
		if in, _ := m.h.ProvidedLocked(game).(func(int64) bool); in != nil && in(cl.ID()) {
			return true
		}
	}
	return false
}

// challengeBlock is why cl can't challenge street now, or street and everybody online ("" when it can).
func (m *races) challengeBlock(cl *Client, street string, everybody bool) (string, string) {
	switch {
	case !cl.Online():
		return "gone", ""
	case m.h.restartHoldLocked() != "":
		return "restart", restartHoldText
	case m.busy(cl.ID()):
		return "busy", "You are already racing!"
	case inNaraka(street):
		return "dead", raceTooDead
	case m.inOtherGame(cl, street):
		return "busy", raceFarRacing
	case street == "" || strings.HasPrefix(street, "RACE_") || street == testerLabStreet || streetRefused[gStreet(street)] != "":
		return "street", "You cannot start a race from here."
	case everybody:
		return m.callBlock(cl)
	case len(m.h.StreetLocked(street)) <= 1:
		// race_ticket.js:121: num_keys(getActivePlayers()) <= 1.
		return "alone", "You need at least one other player here."
	}
	return "", ""
}

// open is games_invite_create (inc_games.js 2387-2419) once the ticket is spent: the street hears the
// challenge and the challenger waits, told what the ledger took (use).
func (m *races) open(cl *Client, course, street, ticket string, use map[string]any, everybody bool) {
	inv := &raceInvite{from: refOf(cl), course: course, street: street, ticket: ticket, use: use, at: m.h.Now(), everybody: everybody, far: map[int64]bool{}}
	m.invites[cl.ID()] = inv
	delete(m.fates, cl.ID()) // a new ticket: the last challenge's fate is told
	from := cl.ID()
	inv.stop = m.h.After(raceInviteTimeout, func() { m.expire(from, inv) })
	waiting := m.waitingMsg(inv)
	waiting["ticket"] = ticket
	if use != nil {
		waiting["use"] = use
	}
	if everybody {
		waiting["everybody"] = true
	}
	m.h.SendLocked(cl, waiting)
	m.h.BroadcastStreetLocked(street, m.challengedMsg(inv), cl.ID())
	if everybody {
		m.call(cl, inv)
	}
}

// refundTicket gives a challenge's ticket back to the challenger's ledger (inc_games.js
// games_invite_timeout 2448-2450): a credit the save may show, as the page puts it back in the pack on
// race_failed / race_ticket with refund. Nothing without a ledger spend (the page's word then).
func (m *races) refundTicket(inv *raceInvite) {
	if inv == nil || inv.use == nil || inv.ticket == "" {
		return
	}
	creditLocked(m.h, inv.from.ID, "race", creditItem(inv.ticket, 1))
	inv.use = nil
}

// ticketBack gives the ticket of a race that ends before GO back to its holder (I1605, ours: Glitch kept
// it, race_ticket.js:150) and says which ticket, once a match ("" for none). It stays spent when the end
// was the holder's doing: they left, are away from the arena (raceGrace running), or never clicked start
// in their two minutes. Otherwise a Race Ticket could be rolled until a favourite race came up.
//
// The fate stays "spent" (start): race_end, owed until the page saves it, is the one thing that hands the
// ticket over, and the ledger's credit is the receipt for it.
func (m *races) ticketBack(mt *raceMatch) (int64, string) {
	inv := mt.ticket
	mt.ticket = nil
	if inv == nil || (mt.status != "waiting" && mt.status != "soon" && mt.status != "countdown") {
		return 0, ""
	}
	mem := m.member(mt, inv.from.ID)
	if mem == nil || mem.gone || mem.grace != nil || (!mem.ready && m.h.Now().Sub(mt.madeAt) >= raceAutoLeave) {
		return 0, ""
	}
	m.refundTicket(inv)
	return inv.from.ID, inv.ticket
}

// expire is games_invite_timeout (inc_games.js 2421-2454).
func (m *races) expire(from int64, inv *raceInvite) {
	if m.invites[from] != inv || inv.full {
		return
	}
	inv.unmet = true
	m.withdraw(from, "Not enough players accepted your challenge. Try again later?")
}

// withdraw closes an open challenge and gives the challenger the ticket back.
func (m *races) withdraw(from int64, text string) {
	inv := m.invites[from]
	if inv == nil {
		return
	}
	delete(m.invites, from)
	if inv.stop != nil {
		inv.stop()
	}
	if inv.unmet {
		noteRaceLocked(m.h, "race", inv.course, "nobody")
	} else {
		noteRaceLocked(m.h, "race", inv.course, "off")
	}
	m.setFate(from, inv.course, true)
	m.refundTicket(inv)
	for _, o := range inv.opponents {
		delete(m.joined, o.ID)
		if oc := m.h.ClientLocked(o.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "race_failed", "course": inv.course, "text": inv.from.Name + " was looking for a challenger for " + m.title(inv.course) + ".", "refund": false})
		}
	}
	if cl := m.h.ClientLocked(from); cl != nil {
		m.h.SendLocked(cl, map[string]any{"t": "race_failed", "course": inv.course, "text": text, "refund": true})
	}
	m.h.BroadcastStreetLocked(inv.street, map[string]any{"t": "race_unchallenged", "from": from,
		"text": inv.from.Name + " was looking for a challenger for " + m.title(inv.course) + "."}, from)
}

func (m *races) accept(cl *Client, frame json.RawMessage) {
	var msg struct {
		From int64 `json:"from"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.From <= 0 || msg.From == cl.ID() {
		return
	}
	if !m.allow(cl) {
		m.refuse(cl, "slow", "Slow down a little.")
		return
	}
	inv := m.invites[msg.From]
	if inv == nil {
		m.refuse(cl, "gone", "That challenge is over.")
		return
	}
	title := m.title(inv.course)
	game := raceGames[m.courses[inv.course].Game]
	// inc_games.js 2462-2471, games_invite_is_full 2479-2494.
	if inv.full || len(inv.opponents) >= game.min-1 {
		m.refuse(cl, "full", "Sorry, you were not quite fast enough to join "+inv.from.Name+" for "+title+".")
		return
	}
	if m.busy(cl.ID()) {
		m.refuse(cl, "busy", "You are already racing!")
		return
	}
	if cl.Street() != inv.street {
		if !inv.everybody || blockedBetween(m.h, cl.ID(), msg.From) {
			m.refuse(cl, "street", "You need to be on the same street as "+inv.from.Name+".")
			return
		}
		// race_everybody.go: everybody was asked, so they may come from another ordinary street.
		if why, text := m.farBlock(cl); why != "" {
			m.refuse(cl, why, text)
			return
		}
		inv.far[cl.ID()] = true
	}
	inv.opponents = append(inv.opponents, refOf(cl))
	m.joined[cl.ID()] = msg.From
	if len(inv.opponents) < game.min-1 {
		// games_add_opponent 2568-2579: the accepter waits too, and the street hears the new count.
		m.count(inv, 0)
		return
	}
	// Full (2507-2559): the street's request closes and everyone starts in 5 s.
	inv.full = true
	if inv.stop != nil {
		inv.stop()
	}
	names := []string{inv.from.Name}
	for _, o := range inv.opponents {
		names = append(names, o.Name)
	}
	players := append([]raceRef{inv.from}, inv.opponents...)
	text := "Starting " + title + " between " + prettyList(names, " and ") /* common.js:765 pretty_list, party.go */ + " in 5 seconds!"
	m.h.BroadcastStreetLocked(inv.street, map[string]any{"t": "race_unchallenged", "from": inv.from.ID,
		"text": inv.from.Name + " was looking for a challenger for " + title + ". " + cl.Name() + " accepted."}, 0)
	for _, p := range players {
		if oc := m.h.ClientLocked(p.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "race_starting", "course": inv.course, "title": title, "text": text,
				"in": raceStartDelay.Milliseconds(), "players": players})
		}
	}
	from := inv.from.ID
	inv.stop = m.h.After(raceStartDelay, func() { m.start(from, inv) })
}

func refIDs(refs []raceRef) []int64 {
	out := make([]int64, len(refs))
	for i, r := range refs {
		out[i] = r.ID
	}
	return out
}

// —— Matches ——

// start is games_invite_start (inc_games.js 2597-2617): one new instance for them all.
func (m *races) start(from int64, inv *raceInvite) {
	if m.invites[from] != inv {
		return
	}
	delete(m.invites, from)
	for _, o := range inv.opponents {
		delete(m.joined, o.ID)
	}
	c := m.courses[inv.course]
	game := raceGames[c.Game]
	var here, dead []raceRef
	type raceDrop struct {
		ref  raceRef
		text string
	}
	var dropped []raceDrop
	for _, p := range append([]raceRef{inv.from}, inv.opponents...) {
		oc := m.h.ClientLocked(p.ID)
		if oc == nil || m.matchOf[p.ID] != nil {
			continue
		}
		st := oc.Street()
		// Croaked while the start ran: the teleport into the instance fails (see the header).
		if inNaraka(st) {
			dead = append(dead, p)
			continue
		}
		// Moved into Crowns, Mayhem, Testers' Lab, or a refused street while the start ran.
		if m.inOtherGame(oc, st) {
			dropped = append(dropped, raceDrop{ref: p, text: raceFarRacing})
			continue
		}
		if st == "" || strings.HasPrefix(st, "RACE_") || st == testerLabStreet || streetRefused[gStreet(st)] != "" {
			dropped = append(dropped, raceDrop{ref: p, text: raceFarQuiet})
			continue
		}
		// race_everybody.go: one who came from another street, and went somewhere a race can't take them from.
		if inv.far[p.ID] && st != inv.street {
			if why, text := m.farBlock(oc); why != "" {
				dropped = append(dropped, raceDrop{ref: p, text: text})
				continue
			}
		}
		if len(here) < game.max {
			here = append(here, p)
		}
	}
	made := len(here) >= game.min
	if !made {
		m.refundTicket(inv)
	}
	for _, p := range dead {
		if oc := m.h.ClientLocked(p.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "race_failed", "course": inv.course, "text": raceTooDead, "refund": p.ID == from && !made})
		}
	}
	for _, d := range dropped {
		if oc := m.h.ClientLocked(d.ref.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "race_failed", "course": inv.course, "text": d.text, "refund": d.ref.ID == from && !made})
		}
	}
	if !made {
		noteRaceLocked(m.h, "race", inv.course, "off")
		m.setFate(from, inv.course, true)
		for _, p := range here {
			if oc := m.h.ClientLocked(p.ID); oc != nil {
				m.h.SendLocked(oc, map[string]any{"t": "race_failed", "course": inv.course,
					"text": "Not enough players accepted your challenge. Try again later?", "refund": p.ID == from})
			}
		}
		return
	}
	id := m.newID()
	for m.matches[id] != nil || !matchRe.MatchString(id) {
		id = m.newID()
	}
	mt := &raceMatch{id: id, street: raceStreet(id), courseID: inv.course, course: c, game: game, status: "waiting",
		taken: map[int]bool{}, scores: map[int64]int{}, carry: map[int64]string{}, baitsTaken: map[int]bool{}, pigsTaken: map[int]bool{},
		ticket: inv, madeAt: m.h.Now()}
	m.matches[id] = mt
	// The ticket is spent: the challenge became a game (race_ticket.js:150). ticketBack may still return it.
	m.setFate(from, inv.course, false)
	if len(inv.far) > 0 {
		noteRaceLocked(m.h, "race", inv.course, "far")
	}
	for i, p := range here {
		mem := &raceMember{raceRef: p, slot: i}
		mt.members = append(mt.members, mem)
		mt.scores[p.ID] = 0
		m.matchOf[p.ID] = mt
		pid := p.ID
		mem.autoLeave = m.h.After(raceAutoLeave, func() { m.idle(mt, pid) })
	}
	mt.life = m.h.After(raceMaxLife, func() {
		if mt.status != "done" {
			m.end(mt, nil, "timeout", nil)
		}
	})
	players := make([]map[string]any, len(mt.members))
	for i, mem := range mt.members {
		players[i] = map[string]any{"id": mem.ID, "name": mem.Name, "slot": mem.slot}
	}
	for _, mem := range mt.members {
		oc := m.h.ClientLocked(mem.ID)
		if oc == nil {
			continue
		}
		msg := map[string]any{"t": "race_match", "match": id, "street": mt.street, "course": mt.courseID, "title": c.Title,
			"game": c.Game, "kind": c.Kind, "slot": mem.slot, "spawn": c.Spawns[mem.slot%len(c.Spawns)], "players": players,
			"autoLeave": int(raceAutoLeave.Seconds())}
		switch c.Kind {
		case "quoins":
			msg["total"] = len(c.Quoins)
			msg["quoins"] = c.Quoins
		case "pigs":
			hogMatchFields(c, msg)
		default:
			msg["finish"] = c.Finish
		}
		m.h.SendLocked(oc, msg)
	}
}

func (m *races) member(mt *raceMatch, id int64) *raceMember {
	for _, mem := range mt.members {
		if mem.ID == id {
			return mem
		}
	}
	return nil
}

// matchFor finds the caller's match from a frame's "match", or nil.
func (m *races) matchFor(cl *Client, id string) (*raceMatch, *raceMember) {
	mt := m.matchOf[cl.ID()]
	if mt == nil || mt.id != id {
		return nil, nil
	}
	mem := m.member(mt, cl.ID())
	if mem == nil || mem.gone {
		return nil, nil
	}
	return mt, mem
}

func (m *races) sendMatch(mt *raceMatch, msg map[string]any) {
	for _, mem := range mt.members {
		if mem.gone {
			continue
		}
		if oc := m.h.ClientLocked(mem.ID); oc != nil {
			m.h.SendLocked(oc, msg)
		}
	}
}

func (m *races) after(mt *raceMatch, d time.Duration, fn func()) {
	mt.timers = append(mt.timers, m.h.After(d, fn))
}

func (m *races) ready(cl *Client, frame json.RawMessage) {
	var msg struct {
		Match string `json:"match"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	mt, mem := m.matchFor(cl, msg.Match)
	if mt == nil || mt.status != "waiting" || mem.ready || cl.Street() != mt.street {
		return
	}
	if held := m.h.restartHoldLocked(); held != "" { // restart_notice.go
		m.refuse(cl, "restart", held)
		return
	}
	mem.ready = true
	if mem.autoLeave != nil {
		mem.autoLeave()
		mem.autoLeave = nil
	}
	ready, unready := []int64{}, 0
	for _, o := range mt.members {
		if o.gone {
			continue
		}
		if o.ready {
			ready = append(ready, o.ID)
		} else {
			unready++
		}
	}
	need := mt.game.min - len(ready)
	// instance.js can_start_game 579-602 and dismissOverlaysAndStart 273-341.
	if need <= 0 && unready == 0 {
		m.sendMatch(mt, map[string]any{"t": "race_ready_state", "match": mt.id, "ready": ready, "need": 0,
			"text": cl.Name() + " is ready to play. LET'S GO!"})
		mt.status = "soon"
		m.sendMatch(mt, map[string]any{"t": "race_soon", "match": mt.id, "in": raceSoon.Milliseconds(), "text": "YAY! THE GAME IS STARTING SOON."})
		m.after(mt, raceSoon, func() { m.countdown(mt) })
		return
	}
	text := cl.Name() + " is ready to play. Need " + itoa(need) + " more."
	if need <= 0 {
		text = cl.Name() + " is ready to play. Just waiting on a few more slackers to HIT THE START BUTTON."
	}
	m.sendMatch(mt, map[string]any{"t": "race_ready_state", "match": mt.id, "ready": ready, "need": need, "text": text})
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// countdown is startWithMinimumPlayers + startCountdown (shared_instance_manager.js 345-358, 646-689).
func (m *races) countdown(mt *raceMatch) {
	if mt.status != "soon" {
		return
	}
	live := 0
	for _, o := range mt.members {
		if !o.gone && o.ready {
			live++
		}
	}
	if live < mt.game.min {
		return
	}
	mt.status = "countdown"
	m.sendMatch(mt, map[string]any{"t": "race_countdown", "match": mt.id, "in": raceCountdown.Milliseconds()})
	m.after(mt, raceCountdown, func() {
		if mt.status != "countdown" {
			return
		}
		now := m.h.Now()
		mt.status = "running"
		mt.startedAt = now
		mt.ticket = nil // GO: the ticket bought its race
		for _, mem := range mt.members {
			if len(mt.course.Spawns) > 0 {
				sp := mt.course.Spawns[mem.slot%len(mt.course.Spawns)]
				mem.validX, mem.validY, mem.validAt, mem.validPos = sp[0], sp[1], now, true
			}
		}
		m.sendMatch(mt, map[string]any{"t": "race_go", "match": mt.id})
	})
}

func (m *races) allowGrab(cl *Client) bool {
	a := m.asks[cl.ID()]
	now := m.h.Now()
	if a == nil {
		a = &raceAsk{tokens: raceAsksBurst, at: now}
		m.asks[cl.ID()] = a
	}
	if now.Sub(a.window) >= time.Second {
		a.window, a.grabs = now, 0
	}
	a.grabs++
	return a.grabs <= raceGrabsPerSec
}

func (m *races) scoreRows(mt *raceMatch) []map[string]any {
	out := make([]map[string]any, 0, len(mt.members))
	for _, mem := range mt.members {
		out = append(out, map[string]any{"id": mem.ID, "name": mem.Name, "score": mt.scores[mem.ID]})
	}
	return out
}

func (m *races) remaining(mt *raceMatch) int {
	n := len(mt.course.Quoins)
	for _, s := range mt.scores {
		n -= s
	}
	return n
}

// validRacePos checks that (px, py) is reachable from mem's last valid position at <= raceMaxSpeed
// plus raceBurstSlack, and advances the anchor only when valid.
func (m *races) validRacePos(mt *raceMatch, mem *raceMember, px, py float64) bool {
	if math.IsNaN(px) || math.IsInf(px, 0) || math.IsNaN(py) || math.IsInf(py, 0) {
		return false
	}
	now := m.h.Now()
	if !mem.validPos {
		if len(mt.course.Spawns) > 0 {
			sp := mt.course.Spawns[mem.slot%len(mt.course.Spawns)]
			mem.validX, mem.validY, mem.validAt, mem.validPos = sp[0], sp[1], mt.startedAt, true
		} else {
			mem.validX, mem.validY, mem.validAt, mem.validPos = px, py, now, true
			return true
		}
	}
	dt := now.Sub(mem.validAt).Seconds()
	if dt < 0 {
		dt = 0
	}
	maxDist := raceBurstSlack + raceMaxSpeed*dt
	if math.Hypot(px-mem.validX, py-mem.validY) > maxDist {
		return false
	}
	mem.validX, mem.validY, mem.validAt = px, py, now
	return true
}

// minFinishTime is the minimum elapsed time after race_go before race_finish can be accepted.
func (m *races) minFinishTime(mt *raceMatch, mem *raceMember) time.Duration {
	minD := raceMinFinish
	if mt.course.Finish != nil && len(mt.course.Spawns) > 0 {
		sp := mt.course.Spawns[mem.slot%len(mt.course.Spawns)]
		f := *mt.course.Finish
		if need := math.Hypot(f[0]-sp[0], f[1]-sp[1]) - raceBurstSlack; need > 0 {
			if travel := time.Duration(need / raceMaxSpeed * float64(time.Second)); travel > minD {
				minD = travel
			}
		}
	}
	return minD
}

func (m *races) grab(cl *Client, frame json.RawMessage) {
	var msg struct {
		Match string `json:"match"`
		I     *int   `json:"i"`
	}
	if json.Unmarshal(frame, &msg) != nil || msg.I == nil {
		return
	}
	i := *msg.I
	refuse := func(why string) {
		m.h.SendLocked(cl, map[string]any{"t": "race_grab_refused", "match": msg.Match, "i": i, "why": why})
	}
	mt, mem := m.matchFor(cl, msg.Match)
	if mt == nil || mt.course.Kind != "quoins" || mt.status != "running" {
		refuse("state")
		return
	}
	if !m.allowGrab(cl) {
		refuse("slow")
		return
	}
	if cl.Street() != mt.street {
		refuse("street")
		return
	}
	if i < 0 || i >= len(mt.course.Quoins) {
		refuse("unknown")
		return
	}
	// quoin.js 157: if (!this.spawned) return; and 305: game quoins never come back.
	if mt.taken[i] {
		refuse("gone")
		return
	}
	q := mt.course.Quoins[i]
	px, py := cl.Pos()
	if math.Abs(px-q[0]) > raceQuoinReachX+raceSlack || q[1] < py-raceQuoinAbove-raceSlack || q[1] > py+raceQuoinBelow+raceSlack {
		refuse("far")
		return
	}
	if !m.validRacePos(mt, mem, px, py) {
		refuse("speed")
		return
	}
	mt.taken[i] = true
	mt.scores[cl.ID()]++
	shards, crowd := m.shards(mt, cl)
	remaining := m.remaining(mt)
	m.sendMatch(mt, map[string]any{"t": "race_grabbed", "match": mt.id, "i": i, "id": cl.ID(), "name": cl.Name(),
		"x": q[0], "y": q[1], "base": raceQuoinBenefit, "crowd": crowd, "scores": m.scoreRows(mt), "remaining": remaining, "shards": shards})
	// global_game.js quoin_grab_get_quoin 453-468.
	mine := mt.scores[cl.ID()]
	lead := 0
	for id, s := range mt.scores {
		if id != cl.ID() && mine-s > lead {
			lead = mine - s
		}
	}
	if lead > remaining || remaining == 0 {
		m.end(mt, &raceRef{ID: cl.ID(), Name: cl.Name()}, "won", nil)
	}
}

// shards: distributeQuoinShards (quoin.js 83-154) over the other racers,
// nearest first. Racers cannot follow anyone in a game; AFK is not tracked
// here (quoins.go has it for streets).
func (m *races) shards(mt *raceMatch, cl *Client) ([]map[string]any, int) {
	gx, gy := cl.Pos()
	type near struct {
		o    *Client
		dist float64
	}
	var in []near
	for _, mem := range mt.members {
		if mem.gone || mem.ID == cl.ID() {
			continue
		}
		o := m.h.ClientLocked(mem.ID)
		if o == nil || o.Street() != mt.street {
			continue
		}
		ox, oy := o.Pos()
		if d := math.Hypot(ox-gx, oy-gy); d <= shardRadius {
			in = append(in, near{o, d})
		}
	}
	sort.Slice(in, func(a, b int) bool {
		if in[a].dist != in[b].dist {
			return in[a].dist < in[b].dist
		}
		return in[a].o.ID() < in[b].o.ID()
	})
	out := []map[string]any{}
	for _, n := range in {
		ox, oy := n.o.Pos()
		out = append(out, map[string]any{"id": n.o.ID(), "x": ox, "y": oy, "pct": math.Round(shardPct(n.dist)*1000) / 1000})
	}
	return out, len(in) + 1
}

func (m *races) finish(cl *Client, frame json.RawMessage) {
	var msg struct {
		Match string `json:"match"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	mt, mem := m.matchFor(cl, msg.Match)
	if mt == nil || mt.course.Kind != "finish" || mt.status != "running" || cl.Street() != mt.street {
		return
	}
	f := *mt.course.Finish
	px, py := cl.Pos()
	if math.Abs(px-f[0]) > raceFinishReachX+raceSlack || py < f[1]-raceFinishAbove-raceSlack || py > f[1]+raceFinishBelow+raceSlack {
		m.h.SendLocked(cl, map[string]any{"t": "race_grab_refused", "match": mt.id, "i": -1, "why": "far"})
		return
	}
	if now := m.h.Now(); now.Sub(mt.startedAt) < m.minFinishTime(mt, mem) || !m.validRacePos(mt, mem, px, py) {
		m.h.SendLocked(cl, map[string]any{"t": "race_grab_refused", "match": mt.id, "i": -1, "why": "speed"})
		return
	}
	// global_game.js race_set_winner 381-386: the first across the line.
	m.end(mt, &raceRef{ID: cl.ID(), Name: cl.Name()}, "won", nil)
}

// end settles a match for everyone (global_game.js cancel 735-763 after a
// winner or a leaver; inc_games.js games_end_* pay the winner).
func (m *races) end(mt *raceMatch, winner *raceRef, why string, left *raceRef) {
	if mt.status == "done" {
		return
	}
	backTo, backTicket := m.ticketBack(mt)
	mt.status = "done"
	if winner != nil {
		noteRaceLocked(m.h, "race", mt.courseID, "won")
	} else {
		noteRaceLocked(m.h, "race", mt.courseID, "off")
	}
	for _, stop := range mt.timers {
		stop()
	}
	mt.timers = nil
	if mt.life != nil {
		mt.life()
	}
	for _, mem := range mt.members {
		if mem.autoLeave != nil {
			mem.autoLeave()
			mem.autoLeave = nil
		}
	}
	msg := map[string]any{"t": "race_end", "match": mt.id, "course": mt.courseID, "title": mt.course.Title, "winner": nil, "why": why, "scores": m.scoreRows(mt)}
	if winner != nil {
		msg["winner"] = *winner
	}
	if left != nil {
		msg["left"] = *left
	}
	if mt.course.Kind == "quoins" {
		msg["remaining"] = m.remaining(mt)
		msg["total"] = len(mt.course.Quoins)
	}
	// prizes.go: a pair's daily count of paid wins; past it the race still ends, it pays nothing.
	paid := false
	if winner != nil && why == "won" {
		var others []int64
		for _, mem := range mt.members {
			others = append(others, mem.ID)
		}
		paid = m.h.prizeLocked("race", winner.ID, others)
		msg["prize"] = paid
	}
	// Owed to every racer still in the game (owe.go, R3): one whose socket dropped (in raceGrace) or
	// was replaced hears the end on its next connect or join, so its page lets it leave the race's
	// street (the Hog Haul's travelGate) and the winner's page applies the prize.
	for _, mem := range mt.members {
		if !mem.gone {
			own := make(map[string]any, len(msg)+1)
			for k, v := range msg {
				own[k] = v
			}
			if backTicket != "" && mem.ID == backTo {
				own["refund"], own["ticket"] = true, backTicket
			}
			m.h.OweLocked(mem.ID, "race_end", mt.id, own)
		}
	}
	if paid {
		creditLocked(m.h, winner.ID, "race", tradeGoods{Currants: raceWinCurrants})
	}
	if left != nil {
		if oc := m.h.ClientLocked(left.ID); oc != nil {
			if mem := m.member(mt, left.ID); mem != nil && mem.gone {
				m.h.SendLocked(oc, msg)
			}
		}
	}
	mt.timers = append(mt.timers, m.h.After(raceLinger, func() { m.forget(mt) }))
}

func (m *races) forget(mt *raceMatch) {
	if m.matches[mt.id] != mt {
		return
	}
	for _, stop := range mt.timers {
		stop()
	}
	for _, mem := range mt.members {
		if mem.grace != nil {
			mem.grace()
		}
		if m.matchOf[mem.ID] == mt {
			delete(m.matchOf, mem.ID)
		}
	}
	delete(m.matches, mt.id)
}

// drop takes a racer out: before the end it calls the game off for the rest
// (global_game.js playerLeft 814-815: race, quoin_grab, cancel()).
func (m *races) drop(mt *raceMatch, id int64, why string) {
	mem := m.member(mt, id)
	if mem == nil || mem.gone {
		return
	}
	mem.gone = true
	if mem.grace != nil {
		mem.grace()
		mem.grace = nil
	}
	if mem.autoLeave != nil {
		mem.autoLeave()
		mem.autoLeave = nil
	}
	if m.matchOf[id] == mt {
		delete(m.matchOf, id)
	}
	if mt.status != "done" {
		m.end(mt, nil, why, &mem.raceRef)
	}
	for _, o := range mt.members {
		if !o.gone {
			return
		}
	}
	m.forget(mt)
}

// idle is games_auto_leave (inc_games.js 2301-2306).
func (m *races) idle(mt *raceMatch, id int64) {
	mem := m.member(mt, id)
	if mem == nil || mem.gone || mem.ready || mt.status != "waiting" {
		return
	}
	if oc := m.h.ClientLocked(id); oc != nil {
		m.h.SendLocked(oc, map[string]any{"t": "race_removed", "match": mt.id, "text": "You were removed from the game due to inactivity."})
	}
	m.drop(mt, id, "idle")
}

func (m *races) leave(cl *Client, frame json.RawMessage) {
	var msg struct {
		Match string `json:"match"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	mt, _ := m.matchFor(cl, msg.Match)
	if mt == nil {
		return
	}
	m.drop(mt, cl.ID(), "left")
}

// —— Hooks ——

func (m *races) onJoin(cl *Client) {
	id := cl.ID()
	if mt := m.matchOf[id]; mt != nil {
		mem := m.member(mt, id)
		if cl.Street() == mt.street {
			if mem != nil && mem.grace != nil {
				mem.grace()
				mem.grace = nil
			}
		} else {
			// Off to another street: out of the game (instance.js player_exited_location 343-366).
			m.drop(mt, id, "left")
		}
	}
	// Open challenges on this street reach the newcomer too.
	for _, inv := range m.invites {
		if inv.street == cl.Street() && !inv.full && inv.from.ID != id {
			m.h.SendLocked(cl, m.challengedMsg(inv))
		}
	}
}

func (m *races) onLeave(cl *Client, street string) {
	id := cl.ID()
	if inv := m.invites[id]; inv != nil && !inv.full && inv.street == street {
		m.withdraw(id, "You left the street, so your challenge was called off.")
	}
	if from, ok := m.joined[id]; ok {
		if inv := m.invites[from]; inv != nil && !inv.full && inv.street == street {
			// games_remove_opponent 2582-2595.
			delete(m.joined, id)
			for i, o := range inv.opponents {
				if o.ID == id {
					inv.opponents = append(inv.opponents[:i], inv.opponents[i+1:]...)
					break
				}
			}
			m.count(inv, id)
		}
	}
	if mt := m.matchOf[id]; mt != nil && street == mt.street {
		m.startGrace(mt, id)
	}
}

func (m *races) startGrace(mt *raceMatch, id int64) {
	mem := m.member(mt, id)
	if mem == nil || mem.gone || mem.grace != nil {
		return
	}
	if mt.status == "done" {
		// After the end, leaving the instance is just leaving.
		m.drop(mt, id, "left")
		return
	}
	mem.grace = m.h.After(raceGrace, func() {
		mem.grace = nil
		m.drop(mt, id, "left")
	})
}

const (
	raceFateKeep = raceMaxLife + raceLinger // ours: how long a challenge's fate waits for its page
	raceRefunded = "Your race never started, so your ticket was returned."
	raceTooDead  = "You are too dead to be racing around." // items/race_ticket.js:119
)

// narakaStreets are hub 40, Naraka (the game's js/hub-maps-data.js HUB_MAP_STREETS["40"]; js/hell.js
// HELL_LOCATION hubId '40' is Hell One, config_prod.js:24 hell). location.js isInHell 4234-4245 is Hell
// One or the purgatory hub; a player there is one the source counts as dead (player.js:1249, 1331).
var narakaStreets = map[string]bool{
	"GA524M0OMOE2OGT": true, "GA5FPUNAI7P2NVF": true, "GA5PPFP86NF2FOS": true, "GA5PV4T79OE2AOA": true,
	"GA5Q57C99OE2GNU": true, "GA5REO5I9OE2KLS": true, "GA5RPAFK9OE28GN": true, "GA5S44RM9OE2416": true,
	"GIF137TMNMUV5": true, "GM4106R9OLLF7": true, "GM4107R9OLUTA": true,
}

// inNaraka: a street of the dead (the hub's own ids, or the source's L-prefixed ones).
func inNaraka(street string) bool {
	if strings.HasPrefix(street, "L") {
		street = "G" + street[1:]
	}
	return narakaStreets[street]
}

// setFate remembers what became of a challenge, forgetting fates no page came back for.
func (m *races) setFate(id int64, course string, refund bool) {
	now := m.h.Now()
	for k, f := range m.fates {
		if now.Sub(f.at) > raceFateKeep {
			delete(m.fates, k)
		}
	}
	m.fates[id] = raceFate{course: course, refund: refund, at: now}
}

// pending answers a page that holds a spent ticket for a challenge it never
// saw end (G349: a reload, a dropped socket, a croak mid-start). The source
// spends the ticket at activation (race_ticket.js:150) and gives it back only
// when the challenge fails (inc_games.js games_invite_timeout 2448-2450), so:
// an open challenge is called off and refunded (the page that made it is
// gone; onDisconnect does the same); a match made means spent, and a racer
// still in one leaves it (G334: instance.js player_logout 380-394 ->
// global_game.js playerLeft 814-815 calls a race off for everyone); else the
// fate the server kept, and a challenge it never knew never became a game.
//
//	{"t":"race_pending","course":"canyon_run"}
//	{"t":"race_ticket","course":"canyon_run","refund":true,"text":"…"}
func (m *races) pending(cl *Client, frame json.RawMessage) {
	var msg struct {
		Course string `json:"course"`
	}
	if json.Unmarshal(frame, &msg) != nil || !courseRe.MatchString(msg.Course) || !m.allow(cl) {
		return
	}
	id := cl.ID()
	if _, ok := m.invites[id]; ok {
		m.withdraw(id, raceRefunded) // race_failed {refund: true} is the answer
		delete(m.fates, id)
		return
	}
	refund := true
	if mt := m.matchOf[id]; mt != nil {
		refund = false
		if mt.status != "done" {
			m.drop(mt, id, "left")
		}
	} else if f, ok := m.fates[id]; ok {
		refund = f.refund
	}
	delete(m.fates, id)
	out := map[string]any{"t": "race_ticket", "course": msg.Course, "refund": refund}
	if refund {
		out["text"] = raceRefunded
	}
	m.h.SendLocked(cl, out)
}

func (m *races) onDisconnect(cl *Client) {
	id := cl.ID()
	if _, ok := m.invites[id]; ok {
		m.withdraw(id, "")
	}
	delete(m.asks, id)
	if mt := m.matchOf[id]; mt != nil {
		m.startGrace(mt, id)
	}
}
