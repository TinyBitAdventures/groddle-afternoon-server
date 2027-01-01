package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func sampleNamedTimerCallback() {}

func TestTimerKindIdentifiesCallback(t *testing.T) {
	if got := timerKind(nil); got != "unknown" {
		t.Fatalf("timerKind(nil) = %q, want unknown", got)
	}
	if got := timerKind(sampleNamedTimerCallback); got != "sampleNamedTimerCallback" {
		t.Fatalf("timerKind(sampleNamedTimerCallback) = %q, want sampleNamedTimerCallback", got)
	}
	if strings.HasPrefix(timerKind(sampleNamedTimerCallback), "main.") {
		t.Fatalf("timerKind should strip main. prefix, got %q", timerKind(sampleNamedTimerCallback))
	}
	closure := func() {}
	gotClosure := timerKind(closure)
	if !strings.Contains(gotClosure, "TestTimerKindIdentifiesCallback") || strings.HasPrefix(gotClosure, "main.") {
		t.Fatalf("timerKind(closure) = %q, want TestTimerKindIdentifiesCallback.* without main. prefix", gotClosure)
	}
	o := &objects{}
	gotMethod := timerKind(func() { o.save() })
	if !strings.Contains(gotMethod, "TestTimerKindIdentifiesCallback") {
		t.Fatalf("timerKind(method closure) = %q", gotMethod)
	}
	gotBound := timerKind(o.saveNow)
	if !strings.Contains(gotBound, "saveNow") || strings.HasPrefix(gotBound, "main.") {
		t.Fatalf("timerKind(o.saveNow) = %q, want *saveNow* without main. prefix", gotBound)
	}
}

func TestStateWriterAsyncEncodeCoalescesAndFlushes(t *testing.T) {
	// Synchronous mode (inPlace=true): encodes and returns errors immediately.
	syncW := newStateWriter(true)
	wantErr := errors.New("marshal boom")
	if err := syncW.putFunc(filepath.Join(t.TempDir(), "err.json"), func() ([]byte, error) {
		return nil, wantErr
	}); !errors.Is(err, wantErr) {
		t.Fatalf("inPlace putFunc error = %v, want %v", err, wantErr)
	}

	// Async mode (inPlace=false): coalesces superseded snapshots BEFORE marshalling, and flush waits.
	w := newStateWriter(false)
	path := filepath.Join(t.TempDir(), "coalesce.json")

	enteredFirst := make(chan struct{})
	releaseFirst := make(chan struct{})
	var encodeCalls atomic.Int32

	if err := w.putFunc(path, func() ([]byte, error) {
		encodeCalls.Add(1)
		close(enteredFirst)
		<-releaseFirst
		return []byte(`{"n":0}`), nil
	}); err != nil {
		t.Fatalf("putFunc(0): %v", err)
	}

	<-enteredFirst

	// While encoder 0 is blocked inside encode(), queue 50 newer snapshots.
	// Only the newest (n=50) should be marshalled after encoder 0 finishes.
	for i := 1; i <= 50; i++ {
		n := i
		if err := w.putFunc(path, func() ([]byte, error) {
			encodeCalls.Add(1)
			return []byte(fmt.Sprintf(`{"n":%d}`, n)), nil
		}); err != nil {
			t.Fatalf("putFunc(%d): %v", n, err)
		}
	}

	flushed := make(chan struct{})
	go func() {
		w.flush(path)
		close(flushed)
	}()

	// Flush must NOT return while encoder 0 is still in flight.
	select {
	case <-flushed:
		t.Fatal("flush returned while encode was still in flight")
	case <-time.After(20 * time.Millisecond):
	}

	close(releaseFirst)
	<-flushed

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read flushed file: %v", err)
	}
	if string(got) != `{"n":50}` {
		t.Fatalf("final file = %q, want {\"n\":50}", got)
	}
	if calls := encodeCalls.Load(); calls != 2 {
		t.Fatalf("encode called %d times, want 2 (initial + coalesced final)", calls)
	}
	w.mu.Lock()
	idle := len(w.busy) == 0 && len(w.pending) == 0
	w.mu.Unlock()
	if !idle {
		t.Fatal("stateWriter not idle after flush")
	}
}

