package ladoskillproposal

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

// newWorkspaceHarness is a harness on a workspace of four children: back
// (GitHub) and front (GitLab) LADO may propose for, noorigin without an
// origin and unread LADO could not read. back has the skill verify, front
// design and the root folder root-guide.
func newWorkspaceHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.skills.workspace = true
	h.skills.repos = []string{"back", "front", "noorigin", "unread"}
	h.skills.unread = []string{"unread"}
	h.skills.wsSkills = []string{"back/verify", "front/design", "./root-guide"}
	h.store.children = []domain.WorkspaceRepoRecord{
		{RelativePath: "back", RepoOriginURL: "git@github.com:acme/back.git"},
		{RelativePath: "front", RepoOriginURL: "https://gitlab.com/acme/front.git"},
		{RelativePath: "noorigin"},
		{RelativePath: "unread", RepoOriginURL: "git@github.com:acme/unread.git"},
	}
	return h
}

// addMergedN adds n merged tasks named prefix1.. that changed paths.
func (h *harness) addMergedN(prefix string, n int, paths ...string) {
	for i := 1; i <= n; i++ {
		h.addMerged(prefix+strconv.Itoa(i), time.Duration(i)*time.Hour, paths...)
	}
}

// addKnowledgeIn adds n knowledge notes named prefix1.. relying on files of
// folder.
func (h *harness) addKnowledgeIn(prefix, folder string, n int) {
	for i := 1; i <= n; i++ {
		h.knowledge.add(ladoknowledge.SourceNote{
			Slug: prefix + strconv.Itoa(i), Title: folder + " note " + strconv.Itoa(i),
			Sources: []string{folder + "/file" + strconv.Itoa(i) + ".go"},
		})
	}
}

// addRepoNote adds an open skill note of repo reported by task.
func (h *harness) addRepoNote(id int64, kind domain.LadoSkillNoteKind, repo, skill, task string) domain.LadoSkillNoteID {
	h.addNote(id, kind, skill, task)
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	h.store.notes[len(h.store.notes)-1].Repo = repo
	return domain.LadoSkillNoteID(id)
}

// judgeNow reads the harness's signals and judges them as a run does.
func (h *harness) judgeNow(t *testing.T, used usedSignals) []group {
	t.Helper()
	ctx := context.Background()
	skills, err := h.svc.skillList(ctx, testProject)
	if err != nil {
		t.Fatalf("skillList: %v", err)
	}
	settings := domain.DefaultLadoSkillProposalSettings(testProject)
	snap, err := h.svc.collectSet(ctx, testProject, settings, skills)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	return judge(snap, settings, used)
}

func groupSummary(groups []group) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		out = append(out, g.Target+" repo="+g.Repo+" others="+strings.Join(g.OtherRepos, ",")+
			" folders="+strings.Join(g.Folders, ",")+" signals="+strconv.Itoa(len(g.signals())))
	}
	slices.Sort(out)
	return out
}

