package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// The rule's cases (I899): the game's tests/fixtures/chat-lines.json holds the same ones, and
// js/chat-lines.js and the site's ChatHistory::cleanLines pass them too.
func TestCleanChatLines(t *testing.T) {
	raw, err := os.ReadFile("testdata/chat-lines.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, In, Out string }
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 10 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, c := range cases {
		if got := cleanChatLines(c.In); got != c.Out {
			t.Errorf("%s: %q gave %q, want %q", c.Name, c.In, got, c.Out)
		}
		if got := cleanChatLines(c.Out); got != c.Out {
			t.Errorf("%s: cleaning twice changed %q to %q", c.Name, c.Out, got)
		}
	}
	// The length counts the breaks, and never ends in half a link or an empty line.
	if got := cleanChatLines(strings.Repeat("x", maxChat-1) + "\nyy"); got != strings.Repeat("x", maxChat-1) {
		t.Fatalf("the cut left %d characters", len(got))
	}
	link := "!##TS##!item|apple|Apple!##TS##!"
	if got := cleanChatLines(strings.Repeat("x", maxChat-12) + "\n" + link); strings.Contains(got, chatLinkWrap) || strings.HasSuffix(got, "\n") {
		t.Fatalf("half a link was left: %q", got[len(got)-20:])
	}
	if got := cleanChatLines(strings.Repeat("a\n", 4000)); strings.Count(got, "\n") != maxChatLines-1 || len(got) > maxChat {
		t.Fatalf("%d breaks, %d characters", strings.Count(got, "\n"), len(got))
	}
	// Everything that is one line stays one.
	if got := cleanChat("Ada\nByron"); got != "Ada Byron" {
		t.Fatalf("a name kept its break: %q", got)
	}
}

func TestLocalChatKeepsItsLinesAndTheGamesHearThemAsOne(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var heard []string
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module { return hearChat(func(s string) { heard = append(heard, s) }) }}
	h := NewHub(func() time.Time { return now })
	modules = saved
	send := func(cl *Client, msg map[string]any) {
		now = now.Add(2 * time.Second)
		b, _ := json.Marshal(msg)
		h.Handle(cl, b)
	}
	ada, bo := h.Connect(Claims{Sub: 1, Name: "Ada"}), h.Connect(Claims{Sub: 2, Name: "Bo"})
	for _, cl := range []*Client{ada, bo} {
		send(cl, map[string]any{"t": "join", "street": "GA1", "x": 0, "y": -100})
	}
	drain(bo)
	send(ada, map[string]any{"t": "chat", "text": "Roses are red,\r\n\r\n  what the fuck,\npiggies   are pink.\n"})
	said := kinds(drain(bo), "said")
	if len(said) != 1 || said[0]["text"] != "Roses are red,\n\nwhat the #!@$,\npiggies are pink." {
		t.Fatalf("Bo heard %v", said)
	}
	if len(heard) != 1 || strings.Contains(heard[0], "\n") {
		t.Fatalf("the street's games heard %q", heard)
	}
	send(ada, map[string]any{"t": "chat", "text": "\n \n"})
	if n := len(kinds(drain(bo), "said")); n != 0 {
		t.Fatalf("an empty message was said")
	}
}

type hearChat func(string)

func (f hearChat) Register(r *Registry) { r.OnChat(func(_ *Client, s string) { f(s) }) }

func TestIMsAndChannelsKeepTheirLines(t *testing.T) {
	r := newDelRig(t)
	poem := "one\ntwo\nthree"
	ada, bo := r.game(7, "Ada", lists{chans: "global,newbie"}), r.game(9, "Bo", lists{chans: "global,newbie"})
	r.do(ada, map[string]any{"t": "channel_join", "channel": "global"})
	r.do(bo, map[string]any{"t": "channel_join", "channel": "global"})
	drain(bo)
	r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": poem})
	if got := kinds(drain(bo), "channel_said"); len(got) != 1 || got[0]["text"] != poem {
		t.Fatalf("Global gave %v", got)
	}
	r.do(ada, map[string]any{"t": "im_send", "to": 9, "text": "one\n<b>\ntwo</b>\nthree"})
	if got := kinds(drain(bo), "im"); len(got) != 1 || got[0]["line"].(map[string]any)["text"] != "one\n\ntwo\nthree" { // the tag's own line is empty once it goes
		t.Fatalf("the IM gave %v", got)
	}
}
