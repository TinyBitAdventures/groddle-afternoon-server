package main

import (
	"testing"
	"time"
)

type fakeBogSacLedger struct {
	held  map[int64]int
	calls []string
}

func (l *fakeBogSacLedger) use(op string, id int64, class string, n int) ledgerAnswer {
	l.calls = append(l.calls, class)
	if class != useBogSacPowder || n != 0 || l.held[id] < 1 {
		return ledgerAnswer{Status: "refused"}
	}
	l.held[id]--
	left := l.held[id]
	return ledgerAnswer{Status: "settled", Left: &left, Spent: left == 0}
}

func (l *fakeBogSacLedger) has(id int64, classes []string) (map[string]bool, bool) {
	out := map[string]bool{}
	for _, c := range classes {
		out[c] = true
	}
	return out, true
}

func bogSacTestWorld() *objWorld {
	return &objWorld{
		rules: sharedWorld.rules,
		streets: map[string]map[string]*objSpot{
			"BOG_STREET": {
				"node:mortar_barnacle:0": {id: "node:mortar_barnacle:0", kind: "node", class: "mortar_barnacle", x: 200, y: 500},
				"node:jellisac:0":        {id: "node:jellisac:0", kind: "node", class: "jellisac", x: 300, y: 500},
			},
			"EMPTY_STREET": {
				"node:dirt_pile:0": {id: "node:dirt_pile:0", kind: "node", class: "dirt_pile", x: 200, y: 500},
			},
		},
	}
}

func TestBogSacPowderMechanics(t *testing.T) {
	r := newObjRig(t)
	r.mod.w = bogSacTestWorld()
	led := &fakeBogSacLedger{held: map[int64]int{1: 3, 2: 2}}
	r.mod.uses.ledger = led
	r.mod.uses.spawn = func(fn func()) { fn() }

	// 1. Street with no barnacles or jellisacs refuses without touching the ledger.
	emptyPlayer := r.player(1, "Ada", "EMPTY_STREET", 200, 500)
	r.send(emptyPlayer, map[string]any{"t": "obj_bog_sac", "req": 1})
	if no := r.only(emptyPlayer, "obj_no"); no["code"] != "no_targets" {
		t.Fatalf("empty street answered %v", no)
	}
	if len(led.calls) != 0 || led.held[1] != 3 {
		t.Fatalf("empty street touched ledger: calls=%v held=%d", led.calls, led.held[1])
	}

	// 2. Street with barnacles & jellisacs consumes 1 powder, broadcasts to bystander, grants 3x yield.
	a := r.player(1, "Ada", "BOG_STREET", 200, 500)
	b := r.player(2, "Bo", "BOG_STREET", 300, 500)
	r.send(a, map[string]any{"t": "obj_bog_sac", "req": 2})
	r.advance(0)
	used := r.only(a, "obj_bog_sac_used")
	if used["c"] != useBogSacPowder || num(used["left"]) != float64(bogSacDuration.Milliseconds()) {
		t.Fatalf("unexpected obj_bog_sac_used: %v", used)
	}
	if led.held[1] != 2 {
		t.Fatalf("expected 1 powder consumed, held=%d", led.held[1])
	}
	bcast := r.only(b, "obj_bog_sac")
	if bcast["street"] != "BOG_STREET" || bcast["name"] != "Ada" || num(bcast["left"]) != float64(bogSacDuration.Milliseconds()) {
		t.Fatalf("unexpected broadcast to Bo: %v", bcast)
	}

	// Late arrival receives bogSac in obj_sync snapshot.
	c := r.player(3, "Cy", "BOG_STREET", 250, 500)
	r.send(c, map[string]any{"t": "obj_sync"})
	snap := r.only(c, "objs")
	bs, ok := snap["bogSac"].(map[string]any)
	if !ok || num(bs["left"]) <= 0 {
		t.Fatalf("expected bogSac in snapshot, got %v", snap["bogSac"])
	}

	// Harvesting mortar_barnacle and jellisac during window grants bogSacMult: 3.
	r.act(a, 10, "node:mortar_barnacle:0", "scrape", nil)
	r.advance(0)
	if okMsg := r.only(a, "obj_ok"); num(okMsg["bogSacMult"]) != 3 {
		t.Fatalf("expected bogSacMult 3 on barnacle, got %v", okMsg)
	}
	r.act(b, 11, "node:jellisac:0", "scoop", nil)
	r.advance(0)
	if okMsg := r.only(b, "obj_ok"); num(okMsg["bogSacMult"]) != 3 {
		t.Fatalf("expected bogSacMult 3 on jellisac, got %v", okMsg)
	}

	// 3. Second use on same street same UTC day is refused without touching the ledger.
	r.send(b, map[string]any{"t": "obj_bog_sac", "req": 12})
	if no := r.only(b, "obj_no"); no["code"] != "already_today" || no["message"] != bogSacTextAlreadyToday {
		t.Fatalf("second use answered %v", no)
	}
	if led.held[2] != 2 {
		t.Fatalf("second use consumed Bo's powder: held=%d", led.held[2])
	}

	// 4. After 15 minutes expire (stepped so regrow timers tick back to ready), yields return to 1x,
	//    and same-day reuse is still refused.
	for i := 0; i < 4; i++ {
		r.advance(4 * time.Minute)
	}
	r.drain(a)
	r.drain(b)
	r.act(a, 13, "node:mortar_barnacle:0", "scrape", nil)
	r.advance(0)
	if okMsg := r.only(a, "obj_ok"); okMsg["bogSacMult"] != nil {
		t.Fatalf("expected 1x after expiry, got bogSacMult=%v", okMsg["bogSacMult"])
	}
	r.send(b, map[string]any{"t": "obj_bog_sac", "req": 14})
	if no := r.only(b, "obj_no"); no["code"] != "already_today" {
		t.Fatalf("expected same-day refusal after expiry, got %v", no)
	}

	// 5. Next UTC day allows dusting again.
	r.advance(24 * time.Hour)
	r.drain(a)
	r.drain(b)
	r.send(b, map[string]any{"t": "obj_bog_sac", "req": 15})
	r.advance(0)
	if used2 := r.only(b, "obj_bog_sac_used"); used2["c"] != useBogSacPowder {
		t.Fatalf("expected next-day dust to succeed, got %v", used2)
	}
	if led.held[2] != 1 {
		t.Fatalf("expected Bo's powder consumed next day, held=%d", led.held[2])
	}
}

func TestBogSacPowderRefusesWithoutLedgerItem(t *testing.T) {
	r := newObjRig(t)
	r.mod.w = bogSacTestWorld()
	led := &fakeBogSacLedger{held: map[int64]int{1: 0}}
	r.mod.uses.ledger = led
	r.mod.uses.spawn = func(fn func()) { fn() }

	a := r.player(1, "Ada", "BOG_STREET", 200, 500)
	r.send(a, map[string]any{"t": "obj_bog_sac", "req": 1})
	r.advance(0)
	if no := r.only(a, "obj_no"); no["code"] != "no_item" {
		t.Fatalf("expected no_item refusal, got %v", no)
	}
	if r.mod.bogSacActive("BOG_STREET") {
		t.Fatalf("buff should not activate on ledger refusal")
	}
}
