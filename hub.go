package main

import (
	"encoding/json"
	"log"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode"
)

// The protocol, one JSON object per text frame, "t" naming the kind.
//
// Client to server:
//
//	{"t":"auth","ticket":"…"}                          first frame, within authWait
//	{"t":"join","street":"GA5…","x":0,"y":0,"dir":1,"anim":"idle","look":{…}}
//	{"t":"move","x":0,"y":0,"dir":1,"anim":"walk"}
//	{"t":"chat","text":"hi"}
//	{"t":"typing"}                                     started a Local chat line (no text)
//	{"t":"emote","e":"wave"}
//	{"t":"leave"}                                      off the street, still connected
//	{"t":"look","look":{…}}                            a new outfit on the street joined, no leave or join (#935)
//	{"t":"ping"}
//
// Server to client:
//
//	{"t":"hello","you":{"id":7,"name":"Ada"},"cone":true,"wait":34400,"halls":true,"hallExtras":false,"aptTowers":[]}  cone only for a player under the cone of silence;
//	                                                    wait: ms a shared act's answer can take at worst (ledger.go actAnswerWait);
//	                                                    halls: the group hall work is on (hall_features.go; false: the game turns its own off)
//	                                                    crowd: true from a server that takes crowd_watch and crowd_call (crowd_quests.go)
//	{"t":"cone","on":false}                             the site lifted or laid the cone since hello
//	{"t":"street","street":"GA5…","players":[Player…]}  everyone else there, after a join
//	{"t":"joined","player":Player}
//	{"t":"left","id":7}
//	{"t":"looked","id":7,"look":{…}}                   Ada changed her outfit (hello's "look": this server takes "look")
//	{"t":"moved","id":7,"x":0,"y":0,"dir":1,"anim":"walk","ts":1730000000123}
//	{"t":"said","id":7,"name":"Ada","text":"hi","at":1730000000000,"lid":1730000000123}  text through the word filter (wordfilter.go); lid the line's id for reactions (reactions.go)
//	{"t":"typing","id":7}                              Ada is typing a Local chat line: "…" over her for typingShow
//	{"t":"emoted","id":7,"e":"wave"}
//	{"t":"error","code":"…","message":"…"}
//	{"t":"pong"}
//	{"t":"teleport","street":"GA5…","x":0,"y":0,"by":"admin"}  an administrator moved you (teleport.go; the site's call, never a client's)
//	{"t":"admin_message"|"booted"|"admin_give"|"admin_refill",…}  the administrators' console (admin.go; the site's calls, never a client's)
//	{"t":"renamed","id":7,"name":"Ada Two","was":"Ada"}  a character changed their name (rename.go; the site's call), to everyone
//
// One live session per character: a second socket for the same player closes the
// first with closeReplaced. One character per login in the game: a login's
// alternate characters (Claims.Acct) share it, and a second character of the
// same login connecting a game socket closes the first character's with
// closeOtherCharacter (4012, "Playing as another character"; the game does not
// reconnect on it). The website's /chat/ sockets (web.go) are never closed by
// it. An administrator's boot closes with closeBooted (4010), a ban with
// closeBanned (4011), which also refuses a banned account at auth; a ban on a
// login covers every character of it (admin.go).
//
// The typing mark (register G366) is main.js doLocalChatStart 1677-1694: a
// player starting a Local chat line (ChatArea.as 529-537, local_chat_start) puts
// the typing_in_location_overlay over their head for everyone else on the
// location for 5 s (duration 5000, apiSendAnnouncementX: not the typer), and
// their line clears it (doLocalChat 1758, overlay_dismiss). The client sends one
// per line, at most each 4 s (ChatArea.as ACTIVITY_TIMER 4000); the server
// relays at most one each typingEvery, with no text, and not between players
// where either blocks the other (blockedBetween).
//
// The cone of silence (register G480) holds in Local chat as in the channels:
// no mark for a player under it (main.js doLocalChatStart 1679), and their line
// goes to nobody and comes back as "Sorry, you're currently suspended from this
// chat." (doLocalChat 1708-1710), before any Feat or hi hears it. It is the
// "chat" cone (isInConeOfSilence with no type, player.js 2927-2934), never the
// help cone. The hub's word comes from the signed ticket at connect and the
// newest signed groups list after (channels.go), so a client that sends no list,
// or an old one, can't speak its way out. hello carries "cone", and
// {"t":"cone","on":true} tells the game when a new list changes it.
//
// A new outfit is a "look" frame, Glitch's avatar_update (players/inc_avatar.js 704-714; glitch-client
// NCMsgHandler.as do_AVATAR_UPDATE): the location hears the new look and nothing else (#935). Before it
// the game joined the street again, so everyone saw "left" then "is here", and every module's leave hook
// ran (a hall line place, a race or Crowns challenge, a Mayhem grace). hello carries "look": true so a
// game knows this server takes it (an older server's game joins again).
//
// Shared systems (quoins, street objects, parties, …) are modules (modules.go),
// each in a file of its own with its message kinds listed in its header.