func TestObjectsSyncReadOnlyDoesNotScheduleSave(t *testing.T) {
	// Find a street with piggies and a street without piggies.
	var pigStreet, noPigStreet string
	for street, spots := range sharedWorld.streets {
		hasPig := false
		hasAny := len(spots) > 0
		for _, spot := range spots {
			if spot.kind == "pig" {
				hasPig = true
				break
			}
		}
		if hasPig && pigStreet == "" {
			pigStreet = street
		}
		if !hasPig && hasAny && noPigStreet == "" {
			noPigStreet = street
		}
		if pigStreet != "" && noPigStreet != "" {
			break
		}
	}
	if pigStreet == "" || noPigStreet == "" {
		t.Fatalf("could not find test streets: pig=%q noPig=%q", pigStreet, noPigStreet)
	}

	path := filepath.Join(t.TempDir(), "objects.json")
	r := newObjRigAt(t, path, time.Time{})
	if r.mod.saveAt {
		t.Fatal("saveAt should be false right after setup")
	}

	// 1. Read-only obj_sync on a street without piggies must NOT arm saveSoon.
	a := r.player(1, "Ada", noPigStreet, 0, 0)
	r.send(a, map[string]any{"t": "obj_sync"})
	r.only(a, "objs")
	if r.mod.saveAt {
		t.Fatalf("obj_sync on pig-less street %s unexpectedly armed saveSoon", noPigStreet)
	}

	// 2. First obj_sync on a fresh street WITH unwoken piggies MUST arm saveSoon once.
	b := r.player(2, "Bo", pigStreet, 0, 0)
	r.send(b, map[string]any{"t": "obj_sync"})
	r.only(b, "objs")
	if !r.mod.saveAt {
		t.Fatalf("first obj_sync on fresh pig street %s did not arm saveSoon", pigStreet)
	}

	// Let the scheduled save land.
	r.advance(2 * time.Second)
	if r.mod.saveAt {
		t.Fatal("saveAt should be false after scheduled save ran")
	}

	// 3. Subsequent read-only obj_sync on the same street (piggies already awake) must NOT arm saveSoon.
	c := r.player(3, "Cy", pigStreet, 0, 0)
	r.send(c, map[string]any{"t": "obj_sync"})
	r.only(c, "objs")
	if r.mod.saveAt {
		t.Fatalf("repeat obj_sync on awake pig street %s unexpectedly armed saveSoon", pigStreet)
	}
}

