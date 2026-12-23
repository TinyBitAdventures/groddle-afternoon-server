package main

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestAppearOfflineHidesFromKnockSummonAndStaleTickets1761(t *testing.T) {
	// 1. Stale ticket minted before presence_hide must not overwrite newer Appear offline state
	now := time.Unix(1_700_000_100, 0)
	h := NewHub(func() time.Time { return now })
	h.afterFunc = func(d time.Duration, fn func()) func() bool { return func() bool { return false } }

	offTrue := true
	body, _ := json.Marshal(map[string]any{"player": 10, "off": offTrue})
	code, _ := presenceHideService(h, body)
	if code != http.StatusOK {
		t.Fatalf("presenceHideService returned %d", code)
	}

	stale := h.Connect(Claims{Sub: 10, Name: "HiddenOwner", Off: false, Iat: now.Unix() - 10})
	defer h.Disconnect(stale)
	var hello map[string]any
	select {
	case b := <-stale.send:
		_ = json.Unmarshal(b, &hello)
	default:
		t.Fatalf("expected hello frame")
	}
	if hello["t"] != "hello" || hello["off"] != true {
		t.Fatalf("expected stale ticket to keep off=true, got %v", hello)
	}
	h.mu.Lock()
	if !h.OffLocked(10) {
		h.mu.Unlock()
		t.Fatalf("expected hub OffLocked(10)=true after stale ticket")
	}
	h.mu.Unlock()

	// 2. Summoning a hidden player must report offline
	sr := newSummonRig(t)
	hidden := sr.hub.Connect(Claims{Sub: 10, Name: "Hidden", Off: true, Iat: sr.now.Unix()})
	defer sr.hub.Disconnect(hidden)
	sr.at(hidden, "GLI123", 100, 500)
	caller := sr.hub.Connect(Claims{Sub: 20, Name: "Caller", Iat: sr.now.Unix()})
	defer sr.hub.Disconnect(caller)
	sr.at(caller, "GLI999", 100, 500)
	sr.hub.mu.Lock()
	to, why, _ := sr.s.target(caller, 10)
	sr.hub.mu.Unlock()
	if to != nil || why != "offline" {
		t.Fatalf("expected summon target for appear-offline player to be offline, got to=%v why=%q", to, why)
	}

	// 3. Knocking on a hidden owner's door must report offline, not away
	hr := newHomesRig(t)
	owner := hr.hub.Connect(Claims{Sub: 10, Name: "HiddenOwner", Off: true, Iat: hr.now.Unix()})
	defer hr.hub.Disconnect(owner)
	vis := hr.hub.Connect(Claims{Sub: 20, Name: "Visitor", Iat: hr.now.Unix()})
	defer hr.hub.Disconnect(vis)
	hr.pass(vis, 10, "HiddenOwner", false)
	hr.atDoor(vis, 10)
	hr.join(owner, "GA5101HF7F429V5")
	drain(owner)
	drain(vis)
	hr.do(vis, map[string]any{"t": "home_knock", "owner": 10})
	if f := only(t, drain(vis), "home_refused"); f["why"] != "offline" {
		t.Fatalf("expected knock on appear-offline owner to be refused as offline, got %v", f)
	}
}
