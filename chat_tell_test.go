package main

import (
	"net/http"
	"testing"
)

// Pins and polls told to whoever has the chat open (I1345).
func TestChatTell(t *testing.T) {
	r := newLiveRig(t)
	ada, bo := r.inGroup(7, "Ada", 5, nil), r.inGroup(8, "Bo", 5, []int64{7}) // Bo blocks Ada
	out := r.game(10, "Dot", lists{})
	web, webOut := r.webIn(11, "Eve", []int64{5}, nil), r.webIn(12, "Fay", nil, nil)
	drain(ada)
	if code, _ := chatTellService(r.hub, []byte(`{"rooms":["group:5"],"t":"chat_poll","by":7,"body":{"poll":{"lid":9,"n":[1,0]}}}`)); code != http.StatusOK {
		t.Fatal(code)
	}
	for who, cl := range map[string]*Client{"ada": ada, "web": web} {
		if got := kinds(drain(cl), "chat_poll"); len(got) != 1 || got[0]["channel"] != "group:5" || got[0]["poll"].(map[string]any)["lid"] != float64(9) {
			t.Fatalf("%s: %v", who, got)
		}
	}
	for who, cl := range map[string]*Client{"blocks her": bo, "outside": out, "outside, web": webOut} {
		if got := kinds(drain(cl), "chat_poll"); len(got) != 0 {
			t.Fatalf("%s: %v", who, got)
		}
	}
	for _, bad := range []string{`{}`, `{"rooms":["group:5"],"t":"hello","body":{"poll":{}}}`, `{"rooms":["nowhere"],"t":"chat_pins","body":{"pins":[]}}`, `{"rooms":["group:5"],"t":"chat_pins","body":{}}`} {
		if code, _ := chatTellService(r.hub, []byte(bad)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d", bad, code)
		}
	}
}
