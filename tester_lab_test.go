package main

import (
	"path/filepath"
	"testing"
	"time"
)

type labRig struct {
	*spaceRig
	lab *testerLab
}

func newLabRig(t *testing.T, stateFile string) *labRig {
	t.Helper()
	savedGate := streetGateForTest
	streetGateForTest = true
	savedPath := testerLabFileForTest
	testerLabFileForTest = stateFile
	t.Cleanup(func() {
		streetGateForTest = savedGate
		testerLabFileForTest = savedPath
	})
	sr := newSpaceRig(t, newStreetGate, newTesterLab, newSeats)
	lab, _ := sr.hub.provided["tester_lab.self"].(*testerLab)
	if lab == nil {
		t.Fatal("no tester_lab module")
	}
	return &labRig{spaceRig: sr, lab: lab}
}

func TestTesterLabGateJoin(t *testing.T) {
	r := newLabRig(t, "")
	tester := r.hub.Connect(Claims{Sub: 1, Name: "Tess", Lab: true})
	admin := r.hub.Connect(Claims{Sub: 2, Name: "Austin", Adm: true})
	plain := r.hub.Connect(Claims{Sub: 3, Name: "Ada"})

	r.join(plain, gateNormal)
	drain(plain)

	// Plain player is refused with street_unavailable and stays on gateNormal.
	r.join(plain, testerLabStreet)
	errs := kinds(drain(plain), "error")
	if len(errs) != 1 || errs[0]["code"] != streetGateCode || errs[0]["message"] != streetGateText {
		t.Fatalf("plain player should be refused with %s, got %v", streetGateCode, errs)
	}
	if plain.Street() != gateNormal {
		t.Fatalf("refused player should remain on %s, got %q", gateNormal, plain.Street())
	}

	// Tester (Lab: true) is allowed in and immediately receives lab_state (tier 1, may_lock false).
	r.join(tester, testerLabStreet)
	if tester.Street() != testerLabStreet {
		t.Fatalf("Lab tester should enter %s, got %q (%v)", testerLabStreet, tester.Street(), drain(tester))
	}
	st := one2(t, drain(tester), "lab_state")
	if len(st["taken"].([]any)) != 0 || st["buttonCount"].(float64) != 0 || st["tier"].(float64) != 1 || st["may_lock"] != false {
		t.Fatalf("initial lab_state: %v", st)
	}

	// Admin (Adm: true) is allowed in and receives lab_state (tier 5, may_lock true).
	r.join(admin, testerLabStreet)
	if admin.Street() != testerLabStreet {
		t.Fatalf("Adm should enter %s, got %q (%v)", testerLabStreet, admin.Street(), drain(admin))
	}
	ast := one2(t, drain(admin), "lab_state")
	if ast["tier"].(float64) != 5 || ast["may_lock"] != true {
		t.Fatalf("admin lab_state: %v", ast)
	}
}

func TestTesterLabKeepsakesAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-tester-lab.json")
	r := newLabRig(t, path)

	tester := r.hub.Connect(Claims{Sub: 1, Name: "Tess", LabTier: 2})
	plain := r.hub.Connect(Claims{Sub: 2, Name: "Ada"})
	r.join(plain, gateNormal)
	drain(plain)

	// Non-lab player is refused with forbidden.
	r.do(plain, map[string]any{"t": "lab_keepsake", "c": "artifact_goggles"})
	if m := one2(t, drain(plain), "lab_keepsake_refused"); m["why"] != "forbidden" {
		t.Fatalf("plain player keepsake: %v", m)
	}

	// Lab tester outside LAB_TESTERS is refused with room.
	r.join(tester, gateNormal)
	drain(tester)
	r.do(tester, map[string]any{"t": "lab_keepsake", "c": "artifact_goggles"})
	if m := one2(t, drain(tester), "lab_keepsake_refused"); m["why"] != "room" {
		t.Fatalf("outside room keepsake: %v", m)
	}

	// Inside LAB_TESTERS: unknown class refused with invalid.
	r.now = r.now.Add(time.Second)
	r.join(tester, testerLabStreet)
	drain(tester)
	r.do(tester, map[string]any{"t": "lab_keepsake", "c": "pumpkin_pie"})
	if m := one2(t, drain(tester), "lab_keepsake_refused"); m["why"] != "invalid" || m["c"] != "pumpkin_pie" {
		t.Fatalf("invalid keepsake: %v", m)
	}

	// Grant first keepsake.
	r.do(tester, map[string]any{"t": "lab_keepsake", "c": "artifact_goggles"})
	ok1 := one2(t, drain(tester), "lab_keepsake_ok")
	if ok1["c"] != "artifact_goggles" || len(ok1["taken"].([]any)) != 1 || ok1["taken"].([]any)[0] != "artifact_goggles" {
		t.Fatalf("first keepsake: %v", ok1)
	}

	// Duplicate refused with taken.
	r.do(tester, map[string]any{"t": "lab_keepsake", "c": "artifact_goggles"})
	if m := one2(t, drain(tester), "lab_keepsake_refused"); m["why"] != "taken" || m["c"] != "artifact_goggles" {
		t.Fatalf("duplicate keepsake: %v", m)
	}

	// Grant second keepsake.
	r.do(tester, map[string]any{"t": "lab_keepsake", "c": "artifact_roll_of_blueprints"})
	ok2 := one2(t, drain(tester), "lab_keepsake_ok")
	taken := ok2["taken"].([]any)
	if ok2["c"] != "artifact_roll_of_blueprints" || len(taken) != 2 || taken[0] != "artifact_goggles" || taken[1] != "artifact_roll_of_blueprints" {
		t.Fatalf("second keepsake: %v", ok2)
	}

	// Duplicate of second keepsake refused.
	r.do(tester, map[string]any{"t": "lab_keepsake", "c": "artifact_roll_of_blueprints"})
	if m := one2(t, drain(tester), "lab_keepsake_refused"); m["why"] != "taken" {
		t.Fatalf("duplicate second keepsake: %v", m)
	}

	// Press button and start radio too, then verify persistence across a hub restart.
	r.do(tester, map[string]any{"t": "lab_button"})
	r.do(tester, map[string]any{"t": "lab_radio", "on": true, "pick": "region:56"})
	drain(tester)

	r2 := newLabRig(t, path)
	tester2 := r2.hub.Connect(Claims{Sub: 1, Name: "Tess", Lab: true})
	drain(tester2)
	r2.do(tester2, map[string]any{"t": "lab_sync"})
	st := one2(t, drain(tester2), "lab_state")
	if st["buttonCount"].(float64) != 1 {
		t.Fatalf("persisted buttonCount: %v", st)
	}
	if len(st["taken"].([]any)) != 2 {
		t.Fatalf("persisted taken: %v", st)
	}
	rad := st["radio"].(map[string]any)
	if rad["on"] != true || rad["pick"] != "region:56" || rad["by"] != "Tess" {
		t.Fatalf("persisted radio: %v", rad)
	}
}

