package main

// Game of Crowns between real players (G334): a Game of Crowns Ticket
// (spent through the site's ledger before the street hears the challenge, and
// given back as a credit when it never becomes a game, as races.go does: G734)
// challenges the street, the players who accept play in one private copy of
// the arena, and the server referees the crown: who holds it, the tags, the
// locks, the clock below the play line and the winner, all from the
// positions players report and its own clock, never from a client saying what
// happened.
//
// The rules are GameServerJS's it_game:
//   - config_prod.js:1281 shared_instances.it_game: min_players 4,
//     max_players 5, can_retry, min_retry_players 3; and @glitchlog
//     2012-08-10 "GoC tickets are now 4 player". A ticket fills with
//     min_players-1 opponents (inc_games.js games_invite_is_full 2479-2494),
//     so a ticket game is four players.
//   - items/race_ticket.js verbs.activate 116-158 and players/inc_games.js
//     games_invite_create 2387-2419, games_invite_timeout 2421-2454,
//     games_accept 2456-2477, games_add_opponent 2496-2580 and
//     games_invite_start 2597-2617: the street hears "<name> is looking for a
//     challenger for Game of Crowns.", the challenger waits 60 s ("Waiting
//     for other players..."), a late accepter gets "Sorry, you were not quite
//     fast enough to join <name> for Game of Crowns.", a full challenge says
//     "Starting Game of Crowns between <a>, <b>, <c> and <d> in 5 seconds!"
//     and 5 s later puts them all in one new instance; nobody came: "Not
//     enough players accepted your challenge. Try again later?" and the
//     ticket back.
//   - groups/shared_instance_manager.js dismissOverlaysAndStart 231-342 and
//     groups/instance.js can_start_game 579-602: for it_game the start needs
//     min_retry_players (3) ready and nobody unready (271, 588); then "YAY!
//     THE GAME IS STARTING SOON." for 5 s and startCountdown's 4 s;
//     games_auto_leave after 2 min unclicked (210; inc_games.js 2301-2306).
//   - groups/global_game.js initITGameInInstance 140-170 and chooseIt
//     172-199: one player at random holds the crown; setIt 209-226; whosIt
//     203-206 (no tag backs); it_game_tick 229-251 every second, the end at
//     60. playerLeft 803-813: the holder leaving passes the crown to someone
//     chosen at random, everyone else plays on.
//   - players/inc_games.js games_tag_player 362-380 (a touch steals an
//     unlocked crown), games_is_it 391-449 (the new holder is locked 1 s,
//     games_it_game_lock(1)), games_it_game_is_started 843-859 and
//     games_it_game_gate 549-611 (only time below the play line, y >= -1390,
//     counts; going back up pauses it), games_end_it_game 613-737: the holder
//     reaching 60 s total wins +200 iMG +50 currants (671-674),
//     achievements it_game:won, it_game:lost and it_game:seconds_with_crown.
//   - items/crown_game_lock.js onPlayerCollision: a Crown Game Lock is taken
//     by whoever touches it, respawns after 12 s, and locks the crown for 4 s
//     when the toucher holds it (games_it_game_lock(), duration 4; a new
//     pickup restarts the lock, 772-783).
//
// The arena (data/crowns.json, the game's tools/build-realtime-crowns.mjs):
// the play line in the arena's screen coords, the four starts, the four
// locks, the reaches of a tag and a lock touch and the clocks above.
//
// Who decides what. Positions are what players report in "move" (the hub
// keeps the latest); every crownsTickEvery the server reads them: a player
// within the tag reach of an unlocked holder takes the crown; a player
// within reach of a ready lock takes it; the holder's clock runs while they
// stand below the play line. The client sends no tags, no locks and no
// times. The winner's currants go into the site's ledger through a signed
// call (POST groddle/v1/ledger/crowns, idempotent per id, LedgerCrowns.php);
// the iMG and the badges are the client's to apply from crown_reward and
// crown_end, as every other reward in this phase.
//
// A reload or logout (G334): instance.js player_logout 380-394 calls
// playerLeft (for it_game, global_game.js 803-813: the holder's crown goes to
// someone at random and everyone else plays on) and games_auto_leave (the
// leaver is out of the instance). So a page that comes back somewhere else is
// out of the game (onJoin), and one that still holds a spent ticket asks what
// became of it (crown_pending, as races.go race_pending): the ticket comes
// back only when the challenge never became a game (inc_games.js
// games_invite_timeout 2448-2450); there is no way back into the arena.
//
// A dead player (G334, as races.go): race_ticket_it_game.js conditions
// 118-119 ("You are too dead to be racing around."), and one who croaks while
// the challenge fills is sent back to Hell from the arena (location.js
// onPlayerEnter 85-89) and out of the game (instance.js
// player_exited_location 343-363). The server reads a member on a Naraka
// street (races.go inNaraka) as dead and leaves them out at the start; the
// others play if three are left (min_retry_players).
//
// Ours: an open challenge belongs to its street; a member who drops has
// crownsGrace to come back (a holder who drops passes the crown at once, as
// playerLeft does on logout); a game that falls under three before GO is
// called off (nobody else can join a ticket instance), and its ticket comes
// back when that was not the holder's doing (I1605, ticketBack); Play Again counts as
// clicking start for the next round (the source showed the start button
// again), and members who have not chosen when the next countdown begins
// are taken out of the game; a match ends by itself after crownsMaxLife.
// Each tag and lock reach has crownsSlack more across, because positions
// arrive every 100 ms.
//
// Persistence: a won round is the server's decision, so what it owes the
// winner (crown_reward until acked: the 200 iMG and the 50 currants, and a
// win whose currants the site's ledger has not answered for yet) is written
// to -crowns-file (a temp file, fsync, rename, as -feats-file) at once, and
// a restart sends it again: the iMG survives as the currants do (the site
// holds those, Ledger::catchUp). A ledger call left unanswered by a restart
// is asked again when the winner connects (idempotent per id).
//
// The Crown Game Teleporter (G387, crowns_teleporter.go) is the other way in:
// 50 currants through the site's ledger and a seat in the fullest open game,
// as the shared instance manager seated a player (playerJoinInstance). Those
// games stay open while they wait, and under three they wait for more
// rather than end.
//
// Client to server:
//
//	{"t":"crown_challenge"}                  activated a Game of Crowns Ticket
//	{"t":"crown_accept","from":7}            accept player 7's challenge
//	{"t":"crown_ready","match":"…"}          Click to Start
//	{"t":"crown_again","match":"…"}          Play Again (after an end)
//	{"t":"crown_leave","match":"…"}          Leave the Game
//	{"t":"crown_ack","id":"crowns-…"}        applied a crown_reward and saved
//	{"t":"crown_pending"}                    this page holds a spent ticket it never saw become a game or fail
//
// Server to client:
//
//	{"t":"crown_challenged","from":{"id","name"},"title":"Game of Crowns","text":"…","timeout":60,"got":1,"need":3[,"update":true]}
//	{"t":"crown_unchallenged","from":7,"text":"…"}
//	{"t":"crown_waiting","from":7,"text":"Waiting for other players...","timeout":60,"got":1,"need":3}
//
// got and need are the challenge's count, as broadcastActionRequest / updateActionRequest sent them
// (inc_requests.js 16-60, 227-244; inc_games.js 2392, 2511, 2568, 2592): need is min_players-1 and
// never changes, got is how many have accepted. The page draws "got/need joined" (glitch-client
// ActionRequestUI.as:91). A join or a leave short of full tells everyone on the street the new got:
// the challenger and accepters a new crown_waiting, the rest crown_challenged with update (a page
// changes an open challenge prompt and ignores one it has closed).
//	{"t":"crown_failed","text":"…","refund":true|false}
//	{"t":"crown_refused","why":"alone|busy|full|gone|street|slow|dead","text":"…"}
//	{"t":"crown_ticket","refund":true,"text":"…"}                    the answer to crown_pending
//	{"t":"crown_starting","text":"Starting … in 5 seconds!","in":5000,"players":[{"id","name"}]}
//	{"t":"crown_match","match":"…","street":"CROWNS_…","slot":0,"spawn":[x,y],"players":[{"id","name","slot"}],
//	    "playLine":610,"locks":[[x,y]…],"winMs":60000,"autoLeave":120}
//	{"t":"crown_ready_state","match":"…","ready":[7],"need":2,"text":"Ada is ready to play. Need 2 more."}
//	{"t":"crown_soon","match":"…","in":5000,"text":"YAY! THE GAME IS STARTING SOON."}
//	{"t":"crown_round","match":"…","round":2,"players":[…]}         Play Again: a new round, everyone back at the starts
//	{"t":"crown_countdown","match":"…","round":1,"in":4000}
//	{"t":"crown_go","match":"…", …State}
//	{"t":"crown_state","match":"…","round":1,"it":7,"locked":800,"clock":true,"scores":[{"id","name","ms"}],"locks":[true,…]}
//	{"t":"crown_tag","match":"…","from":7,"to":8,"fromName":"Ada","toName":"Bo", …State}
//	{"t":"crown_lock","match":"…","i":2,"id":8,"name":"Bo","locked":true,"x":0,"y":0, …State}
//	{"t":"crown_end","match":"…","round":1,"winner":{"id","name"}|null,"why":"won|short|empty|timeout|restart","scores":[…],"seconds":12}
//	  … "refund":true,"ticket":"race_ticket_it_game","oid":"crown_end:…"}   to the ticket's holder alone, owed until owed_ack
//	                                                                    (owe.go): it ended before the first GO and not through them (I1605)
//	{"t":"crown_left","match":"…","round":1,"seconds":12}              you left a running game: your crown time
//	{"t":"crown_removed","match":"…","text":"You were removed from the game due to inactivity."}
//	{"t":"crown_reward","id":"crowns-<match>-<round>-<player>","match":"…","round":1,"xp":200,"currants":50}
//
// A crown_reward is sent again on every connect until acked.