const (
	maxStreet   = 32
	maxLook     = 4096
	maxChat     = 1000 // InputField.as 32 MAX_CHARS: the original chat box took 1,000; the site's history keeps as many (ChatHistory::TEXT_MAX)
	maxAnim     = 24
	sendBuffer  = 512
	movesPerSec = 20
	// #1367 (R31): how long a client keeps recent positions on its current street, so a drop queued
	// behind save/network latency while the player walked on still settles where they dropped it.
	posHistWindow = 20 * time.Second
	posHistCap    = movesPerSec * 20
	chatBurst     = 5
	chatEvery   = time.Second
	typingEvery = 4 * time.Second // ChatArea.as:65 ACTIVITY_TIMER 4000

	// Ours: street joins a socket may make, about two a second with a burst of four (a door, a
	// teleport and the subway one after another). A join past it is not refused: it waits for the next
	// token, and a newer join replaces one still waiting, so the player always lands on the street they
	// asked for last. Every "left" broadcast follows a join, so this bounds those too.
	joinBurst = 4
	joinEvery = 500 * time.Millisecond

	// Ours: "looked" broadcasts a socket may cause (each carries up to maxLook bytes to the street). A
	// look past it is kept and sent once the next token comes, the newest look then.
	lookBurst = 4
	lookEvery = time.Second

	// Bubble words (bubbleWordRe) a socket may send: four a second with a burst of eight (a verb
	// started, cancelled and started again), apart from chat's allowance.
	bubbleBurst = 8
	bubbleEvery = 250 * time.Millisecond
)

// joinAsk is a join frame's street and pose.
type joinAsk struct {
	Street string
	X, Y   *float64
	Dir    int
	Anim   string
	Look   json.RawMessage
}

var (
	streetRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)
	wordRe   = regexp.MustCompile(`^[a-z0-9_]{1,24}$`)
	// The game's bubble words (js/realtime-client.js SKILL_BUBBLE_WORD, js/skill-bubbles.js):
	// sp_<overlay>_<s>, sp_i_<item>_<s> or sp_im_<item>_<s> (an item's art, mirrored), sp_off_0.
	bubbleWordRe = regexp.MustCompile(`^sp_[a-z_]{1,19}_\d{1,2}$`)
)

// Player is one character as the others on a street see them.
type Player struct {
	ID   int64           `json:"id"`
	Name string          `json:"name"`
	X    float64         `json:"x"`
	Y    float64         `json:"y"`
	Dir  int             `json:"dir"`
	Anim string          `json:"anim"`
	Look json.RawMessage `json:"look,omitempty"`
}

// posSample is one position a client held on its current street (#1367).
type posSample struct {
	at   time.Time
	x, y float64
}

// Client is one signed-in socket. The hub owns every field but send and done.
type Client struct {
	id     int64
	acct   int64 // the login (Claims.Acct; the character's own id when it has none). Never sent to anyone.
	name   string
	lvl    int  // Claims.Lvl: the ledger's level when the ticket was made (0: not given)
	adm    bool // Claims.Adm: a site administrator (birthday.go: the party radio's lock)
	team   bool // Claims.Team: on the site's team (seats.go: the /code seat)
	lab     bool // labTier >= 1: Testers' Lab access (tester_lab.go, seats.go: /code)
	labTier int  // 1..5 Testers' Lab progression tier (Claims.Adm -> 5, Claims.LabTier clamped 1..5, legacy Claims.Lab -> 1)
	send   chan []byte
	done   chan struct{}
	closed bool
	why    int // close code once closed

	street  string
	player  Player
	posHist []posSample // recent positions on street within posHistWindow (#1367)
	tpTo    string      // the street an administrator's teleport sent this player to, for its one join (teleport.go, streetgate.go)

	moveWindow time.Time
	moveCount  int
	joinRate   bucket      // joinBurst, joinEvery
	bubbleRate bucket      // bubbleBurst, bubbleEvery
	joinNext   *joinAsk    // a join waiting for joinRate
	joinWait   func() bool // its timer
	lookRate   bucket      // lookBurst, lookEvery
	lookWait   func() bool // a "looked" waiting for lookRate
	chatTokens float64
	chatAt     time.Time
	typingAt   time.Time
	moveW      moveWatch // movewatch.go

	// web.go: a socket from the website's /chat/ (Claims.Via "web"), never in clients or on a street.
	web     bool
	ww      *webWatch
	webRate bucket

	// For the close line (closeNoteLocked): when the socket connected, the last few frames queued
	// (only their slices are kept; a slow close reads their kinds), what the hub's close saw, and
	// the writer's own failure (main.go write, set off the hub lock).
	at     time.Time
	recent [4][]byte
	nsent  int
	detail string
	wfail  atomic.Pointer[string]
}

