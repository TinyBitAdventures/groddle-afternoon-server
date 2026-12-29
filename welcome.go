package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// #2012 (Austin 2026-12-28 Option A): server-authoritative one-shot Global Chat welcome when a
// new player graduates from the tutorial (Gentle Island / Hechey Track). The site posts here on
// the save transition into newxp.status = done|skipped; we also deduplicate by player id in memory
// so retried HTTP calls never double-announce.
var welcomeGate struct {
	mu   sync.Mutex
	done map[int64]bool
}

func init() {
	welcomeGate.done = map[int64]bool{}
	serviceHandlers["global_welcome"] = globalWelcomeService
}

type globalWelcomeCall struct {
	Player int64  `json:"player"`
	Name   string `json:"name"`
}

func globalWelcomeService(h *Hub, body []byte) (int, any) {
	var c globalWelcomeCall
	if json.Unmarshal(body, &c) != nil || c.Player <= 0 {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		return http.StatusBadRequest, map[string]string{"status": "bad"}
	}
	if len([]rune(name)) > 64 {
		name = string([]rune(name)[:64])
	}
	welcomeGate.mu.Lock()
	if welcomeGate.done[c.Player] {
		welcomeGate.mu.Unlock()
		return http.StatusOK, map[string]string{"status": "again"}
	}
	welcomeGate.done[c.Player] = true
	welcomeGate.mu.Unlock()

	if h != nil {
		h.mu.Lock()
		ch, _ := h.ProvidedLocked("channels.self").(*channels)
		if ch != nil {
			ch.notice("global", fmt.Sprintf("Welcome to Ur, %s!", name))
		}
		h.mu.Unlock()
	}
	return http.StatusOK, map[string]string{"status": "sent"}
}
