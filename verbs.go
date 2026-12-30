package main

// What one player does to another (Track M, lane VERBS): the item
// verbs of the original that need a real player at the other end.
//
//   - The player menu's emotes (main.js:3547-3580 lists every is_emote verb of
//     the pack's items when the target is online and on your street, and
//     neither of you blocks the other): the Emotional Bear's Hug, High Five,
//     Kiss and Moon (items/emotional_bear.js 54-400) and the Plank's Splank
//     (items/plank.js 30-89).
//   - Two pack verbs that ask whom (requires_target_pc, not emotes): the
//     Watering Can's Soak (items/watering_can.js 273-332) and the Play for
//     of a Musicblock (musicblock_*.js verbs.play_for 94-252) or the Conch
//     (items/conch.js verbs.play_for 130-288, #847).
//   - Random Kindness's Bestow (items/random_kindness.js 274-328, requires_target_pc,
//     disable_proximity): a third pack verb that asks whom, within the street, with no
//     distance limit. Each one uses a point of the item through the site's ledger first
//     (objects_uses.go, 20 points, gone at 0), so a client without one can't bestow, and
//     can't send more than the item's 20. The target's game answers verb_landed with what
//     it gained (mood if its mood is below its energy, else energy: its own metabolics,
//     as every reward is) and the giver hears which landed.
//   - Charades (items/potion_charades.js 511-552, catalog_buffs.js charades
//     400-426, main.js 1766-1793, location.js 889-892): the drinker picks a
//     secret word the server keeps; the first other player on the street to
//     say it in chat wins 50 iMG and 250 currants. The word drinks the potion
//     (521-531), and the site's ledger takes it before the game starts
//     (objects_uses.go, one whole item): a player who holds none is refused,
//     and a refused start keeps it. charades_started carries "use", and the
//     drinker's game takes the potion from the pack once by its op.
//   - Garlic Breath (items/garlic.js 125-156, G429): the first Garlic eaten while
//     the breath buff is off takes 1 mood per clove, at most 20, from every other
//     player on the street, who hear "Something smells funky." (garlic_breath).
//   - Bacon (items/bacon.js 108-121, I824): a Sniff of a Rasher of Bacon is told to every other
//     player on the street, whose game adds "Something smells delicious." (bacon_sniff). It
//     changes nobody's mood or energy but the sniffer's own.
//   - Epic Blowout (locations/home.js 55-68, 197-218; #1307): a house party,
//     a player's house interior (HOUSE_<id> or HOUSE_<id>_<floor>, a POL with
//     !is_public; never the exterior HOME_<id> home street) with 12 players or
//     more, 11 of them guests under the influence (Buzzed, Smashed, Purple Junk
//     or No-No Powder). It is checked when someone comes in while the owner is
//     there (home.js:55-67) and when someone there gets one of those buffs
//     (inc_buffs.js:199-201).
//
// The server decides who did what to whom: the target is a real player, on
// your street, online, within reach, neither of you blocking the other. Each
// side's game applies its own side once from the server's word, the amounts
// fixed by the verb (js/player-verbs-mp.js holds them, cited), never by
// the doer's claim. Counters (Hanky Splanky, Super Soaker, Blocks That Rock,
// Tickle Me Emo, Rising Moon, the garlic kisses) count only a verb_done.
//
// Client to server:
//
//	{"t":"verb_do","verb":"hug|high_five|kiss|moon|splank|soak|play_for|bestow","to":9,"ref":"…","block":"musicblock_d_green_01","garlic":false,"k":0}
//	        (k: bestow, which Random Kindness: its place among the player's in the pack, objects_uses.go copyOf)
//	{"t":"verb_landed","id":"v-…","stat":"mood|energy","n":50}   the target's game: what a bestow gave it
//	{"t":"charades_start","word":"…"}            the word the drinker chose (cleaned here)
//	{"t":"verbs_influence","on":true}             one of the four party buffs is on (or none is)
//	{"t":"garlic_breath","count":3}               the eater's game: Garlic eaten with no Garlic Breath on (garlic.js:130)
//	{"t":"bacon_sniff"}                           the sniffer's game: a Rasher of Bacon sniffed
//
// Server to client:
//
//	{"t":"verb_done","verb":"hug","ref":"…","status":"ok|refused","text":"…","to":{"id":9,"name":"Bo"},"id":"v-…","block":"…","garlic":false}
//	{"t":"verb_got","verb":"hug","id":"v-…","from":{"id":7,"name":"Ada"},"block":"…","garlic":false}
//	{"t":"verb_landed","verb":"bestow","id":"v-…","to":{"id":9,"name":"Bo"},"stat":"mood","n":50}   to the giver (no stat: nothing landed, or no answer in kindnessWait)
//	{"t":"charades_started","status":"ok|refused","text":"…","word":"…","ends":1730000000000,"use":{"op","c","left","spent","n"}}
//	        to the drinker (refused why "word": a bad word, wordfilter.go; "no_item": the ledger holds no potion)
//	{"t":"charades_on","from":{"id":7,"name":"Ada"},"ends":…,"text":"Ada is playing Charades. …"}   to the street (and to a joiner)
//	{"t":"charades_end","why":"guessed|ruined|timeout|left","word":"…","winner":{…}}            to the drinker
//	{"t":"charades_over","from":{…},"why":"…","winner":{…}|null,"text":"…"}                   to the rest of the street
//	{"t":"charades_won","from":{…},"xp":50,"currants":250,"text":"…","oid":"charades_won:…"}   to the winner ("prize":false, 0 and 0: past the pair's daily count, prizes.go); owed until owed_ack (owe.go)
//	{"t":"party_blowout","owner":7}                                                           to each player at the party
//	{"t":"garlic_smell","from":{"id":7,"name":"Ada"},"count":3,"mood":3}                       to every other player on the eater's street
//	{"t":"bacon_smell","from":{"id":7,"name":"Ada"}}                                          to the others on the sniffer's street, not across a block
//
// Rules kept from the source:
//   - Not yourself ("You can't do that to yourself.", main.js:3166), not a
//     player who is not there (3177) or offline (3182), not one who blocks you
//     ("That player has blocked you.", 3189); within verb_radius 800 px
//     (config_prod.js:37; "That player is too far away. Try moving a little
//     closer.", main.js:3217). Play for asks the street's own players
//     ("Hey! Where'd they go?", musicblock_*.js 113-117).
//   - No emotes in a race ("You're in a race! Save your emotional outbursts
//     for later.", emotional_bear.js 66; "That would be unsportspersonlike of
//     you.", plank.js 44): RACE_ and CROWNS_ streets.
//   - Charades needs someone else on the street ("You need other people around
//     to play Charades. Trying to play with yourself is grossly
//     inappropriate.", potion_charades.js:512), one game at a time ("You are
//     already playing charades.", 514); the word is the input's first 32
//     characters, a-z, 0-9, space and dash, trimmed, lower case (520); an
//     empty word keeps the potion (536). The game lasts 120 s (the buff); a
//     chat line containing the word wins it for its speaker (indexOf, main.js
//     1769), or ruins it when the drinker says it (1770-1775); leaving the
//     street ends it (location.js:889-892, then on_remove's "Nobody guessed").
//   - Epic Blowout: 12 players and 11 influenced guests (home.js:198, 213);
//     the owner may be influenced but is not counted.
//   - Garlic Breath: every other player in pc.location.activePlayers, blocked or
//     not (garlic.js:133 checks only the eater's own tsid); mood_amount =
//     min(1 * count, 20) (131). A second Garlic while the 300 s buff lasts
//     touches nobody (126-127; catalog_buffs.js buff_garlic_breath duration 300),
//     so the server takes one garlic_breath a player per 300 s, whatever the
//     game says (a client can't drain a street's mood by repeating it).
//
// Ours: one verb a second per player, a burst of four (the source's energy
// cost was the only brake; the energy is the client's here); the word is
// never sent to anyone but its drinker; the 250 currants are a signed credit
// (credits.go, why "charades") so the winner's next save may show them; a
// player is told of a blowout once per stay at that home; whether a player
// is under the influence is that player's game's word (verbs_influence),
// acceptable for a badge that moves nothing of value. GRODDLE_VERBS_DEV=1
// uses the source's config.is_dev thresholds (3 players, 3 influenced,
// home.js:198, 213) so four players can see a blowout in QA. Bacon is told at most once a
// minute a player (sniffing keeps the rasher, so nothing else would stop a flood of lines), and
// not across a block (the source told everyone): unlike Garlic nothing is lost by not hearing it.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	verbRadius     = 800 // config_prod.js:37 verb_radius
	verbBurst      = 4
	verbEvery      = time.Second
	charadesFor    = 120 * time.Second // catalog_buffs.js charades duration 120
	charadesWordN  = 32                // potion_charades.js:520 substr(0, 32)
	charadesXP     = 50                // main.js:1781
	charadesPrize  = 250               // main.js:1782
	blowoutPlayers = 12                // home.js:198 activePlayers.length >= 12
	blowoutHigh    = 11                // home.js:213 drugged >= 11
	blowoutDevN    = 3                 // home.js:198, 213 config.is_dev
	kindnessMost   = 50                // random_kindness.js:299, 306 metabolics_add_*(50)
	kindnessWait   = 4 * time.Second   // ours: how long the giver's line waits for the target's game
	garlicMost     = 20                // garlic.js:131 Math.min(1 * msg.count, 20)
	garlicCountMax = 1000              // ours: the count shown in the line, clamped
	garlicFor      = 300 * time.Second // catalog_buffs.js buff_garlic_breath duration 300
	baconEvery     = time.Minute       // ours: one line a minute from each player

	verbTextSelf      = "You can't do that to yourself."                                                                        // main.js:3166
	verbTextNotThere  = "You can't do that to a player that isn't there!"                                                       // main.js:3177
	verbTextOffline   = "That player has gone offline."                                                                         // main.js:3182
	verbTextBlockedBy = "That player has blocked you."                                                                          // main.js:3189
	verbTextFar       = "That player is too far away. Try moving a little closer."                                              // main.js:3217
	verbTextGone      = "Hey! Where'd they go?"                                                                                 // musicblock_*.js:115
	verbTextBearRace  = "You're in a race! Save your emotional outbursts for later."                                            // emotional_bear.js:66
	verbTextPlankRace = "That would be unsportspersonlike of you."                                                              // plank.js:44
	verbTextSoakSelf  = "You can't soak yourself!"                                                                              // watering_can.js:303
	verbTextSlow      = "Slow down a little."                                                                                   // ours (hub.go's chat words)
	verbTextBad       = "That is not something you can do to another player."                                                   // ours
	charadesTextAlone = "You need other people around to play Charades. Trying to play with yourself is grossly inappropriate." // potion_charades.js:512
	charadesTextAgain = "You are already playing charades."                                                                     // potion_charades.js:514
	charadesTextWhere = "You need to be on a street to play Charades."                                                          // ours
	charadesTextWord  = "Please pick a different word."                                                                         // ours: the word filter (wordfilter.go)
)

