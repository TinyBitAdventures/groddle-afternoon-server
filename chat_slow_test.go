package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func slowSay(r *delRig, body map[string]any) (int, map[string]any) {
	b, _ := json.Marshal(body)
	code, out := webSayService(r.hub, b)
	raw, _ := json.Marshal(out)
	var m map[string]any
	json.Unmarshal(raw, &m)
	return code, m
}

func (r *delRig) slowWatch(cl *Client, more map[string]any) {
	c := map[string]any{"k": "groups", "sub": cl.ID(), "g": "", "c": "global,help", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(3 * time.Hour).Unix()}
	for k, v := range more {
		c[k] = v
	}
	r.do(cl, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, c)})
	r.do(cl, map[string]any{"t": "channel_join", "channel": "global"})
	drain(cl)
}

// Slow mode (I922): one line in half a minute from each player, in the game and on the website together; never the team or a helper.
func TestChatSlow(t *testing.T) {
	r := newDelRig(t)
	ada, bo, helper := r.game(7, "Ada", lists{}), r.game(8, "Bo", lists{}), r.game(9, "Hal", lists{})
	r.slowWatch(ada, nil)
	r.slowWatch(bo, nil)
	r.slowWatch(helper, map[string]any{"free": 1})
	say := func(cl *Client, text string) []map[string]any {
		r.now = r.now.Add(2 * time.Second)
		drain(cl)
		r.do(cl, map[string]any{"t": "channel_say", "channel": "global", "text": text})
		return drain(cl)
	}
	until := r.now.Add(time.Hour).UnixMilli()
	if code, _ := chatSlowService(r.hub, []byte(`{"rooms":["global"],"until":`+strconv.FormatInt(until, 10)+`,"note":true}`)); code != http.StatusOK {
		t.Fatal(code)
	}
	if n := kinds(drain(bo), "channel_note"); len(n) != 1 || n[0]["text"] != chatSlowOn {
		t.Fatalf("the channel hears of it: %v", n)
	}
	if len(kinds(say(ada, "one"), "channel_said")) != 1 {
		t.Fatal("the first line goes")
	}
	if got := say(ada, "two"); len(kinds(got, "channel_said")) != 0 || kinds(got, "error")[0]["message"] != "Slow mode is on here. You can say your next line in 28 seconds." {
		t.Fatalf("too soon: %v", got)
	}
	// From the website too, and in a thread.
	if code, out := slowSay(r, map[string]any{"player": 7, "name": "Ada", "channel": "global", "rooms": "global", "text": "three"}); code != http.StatusTooManyRequests || out["status"] != "slow_mode" || out["message"] == "" {
		t.Fatalf("web: %d %v", code, out)
	}
	var lid any
	for _, l := range r.log(map[string]any{}) {
		if l["text"] == "one" {
			lid = l["lid"]
		}
	}
	r.do(ada, map[string]any{"t": "thread_say", "channel": "global", "parent": lid, "text": "a reply"})
	if got := drain(ada); len(kinds(got, "error")) != 1 {
		t.Fatalf("a reply is a line too: %v", got)
	}
	if len(kinds(say(bo, "hello"), "channel_said")) != 1 {
		t.Fatal("each player has their own turn")
	}
	for i := 0; i < 3; i++ {
		if len(kinds(say(helper, "calm down"), "channel_said")) != 1 {
			t.Fatal("a helper is not held")
		}
	}
	if code, _ := slowSay(r, map[string]any{"player": 9, "name": "Hal", "channel": "global", "rooms": "global", "text": "web", "free": true}); code != http.StatusOK {
		t.Fatal(code)
	}
	r.now = r.now.Add(30 * time.Second)
	if len(kinds(say(ada, "four"), "channel_said")) != 1 {
		t.Fatal("half a minute later")
	}
	// Ended early, an older token does not bring it back; an hour ends it by itself.
	old := r.now.Unix()
	r.now = r.now.Add(time.Second)
	chatSlowService(r.hub, []byte(`{"rooms":["global"],"until":0,"note":true}`))
	r.slowWatch(bo, map[string]any{"iat": old, "slow": "global:" + strconv.FormatInt(until, 10)})
	if say(ada, "five"); len(kinds(say(ada, "six"), "channel_said")) != 1 {
		t.Fatal("over")
	}
	for _, bad := range []string{`{}`, `{"rooms":["group:5"],"until":0}`, `{"rooms":["global"],"until":` + strconv.FormatInt(r.now.Add(5*time.Hour).UnixMilli(), 10) + `}`} {
		if code, _ := chatSlowService(r.hub, []byte(bad)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
}

// A restarted server learns what is slow from the first signed list, and it ends on time.
func TestChatSlowIsLearntAgain(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{})
	r.slowWatch(ada, map[string]any{"slow": "global:" + strconv.FormatInt(r.now.Add(10*time.Minute).UnixMilli(), 10) + ",group:5:1,x"})
	for i, want := range []int{1, 0} {
		r.now = r.now.Add(2 * time.Second)
		r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": "hi"})
		if got := len(kinds(drain(ada), "channel_said")); got != want {
			t.Fatalf("line %d: %d", i, got)
		}
	}
	r.now = r.now.Add(10 * time.Minute)
	for i := 0; i < 2; i++ {
		r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": "hi"})
	}
	if got := len(kinds(drain(ada), "channel_said")); got != 2 {
		t.Fatal(got)
	}
}

// A hidden line put back is where it was for whoever opens the chat next.
func TestChatRestore(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{})
	r.slowWatch(ada, nil)
	var lids []int64
	var ats []int64
	for _, text := range []string{"one", "two", "three"} {
		r.now = r.now.Add(2 * time.Second)
		r.do(ada, map[string]any{"t": "channel_say", "channel": "global", "text": text})
		s := kinds(drain(ada), "channel_said")[0]
		lids, ats = append(lids, int64(s["lid"].(float64))), append(ats, int64(s["at"].(float64)))
	}
	r.del(map[string]any{"lid": lids[1], "rooms": "global", "by": 9, "by_name": "Hal"})
	body, _ := json.Marshal(map[string]any{"room": "global", "line": map[string]any{"lid": lids[1], "id": 7, "name": "Ada", "text": "two", "at": ats[1]}})
	for i := 0; i < 2; i++ {
		if code, out := chatRestoreService(r.hub, body); code != http.StatusOK || out.(map[string]any)["held"] != true {
			t.Fatal(code, out)
		}
	}
	bo := r.game(8, "Bo", lists{})
	r.do(bo, map[string]any{"t": "groups_watch", "token": chanSign(chanTestSecret, map[string]any{"k": "groups", "sub": 8, "g": "", "c": "global", "s": "", "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()})})
	r.do(bo, map[string]any{"t": "channel_join", "channel": "global"})
	got := historyLids(drain(bo))
	if len(got) != 3 || got[0] != lids[0] || got[1] != lids[1] || got[2] != lids[2] {
		t.Fatalf("%v, want %v", got, lids)
	}
	if code, _ := chatRestoreService(r.hub, []byte(`{"room":"group:5","line":{"lid":1,"id":1,"at":1,"text":"x","name":"y"}}`)); code != http.StatusBadRequest {
		t.Fatal("channels only")
	}
}
