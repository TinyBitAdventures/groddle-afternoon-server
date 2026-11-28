package main

// Potions poured onto the street for everyone (#758, Austin's ruling 2026-11-28: share all four, as
// Glitch). Each pour put an item on the location, which every player there saw and could touch:
//
//   - Rainbow Juice (items/potion_rainbow_juice.js onPour 554-557): createItemStackWithPoof
//     'anti_gravitys_rainbow' at the pourer's feet. anti_gravitys_rainbow.js onCreate deletes it after
//     5 minutes (apiSetTimer 'apiDelete' 5*60*1000); touching it (physics onPlayerCollision) gives the
//     toucher gravity -5 for 2 s (instanceProps gravity "-5", duration "2", a 25 x 25 hit box).
//   - Embiggenifying Potion (potion_avatar_large.js onPour): 'avatar_embiggenifier', gone after 120 s
//     (onCreate apiSetTimer 120*1000); touching it scales the toucher 1.2x for 10 s (pc_scale "1.2",
//     duration "10", a 75 x 130 hit box, removes_ctpc_effects "1": it replaces the other clouds'
//     effect) with BIGENNIFY.
//   - De-Embiggenifying Potion (potion_avatar_small.js onPour): 'avatar_smallifier', the same, 0.6x,
//     vx_max 0.8 and friction_air 1.5, with SMALLIFY.
//   - Alphabet Sauce (potion_alphabet_sauce.js onPour 551-559): 'alphabet_sauce' with the word, and
//     sendLocationActivity "<name> poured an Alphabet Sauce to try and spell: <word>" to everyone else
//     there. alphabet_sauce.js: a 450 x 450 hit box, destroyed after 5 minutes (onCreate); when it
//     lands everyone within 450 px with no letter gets one (onContainerChanged); walking into it rolls
//     a new letter (onPlayerCollision: the weights below, randInt inclusive, so one roll in 102 reads
//     past the end and stays '1', which shows nothing); the letter is an indicator over the player,
//     announced to the location (inc_announcements.js announce_add_indicator 618-642,
//     location.apiSendAnnouncement), and leaving the street while the sauce is there takes it off
//     (onPlayerExit). destroy() leaves the letters (its TODO).
//
// Who is affected: the item is the street's, so everyone there (and anyone who arrives while it lasts)
// sees it; the touch is each player's own. A scale change was told to the location as well
// (players/inc_physics.js sendPhysicsAdjustments 387-410: pc_physics_changes to everyone else there),
// so the others see the toucher big or small; the rainbow's lift shows in the toucher's moves.
//
// Client to server:
//
//	{"t":"potion_pour","cls":"potion_rainbow_juice","street":"G…","k":0,"word":"hello"}   the pour's 2.5 s ended
//	{"t":"potion_touch","id":12}                                                           your Glitch walked into item 12
//
// Server to client:
//
//	{"t":"potion_poured","cls":"…","ok":true,"item":Item,"use":{…}}     to the pourer (ok false: "why", "message"; nothing used)
//	{"t":"potion_item","street":"G…","item":Item}                         to everyone else on the street
//	{"t":"potion_gone","id":12,"street":"G…"}                           to the street when its time is up, all together
//	{"t":"potion_touched","id":7,"cls":"avatar_embiggenifier","ms":10000}   to the rest of the street: player 7 touched a cloud or rainbow
//	{"t":"potion_letter","id":7,"letter":"E"}                            to the street (the player too): player 7's letter ("" none)
//	{"t":"potion_state","street":"G…","items":[Item],"letters":[{"id","letter"}],"scaled":[{"id","cls","ms"}]}   to a player joining a street with any
//
// Item is {"id","cls","item","x","y","ms" (left),"by","name","word" (the sauce's, through the word filter)}.
//
// Trust. The bottle is the site's ledger's to confirm (objects_uses.go; the site's LedgerUse.php knows
// each class's pours: 5 for the clouds, 1 for the rainbow and the sauce): the item goes on the street
// only after one pour is used, the go-ahead carries the ledger's word ("use") and without the bottle
// the pourer hears the ledger's line and nothing appears. Without the ledger (tests, -trade-ledger off)
// the bottle is the client's word. The item stands where this server last saw the pourer (their own
// moves), never a position the message names. The pour's own rules (not near a signpost, not in the
// puzzle rooms, the sauce's 3 to 140 letters) are the game's, as today.
//
// Ours: one pour a player per 2 s, and at most potionStreetMax poured items on a street at once (Glitch
// had no cap; a crowd pouring together fills the street); a touch is taken once a player per item per
// 250 ms and only near the item (the hit box and 300 px for a move still on its way); a player's
// letter stays with them while the server runs (the source kept it on the player for good); the items
// live in memory only (a restart takes them off the street early; they last at most 5 minutes).