var (
	verbRefRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
	verbBlockRe = regexp.MustCompile(`^(musicblock_[a-z0-9_]{1,40}|conch)$`) // a Musicblock or the Conch (conch.js verbs.play_for 130-288)
	charadesBad = regexp.MustCompile(`(?i)[^a-z0-9 -]`)
)

// verbRule is one verb: an emote of the player menu (race says why it is off in a race) or a pack verb.
type verbRule struct {
	race string
}

var verbRules = map[string]verbRule{
	"hug":       {race: verbTextBearRace},
	"high_five": {race: verbTextBearRace},
	"kiss":      {race: verbTextBearRace},
	"moon":      {race: verbTextBearRace},
	"splank":    {race: verbTextPlankRace},
	"soak":      {},
	"play_for":  {},
	"bestow":    {},
}

// The four buffs home.js:207 counts as under the influence (js/player-verbs-mp.js INFLUENCE_BUFFS).

func init() {
	modules = append(modules, newVerbs)
}

type charadesGame struct {
	street string
	word   string
	ends   time.Time
	stop   func() bool
}

type verbs struct {
	h      *Hub
	boot   string
	seq    uint64
	dev    bool
	rates  map[int64]*bucket
	games  map[int64]*charadesGame // drinker -> game
	high   map[int64]bool          // players under the influence (their game's word)
	blown  map[string]map[int64]bool
	uses   *useAsker               // Random Kindness's points through the site's ledger
	kind   map[string]*kindnessOut // bestows waiting for the target's verb_landed
	breath map[int64]time.Time     // when each player's Garlic Breath began (garlic_breath)
	bacon  map[int64]time.Time     // when each player's bacon was last told to a street (bacon_sniff)
}