func TestWorkspaceProposableRepos(t *testing.T) {
	h := newWorkspaceHarness(t)
	skills, err := h.svc.skillList(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	if skills.Repos == nil || !slices.Equal(skills.Repos.Proposable, []string{"back", "front"}) {
		t.Fatalf("proposable = %+v, want back and front", skills.Repos)
	}
	view, err := h.svc.View(context.Background(), testProject)
	if err != nil || !view.Supported {
		t.Fatalf("a workspace is not supported: %+v, %v", view, err)
	}
	for _, c := range []struct {
		repo, name string
		want       bool
	}{{"back", "verify", true}, {"front", "verify", false}, {"front", "Root-Guide", true}, {"back", "design", false}} {
		if got := skills.exists(c.repo, c.name); got != c.want {
			t.Errorf("exists(%s, %s) = %v, want %v", c.repo, c.name, got, c.want)
		}
	}
}

// Each child's tasks and knowledge notes make that child's group, with the
// child's folder taken off for the depth rule and kept in front of the
// folders.
func TestWorkspaceGroupsByRepository(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.addMergedN("b", 4, "back/internal/queue/lanes.go")
	h.addKnowledgeIn("kb", "back/internal/queue", 3)
	h.addMergedN("f", 4, "front/src/panel/**")
	h.addKnowledgeIn("kf", "front/src/panel", 3)
	// One level inside a child is too shallow, as one level of a repository.
	h.addMergedN("s", 4, "back/cmd/main.go")
	h.addKnowledgeIn("ks", "back/cmd", 3)

	got := groupSummary(h.judgeNow(t, nil))
	want := []string{
		"repo:back:create:internal/queue repo=back others= folders=back/internal/queue signals=7",
		"repo:front:create:src/panel repo=front others= folders=front/src/panel signals=7",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("groups = %q, want %q", got, want)
	}
}

// The shared folder rule counts the tasks of the child: a folder most of
// back's tasks changed is dropped though front's tasks make the window
// large.
func TestWorkspaceSharedFolderIsPerRepository(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.addMergedN("f", 8, "front/src/panel/a.ts")
	for i := 1; i <= 4; i++ {
		h.addMerged("b"+strconv.Itoa(i), time.Duration(i)*time.Hour, "back/internal/common/x.go", "back/internal/q"+strconv.Itoa(i)+"/y.go")
	}
	for i := 5; i <= 8; i++ {
		h.addMerged("b"+strconv.Itoa(i), time.Duration(i)*time.Hour, "back/internal/common/x.go", "back/internal/queue/y.go")
	}
	h.addKnowledgeIn("kc", "back/internal/common", 3)
	h.addKnowledgeIn("kq", "back/internal/queue", 3)
	for _, g := range h.judgeNow(t, nil) {
		if slices.Contains(g.Folders, "back/internal/common") {
			t.Fatalf("the shared folder back/internal/common made or joined a group: %+v", g.Folders)
		}
	}
}

// A feature whose tasks changed two children is one group of the child with
// more tasks; the other child's folders follow and its name is in
// OtherRepos.
func TestWorkspaceJoinsAFeatureOfTwoRepositories(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.addMergedN("j", 4, "back/internal/api/x.go", "front/src/api/client.ts")
	h.addMerged("j5", 5*time.Hour, "back/internal/api/y.go")
	h.addKnowledgeIn("kf", "front/src/api", 3)

	groups := h.judgeNow(t, nil)
	want := []string{"repo:back:create:internal/api repo=back others=front folders=back/internal/api,front/src/api signals=8"}
	if got := groupSummary(groups); !slices.Equal(got, want) {
		t.Fatalf("groups = %q, want %q", got, want)
	}
}

// The base repository is the one of more merged tasks, then of more folders,
// then the first name.
func TestJoinReposBase(t *testing.T) {
	tasks := func(ids ...string) []mergedTask {
		out := make([]mergedTask, 0, len(ids))
		for _, id := range ids {
			out = append(out, mergedTask{ID: domain.LadoTaskID(id)})
		}
		return out
	}
	all := tasks("t1", "t2", "t3", "t4", "t5")
	cases := []struct {
		name   string
		groups []group
		base   string
		others []string
	}{
		{"more tasks", []group{
			{Repo: "a", Target: "a", Folders: []string{"a/x/y", "a/x/z"}, Tasks: tasks("t1", "t2", "t3", "t4")},
			{Repo: "b", Target: "b", Folders: []string{"b/x/y"}, Tasks: tasks("t1", "t2", "t3", "t4", "t5")},
		}, "b", []string{"a"}},
		{"more folders", []group{
			{Repo: "a", Target: "a", Folders: []string{"a/x/y"}, Tasks: tasks("t1", "t2", "t3", "t4")},
			{Repo: "b", Target: "b", Folders: []string{"b/x/y", "b/x/z"}, Tasks: tasks("t1", "t2", "t3", "t4")},
		}, "b", []string{"a"}},
		{"first name", []group{
			{Repo: "c", Target: "c", Folders: []string{"c/x/y"}, Tasks: tasks("t1", "t2", "t3", "t4")},
			{Repo: "a", Target: "a", Folders: []string{"a/x/y"}, Tasks: tasks("t1", "t2", "t3", "t4")},
			{Repo: "b", Target: "b", Folders: []string{"b/x/y"}, Tasks: tasks("t1", "t2", "t3")},
		}, "a", []string{"b", "c"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := joinRepos(tc.groups, all)
			if len(got) != 1 || got[0].Repo != tc.base || !slices.Equal(got[0].OtherRepos, tc.others) {
				t.Fatalf("joined = %+v, want base %s others %v", got, tc.base, tc.others)
			}
			if got[0].Target != tc.base {
				t.Fatalf("target = %s, want the base's", got[0].Target)
			}
		})
	}
	apart := joinRepos([]group{
		{Repo: "a", Target: "a", Tasks: tasks("t1", "t2", "t3", "t4")},
		{Repo: "b", Target: "b", Tasks: tasks("t4", "t5")},
	}, all)
	if len(apart) != 2 {
		t.Fatalf("groups that overlap by 1/5 joined: %+v", apart)
	}
}

// The root folder, a child without an origin and a child LADO could not read
// make no group, nor do notes of no repository or of the root.
func TestWorkspaceLeavesOutRootNoOriginAndUnread(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.enable(nil)
	for _, folder := range []string{"docs/guide/pages", "noorigin/src/a", "unread/src/a"} {
		prefix := strings.ReplaceAll(folder, "/", "-")
		h.addMergedN(prefix+"-t", 4, folder+"/x.go")
		h.addKnowledgeIn(prefix+"-k", folder, 3)
	}
	id := int64(1)
	for _, repo := range []string{"", domain.LadoSkillRepoRoot, "noorigin", "unread"} {
		for _, task := range []string{"n1", "n1", "n2"} {
			h.addRepoNote(id, domain.LadoSkillNoteUpdate, repo, "root-guide", task)
			id++
			h.addRepoNote(id, domain.LadoSkillNoteCandidate, repo, "new-flow", task)
			id++
		}
	}
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))

	if groups := h.judgeNow(t, nil); len(groups) != 0 {
		t.Fatalf("groups = %q, want none", groupSummary(groups))
	}
	run := h.runNow(t)
	if run.State != domain.LadoSkillProposalRunNothingToDo || run.Reason != domain.LadoSkillProposalReasonBelowThreshold || run.Calls != 0 {
		t.Fatalf("run = %+v, want below_threshold without a call", run)
	}
	if h.runner.calls() != 0 || h.tasks.createCount() != 0 {
		t.Fatalf("calls %d creates %d, want none", h.runner.calls(), h.tasks.createCount())
	}
}

