package main

// Log-only mode for join gates and new refusals (root R78, lane gate1210): a new gate can ship
// logging what it would refuse without refusing players, or an operator can put any named gate
// into log-only mode with -gate-log-only <names> (comma-separated, or "all"). Every existing gate
// enforces as before when the flag is empty.
//
// A new join gate registers with r.GateJoinNamed(name, logOnly, fn): with logOnly true (or name
// named in -gate-log-only), a refusal is noted in the process log at most once a streetGateLog
// per player with the count since the last line, and the join still goes through. Any non-join
// refusal can ask gateIsLogOnly(name) for the same flag.

import (
	"flag"
	"log"
	"strings"
	"testing"
)

var (
	gateLogOnlyFlag    = flag.String("gate-log-only", "", "comma-separated gate names that log what they would refuse without refusing (e.g. street, or all)")
	gateLogOnlyForTest string
)

// gateIsLogOnly reports whether gate `name` is in log-only mode by -gate-log-only (or gateLogOnlyForTest in tests).
func gateIsLogOnly(name string) bool {
	raw := *gateLogOnlyFlag
	if testing.Testing() {
		raw = gateLogOnlyForTest
	}
	if raw == "" {
		return false
	}
	want := strings.ToLower(strings.TrimSpace(name))
	for _, part := range strings.Split(raw, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		if p == "all" || (want != "" && p == want) {
			return true
		}
	}
	return false
}

// GateJoinNamed registers a named join gate. When logOnly is true (a new gate shipping in
// log-only mode by default) or -gate-log-only names it (or "all"), refusals are logged at most
// once a streetGateLog per player and the join still succeeds.
func (r *Registry) GateJoinNamed(name string, logOnly bool, fn func(cl *Client, street string) (ok bool, code, message string)) {
	notes := map[int64]*streetGateNote{}
	r.OnDisconnect(func(cl *Client) { delete(notes, cl.ID()) })
	r.GateJoin(func(cl *Client, street string) (bool, string, string) {
		ok, code, msg := fn(cl, street)
		if ok {
			return true, "", ""
		}
		if !logOnly && !gateIsLogOnly(name) {
			return false, code, msg
		}
		n := notes[cl.ID()]
		if n == nil {
			n = &streetGateNote{}
			notes[cl.ID()] = n
		}
		n.n++
		now := r.h.Now()
		if n.at.IsZero() || now.Sub(n.at) >= streetGateLog {
			if !testing.Testing() {
				log.Printf("gate %s (log-only): would refuse %d onto %s (%s: %s); %d since the last line", name, cl.ID(), street, code, msg, n.n)
			}
			n.at, n.n = now, 0
		}
		return true, "", ""
	})
}