import (
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	mrand "math/rand/v2"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

//go:embed data/crowns.json
var crownsJSON []byte

const (
	ledgerRouteCrowns = "/groddle/v1/ledger/crowns"

	crownsInviteTimeout = 60 * time.Second // inc_games.js 2398 / 2409
	crownsStartDelay    = 5 * time.Second  // inc_games.js 2559
	crownsAutoLeave     = 2 * time.Minute  // shared_instance_manager.js:210
	crownsSoon          = 5 * time.Second  // shared_instance_manager.js:276
	crownsGrace         = 15 * time.Second // ours
	crownsMaxLife       = 30 * time.Minute // ours
	crownsLinger        = 5 * time.Minute  // ours: a finished, empty match is forgotten
	crownsTickEvery     = 100 * time.Millisecond
	crownsStateEvery    = time.Second // global_game.js it_game_tick every 1000 ms
	crownsSlack         = 12.0        // px more across for a tag or a lock: moves arrive every 100 ms
	crownsMaxOwed       = 20

	crownsAsksBurst = 6
	crownsAsksEvery = time.Second

	crownsFateKeep = crownsMaxLife + crownsLinger // ours: how long a challenge's fate waits for its page
	crownsRefunded = "Your game never started, so your ticket was returned."
)

var crownsFileFlag = flag.String("crowns-file", "", "file that keeps Game of Crowns rewards not yet applied and winners' currants not yet in the site's ledger (default: realtime-crowns.json beside -secret-file; off: memory only)")

// crownsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var crownsFileForTest string

var (
	crownsMatchRe = regexp.MustCompile(`^[0-9a-f]{16}$`)
	crownsIDRe    = regexp.MustCompile(`^crowns-[0-9a-f]{16}-[0-9]{1,3}-[0-9]{1,12}$`)
	// What else is owed until acked: the teleporter's spend (crown_paid) and its refund (crown_paid_back), crowns_teleporter.go.
	crownsOwedRe = regexp.MustCompile(`^(crowns-[0-9a-f]{16}-[0-9]{1,3}-[0-9]{1,12}|gtele-[0-9a-f]{16}(-r)?)$`)
	// Streets a challenge can't start from: instances, and every home (homePrivate; race_ticket.js activate is a
	// street verb).
	crownsPrivatePrefix = []string{"CROWNS_", "MAYHEM_", "RACE_", "PARTY_"}
)

type crownsArena struct {
	Street    string       `json:"street"`
	Title     string       `json:"title"`
	PlayLineY float64      `json:"playLineY"`
	Starts    [][2]float64 `json:"starts"`
	Locks     [][2]float64 `json:"locks"`
	Tag       struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"tag"`
	LockReach struct {
		X float64 `json:"x"`
		Y float64 `json:"y"`
	} `json:"lockReach"`
	WinMs         int64 `json:"winMs"`
	TagLockMs     int64 `json:"tagLockMs"`
	PickupLockMs  int64 `json:"pickupLockMs"`
	LockRespawnMs int64 `json:"lockRespawnMs"`
	CountdownMs   int64 `json:"countdownMs"`
	Players       struct {
		Min   int `json:"min"`
		Max   int `json:"max"`
		Retry int `json:"retry"`
	} `json:"players"`
	Reward struct {
		XP       int64 `json:"xp"`
		Currants int64 `json:"currants"`
	} `json:"reward"`
}

func parseCrownsArena(b []byte) (*crownsArena, error) {
	var a crownsArena
	if err := json.Unmarshal(b, &a); err != nil {
		return nil, err
	}
	if a.Title == "" || len(a.Starts) == 0 || a.WinMs <= 0 || a.Players.Min < 2 || a.Players.Retry < 1 || a.Players.Max < a.Players.Min {
		return nil, fmt.Errorf("not an arena")
	}
	return &a, nil
}

type crownRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type crownInvite struct {
	from      crownRef
	street    string
	use       map[string]any // the ledger's word on the spent ticket (nil: no ledger, the client's word)
	opponents []crownRef
	full      bool
	at        time.Time
	stop      func() bool
	unmet     bool // too few came in time (race_log.go)
}

type crownMember struct {
	crownRef
	slot      int
	ready     bool // clicked start (or Play Again) for the coming round
	fresh     bool // came in by the teleporter and has not clicked start yet (holds the start, can_start_game 593-597)
	playing   bool // in the round under way
	gone      bool
	ms        int64 // crown time this round, below the play line
	below     bool
	lockUntil time.Time
	autoLeave func() bool
	grace     func() bool
	spendOp   string // teleporter ledger spend op, cleared once a round starts (crowns_teleporter.go)
}

type crownMatch struct {
	id, street string
	members    []*crownMember
	status     string // waiting, soon, countdown, running, done
	round      int
	it         int64
	itAt       time.Time
	clock      bool // the holder's clock is running
	locks      []time.Time
	lastTick   time.Time
	lastState  time.Time
	timers     []func() bool
	ticker     func() bool
	life       func() bool
	open       bool // made by the Crown Game Teleporter: others join it while it waits (crowns_teleporter.go)
	closed     bool // ended for want of players or time: nobody joins it again
	counted    bool // in the race record (race_log.go)

	ticket *crownInvite // the challenge whose ticket bought it, until the first GO or the end (I1605, ticketBack)
	madeAt time.Time
}

// crownsLedger is the site's ledger for a winner's currants: put them in, once per id.
type crownsLedger interface {
	crowns(id string, user int64, got tradeGoods) ledgerAnswer
}

func (l *httpLedger) crowns(id string, user int64, got tradeGoods) ledgerAnswer {
	return l.call(ledgerRouteCrowns, map[string]any{"id": id, "user": user, "got": goodsJSON(got)})
}

type crownsAsk struct {
	tokens float64
	at     time.Time
}

type crownOwed struct {
	ID  string          `json:"id"`
	Msg json.RawMessage `json:"msg"`
}

// crownCredit is a win whose currants the site's ledger has not answered for yet.
type crownCredit struct {
	ID     string          `json:"id"`
	Player int64           `json:"player"`
	Msg    json.RawMessage `json:"msg"` // the crown_reward to owe once it answers
	tries  int
	busy   bool
}

// crownsSaved is what -crowns-file holds.
type crownsSaved struct {
	Owed    map[int64][]crownOwed   `json:"owed"`
	Credits map[string]*crownCredit `json:"credits"`
	Refunds map[string]*crownRefund `json:"refunds,omitempty"` // teleporter spends to give back (crowns_teleporter.go)
}

// crownFate is what became of a player's own challenge, for a page that went away before it heard.
type crownFate struct {
	refund bool
	at     time.Time
}

type crowns struct {
	h       *Hub
	a       *crownsArena
	invites map[int64]*crownInvite
	joined  map[int64]int64
	matches map[string]*crownMatch
	matchOf map[int64]*crownMatch
	asks    map[int64]*crownsAsk
	owed    map[int64][]crownOwed
	credits map[string]*crownCredit
	fates   map[int64]crownFate
	paying  map[int64]string        // teleporter spends asked of the ledger, until the player is in a game
	refunds map[string]*crownRefund // teleporter spends owed back, until the ledger answers
	spender crownsSpender           // the site's ledger/spend (nil: -trade-ledger off, the client's word)
	noSpend bool                    // the ledger is on but not set up: the teleporter refuses
	path    string                  // -crowns-file; "" keeps it in memory
	ledger  crownsLedger            // nil: no ledger (see trusted)
	trusted bool                    // -trade-ledger off: the winner's currants are the client's (development only)
	spawn   func(func())
	newID   func() string
	pick    func(n int) int
	uses    *useAsker // the Game of Crowns Ticket, through the site's ledger (objects_uses.go)
}

func init() { modules = append(modules, newCrowns) }

func newCrowns(h *Hub) Module {
	a, err := parseCrownsArena(crownsJSON)
	if err != nil {
		panic("realtime: data/crowns.json: " + err.Error())
	}
	m := newCrownsWith(h, a)
	m.useFile(statePath(crownsFileForTest, crownsFileFlag, "realtime-crowns.json")) // persist.go
	if !testing.Testing() {
		site, missing := newLedgerFromFlags()
		if hl, ok := site.(*httpLedger); ok && hl != nil {
			m.ledger = hl
			m.spender = hl
		}
		m.trusted = site == nil && !missing
		m.noSpend = missing
	}
	return m
}

func newCrownsWith(h *Hub, a *crownsArena) *crowns {
	return &crowns{
		h: h, a: a,
		invites: map[int64]*crownInvite{}, joined: map[int64]int64{},
		matches: map[string]*crownMatch{}, matchOf: map[int64]*crownMatch{},
		asks: map[int64]*crownsAsk{}, owed: map[int64][]crownOwed{},
		credits: map[string]*crownCredit{}, fates: map[int64]crownFate{},
		paying: map[int64]string{}, refunds: map[string]*crownRefund{},
		uses:  newUseAsker(h, "crowns: tickets"),
		spawn: func(fn func()) { go fn() },
		newID: func() string {
			b := make([]byte, 8)
			rand.Read(b)
			return hex.EncodeToString(b)
		},
		pick: func(n int) int { return mrand.IntN(n) },
	}
}

func (m *crowns) Register(r *Registry) {
	r.Handle("crown_challenge", m.challenge)
	r.Handle("crown_accept", m.accept)
	r.Handle("crown_ready", m.ready)
	r.Handle("crown_again", m.again)
	r.Handle("crown_leave", m.leave)
	r.OnRestart(func() {
		for from := range m.invites { // the ones that would start in the notice too
			m.withdraw(from, restartOffText)
		}
		// I1605: a ticket's game still waiting for Click to Start can't have one now (ready), so it is off too.
		for _, mt := range m.matches {
			if mt.status == "waiting" && mt.ticket != nil {
				m.end(mt, nil, "restart")
			}
		}
	})
	r.Handle("crown_ack", m.ack)
	r.Handle("crown_pending", m.pending)
	r.Handle("crown_teleport", m.teleport) // crowns_teleporter.go
	r.OnConnect(m.onConnect)
	r.OnJoin(m.onJoin)
	r.OnLeave(m.onLeave)
	r.OnDisconnect(m.onDisconnect)
	r.GateJoin(m.gate)
	// mayhem.go asks before a join: a player in a challenge or a Game of Crowns is busy.
	r.Provide("crowns.busy", m.busy)
}

// crownsStreet is the hub street a match's players share: unguessable.
func crownsStreet(id string) string { return "CROWNS_" + strings.ToUpper(id) }

// gate keeps a match's arena to its members (an instance is entered only through its game's invite).
func (m *crowns) gate(cl *Client, street string) (bool, string, string) {
	if !strings.HasPrefix(street, "CROWNS_") {
		return true, "", ""
	}
	if mt := m.matchOf[cl.ID()]; mt != nil && mt.street == street {
		if mem := mt.member(cl.ID()); mem != nil && !mem.gone {
			return true, "", ""
		}
	}
	return false, "private_street", "That game is not yours."
}

func (m *crowns) allow(cl *Client) bool {
	a := m.asks[cl.ID()]
	now := m.h.Now()
	if a == nil {
		a = &crownsAsk{tokens: crownsAsksBurst, at: now}
		m.asks[cl.ID()] = a
	}
	a.tokens = math.Min(crownsAsksBurst, a.tokens+now.Sub(a.at).Seconds()/crownsAsksEvery.Seconds())
	a.at = now
	if a.tokens < 1 {
		return false
	}
	a.tokens--
	return true
}

func (m *crowns) refuse(cl *Client, why, text string) {
	m.h.SendLocked(cl, map[string]any{"t": "crown_refused", "why": why, "text": text})
}

func (m *crowns) busy(id int64) bool {
	if _, ok := m.invites[id]; ok {
		return true
	}
	if _, ok := m.joined[id]; ok {
		return true
	}
	if m.matchOf[id] != nil {
		return true
	}
	if _, ok := m.paying[id]; ok {
		return true
	}
	// In a Math Mayhem game (mayhem.go).
	if inMayhem, ok := m.h.ProvidedLocked("mayhem.busy").(func(int64) bool); ok && inMayhem(id) {
		return true
	}
	return false
}

func (m *crowns) secondsLeft(inv *crownInvite) int {
	left := crownsInviteTimeout - m.h.Now().Sub(inv.at)
	return int(math.Max(1, math.Ceil(left.Seconds())))
}

func (m *crowns) need() int { return m.a.Players.Min - 1 }

func (m *crowns) challengedMsg(inv *crownInvite) map[string]any {
	return map[string]any{"t": "crown_challenged", "from": inv.from, "title": m.a.Title,
		"text": inv.from.Name + " is looking for a challenger for " + m.a.Title + ".", "timeout": m.secondsLeft(inv),
		"got": len(inv.opponents), "need": m.need()}
}

func (m *crowns) waitingMsg(inv *crownInvite) map[string]any {
	return map[string]any{"t": "crown_waiting", "from": inv.from.ID, "title": m.a.Title,
		"text": "Waiting for other players...", "timeout": m.secondsLeft(inv), "got": len(inv.opponents), "need": m.need()}
}

// count is updateActionRequest(null, got) (inc_requests.js 227-244) after games_add_opponent 2568 or
// games_remove_opponent 2592: the whole street hears the new got, need unchanged. skip is a player
// who just left the challenge.
func (m *crowns) count(inv *crownInvite, skip int64) {
	in := map[int64]bool{skip: true}
	for _, id := range append([]int64{inv.from.ID}, crownIDs(inv.opponents)...) {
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

func crownsPrivate(street string) bool {
	// events.go (O10): Host an Event rooms (PARTY_EV_*) may launch Crowns via Crown Game Teleporter.
	if strings.HasPrefix(street, "PARTY_EV_") {
		return false
	}
	for _, p := range crownsPrivatePrefix {
		if strings.HasPrefix(street, p) {
			return true
		}
	}
	return homePrivate(street)
}

// —— Challenges ——

// crownsTicket is the Game of Crowns Ticket (js/game-of-crowns.js CROWNS_TICKET).
const crownsTicket = "race_ticket_it_game"

func (m *crowns) challenge(cl *Client, _ json.RawMessage) {
	if !m.allow(cl) {
		m.refuse(cl, "slow", "Slow down a little.")
		return
	}
	street := cl.Street()
	if why, text := m.challengeBlock(cl, street); why != "" {
		m.refuse(cl, why, text)
		return
	}
	// race_ticket.js:150: activating spends the ticket. The site's ledger takes it first (objects_uses.go,
	// one whole item), so only a ticket the player holds opens a challenge; a refusal keeps it.
	m.uses.ask(cl, crownsTicket, 1, func(use map[string]any, code, message string) {
		if code != "" {
			if cl.Online() {
				m.refuse(cl, code, message)
			}
			return
		}
		if why, text := m.challengeBlock(cl, street); why != "" || cl.Street() != street {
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
		m.open(cl, street, use)
	})
}

// challengeBlock is why cl can't challenge street now ("" when it can).
func (m *crowns) challengeBlock(cl *Client, street string) (string, string) {
	switch {
	case !cl.Online():
		return "gone", ""
	case m.h.restartHoldLocked() != "":
		return "restart", restartHoldText
	case m.busy(cl.ID()):
		return "busy", "You are already racing!"
	case inNaraka(street):
		return "dead", raceTooDead // race_ticket_it_game.js:119
	case street == "" || crownsPrivate(street):
		return "street", "You cannot start a race from here."
	case len(m.h.StreetLocked(street)) <= 1:
		// race_ticket.js:121: num_keys(getActivePlayers()) <= 1.
		return "alone", "You need at least one other player here."
	}
	return "", ""
}

// refundTicket gives a challenge's ticket back to the challenger's ledger (inc_games.js
// games_invite_timeout 2448-2450): a credit the save may show, as the page puts it back in the pack on
// crown_failed / crown_ticket with refund. Nothing without a ledger spend (the page's word then).
func (m *crowns) refundTicket(inv *crownInvite) {
	if inv == nil || inv.use == nil {
		return
	}
	creditLocked(m.h, inv.from.ID, "race", creditItem(crownsTicket, 1))
	inv.use = nil
}

// ticketBack gives the ticket of a game that ends before its first GO back to its holder (I1605, as
// races.go ticketBack) and says whom it went to, once a match (0 for nobody). It stays spent when the
// holder left, is away from the arena (crownsGrace running) or never clicked start in their two minutes.
func (m *crowns) ticketBack(mt *crownMatch) int64 {
	inv := mt.ticket
	mt.ticket = nil
	if inv == nil || (mt.status != "waiting" && mt.status != "soon" && mt.status != "countdown") {
		return 0
	}
	mem := mt.member(inv.from.ID)
	if mem == nil || mem.gone || mem.grace != nil {
		return 0
	}
	// countdown moves ready over to playing.
	if !mem.ready && !mem.playing && m.h.Now().Sub(mt.madeAt) >= crownsAutoLeave {
		return 0
	}
	m.refundTicket(inv)
	return inv.from.ID
}

// open is games_invite_create (inc_games.js 2387-2419) once the ticket is spent: the street hears the
// challenge and the challenger waits, told what the ledger took (use).
func (m *crowns) open(cl *Client, street string, use map[string]any) {
	inv := &crownInvite{from: crownRef{cl.ID(), cl.Name()}, street: street, use: use, at: m.h.Now()}
	m.invites[cl.ID()] = inv
	from := cl.ID()
	delete(m.fates, from) // a new ticket: the last challenge's fate is told
	inv.stop = m.h.After(crownsInviteTimeout, func() { m.expire(from, inv) })
	waiting := m.waitingMsg(inv)
	waiting["ticket"] = crownsTicket
	if use != nil {
		waiting["use"] = use
	}
	m.h.SendLocked(cl, waiting)
	m.h.BroadcastStreetLocked(street, m.challengedMsg(inv), from)
	log.Printf("crowns: %s challenged %s", cl.Name(), street)
}

// expire is games_invite_timeout (inc_games.js 2421-2454).
func (m *crowns) expire(from int64, inv *crownInvite) {
	if m.invites[from] != inv || inv.full {
		return
	}
	inv.unmet = true
	m.withdraw(from, "Not enough players accepted your challenge. Try again later?")
}

// withdraw closes an open challenge and gives the challenger the ticket back.
func (m *crowns) withdraw(from int64, text string) {
	inv := m.invites[from]
	if inv == nil {
		return
	}
	delete(m.invites, from)
	if inv.stop != nil {
		inv.stop()
	}
	if inv.unmet {
		noteRaceLocked(m.h, "crowns", "it_game", "nobody")
	} else {
		noteRaceLocked(m.h, "crowns", "it_game", "off")
	}
	m.setFate(from, true)
	m.refundTicket(inv)
	was := inv.from.Name + " was looking for a challenger for " + m.a.Title + "."
	for _, o := range inv.opponents {
		delete(m.joined, o.ID)
		if oc := m.h.ClientLocked(o.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "crown_failed", "text": was, "refund": false})
		}
	}
	if cl := m.h.ClientLocked(from); cl != nil {
		m.h.SendLocked(cl, map[string]any{"t": "crown_failed", "text": text, "refund": true})
	}
	m.h.BroadcastStreetLocked(inv.street, map[string]any{"t": "crown_unchallenged", "from": from, "text": was}, from)
}

func (m *crowns) accept(cl *Client, frame json.RawMessage) {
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
	// inc_games.js 2462-2471.
	if inv.full || len(inv.opponents) >= m.need() {
		m.refuse(cl, "full", "Sorry, you were not quite fast enough to join "+inv.from.Name+" for "+m.a.Title+".")
		return
	}
	if m.busy(cl.ID()) {
		m.refuse(cl, "busy", "You are already racing!")
		return
	}
	if cl.Street() != inv.street {
		m.refuse(cl, "street", "You need to be on the same street as "+inv.from.Name+".")
		return
	}
	inv.opponents = append(inv.opponents, crownRef{cl.ID(), cl.Name()})
	m.joined[cl.ID()] = msg.From
	if len(inv.opponents) < m.need() {
		// games_add_opponent 2568-2579: the accepter waits too, and the street hears the new count.
		m.count(inv, 0)
		return
	}
	// Full (2507-2559): the street's request closes and everyone starts in 5 s.
	inv.full = true
	if inv.stop != nil {
		inv.stop()
	}
	players := append([]crownRef{inv.from}, inv.opponents...)
	names := make([]string, len(players))
	for i, p := range players {
		names[i] = p.Name
	}
	text := "Starting " + m.a.Title + " between " + prettyList(names, " and ") + " in 5 seconds!"
	m.h.BroadcastStreetLocked(inv.street, map[string]any{"t": "crown_unchallenged", "from": inv.from.ID,
		"text": inv.from.Name + " was looking for a challenger for " + m.a.Title + ". " + cl.Name() + " accepted."}, 0)
	for _, p := range players {
		if oc := m.h.ClientLocked(p.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "crown_starting", "title": m.a.Title, "text": text,
				"in": crownsStartDelay.Milliseconds(), "players": players})
		}
	}
	from := inv.from.ID
	inv.stop = m.h.After(crownsStartDelay, func() { m.start(from, inv) })
}

func crownIDs(refs []crownRef) []int64 {
	out := make([]int64, len(refs))
	for i, r := range refs {
		out[i] = r.ID
	}
	return out
}

// —— Matches ——

func (mt *crownMatch) member(id int64) *crownMember {
	var stale *crownMember
	for _, mem := range mt.members {
		if mem.ID == id {
			if !mem.gone {
				return mem
			}
			stale = mem
		}
	}
	return stale
}

// start is games_invite_start (inc_games.js 2597-2617): one new arena for them all.
func (m *crowns) start(from int64, inv *crownInvite) {
	if m.invites[from] != inv {
		return
	}
	delete(m.invites, from)
	for _, o := range inv.opponents {
		delete(m.joined, o.ID)
	}
	var here, dead []crownRef
	for _, p := range append([]crownRef{inv.from}, inv.opponents...) {
		oc := m.h.ClientLocked(p.ID)
		if oc == nil || m.matchOf[p.ID] != nil {
			continue
		}
		// Croaked while the start ran: back to Hell and out of the game (see the header).
		if inNaraka(oc.Street()) {
			dead = append(dead, p)
			continue
		}
		if len(here) < m.a.Players.Max {
			here = append(here, p)
		}
	}
	// The arena needs min_retry_players to start at all (instance.js 588).
	made := len(here) >= m.a.Players.Retry
	m.setFate(from, !made)
	if !made {
		m.refundTicket(inv)
		noteRaceLocked(m.h, "crowns", "it_game", "off")
	}
	for _, p := range dead {
		if oc := m.h.ClientLocked(p.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "crown_failed", "text": raceTooDead, "refund": p.ID == from && !made})
		}
	}
	if !made {
		for _, p := range here {
			if oc := m.h.ClientLocked(p.ID); oc != nil {
				m.h.SendLocked(oc, map[string]any{"t": "crown_failed", "text": "Not enough players accepted your challenge. Try again later?", "refund": p.ID == from})
			}
		}
		return
	}
	id := m.newID()
	for m.matches[id] != nil || !crownsMatchRe.MatchString(id) {
		id = m.newID()
	}
	mt := &crownMatch{id: id, street: crownsStreet(id), status: "waiting", round: 1, locks: make([]time.Time, len(m.a.Locks)),
		ticket: inv, madeAt: m.h.Now()}
	m.matches[id] = mt
	for i, p := range here {
		mem := &crownMember{crownRef: p, slot: i}
		mt.members = append(mt.members, mem)
		m.matchOf[p.ID] = mt
		pid := p.ID
		mem.autoLeave = m.h.After(crownsAutoLeave, func() { m.idle(mt, pid) })
	}
	mt.life = m.h.After(crownsMaxLife, func() {
		if mt.status != "done" {
			m.end(mt, nil, "timeout")
		}
	})
	players := m.playersJSON(mt)
	for _, mem := range mt.members {
		if oc := m.h.ClientLocked(mem.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "crown_match", "match": id, "street": mt.street, "title": m.a.Title,
				"slot": mem.slot, "spawn": m.a.Starts[mem.slot%len(m.a.Starts)], "players": players,
				"playLine": m.a.PlayLineY, "locks": m.a.Locks, "winMs": m.a.WinMs, "autoLeave": int(crownsAutoLeave.Seconds())})
		}
	}
	log.Printf("crowns %s: %s", id, strings.Join(func() []string {
		var n []string
		for _, p := range here {
			n = append(n, p.Name)
		}
		return n
	}(), ", "))
}

func (m *crowns) playersJSON(mt *crownMatch) []map[string]any {
	out := []map[string]any{}
	for _, mem := range mt.members {
		if !mem.gone {
			out = append(out, map[string]any{"id": mem.ID, "name": mem.Name, "slot": mem.slot})
		}
	}
	return out
}

// matchFor finds the caller's match from a frame's "match", or nil.
func (m *crowns) matchFor(cl *Client, id string) (*crownMatch, *crownMember) {
	mt := m.matchOf[cl.ID()]
	if mt == nil || mt.id != id {
		return nil, nil
	}
	mem := mt.member(cl.ID())
	if mem == nil || mem.gone {
		return nil, nil
	}
	return mt, mem
}

func (m *crowns) sendMatch(mt *crownMatch, msg map[string]any) {
	b, _ := json.Marshal(msg)
	for _, mem := range mt.members {
		if mem.gone {
			continue
		}
		if oc := m.h.ClientLocked(mem.ID); oc != nil {
			m.h.pushLocked(oc, b)
		}
	}
}

func (m *crowns) after(mt *crownMatch, d time.Duration, fn func()) {
	mt.timers = append(mt.timers, m.h.After(d, fn))
}

// present: a member who is in the match and standing in its arena now.
func (m *crowns) present(mt *crownMatch, mem *crownMember) *Client {
	if mem == nil || mem.gone {
		return nil
	}
	oc := m.h.ClientLocked(mem.ID)
	if oc == nil || !oc.Online() || oc.Street() != mt.street {
		return nil
	}
	return oc
}

func (m *crowns) ready(cl *Client, frame json.RawMessage) {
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
	m.markReady(mt, mem, cl.Name())
}

// again is Play Again (games_leave_instance 'again', inc_games.js 2212-2233): ready for the next round.
func (m *crowns) again(cl *Client, frame json.RawMessage) {
	var msg struct {
		Match string `json:"match"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	mt, mem := m.matchFor(cl, msg.Match)
	if mt == nil || mem.ready || cl.Street() != mt.street {
		return
	}
	if held := m.h.restartHoldLocked(); held != "" { // restart_notice.go
		m.refuse(cl, "restart", held)
		return
	}
	if played := mt.status == "done" || (mt.status == "waiting" && !mt.lastTick.IsZero()); !played && mt.status != "soon" {
		return
	}
	if mt.status == "done" {
		mt.status = "waiting"
		for _, o := range mt.members {
			o.playing = false
		}
	}
	if mt.status == "soon" {
		// Joining a round that is about to start.
		mem.ready = true
		if mem.autoLeave != nil {
			mem.autoLeave()
			mem.autoLeave = nil
		}
		m.sendMatch(mt, map[string]any{"t": "crown_ready_state", "match": mt.id, "ready": m.readyIDs(mt), "need": 0,
			"text": cl.Name() + " is ready to play. LET'S GO!"})
		return
	}
	m.markReady(mt, mem, cl.Name())
}

func (m *crowns) readyIDs(mt *crownMatch) []int64 {
	ids := []int64{}
	for _, o := range mt.members {
		if !o.gone && o.ready {
			ids = append(ids, o.ID)
		}
	}
	return ids
}

// markReady is dismissOverlaysAndStart 231-342 with can_start_game 579-602.
func (m *crowns) markReady(mt *crownMatch, mem *crownMember, name string) {
	mem.ready = true
	mem.fresh = false
	if mem.autoLeave != nil {
		mem.autoLeave()
		mem.autoLeave = nil
	}
	ready := m.readyIDs(mt)
	// Before the first round everyone in the arena must click; after one, Play Again is a choice (ours).
	unready := 0
	first := mt.round == 1 && mt.lastTick.IsZero()
	for _, o := range mt.members {
		// A teleporter arrival who has not clicked holds the start in any round (can_start_game 593-597).
		if !o.gone && !o.ready && (first || o.fresh) {
			unready++
		}
	}
	need := m.a.Players.Retry - len(ready)
	if need <= 0 && unready == 0 {
		m.sendMatch(mt, map[string]any{"t": "crown_ready_state", "match": mt.id, "ready": ready, "need": 0,
			"text": name + " is ready to play. LET'S GO!"})
		mt.status = "soon"
		m.sendMatch(mt, map[string]any{"t": "crown_soon", "match": mt.id, "in": crownsSoon.Milliseconds(), "text": "YAY! THE GAME IS STARTING SOON."})
		m.after(mt, crownsSoon, func() { m.countdown(mt) })
		return
	}
	text := name + " is ready to play. Need " + itoa(need) + " more."
	if need <= 0 {
		text = name + " is ready to play. Just waiting on a few more slackers to HIT THE START BUTTON."
	}
	m.sendMatch(mt, map[string]any{"t": "crown_ready_state", "match": mt.id, "ready": ready, "need": max(need, 0), "text": text})
}

// countdown is startWithMinimumPlayers + startCountdown (shared_instance_manager.js 345-358, 646-689).
func (m *crowns) countdown(mt *crownMatch) {
	if mt.status != "soon" {
		return
	}
	if len(m.readyIDs(mt)) < m.a.Players.Retry {
		mt.status = "waiting"
		m.sendMatch(mt, map[string]any{"t": "crown_ready_state", "match": mt.id, "ready": m.readyIDs(mt), "need": m.a.Players.Retry - len(m.readyIDs(mt)),
			"text": "You must wait for more players before this game can begin."})
		return
	}
	// The round's players are the ready ones; anyone still choosing is out of the game (ours).
	for _, o := range mt.members {
		if o.gone || o.ready {
			continue
		}
		if oc := m.h.ClientLocked(o.ID); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "crown_removed", "match": mt.id, "text": "You were removed from the game due to inactivity."})
		}
		m.drop(mt, o.ID)
	}
	if !mt.lastTick.IsZero() {
		mt.round++
	}
	for _, o := range mt.members {
		o.playing = !o.gone && o.ready
		o.ready = false
		o.ms, o.below, o.lockUntil = 0, false, time.Time{}
	}
	for i := range mt.locks {
		mt.locks[i] = time.Time{}
	}
	mt.it, mt.clock = 0, false
	if mt.round > 1 {
		m.sendMatch(mt, map[string]any{"t": "crown_round", "match": mt.id, "round": mt.round, "players": m.playersJSON(mt)})
	}
	mt.status = "countdown"
	m.sendMatch(mt, map[string]any{"t": "crown_countdown", "match": mt.id, "round": mt.round, "in": m.a.CountdownMs})
	m.after(mt, time.Duration(m.a.CountdownMs)*time.Millisecond, func() { m.goNow(mt) })
}

