package main

import "testing"

// I1341: how far a player has read, told to their other windows and to the site, and to nobody else.

func readTo(cl *Client) int64 {
	var lid int64
	for _, m := range kinds(drain(cl), "channel_read") {
		lid = int64(m["lid"].(float64))
	}
	return lid
}

func TestChatPlacesFollowThePlayer(t *testing.T) {
	r := newLiveRig(t)
	ada := r.game(7, "Ada", lists{})
	bo := r.game(9, "Bo", lists{})
	tab := r.webIn(7, "Ada", []int64{12}, nil)
	base := r.now.UnixMilli()

	r.do(ada, map[string]any{"t": "channel_read", "channel": "global", "lid": base + 5})
	if got := readTo(tab); got != base+5 {
		t.Fatalf("her website hears it: %d", got)
	}
	if len(kinds(drain(bo), "channel_read")) != 0 || len(kinds(drain(ada), "channel_read")) != 0 {
		t.Fatal("nobody else does, nor the window that said it")
	}
	// Never back, and never past the newest line there can be.
	r.do(tab, map[string]any{"t": "channel_read", "channel": "global", "lid": base + 3})
	r.do(tab, map[string]any{"t": "channel_read", "channel": "global", "lid": base + 86_400_000})
	if got := readTo(ada); got != 0 {
		t.Fatalf("back or ahead says nothing: %d", got)
	}
	// A chat that is not theirs has no place.
	r.do(tab, map[string]any{"t": "channel_read", "channel": "group:99", "lid": base + 6})
	r.do(ada, map[string]any{"t": "channel_read", "channel": "trade", "lid": base + 6})
	if readTo(ada) != 0 || readTo(tab) != 0 {
		t.Fatal("a chat not open to them")
	}
	r.do(tab, map[string]any{"t": "channel_read", "channel": "group:12", "lid": base + 7})
	r.do(tab, map[string]any{"t": "channel_read", "channel": "help", "lid": base + 8})
	r.do(tab, map[string]any{"t": "channel_read", "channel": "help", "lid": base + 9})

	r.settle(placeSaveAfter)
	r.cs.flush(1)
	kept := map[string]int64{}
	n := 0
	var sent []chatEntry
	for _, p := range r.sink.posts {
		sent = append(sent, p...)
	}
	for _, e := range sent {
		if e.K == "read" {
			n++
			if e.ID != 7 || e.Text != "" || e.Name != "" {
				t.Fatalf("a place and nothing more: %+v", e)
			}
			kept[e.Room] = e.Lid
		}
	}
	if n != 3 || kept["global"] != base+5 || kept["group:12"] != base+7 || kept["newbie"] != base+9 {
		t.Fatalf("the site keeps one a chat: %d %v", n, kept)
	}

	// A new window is told what is held here.
	late := r.hub.ConnectWeb(Claims{Sub: 7, Name: "Ada", Via: "web"})
	r.do(late, map[string]any{"t": "web_watch", "buddies": r.buddyToken(7, nil, nil, nil), "groups": r.groupsToken(7, nil, "global,newbie")})
	told := kinds(drain(late), "channel_places")
	if len(told) != 1 {
		t.Fatalf("channel_places: %v", told)
	}
	places := told[0]["places"].(map[string]any)
	if int64(places["global"].(float64)) != base+5 || int64(places["help"].(float64)) != base+9 || places["group:12"] != nil {
		t.Fatalf("its own chats' places: %v", places)
	}
}