// kindnessOut is one bestow the target's game has yet to answer.
type kindnessOut struct {
	from, to int64
	stop     func() bool
}

func newVerbs(h *Hub) Module {
	var b [4]byte
	rand.Read(b[:])
	return &verbs{h: h, boot: hex.EncodeToString(b[:]), dev: os.Getenv("GRODDLE_VERBS_DEV") == "1",
		rates: map[int64]*bucket{}, games: map[int64]*charadesGame{}, high: map[int64]bool{}, blown: map[string]map[int64]bool{},
		uses: newUseAsker(h, "verbs: Random Kindness"), kind: map[string]*kindnessOut{}, breath: map[int64]time.Time{}, bacon: map[int64]time.Time{}}
}

func (m *verbs) Register(r *Registry) {
	r.Handle("verb_do", m.do)
	r.Handle("verb_landed", m.landed)
	r.Handle("charades_start", m.charadesStart)
	r.Handle("verbs_influence", m.influence)
	r.Handle("garlic_breath", m.garlic)
	r.Handle("bacon_sniff", m.sniffBacon)
	r.OnChat(m.chat)
	r.OnJoin(m.joined)
	r.OnLeave(m.left)
	r.OnDisconnect(func(cl *Client) {
		delete(m.rates, cl.ID())
		delete(m.high, cl.ID())
	})
}