// Hub holds every connected character and the street each stands on.
type Hub struct {
	now func() time.Time

	mu      sync.Mutex
	clients map[int64]*Client
	// groupsOut is who was taken out of which group ([player, group] to when, unix seconds): buddy_chats.go.
	groupsOut map[[2]int64]int64
	streets map[string]map[int64]*Client
	logins  map[int64]int64 // login id to the one character of it with a game socket now (closeOtherCharacter)

	// Modules (modules.go): extra message kinds and lifecycle hooks, all run under mu.
	handlers     map[string]func(cl *Client, frame json.RawMessage)
	onConnect    []func(cl *Client)
	onJoin       []func(cl *Client)
	onLeave      []func(cl *Client, street string)
	onDisconnect []func(cl *Client)
	onShutdown   []func()
	onRestart    []func()  // restart_notice.go
	restartAt    time.Time // when the announced restart is due; zero with none
	onChat       []func(cl *Client, text string)
	joinGates    []func(cl *Client, street string) (ok bool, code, message string)
	afterFunc    func(d time.Duration, fn func()) func() bool
	provided     map[string]any // hooks one module offers another (Registry.Provide)

	// web.go: the website's sockets by character (any number of tabs), and presence.go's inputs:
	// the account's "Appear offline" (from its last ticket or the site's presence_hide call) and when
	// each character last did something on any of its sockets.
	webs    map[int64]map[*Client]bool
	onWeb   []func(cl *Client, event string)
	off     map[int64]bool
	offAt   map[int64]int64
	inputAt map[int64]time.Time

	// swears.go: the players who are sent ordinary swearing uncovered, and when that was last said.
	swears   map[int64]bool
	swearsAt map[int64]int64

	// The cone of silence's word for Local chat: the newest signed one per character (G480).
	cones map[int64]coneWord

	// prizes.go: the day's paid wins per pair of players.
	prizes *prizeBook

	// owe.go: every character's results kept until their page acks them (OweLocked).
	owe *oweBook

	// movewatch.go: entry points, last places seen and the log's notes (made on first use).
	moveBook *moveBook

	// The close lines' reconnect-loop watch (closeNoteLocked, noteConnectLocked): connects per character a minute.
	rates      map[int64]*connRate
	ratesSwept time.Time

	// Deferred slow-client evictions: pushLocked inside a broadcast loop marks slow clients closed
	// and queues them here instead of calling leaveLocked re-entrantly mid-iteration.
	evictDepth int
	evictQueue []*Client
}

// coneWord is whether a character is under the chat cone, as of a signed ticket or groups list made at iat.
type coneWord struct {
	on  bool
	iat int64
}

// setConeLocked takes the site's word on a character's chat cone unless a newer word already
// stands (a saved list resent after a newer ticket says nothing). True when the cone changed.
func (h *Hub) setConeLocked(id int64, on bool, iat int64) bool {
	was, known := h.cones[id]
	if known && iat < was.iat {
		return false
	}
	h.cones[id] = coneWord{on: on, iat: iat}
	return was.on != on
}

func NewHub(now func() time.Time) *Hub {
	if now == nil {
		now = time.Now
	}
	h := &Hub{now: now, clients: map[int64]*Client{}, streets: map[string]map[int64]*Client{}, logins: map[int64]int64{}, handlers: map[string]func(*Client, json.RawMessage){}, afterFunc: realAfter, provided: map[string]any{},
		webs: map[int64]map[*Client]bool{}, off: map[int64]bool{}, offAt: map[int64]int64{}, swears: map[int64]bool{}, swearsAt: map[int64]int64{}, inputAt: map[int64]time.Time{}, cones: map[int64]coneWord{}, rates: map[int64]*connRate{}}
	newOweBook(h).Register(&Registry{h: h}) // owe.go: results kept until the page acks them, for every module
	for _, m := range modules {
		m(h).Register(&Registry{h: h})
	}
	// After every module's own hook: a character with no socket left has no presence (web.go).
	h.onDisconnect = append(h.onDisconnect, func(cl *Client) {
		h.forgetIdleLocked(cl.id)
		if h.logins[cl.acct] == cl.id && h.clients[cl.id] == nil {
			delete(h.logins, cl.acct)
		}
	})
	return h
}

// Shutdown runs each module's shutdown hook once, under mu, after the HTTP server has stopped:
// state saved within a second of a change is written now, not lost with the process.
func (h *Hub) Shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, fn := range h.onShutdown {
		fn()
	}
}

// Stats counts characters online and streets with someone on them.
func (h *Hub) Stats() (players, streets int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients), len(h.streets)
}

// Connect adds a character, closing any socket it already had, and the game socket of any other
// character of the same login (closeOtherCharacter): that one goes offline as if it had left.
func (h *Hub) Connect(c Claims) *Client {
	labTier := 0
	switch {
	case c.Adm:
		labTier = 5
	case c.LabTier > 0:
		labTier = min(5, max(1, c.LabTier))
	case c.Lab:
		labTier = 1
	}
	cl := &Client{id: c.Sub, acct: c.login(), name: c.Name, lvl: c.Lvl, adm: c.Adm, team: c.Team, lab: labTier >= 1, labTier: labTier, send: make(chan []byte, sendBuffer), done: make(chan struct{}), chatTokens: chatBurst, chatAt: h.now(), at: h.now()}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.noteConnectLocked(cl)
	if other := h.logins[cl.acct]; other != 0 && other != cl.id {
		if oc := h.clients[other]; oc != nil && oc.acct == cl.acct {
			h.leaveLocked(oc)
			delete(h.clients, other)
			for _, fn := range h.onDisconnect {
				fn(oc)
			}
			h.closeLocked(oc, closeOtherCharacter)
		}
	}
	// A socket that replaces this character's old one (a reload, a second browser, a reconnect before
	// the old socket's read noticed it was dead) is the character's from here on, before the old one
	// leaves its street: whatever the leave hooks send the character (radiance.go's radiate_done)
	// reaches the page that is there to hear it (R3, 2026-12-06), after its hello.
	old := h.clients[c.Sub]
	h.clients[c.Sub] = cl
	if old != nil && old.acct != cl.acct && h.logins[old.acct] == old.id {
		delete(h.logins, old.acct)
	}
	h.logins[cl.acct] = cl.id
	off := h.setOffLocked(c.Sub, c.Off, c.Iat)
	swears := h.setSwearsLocked(c.Sub, c.Swears, c.Iat)
	h.inputAt[c.Sub] = h.now()
	h.setConeLocked(c.Sub, c.Cone, c.Iat)
	h.applyModClaimLocked(c.Sub, c.Mod, c.Iat) // moderation.go
	hello := map[string]any{"t": "hello", "you": map[string]any{"id": cl.id, "name": cl.name}, "off": off, "wait": actAnswerWait().Milliseconds(), "look": true, "crowd": true, "raceAll": true, "swears": swears, "halls": hallFeatures, "hallExtras": hallExtras && hallFeatures, "aptTowers": aptTowersOfHub(h), "upkeep": upkeepOfHub(h)}
	if h.modConeLocked(c.Sub) {
		hello["cone"] = true
	}
	h.queueLocked(cl, hello)
	if old != nil {
		h.leaveLocked(old)
		h.closeLocked(old, closeReplaced)
	}
	for _, fn := range h.onConnect {
		fn(cl)
	}
	return cl
}

