package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOnlyOrdinarySwearingMayShow(t *testing.T) {
	for in, want := range map[string]string{
		"well shit, that was close":     "well shit, that was close",
		"FUUUCK yes":                    "FUUUCK yes",
		"f.u.c.k that tower":            "f.u.c.k that tower",
		"you jammy bastard \U0001F602!": "you jammy bastard \U0001F602!",
		"what a clusterfuck":            "what a clusterfuck",
		"bullsh1t":                      "bullsh1t",
		// nothing to uncover
		"good morning": "", "Scunthorpe": "", "": "",
		// a slur, alone, dressed up or beside a swear
		"faggot": "", "n1gger": "", "r.e.t.a.r.d.": "", "shit you faggot": "", "fuckfaggot": "", "fucktard": "", "fucking kike": "", "tr4nny shit": "",
		// words about sex and about women
		"slut": "", "whore": "", "cunt": "", "cocksucker": "", "cumshot": "", "tits": "", "shit, nice tits": "",
		// minors, however they are written
		"fuck kids": "", "fuck the k1ds": "", "fuck the k.i.d.s": "", "fuuuck kiiids": "", "kidfucker": "", "fuck a 14 yo": "", "fuck, 14yo": "", "shit, 9 year old": "", "she is ten years old ffs shit": "", "fuck schoolgirls": "", "fuck, m13 here": "", "fuck \U0001F467": "", "you little shit": "",
		// groups of people, and hate
		"fucking jews": "", "fuck the Mexicans": "", "gay shit": "", "shit women say": "", "fucking autistic": "", "fuck off nazi": "", "kys bitch": "", "fuck the bl4cks": "",
		// a word hidden from the filter
		"fucking ni\u0261\u0261ers": "", "fucking n\u00efggers": "", "fuck k\u200bids": "", "fucking \U0001F17Fakis": "", "fucking n i g g e r s": "", "fuck \uff4b\uff49\uff44\uff53": "",
		// the name in a link stays covered, the words round it do not
		"!##TS##!route|GIF12PMQ5121D68|Route: shit run!##TS##!":            "",
		"this shit: !##TS##!route|GIF12PMQ5121D68|Route: shit run!##TS##!": "this shit: !##TS##!route|GIF12PMQ5121D68|Route: #!@$ run!##TS##!",
	} {
		if got := looseWords(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// Every word of the filter's that is not on the short list stays covered, with every ending it has.
func TestEveryOtherWordOfTheFilterStaysCovered(t *testing.T) {
	list := wordFilterList(wordFilterJSON)
	plain := map[string]bool{}
	for _, w := range []string{"arse", "arsehole", "ass", "asshat", "asshole", "asswipe", "bastard", "bitch", "bollock", "bollocks", "bullshit", "batshit", "apeshit", "chickenshit", "dickhead", "dipshit", "douchebag", "dumbass",
		"fuk", "fuq", "horseshit", "jackass", "phuck", "phuk", "piss", "shit", "shite", "shitface", "shithead", "shithole", "shitstorm", "smartass", "wank", "wanker", "bellend", "fuck"} {
		plain[w] = true
	}
	n := 0
	for _, w := range list.Stems {
		if plain[w] {
			continue
		}
		for _, x := range list.Suffixes {
			n++
			for _, line := range []string{w + x, "shit " + w + x, strings.ToUpper(w+x) + "!"} {
				if got := looseWords(line); got != "" {
					t.Errorf("%q shows as %q", line, got)
				}
			}
		}
	}
	for _, w := range append(append([]string{}, list.Exact...), "cunt", "cunts") {
		n++
		if got := looseWords("shit " + w); got != "" {
			t.Errorf("%q shows as %q", w, got)
		}
	}
	if n < 250 {
		t.Fatalf("only %d words looked at", n)
	}
}

// heard is a client's waiting frames as they went out, and as one text to look for words in.
func heard(cl *Client) ([]map[string]any, string) {
	msgs := drain(cl)
	b, _ := json.Marshal(msgs)
	return msgs, string(b)
}

func (r *delRig) swears(t *testing.T, id int64, on bool) {
	t.Helper()
	b, _ := json.Marshal(map[string]any{"player": id, "on": on})
	if code, out := chatSwearsService(r.hub, b); code != 200 {
		t.Fatalf("chat_swears: %d %v", code, out)
	}
}

func TestSwearsGoOnlyToThoseWhoAsked(t *testing.T) {
	r := newDelRig(t)
	const word = "shit"
	bud := lists{bud: []int64{7, 8, 9}}
	ada, bo, cy := r.game(7, "Ada", bud), r.game(8, "Bo", bud), r.game(9, "Cy", bud)
	boWeb := r.web(8, "Bo", bud)
	all := []*Client{ada, bo, cy}
	for _, cl := range all {
		r.do(cl, map[string]any{"t": "join", "street": "GIF12PMQ5121D68"})
		r.do(cl, map[string]any{"t": "im_sync"})
	}
	r.do(ada, map[string]any{"t": "party_invite", "id": 8})
	r.do(bo, map[string]any{"t": "party_accept", "from": 7})
	for _, cl := range all {
		drain(cl)
	}
	drain(boWeb)

	// Everybody starts covered.
	r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": "oh " + word})
	for _, cl := range append(all, boWeb) {
		if _, s := heard(cl); strings.Contains(s, word) || !strings.Contains(s, "oh #!@$") {
			t.Fatalf("%s before anybody asked: %s", cl.name, s)
		}
	}

	// Bo asks: told so, and the channel comes again uncovered. Nobody else hears a thing, nor does Bo's /chat/ page.
	r.swears(t, 8, true)
	msgs, s := heard(bo)
	if m := one(t, msgs, "chat_swears"); m["on"] != true || !strings.Contains(s, "oh "+word) {
		t.Fatalf("Bo asked: %s", s)
	}
	r.do(ada, map[string]any{"t": "channel_join", "channel": "global"})
	if _, s := heard(ada); strings.Contains(s, word) || !strings.Contains(s, "oh #!@$") {
		t.Fatalf("Ada's history: %s", s)
	}
	quiet := func(what string) {
		t.Helper()
		for _, cl := range []*Client{ada, cy, boWeb} {
			if _, s := heard(cl); strings.Contains(strings.ToLower(s), word) {
				t.Fatalf("%s: %s was sent %s", what, cl.name, s)
			}
		}
	}
	says := func(what string, frame map[string]any, kind string) map[string]any {
		t.Helper()
		r.now = r.now.Add(5 * time.Second)
		r.do(ada, frame)
		msgs, s := heard(bo)
		if !strings.Contains(s, "holy "+word) {
			t.Fatalf("%s: Bo was sent %s", what, s)
		}
		quiet(what)
		return one(t, msgs, kind)
	}
	quiet("asking")
	says("Local", map[string]any{"t": "chat", "text": "holy " + word}, "said")
	said := says("a channel", map[string]any{"t": "channel_say", "channel": "global", "text": "holy " + word}, "channel_said")
	lid := int64(said["lid"].(float64))
	says("a thread", map[string]any{"t": "thread_say", "channel": "global", "parent": lid, "text": "holy " + word}, "thread_said")
	says("an IM", map[string]any{"t": "im_send", "to": 8, "text": "holy " + word}, "im")
	says("a party", map[string]any{"t": "party_chat", "text": "holy " + word}, "party_said")

	// Bo's own words: Bo reads them, Ada does not.
	r.now = r.now.Add(5 * time.Second)
	r.do(bo, map[string]any{"t": "chat", "text": word + " indeed"})
	if _, s := heard(bo); !strings.Contains(s, word+" indeed") {
		t.Fatalf("Bo's own line: %s", s)
	}
	quiet("Bo's line")

	// A slur stays covered for Bo too.
	r.now = r.now.Add(5 * time.Second)
	r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": word + " you faggot"})
	if _, s := heard(bo); strings.Contains(s, "faggot") || strings.Contains(s, word) {
		t.Fatalf("a slur: %s", s)
	}
	quiet("a slur")

	// An edit, on the site's word, and one written on the website.
	r.now = r.now.Add(5 * time.Second)
	if code, out := r.edit(map[string]any{"lid": lid, "rooms": "global", "by": 7, "by_name": "Ada", "text": "utter " + word}); code != 200 || out["text"] != "utter #!@$" {
		t.Fatalf("edit: %d %v", code, out)
	}
	if _, s := heard(bo); !strings.Contains(s, "utter "+word) || strings.Contains(s, "holy "+word) {
		t.Fatalf("an edit: %s", s) // the words before it stay covered
	}
	quiet("an edit")
	r.now = r.now.Add(5 * time.Second)
	if _, out := slowSay(r, map[string]any{"player": 7, "name": "Ada", "channel": "global", "rooms": "global", "text": "web " + word}); out["line"].(map[string]any)["text"] != "web #!@$" {
		t.Fatalf("the website's answer: %v", out)
	}
	if _, s := heard(bo); !strings.Contains(s, "web "+word) {
		t.Fatalf("a line from the website: %s", s)
	}
	quiet("a line from the website")

	// The histories: a thread, the channel and the IMs, each as its reader sees them.
	for _, f := range []map[string]any{{"t": "thread_get", "channel": "global", "parent": lid}, {"t": "channel_join", "channel": "global"}, {"t": "im_sync"}} {
		r.now = r.now.Add(5 * time.Second)
		r.do(bo, f)
		if _, s := heard(bo); !strings.Contains(s, word) {
			t.Fatalf("Bo's %v: %s", f["t"], s)
		}
		r.do(ada, f)
		quiet(f["t"].(string))
	}

	// What is kept: the site's history, this server's files and the log's marks are what they were.
	b, _ := json.Marshal(r.hub.provided["channels.self"].(*channels).rooms["global"].history)
	h, _ := r.hub.provided["channels.self"].(*channels).historyBytes()
	im := r.hub.provided["ims.self"].(*ims)
	var convs []*imConv
	for _, c := range im.convs {
		convs = append(convs, c)
	}
	ib, _ := json.Marshal(convs)
	r.cs.mu.Lock()
	sb, _ := json.Marshal(r.cs.queue)
	r.cs.mu.Unlock()
	for what, kept := range map[string]string{"history": string(b), "file": string(h), "IMs": string(ib), "store": string(sb)} {
		if strings.Contains(kept, word) || !strings.Contains(kept, "#!@$") {
			t.Fatalf("the %s: %s", what, kept)
		}
	}
	r.hub.chatlogOf().flush() // the log is written by its own goroutine
	files, _ := filepath.Glob(filepath.Join(r.dir, "*"))
	logged := ""
	for _, f := range files {
		b, _ := os.ReadFile(f)
		logged += string(b)
	}
	if !strings.Contains(logged, "holy "+word) {
		t.Fatal("the chat log keeps what was typed")
	}

	// Off again: covered at once, the open chats too.
	r.swears(t, 8, false)
	msgs, s = heard(bo)
	if m := one(t, msgs, "chat_swears"); m["on"] != false || strings.Contains(s, word) || !strings.Contains(s, "channel_joined") || !strings.Contains(s, "im_state") {
		t.Fatalf("Bo switched it off: %s", s)
	}
	r.now = r.now.Add(5 * time.Second)
	r.do(ada, map[string]any{"t": "chat", "text": word})
	if _, s := heard(bo); strings.Contains(s, word) {
		t.Fatalf("after it: %s", s)
	}
}

// The ticket says it; an older ticket never undoes the site's later word, and a website ticket turns nothing on.
func TestSwearsComeWithTheTicket(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	h := NewHub(func() time.Time { return now })
	t.Cleanup(h.Shutdown)
	hello := func(c Claims) any { return one(t, drain(h.Connect(c)), "hello")["swears"] }
	if got := hello(Claims{Sub: 7, Name: "Ada", Iat: now.Unix()}); got != false {
		t.Fatalf("starts off: %v", got)
	}
	if got := hello(Claims{Sub: 7, Name: "Ada", Iat: now.Unix(), Swears: true}); got != true {
		t.Fatalf("the ticket turns it on: %v", got)
	}
	now = now.Add(10 * time.Second)
	if code, _ := chatSwearsService(h, []byte(`{"player":7,"on":false}`)); code != 200 {
		t.Fatal(code)
	}
	if got := hello(Claims{Sub: 7, Name: "Ada", Iat: now.Unix() - 5, Swears: true}); got != false {
		t.Fatalf("an older ticket: %v", got)
	}
	web := h.ConnectWeb(Claims{Sub: 8, Name: "Bo", Via: "web", Iat: now.Unix(), Swears: true})
	if h.swearsLocked(web) {
		t.Fatal("a website socket is sent covered words")
	}
	for _, bad := range []string{`{}`, `{"player":7}`, `{"player":0,"on":true}`, `{"player":7,"on":1}`} {
		if code, _ := chatSwearsService(h, []byte(bad)); code != 400 {
			t.Fatalf("%s: %d", bad, code)
		}
	}
}
