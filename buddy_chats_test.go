package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testBuddyChat = int64(buddyChatBase + 12)

// A private chat of buddies (I1344) works as a group's chat does, with nobody told who comes and goes, and
// whoever left is out of it at once.
// The administrator took somebody out of a group (I960): they are told, their chat closes in every window, and
// the ones still in it get no line about it.
func TestGroupOut(t *testing.T) {
	r := newLiveRig(t)
	in := func(id int64, name string) *Client {
		cl := r.game(id, name, lists{})
		r.do(cl, map[string]any{"t": "groups_watch", "token": r.groupsToken(id, []int64{5}, "global,newbie")})
		r.do(cl, map[string]any{"t": "channel_join", "channel": "group:5"})
		return cl
	}
	ada, bo := in(7, "Ada"), in(8, "Bo")
	web := r.webIn(8, "Bo", []int64{5}, nil)
	drain(ada)
	drain(bo)
	drain(web)
	r.now = r.now.Add(time.Second)
	if code, _ := groupOutService(r.hub, []byte(`{"player":8,"group":5,"name":"Pie Club"}`)); code != http.StatusOK {
		t.Fatal(code)
	}
	for who, cl := range map[string]*Client{"game": bo, "web": web} {
		if got := kinds(drain(cl), "group_out"); len(got) != 1 || got[0]["name"] != "Pie Club" {
			t.Fatalf("%s: %v", who, got)
		}
	}
	r.do(ada, map[string]any{"t": "channel_say", "channel": "group:5", "text": "Quieter now"})
	for who, cl := range map[string]*Client{"game": bo, "web": web} {
		if got := kinds(drain(cl), "channel_said"); len(got) != 0 {
			t.Fatalf("%s still reads it: %v", who, got)
		}
	}
	if got := kinds(drain(ada), "channel_note"); len(got) != 0 {
		t.Fatalf("the chat was told: %v", got)
	}
}

func TestBuddyChat(t *testing.T) {
	r := newLiveRig(t)
	room := groupRoom(testBuddyChat)
	in := func(id int64, name string) *Client {
		cl := r.game(id, name, lists{})
		r.do(cl, map[string]any{"t": "groups_watch", "token": r.groupsToken(id, []int64{5, testBuddyChat}, "global,newbie")})
		r.do(cl, map[string]any{"t": "channel_join", "channel": room})
		drain(cl)
		return cl
	}
	ada, bo := in(7, "Ada"), in(8, "Bo")
	web, out := r.webIn(9, "Cy", []int64{testBuddyChat}, nil), r.game(10, "Dot", lists{})
	if got := kinds(drain(ada), "channel_note"); len(got) != 0 {
		t.Fatalf("told that Bo came: %v", got)
	}
	r.do(ada, map[string]any{"t": "channel_say", "channel": room, "text": "Just us"})
	for who, cl := range map[string]*Client{"bo": bo, "web": web} {
		if got := kinds(drain(cl), "channel_said"); len(got) != 1 || got[0]["channel"] != room {
			t.Fatalf("%s: %v", who, got)
		}
	}
	r.do(out, map[string]any{"t": "channel_join", "channel": room})
	r.do(out, map[string]any{"t": "channel_say", "channel": room, "text": "Hello?"})
	if got := kinds(drain(bo), "channel_said"); len(got) != 0 {
		t.Fatalf("somebody who is not in it was heard: %v", got)
	}

	call := func(body map[string]any) int {
		b, _ := json.Marshal(body)
		code, _ := buddyChatService(r.hub, b)
		return code
	}
	old := r.groupsToken(8, []int64{5, testBuddyChat}, "global,newbie")
	if code := call(map[string]any{"to": []int64{8}, "chat": testBuddyChat, "what": "out"}); code != http.StatusOK {
		t.Fatal(code)
	}
	got := drain(bo)
	if len(kinds(got, "channel_left")) != 1 || len(kinds(got, "buddy_chat")) != 1 {
		t.Fatalf("Bo is out: %v", got)
	}
	// The list signed before does not let them back in; one signed since does.
	r.now = r.now.Add(time.Minute)
	r.do(bo, map[string]any{"t": "groups_watch", "token": old})
	r.do(bo, map[string]any{"t": "channel_join", "channel": room})
	r.do(ada, map[string]any{"t": "channel_say", "channel": room, "text": "Bo left"})
	if got := kinds(drain(bo), "channel_said"); len(got) != 0 {
		t.Fatalf("Bo still reads it: %v", got)
	}
	r.do(bo, map[string]any{"t": "groups_watch", "token": r.groupsToken(8, []int64{5, testBuddyChat}, "global,newbie")})
	r.do(bo, map[string]any{"t": "channel_join", "channel": room})
	if got := kinds(drain(bo), "channel_joined"); len(got) != 1 {
		t.Fatalf("Bo is back: %v", got)
	}
	drain(ada)
	call(map[string]any{"to": []int64{7, 8, 9}, "chat": testBuddyChat, "what": "changed", "by": 7, "name": "Ada", "note": "Ada added Dot."})
	for who, cl := range map[string]*Client{"ada": ada, "bo": bo, "web": web} {
		m := drain(cl)
		if len(kinds(m, "buddy_chat")) != 1 || len(kinds(m, "channel_note")) != 1 {
			t.Fatalf("%s: %v", who, m)
		}
	}
	// Only the site's own ids for these: never a group's.
	if code := call(map[string]any{"to": []int64{8}, "chat": 5, "what": "out"}); code != http.StatusBadRequest {
		t.Fatal(code)
	}
	if code, _ := groupOutService(r.hub, []byte(`{"player":8,"group":5}`)); code != http.StatusOK {
		t.Fatal(code)
	}
	r.do(bo, map[string]any{"t": "channel_join", "channel": "group:5"})
	if got := kinds(drain(bo), "channel_joined"); len(got) != 0 {
		t.Fatalf("taken out of the group, and in its chat: %v", got)
	}
}

// Nothing said in one is written to the moderation chat log: said, refused, answered or deleted.
func TestBuddyChatIsNotLogged(t *testing.T) {
	r := newChatRig(t, time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	ada := r.connect(7, "Ada")
	token := chanSign(chanTestSecret, map[string]any{"k": "groups", "sub": 7, "g": chanIDs(5, testBuddyChat), "c": "global,help", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()})
	r.send(ada, map[string]any{"t": "groups_watch", "token": token})
	for _, room := range []string{groupRoom(testBuddyChat), "group:5"} {
		r.send(ada, map[string]any{"t": "channel_join", "channel": room})
		for range chanSayBurst + 2 {
			r.send(ada, map[string]any{"t": "channel_say", "channel": room, "text": "words in " + room})
		}
		r.now = r.now.Add(time.Minute)
	}
	r.hub.mu.Lock()
	r.hub.logDeletionLocked(chatDeletion{Where: groupRoom(testBuddyChat), Lid: 9, Text: "words in it", By: 7})
	r.hub.mu.Unlock()
	r.lines("2026-12-30") // flushed
	files, _ := filepath.Glob(filepath.Join(r.dir, "*"))
	group := false
	for _, f := range files {
		b, _ := os.ReadFile(f)
		if strings.Contains(string(b), groupRoom(testBuddyChat)) {
			t.Fatalf("%s: %s", f, b)
		}
		group = group || strings.Contains(string(b), "words in group:5")
	}
	if !group {
		t.Fatal("a group's chat is logged as before")
	}
}