func verbWho(cl *Client) map[string]any { return map[string]any{"id": cl.ID(), "name": cl.Name()} }

func verbRaceStreet(street string) bool {
	return strings.HasPrefix(street, "RACE_") || strings.HasPrefix(street, "CROWNS_") || strings.HasPrefix(street, "MAYHEM_")
}

// —— Verbs on another player ——

func (m *verbs) do(cl *Client, frame json.RawMessage) {
	var msg struct {
		Verb   string `json:"verb"`
		To     int64  `json:"to"`
		Ref    string `json:"ref"`
		Block  string `json:"block"`
		Garlic bool   `json:"garlic"`
		K      *int   `json:"k"`
	}
	_ = json.Unmarshal(frame, &msg)
	ref := msg.Ref
	if !verbRefRe.MatchString(ref) {
		ref = ""
	}
	refuse := func(text string) {
		m.h.SendLocked(cl, map[string]any{"t": "verb_done", "verb": msg.Verb, "ref": ref, "status": "refused", "text": text})
	}
	rule, known := verbRules[msg.Verb]
	if !known || msg.To <= 0 || cl.Street() == "" {
		msg.Verb = ""
		refuse(verbTextBad)
		return
	}
	if msg.Verb == "play_for" && !verbBlockRe.MatchString(msg.Block) {
		refuse(verbTextBad)
		return
	}
	if msg.Verb != "play_for" {
		msg.Block = ""
	}
	if msg.Verb != "kiss" {
		msg.Garlic = false
	}
	rb := m.rates[cl.ID()]
	if rb == nil {
		rb = &bucket{}
		m.rates[cl.ID()] = rb
	}
	if !rb.take(m.h.Now(), verbBurst, verbEvery) {
		refuse(verbTextSlow)
		return
	}
	if msg.To == cl.ID() {
		if msg.Verb == "soak" {
			refuse(verbTextSoakSelf)
		} else {
			refuse(verbTextSelf)
		}
		return
	}
	if rule.race != "" && verbRaceStreet(cl.Street()) {
		refuse(rule.race)
		return
	}
	t := m.h.ClientLocked(msg.To)
	switch {
	case t == nil || !t.Online():
		if msg.Verb == "play_for" {
			refuse(verbTextGone)
		} else {
			refuse(verbTextOffline)
		}
		return
	case t.Street() != cl.Street():
		if msg.Verb == "play_for" {
			refuse(verbTextGone)
		} else {
			refuse(verbTextNotThere)
		}
		return
	}
	if ign, ok := m.h.ProvidedLocked("buddies.ignoring").(func(int64, int64) bool); ok {
		if ign(t.ID(), cl.ID()) {
			refuse(verbTextBlockedBy)
			return
		}
		if ign(cl.ID(), t.ID()) {
			refuse("You are blocking " + t.Name() + ".") // main.js:3569
			return
		}
	}
	if msg.Verb == "bestow" {
		// random_kindness.js: disable_proximity. The item's point is the ledger's to confirm and use first.
		street, to := cl.Street(), t.ID()
		m.uses.askCopy(cl, useKindness, 0, copyOf(msg.K), func(use map[string]any, code, message string) {
			if code != "" {
				refuse(message)
				return
			}
			t := m.h.ClientLocked(to)
			if !cl.Online() || t == nil || !t.Online() || t.Street() != street || cl.Street() != street {
				// They left while the site answered: the point goes back, nothing happened.
				m.uses.giveBack(use, cl.ID())
				if cl.Online() {
					refuse(verbTextNotThere)
				}
				return
			}
			id := m.land(cl, t, "bestow", ref, use, msg.Block, msg.Garlic)
			m.awaitKindness(id, cl.ID(), to)
		})
		return
	}
	ax, ay := cl.Pos()
	tx, ty := t.Pos()
	if math.Hypot(ax-tx, ay-ty) > verbRadius {
		refuse(verbTextFar)
		return
	}
	m.land(cl, t, msg.Verb, ref, nil, msg.Block, msg.Garlic)
}

