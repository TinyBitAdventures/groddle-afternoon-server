package main

// Happy New Ur's party table at Unnu Slight (I1381, Austin 2026-12-31; the game's js/new-ur-table.js and
// features/new-ur-table-feature.js). Ours: Glitch's new year had sparkles and a crowd at Unnu Slight, no
// table and no food (the game's inventions register, new-ur-table).
//
// The Harvest Table's rules (harvest_table.go) with a place, a season and a count of its own: anyone lays a
// dish or a drink from their pack, the site's ledger takes it, and it stands there for everyone. What is
// different is that this table is eaten from: each dish is newUrTableBites bites, as a pile of Thanksgiving's
// feast is (feast_day.go), and anyone may have newUrTableCap bites a day on Ur's clock. A dish leaves the
// table with its last bite. No dish is ever dropped to make room: a full table, and a player with
// newUrTableOwn dishes still on it, refuse a new one before the ledger is asked, and one the table can no
// longer take when the ledger answers is given back.
//
// The table is set out at the season's first second (December 26, midnight Pacific) and packed away after its
// last (January 3) every year, on timers that tell the street, as the Harvest Table is.
//
// Client to server:
//
//	{"t":"urtable_lay","c":"waffles"}
//	{"t":"urtable_eat","c":"waffles"}   one bite of the oldest dish of that kind
//	{"t":"urtable_sync"}                asks for urtable_state again
//
// Refused as urtable_no {"act":"lay"|"eat","c","code","message"}: another street ("not_here"), out of season
// ("no_season"), a class that is no dish or drink ("not_dish"), too fast ("slow_down"), no room ("full_table",
// "own_full"), nothing of the kind held ("no_item") or the ledger's silence ("no_answer"); for a bite, the
// day's bites used up ("full") or none of the kind left ("gone").
//
// Server to client (a page from before the table knows none of these and ignores them):
//
//	{"t":"urtable_state","street":"G…","on":true,"rows":[{"n","c","by","name","b"}],"total":12,"ate":2,"cap":11}
//	{"t":"urtable_laid","street":"G…","row":{…},"total":13}      to the street; to the layer with "mine","first","use"
//	{"t":"urtable_bite","street":"G…","n":7,"b":2}               a dish has b bites left (0: it is gone)
//	{"t":"urtable_ate","street":"G…","n":7,"b":2,"c":"waffles","ate":3}   to the eater
//
// The energy and mood of a bite are the game's (it eats from a one-item stock, game.js eatFromStock), as
// Thanksgiving's are. The table survives a restart (-new-ur-table-file, default realtime-new-ur-table.json
// beside -secret-file; off: memory only).

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"time"
)

const (
	// The table's street, keyed without its first letter (G or L): Unnu Slight (js/new-ur.js PARTY_STREET).
	newUrTableStreetKey = "IFUNGIBHQ1243A"
	// Bites in one dish, and how many one player may have in a day (feast_day.go's own).
	newUrTableBites = feastDayBites
	newUrTableCap   = feastDayCap
	// Dishes on the table at once, and one player's among them (ours).
	newUrTableKeep = 120
	newUrTableOwn  = 15

	newUrTableTextNotHere  = "The party table is at Unnu Slight."
	newUrTableTextNoSeason = "The party table is packed away until Happy New Ur."
	newUrTableTextNotDish  = "Only a dish or a drink belongs on the party table."
	newUrTableTextFull     = "The party table is full. Have a bite first, to make some room."
	newUrTableTextOwnFull  = "You have 15 dishes on the table already. Let everyone eat some of them first."
	newUrTableTextCap      = "You have had all 11 of your bites from the party table today."
	newUrTableTextGone     = "Too slow! Somebody else had the last bite of that."
	newUrTableTextSlow     = "Slow down a little."
	// Global's line, once a season, as the table is set out (ours; plain, no dashes).
	newUrTableTextGlobal = "The party table is out at Unnu Slight for Happy New Ur! Bring a dish or a drink, and help yourself. Until January 3."
)

