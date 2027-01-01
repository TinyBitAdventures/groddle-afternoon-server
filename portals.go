package main

// Hyperspacetime Portal Doors, poured from a Door Drink (#1053, Austin 2026-12-07: shared, with one
// chain for the whole world, as Glitch). A pour put a `portal` item on the street that everyone there
// saw and anyone could enter:
//
//   - items/potion_chris.js onPour 531-536: portal_group.create_portal(pc.location, pc.x, pc.y), the
//     group config_prod.js portal_group (one object for the whole world). canPour 512-526 refuses a
//     POL (a home), an instance and Hell: "You can't pour this potion here." points_capacity 3: three
//     pours a bottle (potion_base use(1)).
//   - groups/portal.js create_portal 8-16 places the door (bump_drop_location keeps it 100 px off a
//     signpost: the game does that before it asks, as it knows the street's signposts); the door's
//     initPortal calls set_active_portal 48-84: the new door is the active one and leads to the door
//     that was active before (none for the very first: "This portal's destination has yet to be
//     created."); every older door now leads to the new one; and every door but those two goes 10 s
//     after it was made (events_add delete_portal, duration max(10 s - age, 0)). So a door stays
//     until two more have been poured after it.
//   - items/portal.js openDoor 66-86 and doorClosing 122-132: the door a player leaves by swings open and
//     shuts 2 s after the last traveller, and the whole street sees it (I1604). The door they arrive at
//     stays shut.
//   - items/portal.js verbs.enter: anyone may enter a door that has somewhere to go; the trip is the
//     player's own teleport (pc.teleportToLocation to the door's target), here made by the player's
//     own page to the street and spot it was told.
//
// Client to server:
//
//	{"t":"portal_pour","street":"G…","x":512,"y":-80,"tag":"d3"}   the pour's 2.5 s ended where the game stood the door
//	{"t":"portal_open","street":"G…","id":3}                       going through that door, before the trip starts (I1604)
//
// Server to client:
//
//	{"t":"portal_opened","street":"G…","id":3}                     to everyone else there: it swings open (the page shuts it)
//	{"t":"portal_poured","tag":"d3","ok":true,"door":Door,"use":{…}}   to the pourer (ok false: "why", "message"; nothing used)
//	{"t":"portal_doors","street":"G…","doors":[Door]}                 a street's doors: to everyone there when they change,
//	                                                                    and to a player joining a street that has any
//
// Door is {"id","x","y","target":{"street","x","y"} (absent: no destination yet),"ms" (time left
// before it goes; absent while it stays),"locked" (true: poured on a street still being built, it
// never links)}.
//
// Trust. The bottle is the site's ledger's (objects_uses.go; the site's LedgerUse.php knows the Door
// Drink's three pours): the door goes into the chain only after one pour is used, the go-ahead
// carries the ledger's word ("use"), and without a bottle the pourer hears the ledger's line and
// nothing opens. Without the ledger (tests, -trade-ledger off) the bottle is the client's word. The
// door stands where the game put it only within portalSpotSlack of where this server last saw the
// pourer (the signpost nudge moves it at most 200 px); further off it stands at the pourer's feet.
//
// A street still being built (I273, #845; Austin 2026-12-07): items/portal.js initPortal 101-107 skipped
// set_active_portal on a street locked by a street project (locations/inc_jobs.js jobs_is_street_locked
// 723-735). The door stood with no destination, no other door led to it, and nothing deleted it, so no
// door ever led to an unbuilt street. Here the same, asking the projects module (projects.locked,
// closedStreets: the world's projects, not a player's kept roads); the door says so ("locked": true). A
// door left active on such a street (state from before) is no destination for the next pour.
//
// Ours: one pour a player per 2 s (the pour itself takes 2.5 s). The chain and its doors outlive a
// restart (-portals-file, realtime-portals.json beside -secret-file; off: memory only).

