package main

import (
	"path/filepath"
	"testing"
	"time"
)

// A restart mid-season keeps the tree's row: what was given, its helpers and their ornaments.
func TestTreeRowSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "projects.json")
	saved, savedDate := glitchmasTreeForTest, seasonDateForTest
	glitchmasTreeForTest, seasonDateForTest = true, ""
	t.Cleanup(func() { glitchmasTreeForTest, seasonDateForTest = saved, savedDate })
	at := pacific(2026, time.December, 15, 12, 0)
	r := newProjRig(t, path, newFakeProjectLedger(), at)
	r.player(1, "Ada", treeStreet)
	const id = "xmas-tree-2026"
	if r.m.st.Seasons[id] == nil {
		t.Fatal("the tree is set out")
	}
	row := r.m.row(id)
	row.Got["gx101"] = 5
	r.m.contribute(row, 1, "Ada", 25, "")
	r.m.save()
	flushStateWrites(path)

	r2 := newProjRig(t, path, newFakeProjectLedger(), at.Add(time.Hour))
	got := r2.m.st.Jobs[id]
	if got == nil || got.Got["gx101"] != 5 || len(treeHelpers(got)) != 1 || len(got.Hung) != 1 {
		t.Fatalf("the row after a restart: %+v", got)
	}
}