// land is the server's word that an act happened: to the target, then to the doer. Its id.
func (m *verbs) land(cl, t *Client, verb, ref string, use map[string]any, block string, garlic bool) string {
	m.seq++
	id := "v-" + m.boot + "-" + strconv.FormatUint(m.seq, 36)
	got := map[string]any{"t": "verb_got", "verb": verb, "id": id, "from": verbWho(cl)}
	done := map[string]any{"t": "verb_done", "verb": verb, "ref": ref, "status": "ok", "id": id, "to": verbWho(t)}
	if block != "" {
		got["block"], done["block"] = block, block
	}
	if verb == "kiss" {
		got["garlic"], done["garlic"] = garlic, garlic
	}
	if use != nil {
		done["use"] = use
	}
	m.h.SendLocked(t, got)
	m.h.SendLocked(cl, done)
	// W195 (Glitch random_kindness.js:314): show the Random Act of Kindness rainbow to everyone on the street.
	if verb == "bestow" && cl.Street() != "" {
		m.h.BroadcastStreetLocked(cl.Street(), map[string]any{"t": "verb_fx", "verb": "bestow", "target": t.ID()}, t.ID())
	}
	log.Printf("verbs: %d %s %d on %s (%s)", cl.ID(), verb, t.ID(), cl.Street(), id)
	return id
}

// awaitKindness waits for the target's game to say what a bestow gave it.
func (m *verbs) awaitKindness(id string, from, to int64) {
	out := &kindnessOut{from: from, to: to}
	out.stop = m.h.After(kindnessWait, func() { m.tellKindness(id, "", 0) })
	m.kind[id] = out
}

// tellKindness gives the giver the line's ending (self_msgs, random_kindness.js 302, 309).
func (m *verbs) tellKindness(id, stat string, n int) {
	out := m.kind[id]
	if out == nil {
		return
	}
	delete(m.kind, id)
	if out.stop != nil {
		out.stop()
	}
	giver := m.h.ClientLocked(out.from)
	if giver == nil || !giver.Online() {
		return
	}
	who := map[string]any{"id": out.to}
	if t := m.h.ClientLocked(out.to); t != nil {
		who = verbWho(t)
	}
	msg := map[string]any{"t": "verb_landed", "verb": "bestow", "id": id, "to": who}
	if stat != "" {
		msg["stat"], msg["n"] = stat, n
	}
	m.h.SendLocked(giver, msg)
}

