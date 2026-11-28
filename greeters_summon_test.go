package main

import (
	"testing"
	"time"
)

// main.js 3661, 3879: greeters summon each other in a greeting location, free.
func TestGreetersFreeSummonBetweenGreeters(t *testing.T) {
	r := newGreeterRig(t)
	newbie := r.player(1, "Nia", "")
	r.at(newbie, "GNEW", 500, -100)
	fay := r.ready(2, "Fay", "GA")
	tam := r.player(3, "Tam", "t")
	r.at(tam, "GB", 0, 0)
	nobody := r.player(4, "Ned", "")
	r.at(nobody, "GC", 0, 0)
	// Not outside a greeting location.
	r.do(fay, map[string]any{"t": "summon", "id": 3, "greeter": true})
	if ref := greeterOne(t, drain(fay), "summon_refused"); ref["text"] != "You can't summon them here." {
		t.Fatalf("refused %v", ref)
	}
	r.do(newbie, map[string]any{"t": "greeter_summon"})
	uid := greeterOne(t, drain(fay), "greeter_asked")["uid"].(string)
	r.do(fay, map[string]any{"t": "greeter_answer", "uid": uid, "accept": true})
	r.at(fay, "GNEW", 350, -100)
	drain(fay)
	drain(tam)
	r.now = r.now.Add(10 * time.Second)
	// Not a non-greeter.
	r.do(fay, map[string]any{"t": "summon", "id": 4, "greeter": true})
	greeterOne(t, drain(fay), "summon_refused")
	r.now = r.now.Add(10 * time.Second)
	r.do(fay, map[string]any{"t": "summon", "id": 3, "greeter": true})
	greeterOne(t, drain(fay), "summon_waiting")
	if asked := greeterOne(t, drain(tam), "summon_asked"); asked["greeter"] != true || asked["street"] != "GNEW" {
		t.Fatalf("asked %v", asked)
	}
	r.do(tam, map[string]any{"t": "summon_answer", "from": 2, "accept": true})
	if pay := greeterOne(t, drain(fay), "summon_pay"); pay["greeter"] != true {
		t.Fatalf("pay %v", pay)
	}
	r.do(fay, map[string]any{"t": "summon_paid", "id": 3, "ok": true})
	if gogo := greeterOne(t, drain(tam), "summon_go"); gogo["street"] != "GNEW" {
		t.Fatalf("go %v", gogo)
	}
}