import (
	"encoding/json"
	"flag"
	"log"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	useDoorDrink = "potion_chris" // js/door-drink.js DOOR_DRINK

	portalDeleteAfter = 10 * time.Second // groups/portal.js set_active_portal: 10*1000 from the door's making
	portalPourEvery   = 2 * time.Second
	portalSpotSlack   = 250.0
	portalOpenEvery   = time.Second // I1604, ours: a player opens at most one door a second for the others
	portalOpenReach   = 400.0       // I1604, ours: how far from it, as this server last saw them (a click, and the lag)

	portalTextWhere = "You can't pour this potion here." // potion_chris.js canPour
	portalTextSlow  = "Slow down a little."
)

var portalsFileFlag = flag.String("portals-file", "", "file that keeps the spacetime portal doors poured from Door Drinks and their one chain (default: realtime-portals.json beside -secret-file; off: memory only)")

// portalsFileForTest lets a test give the module a state file; under go test the flag is ignored.
var portalsFileForTest string

// portalTagRe is a pour's tag, the game's name for the door it shows while it waits.
var portalTagRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,24}$`)

type portalSpot struct {
	Street string  `json:"street"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
}

type portalDoor struct {
	ID     int64       `json:"id"`
	Street string      `json:"street"`
	X      float64     `json:"x"`
	Y      float64     `json:"y"`
	Made   int64       `json:"made"`           // Unix ms it was poured
	Gone   int64       `json:"gone,omitempty"` // Unix ms it goes (0: it stays for now)
	Target *portalSpot `json:"target,omitempty"`
	Locked bool        `json:"locked,omitempty"` // I273: poured on a street still being built, outside the chain
	stop   func() bool
}

type portals struct {
	h      *Hub
	uses   *useAsker
	seq    int64
	active int64 // portal_group.active: the newest door
	doors  map[int64]*portalDoor
	pourAt map[int64]time.Time
	openAt map[int64]time.Time // I1604: when each player last opened a door
	path   string
	saveAt bool
	armed  bool // the doors loaded from the file have their timers
}

func init() { modules = append(modules, newPortals) }

func newPortals(h *Hub) Module {
	m := &portals{h: h, uses: newUseAsker(h, "portals: Door Drinks"), doors: map[int64]*portalDoor{}, pourAt: map[int64]time.Time{}, openAt: map[int64]time.Time{}, armed: true}
	if m.path = statePath(portalsFileForTest, portalsFileFlag, "realtime-portals.json"); m.path != "" {
		if err := m.load(); err != nil {
			log.Printf("portals %s: %v (the doors are kept in memory only)", m.path, err)
			m.path = ""
		}
	}
	return m
}

func (m *portals) Register(r *Registry) {
	r.Handle("portal_pour", m.pour)
	r.Handle("portal_open", m.open)
	r.OnJoin(m.joined)
	r.OnDisconnect(func(cl *Client) { delete(m.pourAt, cl.ID()); delete(m.openAt, cl.ID()) })
	r.OnShutdown(func() { m.save() })
	// For tests and other modules: the doors on a street and the newest door's id.
	r.Provide("portals.count", func(street string) int { return len(m.on(street)) })
	r.Provide("portals.active", func() int64 { return m.active })
}

// portalStreetOK is canPour's place check: no home, house, Tower floor or instance (a street id with
// "_"), nowhere in Naraka.
func portalStreetOK(street string) bool {
	return street != "" && streetRe.MatchString(street) && !strings.Contains(street, "_") && !inNaraka(street)
}

