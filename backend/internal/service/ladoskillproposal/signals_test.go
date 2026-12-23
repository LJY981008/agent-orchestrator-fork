package ladoskillproposal

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

func TestFolderOf(t *testing.T) {
	cases := map[string]string{
		"backend/internal/service/ladoqueue/**":        "backend/internal/service/ladoqueue",
		"backend/internal/service/ladoqueue/run*.go":   "backend/internal/service/ladoqueue",
		"backend/internal/domain/lado_queue*.go":       "backend/internal/domain",
		"backend/internal/service/ladoqueue/run.go":    "backend/internal/service/ladoqueue",
		"./frontend/src/renderer/":                     "frontend/src/renderer",
		"frontend\\src\\api\\client.ts":                "frontend/src/api",
		"backend/main.go":                              "",
		"README.md":                                    "",
		"backend/**":                                   "",
		"**/CLAUDE.md":                                 "",
		".claude/skills/queue-parts/SKILL.md":          "",
		".github/workflows/ci.yml":                     "",
		"docs/LJY-PRD/{TDD,HARNESS}.md":                "docs/LJY-PRD",
		"../outside/thing.go":                          "",
		"backend/internal/storage/sqlite/gen/*.sql.go": "backend/internal/storage/sqlite/gen",
	}
	for in, want := range cases {
		if got := folderOf(in); got != want {
			t.Errorf("folderOf(%q) = %q, want %q", in, got, want)
		}
	}
	got := foldersOf([]string{"backend/internal/a/x.go", "backend/internal/a/**", "backend/internal/b/y.go", "x.go"})
	if want := []string{"backend/internal/a", "backend/internal/b"}; !slices.Equal(got, want) {
		t.Fatalf("foldersOf = %v, want %v", got, want)
	}
}

func queueTasks(prefix string, n int, folders ...string) []mergedTask {
	if len(folders) == 0 {
		folders = []string{queueFolder}
	}
	out := make([]mergedTask, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, mergedTask{ID: domain.LadoTaskID(prefix + strconv.Itoa(i)), Title: "task " + strconv.Itoa(i), Folders: folders})
	}
	return out
}

// unrelatedTasks are n merged tasks each of its own folder.
func unrelatedTasks(n int) []mergedTask {
	out := make([]mergedTask, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, mergedTask{ID: domain.LadoTaskID("u" + strconv.Itoa(i)), Folders: []string{"frontend/src/u" + strconv.Itoa(i)}})
	}
	return out
}

func queueKnowledge(prefix string, n int) []ladoknowledge.SourceNote {
	out := make([]ladoknowledge.SourceNote, 0, n)
	for i := 1; i <= n; i++ {
		out = append(out, ladoknowledge.SourceNote{Slug: prefix + strconv.Itoa(i), Title: "note", Sources: []string{queueFolder + "/f.go"}})
	}
	return out
}

func skillNote(id int64, kind domain.LadoSkillNoteKind, skill, task string) domain.LadoSkillNote {
	return domain.LadoSkillNote{
		ID: domain.LadoSkillNoteID(id), ProjectID: testProject, TaskID: domain.LadoTaskID(task),
		Kind: kind, Skill: skill, State: domain.LadoSkillNoteOpen, Wrong: "wrong", Right: "right",
	}
}

var testSkills = map[string]string{"queue-parts": "queue-parts", "review-loop": "Review-Loop"}

