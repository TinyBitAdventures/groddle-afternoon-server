package main

import (
	"encoding/json"
	"testing"
)

// W316: the game's own notices reach the website's /chat/ live, to the readers a chat's lines reach.

func webNotes(cl *Client) []map[string]any { return kinds(drain(cl), "channel_note") }

func (r *liveRig) webIn(id int64, name string, groups, ign []int64) *Client {
	cl := r.hub.ConnectWeb(Claims{Sub: id, Name: name, Via: "web"})
	r.do(cl, map[string]any{"t": "web_watch", "buddies": r.buddyToken(id, nil, nil, ign), "groups": r.groupsToken(id, groups, "global,newbie")})
	drain(cl)
	return cl
}

func TestWebChatHearsGlobalNoticesLiveOnly(t *testing.T) {
	r := newLiveRig(t)
	early := r.hub.ConnectWeb(Claims{Sub: 5, Name: "Eve", Via: "web"}) // no lists yet
	drain(early)
	bo := r.webIn(9, "Bo", nil, nil)
	ch := r.hub.provided["channels.self"].(*channels)
	r.hub.mu.Lock()
	ch.notice("global", "Welcome to Ur, <b>Ada</b>!")
	ch.notice("greeters", "for greeters")
	ch.noticeEvent("global", "Ada is hosting a Feast (0 of 4 guests needed).", map[string]any{"code": "ABCD12", "hostId": int64(7), "message": "psst", "venue": "attic"})
	r.hub.mu.Unlock()
	got := webNotes(bo)
	if len(got) != 2 || got[0]["text"] != "Welcome to Ur, <b>Ada</b>!" || got[0]["channel"] != "global" || got[0]["at"] == nil || got[0]["event"] != nil {
		t.Fatalf("web got %v", got)
	}
	if ev, _ := json.Marshal(got[1]["event"]); string(ev) != `{"code":"ABCD12"}` {
		t.Fatalf("an event's card on the web: %s", ev)
	}
	if n := webNotes(early); len(n) != 0 {
		t.Fatalf("a socket with no lists got %v", n)
	}
	// Live only: a page opened later is told nothing, and the site is given nothing to keep.
	if n := webNotes(r.webIn(11, "Cy", nil, nil)); len(n) != 0 {
		t.Fatalf("a later page got %v", n)
	}
	if len(r.cs.queue) != 0 {
		t.Fatalf("%d notices went to the site's history", len(r.cs.queue))
	}
}

func TestWebChatLeavesOutABlockedHostsEvent(t *testing.T) {
	r := newLiveRig(t)
	bo, host := r.webIn(9, "Bo", nil, []int64{7}), r.webIn(7, "Ada", nil, nil)
	ch := r.hub.provided["channels.self"].(*channels)
	r.hub.mu.Lock()
	ch.noticeEvent("global", "Ada is hosting a Feast.", map[string]any{"code": "ABCD12", "hostId": int64(7)})
	r.hub.mu.Unlock()
	if n := webNotes(bo); len(n) != 0 {
		t.Fatalf("a blocked host's event reached %v", n)
	}
	if n := webNotes(host); len(n) != 1 {
		t.Fatalf("the host's own page got %v", n)
	}
}

func TestWebChatGroupNoticesAreTheMembersOnly(t *testing.T) {
	r := newLiveRig(t)
	in, out := r.webIn(9, "Bo", []int64{12}, nil), r.webIn(11, "Cy", []int64{13}, nil)
	blocker, own := r.webIn(13, "Di", []int64{12}, []int64{7}), r.webIn(7, "Ada", []int64{12}, nil)
	ada := r.hub.Connect(Claims{Sub: 7, Name: "Ada"})
	r.do(ada, map[string]any{"t": "groups_watch", "token": r.groupsToken(7, []int64{12}, "global,newbie")})
	r.do(ada, map[string]any{"t": "channel_join", "channel": "group:12"})
	r.do(ada, map[string]any{"t": "channel_who", "channel": "group:12"})
	r.do(ada, map[string]any{"t": "channel_leave", "channel": "group:12"})
	// A chat opened and closed is no news to anybody, and the roster is the asker's alone.
	if got := webNotes(in); len(got) != 0 {
		t.Fatalf("a member's page got %v", got)
	}
	if a, b := webNotes(blocker), webNotes(own); len(a) != 0 || len(b) != 0 {
		t.Fatalf("one who blocks Ada got %v, Ada's own page %v", a, b)
	}
	// Somebody joining the group itself is (group_member.go).
	groupMemberService(r.hub, []byte(`{"group":12,"player":3,"name":"Ed","what":"joined"}`))
	for _, page := range []*Client{in, blocker, own} {
		if n := webNotes(page); len(n) != 1 || n[0]["text"] != "Ed joined the group." || n[0]["channel"] != "group:12" || n[0]["at"] == nil {
			t.Fatalf("a member's page got %v", n)
		}
	}
	// Appear offline: nobody hears a hidden player come or go.
	r.hub.mu.Lock()
	r.hub.off[7] = true
	r.hub.mu.Unlock()
	r.do(ada, map[string]any{"t": "channel_join", "channel": "group:12"})
	r.do(ada, map[string]any{"t": "channel_leave", "channel": "group:12"})
	if n := webNotes(in); len(n) != 0 {
		t.Fatalf("a hidden player was told of: %v", n)
	}
	// The hall's lines, and a new name for the group.
	ch := r.hub.provided["channels.self"].(*channels)
	r.hub.mu.Lock()
	ch.groupNote(12, "Ada put 120 currants in the group's bank.")
	ch.groupRenamed(12, "Zebra Club", "Ada")
	r.hub.mu.Unlock()
	if n := webNotes(in); len(n) != 2 || n[0]["text"] != "Ada put 120 currants in the group's bank." {
		t.Fatalf("the hall's lines on the web: %v", n)
	}
	if n := webNotes(out); len(n) != 0 {
		t.Fatalf("a player outside the group got %v", n)
	}
}