func TestTesterLabButtonRebootAndRadioBroadcastsAndRateLimits(t *testing.T) {
	r := newLabRig(t, "")
	a := r.hub.Connect(Claims{Sub: 1, Name: "Tess", Lab: true})
	b := r.hub.Connect(Claims{Sub: 2, Name: "Bo", Lab: true})
	out := r.hub.Connect(Claims{Sub: 3, Name: "Cy", Lab: true})

	r.join(a, testerLabStreet)
	r.join(b, testerLabStreet)
	r.join(out, gateNormal)
	drain(a)
	drain(b)
	drain(out)

	// --- lab_button ---
	r.do(a, map[string]any{"t": "lab_button"})
	for _, cl := range []*Client{a, b} {
		m := one2(t, drain(cl), "lab_button")
		if m["by"] != "Tess" || m["gag"].(float64) != 0 || m["count"].(float64) != 1 {
			t.Fatalf("%s button 1: %v", cl.Name(), m)
		}
	}
	if len(kinds(drain(out), "lab_button")) != 0 {
		t.Fatal("lab_button should not broadcast outside LAB_TESTERS")
	}

	// Rate-limited within 2s.
	r.now = r.now.Add(time.Second)
	r.do(a, map[string]any{"t": "lab_button"})
	if len(kinds(drain(a), "lab_button")) != 0 || len(kinds(drain(b), "lab_button")) != 0 {
		t.Fatal("lab_button should be rate-limited within 2s")
	}

	// Allowed again after 2s.
	r.now = r.now.Add(labButtonEvery)
	r.do(b, map[string]any{"t": "lab_button"})
	for _, cl := range []*Client{a, b} {
		m := one2(t, drain(cl), "lab_button")
		if m["by"] != "Bo" || m["gag"].(float64) != 1 || m["count"].(float64) != 2 {
			t.Fatalf("%s button 2: %v", cl.Name(), m)
		}
	}

	// --- lab_server_reboot ---
	r.do(a, map[string]any{"t": "lab_server_reboot"})
	for _, cl := range []*Client{a, b} {
		m := one2(t, drain(cl), "lab_server_reboot")
		if m["by"] != "Tess" {
			t.Fatalf("%s reboot 1: %v", cl.Name(), m)
		}
	}
	if len(kinds(drain(out), "lab_server_reboot")) != 0 {
		t.Fatal("lab_server_reboot should not broadcast outside LAB_TESTERS")
	}

	// Rate-limited within 3s.
	r.now = r.now.Add(2 * time.Second)
	r.do(a, map[string]any{"t": "lab_server_reboot"})
	if len(kinds(drain(a), "lab_server_reboot")) != 0 || len(kinds(drain(b), "lab_server_reboot")) != 0 {
		t.Fatal("lab_server_reboot should be rate-limited within 3s")
	}

	// Allowed again after 3s.
	r.now = r.now.Add(labRebootEvery)
	r.do(b, map[string]any{"t": "lab_server_reboot"})
	for _, cl := range []*Client{a, b} {
		m := one2(t, drain(cl), "lab_server_reboot")
		if m["by"] != "Bo" {
			t.Fatalf("%s reboot 2: %v", cl.Name(), m)
		}
	}

	// --- lab_radio ---
	// Invalid pick refused.
	for _, bad := range []string{"blocks", "where", "region:abc", "track:../x", "http://x"} {
		r.do(a, map[string]any{"t": "lab_radio", "on": true, "pick": bad})
		if m := one2(t, drain(a), "lab_radio_refused"); m["why"] != "pick" {
			t.Fatalf("bad pick %q: %v", bad, m)
		}
	}
	if len(kinds(drain(b), "lab_radio")) != 0 {
		t.Fatal("invalid radio pick should not broadcast")
	}

	// Valid pick broadcasts to everyone in LAB_TESTERS.
	r.do(a, map[string]any{"t": "lab_radio", "on": true, "pick": "region:56"})
	for _, cl := range []*Client{a, b} {
		rad := one2(t, drain(cl), "lab_radio")["radio"].(map[string]any)
		if rad["on"] != true || rad["pick"] != "region:56" || rad["by"] != "Tess" ||
			rad["at"].(float64) != float64(r.now.UnixMilli()) || rad["now"].(float64) != float64(r.now.UnixMilli()) {
			t.Fatalf("%s radio on: %v", cl.Name(), rad)
		}
	}
	if len(kinds(drain(out), "lab_radio")) != 0 {
		t.Fatal("lab_radio should not broadcast outside LAB_TESTERS")
	}

	// Rate-limited within 4s for the same player.
	r.now = r.now.Add(2 * time.Second)
	r.do(a, map[string]any{"t": "lab_radio", "on": false})
	refused := one2(t, drain(a), "lab_radio_refused")
	if refused["why"] != "slow" || refused["wait_ms"].(float64) != float64((labRadioEvery-2*time.Second).Milliseconds()) {
		t.Fatalf("rate-limited radio: %v", refused)
	}
	if len(kinds(drain(b), "lab_radio")) != 0 {
		t.Fatal("rate-limited radio should not broadcast")
	}

	// Another tester (Bo) can switch it off, keeping the last pick.
	r.do(b, map[string]any{"t": "lab_radio", "on": false})
	for _, cl := range []*Client{a, b} {
		rad := one2(t, drain(cl), "lab_radio")["radio"].(map[string]any)
		if rad["on"] != false || rad["pick"] != "region:56" || rad["by"] != "Bo" {
			t.Fatalf("%s radio off: %v", cl.Name(), rad)
		}
	}

	// After 4s, Tess turns it back on with no pick -> resumes region:56 from the top.
	r.now = r.now.Add(labRadioEvery)
	r.do(a, map[string]any{"t": "lab_radio", "on": true})
	for _, cl := range []*Client{a, b} {
		rad := one2(t, drain(cl), "lab_radio")["radio"].(map[string]any)
		if rad["on"] != true || rad["pick"] != "region:56" || rad["by"] != "Tess" || rad["at"].(float64) != float64(r.now.UnixMilli()) {
			t.Fatalf("%s radio resume: %v", cl.Name(), rad)
		}
	}
}

