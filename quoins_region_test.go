package main

import (
	"strings"
	"testing"
)

// Region quoins (Austin's pick 2026-12-04, the game's js/quoins.js REGION_QUOIN_CLASSES): Baqala's
// streets carry 'random baqala *' (items/quoin.js 509-554: 6 to 17, favor 1 to 4, every 10 minutes)
// and the four quoin jumping regions Roobrik, Balzare, Haoma and Kloro (I360) 'quoin hub fast *' (quoin.js
// 556-573: 1 to 3, currants every 40 s, iMG every 60 s) with one or two 'slow medium-large xp' a street
// (quoin.js 400: 25 every 30 minutes), laid by whole region in data/quoins.json.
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
	// Flavus Muss (Roobrik), Omnium Prospice (Balzare), Mycinna Muscarea (Haoma) and Madhur Hathur (Kloro):
	// currants are the quoin hub class, and so is iMG but for the better and the big ones.
	for _, tsid := range []string{"GDO3CO0RUR0307B", "GA5RFFFCK813Q99", "GIFL56303J33S8H", "GIFJISNAO743CK0"} {
		big := 0
		for i, s := range d.streets[tsid] {
			if s.Class != "slow medium-large xp" {
				continue
			}
			big++
			if got, pay := mod.respawnSec(s), mod.benefit(mod.resolve(s)); s.Type != "xp" || got != 1800 || pay != 25 {
				t.Fatalf("%s #%d: %s pays %d every %d s, want 25 iMG every 1800", tsid, i, s.Type, pay, got)
			}
		}
		if big != 1 && big != 2 {
			t.Fatalf("%s: %d big iMG quoins, want 1 or 2", tsid, big)
		}
		fast := check(tsid, func(s quoinSpot) (string, int, [2]int) {
			switch s.Type {
			case "xp":
				if s.Class == "small random xp" {
					return s.Class, 300, [2]int{2, 6}
				}
				if s.Class == "slow medium-large xp" {
					return "", 0, [2]int{}
				}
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
	// Only their regions carry them: Baqala's 41 streets, the four jumping regions' 82.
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
	if baqala != 41 || hubs != 82 {
		t.Fatalf("Baqala classes on %d streets, quoin hub classes on %d", baqala, hubs)
	}
}
