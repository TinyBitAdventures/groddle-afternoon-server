package main

// The swear filter switch (I922, Austin 2026-12-30: "build it for your own screen only, starting off"). The word
// filter (wordfilter.go) covers every bad word for everybody. A player whose account says so is sent ordinary
// swearing as it was typed; every other client gets the covered words, as before, and is never sent any others.
//
// Slurs, hate and anything about minors stay covered whatever the switch says. So the rule is a list of what may
// show, never of what may not: looseWords uncovers a word only when it is one of plainSwears, and only in a line
// with nothing else in it to worry about (lineIsPlain): no other word of the filter's, no word about minors or
// about a group of people, no letters from outside ASCII (a look-alike letter can hide a word from the filter), no
// word spelled out with spaces. When it is unsure the words stay covered. The names inside a link stay covered too,
// as names, signs, notes and a Butler's words do: none of those come through here.
//
// Where it applies: Local chat, the channels, groups and buddy chats, threads, party chat and IMs, on a game's socket.
// The website's /chat/ stays covered. The uncovered words live only in this process: a field no JSON has (chanLine
// and imLine loose), so the state files, the site's chat history, the chat log, reports and the moderation tools are
// what they always were, and after a restart the lines from before it are covered. (No IM is ever logged: an IM's
// typed words are held only while one of its two players has the switch on.)
//
// The setting is the account's (groddle-afternoon-site src/ChatSwears.php): every ticket carries it (Claims.Swears),
// and a change is told at once.
//
//	POST chat_swears  {"player":7,"on":true}   signed (admin.go)    200 {"status":"ok"} | {"status":"offline"}
//	hello … "swears":true|false                this server has the switch; what the account says
//	{"t":"chat_swears","on":true}              to the player's game when it changes; the chats it has open and
//	                                           its IMs come again after it, as that player now sees them