func TestTesterLabCodeSeatUnlock(t *testing.T) {
	r := newLabRig(t, "")
	tester := r.hub.Connect(Claims{Sub: 1, Name: "Tess", Lab: true})
	admin := r.hub.Connect(Claims{Sub: 2, Name: "Austin", Adm: true})
	plain := r.hub.Connect(Claims{Sub: 3, Name: "Ada"})

	for _, cl := range []*Client{tester, admin, plain} {
		r.join(cl, gateNormal)
	}
	drain(tester)
	drain(admin)
	drain(plain)

	// Lab: true and LabTier: 2 may sit in codeSeat.
	tier2 := r.hub.Connect(Claims{Sub: 4, Name: "T2", LabTier: 2})
	r.join(tier2, gateNormal)
	drain(tier2)
	drain(plain)

	r.do(tester, map[string]any{"t": "seat", "f": codeSeat, "pose": "sit_ground", "side": 1})
	if got := kinds(drain(plain), "seated"); len(got) != 1 || got[0]["seat"].(map[string]any)["f"] != codeSeat {
		t.Fatalf("Lab tester should sit in codeSeat, got %v", got)
	}
	drain(admin)

	r.do(tier2, map[string]any{"t": "seat", "f": codeSeat, "pose": "sit_ground", "side": 1})
	if got := kinds(drain(plain), "seated"); len(got) != 1 || got[0]["seat"].(map[string]any)["f"] != codeSeat {
		t.Fatalf("LabTier 2 tester should sit in codeSeat, got %v", got)
	}
	drain(admin)
	drain(tester)

	// Adm: true may sit in codeSeat.
	r.do(admin, map[string]any{"t": "seat", "f": codeSeat, "pose": "sit_ground", "side": -1})
	if got := kinds(drain(plain), "seated"); len(got) != 1 || got[0]["seat"].(map[string]any)["f"] != codeSeat {
		t.Fatalf("Adm should sit in codeSeat, got %v", got)
	}
	drain(tester)

	// Plain player without Team, Lab, or Adm is refused bad_seat.
	r.do(plain, map[string]any{"t": "seat", "f": codeSeat, "pose": "sit_ground", "side": 1})
	if errs := kinds(drain(plain), "error"); len(errs) != 1 || errs[0]["code"] != "bad_seat" {
		t.Fatalf("plain player should be refused bad_seat, got %v", errs)
	}
	if got := kinds(drain(tester), "seated"); len(got) != 0 {
		t.Fatalf("refused plain player should not broadcast seated, got %v", got)
	}
}

func TestTesterLabTierResolution(t *testing.T) {
	r := newLabRig(t, "")
	cases := []struct {
		name        string
		claims      Claims
		wantTier    int
		wantLab     bool
		wantMayLock bool
	}{
		{"plain", Claims{Sub: 10, Name: "Plain"}, 0, false, false},
		{"negative tier", Claims{Sub: 11, Name: "Neg", LabTier: -3}, 0, false, false},
		{"legacy lab", Claims{Sub: 12, Name: "Legacy", Lab: true}, 1, true, false},
		{"legacy lab with negative tier", Claims{Sub: 13, Name: "LegNeg", Lab: true, LabTier: -1}, 1, true, false},
		{"tier 1", Claims{Sub: 14, Name: "T1", LabTier: 1}, 1, true, false},
		{"tier 2", Claims{Sub: 15, Name: "T2", LabTier: 2}, 2, true, false},
		{"tier 3", Claims{Sub: 16, Name: "T3", LabTier: 3}, 3, true, false},
		{"tier 4", Claims{Sub: 17, Name: "T4", LabTier: 4}, 4, true, false},
		{"tier 5", Claims{Sub: 18, Name: "T5", LabTier: 5}, 5, true, true},
		{"tier clamped high", Claims{Sub: 19, Name: "High", LabTier: 99}, 5, true, true},
		{"admin", Claims{Sub: 20, Name: "Adm", Adm: true}, 5, true, true},
		{"admin overrides lower tier", Claims{Sub: 21, Name: "AdmLow", Adm: true, LabTier: 2}, 5, true, true},
	}

	for _, tc := range cases {
		cl := r.hub.Connect(tc.claims)
		if cl.labTier != tc.wantTier || cl.lab != tc.wantLab {
			t.Fatalf("%s: got labTier=%d lab=%v, want labTier=%d lab=%v", tc.name, cl.labTier, cl.lab, tc.wantTier, tc.wantLab)
		}
		drain(cl)
		if !tc.wantLab {
			r.join(cl, testerLabStreet)
			if errs := kinds(drain(cl), "error"); len(errs) != 1 || errs[0]["code"] != streetGateCode {
				t.Fatalf("%s: should be refused %s, got %v", tc.name, testerLabStreet, errs)
			}
			continue
		}
		r.join(cl, testerLabStreet)
		st := one2(t, drain(cl), "lab_state")
		if int(st["tier"].(float64)) != tc.wantTier || st["may_lock"] != tc.wantMayLock {
			t.Fatalf("%s OnJoin lab_state: got tier=%v may_lock=%v, want %d %v", tc.name, st["tier"], st["may_lock"], tc.wantTier, tc.wantMayLock)
		}
		r.do(cl, map[string]any{"t": "lab_sync"})
		st2 := one2(t, drain(cl), "lab_state")
		if int(st2["tier"].(float64)) != tc.wantTier || st2["may_lock"] != tc.wantMayLock {
			t.Fatalf("%s lab_sync lab_state: got tier=%v may_lock=%v, want %d %v", tc.name, st2["tier"], st2["may_lock"], tc.wantTier, tc.wantMayLock)
		}
	}
}