import (
	"encoding/json"
	"log"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"time"
)

const (
	potionPourEvery  = 2 * time.Second
	potionTouchEvery = 250 * time.Millisecond
	potionStreetMax  = 20
	potionTouchSlack = 300.0

	potionTextWhere = "You can't pour this here"                                        // potion_rainbow_juice.js canPour
	potionTextFull  = "There are too many potions poured here already. Try again soon." // ours: potionStreetMax
	potionTextSlow  = "Slow down a little."
)

// potionKind is what one pour puts on the street (the item's initInstanceProps and onCreate).
type potionKind struct {
	item   string
	life   time.Duration
	w, h   float64
	scale  float64       // pc_scale a touch gives (1: none)
	effect time.Duration // how long a touch's physics last
}

var streetPotionKinds = map[string]potionKind{
	"potion_rainbow_juice":  {item: "anti_gravitys_rainbow", life: 5 * time.Minute, w: 25, h: 25, scale: 1, effect: 2 * time.Second},
	"potion_avatar_large":   {item: "avatar_embiggenifier", life: 120 * time.Second, w: 75, h: 130, scale: 1.2, effect: 10 * time.Second},
	"potion_avatar_small":   {item: "avatar_smallifier", life: 120 * time.Second, w: 75, h: 130, scale: 0.6, effect: 10 * time.Second},
	"potion_alphabet_sauce": {item: "alphabet_sauce", life: 5 * time.Minute, w: 450, h: 450},
}

// sauceRadius is onContainerChanged's 450 px.
const sauceRadius = 450.0

// sauceWeights is alphabet_sauce.js onPlayerCollision's weight list: 1-26 A-Z, 27 a heart.
var sauceWeights = []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 2, 3, 4, 4, 4, 4, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 6, 7, 8, 8, 8, 8, 8, 8, 9, 9, 9, 9, 9, 9, 9, 9, 10, 11, 12, 12, 12, 13, 14, 14, 14, 14, 14, 14, 14, 14, 14, 15, 15, 15, 15, 15, 15, 15, 15, 15, 16, 17, 18, 18, 18, 18, 18, 19, 19, 19, 19, 19, 19, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 20, 21, 21, 22, 23, 24, 25, 26, 27, 27}

// sauceLetter is one roll: randInt(0, weight.length) is inclusive (common.js 691), so the roll past
// the end matches no case and the letter stays '1'.
func sauceLetter(roll func(n int) int) string {
	i := roll(len(sauceWeights) + 1)
	if i < 0 || i >= len(sauceWeights) {
		return "1"
	}
	n := sauceWeights[i]
	if n == 27 {
		return "heart"
	}
	return string(rune('A' + n - 1))
}

// sauceWordRe: onInputBoxResponse keeps the letters only, lower case, at most 140 (the game sends that).
var sauceWordRe = regexp.MustCompile(`^[a-z]{1,140}$`)

type pouredItem struct {
	id     int64
	cls    string
	kind   potionKind
	street string
	x, y   float64
	word   string
	by     int64
	name   string
	ends   time.Time
	stop   func() bool
}

type potionScaled struct {
	cls   string // the item class touched
	until time.Time
}

type streetPotions struct {
	h       *Hub
	uses    *useAsker
	roll    func(n int) int
	seq     int64
	items   map[string][]*pouredItem // street -> items on it
	pourAt  map[int64]time.Time
	touchAt map[[2]int64]time.Time // player, item
	letters map[int64]string       // pc.letter (has_letter)
	scaled  map[int64]potionScaled // a cloud's scale a player has now (on their street)
}

func init() { modules = append(modules, newStreetPotions) }

func newStreetPotions(h *Hub) Module {
	return &streetPotions{
		h:       h,
		uses:    newUseAsker(h, "street potions: Rainbow Juice, Embiggenifying and De-Embiggenifying Potions, Alphabet Sauce"),
		roll:    rand.IntN,
		items:   map[string][]*pouredItem{},
		pourAt:  map[int64]time.Time{},
		touchAt: map[[2]int64]time.Time{},
		letters: map[int64]string{},
		scaled:  map[int64]potionScaled{},
	}
}

