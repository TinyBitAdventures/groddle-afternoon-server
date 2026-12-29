package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func TestBadgeNewsIsToldToTheStreet(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	ign := &fakeIgnores{ign: map[[2]int64]bool{{1, 3}: true}}
	saved := modules
	modules = []moduleFactory{newBadgeNews, func(h *Hub) Module { return ign }}
	h := NewHub(func() time.Time { return now })
	modules = saved
	send := func(cl *Client, msg map[string]any) {
		b, _ := json.Marshal(msg)
		h.Handle(cl, b)
	}
	news := func(cl *Client) []map[string]any { return kinds(drain(cl), "badge_news") }
	var cls []*Client
	for i, name := range []string{"Ada", "Bo", "Cy", "Di"} {
		cls = append(cls, h.Connect(Claims{Sub: int64(i + 1), Name: name}))
		street := "GA1"
		if name == "Di" {
			street = "GA2"
		}
		send(cls[i], map[string]any{"t": "join", "street": street, "x": 0, "y": -100})
	}
	ada, bo, cy, di := cls[0], cls[1], cls[2], cls[3]

	send(ada, map[string]any{"t": "badge_news", "ids": []string{"piggy_nibbler", "piggy_nibbler", "<b>no</b>"}})
	got := news(bo)
	if len(got) != 1 || got[0]["name"] != "Ada" || got[0]["n"] != float64(1) || fmt.Sprint(got[0]["ids"]) != "[piggy_nibbler]" {
		t.Fatalf("Bo heard %v", got)
	}
	if n := len(news(ada)) + len(news(cy)) + len(news(di)); n != 0 {
		t.Fatalf("Ada herself, Cy (ignored) or another street heard it (%d)", n)
	}

	// The same badge again: nothing. Many at once: one line, three named, the rest counted.
	send(ada, map[string]any{"t": "badge_news", "ids": []string{"piggy_nibbler"}})
	var many []string
	for i := range 20 {
		many = append(many, fmt.Sprintf("badge_%d", i))
	}
	send(ada, map[string]any{"t": "badge_news", "ids": many})
	got = news(bo)
	if len(got) != 1 || got[0]["n"] != float64(20) || len(got[0]["ids"].([]any)) != badgeNewsNamed {
		t.Fatalf("Bo heard %v", got)
	}

	// The limit, and it comes back.
	send(ada, map[string]any{"t": "badge_news", "ids": []string{"too_soon"}})
	if n := len(news(bo)); n != 0 {
		t.Fatalf("a fourth frame at once was told")
	}
	now = now.Add(badgeNewsEvery)
	send(ada, map[string]any{"t": "badge_news", "ids": []string{"too_soon"}})
	if n := len(news(bo)); n != 1 {
		t.Fatalf("after the wait it was told %d times", n)
	}
	// Bad frames are nothing.
	send(bo, map[string]any{"t": "badge_news", "ids": "x"})
	send(bo, map[string]any{"t": "badge_news", "ids": []string{}})
	if n := len(news(ada)); n != 0 {
		t.Fatal("a bad frame was told")
	}
}