// Notes group child by child: an update of the child's own skill, a new name
// neither the child nor the root folder has.
func TestWorkspaceNoteGroups(t *testing.T) {
	h := newWorkspaceHarness(t)
	id := int64(1)
	note := func(kind domain.LadoSkillNoteKind, repo, skill string, tasks ...string) {
		for _, task := range tasks {
			h.addRepoNote(id, kind, repo, skill, task)
			id++
		}
	}
	note(domain.LadoSkillNoteUpdate, "back", "Verify", "n1", "n1", "n2")
	note(domain.LadoSkillNoteUpdate, "front", "verify", "n1", "n1", "n2")
	note(domain.LadoSkillNoteCandidate, "front", "release-flow", "n1", "n2", "n3")
	note(domain.LadoSkillNoteCandidate, "back", "release-flow", "n1", "n2")
	note(domain.LadoSkillNoteCandidate, "back", "root-guide", "n1", "n2", "n3")

	got := groupSummary(h.judgeNow(t, nil))
	want := []string{
		"repo:back:update:verify repo=back others= folders= signals=3",
		"repo:front:create-name:release-flow repo=front others= folders= signals=3",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("groups = %q, want %q", got, want)
	}
}

// A joined feature is proposed once in its base repository whatever
// repository the draft names; approving files it there.
func TestWorkspaceProposalIsFiledInItsRepository(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.enable(nil)
	h.addMergedN("j", 4, "back/internal/api/x.go", "front/src/api/client.ts")
	h.addMerged("j5", 5*time.Hour, "back/internal/api/y.go")
	h.addKnowledgeIn("kf", "front/src/api", 3)
	draft := createDraft()
	draft["repo"] = "front"
	draft["cites"] = []string{"task:j1", "knowledge:kf1"}
	h.runner.reply = draftThen(draftJSON(draft), keepAll("g1"))

	run := h.runNow(t)
	if run.State != domain.LadoSkillProposalRunDone || run.Proposed != 1 || run.Calls != 2 {
		t.Fatalf("run = %+v, want one proposal from two calls", run)
	}
	for i, head := range []string{workspaceDraftNote, workspaceCritiqueNote} {
		if prompt := h.runner.prompt(i); !strings.Contains(prompt, head) || !strings.Contains(prompt, `"repo": "back"`) {
			t.Fatalf("prompt %d lacks the workspace note or the group's repository:\n%s", i+1, prompt)
		}
	}
	if prompt := h.runner.prompt(0); !strings.Contains(prompt, `"name": "back/verify"`) || !strings.Contains(prompt, `"name": "./root-guide"`) {
		t.Fatalf("draft prompt does not name the skills with their repository:\n%s", prompt)
	}
	all := h.store.allProposals()
	if len(all) != 1 {
		t.Fatalf("proposals = %d, want 1", len(all))
	}
	p := all[0]
	if p.Repo != "back" || !slices.Equal(p.OtherRepos, []string{"front"}) || p.TargetKey != "repo:back:create:internal/api" {
		t.Fatalf("proposal = repo %q others %v target %q", p.Repo, p.OtherRepos, p.TargetKey)
	}
	if !slices.Equal(p.Folders, []string{"back/internal/api", "front/src/api"}) {
		t.Fatalf("folders = %v", p.Folders)
	}
	if h.tasks.createCount() != 0 {
		t.Fatalf("a run filed %d issues before an approval", h.tasks.createCount())
	}

	if _, err := h.svc.Approve(context.Background(), testProject, p.ID, false); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	if h.tasks.createCount() != 1 || h.tasks.creates[0].Folder != "back" || h.tasks.planCount() != 1 {
		t.Fatalf("creates %d (%+v) plans %d, want one issue of back and its plan", h.tasks.createCount(), h.tasks.creates, h.tasks.planCount())
	}
}

