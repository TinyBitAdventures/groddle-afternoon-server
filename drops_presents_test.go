package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Austin 2026-12-25 ("build the presents so anyone can find them", from #1828): a wrapped Gift Box set down on a
// public street lies there for whoever finds it, still wrapped (bag_gift_box_wrapped.js verbs.drop 174-193,
// verbs.pickup 78-98). Nobody hears who left it or what is inside; the finder gets both box and contents.

// presentFrameOf is the one frame of a kind among those a player got.
func presentFrameOf(t *testing.T, got []map[string]any, kind string) map[string]any {
	t.Helper()
	var out map[string]any
	for _, f := range got {
		if f["t"] == kind {
			if out != nil {
				t.Fatalf("two %s: %v", kind, got)
			}
			out = f
		}
	}
	if out == nil {
		t.Fatalf("no %s: %v", kind, got)
	}
	return out
}

func presentFrame(ref string, box []map[string]any) map[string]any {
	return map[string]any{"t": "ground_drop", "ref": ref, "item": map[string]any{"c": giftWrappedClass, "n": 1}, "box": box, "boxRef": "w2", "x": 1050, "y": -120}
}

func appleBox() []map[string]any {
	return []map[string]any{{"c": "apple", "n": 3}, {"c": "plank", "n": 2}}
}

func TestAPresentOnTheStreetIsForWhoeverFindsIt(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	drain(ada)
	drain(bo)
	r.do(ada, presentFrame("d1", appleBox()))
	r.settle()
	if len(r.site.drops) != 1 {
		t.Fatalf("the site is asked once: %v", r.site.drops)
	}
	call := r.site.drops[0]
	if call.Ref != "w2" || len(call.Box) != 2 || call.Box[0].C != "apple" || call.Box[0].N != 3 {
		t.Fatalf("the site hears what is inside: %+v", call)
	}
	added := only(t, drain(bo), "ground_added")
	raw, _ := json.Marshal(added)
	for _, secret := range []string{"apple", "plank", "Ada", `"by"`} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("Bo hears %q: %s", secret, raw)
		}
	}
	raw, _ = json.Marshal(r.m.stateMsg(dropStreet))
	if strings.Contains(string(raw), "apple") || strings.Contains(string(raw), "Ada") || !strings.Contains(string(raw), `"presents":true`) {
		t.Fatalf("the street's list says too much, or not that presents go down here: %s", raw)
	}
	r.move(ada, 2400, -100)
	drain(ada)
	drain(bo)
	// A game from before presents would lose what is inside.
	r.do(bo, map[string]any{"t": "ground_pickup", "id": call.Op})
	if f := only(t, drain(bo), "ground_taken"); f["why"] != "old" || len(r.site.takes) != 0 {
		t.Fatalf("an old game's pickup: %v", f)
	}
	r.site.box = call.Box
	r.do(bo, map[string]any{"t": "ground_pickup", "id": call.Op, "box": true})
	r.settle()
	raw, _ = json.Marshal(presentFrameOf(t, drain(bo), "ground_taken"))
	if !strings.Contains(string(raw), `"apple"`) || !strings.Contains(string(raw), `"settled"`) || strings.Contains(string(raw), "Ada") {
		t.Fatalf("Bo gets the box with what is in it, and not whose it was: %s", raw)
	}
	raw, _ = json.Marshal(drain(ada))
	if strings.Contains(string(raw), "apple") {
		t.Fatalf("the street hears what was inside: %s", raw)
	}
}

func TestAPresentNobodyFindsGoesHomeWithWhatIsInIt(t *testing.T) {
	r := newDropRig(t)
	ada, bo, _ := r.trio()
	r.do(ada, presentFrame("d1", appleBox()))
	r.settle()
	r.site.box = r.site.drops[0].Box
	drain(ada)
	drain(bo)
	r.now = r.now.Add(dropKeep + time.Minute)
	r.m.sweep()
	r.settle()
	raw, _ := json.Marshal(presentFrameOf(t, drain(ada), "ground_back"))
	if !strings.Contains(string(raw), `"apple"`) || r.site.takes[0] != r.site.drops[0].Op+":7:return" {
		t.Fatalf("it comes back whole: %s %v", raw, r.site.takes)
	}
	if raw, _ = json.Marshal(drain(bo)); strings.Contains(string(raw), "Ada") || strings.Contains(string(raw), "apple") {
		t.Fatalf("the street hears whose it was: %s", raw)
	}
}

func TestWhatIsNoPresentIsRefused(t *testing.T) {
	r := newDropRig(t)
	ada, _, _ := r.trio()
	for name, box := range map[string][]map[string]any{
		"empty":    {},
		"four":     {{"c": "apple", "n": 1}, {"c": "plank", "n": 1}, {"c": "banana", "n": 1}, {"c": "carrot", "n": 1}},
		"twice":    {{"c": "apple", "n": 1}, {"c": "apple", "n": 1}},
		"a bag":    {{"c": "bag_generic", "n": 1}},
		"a box":    {{"c": giftWrappedClass, "n": 1}},
		"a note":   {{"c": noteClass, "n": 1}},
		"rare":     {{"c": "stoot_barfield_pullstring_doll", "n": 1}},
		"too many": {{"c": "apple", "n": 9999}},
		"none":     {{"c": "apple", "n": 0}},
		"unknown":  {{"c": "no_such_thing", "n": 1}},
	} {
		r.now = r.now.Add(10 * time.Second)
		drain(ada)
		r.do(ada, presentFrame("d1", box))
		if f := only(t, drain(ada), "ground_dropped"); f["status"] != "refused" || f["why"] != "type" {
			t.Fatalf("%s: %v", name, f)
		}
	}
	if len(r.pending) != 0 || len(r.site.drops) != 0 {
		t.Fatalf("the site hears nothing: %v", r.site.drops)
	}
	// At a home it stays its owner's.
	r.now = r.now.Add(10 * time.Second)
	r.at(ada, "HOME_7", 500, -100)
	drain(ada)
	r.do(ada, presentFrame("d2", appleBox()))
	if f := only(t, drain(ada), "ground_dropped"); f["why"] != "private" {
		t.Fatalf("at home: %v", f)
	}
}
