package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRestartNoticeCountsHoldsAndIsCalledOff(t *testing.T) {
	r := newTradeRig(t, "off")
	saved := modules
	modules = []moduleFactory{newRestartNotice}
	h := NewHub(func() time.Time { return r.now })
	modules = saved
	var fires []func()
	h.afterFunc = func(d time.Duration, fn func()) func() bool {
		if d == restartIn+restartGrace {
			fires = append(fires, fn)
		}
		return func() bool { return true }
	}
	in := func(cl *Client) string {
		var out []string
		for _, m := range kinds(drain(cl), "restart_notice") {
			out = append(out, fmt.Sprint(m["in"]))
		}
		return strings.Join(out, ",")
	}
	ada := h.Connect(Claims{Sub: 1, Name: "Ada"})
	if got := in(ada); got != "" {
		t.Fatalf("a notice with no restart: %q", got)
	}
	h.AnnounceRestart()
	if got := in(ada); got != "30" || h.RestartLeft() != 30 {
		t.Fatalf("Ada was told %q, %d left", got, h.RestartLeft())
	}
	// Someone who comes in meanwhile hears what is left; a second signal starts nothing over.
	r.now = r.now.Add(12 * time.Second)
	bo := h.Connect(Claims{Sub: 2, Name: "Bo"})
	h.AnnounceRestart()
	if got := in(bo) + "|" + in(ada); got != "18|" {
		t.Fatalf("told %q", got)
	}
	if h.restartHoldLocked() == "" {
		t.Fatal("nothing is held")
	}
	// The time is up and no restart comes: still held a while, then called off for everyone.
	r.now = r.now.Add(20 * time.Second)
	if h.RestartLeft() != 0 || h.restartHoldLocked() == "" {
		t.Fatal("the hold ended with the count")
	}
	fires[0]()
	if got := in(ada) + "|" + in(bo); got != "0|0" || h.restartHoldLocked() != "" {
		t.Fatalf("called off: %q", got)
	}
	// An old notice's timer never ends a new one.
	h.AnnounceRestart()
	fires[0]()
	if h.restartHoldLocked() == "" {
		t.Fatal("the first notice's timer ended the second")
	}
}

func TestNoTradeStartsInTheRestartNotice(t *testing.T) {
	r := newTradeRig(t, "off")
	ada, bo := r.two()
	r.hub.AnnounceRestart()
	drain(ada)
	r.do(ada, map[string]any{"t": "trade_start", "id": 2})
	errs := kinds(drain(ada), "error")
	if len(errs) != 1 || errs[0]["message"] != restartHoldText || r.m.of[1] != nil || len(kinds(drain(bo), "trade_open")) != 0 {
		t.Fatalf("Ada got %v", errs)
	}
	r.fire(restartIn + restartGrace)
	r.do(ada, map[string]any{"t": "trade_start", "id": 2})
	if r.m.of[1] == nil {
		t.Fatal("no trade once it was called off")
	}
	// One already open plays on.
	r.hub.AnnounceRestart()
	if r.m.of[1] == nil {
		t.Fatal("the notice closed an open trade")
	}
}

func TestRacesInTheRestartNotice(t *testing.T) {
	r := newRaceRig(t)
	ada, bo := r.hub.Connect(Claims{Sub: 1, Name: "Ada"}), r.hub.Connect(Claims{Sub: 2, Name: "Bo"})
	r.at(ada, "GA1", 0, 0)
	r.at(bo, "GA1", 0, 0)
	challenge := func() { r.do(ada, map[string]any{"t": "race_challenge", "course": "grab_em_good"}) }
	challenge()
	if len(r.m.invites) != 1 {
		t.Fatal("no challenge")
	}
	// Even one that was accepted and starts in five seconds is off, the ticket back.
	r.do(bo, map[string]any{"t": "race_accept", "from": 1})
	drain(ada)
	r.hub.AnnounceRestart()
	failed := kinds(drain(ada), "race_failed")
	if len(r.m.invites) != 0 || len(failed) != 1 || failed[0]["refund"] != true || failed[0]["text"] != restartOffText {
		t.Fatalf("Ada got %v", failed)
	}
	r.fire(raceStartDelay)
	if len(r.m.matches) != 0 {
		t.Fatal("the race started all the same")
	}
	r.now = r.now.Add(5 * time.Second)
	challenge()
	if got := kinds(drain(ada), "race_refused"); len(got) != 1 || got[0]["text"] != restartHoldText || len(r.m.invites) != 0 {
		t.Fatalf("a new challenge got %v", got)
	}
}

// The real binary: SIGUSR1 announces and never ends it, /healthz says so, and deploy/install-remote.sh's own
// steps on the host (its REMOTE block, with a stand-in systemctl) give the seconds to wait.
func TestTheDeployTellsTheRunningServer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the server")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "server")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	secret := filepath.Join(dir, "realtime.secret")
	os.WriteFile(secret, []byte(testSecret), 0o600)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	cmd := exec.Command(bin, "-addr", addr, "-secret-file", secret, "-chatlog-dir", filepath.Join(dir, "chatlog"), "-health-dir", filepath.Join(dir, "health"))
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	health := func() map[string]any {
		res, err := http.Get("http://" + addr + "/healthz")
		if err != nil {
			return nil
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		return m
	}
	for i := 0; health() == nil; i++ {
		if i > 100 {
			t.Fatal("the server never answered")
		}
		time.Sleep(50 * time.Millisecond)
	}

	sh, err := os.ReadFile("deploy/install-remote.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?s)<<'REMOTE' \|\| true\n(.*?)\nREMOTE\n`).FindSubmatch(sh)
	if m == nil {
		t.Fatal("no REMOTE block in install-remote.sh")
	}
	remote := strings.ReplaceAll(string(m[1]), "127.0.0.1:8793", addr)
	os.WriteFile(filepath.Join(dir, "systemctl"), []byte(fmt.Sprintf("#!/bin/sh\necho %d\n", cmd.Process.Pid)), 0o755)
	run := func(script string) string {
		c := exec.Command("sh", "-s")
		c.Stdin = strings.NewReader(script)
		c.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
		out, err := c.Output()
		if err != nil {
			t.Fatalf("the host's steps: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	if got := run(remote); got != "0 0" || health()["restarting"] != float64(0) {
		t.Fatalf("nobody online gave %q, %v", got, health())
	}
	dial(t, "ws://"+addr+"/ws").send(map[string]any{"t": "auth", "ticket": ticketFor(t, 7, "Ada")})
	for i := 0; health()["players"] != float64(1); i++ {
		if i > 100 {
			t.Fatal("Ada never got in")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A server from before the notice is never signalled.
	if got := run(strings.ReplaceAll(remote, "field notice", "field no_such_field")); got != "1 old" || health()["restarting"] != float64(0) {
		t.Fatalf("an old server gave %q, %v", got, health())
	}
	if got := run(remote); got != "1 29" && got != "1 30" {
		t.Fatalf("with Ada online it gave %q", got)
	}
	if h := health(); h["notice"] != float64(30) || h["restarting"].(float64) < 25 {
		t.Fatalf("healthz %v", h)
	}
	cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("it stopped with %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("SIGTERM in the notice did not stop it")
	}
}