func (m *streetPotions) Register(r *Registry) {
	r.Handle("potion_pour", m.pour)
	r.Handle("potion_touch", m.touch)
	r.OnJoin(m.joined)
	r.OnLeave(m.left)
	r.OnDisconnect(func(cl *Client) {
		delete(m.pourAt, cl.ID())
		delete(m.scaled, cl.ID())
	})
	// For tests and other modules: how many poured items a street has.
	r.Provide("potions.count", func(street string) int { return len(m.items[street]) })
}

func (m *streetPotions) view(it *pouredItem, now time.Time) map[string]any {
	v := map[string]any{"id": it.id, "cls": it.cls, "item": it.kind.item, "x": it.x, "y": it.y,
		"ms": max(0, it.ends.Sub(now).Milliseconds()), "by": it.by, "name": it.name}
	if it.word != "" {
		v["word"] = filterWords(it.word) // wordfilter.go: nobody hears a bad word
	}
	return v
}

func (m *streetPotions) pour(cl *Client, frame json.RawMessage) {
	var msg struct {
		Cls    string `json:"cls"`
		Street string `json:"street"`
		K      *int   `json:"k"`
		Word   string `json:"word"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	kind, ok := streetPotionKinds[msg.Cls]
	if !ok {
		return
	}
	refuse := func(why, text string) {
		m.h.SendLocked(cl, map[string]any{"t": "potion_poured", "cls": msg.Cls, "ok": false, "why": why, "message": text})
	}
	now := m.h.Now()
	if at, ok := m.pourAt[cl.ID()]; ok && now.Sub(at) < potionPourEvery {
		refuse("slow", potionTextSlow)
		return
	}
	street := cl.Street()
	if street == "" || (msg.Street != "" && msg.Street != street) {
		refuse("where", potionTextWhere)
		return
	}
	word := ""
	if kind.item == "alphabet_sauce" {
		if !sauceWordRe.MatchString(msg.Word) {
			// onInputBoxResponse: no letters, no pour (the bottle stays).
			refuse("word", "")
			return
		}
		word = msg.Word
	}
	if len(m.items[street]) >= potionStreetMax {
		refuse("full", potionTextFull)
		return
	}
	m.pourAt[cl.ID()] = now
	m.uses.askCopy(cl, msg.Cls, 0, copyOf(msg.K), func(use map[string]any, code, message string) {
		if code != "" {
			if cl.Online() {
				refuse(code, message)
			}
			return
		}
		if !cl.Online() || cl.Street() != street || len(m.items[street]) >= potionStreetMax {
			// Gone elsewhere (or the street filled) while the ledger answered: the pour goes back.
			if use != nil {
				m.uses.giveBack(use, cl.ID())
			}
			if cl.Online() {
				if cl.Street() != street {
					refuse("where", potionTextWhere)
				} else {
					refuse("full", potionTextFull)
				}
			}
			return
		}
		m.place(cl, street, msg.Cls, kind, word, use)
	})
}

// place puts the poured item on street where the pourer stands, for everyone there.
func (m *streetPotions) place(cl *Client, street, cls string, kind potionKind, word string, use map[string]any) {
	now := m.h.Now()
	x, y := cl.Pos()
	m.seq++
	it := &pouredItem{id: m.seq, cls: cls, kind: kind, street: street, x: math.Round(x), y: math.Round(y), word: word,
		by: cl.ID(), name: cl.Name(), ends: now.Add(kind.life)}
	it.stop = m.h.After(kind.life, func() { m.expire(it) })
	m.items[street] = append(m.items[street], it)
	ok := map[string]any{"t": "potion_poured", "cls": cls, "ok": true, "item": m.view(it, now)}
	if use != nil {
		ok["use"] = use
	}
	m.h.SendLocked(cl, ok)
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "potion_item", "street": street, "item": m.view(it, now)}, cl.ID())
	log.Printf("potions: %s (%d) poured %s on %s (item %d, %d there)", cl.Name(), cl.ID(), cls, street, it.id, len(m.items[street]))
	if kind.item == "alphabet_sauce" {
		// onContainerChanged: everyone within 450 px with no letter gets one.
		players := m.h.StreetLocked(street)
		sort.Slice(players, func(i, j int) bool { return players[i].ID() < players[j].ID() })
		for _, o := range players {
			if m.letters[o.ID()] != "" {
				continue
			}
			ox, oy := o.Pos()
			if math.Hypot(ox-it.x, oy-it.y) <= sauceRadius {
				m.setLetter(o, street)
			}
		}
	}
}

// expire is the item's apiDelete / destroy: off the street for everyone at once.
func (m *streetPotions) expire(it *pouredItem) {
	list := m.items[it.street]
	for i, x := range list {
		if x == it {
			m.items[it.street] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(m.items[it.street]) == 0 {
		delete(m.items, it.street)
	}
	for k := range m.touchAt {
		if k[1] == it.id {
			delete(m.touchAt, k)
		}
	}
	m.h.BroadcastStreetLocked(it.street, map[string]any{"t": "potion_gone", "id": it.id, "street": it.street}, 0)
}

func (m *streetPotions) find(street string, id int64) *pouredItem {
	for _, it := range m.items[street] {
		if it.id == id {
			return it
		}
	}
	return nil
}

// touch is a player's Glitch walking into an item (onPlayerCollision), from their own game: the
// effect is theirs (their game runs it), what the others see of it is told here.
func (m *streetPotions) touch(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	street := cl.Street()
	it := m.find(street, msg.ID)
	if it == nil {
		return
	}
	now := m.h.Now()
	key := [2]int64{cl.ID(), it.id}
	if at, ok := m.touchAt[key]; ok && now.Sub(at) < potionTouchEvery {
		return
	}
	x, y := cl.Pos()
	if math.Abs(x-it.x) > it.kind.w/2+potionTouchSlack || y < it.y-it.kind.h-potionTouchSlack || y > it.y+potionTouchSlack {
		return
	}
	m.touchAt[key] = now
	if it.kind.item == "alphabet_sauce" {
		// onPlayerCollision: a fresh roll replaces the letter.
		m.setLetter(cl, street)
		return
	}
	if it.kind.scale != 1 {
		m.scaled[cl.ID()] = potionScaled{cls: it.kind.item, until: now.Add(it.kind.effect)}
	} else if s, ok := m.scaled[cl.ID()]; ok && !now.Before(s.until) {
		delete(m.scaled, cl.ID())
	}
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "potion_touched", "id": cl.ID(), "cls": it.kind.item, "ms": it.kind.effect.Milliseconds()}, cl.ID())
}

// setLetter rolls cl's letter and tells the street (cl too).
func (m *streetPotions) setLetter(cl *Client, street string) {
	letter := sauceLetter(m.roll)
	m.letters[cl.ID()] = letter
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "potion_letter", "id": cl.ID(), "letter": letter}, 0)
}

// joined sends the street's poured items, letters and scales to a player arriving, and their letter
// to the others (announce_show_indicators on arrival).
func (m *streetPotions) joined(cl *Client) {
	street := cl.Street()
	if street == "" {
		return
	}
	now := m.h.Now()
	items := []map[string]any{}
	for _, it := range m.items[street] {
		items = append(items, m.view(it, now))
	}
	letters := []map[string]any{}
	scaled := []map[string]any{}
	players := m.h.StreetLocked(street)
	sort.Slice(players, func(i, j int) bool { return players[i].ID() < players[j].ID() })
	for _, o := range players {
		if l := m.letters[o.ID()]; l != "" {
			letters = append(letters, map[string]any{"id": o.ID(), "letter": l})
		}
		if s, ok := m.scaled[o.ID()]; ok && now.Before(s.until) && o.ID() != cl.ID() {
			scaled = append(scaled, map[string]any{"id": o.ID(), "cls": s.cls, "ms": s.until.Sub(now).Milliseconds()})
		}
	}
	// Nothing poured, lettered or scaled here: nothing to send (a game forgets a street's items as it leaves it).
	if len(items)+len(letters)+len(scaled) > 0 {
		m.h.SendLocked(cl, map[string]any{"t": "potion_state", "street": street, "items": items, "letters": letters, "scaled": scaled})
	}
	if l := m.letters[cl.ID()]; l != "" {
		m.h.BroadcastStreetLocked(street, map[string]any{"t": "potion_letter", "id": cl.ID(), "letter": l}, cl.ID())
	}
}

// left: the physics end with the street (is_permanent 0), and a sauce still on the street takes the
// letter away (alphabet_sauce.js onPlayerExit).
func (m *streetPotions) left(cl *Client, street string) {
	delete(m.scaled, cl.ID())
	if m.letters[cl.ID()] == "" {
		return
	}
	for _, it := range m.items[street] {
		if it.kind.item == "alphabet_sauce" {
			delete(m.letters, cl.ID())
			return
		}
	}
}