// goNow starts the round: initITGameInInstance and chooseIt (global_game.js 140-199).
func (m *crowns) goNow(mt *crownMatch) {
	if mt.status != "countdown" {
		return
	}
	mt.status = "running"
	mt.ticket = nil // GO: the ticket bought its game
	for _, o := range mt.members {
		o.spendOp = ""
	}
	now := m.h.Now()
	mt.lastTick, mt.lastState = now, now
	m.chooseIt(mt, 0)
	m.sense(mt, now)
	msg := m.stateJSON(mt, "crown_go")
	m.sendMatch(mt, msg)
	if mt.it != 0 {
		log.Printf("crowns %s round %d: GO, %s has the crown", mt.id, mt.round, mt.member(mt.it).Name)
	}
	m.arm(mt)
}

func (m *crowns) arm(mt *crownMatch) {
	if mt.ticker != nil {
		mt.ticker()
	}
	mt.ticker = m.h.After(crownsTickEvery, func() {
		mt.ticker = nil
		if mt.status != "running" {
			return
		}
		m.tick(mt)
		if mt.status == "running" {
			m.arm(mt)
		}
	})
}

// chooseIt gives the crown to a playing member in the arena, chosen at random (not except).
func (m *crowns) chooseIt(mt *crownMatch, except int64) {
	var pool []*crownMember
	for _, o := range mt.members {
		if o.playing && o.ID != except && m.present(mt, o) != nil {
			pool = append(pool, o)
		}
	}
	mt.clock = false
	if len(pool) == 0 {
		mt.it = 0
		return
	}
	m.setIt(mt, pool[m.pick(len(pool))])
}

