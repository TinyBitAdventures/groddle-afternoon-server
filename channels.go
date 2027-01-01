package main

// Channels and group chat (register G326): the game-wide chat channels of the
// original (Global Chat, Live Help and its newbie twin, the Trade Channel)
// and the chat of player groups. A channel in the source is a group with a
// fixed tsid that anyone may open (config_prod.js:1290-1294
// live_help_groups, newbie_live_help_groups, global_chat_groups,
// trade_chat_groups; players/inc_groups.js:319-404 handles them before
// membership); a player group's chat is open to its members only
// (inc_groups.js:325 this.groups.groups[tsid]). The groups themselves (name,
// members, invites) are the site's (groddle-afternoon-site src/Groups.php,
// tables groddle_groups and groddle_group_members): this module never takes
// a group list from a client. The site signs one (the same secret and
// signing as the realtime ticket) and the game hands it over; from then on
// the socket may open the chat of those groups only, and of the channels
// the site says this player may use.
//
// Client to server:
//
//	{"t":"groups_watch","token":"…"}                  the list the site signed (groddle/v1/groups answers one); again after each join or leave
//	{"t":"channel_join","channel":"global"}           global | help | trade | greeters | group:<id>
//	{"t":"channel_leave","channel":"global"}
//	{"t":"channel_say","channel":"global","text":"hi"}
//	{"t":"channel_who","channel":"group:12"}          the source's /who in a group pane (main.js:5573-5582)
//
// Server to client:
//
//	{"t":"groups_status","groups":[12],"channels":["global","help"],"newbie":true,"open":["global"]}   after each watch
//	{"t":"channel_joined","channel":"global","history":[{"id":7,"name":"Ada","text":"hi","at":…,"lid":…,"r":[…]}]}  the last chanHistory lines, with their reactions as you may see them (reactions.go)
//	{"t":"channel_left","channel":"group:12"}                                                      you left, or may no longer be there
//	{"t":"channel_said","channel":"global","id":7,"name":"Ada","text":"hi","at":1730000000000,"lid":…}  to everyone in it, you too; lid the line's id for reactions
//	        ("web":true on a line said from the website, webchat.go; history lines carry it too)
//	{"t":"channel_note","channel":"group:12","text":"Ada has joined"}                              the source's lines from "God"
//	{"t":"channel_note","channel":"global","text":"…","at":…}                                      a server notice (notice: the featured street project, projects_featured.go);
//	        kept in the chat's history as {"note":true,"text":"…","at":…} (id 0, no name); every notice but a
//	        roster reaches the website's /chat/ readers of that chat too, live only (webNote)
//	{"t":"group_renamed","group":12,"name":"Zebra Club"}                                           the site renamed a group of yours (group_rename.go, with a note in its chat)
//	{"t":"group_invited","group":12,"name":"Zebra Club","by":"Ada"}                                a member invited you to a group (group_invite.go, the site's call)
//	{"t":"error","code":"channels","message":"…"}
//
// The watch token is base64url(JSON) "." base64url(HMAC-SHA256(secret, the
// first part)), with JSON {"k":"groups","sub":7,"g":"…","c":"global,newbie,trade",
// "s":"","iat":…,"exp":…}: g the player's group ids (buddies.go buddyIDs: sorted,
// differences, base 36, comma separated), c the channels the site lets them use
// (global always; newbie or help by level; trade with the upgrade; greeters for an
// opted-in greeter), s their cone of silence ("chat", "help" or both, comma
// separated), o the groups of g they are the administrator or an officer of
// (written as g is; hall_radio.go), and gr ("f" a full greeter, "t" a greeter in training; absent for
// anyone else: greeters.go). A realtime ticket and a buddy list have another "k",
// so neither is a group list.
//
// Rules kept from the source:
//   - Live Help: a player under level 11 gets the newbie channel, others the
//     regular one (main.js:579-585); both show as "Live Help". The site
//     decides from the save's level; the game asks for "help".
//   - Trade Channel: only with the Trade Channelling upgrade
//     (player.js:3404 canJoinTradeChat; main.js:591-594).
//   - Greeters: the greeters' group chat (config_prod.js:1273 greeter_group;
//     main.js:5794 logs it as channel 'greeters'), open to greeters only. Being
//     in it is one of isFreeGreeter's tests (player.js:2788, greeters.go).
//   - Who is in a channel is not announced; a player group tells its chat who
//     has joined and left, and tells the one joining who is there
//     (group.js:1008-1052 chat_join / chat_leave, chat_get_roster_msg
//     1105-1123). /who answers the roster in either (main.js:5573-5582).
//   - Saying something needs you in that chat: "You're not in that group"
//     (group.js:1054-1061); a group you are not in is "Group not found"
//     (inc_groups.js:329, 346).
//   - The cone of silence: "Sorry, you're currently suspended from this
//     chat." in Global Chat and the Trade Channel (main.js:5821, 5833), and
//     the help cone in Live Help (main.js:5809). Group chat has no cone. The
//     chat cone reaches Local chat too (hub.go, main.js:1708-1710).
//   - Going offline leaves every chat (inc_groups.js:371-391 groups_logout).
//   - Blocking: the source delivers a blocked player's lines and the client
//     drops them (RightSideManager.as:218-223 chatUpdate, pc.ignored), so the
//     game hides them (buddies-feature realtimeHidden); nothing is refused here.
//
// Ours: each chat keeps its last chanHistory lines, sent to whoever opens it
// (a channel room's across a restart too, channels_persist.go -channels-file;
// the site keeps every line for good, chatstore.go);
// a /who in a channel names at most chanWhoNames players; rates; the chat a
// player has open survives a new socket for the same character (a reload).

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	chanHistory      = 50  // lines each chat keeps for whoever opens it
	chanWhoNames     = 500 // names a /who in a big channel lists before "and N others" (matches presenceMax)
	chanMaxGroups    = 64 // group ids one token may carry (the site's limit is 20, config_prod.js:39 max_groups)
	chanSayBurst     = 3
	chanSayEvery     = time.Second
	chanJoinBurst    = 12
	chanJoinEvery    = time.Second
	chanWatchBurst   = 6
	chanWatchEvery   = 5 * time.Second
	chanSuspended    = "Sorry, you're currently suspended from this chat." // main.js:5809, 5821, 5833
	chanNotIn        = "You're not in that group"                          // group.js:1058
	chanGroupMissing = "Group not found"                                   // inc_groups.js:329, 346, 365
)

