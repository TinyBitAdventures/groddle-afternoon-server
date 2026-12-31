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

// A private Buddy Chat enforces two-way block isolation on live game/web broadcasts and joined history:
// if Alice blocks Mallory, Mallory does not receive Alice's live lines (game or web) or see them in history.
func TestBuddyChatTwoWayBlockIsolation(t *testing.T) {
	r := newLiveRig(t)
	room := groupRoom(testBuddyChat)
	alice := r.game(7, "Alice", lists{ign: []int64{9}})
	bob := r.game(8, "Bob", lists{})
	mallory := r.game(9, "Mallory", lists{})
	malloryWeb := r.webIn(9, "Mallory", []int64{testBuddyChat}, nil)
	for _, pair := range []struct {
		cl *Client
		id int64
	}{{alice, 7}, {bob, 8}, {mallory, 9}} {
		r.do(pair.cl, map[string]any{"t": "groups_watch", "token": r.groupsToken(pair.id, []int64{testBuddyChat}, "global")})
		drain(pair.cl)
	}
	drain(malloryWeb)

	r.do(alice, map[string]any{"t": "channel_join", "channel": room})
	r.do(bob, map[string]any{"t": "channel_join", "channel": room})
	drain(alice)
	drain(bob)

	r.do(alice, map[string]any{"t": "channel_say", "channel": room, "text": "alice private message"})
	r.do(bob, map[string]any{"t": "channel_say", "channel": room, "text": "bob hello"})
	drain(alice)
	drain(bob)
	// Mallory's web socket must not receive Alice's line, only Bob's.
	webLines := kinds(drain(malloryWeb), "channel_said")
	if len(webLines) != 1 || webLines[0]["text"] != "bob hello" {
		t.Fatalf("expected Mallory web socket to see only Bob's line, got %v", webLines)
	}

	// Mallory joins after Alice spoke: history must hide Alice's line while keeping Bob's.
	r.do(mallory, map[string]any{"t": "channel_join", "channel": room})
	joined := kinds(drain(mallory), "channel_joined")
	if len(joined) != 1 {
		t.Fatalf("expected 1 channel_joined, got %d", len(joined))
	}
	raw, _ := json.Marshal(joined[0]["history"])
	if strings.Contains(string(raw), "alice private message") {
		t.Fatalf("blocked viewer received Alice's buddy chat history: %s", raw)
	}
	if !strings.Contains(string(raw), "bob hello") {
		t.Fatalf("expected Bob's message in history: %s", raw)
	}

	// Alice speaks live while Mallory is in the room: Bob gets it, Mallory (game & web) does not.
	r.do(alice, map[string]any{"t": "channel_say", "channel": room, "text": "alice live secret"})
	if got := kinds(drain(bob), "channel_said"); len(got) != 1 || got[0]["text"] != "alice live secret" {
		t.Fatalf("expected Bob to receive Alice's live line, got %v", got)
	}
	if got := kinds(drain(mallory), "channel_said"); len(got) != 0 {
		t.Fatalf("blocked viewer received Alice's live buddy chat line: %v", got)
	}
	if got := kinds(drain(malloryWeb), "channel_said"); len(got) != 0 {
		t.Fatalf("blocked web viewer received Alice's live buddy chat line: %v", got)
	}
}