// Disconnect removes a socket that ended on its own.
func (h *Hub) Disconnect(cl *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[cl.id] == cl {
		h.leaveLocked(cl)
		delete(h.clients, cl.id)
		for _, fn := range h.onDisconnect {
			fn(cl)
		}
	}
	h.closeLocked(cl, 0)
}

// hubLagWarn logs slow hub lock waits or holds at most once per hubLagLogEvery in production.
const (
	hubLagWarn     = 50 * time.Millisecond
	hubLagLogEvery = 30 * time.Second
)

var hubLagLogAt atomic.Int64

func noteSlowHubLock(kind string, wait, hold time.Duration) {
	if testing.Testing() || (wait < hubLagWarn && hold < hubLagWarn) {
		return
	}
	now := time.Now().UnixNano()
	prev := hubLagLogAt.Load()
	if now-prev < int64(hubLagLogEvery) || !hubLagLogAt.CompareAndSwap(prev, now) {
		return
	}
	log.Printf("hub lag: kind=%s wait=%dms hold=%dms", kind, wait.Milliseconds(), hold.Milliseconds())
}

// Handle acts on one frame from a client.
func (h *Hub) Handle(cl *Client, frame []byte) {
	start := time.Now()
	defer healthNoteLag(start) // health.go: the slowest frame a minute (deferred first, so it runs after the unlock)
	var m struct {
		T      string          `json:"t"`
		Street string          `json:"street"`
		X      *float64        `json:"x"`
		Y      *float64        `json:"y"`
		Dir    int             `json:"dir"`
		Anim   string          `json:"anim"`
		Look   json.RawMessage `json:"look"`
		Text   string          `json:"text"`
		E      string          `json:"e"`
	}
	if json.Unmarshal(frame, &m) != nil {
		h.reply(cl, "bad_frame", "That message was not JSON.")
		return
	}
	lockStart := time.Now()
	h.mu.Lock()
	lockedAt := time.Now()
	wait := lockedAt.Sub(lockStart)
	defer func() {
		hold := time.Since(lockedAt)
		h.mu.Unlock()
		noteSlowHubLock(m.T, wait, hold)
	}()
	if cl.closed {
		return
	}
	if cl.web {
		h.handleWebLocked(cl, m.T, frame) // web.go: the website's few kinds
		return
	}
	if inputKinds[m.T] {
		h.touchLocked(cl.id) // presence.go: not idle
		// playtime.go: the game's inputs only (web sockets returned above). A move that changes only the
		// animation is the standing avatar's own idle animations (the game sends them for minutes), not the player.
		if m.T != "move" || cl.street == "" || coord(m.X) != cl.player.X || coord(m.Y) != cl.player.Y || sign(m.Dir) != cl.player.Dir {
			h.playInputLocked(cl)
		}
	}
	switch m.T {
	case "join":
		if !streetRe.MatchString(m.Street) {
			h.replyLocked(cl, "bad_street", "That street name is not one the game uses.")
			return
		}
		ask := &joinAsk{Street: m.Street, X: m.X, Y: m.Y, Dir: m.Dir, Anim: m.Anim, Look: m.Look}
		if cl.joinNext != nil || !cl.joinRate.take(h.now(), joinBurst, joinEvery) {
			h.holdJoinLocked(cl, ask)
			return
		}
		h.joinLocked(cl, ask)
	case "move":
		if cl.street == "" || !h.allowMoveLocked(cl) {
			return
		}
		nx, ny := coord(m.X), coord(m.Y)
		now := h.now()
		h.watchMoveLocked(cl, nx, ny) // movewatch.go: a log, never a refusal
		if nx != cl.player.X || ny != cl.player.Y {
			cl.recordPos(now, cl.player.X, cl.player.Y)
		}
		cl.player.X, cl.player.Y, cl.player.Dir, cl.player.Anim = nx, ny, sign(m.Dir), word(m.Anim, cl.player.Anim)
		cl.recordPos(now, nx, ny)
		h.broadcastEphemeralLocked(cl, map[string]any{"t": "moved", "id": cl.id, "x": cl.player.X, "y": cl.player.Y, "dir": cl.player.Dir, "anim": cl.player.Anim, "ts": now.UnixMilli()})
	case "chat":
		text := cleanChatLines(m.Text) // chat_lines.go
		if cl.street == "" || text == "" {
			return
		}
		if h.modConeLocked(cl.id) { // main.js doLocalChat 1708-1710; a moderator's chat silence too (moderation.go)
			h.logChatLocked("local", cl.street, cl, text, "silenced", nil) // chatlog.go; before the reply, which may drop a client that stopped reading
			h.replyLocked(cl, "suspended", chanSuspended)
			return
		}
		if !h.allowChatLocked(cl) {
			h.logChatLocked("local", cl.street, cl, text, "slow_down", nil) // chatlog.go; before the reply, which may drop a client that stopped reading
			h.replyLocked(cl, "slow_down", "Slow down a little.")
			return
		}
		shown := filterWords(text) // wordfilter.go (the remake's own addition): nobody hears a bad word, the log keeps it
		msg := map[string]any{"t": "said", "id": cl.id, "name": cl.name, "text": shown, "at": h.now().UnixMilli()}
		// reactions.go: the line's id, for reactions; everyone on the street now has the line.
		here := make([]int64, 0, len(h.streets[cl.street]))
		for id := range h.streets[cl.street] {
			here = append(here, id)
		}
		if lid := h.chatLineIDLocked("local", cl.street, cl.id, here); lid > 0 {
			msg["lid"] = lid
		}
		loose := looseWords(text) // swears.go: for those who asked, and nobody else
		h.queueLocked(cl, h.wordsFor(cl, msg, loose))
		h.sayStreetLocked(cl, msg, loose)
		h.logChatLocked("local", cl.street, cl, text, "", nil)
		for _, fn := range h.onChat {
			fn(cl, chatOneLine(shown))
		}
	case "typing":
		now := h.now()
		if cl.street == "" || h.modConeLocked(cl.id) || (!cl.typingAt.IsZero() && now.Sub(cl.typingAt) < typingEvery) { // the cone: main.js doLocalChatStart 1679
			return
		}
		cl.typingAt = now
		b, _ := json.Marshal(map[string]any{"t": "typing", "id": cl.id})
		h.beginBroadcastLocked()
		for id, o := range h.streets[cl.street] {
			if id != cl.id && !blockedBetween(h, cl.id, id) {
				h.pushLocked(o, b)
			}
		}
		h.endBroadcastLocked()
	case "emote":
		e := word(m.E, "")
		if cl.street == "" || e == "" {
			return
		}
		// An item's or a skill package's bubble over the player (a musicblock, a tool at work) is a
		// fixed word, never text: it has its own allowance, so chatting (or a chat silence) never
		// keeps it from the street, as Glitch's announcements had no chat gate (musicblock_*.js 153,
		// inc_skill_packages.js 294-314). Any other word stays on the chat allowance.
		if bubbleWordRe.MatchString(e) {
			if !cl.bubbleRate.take(h.now(), bubbleBurst, bubbleEvery) {
				return
			}
		} else if !h.allowChatLocked(cl) {
			return
		}
		h.broadcastLocked(cl, map[string]any{"t": "emoted", "id": cl.id, "e": e})
	case "look":
		h.lookLocked(cl, m.Look)
	case "leave":
		h.dropJoinLocked(cl)
		h.leaveLocked(cl)
	case "ping":
		h.queueLocked(cl, map[string]any{"t": "pong"})
	case "active":
		// A key or a click in the game: all it does is count as an input, which inputKinds did above.
	default:
		if fn := h.handlers[m.T]; fn != nil {
			fn(cl, frame)
			return
		}
		h.replyLocked(cl, "bad_frame", "That message kind is not one the server knows.")
	}
}

