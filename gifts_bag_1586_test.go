package main

import (
	"encoding/json"
	"testing"
)

// #1586: a bag given whole with what it holds (takeable.js 276 addItemStack(this)), refused when
// anything inside is soulbound (takeable_give_conditions 225-233). The site moves it all or nothing.

func bagGive(key string, slots ...map[string]any) map[string]any {
	bag := make([]any, len(slots))
	for i, s := range slots {
		bag[i] = s
	}
	return map[string]any{"t": "gift_give", "to": 9, "ref": "gbag1", "item": map[string]any{"c": "bag_bigger_green", "n": 1}, "bag": bag, "bagKey": key}
}

func TestGiftBagGoesWholeToTheSiteAndBothPlayers(t *testing.T) {
	r := newGiftRig(t)
	ada, bo := r.together()
	r.do(ada, bagGive("g1", map[string]any{"c": "cherry", "n": 5}, map[string]any{"c": "apple", "n": 3}, map[string]any{"c": "pick", "n": 1, "r": 999999}, map[string]any{"c": "cherry", "n": 2}))
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %v", r.site.calls)
	}
	c := r.site.calls[0]
	if c.Box || c.Note != nil || c.Bag == nil || c.Bag.Key != "g1" || len(c.Gave.Items) != 5 || c.Gave.Items[0].C != "bag_bigger_green" || c.Gave.Items[0].N != 1 {
		t.Fatalf("the bag first, then each slot: %+v %+v", c, c.Bag)
	}
	if c.Gave.Items[1].C != "cherry" || c.Gave.Items[4].C != "cherry" || c.Gave.Items[4].N != 2 {
		t.Fatalf("a class may fill two slots: %+v", c.Gave.Items)
	}
	if p := c.Gave.Items[3].R; p == nil || *p != r.m.table.Items["pick"].Pts {
		t.Fatalf("a tool's points are clamped: %v", c.Gave.Items[3].R)
	}
	// The site is asked with the bag named.
	body, _ := json.Marshal(map[string]any{"bag": c.Bag})
	if string(body) != `{"bag":{"key":"g1"}}` {
		t.Fatalf("the site's bag: %s", body)
	}
	g := only(t, drain(ada), "gift_given")
	if g["status"] != "settled" || g["bagKey"] != "g1" || len(g["bag"].([]any)) != 4 || g["item"].(map[string]any)["c"] != "bag_bigger_green" || g["box"] != nil {
		t.Fatalf("Ada hears the bag went: %v", g)
	}
	got := only(t, drain(bo), "gift_got")
	if got["item"].(map[string]any)["c"] != "bag_bigger_green" || len(got["bag"].([]any)) != 4 || got["bagKey"] != nil {
		t.Fatalf("Bo gets the bag with its slots (never the giver's key): %v", got)
	}
	// A plain give says nothing of a bag.
	r.do(ada, map[string]any{"t": "gift_give", "to": 9, "item": map[string]any{"c": "bag_bigger_green", "n": 1}})
	r.settle()
	if r.site.calls[1].Bag != nil {
		t.Fatalf("an empty bag goes by its count: %+v", r.site.calls[1])
	}
	if g := only(t, drain(ada), "gift_given"); g["bag"] != nil {
		t.Fatalf("no bag field: %v", g)
	}
}

