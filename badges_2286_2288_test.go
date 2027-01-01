package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"
)

func TestBadge2286RepeatRunEmitsOwedFeatsContributedAndQuickGrant(t *testing.T) {
	table := featTableForTest(t)
	start := featRunStart(t, table, "animal_love")
	r := newFeatRig(t, "", newFakeFeatLedger(), start.Add(10*time.Minute), nil)
	// Ada and Carl have both contributed to animal_love on an earlier run.
	r.m.st.Ever[1] = []string{"animal_love"}
	r.m.st.Rewarded[1] = []string{"animal_love"}
	r.m.st.Ever[3] = []string{"animal_love"}
	a := r.player(1, "Ada")
	c := r.player(3, "Carl")
	drain(a)
	drain(c)

	add := func(cl *Client, feat string, n int64) []map[string]any {
		raw, _ := json.Marshal(map[string]any{"t": "feat_add", "feat": feat, "n": n})
		r.hub.Handle(cl, raw)
		return drain(cl)
	}

	// Ada contributes inside the first 30 minutes of a repeat run.
	msgs := add(a, "animal_love", 3)
	rf := kinds(msgs, "feat_run_first")
	if len(rf) != 1 {
		t.Fatalf("expected 1 feat_run_first, got %v", msgs)
	}
	wantID := fmt.Sprintf("feat-f-%s-%d-%d", strconv.FormatInt(r.m.st.Run.Run, 36), r.m.featIndex("animal_love"), 1)
	if rf[0]["id"] != wantID || !projIDOK(wantID) {
		t.Fatalf("expected run-scoped id %q, got %v", wantID, rf[0]["id"])
	}
	if fmt.Sprint(rf[0]["counters"]) != "[map[counter:feats:contributed n:1]]" {
		t.Fatalf("expected feats:contributed counter on repeat run, got %v", rf[0]["counters"])
	}
	if fmt.Sprint(rf[0]["grants"]) != "[quick_on_your_feat]" {
		t.Fatalf("expected quick_on_your_feat within 30m, got %v", rf[0]["grants"])
	}
	if num(rf[0]["remaining"]) != 147 {
		t.Fatalf("expected remaining 147, got %v", rf[0]["remaining"])
	}

	// Owed: a feat_sync before feat_ack redelivers feat_run_first (not feat_first).
	r.do(a, map[string]any{"t": "feat_sync"})
	synced := drain(a)
	if len(kinds(synced, "feat_first")) != 0 {
		t.Fatalf("repeat run must not emit feat_first: %v", synced)
	}
	if rf2 := kinds(synced, "feat_run_first"); len(rf2) != 1 || rf2[0]["id"] != wantID {
		t.Fatalf("owed feat_run_first must redeliver on sync until acked: %v", synced)
	}

	// After feat_ack, feat_sync no longer delivers it.
	r.do(a, map[string]any{"t": "feat_ack", "id": wantID})
	r.do(a, map[string]any{"t": "feat_sync"})
	if rf3 := kinds(drain(a), "feat_run_first"); len(rf3) != 0 {
		t.Fatalf("acked feat_run_first must not redeliver: %v", rf3)
	}

	// A second contribution in the same run emits no feat_run_first.
	r.now = r.now.Add(time.Minute)
	if again := kinds(add(a, "animal_love", 1), "feat_run_first"); len(again) != 0 {
		t.Fatalf("second contribution in same run must not emit feat_run_first: %v", again)
	}

	// Past the 30-minute window: Carl gets feats:contributed with no quick_on_your_feat grant.
	r.now = start.Add(time.Hour)
	cMsgs := add(c, "animal_love", 2)
	crf := kinds(cMsgs, "feat_run_first")
	if len(crf) != 1 || fmt.Sprint(crf[0]["counters"]) != "[map[counter:feats:contributed n:1]]" || len(crf[0]["grants"].([]any)) != 0 {
		t.Fatalf("repeat run after 30m: %v", crf)
	}

	// Epic Feat repeat run: Ever/Rewarded still gate epics_contributed and epics_completed.
	r.m.st.Ever[1] = append(r.m.st.Ever[1], "pet_only")
	r.m.st.Rewarded[1] = append(r.m.st.Rewarded[1], "hi_signs_1", "pet_only")
	r.do(a, map[string]any{"t": "feat_dev", "feat": "pet_only"})
	drain(a)
	petMsgs := add(a, "pet_only", 4)
	prf := kinds(petMsgs, "feat_run_first")
	if len(prf) != 1 || fmt.Sprint(prf[0]["counters"]) != "[map[counter:feats:contributed n:1]]" {
		t.Fatalf("epic repeat run should only emit feats:contributed, not epic counters: %v", prf)
	}
}

