package main

// Group Halls together (Austin 2026-12-02, lane hallsocial1203): an open house, the group's shared
// cabinet and the members' shop at the hall's front. Glitch never finished group halls: the hall's
// street was a members-only location (locations/inc_pols.js pols_canEnter 286-349) with a locked hut,
// and Tiny Speck meant halls to hold private versions of shared places (blog 2011-06-01). Everything
// here is ours; the cabinet and the Storage Display Boxes keep the rules of GameServerJS
// items/bag_furniture_cabinet.js and items/bag_furniture_sdb.js as home_boxes.go does, with the group
// (the site's tables, groddle-afternoon-site src/HallSocial.php) in the owner's place.
//
//   - Open house (ours): the group's administrator or an officer opens the hall to everyone for an
//     hour (the site decides who may and when, and tells this server). While it is open anyone may
//     join the hall's street and its Hall Room (HALLCLUB_<job>); when it ends everyone who is not a
//     member is walked out ("The open house is over."). An opening may be announced in Global, at most
//     once an hour per hall here (the site keeps its own longer limit).
//   - The Hall Room (ours, HALLCLUB_<job>): the hall's decorated room, members only (or anyone while
//     the hall is open), with the group cabinet in it.
//   - The group cabinet (ours): a member standing in the Hall Room puts things in or takes them out;
//     the site moves them between the member's ledger and the group's cabinet in one transaction and
//     words the Activity line, which goes in the group's chat.
//   - The members' shop (ours): Storage Display Boxes at the hall's front; a buyer standing on the lot
//     street (the hall job's offering street) or the hall street buys through the site, the price and
//     the stock the site's, the currants kept on the box for the group's decorators to collect.
//
// Site to server (signed, teleport.go serviceHandlers):
//
//	POST ?call=hall_open {"group":12,"job":"692","name":"Ada Pals","until":1730000000000,"by":"Ada","announce":true}   until 0: closed
//	POST ?call=hall_note {"group":12,"job":"692","kind":"decor|shop|cabinet|library|board_notes|board_motions","rev":3,"uid":2,"text":"Ada put 5 Apples in the hall's shop."}
//
// Server to site (the ledger, ServiceCall signed): POST groddle/v1/ledger/hall-cabinet, groddle/v1/ledger/hall-sdb.
//
// Client to server:
//
//	{"t":"hall_cabinet_move","group":12,"op":"hcab-<16 hex>","kind":"take|put","slot":2,"class":"apple","n":3}
//	{"t":"hall_sdb_buy","group":12,"uid":2,"op":"hsdb-<16 hex>","count":3,"price":12}
//	{"t":"hall_sdb_buy","group":12,"uid":2,"op":"hsdb-<16 hex>","count":1,"price":0,"free":true}      I447: from a box given away; the answer has "free":true,"today":n (what is left to take today)
//
// Server to client:
//
//	{"t":"hall_open","job":"692","group":12,"name":"Ada Pals","until":ms,"by":"Ada","announce":true}   to everyone online (until 0: it closed); on connect for each hall open now
//	{"t":"hall_out","job":"692","text":"The open house is over."}                                    a non-member walked out
//	{"t":"hall_cabinet_moved","group":12,"op":"hcab-…","status":"settled|refused","why":"…","text":"…","kind":"take","class":"apple","slot":2,"n":3,"contents":[…]}
//	{"t":"hall_cabinet","job":"692","group":12,"contents":[…]}                                       everyone else in the Hall Room (no contents from a hall_note: read it again)
//	{"t":"hall_sdb_bought","group":12,"op":"hsdb-…","uid":2,"status":"settled|refused","why":"…","text":"…","class":"apple","n":3,"price":12,"total":36,"stock":7}
//	{"t":"hall_shop","job":"692","group":12,"uid":2,"stock":7}                                       everyone on the lot street and the hall street (stock only after a purchase)
//	{"t":"hall_radio",…}, {"t":"hall_radio_refused",…}                                                the Hall Radio: hall_radio.go
//	{"t":"hall_decor","job":"692","rev":3}                                                           everyone in the Hall Room
//	{"t":"channel_note","channel":"group:12","text":"…","at":…}                                      the Activity line, in the group's chat
//	{"t":"channel_note","channel":"global","text":"The Ada Pals hall is open: come visit!","at":…}
//
// why from here: away, bad, busy, off; else the site's.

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
	ledgerRouteHallCabinet = "/groddle/v1/ledger/hall-cabinet"
	ledgerRouteHallSDB     = "/groddle/v1/ledger/hall-sdb"
	hallClubPrefix         = "HALLCLUB_"
	hallBoxesMax           = 4                                                      // the site's HallSocial::BOXES
	hallAnnounceEvery      = time.Hour                                              // ours: at most one Global line per hall an hour (the site's is longer)
	hallOpenMax            = 2 * time.Hour                                          // ours: an opening the site says lasts longer is cut to this
	hallNoteMax            = 300                                                    // the longest Activity line
	hallTextOver           = "The open house is over."                              // ours
	hallTextRoomAway       = "You need to be in the hall's room to do that."        // ours
	hallTextFrontAway      = "You need to be at the hall's front to buy that."      // ours
	hallTextBad            = "That did not work. Try again in a moment."            // ours (cabTextBad)
	hallTextOff            = "The hall's shop and cabinet can't be used right now." // ours
)

