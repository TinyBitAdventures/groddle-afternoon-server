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

	// Tester (Lab: true) is allowed in and immediately receives lab_state.
	r.join(tester, testerLabStreet)
	if tester.Street() != testerLabStreet {
		t.Fatalf("Lab tester should enter %s, got %q (%v)", testerLabStreet, tester.Street(), drain(tester))
	}
	st := one2(t, drain(tester), "lab_state")
	if len(st["taken"].([]any)) != 0 || st["buttonCount"].(float64) != 0 {
		t.Fatalf("initial lab_state: %v", st)
	}

	// Admin (Adm: true) is allowed in and receives lab_state.
	r.join(admin, testerLabStreet)
	if admin.Street() != testerLabStreet {
		t.Fatalf("Adm should enter %s, got %q (%v)", testerLabStreet, admin.Street(), drain(admin))
	}
	_ = one2(t, drain(admin), "lab_state")
}

func TestTesterLabKeepsakesAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "realtime-tester-lab.json")
	r := newLabRig(t, path)

	tester := r.hub.Connect(Claims{Sub: 1, Name: "Tess", Lab: true})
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

	// Lab: true may sit in codeSeat.
	r.do(tester, map[string]any{"t": "seat", "f": codeSeat, "pose": "sit_ground", "side": 1})
	if got := kinds(drain(plain), "seated"); len(got) != 1 || got[0]["seat"].(map[string]any)["f"] != codeSeat {
		t.Fatalf("Lab tester should sit in codeSeat, got %v", got)
	}
	drain(admin)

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
