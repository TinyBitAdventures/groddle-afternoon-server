package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	chainStreetA = "GA5101HF7F429V5"
	chainStreetB = "GA51072NDPB2RPN"
)

func (r *featRig) say(cl *Client, text string) {
	r.now = r.now.Add(5 * time.Second)
	r.do(cl, map[string]any{"t": "chat", "text": text})
}

func (r *featRig) walk(cl *Client, street string) []map[string]any {
	drain(cl)
	r.now = r.now.Add(5 * time.Second)
	r.do(cl, map[string]any{"t": "join", "street": street})
	return kinds(drain(cl), "feat_chain")
}

func (r *featRig) n(id int64) int64 {
	if e := r.m.st.Run.idx[id]; e != nil {
		return e.N
	}
	return 0
}

// W149: location.js 4522-4570. 1, 2 and 3 points in order; one line a player a street for the whole Feat,
// whichever line; another street counts them again.
func TestIncantationsCountAPlayersLineOnceAStreet(t *testing.T) {
	r := newFeatRig(t, "", newFakeFeatLedger(), featRunStart(t, featTableForTest(t), incantationFeat).Add(10*time.Minute), nil)
	a, b, c := r.player(1, "Ada"), r.player(2, "Bo"), r.player(3, "Cy")
	st := kinds(drain(a), "feat_state")
	if ch, _ := st[0]["chain"].(map[string]any); ch == nil || num(ch["next"]) != 1 || ch["said"] != false || ch["counts"] != true || ch["street"] != chainStreetA {
		t.Fatalf("feat_state says the server runs the chain: %v", st)
	}
	r.say(a, "well, THIS GAME IS ABSOLUTELY PREPOSTEROUS!")
	got := drain(a)
	if ch := kinds(got, "feat_chain"); len(ch) != 1 || num(ch[0]["step"]) != 1 || num(ch[0]["points"]) != 1 || num(ch[0]["next"]) != 2 || num(ch[0]["by"]) != 1 {
		t.Fatalf("line 1: %v", got)
	}
	if n := kinds(got, "feat_counted"); len(n) != 1 || num(n[0]["n"]) != 1 || num(n[0]["mine"]) != 1 {
		t.Fatalf("Ada hears her point: %v", got)
	}
	// She has spoken here: she is told, nothing counts, and the chain waits for someone new (G656).
	r.say(a, "I agree wholeheartedly")
	if ch := kinds(drain(a), "feat_chain"); len(ch) != 1 || ch[0]["already"] != true || num(ch[0]["next"]) != 2 {
		t.Fatalf("already on this street: %v", ch)
	}
	r.say(b, "I agree wholeheartedly")
	r.say(c, "And yet, I will really miss it")
	if r.n(1) != 1 || r.n(2) != 2 || r.n(3) != 3 || r.m.st.Run.Total != 6 {
		t.Fatalf("1, 2 and 3 points: %d %d %d of %d", r.n(1), r.n(2), r.n(3), r.m.st.Run.Total)
	}
	// The next chain on this street: none of the three can score on it, whichever line they take.
	drain(b)
	r.say(b, "This game is absolutely preposterous")
	r.say(c, "This game is absolutely preposterous")
	if r.m.st.Run.Total != 6 || len(r.m.st.Run.Steps) != 0 {
		t.Fatalf("each counts once here: %d %v", r.m.st.Run.Total, r.m.st.Run.Steps)
	}
	if ch := kinds(drain(b), "feat_chain"); len(ch) != 1 || ch[0]["already"] != true {
		t.Fatalf("Bo is told, and does not hear Cy's: %v", ch)
	}
	// The next street: all three count again, any line each. The street under its other name is the same street.
	for _, cl := range []*Client{a, b, c} {
		if ch := r.walk(cl, chainStreetB); len(ch) != 1 || ch[0]["said"] != false || num(ch[0]["next"]) != 1 {
			t.Fatalf("a new street, not spoken on: %v", ch)
		}
	}
	r.say(c, "This game is absolutely preposterous")
	r.say(a, "I agree wholeheartedly")
	r.say(b, "And yet, I will really miss it")
	if r.n(1) != 3 || r.n(2) != 5 || r.n(3) != 4 {
		t.Fatalf("the second street counts them again: %d %d %d", r.n(1), r.n(2), r.n(3))
	}
	if ch := r.walk(a, "L"+chainStreetA[1:]); len(ch) != 1 || ch[0]["said"] != true {
		t.Fatalf("back on the first street, already spoken on: %v", ch)
	}
	r.say(a, "This game is absolutely preposterous")
	if r.n(1) != 3 {
		t.Fatalf("the L name is the same street: %d", r.n(1))
	}
}