// joinLocked puts cl on a street (the join frame): the street's players to cl, cl to them.
func (h *Hub) joinLocked(cl *Client, m *joinAsk) {
	if len(m.Look) > maxLook || (len(m.Look) > 0 && !json.Valid(m.Look)) {
		m.Look = nil
	}
	m.Look = labCoatLook(cl, m.Look)
	for _, gate := range h.joinGates {
		if ok, code, message := gate(cl, m.Street); !ok {
			h.replyLocked(cl, code, message)
			return
		}
	}
	h.leaveLocked(cl)
	cl.street = m.Street
	cl.player = Player{ID: cl.id, Name: cl.name, X: coord(m.X), Y: coord(m.Y), Dir: sign(m.Dir), Anim: word(m.Anim, "idle"), Look: m.Look}
	cl.clearPosHist()
	cl.recordPos(h.now(), cl.player.X, cl.player.Y)
	h.watchJoinLocked(cl) // movewatch.go: a log, never a refusal
	room := h.streets[m.Street]
	if room == nil {
		room = map[int64]*Client{}
		h.streets[m.Street] = room
	}
	others := make([]Player, 0, len(room))
	for _, o := range room {
		others = append(others, o.player)
	}
	room[cl.id] = cl
	h.queueLocked(cl, map[string]any{"t": "street", "street": m.Street, "players": others})
	h.broadcastLocked(cl, map[string]any{"t": "joined", "player": cl.player})
	for _, fn := range h.onJoin {
		fn(cl)
	}
}