// landed is the target's game saying what a bestow gave it. Only the bestow's target may answer,
// once, and only what a bestow can give: it moves nothing but the words on the giver's screen.
func (m *verbs) landed(cl *Client, frame json.RawMessage) {
	var msg struct {
		ID   string `json:"id"`
		Stat string `json:"stat"`
		N    int    `json:"n"`
	}
	if json.Unmarshal(frame, &msg) != nil {
		return
	}
	out := m.kind[msg.ID]
	if out == nil || out.to != cl.ID() {
		return
	}
	if (msg.Stat != "mood" && msg.Stat != "energy") || msg.N < 1 || msg.N > kindnessMost {
		msg.Stat, msg.N = "", 0
	}
	m.tellKindness(msg.ID, msg.Stat, msg.N)
}

// —— Charades ——

// cleanCharadesWord is potion_charades.js:520: the first 32 characters, a-z 0-9 space and dash, trimmed, lower case.
func cleanCharadesWord(s string) string {
	r := []rune(s)
	if len(r) > charadesWordN {
		r = r[:charadesWordN]
	}
	return strings.ToLower(strings.TrimSpace(charadesBad.ReplaceAllString(string(r), "")))
}

func (m *verbs) charadesStart(cl *Client, frame json.RawMessage) {
	var msg struct {
		Word string `json:"word"`
	}
	_ = json.Unmarshal(frame, &msg)
	refuse := func(why, text string) {
		m.h.SendLocked(cl, map[string]any{"t": "charades_started", "status": "refused", "why": why, "text": text})
	}
	street := cl.Street()
	if street == "" {
		refuse("where", charadesTextWhere)
		return
	}
	if len(m.h.StreetLocked(street)) < 2 {
		refuse("alone", charadesTextAlone)
		return
	}
	if m.games[cl.ID()] != nil {
		refuse("again", charadesTextAgain)
		return
	}
	word := cleanCharadesWord(msg.Word)
	if word == "" {
		// potion_charades.js:536: no word, no game; the potion stays.
		refuse("empty", "")
		return
	}
	if hasBadWord(word) {
		// wordfilter.go (the remake's own addition): a bad secret word would be said to the street when nobody guesses it.
		refuse("word", charadesTextWord)
		return
	}
	// potion_charades.js 521-531: a word drinks the potion. The site's ledger takes it first (objects_uses.go,
	// one whole item), so the game starts only for a player who holds one; a refusal, or a start that no
	// longer stands when the ledger answers, keeps the potion (536: no game, the potion stays).
	m.uses.ask(cl, useCharades, 1, func(use map[string]any, code, message string) {
		if code != "" {
			if cl.Online() {
				refuse(code, message)
			}
			return
		}
		why, text := m.charadesBlock(cl, street)
		if why != "" {
			m.uses.giveBack(use, cl.ID())
			if cl.Online() {
				refuse(why, text)
			}
			return
		}
		m.playCharades(cl, street, word, use)
	})
}

// charadesBlock is why a Charades game can't start for cl on street now ("" when it can).
func (m *verbs) charadesBlock(cl *Client, street string) (string, string) {
	switch {
	case !cl.Online() || cl.Street() != street:
		return "where", charadesTextWhere
	case len(m.h.StreetLocked(street)) < 2:
		return "alone", charadesTextAlone
	case m.games[cl.ID()] != nil:
		return "again", charadesTextAgain
	}
	return "", ""
}

// playCharades starts a game with the potion drunk (use: the ledger's word, nil without one).
func (m *verbs) playCharades(cl *Client, street, word string, use map[string]any) {
	g := &charadesGame{street: street, word: word, ends: m.h.Now().Add(charadesFor)}
	id := cl.ID()
	g.stop = m.h.After(charadesFor, func() {
		if m.games[id] == g {
			m.endCharades(id, g, "timeout", nil)
		}
	})
	m.games[id] = g
	started := map[string]any{"t": "charades_started", "status": "ok", "word": word, "ends": g.ends.UnixMilli()}
	if use != nil {
		started["use"] = use
	}
	m.h.SendLocked(cl, started)
	m.h.BroadcastStreetLocked(street, m.charadesOn(cl, g), id)
	log.Printf("verbs: %d plays charades on %s", id, street)
}