// setIt is games_is_it + setIt: the new holder is locked for a second (games_it_game_lock(1)).
func (m *crowns) setIt(mt *crownMatch, mem *crownMember) {
	now := m.h.Now()
	mt.it, mt.itAt = mem.ID, now
	mem.lockUntil = now.Add(time.Duration(m.a.TagLockMs) * time.Millisecond)
	mt.clock = mem.below
}

// sense reads where everyone stands: below the play line or not (games_it_game_is_started 843-859).
func (m *crowns) sense(mt *crownMatch, now time.Time) {
	for _, o := range mt.members {
		oc := m.present(mt, o)
		if oc == nil || !o.playing {
			o.below = false
			continue
		}
		_, y := oc.Pos()
		o.below = y >= m.a.PlayLineY
	}
	if it := mt.member(mt.it); it != nil {
		mt.clock = it.below
	} else {
		mt.clock = false
	}
}

// tick is it_game_tick plus the collisions the source's client reported: the clock, tags and locks.
func (m *crowns) tick(mt *crownMatch) {
	now := m.h.Now()
	dt := now.Sub(mt.lastTick).Milliseconds()
	mt.lastTick = now
	it := mt.member(mt.it)
	// The interval counts with the holder where they stood at its start (as solo's tickCrowns).
	if it != nil && mt.clock && dt > 0 {
		it.ms = min(m.a.WinMs, it.ms+dt)
		if it.ms >= m.a.WinMs {
			m.end(mt, &it.crownRef, "won")
			return
		}
	}
	clockWas, itWas := mt.clock, mt.it
	if it == nil {
		// Nobody holds it (nobody was in the arena at GO): playerEntered 838-849 chooses one.
		m.chooseIt(mt, 0)
	}
	m.sense(mt, now)
	changed := clockWas != mt.clock || itWas != mt.it
	if m.tags(mt, now) || m.lockTouches(mt, now) {
		return // each sent the state
	}
	if changed || now.Sub(mt.lastState) >= crownsStateEvery {
		m.sendMatch(mt, m.stateJSON(mt, "crown_state"))
	}
}

