package main

import "testing"

// #764: a class with obey_physics false (trade.json float: cubimals, furniture, machines, letter
// blocks) stays where it is dropped, mid-air included, so it goes in at the dropper's feet as Glitch's
// takeable_drop put it (takeable.js 164-167, the server's own pc.x, pc.y-20): one sent further across
// or higher than dropFloatNear is put at the feet; a class that falls keeps the wider dropPlaceNear.
func TestAFloatingDropHangsAtTheDroppersFeetAndNowhereElse(t *testing.T) {
	if !newDropRig(t).m.table.Items["npc_cubimal_fox"].Float || newDropRig(t).m.table.Items["apple"].Float {
		t.Fatal("trade.json: a Fox Cubimal floats (obey_physics false), an apple falls")
	}
	cases := []struct {
		name   string
		c      string
		x, y   float64
		wx, wy int
	}{
		{"mid-jump, at the feet 20 px up", "npc_cubimal_fox", 1000, -120, 1000, -120},
		{"on the ground, a step ahead", "npc_cubimal_fox", 1072, -100, 1072, -100},
		{"fallen to a line under the feet", "npc_cubimal_fox", 1050, 150, 1050, 150},
		{"250 px over the feet: put at the feet", "npc_cubimal_fox", 1000, -350, 1000, -120},
		{"250 px across: put at the feet", "npc_cubimal_fox", 1250, -100, 1000, -120},
		{"an apple 250 px up still goes where it was sent (it falls)", "apple", 1000, -350, 1000, -350},
	}
	for _, c := range cases {
		r := newDropRig(t)
		ada, _, _ := r.trio() // Ada's feet at 1000, -100
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": c.c, "n": 1}, "x": c.x, "y": c.y})
		r.settle()
		if len(r.site.drops) != 1 {
			t.Fatalf("%s: one drop, got %v", c.name, r.site.drops)
		}
		if d := r.site.drops[0]; d.X != c.wx || d.Y != c.wy {
			t.Errorf("%s: at %d,%d, want %d,%d", c.name, d.X, d.Y, c.wx, c.wy)
		}
	}
}