var (
	hallCabOpRe = regexp.MustCompile(`^hcab-[0-9a-f]{16}$`)
	hallSdbOpRe = regexp.MustCompile(`^hsdb-[0-9a-f]{16}$`)
	hallJobRe   = regexp.MustCompile(`^[0-9]{1,8}$`)
)

// hallOpenText is the Global line an opening is announced with (Austin 2026-12-02).
func hallOpenText(name string) string { return "The " + name + " hall is open: come visit!" }

// hallRoomStreet is a hall's Hall Room.
func hallRoomStreet(job string) string { return hallClubPrefix + job }

// hallStoreAnswer is the site's word on a cabinet move or a purchase. Status "" means no answer came.
type hallStoreAnswer struct {
	Status   string          `json:"status"` // settled | refused
	Why      string          `json:"why,omitempty"`
	Text     string          `json:"text,omitempty"`
	Class    string          `json:"class,omitempty"`
	UID      int64           `json:"uid,omitempty"`
	N        int64           `json:"n,omitempty"`
	Price    int64           `json:"price,omitempty"`
	Total    int64           `json:"total,omitempty"`
	Free     bool            `json:"free,omitempty"`  // I447: given away, not sold
	Today    int64           `json:"today,omitempty"` // I447: what the player may still take from the box today
	Stock    int64           `json:"stock"`
	Kind     string          `json:"kind,omitempty"`
	Slot     *int64          `json:"slot,omitempty"`
	Contents json.RawMessage `json:"contents,omitempty"`
	Tags     json.RawMessage `json:"tags,omitempty"`
	Note     string          `json:"note,omitempty"` // the Activity line for the group's chat
}

type hallCabinetCall struct {
	Op    string `json:"op"`
	Actor int64  `json:"actor"`
	Group int64  `json:"group"`
	Kind  string `json:"kind"`
	Slot  *int64 `json:"slot"`
	To    *int64 `json:"to,omitempty"`
	Class string `json:"class,omitempty"`
	N     int64  `json:"n,omitempty"`
}

type hallSdbCall struct {
	Op    string `json:"op"`
	Buyer int64  `json:"buyer"`
	Group int64  `json:"group"`
	UID   int64  `json:"uid"`
	Count int64  `json:"count"`
	Price int64  `json:"price"`
	// Free (I447): a take from a box its stocker gives away, never a purchase. A site from before it reads a price of 0 and refuses.
	Free bool `json:"free,omitempty"`
}

// hallStoreSite is the site's ledger (httpLedger). Calls block; the module makes them off the hub lock.
type hallStoreSite interface {
	hallCabinet(c hallCabinetCall) hallStoreAnswer
	hallSdb(c hallSdbCall) hallStoreAnswer
}

