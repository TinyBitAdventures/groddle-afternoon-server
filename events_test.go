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

// H7: event_sync privacy, invite-code omission for non-keepers, link-only gate/enter/coming
// enforcement, streetgate PARTY_EV_ support, and immediate eviction on handleKick and finish.
func TestHostEventsPrivacyInviteCodeAndEviction(t *testing.T) {
	eventsFileForTest = "off"
	defer func() { eventsFileForTest = "" }()
	savedGate := streetGateForTest
	streetGateForTest = true
	defer func() { streetGateForTest = savedGate }()

	r := newSpaceRig(t, newStreetGate, newHostEvents)
	host := r.connect(1, "Flask")
	g1 := r.connect(2, "Amp")
	g2 := r.connect(3, "Lily")
	stranger := r.connect(4, "Nosy")
	adm := r.hub.Connect(Claims{Sub: 5, Name: "Admin", Adm: true})
	drain(adm)

	const street = "PARTY_EV_0123456789AB"
	body, _ := json.Marshal(map[string]any{
		"id":            77,
		"code":          "SECRET77",
		"street":        street,
		"hostId":        1,
		"hostName":      "Flask",
		"kind":          "dance",
		"title":         "Private Disco",
		"style":         "disco",
		"venue":         "party_hall",
		"capacity":      30,
		"minGuests":     2,
		"lengthSeconds": 1800,
		"fillSeconds":   900,
		"invite":        "link",
		"cost":          500,
		"spendOp":       "event-1111222233334444",
	})
	if code, _ := eventOpenService(r.hub, body); code != http.StatusOK {
		t.Fatalf("eventOpenService status = %d", code)
	}
	drain(host)

	// During prep: non-keeper event_sync returns nothing; event_coming is rejected ("prep");
	// event_enter with the valid code is still rejected ("prep") and does not pre-admit.
	r.do(stranger, map[string]any{"t": "event_sync", "id": 77})
	if got := kinds(drain(stranger), "event_state"); len(got) != 0 {
		t.Fatalf("prep event_sync leaked to stranger: %v", got)
	}
	r.do(g1, map[string]any{"t": "event_coming", "id": 77, "on": true})
	if got := kinds(drain(g1), "event_refused"); len(got) != 1 || got[0]["why"] != "prep" {
		t.Fatalf("event_coming in prep: %v", got)
	}
	r.do(g1, map[string]any{"t": "event_enter", "id": 77, "code": "SECRET77"})
	if got := kinds(drain(g1), "event_refused"); len(got) != 1 || got[0]["why"] != "prep" {
		t.Fatalf("event_enter in prep: %v", got)
	}
	// Host and admin CAN sync in prep and DO see the invite code.
	r.do(host, map[string]any{"t": "event_sync", "id": 77})
	if got := kinds(drain(host), "event_state"); len(got) != 1 || got[0]["event"].(map[string]any)["code"] != "SECRET77" {
		t.Fatalf("host sync should include code: %v", got)
	}
	r.do(adm, map[string]any{"t": "event_sync", "id": 77})
	if got := kinds(drain(adm), "event_state"); len(got) != 1 || got[0]["event"].(map[string]any)["code"] != "SECRET77" {
		t.Fatalf("admin sync should include code: %v", got)
	}

	// Open for gathering (still link-only).
	invBody, _ := json.Marshal(map[string]any{"id": 77, "invite": "link", "status": "gathering"})
	if code, _ := eventInviteSendService(r.hub, invBody); code != http.StatusOK {
		t.Fatalf("eventInviteSendService status = %d", code)
	}
	drain(host)

	// Unadmitted stranger cannot sync, enter by ID without code, mark coming, or join street.
	r.do(stranger, map[string]any{"t": "event_sync", "id": 77})
	if got := kinds(drain(stranger), "event_state"); len(got) != 0 {
		t.Fatalf("link-only event_sync leaked to unadmitted stranger: %v", got)
	}
	r.do(stranger, map[string]any{"t": "event_enter", "id": 77})
	if got := kinds(drain(stranger), "event_refused"); len(got) != 1 || got[0]["why"] != "invite" {
		t.Fatalf("link-only event_enter without code: %v", got)
	}
	r.do(stranger, map[string]any{"t": "event_enter", "id": 77, "code": "WRONGCODE"})
	if got := kinds(drain(stranger), "event_refused"); len(got) != 1 || got[0]["why"] != "invite" {
		t.Fatalf("link-only event_enter with wrong code: %v", got)
	}
	r.do(stranger, map[string]any{"t": "event_coming", "id": 77, "on": true})
	if got := kinds(drain(stranger), "event_refused"); len(got) != 1 || got[0]["why"] != "invite" {
		t.Fatalf("link-only event_coming without admission: %v", got)
	}
	r.join(stranger, street)
	if stranger.Street() == street {
		t.Fatal("unadmitted stranger joined link-only PARTY_EV_ street")
	}
	drain(stranger)

	// g1 and g2 present the valid code -> admitted, receive event_state WITHOUT code, can join via streetgate.
	r.do(g1, map[string]any{"t": "event_enter", "code": "secret77"})
	if st := kinds(drain(g1), "event_state"); len(st) != 1 {
		t.Fatalf("admitted g1 event_state: %v", st)
	} else if _, hasCode := st[0]["event"].(map[string]any)["code"]; hasCode {
		t.Fatalf("guest event_state must omit code: %v", st[0]["event"])
	}
	r.do(g2, map[string]any{"t": "event_enter", "code": "SECRET77"})
	drain(g2)

	// Admitted g1 can join PARTY_EV_ through streetgate + events.gate and sync (still without code).
	r.join(g1, street)
	r.join(g2, street)
	if g1.Street() != street || g2.Street() != street {
		t.Fatalf("admitted guests failed to join %s: g1=%q g2=%q", street, g1.Street(), g2.Street())
	}
	drain(g1)
	drain(g2)
	r.do(g1, map[string]any{"t": "event_sync", "id": 77})
	if st := kinds(drain(g1), "event_state"); len(st) != 1 {
		t.Fatalf("admitted g1 sync: %v", st)
	} else if _, hasCode := st[0]["event"].(map[string]any)["code"]; hasCode {
		t.Fatalf("guest event_sync must omit code: %v", st[0]["event"])
	}

	// Host makes g2 cohost -> g2 now sees code on event_sync.
	r.do(host, map[string]any{"t": "event_cohost", "id": 77, "player": 3})
	drain(g2)
	r.do(g2, map[string]any{"t": "event_sync", "id": 77})
	if st := kinds(drain(g2), "event_state"); len(st) != 1 || st[0]["event"].(map[string]any)["code"] != "SECRET77" {
		t.Fatalf("cohost sync should include code: %v", st)
	}

	// Host kicks g1 -> g1 receives event_over ("kicked") AND is immediately evicted from ev.Street!
	r.do(host, map[string]any{"t": "event_kick", "id": 77, "player": 2})
	if over := kinds(drain(g1), "event_over"); len(over) != 1 || over[0]["why"] != "kicked" {
		t.Fatalf("kicked g1 event_over: %v", over)
	}
	if g1.Street() != "" {
		t.Fatalf("kicked g1 must be evicted from event street, got %q", g1.Street())
	}
	// Kicked g1 cannot sync or re-enter even with the code.
	r.do(g1, map[string]any{"t": "event_sync", "id": 77})
	if got := kinds(drain(g1), "event_state"); len(got) != 0 {
		t.Fatalf("kicked g1 must not receive event_sync: %v", got)
	}
	r.do(g1, map[string]any{"t": "event_enter", "code": "SECRET77"})
	if got := kinds(drain(g1), "event_refused"); len(got) != 1 || got[0]["why"] != "kicked" {
		t.Fatalf("kicked g1 re-enter: %v", got)
	}

	// Host ends the event -> g2 (still on ev.Street) receives event_over AND is evicted from ev.Street!
	r.join(host, street)
	drain(host)
	drain(g2)
	r.do(host, map[string]any{"t": "event_end", "id": 77})
	if over := kinds(drain(g2), "event_over"); len(over) != 1 || over[0]["why"] != "host_ended" {
		t.Fatalf("ended g2 event_over: %v", over)
	}
	if g2.Street() != "" || host.Street() != "" {
		t.Fatalf("finish must evict everyone from event street: g2=%q host=%q", g2.Street(), host.Street())
	}
}
