package main

import (
	"strings"
	"testing"
)

// Region quoins (Austin's pick 2026-12-04, the game's js/quoins.js REGION_QUOIN_CLASSES): Baqala's
// streets carry 'random baqala *' (items/quoin.js 509-554: 6 to 17, favor 1 to 4, every 10 minutes)
// and the June 2012 quoin platforming hubs Roobrik and Balzare 'quoin hub fast *' (quoin.js 556-573:
// 1 to 3, currants every 40 s, iMG every 60 s), laid by whole region in data/quoins.json.
func TestTheShippedRegionQuoins(t *testing.T) {
	d, err := parseQuoinData(quoinsJSON)
	if err != nil {
		t.Fatal(err)
	}
	_, mod, _ := quoinHub(t, d)
	var asked [2]int
	mod.randInt = func(lo, hi int) int { asked = [2]int{lo, hi}; return hi }
	check := func(tsid string, want func(s quoinSpot) (string, int, [2]int)) int {
		spots := d.streets[tsid]
		if len(spots) == 0 {
			t.Fatalf("%s has no quoins", tsid)
		}
		n := 0
		for i, s := range spots {
			cls, respawn, roll := want(s)
			if cls == "" {
				continue
			}
			n++
			if s.Class != cls {
				t.Fatalf("%s #%d %s: class %q, want %q", tsid, i, s.Type, s.Class, cls)
			}
			if got := mod.respawnSec(s); got != respawn {
				t.Fatalf("%s #%d: respawn %d, want %d", tsid, i, got, respawn)
			}
			paid := mod.resolve(s)
			if b := mod.benefit(paid); b != roll[1] || asked != roll {
				t.Fatalf("%s #%d: paid %d from %v, want %v", tsid, i, b, asked, roll)
			}
		}
		return n
	}
	// Empty Via 5 and Stake Claim Rd D, Baqala: every kind, both tiers, the Baqala class.
	for _, tsid := range []string{"GA5101HF7F429V5", "GA5147JHJC424OI"} {
		check(tsid, func(s quoinSpot) (string, int, [2]int) {
			if s.Type == "favor" {
				return "random baqala favor", 600, [2]int{1, 4}
			}
			if s.Type == "mystery" {
				return "random baqala xp", 600, [2]int{6, 17}
			}
			return "random baqala " + s.Type, 600, [2]int{6, 17}
		})
	}
	// Flavus Muss (Roobrik) and Omnium Prospice (Balzare): iMG and currants are the quoin hub classes.
	for _, tsid := range []string{"GDO3CO0RUR0307B", "GA5RFFFCK813Q99"} {
		fast := check(tsid, func(s quoinSpot) (string, int, [2]int) {
			switch s.Type {
			case "xp":
				return "quoin hub fast iMG", 60, [2]int{1, 3}
			case "currants":
				return "quoin hub fast currants", 40, [2]int{1, 3}
			}
			return "", 0, [2]int{}
		})
		if fast < 20 {
			t.Fatalf("%s: only %d quoin hub quoins", tsid, fast)
		}
	}
	// Only their regions carry them: Baqala's 41 streets, Roobrik's and Balzare's 42.
	baqala, hubs := 0, 0
	for _, spots := range d.streets {
		var b, h bool
		for _, s := range spots {
			b = b || strings.HasPrefix(s.Class, "random baqala")
			h = h || strings.HasPrefix(s.Class, "quoin hub")
		}
		if b {
			baqala++
		}
		if h {
			hubs++
		}
	}
	if baqala != 41 || hubs != 42 {
		t.Fatalf("Baqala classes on %d streets, quoin hub classes on %d", baqala, hubs)
	}
}