// The source's channel rooms (config_prod.js:1290-1294); a group's room is its name, "group:<id>".
var chanRooms = map[string]bool{"global": true, "help": true, "newbie": true, "trade": true, "greeters": true}

// chanGreeterWords are the token's gr values (greeters.go): "" nobody, "f" a full greeter, "t" a trainee.
var chanGreeterWords = map[string]bool{"": true, "f": true, "t": true}

// chanSecretForTest is the secret in tests (the flag is not parsed there).
var chanSecretForTest []byte

func init() { modules = append(modules, newChannels) }

type chatRevision struct {
	Text       string `json:"text"`
	At         int64  `json:"at"`
	ReplacedAt int64  `json:"replacedAt"`
}

type chanLine struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Text      string         `json:"text"`
	At        int64          `json:"at"`
	Edited    int64          `json:"edited,omitempty"`    // chatedit.go: when the author last edited this line
	Revisions []chatRevision `json:"revisions,omitempty"` // chatedit.go: prior versions for all viewers
	Lid       int64          `json:"lid,omitempty"`       // reactions.go
	R         []reaction     `json:"r,omitempty"`         // in a history sent to one player: the reactions they may see
	Web       bool           `json:"web,omitempty"`       // said from the website's /chat/ (webchat.go)
	Th        *threadSum     `json:"th,omitempty"`        // in a history sent to one player: its thread's replies as they may see them (threads.go)
	Note      bool           `json:"note,omitempty"`      // the server's own notice (notice below): no speaker, shown as a note
	Event     map[string]any `json:"event,omitempty"`     // events.go: optional interactive Host an Event card attached to channel_note
	loose     string         // swears.go: its words for those who asked for them; in this process only, never in any JSON
}

type chanRoom struct {
	members map[int64]bool
	history []chanLine
}

type chanWatch struct {
	groups  map[int64]bool
	leads   map[int64]bool  // the groups they are the administrator or an officer of (chanClaims.O)
	rooms   map[string]bool // the channel rooms this player may open
	silence map[string]bool // "chat", "help"
	exp     time.Time
	gr      string // greeters.go: "f", "t" or ""
	iat     int64  // when the site signed it (greeters.go: an administrator's later word stands over it)
	free    bool   // chat_slow.go: the team or a chat helper, whom slow mode does not hold
}