import (
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

func init() { serviceHandlers["chat_swears"] = chatSwearsService }

// plainSwears are the only words that can show: ordinary swearing, each with wordFilter's suffixes. Words about sex,
// about women, about a body and every slur are left out on purpose, and so is any word made of two that is not here.
var plainSwears = swearSet([]string{
	"arse", "arsehole", "ass", "asshat", "asshole", "asswipe", "bastard", "bitch", "bollock", "bollocks",
	"bullshit", "batshit", "apeshit", "chickenshit", "dickhead", "dipshit", "douchebag", "dumbass",
	"fuk", "fuq", "horseshit", "jackass", "phuck", "phuk", "piss", "shit", "shite", "shitface", "shithead",
	"shithole", "shitstorm", "smartass", "wank", "wanker", "bellend",
	"fuck", "motherfuck", "clusterfuck", "fuckup", "fuckwit", "fuckface", "fuckhead", "fuckton", "unfuck",
}, true)

// careWords keep every word of their line covered: minors, groups of people, and hate the filter has no word for.
var careWords = swearSet([]string{
	// minors
	"kid", "kids", "kiddo", "kiddos", "kiddie", "kiddies", "kiddy", "child", "children", "childs", "childhood", "minor", "minors",
	"teen", "teens", "teeny", "teenage", "teenaged", "teenager", "teenagers", "preteen", "preteens", "tween", "tweens", "toddler", "toddlers",
	"baby", "babies", "babys", "infant", "infants", "newborn", "newborns", "boy", "boys", "girl", "girls", "gurl", "gurls", "lad", "lads", "lass", "lassie",
	"son", "sons", "daughter", "daughters", "nephew", "nephews", "niece", "nieces", "grandson", "granddaughter", "grandkid", "grandkids", "grandchild", "grandchildren",
	"brother", "brothers", "sister", "sisters", "sibling", "siblings",
	"young", "younger", "youngest", "youngster", "youngsters", "youth", "youths", "juvenile", "juveniles", "little", "lil", "underage", "underaged", "jailbait",
	"age", "aged", "ages", "school", "schools", "schoolboy", "schoolboys", "schoolgirl", "schoolgirls", "schooler", "schoolers", "schoolkid", "schoolkids", "highschool", "preschool", "preschooler",
	"kindergarten", "kindergartner", "kindergartener", "nursery", "daycare", "grade", "grader", "graders", "student", "students", "pupil", "pupils", "classmate", "classmates",
	"loli", "lolis", "lolita", "lolitas", "lolicon", "shota", "shotas", "shotacon", "pedo", "pedos", "paedo", "paedos", "pedophile", "pedophiles", "paedophile", "paedophiles", "pedophilia", "nonce", "nonces",
	"molest", "molester", "molesters", "molested", "molesting", "rape", "rapes", "raped", "raping", "rapist", "rapists", "groom", "groomer", "groomers", "groomed", "grooming", "incest", "cp", "csam",
	// where people come from, and what they look like
	"black", "blacks", "white", "whites", "brown", "browns", "yellow", "yellows", "colored", "coloured", "racial", "racist", "racists", "ethnic", "skinned", "mixed",
	"african", "africans", "asian", "asians", "arab", "arabs", "arabic", "latino", "latinos", "latina", "latinas", "latinx", "hispanic", "hispanics", "native", "natives", "indigenous", "aboriginal", "aborigine", "indian", "indians",
	"american", "americans", "mexican", "mexicans", "canadian", "canadians", "chinese", "china", "chinaman", "japanese", "japan", "korean", "koreans", "korea", "vietnamese", "filipino", "filipinos", "filipina", "thai", "thais",
	"pakistani", "pakistanis", "pakistan", "bangladeshi", "afghan", "afghans", "iranian", "iranians", "iraqi", "iraqis", "syrian", "syrians", "turk", "turks", "turkish", "kurd", "kurds", "kurdish", "israeli", "israelis", "israel",
	"palestinian", "palestinians", "palestine", "somali", "somalis", "nigerian", "nigerians", "ethiopian", "jamaican", "jamaicans", "haitian", "haitians", "cuban", "cubans", "brazilian", "brazilians", "puerto", "rican", "ricans",
	"russian", "russians", "russia", "ukrainian", "ukrainians", "polish", "pole", "poles", "romanian", "romanians", "german", "germans", "french", "italian", "italians", "irish", "scottish", "scots", "welsh", "english", "british", "brit", "brits",
	"spanish", "spaniard", "greek", "greeks", "dutch", "swedish", "european", "europeans", "australian", "australians", "gypsy", "gypsies", "gypsys", "gypo", "roma", "romani",
	"immigrant", "immigrants", "migrant", "migrants", "refugee", "refugees", "foreigner", "foreigners", "alien", "aliens", "illegal", "illegals", "deport", "deported", "slave", "slaves", "slavery",
	// what people believe
	"jew", "jews", "jewish", "judaism", "zionist", "zionists", "muslim", "muslims", "moslem", "moslems", "islam", "islamic", "christian", "christians", "catholic", "catholics", "protestant", "protestants", "mormon", "mormons", "hindu", "hindus", "sikh", "sikhs", "buddhist", "buddhists", "atheist", "atheists", "religion", "religious",
	// who people are and whom they love
	"woman", "women", "womens", "womans", "female", "females", "lady", "ladies", "chick", "chicks", "gay", "gays", "lesbian", "lesbians", "lesbo", "lesbos", "homo", "homos", "homosexual", "homosexuals", "bisexual", "bisexuals", "trans", "transgender", "transgenders", "transsexual", "transsexuals", "tranny", "shemale", "shemales", "ladyboy",
	"queer", "queers", "lgbt", "lgbtq", "nonbinary", "enby", "gender", "genders", "sexuality", "sissy", "sissies", "pansy", "poof", "poofs", "poofter", "poofters", "lezzer", "lezzers", "batty",
	// how people are
	"disabled", "disability", "disabilities", "handicap", "handicapped", "cripple", "cripples", "crippled", "autist", "autists", "autistic", "autism", "retardation", "tard", "tards", "libtard", "libtards", "spaz", "spazz", "spastic", "spastics", "spacker", "mongoloid", "mongol", "mong", "mongs", "midget", "midgets", "dwarf", "dwarfs", "deaf", "blind", "downs", "syndrome", "mental", "mentally", "schizo", "cancer", "fat", "fatty", "fatties", "obese",
	// hate, and wishing somebody harm
	"nazi", "nazis", "hitler", "heil", "fascist", "fascists", "kkk", "klan", "klansman", "holocaust", "genocide", "aryan", "supremacy", "supremacist", "lynch", "lynched", "lynching", "gassed", "kys", "kill", "die", "suicide", "suicidal",
	"chink", "chinks", "chinky", "coon", "coons", "jap", "japs", "nip", "nips", "negro", "negros", "negroes", "nig", "nigs", "nigg", "negress", "honky", "honkey", "gringo", "gringos", "redskin", "redskins", "squaw", "squaws", "injun", "injuns", "abo", "abos", "wog", "wogs", "golliwog", "sambo", "darkie", "darkies", "darky", "jigaboo", "monkey", "monkeys", "ape", "apes", "gorilla", "gorillas", "savage", "savages",
	"raghead", "ragheads", "terrorist", "terrorists", "hymie", "heeb", "heebs", "yid", "yids", "goy", "goyim", "polack", "polacks", "wop", "wops", "dago", "dagos", "kraut", "krauts", "mick", "micks", "pikey", "pikeys", "chav", "chavs", "hillbilly", "redneck", "rednecks", "ghetto", "thug", "thugs",
}, false)

// careAge is an age: "14 yo", "12yr", "9 years", "ten years old", "m13", "13f".
var careAge = regexp.MustCompile(`(?i)\b\d{1,2}[\s-]*(?:y/?o|yrs?|years?|m|f)\b|\b[mf]\s*\d{1,2}\b|\b(?:years?|yrs?|months?)[\s-]*old\b`)

// careEmoji are a baby, a child, a boy, a girl, a bottle and the children's crossing.
const careEmoji = "👶🧒👦👧🍼🚸👪"

// linkWrap is what a link in a line stands between (the game's js/chat-game-links.js).
const linkWrap = "!##TS##!"

type wordRunSet map[string][][]int

func swearSet(words []string, suffixes bool) wordRunSet {
	out := wordRunSet{}
	add := func(w string) {
		rr := wordRunsOf(wordForms(w)[0])
		out[rr.letters] = append(out[rr.letters], rr.counts)
	}
	for _, w := range words {
		if !suffixes {
			add(w)
			continue
		}
		for _, x := range wordFilterSuffixes {
			add(w + x)
		}
	}
	return out
}

func (s wordRunSet) has(form string) bool {
	rr := wordRunsOf(form)
	for _, need := range s[rr.letters] {
		if atLeast(rr.counts, need, 0) {
			return true
		}
	}
	return false
}

// bare is a stretch of a line as one word: the marks between spelled-out letters left out.
func bare(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if isWordChar(s[i]) {
			b = append(b, s[i])
		}
	}
	return lowerASCII(strings.Trim(string(b), "!"))
}

