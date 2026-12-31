package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Links to an item or a place in chat (the game's js/chat-game-links.js, Glitch's client links:
// RightSideManager.as CLIENT_LINK_WRAP "!##TS##!" type|id|label): the server passes them through the
// chat filter untouched, and a line cut at maxChat never ends in half a link.
func TestChatLinksPassThrough(t *testing.T) {
	item := "!##TS##!item|apple|Apple!##TS##!"
	place := "!##TS##!location|56#GA5101HF7F429V5|Hechey Track in Groddle Forest!##TS##!"
	line := "meet me at " + place + " with an " + item
	if got := cleanChat(line); got != line {
		t.Fatalf("cleanChat changed a link: %q", got)
	}
	if got := filterWords(cleanChat(line)); got != line {
		t.Fatalf("the word filter changed a link: %q", got)
	}

	// Street chat, end to end.
	now := time.Unix(1_700_000_000, 0)
	saved := modules
	modules = nil
	h := NewHub(func() time.Time { return now })
	modules = saved
	send := func(cl *Client, msg map[string]any) {
		now = now.Add(2 * time.Second)
		b, _ := json.Marshal(msg)
		h.Handle(cl, b)
	}
	ada := h.Connect(Claims{Sub: 1, Name: "Ada"})
	bo := h.Connect(Claims{Sub: 2, Name: "Bo"})
	send(ada, map[string]any{"t": "join", "street": "GA1", "x": 0, "y": -100})
	send(bo, map[string]any{"t": "join", "street": "GA1", "x": 0, "y": -100})
	drain(bo)
	send(ada, map[string]any{"t": "chat", "text": line})
	said := kinds(drain(bo), "said")
	if len(said) != 1 || said[0]["text"] != line {
		t.Fatalf("Bo heard %v", said)
	}
}

// I1371: a route shared in chat carries its name as plain words, so the word filter reads it; its streets stay whole.
func TestARouteLinksNameIsFiltered(t *testing.T) {
	route := func(name string) string {
		return "!##TS##!route|GIF12PMQ5121D68,GA5101HF7F429V5|Route: " + name + "!##TS##!"
	}
	if got := filterWords(cleanChat("try " + route("Meadow round"))); got != "try "+route("Meadow round") {
		t.Fatalf("the word filter changed a route: %q", got)
	}
	got := filterWords(cleanChat(route("shit run")))
	if strings.Contains(got, "shit") || !strings.HasPrefix(got, "!##TS##!route|GIF12PMQ5121D68,GA5101HF7F429V5|Route: ") || !strings.HasSuffix(got, " run!##TS##!") {
		t.Fatalf("a rude route name went out as %q", got)
	}
}

func TestChatCutNeverLeavesHalfALink(t *testing.T) {
	link := "!##TS##!item|apple|Apple!##TS##!"
	for pad := maxChat - len(link) - 5; pad <= maxChat; pad++ {
		got := cleanChat(strings.Repeat("x", pad) + " " + link + " after")
		if n := strings.Count(got, chatLinkWrap); n%2 != 0 {
			t.Fatalf("pad %d: %d wraps left in %q", pad, n, got[len(got)-40:])
		}
		if len([]rune(got)) > maxChat {
			t.Fatalf("pad %d: %d runes", pad, len([]rune(got)))
		}
	}
	// A whole link that fits stays.
	if got := cleanChat(strings.Repeat("x", 10) + " " + link); !strings.HasSuffix(got, link) {
		t.Fatalf("a link that fits was cut: %q", got)
	}
}