type channels struct {
	h      *Hub
	secret []byte
	watch  map[int64]*chanWatch
	rooms  map[string]*chanRoom
	open   map[int64]map[string]string // player -> the chat as the game names it -> its room
	rates  map[string]*bucket
	slow   *chatSlow // chat_slow.go

	rosterFor int64 // who a roster is being made for (names): you are in your own, hidden or not

	// channels_persist.go: the channel rooms' lines across a restart (#1613).
	histPath  string
	histSaved []byte                  // the file's content as last written
	histDirty bool                    // true when a channel room's lines or reactions changed since last save
	histRx    map[int64]chanHistoryRx // loaded lines not yet handed to the reactions module
}

func newChannels(h *Hub) Module {
	secret := chanSecretForTest
	if !testing.Testing() {
		path := ""
		if f := flag.Lookup("secret-file"); f != nil {
			path = expandHome(f.Value.String())
		}
		// No secret leaves group chat off: every watch is refused, so no chat opens.
		secret, _ = readSecret(path)
	}
	m := &channels{h: h, secret: secret, watch: map[int64]*chanWatch{}, rooms: map[string]*chanRoom{},
		open: map[int64]map[string]string{}, rates: map[string]*bucket{}, slow: newChatSlow()}
	m.initHistory() // channels_persist.go
	return m
}

func (m *channels) Register(r *Registry) {
	r.Handle("groups_watch", m.watchMsg)
	r.Handle("channel_join", m.join)
	r.Handle("channel_leave", m.leave)
	r.Handle("channel_say", m.say)
	r.Handle("channel_who", m.who)
	r.OnDisconnect(m.disconnected)
	r.OnShutdown(func() { m.saveHistory() }) // channels_persist.go
	// reactions.go: who has a channel line (everyone in the room now), and whether id may react there.
	r.Provide("channels.audience", m.audience)
	r.Provide("channels.self", m) // webchat.go, chatdelete.go
	r.Provide("channels.notice", m.notice)
	r.Provide("channels.noticeEvent", m.noticeEvent)
	// group_hall_streets.go (G1312): whether the site's signed list has a player in a group.
	r.Provide("channels.inGroup", m.inGroup)
	r.Provide("channels.leadsGroup", m.leadsGroup) // hall_radio.go
	// greeters.go: the greeter word in a player's list, whether they have a room open, and a line said as them.
	r.Provide("channels.greeter", m.greeter)
	r.Provide("channels.inRoom", m.inRoom)
	r.Provide("channels.sayAs", m.sayAs)
}

// greeter is the gr of player id's live list (signed by the site, not run out) and when it was
// signed; ok false when they have none.
func (m *channels) greeter(id int64) (gr string, iat int64, ok bool) {
	w := m.watch[id]
	if w == nil || w.exp.Before(m.h.Now()) {
		return "", 0, false
	}
	return w.gr, w.iat, true
}

// inRoom: player id has room open now (any chat name of theirs that leads there).
func (m *channels) inRoom(room string, id int64) bool {
	r := m.rooms[room]
	return r != nil && r.members[id]
}

// sayAs says text in channel ch as cl, as if they had typed it (greeters.go: "I got <name>!",
// inc_prompts.js:169 groups_chat). False when they do not have that chat open.
func (m *channels) sayAs(cl *Client, ch, text string) bool {
	if m.open[cl.ID()][ch] == "" {
		return false
	}
	return m.sayText(cl, ch, text)
}

// inGroup: player id's live groups list (signed by the site, not run out) has group.
func (m *channels) inGroup(id, group int64) bool {
	w := m.watch[id]
	return w != nil && !w.exp.Before(m.h.Now()) && w.groups[group]
}

// leadsGroup: player id is in group, and its administrator or an officer, by the same list.
func (m *channels) leadsGroup(id, group int64) bool {
	return m.inGroup(id, group) && m.watch[id].leads[group]
}

// notice posts the server's own line in a channel room (ours: Glitch's Global had no server lines):
// everyone in the room now gets it as a channel_note, and it is kept in the room's history (id 0,
// note) for whoever opens the chat later. Nobody can react to it or reply to it (no lid), and it
// is not sent to the site's long-term chat history, which keeps players' lines.
func (m *channels) notice(room, text string) {
	m.noticeEvent(room, text, nil)
}