// newUrTableExtra are the dishes and drinks the party takes beyond what the Harvest Table calls a dish
// (data/harvest-table.json): the season's own Bubbly (js/new-ur-table.js EXTRA_DISHES, the same list).
var newUrTableExtra = map[string]bool{"bubbly": true}

// newUrTableDishes are the dishes the party takes: the Harvest Table's, without its raw crops.
var newUrTableDishes = func() map[string]bool {
	var d struct {
		Dishes []string `json:"dishes"`
	}
	if err := json.Unmarshal(harvestTableJSON, &d); err != nil {
		panic(fmt.Sprintf("realtime: data/harvest-table.json: %v", err))
	}
	out := map[string]bool{}
	for _, c := range d.Dishes {
		out[c] = true
	}
	return out
}()

func newUrTableTakes(c string) bool { return newUrTableDishes[c] || newUrTableExtra[c] }

var newUrTableFileFlag = flag.String("new-ur-table-file", "", "file that keeps Happy New Ur's party table, its dishes and each player's bites (default: realtime-new-ur-table.json beside -secret-file; off: memory only)")

// newUrTableFileForTest lets a test give the module a state file; under go test the flag is ignored.
var newUrTableFileForTest string

// newUrDish is one dish on the table: its serial, class, who laid it and its bites left.
type newUrDish struct {
	N    int    `json:"n"`
	C    string `json:"c"`
	By   int64  `json:"by"`
	Name string `json:"name"`
	B    int    `json:"b"`
}

// newUrAte is a player's bites on one day of Ur's calendar.
type newUrAte struct {
	Day int `json:"d"`
	N   int `json:"n"`
}

type newUrTableSaved struct {
	Key    string              `json:"key"`
	Rows   []newUrDish         `json:"rows"`
	Total  int                 `json:"total"`
	Serial int                 `json:"serial"`
	Daily  map[int64]int64     `json:"daily"` // player -> game day of their last dish
	Ate    map[int64]*newUrAte `json:"ate"`
	Told   string              `json:"told,omitempty"`
}

type newUrTable struct {
	h        *Hub
	s        newUrTableSaved
	layAt    map[int64]time.Time
	eatAt    map[int64]time.Time
	uses     *useAsker
	path     string
	saveAt   bool
	saveStop func() bool
	ending   func() bool
	starting func() bool
}

func init() { modules = append(modules, newNewUrTable) }

func newNewUrTable(h *Hub) Module {
	m := &newUrTable{h: h, layAt: map[int64]time.Time{}, eatAt: map[int64]time.Time{}, uses: newUseAsker(h, "new ur table: the party table")}
	if m.path = statePath(newUrTableFileForTest, newUrTableFileFlag, "realtime-new-ur-table.json"); m.path != "" {
		var s newUrTableSaved
		if ok, err := readStateFile("new ur table", m.path, &s); err != nil {
			log.Printf("new ur table %s: %v (the party table is kept in memory only)", m.path, err)
			m.path = ""
		} else if ok {
			m.load(s)
		}
	}
	if m.s.Daily == nil {
		m.s.Daily = map[int64]int64{}
	}
	if m.s.Ate == nil {
		m.s.Ate = map[int64]*newUrAte{}
	}
	// A table from a season that is over (a restart after the end, another year) is packed away.
	m.pack(h.Now())
	return m
}

// load takes a saved table, keeping only the dishes that make sense (a class it takes, bites left).
func (m *newUrTable) load(s newUrTableSaved) {
	rows := s.Rows
	s.Rows = nil
	for _, r := range rows {
		if newUrTableTakes(r.C) && r.B > 0 && r.B <= newUrTableBites {
			s.Rows = append(s.Rows, r)
			s.Serial = max(s.Serial, r.N)
		}
	}
	for id, a := range s.Ate {
		if a == nil {
			delete(s.Ate, id)
		}
	}
	m.s = s
}