func TestJudgeThresholds(t *testing.T) {
	settings := domain.DefaultLadoSkillProposalSettings(testProject)
	cases := []struct {
		name string
		snap snapshot
		// want are the targets of the groups that reach the thresholds.
		want []string
	}{
		{
			name: "four merged tasks and three knowledge notes make a create group",
			snap: snapshot{Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 3)},
			want: []string{"create:" + queueFolder},
		},
		{
			name: "two knowledge notes and no candidate report do not",
			snap: snapshot{Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 2)},
		},
		{
			name: "two knowledge notes and one candidate report from a task of the group do",
			snap: snapshot{
				Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 2),
				Notes: []domain.LadoSkillNote{skillNote(1, domain.LadoSkillNoteCandidate, "queue-lanes", "t2")},
			},
			want: []string{"create:" + queueFolder},
		},
		{
			name: "a candidate report from a task outside the group does not count",
			snap: snapshot{
				Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 2),
				Notes: []domain.LadoSkillNote{skillNote(1, domain.LadoSkillNoteCandidate, "queue-lanes", "other")},
			},
		},
		{
			name: "three merged tasks are too few however much knowledge",
			snap: snapshot{Tasks: queueTasks("t", 3), Knowledge: queueKnowledge("k", 9)},
		},
		{
			name: "knowledge outside the folder does not count",
			snap: snapshot{Tasks: queueTasks("t", 4), Knowledge: []ladoknowledge.SourceNote{
				{Slug: "a", Sources: []string{"backend/internal/service/ladoqueuex/f.go"}},
				{Slug: "b", Sources: []string{"frontend/src/x.ts"}},
				{Slug: "c", Sources: []string{queueFolder}},
			}},
		},
		{
			name: "three update notes of one skill from two tasks make an update group",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteUpdate, "queue-parts", "t1"),
				skillNote(2, domain.LadoSkillNoteUpdate, "Queue-Parts", "t1"),
				skillNote(3, domain.LadoSkillNoteUpdate, "queue-parts", "t2"),
			}},
			want: []string{"update:queue-parts"},
		},
		{
			name: "three update notes all from one task do not",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteUpdate, "queue-parts", "t1"),
				skillNote(2, domain.LadoSkillNoteUpdate, "queue-parts", "t1"),
				skillNote(3, domain.LadoSkillNoteUpdate, "queue-parts", "t1"),
			}},
		},
		{
			name: "two update notes from two tasks are too few",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteUpdate, "queue-parts", "t1"),
				skillNote(2, domain.LadoSkillNoteUpdate, "queue-parts", "t2"),
			}},
		},
		{
			name: "update notes of a skill the repository does not have do not",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteUpdate, "gone", "t1"),
				skillNote(2, domain.LadoSkillNoteUpdate, "gone", "t2"),
				skillNote(3, domain.LadoSkillNoteUpdate, "gone", "t3"),
			}},
		},
		{
			name: "an update group takes the skill's own spelling",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteUpdate, "review-loop", "t1"),
				skillNote(2, domain.LadoSkillNoteUpdate, "REVIEW-LOOP", "t2"),
				skillNote(3, domain.LadoSkillNoteUpdate, "review-loop", "t3"),
			}},
			want: []string{"update:Review-Loop"},
		},
		{
			name: "one candidate name from three tasks makes a name group",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteCandidate, "billing-flow", "t1"),
				skillNote(2, domain.LadoSkillNoteCandidate, "Billing-Flow", "t2"),
				skillNote(3, domain.LadoSkillNoteCandidate, "billing-flow", "t3"),
			}},
			want: []string{"create-name:billing-flow"},
		},
		{
			name: "one candidate name from two tasks does not",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteCandidate, "billing-flow", "t1"),
				skillNote(2, domain.LadoSkillNoteCandidate, "billing-flow", "t2"),
				skillNote(3, domain.LadoSkillNoteCandidate, "billing-flow", "t2"),
			}},
		},
		{
			name: "a candidate naming an existing skill does not",
			snap: snapshot{Notes: []domain.LadoSkillNote{
				skillNote(1, domain.LadoSkillNoteCandidate, "queue-parts", "t1"),
				skillNote(2, domain.LadoSkillNoteCandidate, "queue-parts", "t2"),
				skillNote(3, domain.LadoSkillNoteCandidate, "queue-parts", "t3"),
			}},
		},
		{
			name: "candidates already in a folder group that reaches the thresholds make no name group",
			snap: snapshot{
				Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 3),
				Notes: []domain.LadoSkillNote{
					skillNote(1, domain.LadoSkillNoteCandidate, "queue-lanes", "t1"),
					skillNote(2, domain.LadoSkillNoteCandidate, "queue-lanes", "t2"),
					skillNote(3, domain.LadoSkillNoteCandidate, "queue-lanes", "t3"),
				},
			},
			want: []string{"create:" + queueFolder},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.snap.Skills = testSkills
			got := targets(judge(tc.snap, settings, nil))
			if !slices.Equal(got, tc.want) {
				t.Fatalf("groups = %v, want %v", got, tc.want)
			}
		})
	}
}

