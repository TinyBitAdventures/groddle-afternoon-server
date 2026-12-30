package main

import (
	"net/http"
	"testing"
	"time"
)

// The dots while somebody writes in a small chat, and the few words of status (Austin 2026-12-30).

func (r *liveRig) inGroup(id int64, name string, group int64, ign []int64) *Client {
	cl := r.game(id, name, lists{ign: ign})
	r.do(cl, map[string]any{"t": "groups_watch", "token": r.groupsToken(id, []int64{group}, "global,newbie")})
	r.do(cl, map[string]any{"t": "channel_join", "channel": "group:5"})
	drain(cl)
	return cl
}

func TestChatTypingInAGroup(t *testing.T) {
	r := newLiveRig(t)
	ada, bo := r.inGroup(7, "Ada", 5, nil), r.inGroup(8, "Bo", 5, nil)
	cy := r.inGroup(9, "Cy", 5, []int64{7}) // blocks Ada
	out := r.game(10, "Dot", lists{})
	web, webOut := r.webIn(11, "Eve", []int64{5}, nil), r.webIn(12, "Fay", nil, nil)
	drain(ada)
	drain(bo)
	r.do(ada, map[string]any{"t": "chat_typing", "channel": "group:5"})
	for who, cl := range map[string]*Client{"bo": bo, "web": web} {
		got := kinds(drain(cl), "chat_typing")
		if len(got) != 1 || got[0]["channel"] != "group:5" || got[0]["id"] != float64(7) || got[0]["name"] != "Ada" {
			t.Fatalf("%s sees who writes: %v", who, got)
		}
	}
	for who, cl := range map[string]*Client{"herself": ada, "one who blocks her": cy, "outside": out, "outside, web": webOut} {
		if got := kinds(drain(cl), "chat_typing"); len(got) != 0 {
			t.Fatalf("%s: %v", who, got)
		}
	}
	// Not in the open channels, nor a group that is not theirs, and not more often than now and then.
	r.do(out, map[string]any{"t": "chat_typing", "channel": "group:5"})
	r.do(ada, map[string]any{"t": "chat_typing", "channel": "global"})
	r.now = r.now.Add(time.Minute)
	for i := 0; i < 9; i++ {
		r.do(bo, map[string]any{"t": "chat_typing", "channel": "group:5"})
	}
	if got := kinds(drain(ada), "chat_typing"); len(got) != chatTypingBurst {
		t.Fatalf("held back: %d", len(got))
	}
}

func TestChatTypingInAnIMOnlyWhereTheyTalk(t *testing.T) {
	r := newLiveRig(t)
	ada, bo := r.game(7, "Ada", lists{}), r.game(9, "Bo", lists{})
	r.do(ada, map[string]any{"t": "chat_typing", "with": 9})
	if got := kinds(drain(bo), "chat_typing"); len(got) != 0 {
		t.Fatalf("a stranger's dots: %v", got)
	}
	r.do(ada, map[string]any{"t": "im_send", "to": 9, "text": "hi"})
	drain(bo)
	r.do(ada, map[string]any{"t": "chat_typing", "with": 9})
	if got := kinds(drain(bo), "chat_typing"); len(got) != 1 || got[0]["with"] != float64(7) {
		t.Fatalf("the other side: %v", got)
	}
	r.hub.off[7] = true
	r.now = r.now.Add(time.Minute)
	r.do(ada, map[string]any{"t": "chat_typing", "with": 9})
	if got := kinds(drain(bo), "chat_typing"); len(got) != 0 {
		t.Fatalf("nobody hears a hidden player: %v", got)
	}
}

func TestStatusWords(t *testing.T) {
	r := newLiveRig(t)
	ada, bo, web := r.game(7, "Ada", lists{}), r.game(9, "Bo", lists{}), r.webIn(11, "Eve", nil, nil)
	code, _ := statusWordsService(r.hub, []byte(`{"player":7,"text":"cooking","until":1700000100000}`))
	if code != http.StatusOK {
		t.Fatal(code)
	}
	for _, cl := range []*Client{ada, bo, web} {
		if got := kinds(drain(cl), "status_words"); len(got) != 1 || got[0]["text"] != "cooking" || got[0]["id"] != float64(7) {
			t.Fatalf("everybody: %v", got)
		}
	}
	r.hub.off[7] = true
	statusWordsService(r.hub, []byte(`{"player":7,"text":"","until":0}`))
	if len(kinds(drain(bo), "status_words")) != 0 || len(kinds(drain(ada), "status_words")) != 1 {
		t.Fatal("a hidden player's words change for them alone")
	}
	for _, bad := range []string{`{}`, `{"player":7,"text":"x"}`, `[]`} {
		if code, _ := statusWordsService(r.hub, []byte(bad)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
}