func (m *verbs) charadesOn(cl *Client, g *charadesGame) map[string]any {
	// potion_charades.js:528
	return map[string]any{"t": "charades_on", "from": verbWho(cl), "ends": g.ends.UnixMilli(), "text": cl.Name() + " is playing Charades. Guess their secret word to win a prize!"}
}

// endCharades ends one game: why guessed (winner set), ruined, timeout or left.
func (m *verbs) endCharades(id int64, g *charadesGame, why string, winner *Client) {
	delete(m.games, id)
	if g.stop != nil {
		g.stop()
	}
	cl := m.h.ClientLocked(id)
	name := "Somebody"
	from := map[string]any{"id": id, "name": name}
	if cl != nil {
		name = cl.Name()
		from = verbWho(cl)
	}
	end := map[string]any{"t": "charades_end", "why": why, "word": g.word}
	over := map[string]any{"t": "charades_over", "from": from, "why": why, "winner": nil}
	// prizes.go: the guesser and the drinker's daily count of paid wins; past it the guess wins no prize.
	paid := winner != nil && m.h.prizeLocked("charades", winner.ID(), []int64{id})
	won := ""
	switch why {
	case "guessed":
		end["winner"] = verbWho(winner)
		over["winner"] = verbWho(winner)
		won = winner.Name() + " guessed correctly!"
		if paid {
			won += " +50 iMG, +250 currants" // main.js:1780
		}
		over["text"] = won
	case "ruined":
		over["text"] = name + " ruined their own game of charades by saying the answer." // main.js:1771
	default:
		// catalog_buffs.js:416 on_remove, when nobody guessed (also after leaving, location.js:889-892).
		over["text"] = name + "'s game of charades is over. Nobody guessed '" + g.word + "'."
	}
	if cl != nil && cl.Online() {
		m.h.SendLocked(cl, end)
	}
	for _, o := range m.h.StreetLocked(g.street) {
		if o.ID() != id && (winner == nil || o.ID() != winner.ID()) {
			m.h.SendLocked(o, over)
		}
	}
	if winner != nil {
		if paid {
			m.h.OweLocked(winner.ID(), "charades_won", charadesOid(id, winner.ID(), g), map[string]any{"from": from, "xp": charadesXP, "currants": charadesPrize, "text": won})
			creditLocked(m.h, winner.ID(), "charades", tradeGoods{Currants: charadesPrize})
		} else {
			m.h.OweLocked(winner.ID(), "charades_won", charadesOid(id, winner.ID(), g), map[string]any{"from": from, "xp": 0, "currants": 0, "prize": false, "text": won})
		}
	}
	log.Printf("verbs: %d charades %s on %s", id, why, g.street)
}

// charadesOid names one game's win for owe.go (the winner's prize is owed until their page saves it, R3).
func charadesOid(drinker, winner int64, g *charadesGame) string {
	return strconv.FormatInt(drinker, 10) + "-" + strconv.FormatInt(winner, 10) + "-" + strconv.FormatInt(g.ends.UnixMilli(), 10)
}

// chat is main.js:1766-1793, after the line is said: every game on the street whose word the line contains.
func (m *verbs) chat(cl *Client, text string) {
	street := cl.Street()
	if street == "" || len(m.games) == 0 {
		return
	}
	lower := strings.ToLower(text)
	for _, o := range m.h.StreetLocked(street) {
		g := m.games[o.ID()]
		if g == nil || g.street != street || !strings.Contains(lower, g.word) {
			continue
		}
		if o.ID() == cl.ID() {
			m.endCharades(o.ID(), g, "ruined", nil)
		} else {
			m.endCharades(o.ID(), g, "guessed", cl)
		}
	}
}

// —— Joining and leaving ——

func (m *verbs) joined(cl *Client) {
	street := cl.Street()
	for id, g := range m.games {
		if g.street == street && id != cl.ID() {
			if o := m.h.ClientLocked(id); o != nil {
				m.h.SendLocked(cl, m.charadesOn(o, g))
			}
		}
	}
	// home.js:55-67: someone came in while the owner is there (!is_public: house interior only, #1307).
	if owner, inside := homeOwner(street); owner > 0 && inside {
		if o := m.h.ClientLocked(owner); o != nil && o.Street() == street {
			m.blowout(street)
		}
	}
}

