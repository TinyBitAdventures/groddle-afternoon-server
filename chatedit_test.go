package main

import (
	"encoding/json"
	"testing"
	"time"
)

func (r *delRig) edit(body map[string]any) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	code, out := chatEditService(r.hub, b)
	raw, _ := json.Marshal(out)
	var m map[string]any
	json.Unmarshal(raw, &m)
	return code, m
}

func TestChatEditUpdatesLineAccumulatesRevisionsAndBroadcasts(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{chans: "global,newbie"})
	bo := r.game(9, "Bo", lists{chans: "global,newbie"})
	cy := r.web(11, "Cy", lists{chans: "global,newbie"})
	r.do(ada, map[string]any{"t": "channel_join", "channel": "help"})
	r.do(bo, map[string]any{"t": "channel_join", "channel": "help"})
	r.do(ada, map[string]any{"t": "channel_say", "channel": "help", "text": "hello wrld"})
	lid := lidOf(t, drain(bo), "channel_said")
	drain(ada)
	drain(cy)

	// Another player cannot edit Ada's line.
	code, out := r.edit(map[string]any{"lid": lid, "rooms": "newbie", "by": 9, "by_name": "Bo", "text": "hijacked"})
	if code != 403 || out["status"] != "not_yours" {
		t.Fatalf("expected 403 not_yours, got %d %v", code, out)
	}

	// Unchanged text is refused.
	code, out = r.edit(map[string]any{"lid": lid, "rooms": "newbie", "by": 7, "by_name": "Ada", "text": "hello wrld"})
	if code != 400 || out["status"] != "unchanged" {
		t.Fatalf("expected 400 unchanged, got %d %v", code, out)
	}

	// First edit by Ada succeeds and broadcasts to Ada, Bo, and Cy (web).
	r.now = r.now.Add(15 * time.Second)
	code, out = r.edit(map[string]any{"lid": lid, "rooms": "newbie", "by": 7, "by_name": "Ada", "text": "hello world"})
	if code != 200 || out["status"] != "edited" || out["room"] != "newbie" || out["held"] != true || out["text"] != "hello world" {
		t.Fatalf("first edit: %d %v", code, out)
	}
	revs := out["revisions"].([]any)
	if len(revs) != 1 || revs[0].(map[string]any)["text"] != "hello wrld" {
		t.Fatalf("first edit revisions: %v", revs)
	}
	for who, cl := range map[string]*Client{"Ada": ada, "Bo": bo, "Cy (web)": cy} {
		m := one(t, drain(cl), "chat_edited")
		if m["channel"] != "help" || int64(m["lid"].(float64)) != lid || m["text"] != "hello world" {
			t.Fatalf("%s heard %v", who, m)
		}
		if len(m["revisions"].([]any)) != 1 {
			t.Fatalf("%s revisions %v", who, m["revisions"])
		}
	}

	// Second edit accumulates both prior versions and applies the word filter.
	r.now = r.now.Add(20 * time.Second)
	code, out = r.edit(map[string]any{"lid": lid, "rooms": "newbie", "by": 7, "by_name": "Ada", "text": "hello world!"})
	if code != 200 || out["status"] != "edited" || out["text"] != "hello world!" {
		t.Fatalf("second edit: %d %v", code, out)
	}
	revs = out["revisions"].([]any)
	if len(revs) != 2 || revs[0].(map[string]any)["text"] != "hello wrld" || revs[1].(map[string]any)["text"] != "hello world" {
		t.Fatalf("second edit revisions: %v", revs)
	}
	drain(ada)
	drain(bo)
	drain(cy)

	// Late joiner immediately receives the edited text, edited timestamp, and revision history.
	di := r.game(13, "Di", lists{chans: "global,newbie"})
	r.do(di, map[string]any{"t": "channel_join", "channel": "help"})
	joined := one(t, drain(di), "channel_joined")
	hist := joined["history"].([]any)
	if len(hist) != 1 {
		t.Fatalf("expected 1 history line, got %v", hist)
	}
	h0 := hist[0].(map[string]any)
	if h0["text"] != "hello world!" || int64(h0["edited"].(float64)) != r.now.UnixMilli() || len(h0["revisions"].([]any)) != 2 {
		t.Fatalf("late joiner line mismatch: %v", h0)
	}

	// Chat store received line followed by both edit entries in order.
	if !r.cs.flush(0) {
		t.Fatal("flush")
	}
	var kindsSeen []string
	for _, e := range r.sink.all() {
		if e.Lid == lid {
			kindsSeen = append(kindsSeen, e.K)
		}
	}
	if len(kindsSeen) != 3 || kindsSeen[0] != "line" || kindsSeen[1] != "edit" || kindsSeen[2] != "edit" {
		t.Fatalf("chat store order: %v", kindsSeen)
	}
}

func TestChatEditThreadReplyAndOlderSiteLine(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{chans: "global"})
	bo := r.game(9, "Bo", lists{chans: "global"})
	r.do(ada, map[string]any{"t": "groups_watch", "token": r.groupsToken(7, []int64{12}, "global")})
	r.do(bo, map[string]any{"t": "groups_watch", "token": r.groupsToken(9, []int64{12}, "global")})
	drain(ada)
	drain(bo)
	r.do(ada, map[string]any{"t": "channel_join", "channel": "group:12"})
	r.do(bo, map[string]any{"t": "channel_join", "channel": "group:12"})
	r.do(ada, map[string]any{"t": "channel_say", "channel": "group:12", "text": "parent line"})
	parent := lidOf(t, drain(bo), "channel_said")
	r.now = r.now.Add(time.Second)
	r.do(ada, map[string]any{"t": "thread_say", "channel": "group:12", "parent": parent, "text": "reply typo"})
	replyMsg := one(t, drain(bo), "thread_said")
	replyLid := int64(replyMsg["line"].(map[string]any)["lid"].(float64))
	drain(ada)

	// Edit thread reply in a group chat.
	r.now = r.now.Add(10 * time.Second)
	code, out := r.edit(map[string]any{"lid": replyLid, "rooms": "group:12", "by": 7, "by_name": "Ada", "text": "reply fixed"})
	if code != 200 || out["status"] != "edited" || int64(out["parent"].(float64)) != parent || out["text"] != "reply fixed" {
		t.Fatalf("thread edit: %d %v", code, out)
	}
	m := one(t, drain(bo), "chat_edited")
	if m["channel"] != "group:12" || int64(m["parent"].(float64)) != parent || m["text"] != "reply fixed" {
		t.Fatalf("bo heard %v", m)
	}

	// Older line no longer in server memory: site supplies room + revisions and server broadcasts.
	r.now = r.now.Add(10 * time.Second)
	code, out = r.edit(map[string]any{
		"lid": 999999, "rooms": "group:12", "room": "group:12", "by": 7, "by_name": "Ada",
		"text": "updated old", "prev": "original old", "prev_at": int64(1699990000000), "edited": r.now.UnixMilli(),
	})
	if code != 200 || out["status"] != "edited" || out["held"] != false {
		t.Fatalf("old line edit: %d %v", code, out)
	}
	m = one(t, drain(bo), "chat_edited")
	if int64(m["lid"].(float64)) != 999999 || m["text"] != "updated old" || len(m["revisions"].([]any)) != 1 {
		t.Fatalf("old line broadcast: %v", m)
	}
}
