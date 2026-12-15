package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestHostEventsLifecycle(t *testing.T) {
	eventsFileForTest = "off"
	defer func() { eventsFileForTest = "" }()

	r := newSpaceRig(t, newHostEvents)
	host := r.connect(1, "Flask")
	g1 := r.connect(2, "Amp")
	g2 := r.connect(3, "Lily")

	// Open an event in prep phase (needs 2 guests).
	body, _ := json.Marshal(map[string]any{
		"id":            42,
		"code":          "TESTCODE",
		"street":        "PARTY_EV_AABBCCDDEEFF",
		"hostId":        1,
		"hostName":      "Flask",
		"kind":          "dance",
		"title":         "Flask's dance party",
		"message":       "Disco ball ready!",
		"style":         "disco",
		"venue":         "party_hall",
		"capacity":      30,
		"minGuests":     2,
		"lengthSeconds": 1800,
		"fillSeconds":   900,
		"invite":        "everyone",
		"cost":          500,
		"spendOp":       "event-0123456789abcdef",
		"decor":         map[string]any{"pieces": []any{map[string]any{"slot": "ceiling_center", "piece": "disco_ball", "x": 0}}},
	})
	code, _ := eventOpenService(r.hub, body)
	if code != http.StatusOK {
		t.Fatalf("eventOpenService status = %d", code)
	}

	// In prep, host can enter; guests are refused.
	r.hub.mu.Lock()
	m := hostEventsOf(r.hub)
	hostCl := r.hub.ClientLocked(1)
	g1Cl := r.hub.ClientLocked(2)
	if ok, _, _ := m.gate(hostCl, "PARTY_EV_AABBCCDDEEFF"); !ok {
		r.hub.mu.Unlock()
		t.Fatal("host refused during prep")
	}
	if ok, why, _ := m.gate(g1Cl, "PARTY_EV_AABBCCDDEEFF"); ok || why != "prep" {
		r.hub.mu.Unlock()
		t.Fatalf("guest gate in prep = (%v, %q), want (false, prep)", ok, why)
	}
	r.hub.mu.Unlock()

	// Send invites -> gathering.
	invBody, _ := json.Marshal(map[string]any{"id": 42, "invite": "everyone", "status": "gathering"})
	code, _ = eventInviteSendService(r.hub, invBody)
	if code != http.StatusOK {
		t.Fatalf("eventInviteSendService status = %d", code)
	}

	// Guest 1 says "Count me in", Guest 2 joins street -> fills minimum (2 of 2) -> doors open & running!
	r.do(g1, map[string]any{"t": "event_coming", "id": 42, "on": true})
	r.join(g2, "PARTY_EV_AABBCCDDEEFF")

	r.hub.mu.Lock()
	phase := hostEventsOf(r.hub).byID[42].Phase
	r.hub.mu.Unlock()
	if phase != "running" {
		t.Fatalf("phase after 2 guests = %q, want running", phase)
	}

	// Host makes g2 cohost, locks radio, then kicks g1.
	r.do(host, map[string]any{"t": "event_cohost", "id": 42, "player": 3})
	r.do(host, map[string]any{"t": "event_radio_lock", "id": 42, "locked": true})
	r.do(host, map[string]any{"t": "event_kick", "id": 42, "player": 2})

	r.hub.mu.Lock()
	ev := hostEventsOf(r.hub).byID[42]
	if ev.CohostID != 3 {
		r.hub.mu.Unlock()
		t.Fatalf("cohost = %d, want 3", ev.CohostID)
	}
	if !ev.Radio.Locked {
		r.hub.mu.Unlock()
		t.Fatal("radio should be locked")
	}
	if ok, why, _ := hostEventsOf(r.hub).gate(r.hub.ClientLocked(2), ev.Street); ok || why != "kicked" {
		r.hub.mu.Unlock()
		t.Fatalf("kicked guest gate = (%v, %q), want (false, kicked)", ok, why)
	}
	r.hub.mu.Unlock()

	// Host ends early.
	r.do(host, map[string]any{"t": "event_end", "id": 42})
	r.hub.mu.Lock()
	endPhase := hostEventsOf(r.hub).byID[42].Phase
	r.hub.mu.Unlock()
	if endPhase != "over" {
		t.Fatalf("phase after host end = %q, want over", endPhase)
	}
}

func TestHostEventsUnfilledRefund(t *testing.T) {
	eventsFileForTest = "off"
	defer func() { eventsFileForTest = "" }()

	r := newSpaceRig(t, newHostEvents)
	_ = r.connect(10, "Bo")

	body, _ := json.Marshal(map[string]any{
		"id":            99,
		"code":          "UNFILL99",
		"street":        "PARTY_EV_112233445566",
		"hostId":        10,
		"hostName":      "Bo",
		"kind":          "together",
		"title":         "Bo's tea party",
		"style":         "garden",
		"venue":         "party_hall",
		"capacity":      30,
		"minGuests":     3,
		"lengthSeconds": 600,
		"fillSeconds":   60,
		"invite":        "link",
		"cost":          200,
		"spendOp":       "event-fedcba9876543210",
	})
	eventOpenService(r.hub, body)
	invBody, _ := json.Marshal(map[string]any{"id": 99, "invite": "link", "status": "gathering"})
	eventInviteSendService(r.hub, invBody)

	// Advance fake clock past fill window (exact timer duration = 60s).
	r.fire(60 * time.Second)
	r.hub.mu.Lock()
	phase := hostEventsOf(r.hub).byID[99].Phase
	r.hub.mu.Unlock()
	if phase != "unfilled" {
		t.Fatalf("phase after fill timeout = %q, want unfilled", phase)
	}
}

func TestHostEventsCrownsMayhemAllowed(t *testing.T) {
	if crownsPrivate("PARTY_EV_AABBCCDDEEFF") {
		t.Fatal("PARTY_EV_ should be allowed for Crowns teleporter")
	}
	if mayhemPrivate("PARTY_EV_AABBCCDDEEFF") {
		t.Fatal("PARTY_EV_ should be allowed for Math Mayhem teleporter")
	}
	if !crownsPrivate("PARTY_1234567890ABCDEF") {
		t.Fatal("classic PARTY_ spaces must stay private for Crowns")
	}
}