// An off workspace project calls no agent and files nothing.
func TestWorkspaceDefaultOffCallsNoAgent(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.addMergedN("b", 4, "back/internal/queue/lanes.go")
	h.addKnowledgeIn("kb", "back/internal/queue", 3)
	h.runner.reply = draftThen(draftJSON(createDraft()), keepAll("g1"))
	for range 3 {
		h.svc.tick(context.Background())
		h.clock.Add(25 * time.Hour)
	}
	if h.runner.calls() != 0 || len(h.store.allRuns()) != 0 || h.tasks.createCount() != 0 {
		t.Fatalf("an off project ran: %d calls, %d runs, %d creates", h.runner.calls(), len(h.store.allRuns()), h.tasks.createCount())
	}
}

// A rejected joined proposal keeps its signals used when the base repository
// changes, and a pending one holds the feature whatever its base.
func TestWorkspaceRejectedFeatureStaysRejectedWhenTheBaseChanges(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.addMergedN("j", 4, "back/internal/api/x.go", "front/src/api/client.ts")
	h.addMerged("f5", 5*time.Hour, "front/src/api/y.ts")
	h.addKnowledgeIn("kf", "front/src/api", 3)
	groups := h.judgeNow(t, nil)
	if len(groups) != 1 || groups[0].Repo != "front" {
		t.Fatalf("groups = %q, want one of front", groupSummary(groups))
	}

	// The developer rejected it when back was the base.
	rejected := domain.LadoSkillProposal{
		Kind: domain.LadoSkillProposalCreate, State: domain.LadoSkillProposalRejected,
		TargetKey: "repo:back:create:internal/api", Repo: "back", OtherRepos: []string{"front"},
		Folders: []string{"back/internal/api", "front/src/api"},
	}
	for _, sig := range groups[0].signals() {
		if sig.Ref != "f5" {
			rejected.Signals = append(rejected.Signals, sig)
		}
	}
	if got := h.judgeNow(t, usedSignals{rejected}); len(got) != 0 {
		t.Fatalf("groups = %q, want the rejected signals left out", groupSummary(got))
	}
	pending := rejected
	pending.State, pending.Signals = domain.LadoSkillProposalPending, nil
	if !(holding{pending}).holds(groups[0]) {
		t.Fatal("a pending proposal of the feature does not hold it under another base")
	}
	other := pending
	other.Repo, other.OtherRepos, other.Folders, other.TargetKey = "back", nil, []string{"back/internal/other"}, "repo:back:create:internal/other"
	if (holding{other}).holds(groups[0]) {
		t.Fatal("a proposal of another feature holds the group")
	}
}