func (m *newUrTable) Register(r *Registry) {
	r.Handle("urtable_lay", m.lay)
	r.Handle("urtable_eat", m.eat)
	r.Handle("urtable_sync", func(cl *Client, _ json.RawMessage) { m.joined(cl) })
	r.OnJoin(m.joined)
	// The season's timers start with the first player online (and wake the table after a restart).
	r.OnConnect(func(*Client) { m.wake() })
	r.OnDisconnect(func(cl *Client) {
		delete(m.layAt, cl.ID())
		delete(m.eatAt, cl.ID())
	})
	r.OnShutdown(m.flushSave)
}

func isNewUrTableStreet(street string) bool {
	return len(street) > 1 && street[1:] == newUrTableStreetKey
}

// newUrSeasonOn: is it Happy New Ur on Ur's calendar (December 26 to January 3, js/seasons.js REAL_WINDOWS.new_ur)?
func newUrSeasonOn(now time.Time) bool {
	_, mo, d, _ := seasonDate(now)
	return (mo == time.December && d >= 26) || (mo == time.January && d <= 3)
}

// newUrSeasonKey is the season's year ("new_ur:2026", January's days with the December before them), or "".
func newUrSeasonKey(now time.Time) string {
	if !newUrSeasonOn(now) {
		return ""
	}
	return fmt.Sprintf("new_ur:%d", glitchmasYear(now))
}

// newUrSeasonLeft is how long the season has left (0 when off; a held QA date never ends).
func newUrSeasonLeft(now time.Time) time.Duration {
	if !newUrSeasonOn(now) {
		return 0
	}
	// Happy New Ur ends with Glitchmas, on January 3.
	return glitchmasLeft(now)
}

// newUrSeasonStartIn is how long until the next season starts; 0 while it is on or under a held QA date.
func newUrSeasonStartIn(now time.Time) time.Duration {
	if _, _, _, held := seasonDate(now); held || newUrSeasonOn(now) {
		return 0
	}
	return time.Date(now.In(urZone).Year(), time.December, 26, 0, 0, 0, 0, urZone).Sub(now)
}

// urDay is the date on Ur's calendar as one number (20261231): a player's bites are counted by it.
func (m *newUrTable) urDay() int {
	y, mo, d, _ := seasonDate(m.h.Now())
	return y*10000 + int(mo)*100 + d
}

// pack clears the table when its season is not the one on the calendar now; reports whether it did.
func (m *newUrTable) pack(now time.Time) bool {
	key := newUrSeasonKey(now)
	if key == m.s.Key {
		return false
	}
	if len(m.s.Rows) > 0 || m.s.Total > 0 {
		log.Printf("new ur table: packed away with %d dishes left of %d (season %q)", len(m.s.Rows), m.s.Total, key)
	}
	m.s = newUrTableSaved{Key: key, Daily: map[int64]int64{}, Ate: map[int64]*newUrAte{}, Told: m.s.Told}
	m.saveSoon()
	return true
}

// wake settles the table and tells the street when the season changed, and Global once a season.
func (m *newUrTable) wake() {
	if m.settle() {
		m.tellStreet()
	}
	if m.s.Key == "" || m.s.Told == m.s.Key {
		return
	}
	if post, _ := m.h.ProvidedLocked("channels.notice").(func(string, string)); post != nil {
		post("global", newUrTableTextGlobal)
		m.s.Told = m.s.Key
		m.saveSoon()
	}
}

// settle sets the table out or packs it away as the calendar says, and arms the timer for the next change
// (harvest_table.go settle). Reports whether the table changed season.
func (m *newUrTable) settle() bool {
	now := m.h.Now()
	changed := m.pack(now)
	if m.s.Key == "" && m.starting == nil {
		if wait := newUrSeasonStartIn(now); wait > 0 {
			m.starting = m.h.After(min(wait, seasonWakeMax), func() {
				m.starting = nil
				m.wake()
			})
		}
	}
	if m.s.Key != "" && m.ending == nil {
		if left := newUrSeasonLeft(now); left > 0 && left < 300*24*time.Hour {
			m.ending = m.h.After(left+time.Second, func() {
				m.ending = nil
				m.wake()
			})
		}
	}
	return changed
}

