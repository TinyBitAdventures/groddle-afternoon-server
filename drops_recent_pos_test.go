package main

import (
	"testing"
	"time"
)

// #1367 (R31): a drop queued behind save/network latency while the player walks >300 px away
// settles where they stood when they dropped it (within posHistWindow on the same street), while
// bogus coordinates never visited, expired positions, and positions from another street still snap
// safely to the player's current feet.
func TestDropSettlesAtRecentPositionWhenPlayerWalksAway(t *testing.T) {
	t.Run("physics item dropped at (x0, y0) then player walks >300 px away", func(t *testing.T) {
		r := newDropRig(t)
		ada, _, _ := r.trio() // Ada starts at (1000, -100)
		// Walk >600 px away across several moves (well outside dropPlaceNear = 300).
		r.move(ada, 1200, -100)
		r.move(ada, 1450, -100)
		r.move(ada, 1700, -100)
		// Delayed ground_drop arrives for where Ada stood at (1000, -100).
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 2}, "x": 1000.0, "y": -120.0})
		r.settle()
		if len(r.site.drops) != 1 {
			t.Fatalf("expected 1 drop, got %d", len(r.site.drops))
		}
		if d := r.site.drops[0]; d.X != 1000 || d.Y != -120 {
			t.Errorf("got drop at (%d,%d), want (1000,-120)", d.X, d.Y)
		}
	})

	t.Run("floating item respects dropFloatNear against recent position", func(t *testing.T) {
		r := newDropRig(t)
		ada, _, _ := r.trio() // Ada starts at (1000, -100)
		r.move(ada, 1700, -100)
		// Within dropFloatNear (72 px) of recent position (1000, -100): accepted.
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "npc_cubimal_fox", "n": 1}, "x": 1072.0, "y": -100.0})
		r.settle()
		if len(r.site.drops) != 1 {
			t.Fatalf("expected 1 drop, got %d", len(r.site.drops))
		}
		if d := r.site.drops[0]; d.X != 1072 || d.Y != -100 {
			t.Errorf("floating drop near recent pos: got (%d,%d), want (1072,-100)", d.X, d.Y)
		}
		// Within dropPlaceNear (250 px) of (1000, -100) but outside dropFloatNear (120 px) of every visited pos: snaps to current feet (1700, -120).
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "npc_cubimal_fox", "n": 1}, "x": 1250.0, "y": -100.0})
		r.settle()
		if len(r.site.drops) != 2 {
			t.Fatalf("expected 2 drops, got %d", len(r.site.drops))
		}
		if d := r.site.drops[1]; d.X != 1700 || d.Y != -120 {
			t.Errorf("floating drop outside dropFloatNear: got (%d,%d), want (1700,-120)", d.X, d.Y)
		}
	})

	t.Run("bogus never-visited coordinate still snaps safely to current feet", func(t *testing.T) {
		r := newDropRig(t)
		ada, _, _ := r.trio() // Ada starts at (1000, -100)
		r.move(ada, 1600, -100)
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}, "x": 4500.0, "y": -100.0})
		r.settle()
		if len(r.site.drops) != 1 {
			t.Fatalf("expected 1 drop, got %d", len(r.site.drops))
		}
		if d := r.site.drops[0]; d.X != 1600 || d.Y != -120 {
			t.Errorf("bogus coord: got (%d,%d), want current feet (1600,-120)", d.X, d.Y)
		}
	})

	t.Run("recent position expires after posHistWindow", func(t *testing.T) {
		r := newDropRig(t)
		ada, _, _ := r.trio() // Ada starts at (1000, -100)
		r.move(ada, 1700, -100)
		// Advance past the 20 s recent-position window.
		r.now = r.now.Add(posHistWindow + time.Second)
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}, "x": 1000.0, "y": -120.0})
		r.settle()
		if len(r.site.drops) != 1 {
			t.Fatalf("expected 1 drop, got %d", len(r.site.drops))
		}
		if d := r.site.drops[0]; d.X != 1700 || d.Y != -120 {
			t.Errorf("expired recent pos: got (%d,%d), want current feet (1700,-120)", d.X, d.Y)
		}
	})

	t.Run("street change clears recent positions", func(t *testing.T) {
		r := newDropRig(t)
		ada, _, _ := r.trio() // Ada starts at (1000, -100) on GA5
		// Join a different street far from (1000, -100).
		r.at(ada, "GB5", 2500, -100)
		r.do(ada, map[string]any{"t": "ground_drop", "item": map[string]any{"c": "apple", "n": 1}, "x": 1000.0, "y": -120.0})
		r.settle()
		if len(r.site.drops) != 1 {
			t.Fatalf("expected 1 drop, got %d", len(r.site.drops))
		}
		if d := r.site.drops[0]; d.X != 2500 || d.Y != -120 {
			t.Errorf("cross-street pos: got (%d,%d), want current feet (2500,-120)", d.X, d.Y)
		}
	})
}