// main.js 1742-1744, location.js 4574-4585: anything else breaks a chain that is going. A home or an instance has none (1732).
func TestIncantationsBreakAndCountOnlyOnPublicStreets(t *testing.T) {
	r := newFeatRig(t, "", nil, featRunStart(t, featTableForTest(t), incantationFeat).Add(time.Hour), nil)
	a, b := r.player(1, "Ada"), r.player(2, "Bo")
	r.say(a, "hello")
	r.say(a, "I agree wholeheartedly") // no chain is going: nothing at all
	drain(a)
	drain(b)
	if r.m.st.Run.Total != 0 {
		t.Fatal("line 2 needs line 1")
	}
	r.say(a, "This game is absolutely preposterous")
	r.say(b, "hello there")
	if ch := kinds(drain(a), "feat_chain"); len(ch) != 2 || ch[1]["broken"] != true || num(ch[1]["next"]) != 1 {
		t.Fatalf("broken, told to the street: %v", ch)
	}
	r.say(b, "I agree wholeheartedly")
	if r.n(2) != 0 {
		t.Fatal("a broken chain starts over")
	}
	for i, street := range []string{"HOME_1", "PARTY_7", "GNOSUCHSTREET01"} {
		if ch := r.walk(b, street); len(ch) != 1 || ch[0]["counts"] != false {
			t.Fatalf("%s does not count: %v", street, ch)
		}
		r.say(b, "This game is absolutely preposterous")
		if r.n(2) != 0 {
			t.Fatalf("%d: %s counted", i, street)
		}
	}
}

// Nothing a page sends counts a line: not a report, not the same one again, not with another street's name.
func TestIncantationReportsFromAPageCountNothing(t *testing.T) {
	r := newFeatRig(t, "", nil, featRunStart(t, featTableForTest(t), incantationFeat).Add(time.Hour), nil)
	a := r.player(1, "Ada")
	r.say(a, "This game is absolutely preposterous")
	drain(a)
	for _, extra := range [][]any{nil, {"id", "fo-aaaaaaaaaa"}, {"id", "fo-aaaaaaaaaa"}, {"street", chainStreetB}} {
		r.now = r.now.Add(time.Minute)
		if got := r.add(a, incantationFeat, 3, extra...); num(got["n"]) != 0 || got["reason"] != "already" {
			t.Fatalf("a report settles and counts nothing: %v", got)
		}
	}
	if r.m.st.Run.Total != 1 {
		t.Fatalf("only what was said: %d", r.m.st.Run.Total)
	}
}

// A restart keeps who has spoken where, and the chain going; the run that was already going when the server was
// updated (no mark in its state file) keeps counting the pages' reports, and the run after it counts the new way.
func TestIncantationsLastThroughARestartAndStartWithTheNextRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feats.json")
	start := featRunStart(t, featTableForTest(t), incantationFeat)
	r := newFeatRig(t, path, nil, start.Add(time.Hour), nil)
	a := r.player(1, "Ada")
	r.say(a, "This game is absolutely preposterous")
	r.fire(time.Minute)
	r.m.flushSave()
	flushStateWrites(path)

	r2 := newFeatRig(t, path, nil, start.Add(2*time.Hour), nil)
	a, b := r2.player(1, "Ada"), r2.player(2, "Bo")
	r2.say(a, "This game is absolutely preposterous")
	r2.say(b, "I agree wholeheartedly")
	if r2.n(1) != 1 || r2.n(2) != 2 {
		t.Fatalf("after a restart: %d %d", r2.n(1), r2.n(2))
	}
	r2.m.save()
	flushStateWrites(path)

	// The state an older server wrote: the same run with no chain, said or steps.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var st map[string]any
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	run := st["run"].(map[string]any)
	for _, k := range []string{"chain", "said", "steps"} {
		if _, ok := run[k]; !ok {
			t.Fatalf("%s is not in the state file: %s", k, raw)
		}
		delete(run, k)
	}
	raw, _ = json.Marshal(st)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	r3 := newFeatRig(t, path, nil, start.Add(3*time.Hour), nil)
	a = r3.player(1, "Ada")
	if s := kinds(drain(a), "feat_state"); len(s) != 1 || s[0]["chain"] != nil {
		t.Fatalf("the run going keeps the old rule: %v", s)
	}
	r3.say(a, "This game is absolutely preposterous")
	if len(kinds(drain(a), "feat_chain")) != 0 || r3.m.st.Run.Total != 3 {
		t.Fatalf("the server does not count the chat of an old run: %d", r3.m.st.Run.Total)
	}
	if got := r3.add(a, incantationFeat, 3); num(got["n"]) != 3 || num(got["mine"]) != 4 {
		t.Fatalf("an old run counts the pages' reports as it did: %v", got)
	}
	// Eleven days on, the next one.
	r3.now = start.Add(time.Duration(len(r3.m.t.Order))*24*time.Hour + time.Hour)
	if r := r3.m.current(); r.Feat != incantationFeat || !r.Chain || len(r.Said) != 0 {
		t.Fatalf("the next run counts once a street, from nothing: %+v", r)
	}
}

func TestIncantationLinesAreTheGames(t *testing.T) {
	js, err := os.ReadFile("../spike/public/js/feats.js")
	if err != nil {
		t.Skip("the game is not beside this repo")
	}
	for i, line := range incantationLines {
		if !strings.Contains(strings.ToLower(string(js)), "phrase: '"+line+"'") || incantationStep("oh, "+line+"!") != i+1 {
			t.Fatalf("line %d is not the game's: %s", i+1, line)
		}
	}
}