func (m *portals) pour(cl *Client, frame json.RawMessage) {
	var msg struct {
		Street string   `json:"street"`
		X      *float64 `json:"x"`
		Y      *float64 `json:"y"`
		Tag    string   `json:"tag"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	tag := ""
	if portalTagRe.MatchString(msg.Tag) {
		tag = msg.Tag
	}
	refuse := func(why, text string) {
		m.h.SendLocked(cl, map[string]any{"t": "portal_poured", "tag": tag, "ok": false, "why": why, "message": text})
	}
	m.armLoaded()
	now := m.h.Now()
	if at, ok := m.pourAt[cl.ID()]; ok && now.Sub(at) < portalPourEvery {
		refuse("slow", portalTextSlow)
		return
	}
	street := cl.Street()
	if !portalStreetOK(street) || (msg.Street != "" && msg.Street != street) {
		refuse("where", portalTextWhere)
		return
	}
	x, y := cl.Pos()
	if msg.X != nil && msg.Y != nil && !math.IsNaN(*msg.X) && !math.IsNaN(*msg.Y) &&
		math.Abs(*msg.X-x) <= portalSpotSlack && math.Abs(*msg.Y-y) <= portalSpotSlack {
		x, y = *msg.X, *msg.Y
	}
	x, y = math.Round(x), math.Round(y)
	m.pourAt[cl.ID()] = now
	m.uses.ask(cl, useDoorDrink, 0, func(use map[string]any, code, message string) {
		if code != "" {
			if cl.Online() {
				refuse(code, message)
			}
			return
		}
		if !cl.Online() || cl.Street() != street {
			// Gone elsewhere while the ledger answered: the pour goes back.
			if use != nil {
				m.uses.giveBack(use, cl.ID())
			}
			if cl.Online() {
				refuse("where", portalTextWhere)
			}
			return
		}
		d := m.place(street, x, y)
		ok := map[string]any{"t": "portal_poured", "tag": tag, "ok": true, "door": m.view(d, m.h.Now())}
		if use != nil {
			ok["use"] = use
		}
		m.h.SendLocked(cl, ok)
		log.Printf("portals: %d poured door %d on %s (%d doors in the chain)", cl.ID(), d.ID, street, len(m.doors))
	})
}

// open tells the rest of the street that a door swings open for cl (I1604). It is only a picture: the trip
// is the player's own teleport, and a door that leads nowhere does not open (items/portal.js verbs.enter).
func (m *portals) open(cl *Client, frame json.RawMessage) {
	var msg struct {
		Street string `json:"street"`
		ID     int64  `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	street := cl.Street()
	d := m.doors[msg.ID]
	if d == nil || street == "" || d.Street != street || d.Target == nil || (msg.Street != "" && msg.Street != street) {
		return
	}
	x, y := cl.Pos()
	if math.Abs(d.X-x) > portalOpenReach || math.Abs(d.Y-y) > portalOpenReach {
		return
	}
	now := m.h.Now()
	if at, ok := m.openAt[cl.ID()]; ok && now.Sub(at) < portalOpenEvery {
		return
	}
	m.openAt[cl.ID()] = now
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "portal_opened", "street": street, "id": d.ID}, cl.ID())
}

// place is create_portal + set_active_portal: the new door leads to the door active before it, every
// older door to the new one, and every door but those two goes 10 s after it was made. Each street
// whose doors changed is told. A door on a street still being built stands outside the chain (I273).
func (m *portals) place(street string, x, y float64) *portalDoor {
	now := m.h.Now()
	m.seq++
	d := &portalDoor{ID: m.seq, Street: street, X: x, Y: y, Made: msOf(now)}
	if m.streetLocked(street) {
		d.Locked = true
		m.doors[d.ID] = d
		m.tell(street)
		m.saveSoon()
		return d
	}
	old := m.doors[m.active]
	if old != nil && m.streetLocked(old.Street) {
		old = nil
	}
	if old != nil {
		d.Target = &portalSpot{Street: old.Street, X: old.X, Y: old.Y}
	}
	changed := map[string]bool{street: true}
	for _, o := range m.doors {
		if o.Locked {
			continue
		}
		o.Target = &portalSpot{Street: street, X: x, Y: y}
		changed[o.Street] = true
		if o != old && o.Gone == 0 {
			o.Gone = o.Made + portalDeleteAfter.Milliseconds()
			m.arm(o)
		}
	}
	m.doors[d.ID] = d
	m.active = d.ID
	streets := make([]string, 0, len(changed))
	for s := range changed {
		streets = append(streets, s)
	}
	sort.Strings(streets)
	for _, s := range streets {
		m.tell(s)
	}
	m.saveSoon()
	return d
}

// streetLocked is jobs_is_street_locked: the projects module's word (false in a build without it).
func (m *portals) streetLocked(street string) bool {
	locked, _ := m.h.ProvidedLocked("projects.locked").(func(string) bool)
	return locked != nil && locked(street)
}