func (m *channels) noticeEvent(room, text string, event map[string]any) {
	if !chanRooms[room] || text == "" {
		return
	}
	r := m.rooms[room]
	if r == nil {
		r = &chanRoom{members: map[int64]bool{}}
		m.rooms[room] = r
	}
	at := m.h.Now().UnixMilli()
	r.history = append(r.history, chanLine{Text: text, At: at, Note: true, Event: event})
	if over := len(r.history) - chanHistory; over > 0 {
		r.history = append([]chanLine{}, r.history[over:]...)
	}
	m.markHistoryDirty(room)
	// Each member gets it under the name they opened the chat by (Live Help's two rooms are both "help").
	ids := make([]int64, 0, len(r.members))
	for id := range r.members {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		ch := room
		for name, rm := range m.open[id] {
			if rm == room {
				ch = name
			}
		}
		frame := map[string]any{"t": "channel_note", "channel": ch, "text": text, "at": at}
		if event != nil {
			frame["event"] = event
		}
		m.send(id, frame)
	}
	m.webNote(room, text, at, event, 0)
}

// webNote gives a notice to the website's /chat/ readers of its room (web.go), live only: it is kept nowhere
// for them. They get it as the game does (channel_note), a group's only for its members by their signed list
// (readsRoom). by is the player it is about or from (0: nobody's): it is not sent to their own pages, nor to
// a reader who blocks them, whose page draws none of their lines either. Of an event's card only the invite
// code goes, for the link the game's own line has.
func (m *channels) webNote(room, text string, at int64, event map[string]any, by int64) {
	ch := room
	if room == "newbie" {
		ch = "help" // as the page names it, as the game does (roomFor)
	}
	msg := map[string]any{"t": "channel_note", "channel": ch, "text": text, "at": at}
	skip := by
	if event != nil {
		if code, _ := event["code"].(string); code != "" {
			msg["event"] = map[string]any{"code": code}
		}
		if host, _ := event["hostId"].(int64); host > 0 {
			by, skip = host, 0 // the host's own page shows the line, as their game does
		}
	}
	m.h.webRoomSkipLocked(room, msg, by, skip)
}

// audience is room's members when id may react to its lines there ("" why), else why not.
func (m *channels) audience(room string, id int64) ([]int64, string) {
	r := m.rooms[room]
	w := m.watch[id]
	open := false
	for _, rm := range m.open[id] {
		if rm == room {
			open = true
		}
	}
	if r == nil || !r.members[id] || !open || w == nil || w.exp.Before(m.h.Now()) {
		return nil, chanNotIn
	}
	if ((room == "global" || room == "trade") && w.silence["chat"]) || ((room == "help" || room == "newbie") && w.silence["help"]) || m.h.modSilencedRoomLocked(id, room) {
		return nil, chanSuspended
	}
	ids := make([]int64, 0, len(r.members))
	for who := range r.members {
		ids = append(ids, who)
	}
	return ids, ""
}

// chanLog notes a refusal in the server log (quiet under go test).
func chanLog(format string, args ...any) {
	if !testing.Testing() {
		log.Printf("channels: "+format, args...)
	}
}

// —— Tokens ——