// lookLocked is a new outfit on the street (the "look" frame; avatar_update, inc_avatar.js 704-714):
// the others hear "looked" and nothing leaves or arrives, so no leave or join hook runs (#935). The
// look is kept for whoever arrives after, and goes with a join still waiting.
func (h *Hub) lookLocked(cl *Client, look json.RawMessage) {
	if len(look) == 0 || len(look) > maxLook || !json.Valid(look) {
		return
	}
	look = labCoatLook(cl, look)
	if cl.joinNext != nil {
		cl.joinNext.Look = look
	}
	if cl.street == "" {
		return
	}
	cl.player.Look = look
	if cl.lookWait != nil {
		return // a "looked" is due: it takes the newest look
	}
	if cl.lookRate.take(h.now(), lookBurst, lookEvery) {
		h.broadcastLocked(cl, map[string]any{"t": "looked", "id": cl.id, "look": cl.player.Look})
		return
	}
	cl.lookWait = h.After(lookEvery, func() {
		cl.lookWait = nil
		if cl.closed || cl.street == "" {
			return
		}
		cl.lookRate.take(h.now(), lookBurst, lookEvery)
		h.broadcastLocked(cl, map[string]any{"t": "looked", "id": cl.id, "look": cl.player.Look})
	})
}

// holdJoinLocked keeps a join past joinRate until the next token (a newer one replaces it).
func (h *Hub) holdJoinLocked(cl *Client, ask *joinAsk) {
	cl.joinNext = ask
	if cl.joinWait != nil {
		return
	}
	cl.joinWait = h.After(joinEvery, func() {
		cl.joinWait = nil
		next := cl.joinNext
		if next == nil || cl.closed {
			cl.joinNext = nil
			return
		}
		if !cl.joinRate.take(h.now(), joinBurst, joinEvery) {
			h.holdJoinLocked(cl, next)
			return
		}
		cl.joinNext = nil
		h.joinLocked(cl, next)
	})
}

// dropJoinLocked forgets a join still waiting (the player left the street meanwhile).
func (h *Hub) dropJoinLocked(cl *Client) {
	cl.joinNext = nil
	if cl.joinWait != nil {
		cl.joinWait()
		cl.joinWait = nil
	}
}

func (h *Hub) reply(cl *Client, code, message string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.replyLocked(cl, code, message)
}

func (h *Hub) replyLocked(cl *Client, code, message string) {
	h.queueLocked(cl, map[string]any{"t": "error", "code": code, "message": message})
}

func (h *Hub) leaveLocked(cl *Client) {
	if cl.street == "" {
		return
	}
	room := h.streets[cl.street]
	if room[cl.id] == cl {
		delete(room, cl.id)
		h.broadcastLocked(cl, map[string]any{"t": "left", "id": cl.id})
		if len(room) == 0 {
			delete(h.streets, cl.street)
		}
	}
	street := cl.street
	cl.street = ""
	cl.clearPosHist()
	for _, fn := range h.onLeave {
		fn(cl, street)
	}
}

// broadcastLocked sends to everyone on cl's street but cl.
func (h *Hub) broadcastLocked(cl *Client, msg any) {
	room := h.streets[cl.street]
	if len(room) == 0 {
		return
	}
	b, _ := json.Marshal(msg)
	h.beginBroadcastLocked()
	for id, o := range room {
		if id != cl.id {
			h.pushLocked(o, b)
		}
	}
	h.endBroadcastLocked()
}

// broadcastEphemeralLocked sends a droppable frame (such as "moved") to everyone on cl's street
// but cl: recipients whose send queue is at least half full drop the frame instead of being evicted.
func (h *Hub) broadcastEphemeralLocked(cl *Client, msg any) {
	room := h.streets[cl.street]
	if len(room) == 0 {
		return
	}
	b, _ := json.Marshal(msg)
	for id, o := range room {
		if id != cl.id {
			h.pushEphemeralLocked(o, b)
		}
	}
}

func (h *Hub) queueLocked(cl *Client, msg any) {
	h.movePlacedLocked(cl, msg) // movewatch.go
	b, _ := json.Marshal(msg)
	h.pushLocked(cl, b)
}

func (h *Hub) beginBroadcastLocked() {
	h.evictDepth++
}

func (h *Hub) endBroadcastLocked() {
	h.evictDepth--
	h.drainEvictionsLocked()
}

// pushEphemeralLocked queues a droppable frame unless cl's send queue is already at least half full.
func (h *Hub) pushEphemeralLocked(cl *Client, b []byte) {
	if cl.closed {
		return
	}
	if len(cl.send) >= cap(cl.send)/2 {
		return
	}
	select {
	case cl.send <- b:
		cl.recent[cl.nsent%len(cl.recent)] = b
		cl.nsent++
	default:
	}
}

// pushLocked drops a client that has stopped reading rather than stall the street.
// Inside a broadcast loop (evictDepth > 0), cleanup is deferred until the loop ends so a slow
// client never triggers re-entrant leaveLocked broadcasts mid-iteration.
func (h *Hub) pushLocked(cl *Client, b []byte) {
	if cl.closed {
		return
	}
	select {
	case cl.send <- b:
		cl.recent[cl.nsent%len(cl.recent)] = b
		cl.nsent++
	default:
		// The close line (main.go) says how far behind and what was being sent.
		cl.detail = "queue=" + itoa(len(cl.send)) + " last=" + strings.Join(cl.recentKindsLocked(), ",")
		h.closeLocked(cl, closeSlow)
		h.evictQueue = append(h.evictQueue, cl)
		if h.evictDepth == 0 {
			h.drainEvictionsLocked()
		}
	}
}