// tags: someone touching an unlocked holder takes the crown (games_tag_player 362-380).
func (m *crowns) tags(mt *crownMatch, now time.Time) bool {
	it := mt.member(mt.it)
	ic := m.present(mt, it)
	if ic == nil || now.Before(it.lockUntil) {
		return false
	}
	hx, hy := ic.Pos()
	var best *crownMember
	bestD := math.Inf(1)
	for _, o := range mt.members {
		if o == it || !o.playing {
			continue
		}
		oc := m.present(mt, o)
		if oc == nil {
			continue
		}
		x, y := oc.Pos()
		dx, dy := math.Abs(x-hx), math.Abs(y-hy)
		if dx <= m.a.Tag.X+crownsSlack && dy <= m.a.Tag.Y && dx+dy < bestD {
			best, bestD = o, dx+dy
		}
	}
	if best == nil {
		return false
	}
	from := it
	m.setIt(mt, best)
	m.sense(mt, now)
	msg := m.stateJSON(mt, "crown_tag")
	msg["from"], msg["to"], msg["fromName"], msg["toName"] = from.ID, best.ID, from.Name, best.Name
	m.sendMatch(mt, msg)
	return true
}

// lockTouches: a ready Crown Game Lock is taken by whoever touches it (crown_game_lock.js onPlayerCollision).
func (m *crowns) lockTouches(mt *crownMatch, now time.Time) bool {
	sent := false
	for i, at := range mt.locks {
		if now.Before(at) {
			continue
		}
		lx, ly := m.a.Locks[i][0], m.a.Locks[i][1]
		for _, o := range mt.members {
			if !o.playing {
				continue
			}
			oc := m.present(mt, o)
			if oc == nil {
				continue
			}
			x, y := oc.Pos()
			if math.Abs(x-lx) > m.a.LockReach.X+crownsSlack || math.Abs(y-ly) > m.a.LockReach.Y {
				continue
			}
			mt.locks[i] = now.Add(time.Duration(m.a.LockRespawnMs) * time.Millisecond)
			locked := o.ID == mt.it
			if locked {
				o.lockUntil = now.Add(time.Duration(m.a.PickupLockMs) * time.Millisecond)
			}
			msg := m.stateJSON(mt, "crown_lock")
			msg["i"], msg["id"], msg["name"], msg["locked"], msg["x"], msg["y"] = i, o.ID, o.Name, locked, lx, ly
			m.sendMatch(mt, msg)
			sent = true
			break
		}
	}
	return sent
}