// A new skill's name is refused when the group's repository or the root
// folder has it, and two groups of different repositories may take the
// same new name.
func TestWorkspaceNewNames(t *testing.T) {
	h := newWorkspaceHarness(t)
	skills, err := h.svc.skillList(context.Background(), testProject)
	if err != nil {
		t.Fatal(err)
	}
	sig := []mergedTask{{ID: "t1"}, {ID: "t2"}}
	sent := []sentGroup{
		{ID: "g1", group: group{Kind: groupFolder, Repo: "back", Target: "repo:back:create:x/y", Folders: []string{"back/x/y"}, Tasks: sig}},
		{ID: "g2", group: group{Kind: groupFolder, Repo: "front", Target: "repo:front:create:x/y", Folders: []string{"front/x/y"}, Tasks: sig}},
	}
	draft := func(group, name string) draftProposal {
		return draftProposal{
			Group: group, Verdict: verdictPropose, Skill: name, Title: "t", Feature: "f", Reason: "r",
			Outline: []string{"o"}, Cites: []string{"task:t1", "task:t2"},
		}
	}
	for _, c := range []struct {
		group, name string
		ok          bool
	}{{"g1", "verify", false}, {"g2", "verify", true}, {"g1", "root-guide", false}, {"g2", "design", false}} {
		got := screen([]draftProposal{draft(c.group, c.name)}, sent, skills, map[string]bool{}, 2)
		if (len(got) == 1) != c.ok {
			t.Errorf("%s %s: kept %d, want ok %v", c.group, c.name, len(got), c.ok)
		}
	}
	got := screen([]draftProposal{draft("g1", "api-flow"), draft("g2", "api-flow")}, sent, skills, map[string]bool{"back/api-flow": true}, 2)
	if len(got) != 1 || got[0].proposal.Repo != "front" {
		t.Fatalf("kept = %+v, want only front's api-flow", got)
	}
}

// The other child's candidate notes of a joined feature count for the joined
// group, without knowledge notes, and form no name group of that child; an
// approval still takes only the base's notes.
func TestWorkspaceJoinedGroupCoversTheOtherRepositorysNotes(t *testing.T) {
	h := newWorkspaceHarness(t)
	h.addMergedN("j", 4, "back/internal/api/x.go", "front/src/api/client.ts")
	h.addMerged("j5", 5*time.Hour, "back/internal/api/y.go")
	for i, task := range []string{"j1", "j2", "j3"} {
		h.addRepoNote(int64(i+1), domain.LadoSkillNoteCandidate, "front", "api-flow", task)
	}

	groups := h.judgeNow(t, nil)
	want := []string{"repo:back:create:internal/api repo=back others=front folders=back/internal/api,front/src/api signals=5"}
	if got := groupSummary(groups); !slices.Equal(got, want) {
		t.Fatalf("groups = %q, want %q", got, want)
	}
	if len(groups[0].Notes) != 0 || len(groups[0].Covered) != 3 {
		t.Fatalf("notes %d covered %d, want 0 and 3", len(groups[0].Notes), len(groups[0].Covered))
	}
}

// A decided joined proposal keeps the other child's notes it covered from
// proposing the feature again as a name group of that child, though they
// are not among its signals and its tasks no longer reach.
func TestWorkspaceDecidedJoinedProposalKeepsCoveredNotes(t *testing.T) {
	for _, state := range []domain.LadoSkillProposalState{domain.LadoSkillProposalRejected, domain.LadoSkillProposalApproved} {
		t.Run(string(state), func(t *testing.T) {
			h := newWorkspaceHarness(t)
			h.addMergedN("j", 4, "back/internal/api/x.go", "front/src/api/client.ts")
			h.addMerged("j5", 5*time.Hour, "back/internal/api/y.go")
			for i, task := range []string{"j1", "j2", "j3"} {
				h.addRepoNote(int64(i+1), domain.LadoSkillNoteCandidate, "front", "api-flow", task)
			}
			decided := domain.LadoSkillProposal{
				Kind: domain.LadoSkillProposalCreate, State: state,
				TargetKey: "repo:back:create:internal/api", Repo: "back", OtherRepos: []string{"front"},
				Folders: []string{"back/internal/api", "front/src/api"},
			}
			for _, id := range []string{"j1", "j2", "j3", "j4", "j5"} {
				decided.Signals = append(decided.Signals, domain.LadoSkillSignal{Kind: domain.LadoSkillSignalTask, Ref: id})
			}
			if groups := h.judgeNow(t, usedSignals{decided}); len(groups) != 0 {
				t.Fatalf("groups = %q, want none", groupSummary(groups))
			}
		})
	}
}