func TestBadge2286ElsewhereFeatSkipsFirstEverAndCountsRepeatRuns(t *testing.T) {
	table := featTableForTest(t)
	start := featRunStart(t, table, "makeup_feat_redux")
	r := newFeatRig(t, "", nil, start.Add(time.Hour), nil)
	a := r.player(1, "Ada")
	b := r.player(2, "Bo")
	// Bo has already contributed to makeup_feat_redux on an earlier run; Ada has not.
	r.m.st.Ever[2] = []string{"makeup_feat_redux"}
	drain(a)
	drain(b)

	// Ada (first ever): def.Elsewhere skips feats:contributed so game.js does not double-count.
	r.say(a, "This game is absolutely preposterous")
	aMsgs := drain(a)
	af := kinds(aMsgs, "feat_first")
	if len(af) != 1 || len(af[0]["counters"].([]any)) != 0 {
		t.Fatalf("first-ever makeup_feat_redux must skip feats:contributed: %v", aMsgs)
	}

	// Bo (repeat run): emits feats:contributed on feat_run_first (game.js only counted once ever).
	r.say(b, "I agree wholeheartedly")
	bMsgs := drain(b)
	brf := kinds(bMsgs, "feat_run_first")
	if len(brf) != 1 || fmt.Sprint(brf[0]["counters"]) != "[map[counter:feats:contributed n:1]]" {
		t.Fatalf("repeat-run makeup_feat_redux must emit feats:contributed: %v", bMsgs)
	}
}

func TestBadge2286RotatingRunsExceedElevenFeatsContributed(t *testing.T) {
	table := featTableForTest(t)
	start := featRunStart(t, table, "animal_love")
	r := newFeatRig(t, "", nil, start.Add(time.Hour), nil)
	a := r.player(1, "Ada")
	drain(a)

	contributed := 0
	for runIdx := 0; runIdx < 18; runIdx++ {
		if runIdx > 0 {
			r.now = r.now.Add(24 * time.Hour)
			r.do(a, map[string]any{"t": "feat_sync"})
			drain(a)
		}
		cur := r.m.current()
		// Contribute via internal count helper (covers all Feats cleanly regardless of act/chain).
		r.hub.mu.Lock()
		r.m.count(cur, a.ID(), a.Name(), 1)
		r.hub.mu.Unlock()
		msgs := drain(a)
		for _, m := range msgs {
			if m["t"] != "feat_first" && m["t"] != "feat_run_first" {
				continue
			}
			for _, rawC := range m["counters"].([]any) {
				cm := rawC.(map[string]any)
				if cm["counter"] == "feats:contributed" {
					contributed += int(num(cm["n"]))
				}
			}
			if id, ok := m["id"].(string); ok && id != "" {
				r.do(a, map[string]any{"t": "feat_ack", "id": id})
				drain(a)
			}
		}
	}
	// Out of 18 runs, makeup_feat_redux skips its first-ever (counted by game.js) and counts repeats,
	// so server emits at least 17 feats:contributed (17 + 1 from game.js = 18 total, well past 11!).
	if contributed < 17 {
		t.Fatalf("expected at least 17 server feats:contributed across 18 runs (uncapped past 11), got %d", contributed)
	}
}