func (m *crowns) scoreRows(mt *crownMatch) []map[string]any {
	rows := []map[string]any{}
	for _, o := range mt.members {
		if o.playing && !o.gone {
			rows = append(rows, map[string]any{"id": o.ID, "name": o.Name, "ms": o.ms})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i]["ms"].(int64) > rows[j]["ms"].(int64) })
	return rows
}

func (m *crowns) stateJSON(mt *crownMatch, kind string) map[string]any {
	now := m.h.Now()
	mt.lastState = now
	locked := int64(0)
	if it := mt.member(mt.it); it != nil && now.Before(it.lockUntil) {
		locked = it.lockUntil.Sub(now).Milliseconds()
	}
	locks := make([]bool, len(mt.locks))
	for i, at := range mt.locks {
		locks[i] = !now.Before(at)
	}
	return map[string]any{"t": kind, "match": mt.id, "round": mt.round, "it": mt.it, "locked": locked, "clock": mt.clock,
		"scores": m.scoreRows(mt), "locks": locks}
}

// end settles a round for everyone (games_end_it_game 613-737; global_game.js cancel 735-763).
func (m *crowns) end(mt *crownMatch, winner *crownRef, why string) {
	if mt.status == "done" {
		return
	}
	backTo := m.ticketBack(mt)
	mt.status = "done"
	// race_log.go: every round won, and a game that ended without one.
	if winner != nil {
		noteRaceLocked(m.h, "crowns", "it_game", "won")
		mt.counted = true
	} else if !mt.counted {
		noteRaceLocked(m.h, "crowns", "it_game", "off")
		mt.counted = true
	}
	for _, stop := range mt.timers {
		stop()
	}
	mt.timers = nil
	if mt.ticker != nil {
		mt.ticker()
		mt.ticker = nil
	}
	if why != "won" && mt.life != nil {
		mt.life()
		mt.life = nil
	}
	scores := m.scoreRows(mt)
	for _, mem := range mt.members {
		mem.ready = false
		if mem.gone {
			continue
		}
		msg := map[string]any{"t": "crown_end", "match": mt.id, "round": mt.round, "winner": nil, "why": why, "scores": scores,
			"seconds": mem.ms / 1000, "played": mem.playing}
		if winner != nil {
			msg["winner"] = *winner
		}
		if backTo != 0 && mem.ID == backTo {
			// Owed: this end carries the ticket, so a page that drops now still hears it, once.
			msg["refund"], msg["ticket"] = true, crownsTicket
			m.h.OweLocked(mem.ID, "crown_end", mt.id, msg)
		} else if oc := m.h.ClientLocked(mem.ID); oc != nil {
			m.h.SendLocked(oc, msg)
		}
		m.refundUnstarted(mt, mem)
		pid := mem.ID
		if mem.autoLeave != nil {
			mem.autoLeave()
		}
		mem.autoLeave = m.h.After(crownsAutoLeave, func() { m.idle(mt, pid) })
	}
	if winner != nil {
		log.Printf("crowns %s round %d: %s won", mt.id, mt.round, winner.Name)
		m.reward(mt, *winner)
	} else {
		log.Printf("crowns %s round %d: over (%s)", mt.id, mt.round, why)
	}
	if why == "short" || why == "empty" || why == "timeout" || why == "restart" {
		// Nobody can play again in a game that ran out of players or time.
		mt.closed = true
		for _, mem := range mt.members {
			if !mem.gone && mem.autoLeave != nil {
				mem.autoLeave()
				mem.autoLeave = nil
			}
		}
		mt.timers = append(mt.timers, m.h.After(crownsLinger, func() { m.forget(mt) }))
	}
}