// isPlainSwear: every way to read the word that the filter knows is ordinary swearing.
func isPlainSwear(word string) bool {
	plain := false
	for _, f := range wordForms(word) {
		if plainSwears.has(f) {
			plain = true
		} else if wordFilter.badForm(f) {
			return false
		}
	}
	return plain
}

// lineIsPlain is whether a line has nothing in it but ordinary words and ordinary swearing.
func lineIsPlain(s string, spans [][2]int) bool {
	for _, sp := range spans {
		if !isPlainSwear(bare(s[sp[0]:sp[1]])) {
			return false
		}
	}
	for _, r := range s {
		// A letter from outside ASCII can pass for one inside it, and a mark or an unseen character can split a
		// word. An emoji's own joiner and its look are neither.
		if r > unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.In(r, unicode.Nl, unicode.No) || (unicode.In(r, unicode.M, unicode.Cf, unicode.Co) && r != 0xFE0F && r != 0x200D && r != 0x20E3)) {
			return false
		}
		// Letters in circles and squares, and the flags' letters.
		if (r >= 0x24B6 && r <= 0x24E9) || (r >= 0x1F130 && r <= 0x1F1FF) || strings.ContainsRune(careEmoji, r) {
			return false
		}
	}
	if careAge.MatchString(s) {
		return false
	}
	// Each word, each group of words a mark joins (as wordfilter.go joins them, however long), and single letters
	// in a row, spelled out with spaces.
	words := strings.FieldsFunc(s, func(r rune) bool { return r > unicode.MaxASCII || !isWordChar(byte(r)) })
	groups := strings.FieldsFunc(s, func(r rune) bool {
		return r > unicode.MaxASCII || (!isWordChar(byte(r)) && !strings.ContainsRune(wordFilterJoiners, r))
	})
	single := 0
	for _, g := range groups {
		if len(g) == 1 && isWordLetter(g[0]) {
			if single++; single >= 3 {
				return false
			}
		} else {
			single = 0
		}
	}
	for _, w := range append(words, groups...) {
		b := bare(w)
		if b == "" {
			continue
		}
		for _, f := range wordForms(b) {
			if careWords.has(f) {
				return false
			}
		}
	}
	return true
}