func (l *httpLedger) hallAsk(route string, body []byte) hallStoreAnswer {
	for try := 0; try < ledgerTries; try++ {
		if try > 0 {
			l.pause(time.Duration(try) * ledgerPauseStep)
		}
		var a hallStoreAnswer
		err := l.dropPost(route, body, &a)
		if err == nil && (a.Status == "settled" || a.Status == "refused") {
			return a
		}
		if err == nil {
			log.Printf("hall: %s: status %q", route, a.Status)
		} else {
			log.Printf("hall: %s: %v", route, err)
		}
	}
	return hallStoreAnswer{}
}

func (l *httpLedger) hallCabinet(c hallCabinetCall) hallStoreAnswer {
	body, _ := json.Marshal(c)
	return l.hallAsk(ledgerRouteHallCabinet, body)
}

func (l *httpLedger) hallSdb(c hallSdbCall) hallStoreAnswer {
	body, _ := json.Marshal(c)
	return l.hallAsk(ledgerRouteHallSDB, body)
}

// hallOpen is one hall open to everyone.
type hallOpen struct {
	Until time.Time
	Group int64
	Name  string
	By    string
	stop  func() bool
}

func init() {
	modules = append(modules, newHallSocial)
	serviceHandlers["hall_open"] = hallOpenService
	serviceHandlers["hall_note"] = hallNoteService
}

type hallSocial struct {
	h      *Hub
	site   hallStoreSite // nil: nothing crosses (no -ledger-url, or -trade-ledger off)
	spawn  func(func())
	busy   map[string]int64 // op -> the player the site is weighing it for
	rates  map[string]*bucket
	open   map[string]*hallOpen  // job -> its open house
	spoken map[string]time.Time  // job -> its last Global line
	radios map[string]*hallRadio // hall_radio.go: job -> the Hall Radio, once somebody has set it
	tuned  map[int64]time.Time   // hall_radio.go: player -> their last change to a Hall Radio

	path    string // group_hall_social_persist.go: the open houses' state file ("" memory only)
	resumed bool   // the file's open houses have their end timers
}

func newHallSocial(h *Hub) Module {
	m := &hallSocial{h: h, spawn: func(fn func()) { go fn() }, busy: map[string]int64{}, rates: map[string]*bucket{}, open: map[string]*hallOpen{}, spoken: map[string]time.Time{}, radios: map[string]*hallRadio{}, tuned: map[int64]time.Time{}}
	if !testing.Testing() && flag.Parsed() {
		if site, _ := newLedgerFromFlags(); site != nil {
			if l, ok := site.(*httpLedger); ok {
				m.site = l
			}
		}
	}
	m.initPersist() // group_hall_social_persist.go
	return m
}

func (m *hallSocial) Register(r *Registry) {
	r.Handle("hall_cabinet_move", func(cl *Client, raw json.RawMessage) {
		if hallFeatures { // hall_features.go: ignored while the hall work is held back
			m.move(cl, raw)
		}
	})
	r.Handle("hall_sdb_buy", func(cl *Client, raw json.RawMessage) {
		if hallFeatures {
			m.buy(cl, raw)
		}
	})
	r.Handle("hall_radio", m.radio) // hall_radio.go
	r.Handle("hall_radio_lock", m.radioLock)
	r.OnJoin(m.radioJoined)
	r.GateJoin(m.roomGate)
	r.GateJoin(m.libraryGate) // group_hall_library.go
	r.OnConnect(m.connected)
	r.OnDisconnect(m.disconnected)
	r.OnShutdown(func() { m.save() }) // group_hall_social_persist.go
	r.Provide("hallsocial.self", m)
	r.Provide("hallsocial.open", m.isOpen)
	r.Provide("hallsocial.close", m.close)
	r.Provide("halls.canEnter", func(cl *Client, street string) bool {
		if cl == nil {
			return false
		}
		if strings.HasPrefix(street, hallClubPrefix) {
			ok, _, _ := m.roomGate(cl, street)
			return ok
		}
		if strings.HasPrefix(street, hallLibPrefix) {
			ok, _, _ := m.libraryGate(cl, street)
			return ok
		}
		return false
	})
}

func (h *Hub) hallSocialOf() *hallSocial {
	m, _ := h.provided["hallsocial.self"].(*hallSocial)
	return m
}

func (m *hallSocial) proj() *projects {
	p, _ := m.h.ProvidedLocked("projects.self").(*projects)
	return p
}