func TestObjectsSaveOffLockNoRace(t *testing.T) {
	saved := stateWrites
	stateWrites = newStateWriter(false)
	defer func() {
		flushStateWrites("")
		stateWrites = saved
	}()

	path := filepath.Join(t.TempDir(), "objects-race.json")
	r := newObjRigAt(t, path, time.Time{})
	o := r.mod
	now := r.now

	pigSpot := &objSpot{id: "pig:0", kind: "pig", class: "npc_piggy", x: 100, y: 0}
	woodSpot := &objSpot{id: "tree:1", kind: "wood", class: "wood_tree", x: 200, y: 0, maturity: 3}
	batSpot := &objSpot{id: "batterfly:0", kind: "batterfly", class: "npc_batterfly", x: 300, y: 0}

	pig := &liveObj{
		spot:     pigSpot,
		mood:     2,
		hunger:   1,
		tickAt:   now.Add(time.Hour),
		petters:  map[int64]int64{1: o.today()},
		usesDay:  o.today(),
		uses:     map[int64]map[string]int{1: {"pet": 1, "nibble": 1}},
		tally:    map[string]int{"pet": 1},
		trip:     &pigTrip{X0: 10, X1: 50, C0: now.UnixMilli(), Leg: 1000, Eat: 3000, Tree: "tree:0"},
		crops:    map[string]int{"seed_carrot": 2},
		plops:    []plopEntry{{Seed: "seed_carrot", Num: 4, By: 1, Name: "Ada"}},
		userName: "Oink",
	}
	wood := &liveObj{
		spot:      woodSpot,
		treeCore:  treeCore{maturity: 3, day: o.today(), petted: true, watered: true},
		woodCount: 1,
		woodBy:    map[int64]bool{1: true, 2: true},
		woodCare: woodCare{
			pets:    2,
			waters:  1,
			resetAt: now.Add(time.Minute).UnixMilli(),
			petAt:   map[int64]int64{1: now.UnixMilli()},
			waterAt: map[int64]int64{2: now.UnixMilli()},
		},
	}
	bat := &liveObj{
		spot:       batSpot,
		guano:      3,
		guanoPiles: []guanoPile{{x: 310, n: 2, c: now.UnixMilli()}, {x: 360, n: 1, c: now.UnixMilli()}},
	}

	o.streets["ST1"] = map[string]*liveObj{
		"pig:0":       pig,
		"tree:1":      wood,
		"batterfly:0": bat,
	}
	o.captures = map[string]map[int64]time.Time{"ST1": {1: now}}
	o.guanoAt = map[string]time.Time{"ST1": now}
	o.harvests = harvestLog{day: o.today(), by: map[int64]map[string]int{1: {"ST1|tree:0": 1}}}
	o.flies["ST1"] = &streetFlies{Seq: 2, List: []streetFly{{N: 1, X: 10, Y: 20}, {N: 2, X: 30, Y: 40, New: true}}}
	o.bogSac["ST1"] = &bogSacState{Day: bogSacDay(now), Until: now.Add(time.Minute), By: 1, ByName: "Ada"}

	for i := 0; i < 80; i++ {
		if !o.save() {
			t.Fatalf("save %d failed", i)
		}
		// Immediately mutate every nested live structure while stateWriter marshals off-lock.
		pig.crops["seed_carrot"] = i
		pig.crops[fmt.Sprintf("seed_%d", i%4)] = i + 1
		pig.plops[0].Num = i + 1
		pig.plops = append(pig.plops[:1], plopEntry{Seed: "seed_pumpkin", Num: i + 2, By: 2, Name: "Bo"})
		pig.petters[int64(i+10)] = o.today()
		pig.uses[1]["pet"] = i + 1
		pig.uses[int64(i+10)] = map[string]int{"nibble": i}
		pig.tally["pet"] = i + 1
		pig.trip.X1 = float64(50 + i)
		pig.trip.Arrived = i%2 == 0

		wood.woodBy[int64(i+10)] = true
		wood.woodCare.petAt[int64(i+10)] = now.UnixMilli() + int64(i)
		wood.woodCare.waterAt[int64(i+10)] = now.UnixMilli() + int64(i)

		bat.guanoPiles[0].n = i + 1
		bat.guanoPiles = append(bat.guanoPiles[:1], guanoPile{x: float64(400 + i), n: 1, c: now.UnixMilli()})

		o.captures["ST1"][int64(i+10)] = now.Add(time.Duration(i) * time.Millisecond)
		o.guanoAt["ST1"] = now.Add(time.Duration(i) * time.Millisecond)
		o.harvests.by[1]["ST1|tree:0"] = i + 1
		o.flies["ST1"].Seq = i + 3
		o.flies["ST1"].List[0].X = float64(i)
		o.flies["ST1"].List = append(o.flies["ST1"].List[:1], streetFly{N: i + 3, X: float64(i), Y: 50})
		o.bogSac["ST1"].ByName = fmt.Sprintf("User%d", i)
	}

	flushStateWrites(path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read objects file: %v", err)
	}
	var f objFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("unmarshal objects file: %v", err)
	}
	if f.V != 1 || f.Streets["ST1"]["pig:0"] == nil {
		t.Fatalf("unexpected saved objFile: %+v", f)
	}
}

