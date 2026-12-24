package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// groupSite answers a start's checks as the site does (LedgerHall::check): the hall's group as it is now,
// "" for one that is gone, nothing while it cannot be reached, no group at all from an older site.
type groupSite struct {
	groups  map[int64]hallGroup
	orphans map[string]int64
	silent  bool
	older   bool
	calls   []string
}

func (s *groupSite) hall(a hallAsk) hallAnswer {
	s.calls = append(s.calls, a.Op+":"+a.Job)
	if s.silent {
		return hallAnswer{}
	}
	ans := hallAnswer{Status: "settled", Orphan: s.orphans[a.ID]}
	if !s.older {
		g, ok := s.groups[a.Group]
		if !ok {
			g = hallGroup{Private: true} // LedgerHall::group: a group since deleted keeps its id, no name
		}
		g.ID = a.Group
		ans.Group = &g
	}
	return ans
}

const (
	startJob   = "694"
	startJob2  = "692"
	startGroup = int64(12)
	startOther = int64(13)
)

// startState writes a state file with two halls: one built, one still being built (no clock left to run).
func startState(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "projects.json")
	st := newProjState()
	st.Jobs[startJob] = &projRow{Got: map[string]int64{}, Done: 5, Hall: &projHall{Claim: "job-g-a-1", By: 1, ByName: "Ada", Owned: true, Group: hallGroup{ID: startGroup, Name: "Ada Pals"}}}
	st.Jobs[startJob2] = &projRow{Got: map[string]int64{}, Phase: 1, Hall: &projHall{Claim: "job-g-a-2", By: 2, ByName: "Bo", Group: hallGroup{ID: startOther, Name: "Bo Bunch"}}}
	// The run before stopped with a check still waiting: the start asks it anew.
	st.Halls["check:job-g-a-1"] = &hallAsk{Op: "check", ID: "job-g-a-1", Job: startJob, Player: 1, Group: startGroup}
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// startHalls is a server starting on that file with its site set, as the flags set it.
func startHalls(t *testing.T, path string, site hallSite) *projRig {
	t.Helper()
	r := &projRig{t: t, led: newFakeProjectLedger(), now: time.Unix(1_700_000_000, 0)}
	saved := modules
	modules = []moduleFactory{func(h *Hub) Module {
		h.afterFunc = func(d time.Duration, fn func()) func() bool {
			tm := &rigTimer{d: d, fn: fn}
			r.timers = append(r.timers, tm)
			return func() bool { was := !tm.stopped; tm.stopped = true; return was }
		}
		var table projTable
		if err := json.Unmarshal(projectsJSON, &table); err != nil {
			t.Fatal(err)
		}
		r.m = newProjectsWith(h, table, path)
		r.m.ledger, r.m.halls = r.led, site
		r.m.spawn = func(fn func()) { fn() }
		return r.m
	}, func(h *Hub) Module { return newChannels(h) }}
	r.hub = NewHub(func() time.Time { return r.now })
	modules = saved
	return r
}

func (r *projRig) hallNames() string {
	return r.m.st.Jobs[startJob].Hall.Group.shown() + "|" + r.m.st.Jobs[startJob2].Hall.Group.shown()
}

