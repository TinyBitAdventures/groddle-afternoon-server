package main

import "testing"

// I699 (ours): the Big Toolbox holds 32 tools. Each bag class has its own slots (giftBagSlots), and a
// receiver's game that never said it reads more than 16 slots is not sent a bag with more.

func toolRows(n int) []map[string]any {
	rows := make([]map[string]any, n)
	for i := range rows {
		rows[i] = map[string]any{"c": "pick", "n": 1, "r": 40}
	}
	return rows
}

func bigGive(r *giftRig, cls string, n int) map[string]any {
	msg := bagGive("b4", toolRows(n)...)
	msg["item"] = map[string]any{"c": cls, "n": 1}
	return msg
}

func TestGiftBigToolboxGoesWithItsThirtyTwoTools(t *testing.T) {
	r := newGiftRig(t)
	r.m.table.Items["bag_toolbox_big"] = r.m.table.Items["bag_toolbox_red"] // the trade table's row, as build-realtime-trade writes it
	ada, bo := r.together()
	r.do(bo, map[string]any{"t": "gift_holds", "slots": 32})
	if got := drain(bo); len(got) != 0 {
		t.Fatalf("saying so answers nothing: %v", got)
	}
	r.do(ada, bigGive(r, "bag_toolbox_big", 32))
	r.settle()
	if len(r.site.calls) != 1 || len(r.site.calls[0].Gave.Items) != 33 {
		t.Fatalf("the box and 32 tools go to the site: %+v", r.site.calls)
	}
	if got := only(t, drain(bo), "gift_got"); len(got["bag"].([]any)) != 32 {
		t.Fatalf("Bo gets all 32: %v", got)
	}
	drain(ada)
	r.do(ada, bigGive(r, "bag_toolbox_big", 33))
	if g := only(t, drain(ada), "gift_given"); g["status"] != "refused" || g["text"] != giftTextBad {
		t.Fatalf("33 is no Big Toolbox: %v", g)
	}
	for cls, n := range map[string]int{"bag_toolbox_red": 17, "bag_bigger": 17, "bag_generic": 11} {
		r.do(ada, bigGive(r, cls, n))
		if g := only(t, drain(ada), "gift_given"); g["status"] != "refused" || g["text"] != giftTextBad {
			t.Fatalf("%s never holds %d: %v", cls, n, g)
		}
	}
}

func TestGiftBigToolboxWaitsForAnOlderGame(t *testing.T) {
	r := newGiftRig(t)
	r.m.table.Items["bag_toolbox_big"] = r.m.table.Items["bag_toolbox_red"]
	ada, bo := r.together()
	r.do(ada, bigGive(r, "bag_toolbox_big", 17))
	if g := only(t, drain(ada), "gift_given"); g["status"] != "refused" || g["text"] != giftTextBagOld || len(r.site.calls) != 0 {
		t.Fatalf("an older game would lose the 17th tool: %v", g)
	}
	r.do(ada, bigGive(r, "bag_toolbox_big", 16))
	r.settle()
	if g := only(t, drain(ada), "gift_given"); g["status"] != "settled" {
		t.Fatalf("16 it can read: %v", g)
	}
	// What a game says is forgotten with its connection, and nonsense changes nothing.
	r.do(bo, map[string]any{"t": "gift_holds", "slots": 32})
	r.do(bo, map[string]any{"t": "gift_holds", "slots": -4})
	if r.m.holdsOf(bo) != 32 {
		t.Fatalf("still 32: %d", r.m.holdsOf(bo))
	}
	r.hub.Disconnect(bo)
	if len(r.m.holds) != 0 {
		t.Fatalf("forgotten: %v", r.m.holds)
	}
}