type chanClaims struct {
	K   string `json:"k"`
	Sub int64  `json:"sub"`
	G   string `json:"g"`
	O   string `json:"o"` // I948: those of g they are the administrator or an officer of (absent from an older site)
	C   string `json:"c"`
	S   string `json:"s"`
	Gr  string `json:"gr"`
	Sl  string `json:"slow"` // chat_slow.go: the slow channels, and whether they hold this player
	Fr  int    `json:"free"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

var (
	errChanOff     = errors.New("group chat is not set up on this server")
	errChanToken   = errors.New("that is not a token the site signed")
	errChanExpired = errors.New("that token has expired")
	errChanOwner   = errors.New("that token is not yours")
)

func (m *channels) verify(token string, owner int64) (chanClaims, error) {
	var c chanClaims
	if len(m.secret) == 0 {
		return c, errChanOff
	}
	body, sig, ok := strings.Cut(token, ".")
	if !ok || body == "" || sig == "" {
		return c, errChanToken
	}
	want := hmac.New(sha256.New, m.secret)
	want.Write([]byte(body))
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, want.Sum(nil)) {
		return c, errChanToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.K != "groups" || c.Sub <= 0 {
		return chanClaims{}, errChanToken
	}
	if c.Sub != owner {
		return chanClaims{}, errChanOwner
	}
	if c.Exp < m.h.Now().Unix() {
		return chanClaims{}, errChanExpired
	}
	return c, nil
}

func chanWords(s string, allowed map[string]bool) (map[string]bool, bool) {
	out := map[string]bool{}
	if s == "" {
		return out, true
	}
	for _, w := range strings.Split(s, ",") {
		if !allowed[w] {
			return nil, false
		}
		out[w] = true
	}
	return out, true
}

// —— Names ——

// roomFor is the room behind the chat the game names, for this watcher: "" when it is none of theirs.
func (m *channels) roomFor(w *chanWatch, channel string) (room string, group int64) {
	switch channel {
	case "global", "trade", "greeters":
		if w.rooms[channel] {
			return channel, 0
		}
	case "help":
		// main.js:579-585: the newbie channel under level 11, else the regular one.
		if w.rooms["newbie"] {
			return "newbie", 0
		}
		if w.rooms["help"] {
			return "help", 0
		}
	default:
		if id, ok := groupChannel(channel); ok && w.groups[id] {
			return channel, id
		}
	}
	return "", 0
}

// groupChannel reads "group:<id>".
func groupChannel(channel string) (int64, bool) {
	rest, ok := strings.CutPrefix(channel, "group:")
	if !ok || rest == "" || len(rest) > 19 || rest[0] == '0' {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

func isGroupRoom(room string) bool { return strings.HasPrefix(room, "group:") }

func groupRoom(id int64) string { return "group:" + strconv.FormatInt(id, 10) }

func knownChannel(channel string) bool {
	if channel == "global" || channel == "help" || channel == "trade" || channel == "greeters" {
		return true
	}
	_, ok := groupChannel(channel)
	return ok
}

// —— Helpers ——

func (m *channels) send(id int64, msg any) {
	if cl := m.h.ClientLocked(id); cl != nil {
		m.h.SendLocked(cl, msg)
	}
}

// broadcast sends msg to everyone in room but except (0: everyone).
func (m *channels) broadcast(room string, msg any, except int64) {
	m.broadcastFrom(room, msg, except, 0)
}

func (m *channels) broadcastFrom(room string, msg any, except, author int64) {
	m.broadcastTo(room, except, author, func(id int64) { m.send(id, msg) })
}

// broadcastSaid is broadcastFrom for a said line, each member in their own words (swears.go).
func (m *channels) broadcastSaid(room string, msg map[string]any, author int64, loose string) {
	m.broadcastTo(room, 0, author, func(id int64) { m.send(id, m.h.wordsFor(m.h.ClientLocked(id), msg, loose)) })
}

func (m *channels) broadcastTo(room string, except, author int64, send func(id int64)) {
	r := m.rooms[room]
	if r == nil {
		return
	}
	twoWay := isBuddyChat(room) && author > 0
	ids := make([]int64, 0, len(r.members))
	for id := range r.members {
		if id != except && (!twoWay || id == author || !blockedBetween(m.h, id, author)) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		send(id)
	}
}

func (m *channels) allow(kind string, cl *Client, burst float64, every time.Duration) bool {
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

func (m *channels) refuse(cl *Client, message string) {
	m.h.ErrorLocked(cl, "channels", message)
}

// names lists who is in room, sorted, but skip.
func (m *channels) names(room string, skip int64) []string {
	r := m.rooms[room]
	var out []string
	if r == nil {
		return out
	}
	for id := range r.members {
		// presence.go: someone with "Appear offline" on is in no roster but their own.
		if id == skip || (m.h.OffLocked(id) && id != m.rosterFor) {
			continue
		}
		if cl := m.h.ClientLocked(id); cl != nil {
			out = append(out, cl.Name())
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

// rosterText is group.js:1105-1123 chat_get_roster_msg, with ours: at most chanWhoNames names.
func rosterText(names []string) string {
	switch len(names) {
	case 0:
		return "You are the only person here."
	case 1:
		return names[0] + " is here"
	}
	if len(names) > chanWhoNames {
		more := len(names) - chanWhoNames
		return strings.Join(names[:chanWhoNames], ", ") + " and " + strconv.Itoa(more) + " others are here"
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1] + " are here"
}

func (m *channels) watchFor(cl *Client) *chanWatch {
	w := m.watch[cl.ID()]
	if w == nil || w.exp.Before(m.h.Now()) {
		return nil
	}
	return w
}

// —— Handlers ——

func (m *channels) watchMsg(cl *Client, frame json.RawMessage) {
	var msg struct {
		Token string `json:"token"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	if !m.allow("watch", cl, chanWatchBurst, chanWatchEvery) {
		return
	}
	c, err := m.verify(msg.Token, cl.ID())
	var groups, leads map[int64]bool
	var rooms, silence map[string]bool
	if err == nil {
		var ok1, ok2, ok3 bool
		groups, ok1 = buddyIDs(c.G)
		rooms, ok2 = chanWords(c.C, chanRooms)
		silence, ok3 = chanWords(c.S, map[string]bool{"chat": true, "help": true})
		var ok4 bool
		leads, ok4 = buddyIDs(c.O)
		if !ok1 || !ok2 || !ok3 || !ok4 || len(groups) > chanMaxGroups || (rooms["help"] && rooms["newbie"]) || !chanGreeterWords[c.Gr] {
			err = errChanToken
		}
	}
	if err != nil {
		chanLog("player %d (%s): groups_watch refused: %v", cl.ID(), cl.Name(), err)
		m.refuse(cl, "Your groups could not be checked: "+err.Error()+".")
		return
	}
	id := cl.ID()
	m.h.groupsNowLocked(id, groups, c.Iat) // buddy_chats.go: not one they were taken out of since
	m.h.groupsNowLocked(id, leads, c.Iat)
	w := &chanWatch{groups: groups, leads: leads, rooms: rooms, silence: silence, exp: time.Unix(c.Exp, 0), gr: c.Gr, iat: c.Iat, free: c.Fr == 1}
	m.slow.learn(c.Sl, c.Iat, m.h.Now().UnixMilli())
	m.watch[id] = w
	// group_hall_streets.go (G1312): out of a group hall whose group this list no longer has.
	if fn, ok := m.h.ProvidedLocked("projects.hallRecheck").(func(*Client)); ok {
		fn(cl)
	}
	// Local chat's cone stands on the newest word from the site (hub.go, G480).
	if m.h.setConeLocked(id, silence["chat"], c.Iat) {
		m.h.SendLocked(cl, map[string]any{"t": "cone", "on": silence["chat"]})
	}
	// A chat the new list no longer allows closes; Live Help moves to the
	// channel the player's level now gives (main.js:579-585).
	open := m.open[id]
	chans := make([]string, 0, len(open))
	for ch := range open {
		chans = append(chans, ch)
	}
	sort.Strings(chans)
	for _, ch := range chans {
		was := open[ch]
		room, _ := m.roomFor(w, ch)
		if room == was {
			continue
		}
		m.leaveRoom(cl, ch, was, room == "")
		if room != "" {
			m.joinRoom(cl, ch, room)
		}
	}
	var gs []int64
	for g := range groups {
		gs = append(gs, g)
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i] < gs[j] })
	var cs []string
	for _, ch := range []string{"global", "help", "trade", "greeters"} {
		if room, _ := m.roomFor(w, ch); room != "" {
			cs = append(cs, ch)
		}
	}
	chanLog("player %d (%s): watching %d groups, channels %v", id, cl.Name(), len(gs), cs)
	m.send(id, map[string]any{"t": "groups_status", "groups": nonNil(gs), "channels": nonNilS(cs), "newbie": rooms["newbie"], "open": m.openList(id), "typing": true})
	// chat_places.go: how far they have read, from their other windows.
	if fn, ok := m.h.ProvidedLocked("places.tell").(func(*Client)); ok {
		fn(cl)
	}
	// greeters.go: the greeter word may have changed.
	if fn, ok := m.h.ProvidedLocked("greeters.watched").(func(*Client)); ok {
		fn(cl)
	}
}