func (m *verbs) left(cl *Client, street string) {
	if g := m.games[cl.ID()]; g != nil && g.street == street {
		m.endCharades(cl.ID(), g, "left", nil)
	}
	if b := m.blown[street]; b != nil {
		delete(b, cl.ID())
		if len(b) == 0 {
			delete(m.blown, street)
		}
	}
}

// —— Epic Blowout ——

func (m *verbs) influence(cl *Client, frame json.RawMessage) {
	var msg struct {
		On bool `json:"on"`
	}
	_ = json.Unmarshal(frame, &msg)
	was := m.high[cl.ID()]
	if msg.On {
		m.high[cl.ID()] = true
	} else {
		delete(m.high, cl.ID())
	}
	// inc_buffs.js:199-201: a buff applied in a home that is not public (house interior only, #1307).
	if msg.On && !was {
		if owner, inside := homeOwner(cl.Street()); owner > 0 && inside {
			m.blowout(cl.Street())
		}
	}
}

// blowout is home.js checkEpicBlowout (197-218) in a house interior (!is_public, #1307).
func (m *verbs) blowout(street string) {
	owner, inside := homeOwner(street)
	if owner <= 0 || !inside {
		return
	}
	need, high := blowoutPlayers, blowoutHigh
	if m.dev {
		need, high = blowoutDevN, blowoutDevN
	}
	here := m.h.StreetLocked(street)
	if len(here) < need {
		return
	}
	n := 0
	for _, o := range here {
		if o.ID() != owner && m.high[o.ID()] {
			n++
		}
	}
	if n < high {
		return
	}
	b := m.blown[street]
	if b == nil {
		b = map[int64]bool{}
		m.blown[street] = b
	}
	for _, o := range here {
		if !b[o.ID()] {
			b[o.ID()] = true
			m.h.SendLocked(o, map[string]any{"t": "party_blowout", "owner": owner})
		}
	}
	log.Printf("verbs: epic blowout at %s (%d players, %d influenced)", street, len(here), n)
}

// —— Garlic Breath (G429) ——

// garlic is garlic.js verbs.eat 128-150: the eater's game says a Garlic went
// down with no breath buff on; every other player on the street loses
// min(count, 20) mood in their own game and hears "Something smells funky."
func (m *verbs) garlic(cl *Client, frame json.RawMessage) {
	var msg struct {
		Count int `json:"count"`
	}
	_ = json.Unmarshal(frame, &msg)
	now := m.h.Now()
	for id, at := range m.breath {
		if now.Sub(at) >= garlicFor {
			delete(m.breath, id)
		}
	}
	if _, on := m.breath[cl.ID()]; on {
		return // garlic.js:126-127: the breath is on; it does not affect them
	}
	m.breath[cl.ID()] = now
	street := cl.Street()
	if street == "" {
		return
	}
	n := msg.Count
	if n < 1 {
		n = 1
	}
	if n > garlicCountMax {
		n = garlicCountMax
	}
	mood := n
	if mood > garlicMost {
		mood = garlicMost
	}
	m.h.BroadcastStreetLocked(street, map[string]any{"t": "garlic_smell", "from": verbWho(cl), "count": n, "mood": mood}, cl.ID())
	log.Printf("verbs: %d has garlic breath on %s", cl.ID(), street)
}

// sniffBacon is bacon.js verbs.sniff 108-121: the others on the street hear who sniffed a Rasher of
// Bacon. Told once a minute a player, and never between two players when one blocks the other.
func (m *verbs) sniffBacon(cl *Client, _ json.RawMessage) {
	street := cl.Street()
	if street == "" {
		return
	}
	now := m.h.Now()
	for id, at := range m.bacon {
		if now.Sub(at) >= baconEvery {
			delete(m.bacon, id)
		}
	}
	if _, told := m.bacon[cl.ID()]; told {
		return
	}
	out := map[string]any{"t": "bacon_smell", "from": verbWho(cl)}
	for _, o := range m.h.StreetLocked(street) {
		if o.ID() == cl.ID() || blockedBetween(m.h, cl.ID(), o.ID()) {
			continue
		}
		m.bacon[cl.ID()] = now
		m.h.SendLocked(o, out)
	}
}