func (h *Hub) drainEvictionsLocked() {
	if h.evictDepth > 0 || len(h.evictQueue) == 0 {
		return
	}
	h.evictDepth++
	defer func() { h.evictDepth-- }()
	for len(h.evictQueue) > 0 {
		batch := h.evictQueue
		h.evictQueue = nil
		for _, cl := range batch {
			h.evictSlowLocked(cl)
		}
	}
}

func (h *Hub) evictSlowLocked(cl *Client) {
	if cl.web {
		h.dropWebLocked(cl)
		return
	}
	h.leaveLocked(cl)
	if h.clients[cl.id] == cl {
		delete(h.clients, cl.id)
		for _, fn := range h.onDisconnect {
			fn(cl)
		}
	}
}

// RoomLocked is how many more frames cl's send queue takes before pushLocked drops it as too far behind.
func (h *Hub) RoomLocked(cl *Client) int {
	if cl == nil || cl.closed {
		return 0
	}
	return cap(cl.send) - len(cl.send)
}

// liveClientLocked is whether cl (a game socket or a website socket) is still open in the hub.
func (h *Hub) liveClientLocked(cl *Client) bool {
	if cl == nil || cl.closed {
		return false
	}
	if cl.web {
		if cl.ww == nil || cl.ww.exp.Before(h.now()) {
			return false
		}
		return h.webs[cl.id][cl]
	}
	return h.clients[cl.id] == cl
}

func (h *Hub) closeLocked(cl *Client, why int) {
	if cl.closed {
		return
	}
	cl.closed = true
	cl.why = why
	close(cl.done)
}

func (cl *Client) clearPosHist() {
	cl.posHist = nil
}

func (cl *Client) recordPos(now time.Time, x, y float64) {
	if n := len(cl.posHist); n > 0 {
		if last := &cl.posHist[n-1]; last.x == x && last.y == y {
			last.at = now
			return
		}
	}
	cut := 0
	for cut < len(cl.posHist) && now.Sub(cl.posHist[cut].at) > posHistWindow {
		cut++
	}
	if cut > 0 {
		copy(cl.posHist, cl.posHist[cut:])
		cl.posHist = cl.posHist[:len(cl.posHist)-cut]
	}
	if len(cl.posHist) >= posHistCap {
		copy(cl.posHist, cl.posHist[1:])
		cl.posHist = cl.posHist[:posHistCap-1]
	}
	cl.posHist = append(cl.posHist, posSample{at: now, x: x, y: y})
}

func (h *Hub) allowMoveLocked(cl *Client) bool {
	now := h.now()
	if now.Sub(cl.moveWindow) >= time.Second {
		cl.moveWindow, cl.moveCount = now, 0
	}
	cl.moveCount++
	return cl.moveCount <= movesPerSec
}

func (h *Hub) allowChatLocked(cl *Client) bool {
	now := h.now()
	cl.chatTokens = math.Min(chatBurst, cl.chatTokens+now.Sub(cl.chatAt).Seconds()/chatEvery.Seconds())
	cl.chatAt = now
	if cl.chatTokens < 1 {
		return false
	}
	cl.chatTokens--
	return true
}

func coord(v *float64) float64 {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return 0
	}
	return math.Round(math.Max(-1e6, math.Min(1e6, *v))*10) / 10
}

func sign(d int) int {
	if d < 0 {
		return -1
	}
	return 1
}

func word(s, fallback string) string {
	if wordRe.MatchString(s) {
		return s
	}
	return fallback
}

func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == ' ' || r == ' ' {
			return -1
		}
		return r
	}, s)
}

// cleanLine is s as one line: every run of white space one space, no control characters.
func cleanLine(s string) string {
	return strings.Join(strings.Fields(stripControl(strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " "))), " ")
}

// cleanChat keeps words to one trimmed line of at most maxChat characters (cutChat). What people say to
// each other keeps its line breaks: cleanChatLines (chat_lines.go).
func cleanChat(s string) string { return cutChat(cleanLine(s)) }

// chatLinkWrap wraps a link to an item or a place in a chat line: "!##TS##!item|apple|Apple!##TS##!"
// (the game's js/chat-game-links.js; Glitch's RightSideManager.as CLIENT_LINK_WRAP 76). The server
// passes links through as words; only the game reads them.
const chatLinkWrap = "!##TS##!"

// —— Close lines and the reconnect-loop watch ——
//
// Every socket that ends logs one line (main.go socket calls CloseNote), the
// hub's own closes and the ones it never saw coming alike:
//
//	realtime: close player=7 name="Ada" via=game code=4008 reason="too far behind" after=3.4s queue=64 last=project_given,project_given,project_reward,pong
//	realtime: close player=7 name="Ada" via=game code=1009 reason="read limit: read limited at 8193 bytes" after=41m2s
//	realtime: close player=7 name="Ada" via=game code=1006 reason="write: failed to write msg: …" after=2h3m
//	realtime: close player=7 name="Ada" via=game code=1001 reason="" after=12m40s
//	realtime: close player=7 name="Ada" via=game code=4012 reason="Playing as another character" after=5m2s
//
// code is the WebSocket close code (the hub's 4001/4008/4010/4011/4012, the peer's
// own, 1009 for a frame over the read limit, 1006 for a socket that dropped
// with no close frame). A character that connects more than reconnectLoopMax
// times in a minute is in a loop: one warning a minute names it, with the last
// close, and its close lines stop until it settles:
//
//	realtime: reconnect loop player=7 name="Ada" connects=6 in 1m0s, 0 close lines held back; last close code=4008 reason="too far behind" queue=64 last=…
//
// Refused sockets (no ticket, a bad one, a suspended account) log as
// "realtime: refused …", at most refusedLogMax lines a minute.