func targets(groups []group) []string {
	out := []string{}
	for _, g := range groups {
		out = append(out, g.Target)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func TestJudgeDropsSharedFolders(t *testing.T) {
	settings := domain.DefaultLadoSkillProposalSettings(testProject)
	shared := "backend/internal/shared"
	// Eight tasks change the shared folder; four of them also the queue.
	tasks := append(queueTasks("q", 4, queueFolder, shared), queueTasks("o", 4, shared, "frontend/src/other")...)
	snap := snapshot{Tasks: tasks, Skills: testSkills, Knowledge: append(queueKnowledge("k", 3),
		ladoknowledge.SourceNote{Slug: "s1", Sources: []string{shared + "/a.go"}},
		ladoknowledge.SourceNote{Slug: "s2", Sources: []string{shared + "/b.go"}},
		ladoknowledge.SourceNote{Slug: "s3", Sources: []string{shared + "/c.go"}},
	)}
	groups := judge(snap, settings, nil)
	if got := targets(groups); !slices.Equal(got, []string{"create:" + queueFolder}) {
		t.Fatalf("groups = %v", got)
	}
	if slices.Contains(groups[0].Folders, shared) {
		t.Fatalf("the shared folder stayed: %v", groups[0].Folders)
	}
	// With fewer than eight tasks no folder is shared.
	snap.Tasks = queueTasks("q", 4, queueFolder, shared)
	if got := judge(snap, settings, nil); len(got) != 1 || !slices.Contains(got[0].Folders, shared) {
		t.Fatalf("below eight tasks: %+v", got)
	}
}

func TestFolderGroupsJoinByOverlap(t *testing.T) {
	a, b, c := "backend/internal/a", "backend/internal/b", "backend/internal/c"
	tasks := []mergedTask{
		{ID: "t1", Folders: []string{a, b}},
		{ID: "t2", Folders: []string{a, b}},
		{ID: "t3", Folders: []string{a}},
		{ID: "t4", Folders: []string{a}},
		{ID: "t5", Folders: []string{c}},
		{ID: "t6", Folders: []string{c}},
	}
	groups := folderGroups(snapshot{Tasks: tasks})
	if len(groups) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	// b's tasks {t1,t2} over a's {t1..t4} is 0.5: b joins a.
	if !slices.Equal(groups[0].Folders, []string{a, b}) || len(groups[0].Tasks) != 4 {
		t.Fatalf("first group = %+v", groups[0])
	}
	if !slices.Equal(groups[1].Folders, []string{c}) || len(groups[1].Tasks) != 2 {
		t.Fatalf("second group = %+v", groups[1])
	}
	if groups[0].Target != "create:"+a {
		t.Fatalf("target = %q", groups[0].Target)
	}
	// One task fewer in b and the overlap is 1/4: b opens its own group.
	tasks[1].Folders = []string{a}
	if groups := folderGroups(snapshot{Tasks: tasks}); len(groups) != 3 {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestJudgeLeavesOutUsedSignals(t *testing.T) {
	settings := domain.DefaultLadoSkillProposalSettings(testProject)
	snap := snapshot{Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 3), Skills: testSkills}
	first := judge(snap, settings, nil)
	if len(first) != 1 {
		t.Fatalf("groups = %+v", first)
	}
	rejected := domain.LadoSkillProposal{
		ID: "p1", Kind: domain.LadoSkillProposalCreate, State: domain.LadoSkillProposalRejected,
		TargetKey: first[0].Target, Folders: first[0].Folders, Signals: first[0].signals(),
	}
	if got := judge(snap, settings, usedSignals{rejected}); len(got) != 0 {
		t.Fatalf("the rejected signals came back: %+v", got)
	}
	// A stale proposal leaves its signals unused.
	stale := rejected
	stale.State = domain.LadoSkillProposalStale
	if got := judge(snap, settings, usedSignals{stale}); len(got) != 1 {
		t.Fatalf("stale signals counted as used: %+v", got)
	}
	// A rejected proposal of another target does not take the signals.
	other := rejected
	other.TargetKey, other.Folders = "create:frontend/src/x", []string{"frontend/src/x"}
	if got := judge(snap, settings, usedSignals{other}); len(got) != 1 {
		t.Fatalf("another target's signals counted: %+v", got)
	}
	// New signals alone that reach the thresholds make the group again,
	// without the used ones. Unrelated tasks keep the queue folder under
	// half of the window's tasks, so it is not a shared folder.
	snap.Tasks = append(append(snap.Tasks, queueTasks("n", 4)...), unrelatedTasks(8)...)
	snap.Knowledge = append(snap.Knowledge, queueKnowledge("m", 3)...)
	again := judge(snap, settings, usedSignals{rejected})
	if len(again) != 1 || len(again[0].Tasks) != 4 || len(again[0].Knowledge) != 3 {
		t.Fatalf("new signals: %+v", again)
	}
	for _, sig := range again[0].signals() {
		if slices.ContainsFunc(rejected.Signals, func(s domain.LadoSkillSignal) bool { return s.Key() == sig.Key() }) {
			t.Fatalf("a used signal came back: %s", sig.Key())
		}
	}
	// A knowledge note counts by its slug: a changed text is not new.
	snap.Knowledge = queueKnowledge("k", 3)
	for i := range snap.Knowledge {
		snap.Knowledge[i].Title = "rewritten"
	}
	snap.Tasks = append(append(queueTasks("t", 4), queueTasks("n", 4)...), unrelatedTasks(8)...)
	if got := judge(snap, settings, usedSignals{rejected}); len(got) != 0 {
		t.Fatalf("rewritten notes counted as new: %+v", got)
	}
}

func TestJudgeCapsNotesPerGroup(t *testing.T) {
	settings := domain.DefaultLadoSkillProposalSettings(testProject)
	var notes []domain.LadoSkillNote
	for i := 1; i <= domain.LadoSkillProposalNotesPerGroup+5; i++ {
		notes = append(notes, skillNote(int64(i), domain.LadoSkillNoteUpdate, "queue-parts", "t"+strconv.Itoa(i%3)))
	}
	groups := judge(snapshot{Notes: notes, Skills: testSkills}, settings, nil)
	if len(groups) != 1 || len(groups[0].Notes) != domain.LadoSkillProposalNotesPerGroup {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestSignalsHash(t *testing.T) {
	settings := domain.DefaultLadoSkillProposalSettings(testProject)
	snap := snapshot{Tasks: queueTasks("t", 4), Knowledge: queueKnowledge("k", 3), Skills: testSkills, Notes: []domain.LadoSkillNote{
		skillNote(1, domain.LadoSkillNoteUpdate, "queue-parts", "t1"),
		skillNote(2, domain.LadoSkillNoteUpdate, "queue-parts", "t2"),
		skillNote(3, domain.LadoSkillNoteUpdate, "queue-parts", "t3"),
	}}
	hash := signalsHash(judge(snap, settings, nil))
	// Read in another order, the same signals hash the same.
	reversed := snap
	reversed.Tasks = slices.Clone(snap.Tasks)
	slices.Reverse(reversed.Tasks)
	reversed.Knowledge = slices.Clone(snap.Knowledge)
	slices.Reverse(reversed.Knowledge)
	reversed.Notes = slices.Clone(snap.Notes)
	slices.Reverse(reversed.Notes)
	if got := signalsHash(judge(reversed, settings, nil)); got != hash {
		t.Fatalf("order changed the hash")
	}
	// A title is not part of it.
	retitled := snap
	retitled.Tasks = queueTasks("t", 4)
	for i := range retitled.Tasks {
		retitled.Tasks[i].Title = "other"
	}
	if got := signalsHash(judge(retitled, settings, nil)); got != hash {
		t.Fatalf("a title changed the hash")
	}
	// A new signal is.
	more := snap
	more.Tasks = append(queueTasks("t", 4), mergedTask{ID: "t9", Folders: []string{queueFolder}})
	if got := signalsHash(judge(more, settings, nil)); got == hash {
		t.Fatalf("a new task left the hash")
	}
	if len(hash) != 64 {
		t.Fatalf("hash = %q", hash)
	}
}

func TestWindowNotes(t *testing.T) {
	since := testStart.Add(-90 * 24 * time.Hour)
	at := func(n domain.LadoSkillNote, when time.Time) domain.LadoSkillNote { n.CreatedAt = when; return n }
	state := func(n domain.LadoSkillNote, s domain.LadoSkillNoteState) domain.LadoSkillNote { n.State = s; return n }
	notes := []domain.LadoSkillNote{
		at(skillNote(1, domain.LadoSkillNoteUpdate, "queue-parts", "t1"), testStart.Add(-time.Hour)),
		at(skillNote(2, domain.LadoSkillNoteCandidate, "billing", "t1"), testStart.Add(-2*time.Hour)),
		at(skillNote(3, domain.LadoSkillNoteUpdate, "queue-parts", "t1"), since.Add(-time.Hour)),
		state(at(skillNote(4, domain.LadoSkillNoteUpdate, "queue-parts", "t1"), testStart), domain.LadoSkillNoteAssigned),
		at(skillNote(5, domain.LadoSkillNoteExtra, "queue-parts", "t1"), testStart),
		at(skillNote(6, domain.LadoSkillNoteUpdate, " ", "t1"), testStart),
		at(skillNote(7, domain.LadoSkillNoteUpdate, "queue-parts", "t1"), testStart.Add(-3*time.Hour)),
	}
	notes[6].Right = "use ghp_" + "Lado0123456789abcdefghijklmnopqrstuv"
	got := windowNotes(notes, since)
	ids := []domain.LadoSkillNoteID{}
	for _, n := range got {
		ids = append(ids, n.ID)
	}
	if !slices.Equal(ids, []domain.LadoSkillNoteID{1, 2}) {
		t.Fatalf("notes = %v", ids)
	}
}

func TestCollectReadsMergedTasks(t *testing.T) {
	h := newHarness(t)
	h.addMerged("t1", time.Hour, queueFolder+"/**")
	// An older merged execution of the same task is not read again.
	h.addMerged("t1-old", 2*time.Hour, "frontend/src/old/**")
	h.store.execs[1].TaskID = "t1"
	// Not merged.
	h.addMerged("t2", time.Hour, queueFolder+"/**")
	h.store.prs[2].State = domain.PRStateOpen
	h.store.execs[2].SettledPRState = ""
	// Cancelled.
	h.addMerged("t3", time.Hour, queueFolder+"/**")
	h.store.execs[3].TaskCancelledAt = testStart
	// Merged by the settled state only, with a plan LADO cannot read.
	h.addMerged("t4", time.Hour, queueFolder+"/**")
	h.store.prs[4].State = domain.PRStateOpen
	delete(h.plans.plans, "rev-t4")
	// Merged by the settled state only, outside the window.
	h.addMerged("t5", 100*24*time.Hour, queueFolder+"/**")
	// Only shallow folders.
	h.addMerged("t6", time.Hour, "README.md", "backend/main.go")
	// A secret title is dropped but the task stays.
	h.addMerged("t7", time.Hour, queueFolder+"/x.go")
	h.store.prs[7].Title = "token ghp_" + "Lado0123456789abcdefghijklmnopqrstuv"
	h.knowledge.add(
		ladoknowledge.SourceNote{Slug: "fine", Sources: []string{queueFolder + "/a.go"}},
		ladoknowledge.SourceNote{Slug: "leak", Title: "ghp_" + "Lado0123456789abcdefghijklmnopqrstuv"},
	)
	snap, err := h.svc.collect(context.Background(), testProject, domain.DefaultLadoSkillProposalSettings(testProject), testSkills)
	if err != nil {
		t.Fatal(err)
	}
	var ids []domain.LadoTaskID
	for _, task := range snap.Tasks {
		ids = append(ids, task.ID)
	}
	if !slices.Equal(ids, []domain.LadoTaskID{"t1", "t7"}) {
		t.Fatalf("tasks = %v", ids)
	}
	if !slices.Equal(snap.Tasks[0].Folders, []string{queueFolder}) || snap.Tasks[0].Title != "work on t1" {
		t.Fatalf("t1 = %+v", snap.Tasks[0])
	}
	if snap.Tasks[1].Title != "" {
		t.Fatalf("the secret title stayed: %q", snap.Tasks[1].Title)
	}
	if len(snap.Knowledge) != 1 || snap.Knowledge[0].Slug != "fine" {
		t.Fatalf("knowledge = %+v", snap.Knowledge)
	}
	if snap.Truncated {
		t.Fatal("truncated")
	}
}
