package main

// The restart notice (I823, Austin 2026-12-29: thirty seconds, part of the deploy). Glitch counted 60 down
// with a Shutdown timer and lines from GOD; a release here used to drop everyone with no word of why.
//
// deploy/install-remote.sh sends the running server SIGUSR1 (main.go), which only the host's root or the
// service's own user can do: nothing on the network starts it. Everyone in the game gets
//
//	{"t":"restart_notice","in":30}   the restart is that many seconds away (a game that connects meanwhile: what is left)
//	{"t":"restart_notice","in":0}    it was called off
//
// and from then on no new trade, race, Game of Crowns or Math Mayhem starts (restartHoldLocked). Challenges
// still looking for players are withdrawn, and a ticket's game still waiting for Click to Start is called off
// (I1605), their tickets given back; what is already running plays on. The
// server does not stop itself: the script restarts it when the time is up. When no restart comes
// (a deploy that failed), the hold ends by itself restartGrace later.
//
// /healthz answers "notice", the seconds a notice gives, and "restarting", the seconds left of one. The
// script signals only a server that answers "notice": one from before this would be ended by the signal.

import (
	"log"
	"math"
	"time"
)

const (
	restartIn    = 30 * time.Second
	restartGrace = 60 * time.Second

	restartHoldText = "The game is about to restart. Try again in a minute."
	restartOffText  = "The game is about to restart, so this one is off. You have your ticket back."
)

func init() { modules = append(modules, newRestartNotice) }

type restartNotice struct{ h *Hub }

func newRestartNotice(h *Hub) Module { return &restartNotice{h: h} }

func (m *restartNotice) Register(r *Registry) {
	r.OnConnect(func(cl *Client) {
		if s := m.h.restartLeftLocked(); s > 0 {
			m.h.SendLocked(cl, map[string]any{"t": "restart_notice", "in": s})
		}
	})
}

// OnRestart runs when a restart is announced, for a module to put away what cannot finish before it.
func (r *Registry) OnRestart(fn func()) { r.h.onRestart = append(r.h.onRestart, fn) }

// AnnounceRestart starts the notice. One already counting goes on as it is.
func (h *Hub) AnnounceRestart() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.restartLeftLocked() > 0 {
		return
	}
	at := h.now().Add(restartIn)
	h.restartAt = at
	log.Printf("realtime: a restart was announced to %d players, in %s", len(h.clients), restartIn)
	h.tellAllLocked(map[string]any{"t": "restart_notice", "in": int(restartIn / time.Second)})
	for _, fn := range h.onRestart {
		fn()
	}
	h.After(restartIn+restartGrace, func() {
		if h.restartAt != at {
			return
		}
		h.restartAt = time.Time{}
		log.Printf("realtime: no restart came; the notice is called off")
		h.tellAllLocked(map[string]any{"t": "restart_notice", "in": 0})
	})
}

// RestartLeft is how many seconds of a notice are left, 0 with none.
func (h *Hub) RestartLeft() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.restartLeftLocked()
}

func (h *Hub) restartLeftLocked() int {
	if h.restartAt.IsZero() {
		return 0
	}
	return max(0, int(math.Ceil(h.restartAt.Sub(h.now()).Seconds())))
}

// restartHoldLocked is why nothing new starts now, "" when it may: from the notice until the restart, or
// until the notice is called off.
func (h *Hub) restartHoldLocked() string {
	if h.restartAt.IsZero() {
		return ""
	}
	return restartHoldText
}

func (h *Hub) tellAllLocked(msg any) {
	for _, cl := range h.clients {
		h.queueLocked(cl, msg)
	}
}
