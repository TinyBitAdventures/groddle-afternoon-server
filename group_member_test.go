package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// W525: a group's chat says who joined or left the group itself, never who opened or closed its chat.
func TestGroupMemberLines(t *testing.T) {
	r := newChanRig(t)
	a, b := r.connect(1, "Ada"), r.connect(2, "Bo")
	for _, cl := range []*Client{a, b} {
		r.watch(cl, []int64{12}, "global", "")
		r.send(cl, map[string]any{"t": "channel_join", "channel": "group:12"})
	}
	drain(a)
	// Bo's page drops out and comes back, again and again.
	for i := 0; i < 3; i++ {
		r.now = r.now.Add(time.Minute)
		r.send(b, map[string]any{"t": "channel_leave", "channel": "group:12"})
		r.send(b, map[string]any{"t": "channel_join", "channel": "group:12"})
	}
	if n := chanNotes(drain(a)); len(n) != 0 {
		t.Fatalf("Ada hears Bo's chat open and close: %v", n)
	}
	call := func(body string) int {
		code, _ := groupMemberService(r.hub, []byte(body))
		return code
	}
	if c := call(`{"group":12,"player":3,"name":"Cy","what":"joined"}`); c != http.StatusOK {
		t.Fatalf("joined: %d", c)
	}
	call(`{"group":12,"player":3,"name":"Cy","what":"left"}`)
	if n := chanNotes(drain(a)); fmt.Sprint(n) != "[group:12: Cy joined the group. group:12: Cy left the group.]" {
		t.Fatalf("Ada hears: %v", n)
	}
	// Coming and going all day is not a way to fill a chat; an hour on, a line again.
	for i := 0; i < 9; i++ {
		call(`{"group":12,"player":3,"name":"Cy","what":"joined"}`)
	}
	if n := chanNotes(drain(a)); len(n) != groupMemberLines-2 {
		t.Fatalf("%d lines: %v", len(n), n)
	}
	r.now = r.now.Add(time.Hour)
	call(`{"group":12,"player":3,"name":"Cy","what":"left"}`)
	if n := chanNotes(drain(a)); len(n) != 1 || !strings.HasSuffix(n[0], "left the group.") {
		t.Fatalf("an hour on: %v", n)
	}
	for _, bad := range []string{`{}`, `{"group":12,"player":3,"what":"ate"}`, `{"group":0,"player":3,"what":"left"}`, `{"group":12,"what":"left"}`} {
		if c := call(bad); c != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, c)
		}
	}
}