func TestGiftBagRefusesWhatCantGo(t *testing.T) {
	r := newGiftRig(t)
	ada, _ := r.together()
	soul := ""
	for c, why := range r.m.table.Untradeable {
		if why == "soulbound" {
			soul = c
			break
		}
	}
	if soul == "" {
		t.Fatal("the table lists a soulbound class")
	}
	cherry := map[string]any{"c": "cherry", "n": 1}
	many := make([]map[string]any, giftBagSlots["bag_bigger_green"]+1)
	for i := range many {
		many[i] = cherry
	}
	for _, c := range []struct {
		name string
		msg  map[string]any
		why  string
		text string
	}{
		{"soulbound inside, whatever else", bagGive("g1", map[string]any{"c": "no_such_thing", "n": 1}, map[string]any{"c": soul, "n": 1}), "bag", giftTextBagLocked},
		{"a bag inside a bag", bagGive("g1", cherry, map[string]any{"c": "bag_generic", "n": 1}), "bag", giftTextBagCant},
		{"a Gift Box inside", bagGive("g1", map[string]any{"c": "bag_gift_box_wrapped", "n": 1}), "bag", giftTextBagCant},
		{"furniture inside", bagGive("g1", map[string]any{"c": "furniture_chair", "n": 1}), "bag", giftTextBagCant},
		{"a note inside", bagGive("g1", map[string]any{"c": "note", "n": 1}), "bag", giftTextBagNote},
		{"no_trade inside", bagGive("g1", map[string]any{"c": "bag_moving_box", "n": 1}), "bag", giftTextBagCant},
		{"unknown inside", bagGive("g1", map[string]any{"c": "no_such_thing", "n": 1}), "bag", giftTextBagCant},
		{"a negative count", bagGive("g1", map[string]any{"c": "cherry", "n": -5}), "bag", giftTextTooMany},
		{"a zero count", bagGive("g1", map[string]any{"c": "cherry", "n": 0}), "bag", giftTextTooMany},
		{"a huge count", bagGive("g1", map[string]any{"c": "cherry", "n": 1 << 40}), "bag", giftTextTooMany},
		{"too many slots", bagGive("g1", many...), "bad", giftTextBad},
		{"nothing inside", bagGive("g1"), "bad", giftTextBad},
		{"no key", bagGive("", cherry), "bad", giftTextBad},
		{"the pack's key", bagGive("pack", cherry), "bad", giftTextBad},
		{"a bad key", bagGive("g1/../x", cherry), "bad", giftTextBad},
		{"two bags", func() map[string]any {
			m := bagGive("g1", cherry)
			m["item"] = map[string]any{"c": "bag_bigger_green", "n": 2}
			return m
		}(), "bad", giftTextBad},
		{"not a pack bag", func() map[string]any {
			m := bagGive("g1", cherry)
			m["item"] = map[string]any{"c": "bag_gift_box", "n": 1}
			return m
		}(), "bad", giftTextBad},
		{"furniture as the bag", func() map[string]any {
			m := bagGive("g1", cherry)
			m["item"] = map[string]any{"c": "bag_furniture_cabinet", "n": 1}
			return m
		}(), "bad", giftTextBad},
		{"a bag and a box", func() map[string]any {
			m := bagGive("g1", cherry)
			m["box"] = []any{cherry}
			return m
		}(), "bad", giftTextBad},
		{"a bag and a note", func() map[string]any {
			m := bagGive("g1", cherry)
			m["note"] = map[string]any{"title": "x"}
			return m
		}(), "bad", giftTextBad},
		{"a box and a bag", map[string]any{"t": "gift_give", "to": 9, "box": []any{cherry}, "bag": []any{cherry}, "bagKey": "g1"}, "bad", giftTextBad},
	} {
		r.do(ada, c.msg)
		f := only(t, drain(ada), "gift_given")
		if f["status"] != "refused" || f["why"] != c.why || f["text"] != c.text {
			t.Fatalf("%s: %v", c.name, f)
		}
	}
	if len(r.site.calls) != 0 || len(r.pending) != 0 {
		t.Fatalf("the site is never asked: %v", r.site.calls)
	}
}

func TestGiftBagOneAtATimeAndOnlyOnceSettled(t *testing.T) {
	r := newGiftRig(t)
	ada, bo := r.together()
	// Double send: the second waits for the first, the site is asked once.
	r.do(ada, bagGive("g1", map[string]any{"c": "cherry", "n": 5}))
	r.do(ada, bagGive("g1", map[string]any{"c": "cherry", "n": 5}))
	if f := only(t, drain(ada), "gift_given"); f["why"] != "busy" {
		t.Fatalf("busy: %v", f)
	}
	r.settle()
	if len(r.site.calls) != 1 {
		t.Fatalf("one call: %d", len(r.site.calls))
	}
	only(t, drain(ada), "gift_given")
	only(t, drain(bo), "gift_got")
	// The site refuses (the giver lacks something inside): nothing reaches Bo.
	r.site.answer = giftAnswer{Status: "refused", Why: "short", Text: giftTextTooMany}
	r.do(ada, bagGive("g1", map[string]any{"c": "cherry", "n": 5}))
	r.settle()
	if f := only(t, drain(ada), "gift_given"); f["status"] != "refused" || f["bagKey"] != "g1" {
		t.Fatalf("refused, the bag named so the giver's game keeps it: %v", f)
	}
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("Bo hears nothing: %v", got)
	}
	// The receiver offline: refused before the site is asked.
	r.site.answer = giftAnswer{Status: "settled", Level: 4}
	r.hub.Disconnect(bo)
	drain(ada)
	r.do(ada, bagGive("g1", map[string]any{"c": "cherry", "n": 5}))
	if f := only(t, drain(ada), "gift_given"); f["why"] != "offline" {
		t.Fatalf("offline: %v", f)
	}
	if len(r.site.calls) != 2 {
		t.Fatalf("not asked for an offline receiver: %d", len(r.site.calls))
	}
}