// isOpen: hall job's open house is on now.
func (m *hallSocial) isOpen(job string) bool {
	o := m.open[job]
	return o != nil && m.h.Now().Before(o.Until)
}

// hallOpenNow is the open-house check the hall street's gate asks (group_hall_streets.go hallRefusal).
func (m *projects) hallOpenNow(job string) bool {
	if !hallFeatures {
		return false
	}
	fn, _ := m.h.ProvidedLocked("hallsocial.open").(func(string) bool)
	return fn != nil && fn(job)
}

// hallOfGroup is the built hall the group owns ("" for none) and its job.
func (m *projects) hallOfGroup(group int64) (string, projJob) {
	if group <= 0 {
		return "", projJob{}
	}
	ids := make([]string, 0, len(m.st.Jobs))
	for id := range m.st.Jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := m.st.Jobs[id]
		job, ok := m.t.Jobs[id]
		if !ok || job.Kind != "hall" || r == nil || r.Hall == nil || !r.Hall.Owned || r.Hall.Orphan > 0 || r.Hall.Group.ID != group {
			continue
		}
		return id, job
	}
	return "", projJob{}
}

// sameStreet: a and b are one street (G and L name the same one).
func sameStreet(a, b string) bool {
	return len(a) > 1 && len(b) > 1 && a[1:] == b[1:]
}