// reward pays the winner: the currants through the site's ledger, then crown_reward until acked.
func (m *crowns) reward(mt *crownMatch, w crownRef) {
	id := fmt.Sprintf("crowns-%s-%d-%d", mt.id, mt.round, w.ID)
	var winSec int64
	if mem := mt.members[w.ID]; mem != nil {
		winSec = mem.ms / 1000
	}
	msg := map[string]any{"t": "crown_reward", "id": id, "match": mt.id, "round": mt.round, "xp": m.a.Reward.XP, "currants": m.a.Reward.Currants, "seconds": winSec}
	// prizes.go: the winner and each other player's daily count of paid wins; past it the win pays nothing.
	var others []int64
	for _, mem := range mt.members {
		others = append(others, mem.ID)
	}
	if !m.h.prizeLocked("crowns", w.ID, others) {
		msg["xp"], msg["currants"], msg["prize"] = int64(0), int64(0), false
		m.owe(w.ID, id, msg)
		return
	}
	if m.ledger == nil || m.a.Reward.Currants <= 0 {
		if m.ledger == nil && !m.trusted {
			msg["currants"] = int64(0) // no ledger to put them in
		}
		m.owe(w.ID, id, msg)
		return
	}
	b, _ := json.Marshal(msg)
	c := &crownCredit{ID: id, Player: w.ID, Msg: b}
	m.credits[id] = c
	m.save()
	m.askCredit(c)
}

func (m *crowns) askCredit(c *crownCredit) {
	c.busy = true
	site := m.ledger
	id, player := c.ID, c.Player
	got := tradeGoods{Items: []tradeItem{}, Currants: m.a.Reward.Currants}
	m.spawn(func() {
		a := site.crowns(id, player, got)
		m.h.After(0, func() { m.credited(c, a) })
	})
}

func (m *crowns) credited(c *crownCredit, a ledgerAnswer) {
	c.busy = false
	if m.credits[c.ID] != c {
		return
	}
	var msg map[string]any
	json.Unmarshal(c.Msg, &msg)
	switch a.Status {
	case "settled":
	case "refused", "void":
		log.Printf("crowns reward %s: the ledger said %s; sent without currants", c.ID, a.Status)
		msg["currants"] = int64(0)
	default:
		c.tries++
		if c.tries <= 6 {
			wait := min(time.Minute, time.Second<<c.tries)
			log.Printf("crowns reward %s: no ledger answer (try %d): again in %s", c.ID, c.tries, wait)
			m.h.After(wait, func() {
				if m.credits[c.ID] == c && !c.busy {
					m.askCredit(c)
				}
			})
			return
		}
		log.Printf("crowns reward %s: no ledger answer after %d tries; sent without currants", c.ID, c.tries)
		msg["currants"] = int64(0)
	}
	delete(m.credits, c.ID)
	m.owe(c.Player, c.ID, msg) // saves
}

// owe keeps a reward for a player until they ack it (in -crowns-file), and sends it now when they are online.
func (m *crowns) owe(player int64, id string, msg map[string]any) {
	for _, o := range m.owed[player] {
		if o.ID == id {
			return
		}
	}
	b, _ := json.Marshal(msg)
	list := append(m.owed[player], crownOwed{ID: id, Msg: b})
	if len(list) > crownsMaxOwed {
		list = list[len(list)-crownsMaxOwed:]
	}
	m.owed[player] = list
	m.save()
	if cl := m.h.ClientLocked(player); cl != nil {
		m.h.pushLocked(cl, b)
	}
}

// —— Persistence (-crowns-file) ——

// useFile loads the state file at path ("" keeps everything in memory, as does a file that cannot be
// read at all). One that does not parse is moved aside and the module starts empty and goes on saving
// (persist.go readStateFile, the rule of every state file).
func (m *crowns) useFile(path string) {
	m.path = path
	if path == "" {
		return
	}
	var st crownsSaved
	ok, err := readStateFile("crowns", path, &st)
	if err != nil {
		log.Printf("crowns %s: %v (rewards are kept in memory only)", path, err)
		m.path = ""
		return
	}
	if ok {
		m.keep(st)
	}
	n := 0
	for _, l := range m.owed {
		n += len(l)
	}
	if n > 0 || len(m.credits) > 0 || len(m.refunds) > 0 {
		log.Printf("crowns %s: %d rewards owed, %d wins to credit, %d teleporter spends to give back", path, n, len(m.credits), len(m.refunds))
	}
}

// keep takes what a state file held, dropping anything that is not a reward this module makes.
func (m *crowns) keep(st crownsSaved) {
	for player, list := range st.Owed {
		kept := []crownOwed{}
		for _, o := range list {
			if player > 0 && crownsOwedRe.MatchString(o.ID) && json.Valid(o.Msg) {
				kept = append(kept, o)
			}
		}
		if len(kept) > 0 {
			m.owed[player] = kept
		}
	}
	for id, c := range st.Credits {
		if c != nil && c.ID == id && c.Player > 0 && crownsIDRe.MatchString(id) && json.Valid(c.Msg) {
			m.credits[id] = c
		}
	}
	for op, rf := range st.Refunds {
		if rf != nil && rf.Op == op && rf.User > 0 && crownsSpendRe.MatchString(op) {
			m.refunds[op] = rf
		}
	}
}

// save hands the whole state to the writer (statewrite.go, off the hub lock); false when it could not be marshalled.
func (m *crowns) save() bool {
	if m.path == "" {
		return true
	}
	b, err := json.Marshal(crownsSaved{Owed: m.owed, Credits: m.credits, Refunds: m.refunds})
	if err == nil {
		err = writeStateSoon(m.path, b)
	}
	if err != nil {
		log.Printf("crowns %s: %v", m.path, err)
		return false
	}
	return true
}