func TestBadge2288DailyCountsInStateSaidAndBonus(t *testing.T) {
	r := newHiRig(t, "")
	ada := r.join(1, "Ada", 1000, 1)
	st := lastOf(t, ada, "hi_state")
	daily := st["daily"].(map[string]any)
	if num(daily["saidHi"]) != 0 || num(daily["jackpot"]) != 0 || st["grant"] != nil {
		t.Fatalf("initial hi_state daily/grant: %v", st)
	}

	bo := r.join(2, "Bo", 1200, -1)
	frames(ada)
	frames(bo)

	// Ada says hi to Bo -> saidHi=1, jackpot=0.
	send(r.hub, ada, map[string]any{"t": "hi_say"})
	said := lastOf(t, ada, "hi_said")
	daily = said["daily"].(map[string]any)
	if num(daily["saidHi"]) != 1 || num(daily["jackpot"]) != 0 {
		t.Fatalf("hi_said daily after targeting Bo: %v", said)
	}

	// Ada says hi again with no target -> still includes daily.
	r.advance(2 * time.Second)
	frames(ada)
	send(r.hub, ada, map[string]any{"t": "hi_say"})
	saidNone := lastOf(t, ada, "hi_said")
	daily = saidNone["daily"].(map[string]any)
	if num(daily["saidHi"]) != 1 || num(daily["jackpot"]) != 0 {
		t.Fatalf("hi_said daily with no target: %v", saidNone)
	}

	// Bo says hi back -> triggers bonus 2s later -> hi_bonus carries jackpot=1 for both.
	frames(ada)
	frames(bo)
	send(r.hub, bo, map[string]any{"t": "hi_say"})
	boSaid := lastOf(t, bo, "hi_said")
	if d := boSaid["daily"].(map[string]any); num(d["saidHi"]) != 1 || num(d["jackpot"]) != 0 {
		t.Fatalf("bo hi_said daily: %v", boSaid)
	}
	r.advance(hiBonusDelay)
	ab := lastOf(t, ada, "hi_bonus")
	bb := lastOf(t, bo, "hi_bonus")
	if d := ab["daily"].(map[string]any); num(d["saidHi"]) != 1 || num(d["jackpot"]) != 1 {
		t.Fatalf("ada hi_bonus daily: %v", ab)
	}
	if d := bb["daily"].(map[string]any); num(d["saidHi"]) != 1 || num(d["jackpot"]) != 1 {
		t.Fatalf("bo hi_bonus daily: %v", bb)
	}

	// Sync returns updated daily counts.
	frames(ada)
	send(r.hub, ada, map[string]any{"t": "hi_sync"})
	st2 := lastOf(t, ada, "hi_state")
	if d := st2["daily"].(map[string]any); num(d["saidHi"]) != 1 || num(d["jackpot"]) != 1 || st2["grant"] != nil {
		t.Fatalf("hi_state after bonus: %v", st2)
	}

	// New game day resets daily counts.
	next := time.UnixMilli(gameEpochMs + (r.mod.today()+1)*gameDayMs)
	r.advance(next.Sub(r.now) + time.Second)
	stNew := lastOf(t, ada, "hi_state")
	if d := stNew["daily"].(map[string]any); num(d["saidHi"]) != 0 || num(d["jackpot"]) != 0 || stNew["grant"] != nil {
		t.Fatalf("hi_state after new day: %v", stNew)
	}
}

func TestBadge2288SendStateGrantsAfterDisconnectDuringBonusDelay(t *testing.T) {
	r := newHiRig(t, "")
	ada := r.join(1, "Ada", 1000, 1)
	p := r.mod.player(1, "Ada")
	p.SaidHi = map[int64]bool{}
	for i := int64(100); i < 100+hiButterflyCount-1; i++ {
		p.SaidHi[i] = true
	}
	p.Jackpot = map[int64]bool{}
	for i := int64(100); i < 100+hiMightyCount-1; i++ {
		p.Jackpot[i] = true
	}
	bo := r.join(2, "Bo", 1100, -1)
	frames(ada)

	// Bo says hi to Ada; Ada catches Bo's sign.
	send(r.hub, bo, map[string]any{"t": "hi_say"})
	r.advance(2 * time.Second)
	frames(ada)

	// Ada says hi back (53rd player today + triggers 2s bonus delay for 17th Mega-Hi).
	send(r.hub, ada, map[string]any{"t": "hi_say"})
	said := lastOf(t, ada, "hi_said")
	if d := said["daily"].(map[string]any); num(d["saidHi"]) != hiButterflyCount || num(d["jackpot"]) != hiMightyCount-1 {
		t.Fatalf("ada hi_said daily before bonus fires: %v", said)
	}

	// Ada disconnects BEFORE the 2s hiBonusDelay fires!
	r.hub.Disconnect(ada)
	r.advance(hiBonusDelay)

	// Ada reconnects and syncs: hi_state must include daily {53, 17} AND grant both badges!
	ada2 := r.join(1, "Ada", 1000, 1)
	st := lastOf(t, ada2, "hi_state")
	if d := st["daily"].(map[string]any); num(d["saidHi"]) != hiButterflyCount || num(d["jackpot"]) != hiMightyCount {
		t.Fatalf("reconnected hi_state daily: %v", st)
	}
	grants, ok := st["grant"].([]any)
	if !ok || len(grants) != 2 || grants[0] != "hi_and_mighty" || grants[1] != "social_butterfly" {
		t.Fatalf("reconnected hi_state must grant hi_and_mighty and social_butterfly: %v", st)
	}

	// Next game day: counts reset and no grant is sent.
	next := time.UnixMilli(gameEpochMs + (r.mod.today()+1)*gameDayMs)
	r.advance(next.Sub(r.now) + time.Second)
	stNext := lastOf(t, ada2, "hi_state")
	if d := stNext["daily"].(map[string]any); num(d["saidHi"]) != 0 || num(d["jackpot"]) != 0 || stNext["grant"] != nil {
		t.Fatalf("next day hi_state must reset daily and omit grant: %v", stNext)
	}
}
