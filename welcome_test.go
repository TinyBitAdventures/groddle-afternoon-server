package main

import (
	"net/http"
	"testing"
)

func TestGlobalWelcomeService(t *testing.T) {
	// Reset in-memory dedup gate for test isolation.
	welcomeGate.mu.Lock()
	welcomeGate.done = map[int64]bool{}
	welcomeGate.mu.Unlock()

	code, _ := serviceHandlers["global_welcome"](nil, []byte(`{"player":0,"name":"Ada"}`))
	if code != http.StatusBadRequest {
		t.Fatalf("player 0: got %d, want 400", code)
	}
	code, _ = serviceHandlers["global_welcome"](nil, []byte(`{"player":42,"name":"   "}`))
	if code != http.StatusBadRequest {
		t.Fatalf("blank name: got %d, want 400", code)
	}

	r := newChanRig(t)

	code, out := serviceHandlers["global_welcome"](r.hub, []byte(`{"player":42,"name":"Osprey"}`))
	if code != http.StatusOK {
		t.Fatalf("first welcome: got %d, want 200", code)
	}
	if m, _ := out.(map[string]string); m["status"] != "sent" {
		t.Fatalf("first status: got %v, want sent", out)
	}
	room := r.m.rooms["global"]
	if room == nil || len(room.history) != 1 || room.history[0].Text != "Welcome to Ur, Osprey!" || !room.history[0].Note {
		t.Fatalf("global history mismatch: %+v", room)
	}

	// Second call for the same player is deduplicated and adds no second line.
	code, out = serviceHandlers["global_welcome"](r.hub, []byte(`{"player":42,"name":"Osprey"}`))
	if code != http.StatusOK {
		t.Fatalf("second welcome: got %d, want 200", code)
	}
	if m, _ := out.(map[string]string); m["status"] != "again" {
		t.Fatalf("second status: got %v, want again", out)
	}
	if len(r.m.rooms["global"].history) != 1 {
		t.Fatalf("duplicate welcome posted: history len %d", len(r.m.rooms["global"].history))
	}
}
