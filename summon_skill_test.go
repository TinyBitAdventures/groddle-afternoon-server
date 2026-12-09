package main

import (
	"testing"
	"time"
)

// Lane tphard (Austin 2026-12-09): the server checks a summons' Teleportation V and the day's two
// itself (players/inc_teleportation.js teleportation_get_max_summons 969-976: [2, -1] with
// teleportation_5, [0, 0] without; can_summon 811-816; teleportation_summon 633-636 counts one),
// instead of taking the summoner's game's word. The rank comes from the save, signed by the site
// (groddle-afternoon-site src/Teleportation.php, k "teleportation").

var summonTestSecret = []byte("summon-test-secret")

func newSummonSkillRig(t *testing.T) *summonRig {
	t.Helper()
	saved := summonSecretForTest
	summonSecretForTest = summonTestSecret
	t.Cleanup(func() { summonSecretForTest = saved })
	return newSummonRig(t)
}

func (r *summonRig) tpToken(sub int64, rank int, exp time.Duration) string {
	return signBuddy(summonTestSecret, map[string]any{"k": "teleportation", "sub": sub, "r": rank, "iat": r.now.Unix(), "exp": r.now.Add(exp).Unix()})
}

// summonThrough summons bo by ada with token all the way to summon_go.
func (r *summonRig) summonThrough(t *testing.T, ada, bo *Client, token string) {
	t.Helper()
	r.tick()
	r.do(ada, map[string]any{"t": "summon", "id": bo.ID(), "token": token})
	summonOne(t, drain(ada), "summon_waiting")
	summonOne(t, drain(bo), "summon_asked")
	r.do(bo, map[string]any{"t": "summon_answer", "from": ada.ID(), "accept": true})
	summonOne(t, drain(ada), "summon_pay")
	r.do(ada, map[string]any{"t": "summon_paid", "id": bo.ID(), "ok": true})
	summonOne(t, drain(bo), "summon_go")
	r.at(bo, "GSTREET2", 0, 0) // back where they were, for the next one
	drain(ada)
	drain(bo)
}

func TestSummonNeedsTeleportationVTheSiteSigned(t *testing.T) {
	r := newSummonSkillRig(t)
	ada, bo := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.at(ada, "GSTREET1", 0, 0)
	r.at(bo, "GSTREET2", 0, 0)
	drain(ada)
	drain(bo)
	refused := func(name, token string) {
		t.Helper()
		r.tick()
		r.do(ada, map[string]any{"t": "summon", "id": 2, "token": token})
		if m := summonOne(t, drain(ada), "summon_refused"); m["why"] != "skill" || m["text"] != summonTextSkill {
			t.Fatalf("%s: %v", name, m)
		}
		if len(drain(bo)) != 0 {
			t.Fatalf("%s: the target was asked", name)
		}
	}
	refused("no token (the game's word alone)", "")
	refused("Teleportation IV", r.tpToken(1, 4, time.Hour))
	refused("someone else's token", r.tpToken(3, 5, time.Hour))
	refused("an old token", r.tpToken(1, 5, -time.Second))
	refused("another kind", signBuddy(summonTestSecret, map[string]any{"k": "radiance", "sub": 1, "r": 5, "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()}))
	refused("not the site's", signBuddy([]byte("not-the-secret"), map[string]any{"k": "teleportation", "sub": 1, "r": 5, "iat": r.now.Unix(), "exp": r.now.Add(time.Hour).Unix()}))

	r.tick()
	r.do(ada, map[string]any{"t": "summon", "id": 2, "token": r.tpToken(1, 5, time.Hour)})
	summonOne(t, drain(ada), "summon_waiting")
	summonOne(t, drain(bo), "summon_asked")
}

func TestSummonTwoAGameDay(t *testing.T) {
	r := newSummonSkillRig(t)
	ada, bo := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.at(ada, "GSTREET1", 0, 0)
	r.at(bo, "GSTREET2", 0, 0)
	drain(ada)
	drain(bo)
	// The start of a game day (four real hours from the Glitch epoch), so the next ones stay in it.
	r.now = time.Unix(summonDayEpoch+summonDaySeconds*120000, 0)
	tok := func() string { return r.tpToken(1, 5, time.Hour) }
	r.summonThrough(t, ada, bo, tok())
	r.summonThrough(t, ada, bo, tok())
	r.tick()
	r.do(ada, map[string]any{"t": "summon", "id": 2, "token": tok()})
	if m := summonOne(t, drain(ada), "summon_refused"); m["why"] != "today" || m["text"] != "You cannot summon anymore today." {
		t.Fatalf("a third today: %v", m)
	}
	if len(drain(bo)) != 0 {
		t.Fatal("a third summons today reached the target")
	}
	// A refused or declined summons spends none: only one that went counts.
	// The next game day the two are back (teleportation_reset_counters 32-39).
	r.now = r.now.Add(summonDaySeconds * time.Second)
	r.summonThrough(t, ada, bo, tok())
}

func TestSummonGreetersNeedNoSkillAndSpendNone(t *testing.T) {
	r := newSummonSkillRig(t)
	ada, bo := r.connect(1, "Ada"), r.connect(2, "Bo")
	r.hub.provided["greeters.freeSummon"] = func(from, to int64) bool { return true }
	r.at(ada, "GSTREET1", 0, 0)
	r.at(bo, "GSTREET2", 0, 0)
	drain(ada)
	drain(bo)
	for i := 0; i < 3; i++ {
		r.tick()
		r.do(ada, map[string]any{"t": "summon", "id": 2, "greeter": true})
		summonOne(t, drain(ada), "summon_waiting")
		summonOne(t, drain(bo), "summon_asked")
		r.do(bo, map[string]any{"t": "summon_answer", "from": 1, "accept": true})
		summonOne(t, drain(ada), "summon_pay")
		r.do(ada, map[string]any{"t": "summon_paid", "id": 2, "ok": true})
		summonOne(t, drain(bo), "summon_go")
	}
	r.at(bo, "GSTREET2", 0, 0)
	drain(ada)
	drain(bo)
	r.summonThrough(t, ada, bo, r.tpToken(1, 5, time.Hour)) // the greeters' three spent none of the two
}