// looseWords is a line as a player with the switch on reads it, or "" when that is what everybody reads.
func looseWords(s string) string {
	spans := badSpans(s)
	if len(spans) == 0 || !lineIsPlain(s, spans) {
		return ""
	}
	var b strings.Builder
	at, shown := 0, false
	for _, sp := range spans {
		if strings.Count(s[:sp[0]], linkWrap)%2 == 0 {
			shown = true
			continue
		}
		b.WriteString(s[at:sp[0]]) // a name in a link
		b.WriteString(grawlix(sp[1] - sp[0]))
		at = sp[1]
	}
	if !shown {
		return ""
	}
	b.WriteString(s[at:])
	return b.String()
}

// looseIM is looseWords for an IM between two players. No IM is ever logged, so its typed words are held only while
// one of the two has asked to read such words.
func (h *Hub) looseIM(s string, a, b int64) string {
	if !h.swears[a] && !h.swears[b] {
		return ""
	}
	return looseWords(s)
}

// swearsLocked is whether cl may be sent uncovered words: a game's socket whose account has the switch on.
func (h *Hub) swearsLocked(cl *Client) bool { return cl != nil && !cl.web && h.swears[cl.id] }

// setSwearsLocked takes the setting from a ticket; the site's own later word stands (as setOffLocked).
func (h *Hub) setSwearsLocked(id int64, on bool, iat int64) bool {
	if iat > 0 && h.swearsAt[id] > iat {
		return h.swears[id]
	}
	if on {
		h.swears[id] = true
	} else {
		delete(h.swears, id)
	}
	if iat > 0 {
		h.swearsAt[id] = iat
	}
	return on
}

// forgetSwearsLocked drops the setting once no game of theirs is left; the next ticket carries it.
func (h *Hub) forgetSwearsLocked(id int64) {
	if h.clients[id] == nil && h.now().Unix()-h.swearsAt[id] > 120 {
		delete(h.swears, id)
		delete(h.swearsAt, id)
	}
}

// wordsFor is a said line's frame for cl: msg itself, or a copy with the uncovered words for a player with the
// switch on. The words are msg's text, or its line's (an IM, a thread's reply).
func (h *Hub) wordsFor(cl *Client, msg map[string]any, loose string) map[string]any {
	if loose == "" || !h.swearsLocked(cl) {
		return msg
	}
	out := make(map[string]any, len(msg))
	for k, v := range msg {
		out[k] = v
	}
	if line, ok := msg["line"].(map[string]any); ok {
		l := make(map[string]any, len(line))
		for k, v := range line {
			l[k] = v
		}
		l["text"] = loose
		out["line"] = l
	} else {
		out["text"] = loose
	}
	return out
}

// sayStreetLocked is broadcastLocked for a said line: everyone on cl's street but cl, each in their own words.
func (h *Hub) sayStreetLocked(cl *Client, msg map[string]any, loose string) {
	if loose == "" {
		h.broadcastLocked(cl, msg)
		return
	}
	covered, _ := json.Marshal(msg)
	var open []byte
	h.beginBroadcastLocked()
	for id, o := range h.streets[cl.street] {
		switch {
		case id == cl.id:
		case h.swearsLocked(o):
			if open == nil {
				open, _ = json.Marshal(h.wordsFor(o, msg, loose))
			}
			h.pushLocked(o, open)
		default:
			h.pushLocked(o, covered)
		}
	}
	h.endBroadcastLocked()
}

// chatSwearsService is the site's word that a player switched it.
func chatSwearsService(h *Hub, body []byte) (int, any) {
	var c struct {
		Player int64 `json:"player"`
		On     *bool `json:"on"`
	}
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 || c.On == nil {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	was := h.swears[c.Player]
	h.setSwearsLocked(c.Player, *c.On, h.now().Unix())
	cl := h.clients[c.Player]
	if cl == nil {
		return http.StatusOK, map[string]string{"status": "offline"} // the next ticket carries it too
	}
	if was == *c.On {
		return http.StatusOK, map[string]string{"status": "ok"}
	}
	h.queueLocked(cl, map[string]any{"t": "chat_swears", "on": *c.On})
	// What they have open comes again, in the words they now see.
	if ch, _ := h.provided["channels.self"].(*channels); ch != nil {
		open := make([]string, 0, len(ch.open[c.Player]))
		for name := range ch.open[c.Player] {
			open = append(open, name)
		}
		sort.Strings(open)
		for _, name := range open {
			ch.send(c.Player, map[string]any{"t": "channel_joined", "channel": name, "history": ch.history(ch.open[c.Player][name], c.Player)})
		}
	}
	if im, _ := h.provided["ims.self"].(*ims); im != nil && im.sent[c.Player] == cl {
		im.state(cl)
	}
	return http.StatusOK, map[string]string{"status": "ok"}
}