func TestTesterLabTierGatedKeepsakes(t *testing.T) {
	r := newLabRig(t, "")
	t1 := r.hub.Connect(Claims{Sub: 1, Name: "T1", Lab: true})
	t2 := r.hub.Connect(Claims{Sub: 2, Name: "T2", LabTier: 2})
	t3 := r.hub.Connect(Claims{Sub: 3, Name: "T3", LabTier: 3})
	t4 := r.hub.Connect(Claims{Sub: 4, Name: "T4", LabTier: 4})
	for _, cl := range []*Client{t1, t2, t3, t4} {
		r.join(cl, testerLabStreet)
		drain(cl)
	}

	// Tier 1: gets blueprints, refused goggles/gameserver/depression_button with why="tier" and needTier.
	r.do(t1, map[string]any{"t": "lab_keepsake", "c": "artifact_roll_of_blueprints"})
	if ok := one2(t, drain(t1), "lab_keepsake_ok"); ok["c"] != "artifact_roll_of_blueprints" {
		t.Fatalf("tier 1 blueprints: %v", ok)
	}
	for c, need := range map[string]int{"artifact_goggles": 2, "gameserver": 3, "depression_button": 4} {
		r.do(t1, map[string]any{"t": "lab_keepsake", "c": c})
		m := one2(t, drain(t1), "lab_keepsake_refused")
		if m["why"] != "tier" || m["c"] != c || int(m["needTier"].(float64)) != need {
			t.Fatalf("tier 1 %s refusal: %v (want needTier %d)", c, m, need)
		}
	}

	// Tier 2: gets goggles, refused gameserver.
	r.do(t2, map[string]any{"t": "lab_keepsake", "c": "artifact_goggles"})
	if ok := one2(t, drain(t2), "lab_keepsake_ok"); ok["c"] != "artifact_goggles" {
		t.Fatalf("tier 2 goggles: %v", ok)
	}
	r.do(t2, map[string]any{"t": "lab_keepsake", "c": "gameserver"})
	if m := one2(t, drain(t2), "lab_keepsake_refused"); m["why"] != "tier" || int(m["needTier"].(float64)) != 3 {
		t.Fatalf("tier 2 gameserver refusal: %v", m)
	}

	// Tier 3: gets gameserver, refused depression_button.
	r.do(t3, map[string]any{"t": "lab_keepsake", "c": "gameserver"})
	if ok := one2(t, drain(t3), "lab_keepsake_ok"); ok["c"] != "gameserver" {
		t.Fatalf("tier 3 gameserver: %v", ok)
	}
	r.do(t3, map[string]any{"t": "lab_keepsake", "c": "depression_button"})
	if m := one2(t, drain(t3), "lab_keepsake_refused"); m["why"] != "tier" || int(m["needTier"].(float64)) != 4 {
		t.Fatalf("tier 3 depression_button refusal: %v", m)
	}

	// Tier 4: gets depression_button.
	r.do(t4, map[string]any{"t": "lab_keepsake", "c": "depression_button"})
	if ok := one2(t, drain(t4), "lab_keepsake_ok"); ok["c"] != "depression_button" {
		t.Fatalf("tier 4 depression_button: %v", ok)
	}
}

func TestTesterLabRadioLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-tester-lab.json")
	r := newLabRig(t, path)

	t5 := r.hub.Connect(Claims{Sub: 1, Name: "Chief", LabTier: 5})
	t2 := r.hub.Connect(Claims{Sub: 2, Name: "Beta", LabTier: 2})
	adm := r.hub.Connect(Claims{Sub: 3, Name: "Austin", Adm: true})
	plain := r.hub.Connect(Claims{Sub: 4, Name: "Ada"})

	r.join(plain, gateNormal)
	drain(plain)

	// Non-lab player refused with forbidden.
	r.do(plain, map[string]any{"t": "lab_radio_lock", "locked": true})
	if m := one2(t, drain(plain), "lab_radio_refused"); m["why"] != "forbidden" {
		t.Fatalf("plain lock: %v", m)
	}

	// Tier 5 outside LAB_TESTERS refused with room.
	r.join(t5, gateNormal)
	drain(t5)
	r.do(t5, map[string]any{"t": "lab_radio_lock", "locked": true})
	if m := one2(t, drain(t5), "lab_radio_refused"); m["why"] != "room" {
		t.Fatalf("outside room lock: %v", m)
	}

	r.now = r.now.Add(time.Second)
	for _, cl := range []*Client{t5, t2, adm} {
		r.join(cl, testerLabStreet)
		drain(cl)
	}

	// Missing locked bool refused with invalid.
	r.do(t5, map[string]any{"t": "lab_radio_lock"})
	if m := one2(t, drain(t5), "lab_radio_refused"); m["why"] != "invalid" {
		t.Fatalf("missing locked: %v", m)
	}

	// Tier 2 cannot lock -> refused with why="lock".
	r.do(t2, map[string]any{"t": "lab_radio_lock", "locked": true})
	if m := one2(t, drain(t2), "lab_radio_refused"); m["why"] != "lock" || m["text"] != labTextNoLock {
		t.Fatalf("tier 2 lock attempt: %v", m)
	}
	if len(kinds(drain(t5), "lab_radio")) != 0 {
		t.Fatal("failed lock should not broadcast")
	}

	// Tier 5 locks radio -> broadcasts locked=true, locked_by="Chief".
	r.do(t5, map[string]any{"t": "lab_radio_lock", "locked": true})
	for _, cl := range []*Client{t5, t2, adm} {
		rad := one2(t, drain(cl), "lab_radio")["radio"].(map[string]any)
		if rad["locked"] != true || rad["locked_by"] != "Chief" {
			t.Fatalf("%s locked view: %v", cl.Name(), rad)
		}
	}

	// Locked: Tier 2 radio change refused with why="locked".
	r.do(t2, map[string]any{"t": "lab_radio", "on": true, "pick": "region:56"})
	if m := one2(t, drain(t2), "lab_radio_refused"); m["why"] != "locked" || m["text"] != "Chief locked the radio." {
		t.Fatalf("locked radio refusal: %v", m)
	}
	if len(kinds(drain(t5), "lab_radio")) != 0 {
		t.Fatal("refused locked radio change should not broadcast")
	}

	// Locked: Tier 5 and Admin may still change radio without rate-limit wait.
	r.do(t5, map[string]any{"t": "lab_radio", "on": true, "pick": "region:56"})
	r.do(t5, map[string]any{"t": "lab_radio", "on": true, "pick": "region:63"})
	r.do(adm, map[string]any{"t": "lab_radio", "on": false})
	if rads := kinds(drain(t2), "lab_radio"); len(rads) != 3 || rads[2]["radio"].(map[string]any)["by"] != "Austin" {
		t.Fatalf("keepers' radio changes while locked: %v", rads)
	}
	drain(t5)
	drain(adm)

	// Verify lock state persists across a hub restart.
	r2 := newLabRig(t, path)
	t5b := r2.hub.Connect(Claims{Sub: 1, Name: "Chief", LabTier: 5})
	drain(t5b)
	r2.do(t5b, map[string]any{"t": "lab_sync"})
	st := one2(t, drain(t5b), "lab_state")
	rad := st["radio"].(map[string]any)
	if rad["locked"] != true || rad["locked_by"] != "Chief" {
		t.Fatalf("persisted radio lock: %v", rad)
	}

	// Tier 5 unlocks radio -> broadcasts locked=false, locked_by="", then Tier 2 change succeeds.
	r.do(t5, map[string]any{"t": "lab_radio_lock", "locked": false})
	for _, cl := range []*Client{t5, t2, adm} {
		rad := one2(t, drain(cl), "lab_radio")["radio"].(map[string]any)
		if rad["locked"] != false || rad["locked_by"] != "" {
			t.Fatalf("%s unlocked view: %v", cl.Name(), rad)
		}
	}

	r.do(t2, map[string]any{"t": "lab_radio", "on": true, "pick": "region:56"})
	for _, cl := range []*Client{t5, t2, adm} {
		rad := one2(t, drain(cl), "lab_radio")["radio"].(map[string]any)
		if rad["on"] != true || rad["pick"] != "region:56" || rad["by"] != "Beta" {
			t.Fatalf("%s radio after unlock: %v", cl.Name(), rad)
		}
	}
}