// eaten is how many bites a player has had today.
func (m *newUrTable) eaten(id int64) int {
	if a := m.s.Ate[id]; a != nil && a.Day == m.urDay() {
		return a.N
	}
	return 0
}

func (m *newUrTable) sendState(cl *Client) {
	rows := m.s.Rows
	if rows == nil {
		rows = []newUrDish{}
	}
	m.h.SendLocked(cl, map[string]any{"t": "urtable_state", "street": cl.Street(), "on": m.s.Key != "", "rows": rows, "total": m.s.Total, "ate": m.eaten(cl.ID()), "cap": newUrTableCap})
}

// tellStreet sends everyone at Unnu Slight the table as it is now, each with their own bites.
func (m *newUrTable) tellStreet() {
	for _, street := range []string{"G" + newUrTableStreetKey, "L" + newUrTableStreetKey} {
		for _, cl := range m.h.StreetLocked(street) {
			m.sendState(cl)
		}
	}
}

func (m *newUrTable) joined(cl *Client) {
	if !isNewUrTableStreet(cl.Street()) {
		return
	}
	if m.settle() {
		m.tellStreet()
		return
	}
	m.sendState(cl)
}

func (m *newUrTable) refuse(cl *Client, act, c, code, message string) {
	m.h.SendLocked(cl, map[string]any{"t": "urtable_no", "act": act, "c": c, "code": code, "message": message})
}

// here settles the season and makes the refusals a lay and a bite share; "" when the act may go on.
func (m *newUrTable) here(cl *Client) (code, message string) {
	if !isNewUrTableStreet(cl.Street()) {
		return "not_here", newUrTableTextNotHere
	}
	if m.settle() {
		m.tellStreet()
	}
	if m.s.Key == "" {
		return "no_season", newUrTableTextNoSeason
	}
	return "", ""
}

// room says why the table cannot take one more dish from this player, or "".
func (m *newUrTable) room(id int64) (code, message string) {
	if len(m.s.Rows) >= newUrTableKeep {
		return "full_table", newUrTableTextFull
	}
	own := 0
	for _, r := range m.s.Rows {
		if r.By == id {
			own++
		}
	}
	if own >= newUrTableOwn {
		return "own_full", newUrTableTextOwnFull
	}
	return "", ""
}

// lay is one dish: the refusals, then the ledger takes the item, then it is on the table.
func (m *newUrTable) lay(cl *Client, frame json.RawMessage) {
	var f struct {
		C string `json:"c"`
	}
	if json.Unmarshal(frame, &f) != nil || f.C == "" || len(f.C) > 64 {
		return
	}
	id, name := cl.ID(), cl.Name()
	code, message := m.here(cl)
	if code == "" && !newUrTableTakes(f.C) {
		code, message = "not_dish", newUrTableTextNotDish
	}
	now := m.h.Now()
	if at, ok := m.layAt[id]; code == "" && ok && now.Sub(at) < feastEvery {
		code, message = "slow_down", newUrTableTextSlow
	}
	if code == "" {
		code, message = m.room(id)
	}
	if code != "" {
		m.refuse(cl, "lay", f.C, code, message)
		return
	}
	m.layAt[id] = now
	key := m.s.Key
	m.uses.ask(cl, f.C, 1, func(use map[string]any, code, message string) {
		if code != "" {
			m.refuse(cl, "lay", f.C, code, message)
			return
		}
		// The season ended, or others filled the table, while the ledger answered: the item is given back.
		if m.settle() {
			m.tellStreet()
		}
		if m.s.Key == "" || m.s.Key != key {
			code, message = "no_season", newUrTableTextNoSeason
		} else {
			code, message = m.room(id)
		}
		if code != "" {
			if use != nil {
				m.uses.giveBack(use, id)
			}
			m.refuse(cl, "lay", f.C, code, message)
			return
		}
		m.s.Serial++
		row := newUrDish{N: m.s.Serial, C: f.C, By: id, Name: name, B: newUrTableBites}
		m.s.Rows = append(m.s.Rows, row)
		m.s.Total++
		day := floorDiv(m.h.Now().UnixMilli()-gameEpochMs, gameDayMs)
		last, had := m.s.Daily[id]
		first := !had || last != day
		m.s.Daily[id] = day
		m.saveSoon()
		log.Printf("new ur table: %d laid %s (%d on the table, %d in all, first today %v)", id, f.C, len(m.s.Rows), m.s.Total, first)
		m.broadcast(map[string]any{"t": "urtable_laid", "row": row, "total": m.s.Total}, id)
		mine := map[string]any{"t": "urtable_laid", "street": cl.Street(), "row": row, "total": m.s.Total, "mine": true, "first": first}
		if use != nil {
			mine["use"] = use
		}
		m.h.SendLocked(cl, mine)
	})
}