// —— A spent ticket's fate (G349, as races.go) ——

// setFate remembers what became of a challenge, forgetting fates no page came back for.
func (m *crowns) setFate(id int64, refund bool) {
	now := m.h.Now()
	for k, f := range m.fates {
		if now.Sub(f.at) > crownsFateKeep {
			delete(m.fates, k)
		}
	}
	m.fates[id] = crownFate{refund: refund, at: now}
}

// pending answers a page holding a spent Game of Crowns Ticket for a challenge it never saw end (a
// reload, a dropped socket, a croak mid-start): an open challenge is called off and refunded
// (crown_failed is the answer; onDisconnect does the same), a filled one is left to its start
// (crown_match or crown_failed answers); a game made means spent, and a member
// still in it is out (instance.js player_logout 380-394 -> playerLeft; the others play on); else the
// fate kept, and a challenge the server never knew never became a game.
func (m *crowns) pending(cl *Client, _ json.RawMessage) {
	if !m.allow(cl) {
		return
	}
	id := cl.ID()
	if inv, ok := m.invites[id]; ok {
		// A filled challenge starts in a moment with whoever is online then (this page too): its
		// crown_match or crown_failed is the answer.
		if !inv.full {
			m.withdraw(id, crownsRefunded)
			delete(m.fates, id)
		}
		return
	}
	refund := true
	if mt := m.matchOf[id]; mt != nil {
		refund = false
		m.drop(mt, id)
	} else if f, ok := m.fates[id]; ok {
		refund = f.refund
	}
	delete(m.fates, id)
	out := map[string]any{"t": "crown_ticket", "refund": refund}
	if refund {
		out["text"] = crownsRefunded
	}
	m.h.SendLocked(cl, out)
}

func (m *crowns) ack(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil || !crownsOwedRe.MatchString(msg.ID) {
		return
	}
	list := m.owed[cl.ID()]
	for i, o := range list {
		if o.ID == msg.ID {
			list = append(list[:i:i], list[i+1:]...)
			if len(list) == 0 {
				delete(m.owed, cl.ID())
			} else {
				m.owed[cl.ID()] = list
			}
			m.save()
			return
		}
	}
}

func (m *crowns) forget(mt *crownMatch) {
	if m.matches[mt.id] != mt {
		return
	}
	if !mt.counted {
		noteRaceLocked(m.h, "crowns", "it_game", "nobody") // race_log.go: a teleporter's game its players left before it began
		mt.counted = true
	}
	for _, stop := range mt.timers {
		stop()
	}
	if mt.ticker != nil {
		mt.ticker()
	}
	if mt.life != nil {
		mt.life()
	}
	for _, mem := range mt.members {
		if mem.grace != nil {
			mem.grace()
		}
		if mem.autoLeave != nil {
			mem.autoLeave()
		}
		if m.matchOf[mem.ID] == mt {
			delete(m.matchOf, mem.ID)
		}
	}
	delete(m.matches, mt.id)
}

// drop takes a member out of the match (global_game.js playerLeft 803-813 for it_game).
func (m *crowns) drop(mt *crownMatch, id int64) {
	mem := mt.member(id)
	if mem == nil || mem.gone {
		return
	}
	if mt.status == "running" && mem.playing {
		if oc := m.h.ClientLocked(id); oc != nil {
			m.h.SendLocked(oc, map[string]any{"t": "crown_left", "match": mt.id, "round": mt.round, "seconds": mem.ms / 1000})
		}
	}
	mem.gone = true
	mem.ready = false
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
	m.refundUnstarted(mt, mem)
	live := 0
	for _, o := range mt.members {
		if !o.gone {
			live++
		}
	}
	switch mt.status {
	case "running":
		playing := 0
		for _, o := range mt.members {
			if !o.gone && o.playing {
				playing++
			}
		}
		if playing == 0 {
			m.end(mt, nil, "empty")
		} else if mt.it == id {
			m.chooseIt(mt, id)
			m.sense(mt, m.h.Now())
			m.sendMatch(mt, m.stateJSON(mt, "crown_state"))
		} else {
			m.sendMatch(mt, m.stateJSON(mt, "crown_state"))
		}
	case "waiting", "soon", "countdown":
		if mt.open {
			// A teleporter's game waits for more (shared_instance_manager.js: it stays open to
			// playerJoinInstance); a start under way checks again (startWithMinimumPlayers 345-358),
			// a countdown runs on (startGame does not look). The last one out ends it (below).
			if mt.status == "waiting" {
				for _, o := range mt.members {
					if !o.gone && o.ready {
						o.ready = false
						m.markReady(mt, o, o.Name)
						break
					}
				}
			}
		} else if live < m.a.Players.Retry {
			// Nobody else can join a ticket instance: under three, the game is off (ours).
			m.end(mt, nil, "short")
		} else if mt.status == "waiting" && mt.round == 1 && mt.lastTick.IsZero() {
			// Everyone left may already be ready.
			for _, o := range mt.members {
				if !o.gone && o.ready {
					o.ready = false
					m.markReady(mt, o, o.Name)
					break
				}
			}
		}
	}
	if live == 0 {
		m.forget(mt)
	}
}

// idle is games_auto_leave (inc_games.js 2301-2306).
func (m *crowns) idle(mt *crownMatch, id int64) {
	mem := mt.member(id)
	if mem == nil || mem.gone || mem.ready || (mt.status != "waiting" && mt.status != "done") {
		return
	}
	if oc := m.h.ClientLocked(id); oc != nil {
		m.h.SendLocked(oc, map[string]any{"t": "crown_removed", "match": mt.id, "text": "You were removed from the game due to inactivity."})
	}
	m.drop(mt, id)
}

func (m *crowns) leave(cl *Client, frame json.RawMessage) {
	var msg struct {
		Match string `json:"match"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	if mt, _ := m.matchFor(cl, msg.Match); mt != nil {
		m.drop(mt, cl.ID())
	}
}

// —— Hooks ——

func (m *crowns) onConnect(cl *Client) {
	for _, o := range m.owed[cl.ID()] {
		m.h.SendLocked(cl, o.Msg)
	}
	// A win a restart left unanswered by the ledger: ask again (idempotent per id).
	if m.ledger != nil {
		for _, c := range m.credits {
			if c.Player == cl.ID() && !c.busy {
				m.askCredit(c)
			}
		}
	}
	// A teleporter spend a restart left owed back: ask again (crowns_teleporter.go).
	for _, rf := range m.refunds {
		if rf.User == cl.ID() {
			m.askRefund(rf)
		}
	}
}

func (m *crowns) onJoin(cl *Client) {
	id := cl.ID()
	if mt := m.matchOf[id]; mt != nil {
		mem := mt.member(id)
		if cl.Street() == mt.street {
			if mem != nil && mem.grace != nil {
				mem.grace()
				mem.grace = nil
			}
		} else {
			// Off to another street: out of the game (instance.js player_exited_location).
			m.drop(mt, id)
		}
	}
	for _, inv := range m.invites {
		if inv.street == cl.Street() && !inv.full && inv.from.ID != id {
			m.h.SendLocked(cl, m.challengedMsg(inv))
		}
	}
}

func (m *crowns) onLeave(cl *Client, street string) {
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

func (m *crowns) startGrace(mt *crownMatch, id int64) {
	mem := mt.member(id)
	if mem == nil || mem.gone || mem.grace != nil {
		return
	}
	if mt.status == "done" {
		m.drop(mt, id)
		return
	}
	// A holder who drops passes the crown at once (playerLeft on logout).
	if mt.status == "running" && mt.it == id {
		m.chooseIt(mt, id)
		m.sense(mt, m.h.Now())
		m.sendMatch(mt, m.stateJSON(mt, "crown_state"))
	}
	mem.grace = m.h.After(crownsGrace, func() {
		mem.grace = nil
		m.drop(mt, id)
	})
}

func (m *crowns) onDisconnect(cl *Client) {
	id := cl.ID()
	if _, ok := m.invites[id]; ok {
		m.withdraw(id, "")
	}
	delete(m.asks, id)
	if mt := m.matchOf[id]; mt != nil {
		m.startGrace(mt, id)
	}
}