func (m *hallSocial) allow(kind string, cl *Client, burst float64, every time.Duration) bool {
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

// roomGate is pols_canEnter for a Hall Room: a member of the hall's group, or anyone while it is open.
func (m *hallSocial) roomGate(cl *Client, street string) (bool, string, string) {
	if !strings.HasPrefix(street, hallClubPrefix) {
		return true, "", ""
	}
	if !hallFeatures { // hall_features.go: the hall work held back
		return false, "hall_members", hallTextNotBuilt
	}
	p := m.proj()
	job := strings.TrimPrefix(street, hallClubPrefix)
	if p == nil {
		return false, "hall_members", hallTextNotBuilt
	}
	r := p.st.Jobs[job]
	if t, ok := p.t.Jobs[job]; !ok || t.Kind != "hall" || r == nil || r.Hall == nil || !r.Hall.Owned {
		return false, "hall_members", hallTextNotBuilt
	}
	if r.Hall.Orphan > 0 { // group_hall_rules.go: its group has ended
		return false, "hall_members", hallTextNoMembers
	}
	if m.isOpen(job) || p.hallMember(cl.ID(), r.Hall.Group.ID) {
		return true, "", ""
	}
	return false, "hall_members", hallTextNotMemberA + r.Hall.Group.shown() + hallTextNotMemberB
}

func (m *hallSocial) openFrame(job string, o *hallOpen, announce bool) map[string]any {
	until := int64(0)
	if o != nil && m.h.Now().Before(o.Until) {
		until = o.Until.UnixMilli()
	}
	out := map[string]any{"t": "hall_open", "job": job, "until": until, "announce": announce}
	if o != nil {
		out["group"], out["name"], out["by"] = o.Group, o.Name, o.By
	}
	return out
}

// everyone sends msg to every game socket online.
func (m *hallSocial) everyone(msg any) {
	ids := make([]int64, 0, len(m.h.clients))
	for id := range m.h.clients {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		if cl := m.h.clients[id]; cl != nil && !cl.closed && !cl.web {
			m.h.SendLocked(cl, msg)
		}
	}
}

// connected tells a new socket which halls are open now.
func (m *hallSocial) connected(cl *Client) {
	m.resume() // group_hall_social_persist.go: a restart's open houses, once
	if !hallFeatures {
		return
	}
	jobs := make([]string, 0, len(m.open))
	for job := range m.open {
		jobs = append(jobs, job)
	}
	sort.Strings(jobs)
	for _, job := range jobs {
		if m.isOpen(job) {
			m.h.SendLocked(cl, m.openFrame(job, m.open[job], false))
		}
	}
}

// setOpen opens (until after now) or closes a hall's open house, as the site says.
func (m *hallSocial) setOpen(job string, group int64, name, by string, until time.Time, announce bool) {
	now := m.h.Now()
	if !until.After(now) {
		m.close(job)
		return
	}
	if until.Sub(now) > hallOpenMax {
		until = now.Add(hallOpenMax)
	}
	o := m.open[job]
	if o != nil && o.stop != nil {
		o.stop()
	}
	o = &hallOpen{Until: until, Group: group, Name: name, By: by}
	m.open[job] = o
	m.armEnd(job, o)
	said := false
	if announce {
		if last, ok := m.spoken[job]; !ok || now.Sub(last) >= hallAnnounceEvery {
			if ch, _ := m.h.ProvidedLocked("channels.self").(*channels); ch != nil {
				ch.notice("global", hallOpenText(name))
				m.spoken[job] = now
				said = true
			}
		}
	}
	m.everyone(m.openFrame(job, o, said))
	m.save() // group_hall_social_persist.go
}

// close ends a hall's open house: everyone is told, and every non-member is walked out.
func (m *hallSocial) close(job string) {
	o := m.open[job]
	if o == nil {
		return
	}
	delete(m.open, job)
	if o.stop != nil {
		o.stop()
	}
	m.save() // group_hall_social_persist.go
	m.everyone(m.openFrame(job, nil, false))
	p := m.proj()
	if p == nil {
		return
	}
	r := p.st.Jobs[job]
	t := p.t.Jobs[job]
	group := o.Group
	if r != nil && r.Hall != nil && r.Hall.Owned {
		group = r.Hall.Group.ID
	}
	streets := []string{hallRoomStreet(job), hallLibStreet(job)}
	if len(t.Street) > 1 {
		streets = append(streets, "G"+t.Street[1:], "L"+t.Street[1:])
	}
	for _, street := range streets {
		for _, cl := range m.h.StreetLocked(street) {
			if p.hallMember(cl.ID(), group) {
				continue
			}
			m.h.leaveLocked(cl)
			m.h.SendLocked(cl, map[string]any{"t": "hall_out", "job": job, "text": hallTextOver})
		}
	}
}

// groupNote puts the server's line in a group's chat (as group_rename.go groupRenamed).
func (c *channels) groupNote(group int64, text string) {
	room := "group:" + strconv.FormatInt(group, 10)
	r := c.rooms[room]
	if r == nil {
		r = &chanRoom{members: map[int64]bool{}}
		c.rooms[room] = r
	}
	at := c.h.Now().UnixMilli()
	r.history = append(r.history, chanLine{Text: text, At: at, Note: true})
	if over := len(r.history) - chanHistory; over > 0 {
		r.history = append([]chanLine{}, r.history[over:]...)
	}
	c.broadcast(room, map[string]any{"t": "channel_note", "channel": room, "text": text, "at": at}, 0)
	c.webNote(room, text, at, nil, 0)
}

// note puts an Activity line in the group's chat.
func (m *hallSocial) note(group int64, text string) {
	text = hallNoteText(text)
	if group <= 0 || text == "" {
		return
	}
	if ch, _ := m.h.ProvidedLocked("channels.self").(*channels); ch != nil {
		ch.groupNote(group, text)
	}
}

func hallNoteText(s string) string {
	s = strings.Join(strings.Fields(stripControl(strings.ToValidUTF8(s, ""))), " ")
	if r := []rune(s); len(r) > hallNoteMax {
		s = string(r[:hallNoteMax])
	}
	return s
}

// sendStreets sends msg to everyone on the given streets (each once; G and L both).
func (m *hallSocial) sendStreets(msg any, streets ...string) {
	told := map[int64]bool{}
	for _, s := range streets {
		names := []string{s}
		if s == "" {
			continue
		}
		if len(s) > 1 && (s[0] == 'G' || s[0] == 'L') && !strings.HasPrefix(s, hallClubPrefix) {
			names = []string{"G" + s[1:], "L" + s[1:]}
		}
		for _, name := range names {
			for _, cl := range m.h.StreetLocked(name) {
				if !told[cl.ID()] {
					told[cl.ID()] = true
					m.h.SendLocked(cl, msg)
				}
			}
		}
	}
}

// frontStreets are where a hall's shop is reached: its lot street (the job's offering street) and its own.
func frontStreets(job projJob) []string {
	out := []string{}
	if len(job.Offer) > 0 && job.Offer[0] != "" {
		out = append(out, job.Offer[0])
	}
	if job.Street != "" {
		out = append(out, job.Street)
	}
	return out
}

// —— Site calls ——

type hallOpenCall struct {
	Group    int64  `json:"group"`
	Job      string `json:"job"`
	Name     string `json:"name"`
	Until    int64  `json:"until"`
	By       string `json:"by"`
	Announce bool   `json:"announce"`
}

func hallOpenService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	var c hallOpenCall
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 || !hallJobRe.MatchString(c.Job) || c.Until < 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	name := renameName(c.Name)
	if name == "" {
		name = hallPrivateGroup
	}
	by := renameName(c.By)
	if by == "" {
		by = unnamedPlayer
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.hallSocialOf()
	if m == nil {
		return http.StatusServiceUnavailable, map[string]string{"status": "bad"}
	}
	if p := m.proj(); p != nil {
		if t, ok := p.t.Jobs[c.Job]; !ok || t.Kind != "hall" {
			return http.StatusBadRequest, map[string]string{"status": "bad"}
		}
	}
	m.setOpen(c.Job, c.Group, name, by, time.UnixMilli(c.Until), c.Announce && c.Until > 0)
	return http.StatusOK, map[string]string{"status": "ok"}
}

type hallNoteCall struct {
	Group int64  `json:"group"`
	Job   string `json:"job"`
	Kind  string `json:"kind"`
	Rev   int64  `json:"rev"`
	UID   int64  `json:"uid"`
	Text  string `json:"text"`
	Room  string `json:"room"` // a decor change's room: "" the Hall Room, "library" the Library's (group_hall_library.go)
}

func hallNoteService(h *Hub, body []byte) (int, any) {
	if !hallFeatures {
		return hallFeaturesOffAnswer()
	}
	var c hallNoteCall
	if json.Unmarshal(body, &c) != nil || c.Group <= 0 || !hallJobRe.MatchString(c.Job) || (c.Kind != "decor" && c.Kind != "shop" && c.Kind != "cabinet" && c.Kind != "library" && c.Kind != "board_notes" && c.Kind != "board_motions" && c.Kind != "") {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	m := h.hallSocialOf()
	if m == nil {
		return http.StatusServiceUnavailable, map[string]string{"status": "bad"}
	}
	var job projJob
	if p := m.proj(); p != nil {
		t, ok := p.t.Jobs[c.Job]
		if !ok || t.Kind != "hall" {
			return http.StatusBadRequest, map[string]string{"status": "bad"}
		}
		job = t
	}
	m.note(c.Group, c.Text)
	switch c.Kind {
	case "decor":
		if c.Room == hallLibUpgrade {
			m.sendStreets(map[string]any{"t": "hall_decor", "job": c.Job, "rev": c.Rev, "room": hallLibUpgrade}, hallLibStreet(c.Job))
			break
		}
		m.sendStreets(map[string]any{"t": "hall_decor", "job": c.Job, "rev": c.Rev}, hallRoomStreet(c.Job))
	case "shop":
		m.sendStreets(map[string]any{"t": "hall_shop", "job": c.Job, "group": c.Group, "uid": c.UID}, frontStreets(job)...)
	case "cabinet":
		m.sendStreets(map[string]any{"t": "hall_cabinet", "job": c.Job, "group": c.Group}, hallRoomStreet(c.Job))
	case "library":
		// group_hall_library.go: a book shelved or taken out, a bay named; the room and the hall street see it.
		m.sendStreets(map[string]any{"t": "hall_library", "job": c.Job, "group": c.Group}, hallLibStreet(c.Job), job.Street)
	case "board_notes":
		// #1357: Member Notes on the Group Hall Bulletin Board (HallSocial.php); the hall street sees it.
		m.sendStreets(map[string]any{"t": "hall_board_notes", "job": c.Job, "group": c.Group}, job.Street)
	case "board_motions":
		// #1454 (I521): Group Hall Motions & Votes on the Bulletin Board (HallSocial.php); the hall street sees it.
		m.sendStreets(map[string]any{"t": "hall_board_motions", "job": c.Job, "group": c.Group}, job.Street)
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}

// —— The group cabinet ——

func (m *hallSocial) move(cl *Client, frame json.RawMessage) {
	if !m.allow("hallcab", cl, cabinetMoveBurst, cabinetMoveEvery) {
		return
	}
	var msg struct {
		Group int64  `json:"group"`
		Op    string `json:"op"`
		Kind  string `json:"kind"`
		Slot  *int64 `json:"slot"`
		To    *int64 `json:"to"`
		Class string `json:"class"`
		N     int64  `json:"n"`
	}
	_ = json.Unmarshal(frame, &msg)
	actor, op := cl.ID(), msg.Op
	refuse := func(why, text string) {
		m.h.SendLocked(cl, map[string]any{"t": "hall_cabinet_moved", "group": msg.Group, "op": op, "status": "refused", "why": why, "text": text})
	}
	validMove := msg.Kind == "move" && msg.Slot != nil && msg.To != nil && *msg.Slot >= 0 && *msg.Slot <= 255 && *msg.To >= 0 && *msg.To <= 255 && *msg.Slot != *msg.To
	validTakePut := (msg.Kind == "take" || msg.Kind == "put") && boxClsRe.MatchString(msg.Class) && msg.N > 0 && msg.N <= cabinetMoveMax && (msg.Slot == nil || (*msg.Slot >= 0 && *msg.Slot <= 255))
	if msg.Group <= 0 || !hallCabOpRe.MatchString(op) || (!validMove && !validTakePut) {
		refuse("bad", hallTextBad)
		return
	}
	p := m.proj()
	job := ""
	if p != nil {
		job, _ = p.hallOfGroup(msg.Group)
	}
	if job == "" {
		refuse("bad", hallTextBad)
		return
	}
	if cl.Street() != hallRoomStreet(job) {
		refuse("away", hallTextRoomAway)
		return
	}
	if m.busy[op] != 0 {
		refuse("busy", boxTextBusy)
		return
	}
	if m.site == nil {
		refuse("off", hallTextOff)
		return
	}
	m.busy[op] = actor
	site := m.site
	call := hallCabinetCall{Op: op, Actor: actor, Group: msg.Group, Kind: msg.Kind, Slot: msg.Slot, To: msg.To, Class: msg.Class, N: msg.N}
	m.spawn(func() {
		a := site.hallCabinet(call)
		m.h.After(0, func() { m.moved(call, job, a) })
	})
}

func (m *hallSocial) moved(c hallCabinetCall, job string, a hallStoreAnswer) {
	if m.busy[c.Op] == c.Actor {
		delete(m.busy, c.Op)
	}
	if a.Status == "" {
		a = hallStoreAnswer{Status: "refused", Why: "off", Text: hallTextOff}
	}
	if a.Status == "refused" && a.Text == "" {
		a.Text = hallTextBad
	}
	if b := m.h.ClientLocked(c.Actor); b != nil {
		out := map[string]any{"t": "hall_cabinet_moved", "group": c.Group, "op": c.Op, "status": a.Status, "why": a.Why, "text": a.Text}
		if a.Status == "settled" {
			out["kind"], out["class"], out["n"] = a.Kind, a.Class, a.N
			if a.Slot != nil {
				out["slot"] = *a.Slot
			}
			if len(a.Contents) > 0 {
				out["contents"] = a.Contents
			}
		}
		m.h.SendLocked(b, out)
	}
	if a.Status != "settled" {
		return
	}
	log.Printf("hall: %d %s %d %s, group %d's cabinet (%s)", c.Actor, a.Kind, a.N, a.Class, c.Group, c.Op)
	if a.Note != "" {
		m.note(c.Group, a.Note)
	}
	changed := map[string]any{"t": "hall_cabinet", "job": job, "group": c.Group}
	if len(a.Contents) > 0 {
		changed["contents"] = a.Contents
	}
	for _, other := range m.h.StreetLocked(hallRoomStreet(job)) {
		if other.ID() != c.Actor {
			m.h.SendLocked(other, changed)
		}
	}
}

// —— The members' shop ——

func (m *hallSocial) buy(cl *Client, frame json.RawMessage) {
	if !m.allow("hallsdb", cl, sdbBuyBurst, sdbBuyEvery) {
		return
	}
	var msg struct {
		Group int64  `json:"group"`
		UID   int64  `json:"uid"`
		Op    string `json:"op"`
		Count int64  `json:"count"`
		Price int64  `json:"price"`
		Free  bool   `json:"free"`
	}
	_ = json.Unmarshal(frame, &msg)
	buyer, op := cl.ID(), msg.Op
	refuse := func(why, text string) {
		m.h.SendLocked(cl, map[string]any{"t": "hall_sdb_bought", "group": msg.Group, "op": op, "uid": msg.UID, "status": "refused", "why": why, "text": text})
	}
	if msg.Group <= 0 || msg.UID <= 0 || msg.UID > hallBoxesMax || !hallSdbOpRe.MatchString(op) || msg.Price < 0 || msg.Price > sdbPriceMax || (msg.Free && msg.Price != 0) {
		refuse("bad", sdbTextBad)
		return
	}
	if msg.Count <= 0 {
		refuse("zero", sdbTextZero)
		return
	}
	p := m.proj()
	job, def := "", projJob{}
	if p != nil {
		job, def = p.hallOfGroup(msg.Group)
	}
	if job == "" {
		refuse("bad", sdbTextBad)
		return
	}
	here := false
	for _, s := range frontStreets(def) {
		if sameStreet(cl.Street(), s) {
			here = true
		}
	}
	if !here {
		refuse("away", hallTextFrontAway)
		return
	}
	if m.busy[op] != 0 {
		refuse("busy", boxTextBusy)
		return
	}
	if m.site == nil {
		refuse("off", hallTextOff)
		return
	}
	count := msg.Count
	if count > sdbBuyMax {
		count = sdbBuyMax
	}
	m.busy[op] = buyer
	site := m.site
	call := hallSdbCall{Op: op, Buyer: buyer, Group: msg.Group, UID: msg.UID, Count: count, Price: msg.Price, Free: msg.Free}
	m.spawn(func() {
		a := site.hallSdb(call)
		m.h.After(0, func() { m.bought(call, job, def, a) })
	})
}

func (m *hallSocial) bought(c hallSdbCall, job string, def projJob, a hallStoreAnswer) {
	if m.busy[c.Op] == c.Buyer {
		delete(m.busy, c.Op)
	}
	if a.Status == "" {
		a = hallStoreAnswer{Status: "refused", Why: "off", Text: hallTextOff}
	}
	if a.Status == "refused" && a.Text == "" {
		a.Text = sdbTextGone
	}
	if b := m.h.ClientLocked(c.Buyer); b != nil {
		out := map[string]any{"t": "hall_sdb_bought", "group": c.Group, "op": c.Op, "uid": c.UID, "status": a.Status, "why": a.Why, "text": a.Text}
		if a.Status == "settled" {
			out["class"], out["n"], out["price"], out["total"], out["stock"] = a.Class, a.N, a.Price, a.Total, a.Stock
			if len(a.Tags) > 0 && string(a.Tags) != "null" {
				out["tags"] = a.Tags
			}
			if a.Free {
				out["free"], out["today"] = true, a.Today
			}
		}
		m.h.SendLocked(b, out)
	}
	if a.Status != "settled" {
		return
	}
	if a.Free {
		log.Printf("hall: %d took %d %s free from group %d's box %d (%s)", c.Buyer, a.N, a.Class, c.Group, c.UID, c.Op)
	} else {
		log.Printf("hall: %d bought %d %s from group %d's box %d for %d (%s)", c.Buyer, a.N, a.Class, c.Group, c.UID, a.Total, c.Op)
	}
	m.note(c.Group, a.Note)
	m.sendStreets(map[string]any{"t": "hall_shop", "job": job, "group": c.Group, "uid": c.UID, "stock": a.Stock}, frontStreets(def)...)
}

func (m *hallSocial) disconnected(cl *Client) {
	for op, who := range m.busy {
		if who == cl.ID() {
			delete(m.busy, op)
		}
	}
}