// eat is one bite of the oldest dish of a kind: the server gives it, so the last bite is had once.
func (m *newUrTable) eat(cl *Client, frame json.RawMessage) {
	var f struct {
		C string `json:"c"`
	}
	if json.Unmarshal(frame, &f) != nil || f.C == "" || len(f.C) > 64 {
		return
	}
	id := cl.ID()
	code, message := m.here(cl)
	now := m.h.Now()
	if at, ok := m.eatAt[id]; code == "" && ok && now.Sub(at) < feastDayEvery {
		code, message = "slow_down", newUrTableTextSlow
	}
	ate := m.eaten(id)
	if code == "" && ate >= newUrTableCap {
		code, message = "full", newUrTableTextCap
	}
	at := -1
	for i, r := range m.s.Rows {
		if r.C == f.C {
			at = i
			break
		}
	}
	if code == "" && at < 0 {
		code, message = "gone", newUrTableTextGone
	}
	if code != "" {
		m.refuse(cl, "eat", f.C, code, message)
		return
	}
	m.eatAt[id] = now
	m.s.Rows[at].B--
	row := m.s.Rows[at]
	if row.B <= 0 {
		m.s.Rows = append(m.s.Rows[:at:at], m.s.Rows[at+1:]...)
	}
	m.s.Ate[id] = &newUrAte{Day: m.urDay(), N: ate + 1}
	m.saveSoon()
	m.broadcast(map[string]any{"t": "urtable_bite", "n": row.N, "b": row.B}, id)
	m.h.SendLocked(cl, map[string]any{"t": "urtable_ate", "street": cl.Street(), "n": row.N, "b": row.B, "c": row.C, "ate": ate + 1})
}

// broadcast sends one message to everyone at the table but `except`.
func (m *newUrTable) broadcast(msg map[string]any, except int64) {
	for _, street := range []string{"G" + newUrTableStreetKey, "L" + newUrTableStreetKey} {
		one := map[string]any{"street": street}
		for k, v := range msg {
			one[k] = v
		}
		m.h.BroadcastStreetLocked(street, one, except)
	}
}

// save writes the table off the hub lock (statewrite.go).
func (m *newUrTable) save() {
	if m.path == "" {
		return
	}
	b, _ := json.Marshal(m.s)
	if err := writeStateSoon(m.path, b); err != nil {
		log.Printf("new ur table %s: %v", m.path, err)
	}
}

// saveSoon coalesces rapid party-table lays and bites in production while keeping test writes immediate.
func (m *newUrTable) saveSoon() {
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

func (m *newUrTable) flushSave() {
	if m.saveStop != nil {
		m.saveStop()
		m.saveStop = nil
	}
	if m.saveAt {
		m.saveAt = false
		m.save()
	}
}
