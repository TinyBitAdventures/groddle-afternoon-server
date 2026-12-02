package main

// Group Hall upgrades (ours, Austin 2026-12-02: "Let's build it"; the game's
// public/js/group-hall-upgrades.js). quest.js 1866-1870 names a job of type 4
// "Group Hall expansion!" and leaves its effect empty; Tiny Speck's 2011-06-01
// post put Community Gardens and Machine Rooms in the Group Halls to come, and
// Stoot said "mining areas inside group halls are on the drawing board"
// (forum ideas/8178). Here a built hall's group builds it up with projects of
// kind "hallup" on the hall's own street, in order: "garden" (a Community
// Garden's bed, shared by the members as a public garden's, gardens.go) and
// then "mining" (four rocks, objects.go's upgrade layout).
//
// Who may put things in: whoever stands on the hall street, which only the
// group's members can (group_hall_streets.go hallGate). Each upgrade waits for
// the hall to be owned and for the one before it (gate). Once built, the
// street's layout is the last upgrade's (upgradeOn), as a street upgrade's is.

const (
	hallUpTextNoHall = "This group hall isn't built yet."                        // ours, as hallTextNotBuilt
	hallUpTextAfter  = "Your group has to finish the hall's last project first." // ours
)

// hallUpgradeGate is why a hall upgrade takes nothing yet ("" when it may).
func (m *projects) hallUpgradeGate(job projJob) string {
	if r := m.st.Jobs[job.Hall]; r == nil || r.Hall == nil || !r.Hall.Owned {
		return hallUpTextNoHall
	}
	if job.After != "" {
		if r := m.st.Jobs[job.After]; r == nil || r.Done <= 0 {
			return hallUpTextAfter
		}
	}
	return ""
}

// hallUpgradeLevel is how many upgrades stand under (and including) hall upgrade id.
func (m *projects) hallUpgradeLevel(id string) int {
	level := 0
	for seen := 0; id != "" && seen < 16; seen++ {
		job, ok := m.t.Jobs[id]
		if !ok || job.Kind != "hallup" {
			break
		}
		level++
		id = job.After
	}
	return level
}