const (
	reconnectLoopMax = 5
	refusedLogMax    = 20
)

// connRate counts one character's connects in a minute.
type connRate struct {
	start  time.Time // the minute counted from
	n      int       // connects since start
	held   int       // close lines not logged since the last warning
	warned time.Time // the last loop warning
	last   string    // the last close: code=… reason=… [detail]
}

// noteConnectLocked counts a game socket's connect and warns, once a minute, of a reconnect loop.
func (h *Hub) noteConnectLocked(cl *Client) {
	now := h.now()
	if now.Sub(h.ratesSwept) >= time.Minute {
		h.ratesSwept = now
		for id, r := range h.rates {
			if now.Sub(r.start) >= 2*time.Minute && now.Sub(r.warned) >= 2*time.Minute {
				delete(h.rates, id)
			}
		}
	}
	r := h.rates[cl.id]
	if r == nil {
		r = &connRate{}
		h.rates[cl.id] = r
	}
	if now.Sub(r.start) >= time.Minute {
		r.start, r.n = now, 0
	}
	r.n++
	if r.n > reconnectLoopMax && (r.warned.IsZero() || now.Sub(r.warned) >= time.Minute) {
		log.Printf("realtime: reconnect loop player=%d name=%q connects=%d in %s, %d close lines held back; last close %s", cl.id, cl.name, r.n, now.Sub(r.start).Round(time.Second), r.held, r.last)
		r.warned, r.held = now, 0
	}
}

// looping: is this character in a reconnect loop now (its close lines are held back)?
func (r *connRate) looping(now time.Time) bool {
	return r != nil && ((r.n > reconnectLoopMax && now.Sub(r.start) < time.Minute) || (!r.warned.IsZero() && now.Sub(r.warned) < 2*time.Minute))
}

// CloseNote logs one line for a socket that ended (main.go socket). code and reason are what the
// socket saw (the peer's close, a read or write failure); a close the hub made itself (cl.why)
// takes their place. It also counts the close for the health sample.
func (h *Hub) CloseNote(cl *Client, code int, reason string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeNoteLocked(cl, code, reason)
}

func (h *Hub) closeNoteLocked(cl *Client, code int, reason string) {
	healthDisconnects.Add(1)
	if cl.why != 0 {
		code, reason = cl.why, closeReasons[cl.why]
	} else if w := cl.wfail.Load(); w != nil {
		code, reason = 1006, *w
	}
	via := "game"
	if cl.web {
		via = "web"
	}
	what := "code=" + itoa(code) + " reason=" + strconv.Quote(reason)
	if cl.detail != "" {
		what += " " + cl.detail
	}
	now := h.now()
	if !cl.web {
		if r := h.rates[cl.id]; r != nil {
			r.last = what
			if r.looping(now) {
				r.held++
				return
			}
		}
	}
	after := time.Duration(0)
	if !cl.at.IsZero() {
		after = now.Sub(cl.at).Round(100 * time.Millisecond)
	}
	log.Printf("realtime: close player=%d name=%q via=%s %s after=%s", cl.id, cl.name, via, what, after)
}

// closeReasons are the hub's close codes as the socket sends them (main.go write).
var closeReasons = map[int]string{
	closeReplaced:       "this character connected somewhere else",
	closeOtherCharacter: "Playing as another character",
	closeSlow:           "too far behind",
	closeBooted:         "an administrator signed you out",
	closeBanned:         "this account is suspended",
}

// recentKindsLocked: the kinds ("t") of the last few frames queued for cl, oldest first.
func (cl *Client) recentKindsLocked() []string {
	out := []string{}
	n := len(cl.recent)
	for i := 0; i < n; i++ {
		k := cl.nsent - n + i
		if k < 0 {
			continue
		}
		var m struct {
			T string `json:"t"`
		}
		if json.Unmarshal(cl.recent[k%n], &m) != nil || m.T == "" {
			m.T = "?"
		}
		out = append(out, m.T)
	}
	return out
}

// refusedLog throttles the refused-socket lines: at most refusedLogMax a minute, then a count.
var refusedLog struct {
	sync.Mutex
	start time.Time
	n     int
	held  int
}

// RefusedNote logs a socket refused before it was a client (main.go auth, a suspended account).
func RefusedNote(code int, reason string, after time.Duration) {
	healthDisconnects.Add(1)
	refusedLog.Lock()
	defer refusedLog.Unlock()
	now := time.Now()
	if now.Sub(refusedLog.start) >= time.Minute {
		if refusedLog.held > 0 {
			log.Printf("realtime: refused %d more sockets in the last minute (lines held back)", refusedLog.held)
		}
		refusedLog.start, refusedLog.n, refusedLog.held = now, 0, 0
	}
	refusedLog.n++
	if refusedLog.n > refusedLogMax {
		refusedLog.held++
		return
	}
	log.Printf("realtime: refused code=%d reason=%s after=%s", code, strconv.Quote(reason), after.Round(100*time.Millisecond))
}