// arm sets the timer of a door that goes (delete_portal).
func (m *portals) arm(d *portalDoor) {
	if d.stop != nil {
		d.stop()
	}
	wait := time.Duration(max(0, d.Gone-msOf(m.h.Now()))) * time.Millisecond
	id := d.ID
	d.stop = m.h.After(wait, func() { m.remove(id) })
}

// armLoaded gives the doors read from the file their timers, on the first act after a start (the
// hub's timers are not the tests' until NewHub returns).
func (m *portals) armLoaded() {
	if m.armed {
		return
	}
	m.armed = true
	for _, d := range m.doors {
		if d.Gone > 0 {
			m.arm(d)
		}
	}
}

// remove is delete_portal: the door goes for everyone on its street.
func (m *portals) remove(id int64) {
	d := m.doors[id]
	if d == nil {
		return
	}
	delete(m.doors, id)
	if m.active == id {
		m.active = 0
	}
	m.tell(d.Street)
	m.saveSoon()
}

// on lists a street's doors, oldest first.
func (m *portals) on(street string) []*portalDoor {
	out := []*portalDoor{}
	for _, d := range m.doors {
		if d.Street == street {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *portals) view(d *portalDoor, now time.Time) map[string]any {
	v := map[string]any{"id": d.ID, "x": d.X, "y": d.Y}
	if d.Target != nil {
		v["target"] = map[string]any{"street": d.Target.Street, "x": d.Target.X, "y": d.Target.Y}
	}
	if d.Locked {
		v["locked"] = true
	}
	if d.Gone > 0 {
		v["ms"] = max(0, d.Gone-msOf(now))
	}
	return v
}

func (m *portals) doorsOf(street string) map[string]any {
	now := m.h.Now()
	list := []map[string]any{}
	for _, d := range m.on(street) {
		list = append(list, m.view(d, now))
	}
	return map[string]any{"t": "portal_doors", "street": street, "doors": list}
}

// tell sends a street's doors to everyone on it.
func (m *portals) tell(street string) {
	m.h.BroadcastStreetLocked(street, m.doorsOf(street), 0)
}

// joined sends the street's doors to a player arriving (a street with none sends nothing: the game
// forgets a street's doors as it leaves it).
func (m *portals) joined(cl *Client) {
	m.armLoaded()
	street := cl.Street()
	if street == "" || len(m.on(street)) == 0 {
		return
	}
	m.h.SendLocked(cl, m.doorsOf(street))
}

// —— State file ——

type portalsFile struct {
	V      int           `json:"v"`
	Seq    int64         `json:"seq"`
	Active int64         `json:"active,omitempty"`
	Doors  []*portalDoor `json:"doors"`
}

func (m *portals) load() error {
	var f portalsFile
	ok, err := readStateFile("portals", m.path, &f)
	if err != nil || !ok {
		return err
	}
	for _, d := range f.Doors {
		if d == nil || d.ID <= 0 || !portalStreetOK(d.Street) || m.doors[d.ID] != nil {
			continue
		}
		if d.Locked || (d.Target != nil && !portalStreetOK(d.Target.Street)) {
			d.Target = nil
		}
		d.stop = nil
		m.doors[d.ID] = d
		m.seq = max(m.seq, d.ID)
		if d.Gone > 0 {
			m.armed = false
		}
	}
	m.seq = max(m.seq, f.Seq)
	if m.doors[f.Active] != nil {
		m.active = f.Active
	}
	log.Printf("portals %s: %d doors, newest %d", m.path, len(m.doors), m.active)
	return nil
}

func (m *portals) save() bool {
	if m.path == "" {
		return true
	}
	f := portalsFile{V: 1, Seq: m.seq, Active: m.active, Doors: []*portalDoor{}}
	ids := make([]int64, 0, len(m.doors))
	for id := range m.doors {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		f.Doors = append(f.Doors, m.doors[id])
	}
	b, err := json.Marshal(f)
	if err == nil {
		err = writeStateSoon(m.path, b)
	}
	if err != nil {
		log.Printf("portals %s: %v", m.path, err)
		return false
	}
	return true
}

func (m *portals) saveSoon() {
	if m.path == "" || m.saveAt {
		return
	}
	m.saveAt = true
	m.h.After(time.Second, func() {
		m.saveAt = false
		m.save()
	})
}