func nonNil(v []int64) []int64 {
	if v == nil {
		return []int64{}
	}
	return v
}

func nonNilS(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (m *channels) openList(id int64) []string {
	out := []string{}
	for ch := range m.open[id] {
		out = append(out, ch)
	}
	sort.Strings(out)
	return out
}

func channelOf(frame json.RawMessage) (string, string, bool) {
	var msg struct {
		Channel string `json:"channel"`
		Text    string `json:"text"`
	}
	if json.Unmarshal(frame, &msg) != nil || !knownChannel(msg.Channel) {
		return "", "", false
	}
	return msg.Channel, msg.Text, true
}

func (m *channels) join(cl *Client, frame json.RawMessage) {
	ch, _, ok := channelOf(frame)
	if !ok {
		m.refuse(cl, "That is not a chat the game has.")
		return
	}
	if !m.allow("join", cl, chanJoinBurst, chanJoinEvery) {
		return
	}
	w := m.watchFor(cl)
	if w == nil {
		chanLog("player %d (%s): %s refused: no signed group list", cl.ID(), cl.Name(), ch)
		m.refuse(cl, "Your groups are not checked yet. Try again in a moment.")
		return
	}
	room, _ := m.roomFor(w, ch)
	if room == "" {
		if strings.HasPrefix(ch, "group:") {
			chanLog("player %d (%s): %s refused: not in their signed list", cl.ID(), cl.Name(), ch)
			m.refuse(cl, chanGroupMissing)
		} else if ch == "trade" {
			m.refuse(cl, "The Trade Channel needs the Trade Channelling upgrade.")
		} else {
			m.refuse(cl, "That chat is not open to you.")
		}
		return
	}
	if m.open[cl.ID()][ch] == room {
		// Open already (a reload, a second click): the history again, nobody told.
		m.send(cl.ID(), map[string]any{"t": "channel_joined", "channel": ch, "history": m.history(room, cl.ID())})
		return
	}
	if was := m.open[cl.ID()][ch]; was != "" {
		m.leaveRoom(cl, ch, was, false)
	}
	m.joinRoom(cl, ch, room)
}

// joinRoom is group.js:1008-1030 chat_join.
func (m *channels) joinRoom(cl *Client, ch, room string) {
	id := cl.ID()
	r := m.rooms[room]
	if r == nil {
		r = &chanRoom{members: map[int64]bool{}}
		m.rooms[room] = r
	}
	m.send(id, map[string]any{"t": "channel_joined", "channel": ch, "history": m.history(room, id)})
	if isGroupRoom(room) && !isBuddyChat(room) {
		// The one joining hears who is there; everyone there hears they joined.
		m.send(id, map[string]any{"t": "channel_note", "channel": ch, "text": rosterText(m.names(room, id))})
		if !m.h.OffLocked(id) { // presence.go: nobody hears a hidden player come
			m.broadcast(room, map[string]any{"t": "channel_note", "channel": ch, "text": cl.Name() + " has joined"}, id)
			m.webNote(room, cl.Name()+" has joined", m.h.Now().UnixMilli(), nil, id)
		}
	}
	r.members[id] = true
	if m.open[id] == nil {
		m.open[id] = map[string]string{}
	}
	m.open[id][ch] = room
}

// leaveRoom is group.js:1032-1052 chat_leave; tell sends the player channel_left.
func (m *channels) leaveRoom(cl *Client, ch, room string, tell bool) {
	id := cl.ID()
	if r := m.rooms[room]; r != nil && r.members[id] {
		delete(r.members, id)
		if isGroupRoom(room) && !isBuddyChat(room) && !m.h.OffLocked(id) {
			m.broadcast(room, map[string]any{"t": "channel_note", "channel": ch, "text": cl.Name() + " has left"}, id)
			m.webNote(room, cl.Name()+" has left", m.h.Now().UnixMilli(), nil, id)
		}
	}
	if open := m.open[id]; open != nil {
		delete(open, ch)
		if len(open) == 0 {
			delete(m.open, id)
		}
	}
	if tell {
		m.send(id, map[string]any{"t": "channel_left", "channel": ch})
	}
}

// history is room's kept lines as viewer gets them: each with its reactions viewer may see.
func (m *channels) history(room string, viewer int64) []chanLine {
	m.adoptHistory() // channels_persist.go: the reactions of lines kept across a restart
	r := m.rooms[room]
	if r == nil {
		return []chanLine{}
	}
	var out []chanLine
	if isBuddyChat(room) && viewer > 0 {
		out = make([]chanLine, 0, len(r.history))
		for _, line := range r.history {
			if line.ID > 0 && line.ID != viewer && blockedBetween(m.h, viewer, line.ID) {
				continue
			}
			out = append(out, line)
		}
	} else {
		out = append([]chanLine{}, r.history...)
	}
	sum, _ := m.h.ProvidedLocked("threads.summary").(func(int64, int64) *threadSum)
	swears := m.h.swearsLocked(m.h.ClientLocked(viewer))
	for i := range out {
		if swears && out[i].loose != "" {
			out[i].Text = out[i].loose
		}
		if out[i].Lid > 0 {
			out[i].R = m.h.lineReactionsLocked(out[i].Lid, viewer)
			if sum != nil {
				out[i].Th = sum(out[i].Lid, viewer)
			}
		}
	}
	return out
}

func (m *channels) leave(cl *Client, frame json.RawMessage) {
	ch, _, ok := channelOf(frame)
	if !ok || !m.allow("join", cl, chanJoinBurst, chanJoinEvery) {
		return
	}
	room := m.open[cl.ID()][ch]
	if room == "" {
		m.send(cl.ID(), map[string]any{"t": "channel_left", "channel": ch})
		return
	}
	m.leaveRoom(cl, ch, room, true)
}

func (m *channels) say(cl *Client, frame json.RawMessage) {
	ch, raw, ok := channelOf(frame)
	if !ok {
		return
	}
	m.sayText(cl, ch, cleanChatLines(raw))
}

// sayText is chat_send (group.js:1054-1078) with cleaned text; true when the line was said.
func (m *channels) sayText(cl *Client, ch, text string) bool {
	if text == "" {
		return false
	}
	id := cl.ID()
	room := m.open[id][ch]
	w := m.watchFor(cl)
	if room == "" || w == nil {
		// group.js:1058 chat_send: not in the roster.
		m.refuse(cl, chanNotIn)
		return false
	}
	// main.js:5808-5843: the cones of silence.
	if ((room == "global" || room == "trade") && w.silence["chat"]) || ((room == "help" || room == "newbie") && w.silence["help"]) || m.h.modSilencedRoomLocked(id, room) { // moderation.go
		m.h.logChatLocked("channel", room, cl, text, "silenced", nil) // chatlog.go
		m.refuse(cl, chanSuspended)
		return false
	}
	if !m.allow("say", cl, chanSayBurst, chanSayEvery) {
		m.h.logChatLocked("channel", room, cl, text, "slow_down", nil)
		return false
	}
	if left := m.slowWait(cl, room); left > 0 { // chat_slow.go
		m.refuse(cl, chatSlowText(left))
		return false
	}
	line := chanLine{ID: id, Name: cl.Name(), Text: filterWords(text), At: m.h.Now().UnixMilli(), loose: looseWords(text)} // wordfilter.go: heard and kept filtered, logged as typed
	line.Lid = m.h.chatLineIDLocked("channel", room, id, nil)                                     // reactions.go
	r := m.rooms[room]
	r.history = append(r.history, line)
	if over := len(r.history) - chanHistory; over > 0 {
		r.history = append([]chanLine{}, r.history[over:]...)
	}
	m.markHistoryDirty(room)
	// chat_send_msg: everyone in it, the speaker too.
	said := map[string]any{"t": "channel_said", "channel": ch, "id": id, "name": line.Name, "text": line.Text, "at": line.At}
	if line.Lid > 0 {
		said["lid"] = line.Lid
	}
	m.broadcastSaid(room, said, id, line.loose)
	m.h.webRoomLocked(room, said, id) // web.go: the website's /chat/ readers of this channel
	// chatlog.go, with its lid, so a deletion finds it (chatdelete.go).
	m.h.logChatLineLocked("channel", room, id, cl.Name(), text, "", nil, line.Lid)
	m.store(room, line, false) // chatstore.go: kept on the site
	return true
}

// store sends a channel or group line to the site's long-term history (chatstore.go).
func (m *channels) store(room string, line chanLine, web bool) {
	if line.Lid > 0 {
		m.h.storeChatLocked(chatEntry{K: "line", Room: room, Lid: line.Lid, ID: line.ID, Name: line.Name, Text: line.Text, At: line.At, Web: web})
	}
}

func (m *channels) who(cl *Client, frame json.RawMessage) {
	ch, _, ok := channelOf(frame)
	if !ok || !m.allow("join", cl, chanJoinBurst, chanJoinEvery) {
		return
	}
	room := m.open[cl.ID()][ch]
	if room == "" {
		m.refuse(cl, chanNotIn)
		return
	}
	m.rosterFor = cl.ID()
	text := rosterText(m.names(room, 0))
	m.rosterFor = 0
	m.send(cl.ID(), map[string]any{"t": "channel_note", "channel": ch, "text": text})
}

// —— Lifecycle ——

// disconnected is inc_groups.js:371-391 groups_logout: every chat is left.
func (m *channels) disconnected(cl *Client) {
	id := cl.ID()
	open := m.open[id]
	chans := make([]string, 0, len(open))
	for ch := range open {
		chans = append(chans, ch)
	}
	sort.Strings(chans)
	for _, ch := range chans {
		m.leaveRoom(cl, ch, open[ch], false)
	}
	for room, r := range m.rooms {
		// A group's chat nobody has open keeps its lines; an empty one goes.
		if len(r.members) == 0 && len(r.history) == 0 && isGroupRoom(room) {
			delete(m.rooms, room)
		}
	}
	delete(m.watch, id)
	delete(m.open, id)
	suffix := ":" + strconv.FormatInt(id, 10)
	for k := range m.rates {
		if strings.HasSuffix(k, suffix) {
			delete(m.rates, k)
		}
	}
}
