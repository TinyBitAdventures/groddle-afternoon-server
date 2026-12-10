package main

import "testing"

func withGateLogOnly(t *testing.T, v string) {
	t.Helper()
	saved := gateLogOnlyForTest
	gateLogOnlyForTest = v
	t.Cleanup(func() { gateLogOnlyForTest = saved })
}

func TestGateIsLogOnly(t *testing.T) {
	withGateLogOnly(t, "")
	if gateIsLogOnly("street") || gateIsLogOnly("other") {
		t.Fatal("empty flag should not put any gate in log-only mode")
	}
	withGateLogOnly(t, "street, newgate ")
	if !gateIsLogOnly("street") || !gateIsLogOnly("STREET") || !gateIsLogOnly("newgate") {
		t.Fatal("named gates should match case-insensitively")
	}
	if gateIsLogOnly("other") {
		t.Fatal("unnamed gate should still enforce")
	}
	withGateLogOnly(t, "all")
	if !gateIsLogOnly("street") || !gateIsLogOnly("anything") {
		t.Fatal("all should put every gate in log-only mode")
	}
}

func TestStreetGateLogOnlyModeLetsJoinsThrough(t *testing.T) {
	withGateLogOnly(t, "street")
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	for _, s := range []string{gateTemplate, gateQuest, "GNOTASTREET0001"} {
		if gateRefused(t, r, ada, s) {
			t.Fatalf("log-only street gate still refused %s", s)
		}
	}
	// Rate-limited note is still recorded when logOnly is on.
	g := &streetGate{h: r.hub, on: true, logOnly: true, logged: map[int64]*streetGateNote{}}
	for i := 0; i < 3; i++ {
		if ok, _, _ := g.gate(ada, gateTemplate); !ok {
			t.Fatal("logOnly gate must return ok=true")
		}
	}
	if n := g.logged[1]; n == nil || n.n != 2 || !n.at.Equal(r.now) {
		t.Fatalf("logOnly gate should still record notes at a low rate: %+v", n)
	}
}

func TestStreetGateDefaultStillEnforces(t *testing.T) {
	withGateLogOnly(t, "other")
	r := newGateRig(t)
	ada := r.connect(1, "Ada")
	r.join(ada, gateNormal)
	if !gateRefused(t, r, ada, gateTemplate) {
		t.Fatal("street gate must enforce when not listed in -gate-log-only")
	}
}

type testNamedGateMod struct {
	name    string
	logOnly bool
	refuse  string
	seen    int
}

func (m *testNamedGateMod) Register(r *Registry) {
	r.GateJoinNamed(m.name, m.logOnly, func(cl *Client, street string) (bool, string, string) {
		if street == m.refuse {
			m.seen++
			return false, "test_gate", "Refused by test gate."
		}
		return true, "", ""
	})
}

func TestGateJoinNamedLogOnlyAndEnforcing(t *testing.T) {
	// New gate shipped log-only by default (logOnly=true): logs what it would refuse, lets join through.
	withGateLogOnly(t, "")
	mod := &testNamedGateMod{name: "trial", logOnly: true, refuse: gateTemplate}
	r := newSpaceRig(t, func(h *Hub) Module { return mod })
	ada := r.connect(1, "Ada")
	r.join(ada, gateNormal)
	drain(ada)
	r.join(ada, gateTemplate)
	if ada.Street() != gateTemplate || mod.seen != 1 {
		t.Fatalf("logOnly=true gate should allow join and still check: street=%q seen=%d", ada.Street(), mod.seen)
	}
	if errs := kinds(drain(ada), "error"); len(errs) > 0 {
		t.Fatalf("logOnly=true gate sent error frame: %v", errs)
	}

	// Enforcing gate (logOnly=false): refuses when not listed, allows when listed in -gate-log-only.
	mod2 := &testNamedGateMod{name: "trial", logOnly: false, refuse: gateTemplate}
	r2 := newSpaceRig(t, func(h *Hub) Module { return mod2 })
	bo := r2.connect(2, "Bo")
	r2.join(bo, gateNormal)
	drain(bo)
	r2.join(bo, gateTemplate)
	if bo.Street() != gateNormal {
		t.Fatalf("enforcing gate let Bo onto %q", bo.Street())
	}
	if errs := kinds(drain(bo), "error"); len(errs) != 1 || errs[0]["code"] != "test_gate" {
		t.Fatalf("expected test_gate error, got %v", errs)
	}

	// Flip the same enforcing gate to log-only via -gate-log-only.
	withGateLogOnly(t, "trial")
	r2.join(bo, gateTemplate)
	if bo.Street() != gateTemplate {
		t.Fatalf("gate listed in -gate-log-only should allow join, street=%q", bo.Street())
	}
	if errs := kinds(drain(bo), "error"); len(errs) > 0 {
		t.Fatalf("gate listed in -gate-log-only sent error frame: %v", errs)
	}
}
