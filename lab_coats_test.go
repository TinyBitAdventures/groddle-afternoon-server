package main

import (
	"encoding/json"
	"testing"
)

// The Testers' Lab's lab coats (lab_coats.go): a tester is seen in one, and nobody else can be, however the look
// that names it is written; pieces made for a player go through untouched.
func TestLabCoatsAreForTesters(t *testing.T) {
	hub := NewHub(nil)
	see := hub.Connect(Claims{Sub: 1, Name: "Ada"})
	tess := hub.Connect(Claims{Sub: 2, Name: "Tess", Lab: true})
	pat := hub.Connect(Claims{Sub: 3, Name: "Pat"})
	hub.Handle(see, []byte(`{"t":"join","street":"GA1","x":0,"y":0}`))
	drain(see)
	worn := func(kind string) any {
		t.Helper()
		got := kinds(drain(see), kind)
		if len(got) != 1 {
			t.Fatalf("Ada should hear one %q, got %v", kind, got)
		}
		look := got[0]["look"]
		if p, ok := got[0]["player"].(map[string]any); ok {
			look = p["look"]
		}
		m, ok := look.(map[string]any)
		if !ok || m["v"] != 1.0 {
			t.Fatalf("the rest of the look should stay, got %v", look)
		}
		return m["made"]
	}
	hub.Handle(tess, []byte(`{"t":"join","street":"GA1","x":0,"y":0,"look":{"v":1,"made":1000000000001}}`))
	if got := worn("joined"); got != 1000000000001.0 {
		t.Errorf("a tester keeps the lab coat, got %v", got)
	}
	hub.Handle(pat, []byte(`{"t":"join","street":"GA1","x":0,"y":0,"look":{"v":1,"made":1000000000001}}`))
	if got := worn("joined"); got != nil {
		t.Errorf("a plain player joined in a lab coat: %v", got)
	}
	hub.Handle(pat, []byte(`{"t":"look","look":{"v":1,"made":5,"made":1.000000000002e12}}`))
	if got := worn("looked"); got != nil {
		t.Errorf("a plain player changed into a lab coat: %v", got)
	}
	for _, look := range []string{`{"v":1,"made":41}`, `{"v":1}`, `"odd"`, `{"v":1,"made":"x"}`} {
		if got := labCoatLook(pat, json.RawMessage(look)); string(got) != look {
			t.Errorf("%s should go through as it is, got %s", look, got)
		}
	}
}
