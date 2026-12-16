package main

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTempBanExpiresAutomatically(t *testing.T) {
	r := newDelRig(t)
	ada := r.game(7, "Ada", lists{})
	drain(ada)

	exp := r.now.Add(2 * time.Hour).UnixMilli()
	body, _ := json.Marshal(map[string]any{"player": 7, "reason": "cool off", "expires": exp})
	code, _ := adminBan(r.hub, body)
	if code != 200 {
		t.Fatalf("expected 200 on temp ban, got %d", code)
	}
	if !r.hub.Banned(7) {
		t.Fatal("expected player 7 banned while before expiry")
	}

	r.now = r.now.Add(3 * time.Hour)
	if r.hub.Banned(7) {
		t.Fatal("expected temp ban to expire after 2 hours")
	}
}

func TestKnockTrackingAndKnockSpamSignal(t *testing.T) {
	r := newModRig(t)
	r.hub.mu.Lock()
	// Record 3 cooldown pushes in an hour -> should queue 3 "knock" entries and 1 "knock_spam" flag.
	r.hub.signalKnockLocked(7, "Ada", 9, "house", "sent")
	r.hub.signalKnockLocked(7, "Ada", 9, "house", "deny")
	r.hub.signalKnockLocked(7, "Ada", 9, "house", "cooldown")
	r.hub.signalKnockLocked(7, "Ada", 9, "house", "cooldown")
	r.hub.signalKnockLocked(7, "Ada", 9, "house", "cooldown")
	r.hub.mu.Unlock()

	if !r.cs.flush(0) {
		t.Fatal("flush")
	}
	knocks, flags := 0, 0
	for _, e := range r.sink.all() {
		if e.K == "knock" && e.ID == 7 && e.Owner == 9 {
			knocks++
		}
		if e.K == "flag" && e.ID == 7 && e.Signal == "knock_spam" {
			flags++
		}
	}
	if knocks != 5 {
		t.Fatalf("expected 5 knock entries, got %d", knocks)
	}
	if flags != 1 {
		t.Fatalf("expected 1 knock_spam flag, got %d", flags)
	}
}
