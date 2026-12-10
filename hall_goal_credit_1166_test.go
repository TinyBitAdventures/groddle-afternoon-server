package main

// #1166: a Giant's Request reward's items, handed to the real credits module, must be queued for
// the site to mail. hall_goals.go owe() makes ids cr-hgr-<group>-<week>-<uid> (seed: cr-hgs-…)
// under why "hall_goal"; the site's LedgerCredits::WHY takes hall_goal. Fails on main today.

import (
	"testing"
	"time"
)

func TestHallGoalCreditReachesOutbox1166(t *testing.T) {
	m := &credits{h: NewHub(nil), boot: "t", online: map[int64]time.Time{}}
	m.out = newCreditOutbox(nil)
	got := tradeGoods{Items: []tradeItem{{C: "board", N: 2}}}
	for _, id := range []string{"cr-hgr-52-4831-576", "cr-hgs-52-1765372144000-576"} {
		if !m.put(id, 576, hallGoalsWhyCredit, got) {
			t.Errorf("credits.put(%q, why %q) refused: the reward stays in hall goals' credits and is never mailed", id, hallGoalsWhyCredit)
		}
	}
	if n := m.out.pending(); n != 2 {
		t.Errorf("outbox holds %d credits, want 2", n)
	}
}

// The hall goal prefixes are only for why "hall_goal", and hall goals take only their own prefixes.
func TestHallGoalCreditPrefixesStayTheirs1166(t *testing.T) {
	m := &credits{h: NewHub(nil), boot: "t", online: map[int64]time.Time{}}
	m.out = newCreditOutbox(nil)
	got := tradeGoods{Items: []tradeItem{{C: "board", N: 1}}}
	for _, c := range []struct{ id, why string }{{"cr-q-52-1-576", hallGoalsWhyCredit}, {"cr-hg-52-1-576", hallGoalsWhyCredit}, {"cr-hgr-52-1-576", "quoin"}, {"cr-hgs-52-1-576", "garden"}} {
		if m.put(c.id, 576, c.why, got) {
			t.Errorf("credits.put(%q, why %q) took an id that is not that why's", c.id, c.why)
		}
	}
	if n := m.out.pending(); n != 0 {
		t.Errorf("outbox holds %d credits, want 0", n)
	}
}