func TestTesterLabWeirdDoorStreets(t *testing.T) {
	r := newLabRig(t, "")
	plain := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	t3 := r.hub.Connect(Claims{Sub: 2, Name: "T3", LabTier: 3})
	t4 := r.hub.Connect(Claims{Sub: 3, Name: "T4", LabTier: 4})
	adm := r.hub.Connect(Claims{Sub: 4, Name: "Austin", Adm: true})

	r.join(plain, gateNormal)
	r.join(t3, gateNormal)

	// All 4 Tier-4 Weird Door mystery rooms must be refused for plain and Tier 1-3,
	// and allowed for Tier 4+ and Admins (M7).
	for _, s := range []string{"GNV1T7PCUM53T25", "GA9L33D5CNE3I0J", "GA96OS42D6F3M9P", "GIFPV9EMLT72DP4"} {
		if !gateRefused(t, r.spaceRig, plain, s) {
			t.Fatalf("plain player should be refused %s", s)
		}
		if !gateRefused(t, r.spaceRig, t3, s) {
			t.Fatalf("tier 3 tester should be refused %s", s)
		}
		if gateRefused(t, r.spaceRig, t4, s) {
			t.Fatalf("tier 4 tester should be allowed into %s", s)
		}
		if gateRefused(t, r.spaceRig, adm, s) {
			t.Fatalf("admin should be allowed into %s", s)
		}
	}
}

// The arcade cottages (data/streets.json class lab_home): in for any tester and an administrator, out for everyone else,
// even beside a tester already standing there.
func TestTesterLabHomes(t *testing.T) {
	const home = "GLABHOMEFORTEST"
	streetIndex[home], streetRefused[home] = true, labHomeClass
	t.Cleanup(func() { delete(streetIndex, home); delete(streetRefused, home) })
	r := newLabRig(t, "")
	plain := r.hub.Connect(Claims{Sub: 1, Name: "Ada"})
	r.join(plain, gateNormal)
	for i, c := range []Claims{{LabTier: 1}, {LabTier: 4}, {Lab: true}, {Adm: true}} {
		c.Sub, c.Name = int64(i+2), "In"
		in := r.hub.Connect(c)
		if gateRefused(t, r.spaceRig, in, home) {
			t.Fatalf("%+v should be let into an arcade cottage", c)
		}
		if !gateRefused(t, r.spaceRig, plain, home) {
			t.Fatalf("a player who is no tester got into an arcade cottage")
		}
		if plain.Street() == home {
			t.Fatalf("the refused player stands in the cottage")
		}
	}
	// Not even by an administrator's teleport, which opens every other street once.
	plain.tpTo = home
	if !gateRefused(t, r.spaceRig, plain, home) {
		t.Fatalf("an administrator's teleport put a player who is no tester in an arcade cottage")
	}
	plain.tpTo = ""
	// The game's own table never lists one as an ordinary street.
	for _, s := range []string{"GLI10NU4CT71617", "GLI11DPLDT71MD4"} {
		if streetIndex[s] && streetRefused[s] != labHomeClass {
			t.Fatalf("%s is in data/streets.json without the class %s", s, labHomeClass)
		}
	}
}