func fileOf(t *testing.T, path string) string {
	t.Helper()
	flushStateWrites(path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A group renamed while the server was off, or before renames reached halls: the next start puts its name on the
// hall with nobody online, built or still being built, and keeps it; a start with nothing to change writes nothing.
func TestAStartGivesEveryHallItsGroupsNameNow(t *testing.T) {
	path := startState(t)
	site := &groupSite{groups: map[int64]hallGroup{startGroup: {Name: "Zebra Club"}, startOther: {Name: "Bo Bunch", Private: true}}}
	r := startHalls(t, path, site)
	r.settle()
	if got := r.hallNames(); got != "Zebra Club|A Private Group" {
		t.Fatalf("after the start: %s", got)
	}
	if len(site.calls) != 2 || len(r.m.st.Halls) != 0 {
		t.Fatalf("each hall asked once: %v, waiting %v", site.calls, r.m.st.Halls)
	}
	// What a player sees: the sign and the board read the row.
	r.hub.mu.Lock()
	row := r.m.rowJSON(startJob, r.m.st.Jobs[startJob], 9)
	r.hub.mu.Unlock()
	if n := row["hall"].(map[string]any)["group"].(map[string]any)["name"]; n != "Zebra Club" {
		t.Fatalf("the row says %v", n)
	}
	if s := fileOf(t, path); !strings.Contains(s, "Zebra Club") || strings.Contains(s, "Ada Pals") {
		t.Fatal("the new name is not in the state file")
	}
	// Again, nothing changed since: the file is not written.
	if err := os.WriteFile(path+".before", []byte(fileOf(t, path)), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1_600_000_000, 0)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	r2 := startHalls(t, path, site)
	r2.settle()
	flushStateWrites(path)
	st, err := os.Stat(path)
	if err != nil || !st.ModTime().Equal(old) {
		t.Fatalf("a start with nothing to change wrote the file: %v %v", st.ModTime(), err)
	}
	if got := r2.hallNames(); got != "Zebra Club|A Private Group" {
		t.Fatalf("after the second start: %s", got)
	}
}

// Someone already standing at the hall's board when the answer comes is told, as by a live rename.
func TestAStartsNewNameReachesWhoIsOnline(t *testing.T) {
	site := &groupSite{silent: true, groups: map[int64]hallGroup{startGroup: {Name: "Zebra Club"}, startOther: {Name: "Bo Bunch"}}}
	r := startHalls(t, startState(t), site)
	r.settle()
	bo := r.player(2, "Bo", hallBoard)
	r.settle() // a connect asks again at once; the site is still away
	drain(bo)
	site.silent = false
	fireChecks(r)
	if row := lastRow(t, drain(bo), startJob); row == nil || row["hall"].(map[string]any)["group"].(map[string]any)["name"] != "Zebra Club" {
		t.Fatalf("Bo reads %v", row)
	}
}

// fireChecks runs the waits before a try again, once.
func fireChecks(r *projRig) {
	for _, tm := range append([]*rigTimer{}, r.timers...) {
		if tm.d > 0 && tm.d <= time.Minute && !tm.stopped {
			tm.stopped = true
			tm.fn()
		}
	}
	r.settle()
}

// The site cannot be reached at the start: the halls keep the names they have, and take the new one once it answers.
func TestAStartWithTheSiteAwayKeepsNamesAndAsksAgain(t *testing.T) {
	path := startState(t)
	site := &groupSite{silent: true, groups: map[int64]hallGroup{startGroup: {Name: "Zebra Club"}, startOther: {Name: "Bo Bunch"}}}
	r := startHalls(t, path, site)
	r.settle()
	fireChecks(r)
	if got := r.hallNames(); got != "Ada Pals|Bo Bunch" {
		t.Fatalf("while the site is away: %s", got)
	}
	site.silent = false
	fireChecks(r)
	if got := r.hallNames(); got != "Zebra Club|Bo Bunch" {
		t.Fatalf("once it answers: %s", got)
	}
	if s := fileOf(t, path); !strings.Contains(s, "Zebra Club") {
		t.Fatal("not kept")
	}
}

// A group the site does not have, one an older site does not name, and a name the site's own rules refuse: the hall
// keeps the name it has.
func TestAStartNeverBlanksAName(t *testing.T) {
	for what, site := range map[string]*groupSite{
		"gone":     {groups: map[int64]hallGroup{}},
		"older":    {older: true},
		"filtered": {groups: map[int64]hallGroup{startGroup: {Name: "Shit Club"}, startOther: {Name: "Bo\u0007Bunch"}}},
	} {
		path := startState(t)
		// A first start writes what every start sets up; the one under test then has only the names to change.
		startHalls(t, path, &groupSite{older: true}).settle()
		before := fileOf(t, path)
		r := startHalls(t, path, site)
		r.settle()
		if got := r.hallNames(); got != "Ada Pals|Bo Bunch" {
			t.Fatalf("%s: %s", what, got)
		}
		if fileOf(t, path) != before {
			t.Fatalf("%s: the file was written", what)
		}
	}
	// A group that ended is still caught at the start, its hall's name kept.
	site := &groupSite{groups: map[int64]hallGroup{startOther: {Name: "Bo Bunch"}}, orphans: map[string]int64{"job-g-a-1": 1_699_999_000}}
	r := startHalls(t, startState(t), site)
	r.settle()
	if h := r.m.st.Jobs[startJob].Hall; h.Orphan != 1_699_999_000_000 || h.Group.Name != "Ada Pals" {
		t.Fatalf("a hall whose group ended: %+v", h)
	}
}

// A rename that comes in while the site's older answer is on its way stands.
func TestALiveRenameBeatsTheStartsAnswer(t *testing.T) {
	site := &groupSite{groups: map[int64]hallGroup{startGroup: {Name: "Second Name"}, startOther: {Name: "Bo Bunch"}}}
	r := startHalls(t, startState(t), site)
	// The answers wait for the hub (h.After(0)); the rename's call gets there first.
	if code, _ := groupRenameService(r.hub, []byte(`{"group":12,"name":"Third Name","by":"Ada"}`)); code != 200 {
		t.Fatalf("rename %d", code)
	}
	r.settle()
	if got := r.hallNames(); got != "Third Name|Bo Bunch" {
		t.Fatalf("the answer took the newer name back: %s", got)
	}
}