func assertCloneMatchesJSON(t *testing.T, label string, live, cloned any) {
	t.Helper()
	bLive, err := json.Marshal(live)
	if err != nil {
		t.Fatalf("%s marshal live: %v", label, err)
	}
	bClone, err := json.Marshal(cloned)
	if err != nil {
		t.Fatalf("%s marshal clone: %v", label, err)
	}
	if !bytes.Equal(bLive, bClone) {
		t.Fatalf("%s clone JSON differs:\nlive:  %s\nclone: %s", label, bLive, bClone)
	}
}

func TestLargeStateSnapshotsOffLockNoRace(t *testing.T) {
	saved := stateWrites
	stateWrites = newStateWriter(false)
	defer func() {
		flushStateWrites("")
		stateWrites = saved
	}()

	now := time.UnixMilli(gameEpochMs + 2000*gameDayMs + 60_000)

	t.Run("im", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "im.json")
		h := NewHub(func() time.Time { return now })
		m := &ims{
			h:         h,
			convs:     map[[2]int64]*imConv{},
			by:        map[int64]map[[2]int64]bool{},
			sent:      map[int64]*Client{},
			want:      map[int64]bool{},
			rates:     map[string]*bucket{},
			path:      path,
			asking:    map[int64]bool{},
			oldReacts: map[oldImKey]*oldImLine{},
		}
		conv := &imConv{
			A:     1,
			B:     2,
			Names: [2]string{"Ada", "Bo"},
			Seq:   1,
			Last:  now.UnixMilli(),
			Lines: []imLine{{
				ID:        1,
				From:      1,
				Text:      "hello",
				At:        now.UnixMilli(),
				Edited:    now.UnixMilli(),
				Revisions: []chatRevision{{Text: "helo", At: now.UnixMilli() - 1000, ReplacedAt: now.UnixMilli()}},
				R:         reactions{{E: "heart", By: []reactBy{{ID: 2, Name: "Bo"}}}},
			}},
		}
		m.put(conv)

		liveFile := imFile{V: 1, Convs: []*imConv{conv}}
		assertCloneMatchesJSON(t, "im", liveFile, m.snapshot())

		for i := 0; i < 80; i++ {
			if !m.save() {
				t.Fatalf("im save %d failed", i)
			}
			conv.Names[0] = fmt.Sprintf("Ada%d", i)
			conv.Seq = int64(i + 2)
			conv.Lines[0].Text = fmt.Sprintf("hello %d", i)
			conv.Lines[0].Revisions[0].Text = fmt.Sprintf("rev %d", i)
			conv.Lines[0].Revisions = append(conv.Lines[0].Revisions[:1], chatRevision{Text: fmt.Sprintf("rev2-%d", i), At: now.UnixMilli(), ReplacedAt: now.UnixMilli()})
			conv.Lines[0].R[0].By[0].Name = fmt.Sprintf("Bo%d", i)
			conv.Lines[0].R[0].By = append(conv.Lines[0].R[0].By[:1], reactBy{ID: 1, Name: fmt.Sprintf("Ada%d", i)})
			conv.Lines = append(conv.Lines[:1], imLine{ID: int64(i + 2), From: 2, Text: "yo", At: now.UnixMilli()})
		}
		flushStateWrites(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read im file: %v", err)
		}
		var out imFile
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Convs) != 1 {
			t.Fatalf("unmarshal im file: err=%v out=%+v", err, out)
		}
	})

	t.Run("projects", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "projects.json")
		h := NewHub(func() time.Time { return now })
		rVal := 3
		st := newProjState()
		st.Seq = 7
		st.Rest["ST1"] = now.UnixMilli()
		st.Jobs["job1"] = &projRow{
			Phase:       1,
			Got:         map[string]int64{"r1": 10},
			Per:         []projPhaseRec{{Mine: []projContrib{{ID: 1, Name: "Ada", Cost: 50}}, Votes: map[string]int64{"optA": 50}}},
			Started:     now.UnixMilli(),
			PhaseOpened: now.UnixMilli(),
			Hall:        &projHall{Claim: "cl1", By: 1, ByName: "Ada", Group: hallGroup{ID: 9, Name: "G"}},
			Gave:        map[int64]map[string]int64{1: {"wood": 5}},
			Recorded:    true,
			Hung:        []treeOrnament{{ID: 1, Name: "Ada", V: 1, Spot: 3}},
			UpStart:     &hallUpStart{By: "Ada", At: now.UnixMilli(), Group: 9},
			ByReq:       map[string]map[int64]int64{"r1": {1: 10}},
			held:        map[string]int64{"r1": 2},
		}
		st.Gives["g1"] = &projGive{ID: "g1", Job: "job1", Phase: 1, Req: "r1", Player: 1, Name: "Ada", Item: "wood", N: 5, Cost: 25}
		st.Credits["c1"] = &projCredit{
			ID:     "c1",
			Player: 1,
			Goods:  tradeGoods{Items: []tradeItem{{C: "plank", N: 2, R: &rVal, T: json.RawMessage(`{"k":1}`)}}, Currants: 100},
			Msg:    json.RawMessage(`{"t":"project_reward"}`),
		}
		st.Owed[1] = []projOwed{{ID: "o1", Msg: json.RawMessage(`{"t":"project_given"}`)}}
		st.Halls["expire:cl1"] = &hallAsk{
			Op:     "expire",
			ID:     "cl1",
			Job:    "job1",
			Player: 1,
			Back:   []hallBack{{User: 1, Items: map[string]int64{"wood": 5}, Currants: 10}},
		}
		st.Homes["home1"] = &projJob{Kind: "restore", Street: "HOME1", Offer: []string{"HOME1"}, Phases: []projPhaseDef{{C: "p1", Delay: 10}}, Connecting: []string{"A"}, Options: []string{"1"}}
		st.Seasons = map[string]*projJob{"tree2026": {Kind: "season", Street: "ST1", Offer: []string{"ST1"}, Phases: []projPhaseDef{{C: "s1", Delay: 0}}}}
		st.SeasonTold = map[string]bool{"tree2026/open": true}
		st.Upkeep = &upkeepState{Job: "u1", Since: now.UnixMilli(), Day: "2026-12-31", Last: map[string]int64{"u1": now.UnixMilli()}}
		st.HomeWrites["hw1"] = &homeWrite{Owner: 1, Job: "home1", Kind: "restore", Proto: "p"}
		st.TowerCancels["tw1"] = "owed-1"
		st.Featured = &projFeatured{Job: "job1", Since: now.UnixMilli(), Back: &projFeatured{Job: "job0", Since: now.UnixMilli() - 1000}}
		st.TowerLegacy["tw0"] = now.UnixMilli()
		st.Towers = map[string]int64{"tower1": now.UnixMilli()}
		st.Bells = map[int64]*projBells{1: {On: map[string]projBell{"job1": {Phase: 1, Shut: true}}, Rung: map[string]int{"job2": 0}}}

		assertCloneMatchesJSON(t, "projects", st, cloneProjState(st))

		m := &projects{h: h, st: st, path: path}
		for i := 0; i < 80; i++ {
			if !m.save() {
				t.Fatalf("projects save %d failed", i)
			}
			st.Seq = int64(i)
			st.Rest["ST1"] = int64(i)
			row := st.Jobs["job1"]
			row.Got["r1"] = int64(i)
			row.Per[0].Mine[0].Cost = int64(i)
			row.Per[0].Votes["optA"] = int64(i)
			row.Hall.Group.Name = fmt.Sprintf("G%d", i)
			row.Gave[1]["wood"] = int64(i)
			row.Hung[0].Spot = i % 22
			row.UpStart.By = fmt.Sprintf("Ada%d", i)
			row.ByReq["r1"][1] = int64(i)
			st.Gives["g1"].N = int64(i)
			*st.Credits["c1"].Goods.Items[0].R = i
			st.Credits["c1"].Goods.Items[0].T[2] = byte('a' + i%26)
			st.Credits["c1"].Msg[2] = byte('a' + i%26)
			st.Owed[1][0].Msg[2] = byte('a' + i%26)
			st.Halls["expire:cl1"].Back[0].Items["wood"] = int64(i)
			st.Homes["home1"].Offer[0] = fmt.Sprintf("HOME%d", i)
			st.Seasons["tree2026"].Phases[0].Delay = int64(i)
			st.SeasonTold[fmt.Sprintf("k%d", i%3)] = i%2 == 0
			st.Upkeep.Last["u1"] = int64(i)
			st.HomeWrites["hw1"].Floor = i
			st.TowerCancels["tw1"] = fmt.Sprintf("owed-%d", i)
			st.Featured.Back.Job = fmt.Sprintf("job%d", i)
			st.TowerLegacy["tw0"] = int64(i)
			st.Towers["tower1"] = int64(i)
			st.Bells[1].On["job1"] = projBell{Phase: i, Shut: i%2 == 0}
			st.Bells[1].Rung["job2"] = i
		}
		flushStateWrites(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read projects file: %v", err)
		}
		var out projState
		if err := json.Unmarshal(raw, &out); err != nil || out.Jobs["job1"] == nil {
			t.Fatalf("unmarshal projects file: err=%v out=%+v", err, out)
		}
	})

	t.Run("feats", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "feats.json")
		h := NewHub(func() time.Time { return now })
		st := newFeatState()
		st.Run = &featRun{
			Run:     10,
			Feat:    "animal_love",
			Start:   now.UnixMilli(),
			End:     now.Add(24 * time.Hour).UnixMilli(),
			Total:   42,
			Players: []*featEntry{{ID: 1, Name: "Ada", N: 42, At: now.UnixMilli(), First: now.UnixMilli()}},
			Seen:    map[string]bool{"s1": true},
			Carry:   map[int64]int64{1: 10},
			Ids:     map[int64][]*featReport{1: {{ID: "fo-12345678", Done: 4, Want: 10}}},
			Chain:   true,
			Said:    map[string][]int64{"ST1": {1, 2}},
			Steps:   map[string]int{"ST1": 2},
			idx:     map[int64]*featEntry{},
		}
		st.Last = &featLast{
			Run:   9,
			Feat:  "streaking",
			Total: 100,
			Top:   []featTopRow{{ID: 1, Name: "Ada", N: 100}},
			All:   []featTopRow{{ID: 1, Name: "Ada", N: 100}},
		}
		st.Ever[1] = []string{"animal_love"}
		st.Rewarded[1] = []string{"streaking"}
		st.Credits["fc1"] = &featCredit{ID: "fc1", Player: 1, Currants: 50, Msg: json.RawMessage(`{"t":"feat_reward"}`)}
		st.Owed[1] = []featOwed{{ID: "fo1", Msg: json.RawMessage(`{"t":"feat_first"}`)}}
		st.Days = map[string][]int64{"2026-12-31": {1, 2}}
		st.DaysSince = now.UnixMilli()
		st.FirstStreets[1] = []string{"ST1"}
		st.Flies = map[int64]int64{1: 5}

		assertCloneMatchesJSON(t, "feats", st, cloneFeatState(st))

		m := &feats{h: h, st: st, path: path}
		for i := 0; i < 80; i++ {
			if !m.save() {
				t.Fatalf("feats save %d failed", i)
			}
			st.Run.Total = int64(42 + i)
			st.Run.Players[0].N = int64(42 + i)
			st.Run.Seen[fmt.Sprintf("k%d", i%5)] = i%2 == 0
			st.Run.Carry[1] = int64(i)
			st.Run.Ids[1][0].Done = int64(i)
			st.Run.Said["ST1"][0] = int64(i)
			st.Run.Steps["ST1"] = i
			st.Last.Top[0].N = int64(i)
			st.Last.All[0].N = int64(i)
			st.Ever[1][0] = fmt.Sprintf("f%d", i)
			st.Rewarded[1][0] = fmt.Sprintf("r%d", i)
			st.Credits["fc1"].Msg[2] = byte('a' + i%26)
			st.Owed[1][0].Msg[2] = byte('a' + i%26)
			st.Days["2026-12-31"][0] = int64(i)
			st.FirstStreets[1][0] = fmt.Sprintf("ST%d", i)
			st.Flies[1] = int64(i)
		}
		flushStateWrites(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read feats file: %v", err)
		}
		var out featState
		if err := json.Unmarshal(raw, &out); err != nil || out.Run == nil {
			t.Fatalf("unmarshal feats file: err=%v out=%+v", err, out)
		}
	})

	t.Run("hi", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "hi.json")
		h := NewHub(func() time.Time { return now })
		st := newHiState()
		st.Players[1] = &hiPlayer{
			Name:         "Ada",
			Day:          100,
			Variant:      "bats",
			Pcs:          map[int64]int64{2: now.UnixMilli()},
			PcsYesterday: map[int64]int64{3: now.UnixMilli() - 1000},
			SaidHi:       map[int64]bool{2: true},
			Jackpot:      map[int64]bool{2: true},
			Held:         1,
		}
		st.Tracker.Day = 100
		st.Tracker.Counts["bats"] = 5
		st.Tracker.Infectors["bats"] = map[int64]int{1: 3}
		st.Tracker.Yesterday = hiWinner{Variant: "stars", Count: 10, Top: &hiTop{ID: 1, Name: "Ada", Count: 4, Variant: "stars"}}
		st.Tracker.Records = []map[string]int64{{"ST1": 1}}
		st.Tracker.History[99] = hiDayRow{
			Winner: hiWinner{Variant: "stars", Count: 10, Top: &hiTop{ID: 1, Name: "Ada", Count: 4, Variant: "stars"}},
			Counts: map[string]int{"stars": 10},
		}
		st.Locs["ST1"] = &hiLoc{
			Alltime: &hiRecord{ID: 1, Label: "Ada", Secs: 30, When: now.Unix(), Version: hiAlgoVersion, Day: 100},
			Daily:   &hiRecord{ID: 1, Label: "Ada", Secs: 20, When: now.Unix(), Version: hiAlgoVersion, Day: 100},
			History: map[string]*hiRecord{"version_9": {ID: 2, Label: "Bo", Secs: 15, When: now.Unix(), Version: 9, Day: 50}},
		}

		assertCloneMatchesJSON(t, "hi", st, cloneHiState(st))

		m := &hiModule{h: h, st: st, path: path}
		for i := 0; i < 80; i++ {
			m.dirty = true
			if !m.save() {
				t.Fatalf("hi save %d failed", i)
			}
			p := st.Players[1]
			p.Name = fmt.Sprintf("Ada%d", i)
			p.Pcs[int64(i+2)] = now.UnixMilli() + int64(i)
			p.PcsYesterday[int64(i+3)] = now.UnixMilli()
			p.SaidHi[int64(i+2)] = true
			p.Jackpot[int64(i+2)] = true
			st.Tracker.Counts["bats"] = i + 5
			st.Tracker.Infectors["bats"][1] = i + 3
			st.Tracker.Yesterday.Top.Count = i + 4
			st.Tracker.Records[0]["ST1"] = int64(i + 1)
			row := st.Tracker.History[99]
			row.Winner.Top.Count = i + 4
			row.Counts["stars"] = i + 10
			st.Tracker.History[99] = row
			st.Locs["ST1"].Alltime.Secs = 30 + i
			st.Locs["ST1"].Daily.Secs = 20 + i
			st.Locs["ST1"].History["version_9"].Secs = 15 + i
		}
		flushStateWrites(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read hi file: %v", err)
		}
		var out hiState
		if err := json.Unmarshal(raw, &out); err != nil || out.Players[1] == nil {
			t.Fatalf("unmarshal hi file: err=%v out=%+v", err, out)
		}
	})
}
