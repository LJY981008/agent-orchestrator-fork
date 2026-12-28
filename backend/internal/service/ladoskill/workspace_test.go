package ladoskill_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
)

// LADO fork: a workspace project's skills, reads, notes and upkeep tasks
// by repository (#239).

// The workspace: a root folder with a verify skill, a back child with its
// own verify and api-rules, and a front child with design. front has an
// origin, back has one too, and the plan's parts touch one child each.
var workspaceList = domain.LadoSkillList{
	Workspace: true,
	Repos:     []string{"back", "front"},
	Refs: []domain.LadoSkillRef{
		{Name: "verify", Path: ".claude/skills/verify/SKILL.md", Repo: domain.LadoSkillRepoRoot},
		{Name: "verify", Path: "back/.claude/skills/verify/SKILL.md", Repo: "back"},
		{Name: "api-rules", Path: "back/.claude/skills/api-rules/SKILL.md", Repo: "back"},
		{Name: "design", Path: "front/.claude/skills/design/SKILL.md", Repo: "front"},
	},
}

var workspacePlan = domain.LadoPlan{
	Steps: []string{
		"[core] store (스킬: back/verify, api-rules)",
		"[ui] screen (스킬: design, verify)",
	},
	Parts: []domain.LadoPlanPart{
		{ID: "core", Steps: []int{1}, AffectedPaths: []string{"back/internal/**"}},
		{ID: "ui", Steps: []int{2}, AffectedPaths: []string{"front/src/**"}},
	},
	Repos: []string{"back", "front"},
}

// newWorkspace is a fixture whose project is the workspace above.
func newWorkspace(t *testing.T) *fixture {
	t.Helper()
	f := newFixture(t)
	f.store.projects = []domain.ProjectRecord{{ID: string(f.project), Kind: domain.ProjectKindWorkspace}}
	f.store.repos = map[string][]domain.WorkspaceRepoRecord{string(f.project): {
		{ProjectID: f.project, Name: "back", RelativePath: "back", RepoOriginURL: "git@github.com:o/back.git"},
		{ProjectID: f.project, Name: "front", RelativePath: "front", RepoOriginURL: "git@github.com:o/front.git"},
		{ProjectID: f.project, Name: "docs", RelativePath: "docs"},
	}}
	list := workspaceList
	f.refs.by[f.project] = refsResult{list: &list}
	f.plans[domain.LadoPlanRevisionID(f.prefix+"-rev")] = workspacePlan
	return f
}

// skillCall is a Claude Skill tool call of skill and its result.
func skillCall(id, skill string) string {
	return fmt.Sprintf(`{"isSidechain":false,"type":"assistant","timestamp":"2026-12-22T08:00:03.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_%[1]s","name":"Skill","input":{"skill":%[2]q}}]}}
{"isSidechain":false,"type":"user","timestamp":"2026-12-22T08:00:04.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%[1]s","content":"Launching skill: %[2]s"}]}}
`, id, skill)
}

// repoStates is "name@repo=state" for the skills of the view's sessions.
func repoStates(view domain.LadoSkillUseView) []string {
	var out []string
	for _, s := range view.Sessions {
		for _, skill := range s.Skills {
			out = append(out, skill.Name+"@"+skill.Repo+"="+string(skill.State))
		}
		for _, skill := range s.Extra {
			out = append(out, "+"+skill.Name+"@"+skill.Repo+"="+string(skill.State))
		}
	}
	return out
}

// A read of one repository's SKILL.md is that repository's skill; a bare
// Skill tool call of a name two repositories have is unconfirmed; the read
// records are kept under "<repository>/<name>".
func TestWorkspaceReadsByRepository(t *testing.T) {
	f := newWorkspace(t)
	task := f.addTask("t")
	core := f.addExec(task, "core", domain.LadoRolePart, "core")
	ui := f.addExec(task, "ui", domain.LadoRolePart, "ui")
	f.write(core.SessionID, readLines("1", "back/.claude/skills/verify/SKILL.md")+skillCall("2", "api-rules"))
	// The root folder's verify read relatively from inside back is not
	// back's, and a bare call of verify may load either.
	f.write(ui.SessionID, readLines("3", "front/.claude/skills/design/SKILL.md")+skillCall("4", "verify"))
	f.scan()

	got := repoStates(f.use(core.SessionID))
	want := []string{
		"back/verify@back=read", "api-rules@back=read",
		"design@front=read", "verify@=unconfirmed",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("skill use = %q, want %q", got, want)
	}
	reads, err := f.store.LadoSkillReads(f.ctx, core.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range reads {
		keys = append(keys, r.Skill+"="+r.SkillPath)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"back/api-rules=back/.claude/skills/api-rules/SKILL.md", "back/verify=back/.claude/skills/verify/SKILL.md"}) {
		t.Fatalf("core reads = %q", keys)
	}
	uiReads, err := f.store.LadoSkillReads(f.ctx, ui.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range uiReads {
		if r.Skill == "verify" && (!r.Ambiguous || !r.ReadAt.IsZero()) {
			t.Fatalf("bare verify call = %+v, want ambiguous and unread", r)
		}
	}
}

// A report's entry is stored under the repository it wrote, its name's
// prefix, the only repository with the name, or the session's only
// repository; a session of two repositories leaves an ambiguous name
// unplaced.
func TestWorkspaceReportRepos(t *testing.T) {
	f := newWorkspace(t)
	task := f.addTask("t")
	core := f.addExec(task, "core", domain.LadoRolePart, "core")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.report(core.SessionID, domain.LadoSkillReport{
		Updates: []domain.LadoSkillUpdate{
			{Repo: "front", Skill: "verify", Wrong: "written", Right: "r"},
			{Skill: "front/design", Wrong: "prefix", Right: "r"},
			{Skill: "api-rules", Wrong: "unique", Right: "r"},
			{Skill: "verify", Wrong: "session", Right: "r"},
			{Repo: "nowhere", Skill: "verify", Wrong: "unknown written", Right: "r"},
		},
		Candidates: []domain.LadoSkillCandidate{{Name: "release-flow", Covers: "the release"}},
	})
	f.report(integ.SessionID, domain.LadoSkillReport{Updates: []domain.LadoSkillUpdate{{Skill: "verify", Wrong: "two repos", Right: "r"}}})

	placed := func(session domain.SessionID) []string {
		notes, err := f.store.LadoSkillNotesOfSession(f.ctx, session)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, n := range notes {
			out = append(out, n.Wrong+"="+n.Repo+":"+n.Skill)
		}
		slices.Sort(out)
		return out
	}
	want := []string{
		"prefix=front:design",
		"session=back:verify",
		"the release=back:release-flow",
		"unique=back:api-rules",
		"unknown written=back:verify",
		"written=front:verify",
	}
	if got := placed(core.SessionID); !slices.Equal(got, want) {
		t.Fatalf("core notes = %q, want %q", got, want)
	}
	if got := placed(integ.SessionID); !slices.Equal(got, []string{"two repos=:verify"}) {
		t.Fatalf("integration notes = %q", got)
	}
}

// A single worker without a tracked PR or PRRepos places a report's name
// several repositories have under the repository its paths lie in
// (GuessedPRRepo, #245); a tracked PR and then PRRepos come before the
// guess, and a guess the workspace does not register places nothing.
func TestWorkspaceReportUsesTheGuessedRepository(t *testing.T) {
	cases := []struct {
		name string
		exec func(*domain.LadoExecution)
		want string
	}{
		{name: "no guess", exec: func(*domain.LadoExecution) {}, want: ""},
		{name: "a guess", exec: func(e *domain.LadoExecution) { e.GuessedPRRepo = "front" }, want: "front"},
		{name: "an unregistered guess", exec: func(e *domain.LadoExecution) { e.GuessedPRRepo = "docs" }, want: ""},
		{name: "PRRepos before the guess", exec: func(e *domain.LadoExecution) {
			e.GuessedPRRepo = "front"
			e.PRRepos = []string{"back"}
		}, want: "back"},
		{name: "a tracked PR before the guess", exec: func(e *domain.LadoExecution) {
			e.GuessedPRRepo = "front"
			e.PRs = []domain.LadoExecutionTrackedPR{{Repo: "back", PR: domain.LadoExecutionPR{URL: "back-pr"}}}
		}, want: "back"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newWorkspace(t)
			// A single worker's plan has neither parts nor a repos list.
			f.plans[domain.LadoPlanRevisionID(f.prefix+"-rev")] = domain.LadoPlan{AffectedPaths: []string{"front/src/**"}}
			task := f.addTask("t")
			worker := f.addExec(task, "worker", domain.LadoRoleSingle, "")
			f.setExec(worker.SessionID, c.exec)
			f.report(worker.SessionID, domain.LadoSkillReport{Updates: []domain.LadoSkillUpdate{{Skill: "verify", Wrong: "w", Right: "r"}}})
			notes, err := f.store.LadoSkillNotesOfSession(f.ctx, worker.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			if len(notes) != 1 || notes[0].Repo != c.want || notes[0].Skill != "verify" {
				t.Fatalf("notes = %+v, want verify under %q", notes, c.want)
			}
		})
	}
}

// A session's notes of back open once its back PR merged while its front PR
// is still open; the front notes keep waiting and drop when that PR
// closes unmerged.
func TestWorkspaceNotesFollowTheirRepositoryPR(t *testing.T) {
	f := newWorkspace(t)
	task := f.addTask("t")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.report(integ.SessionID, domain.LadoSkillReport{Updates: []domain.LadoSkillUpdate{
		{Repo: "back", Skill: "verify", Wrong: "back note", Right: "r"},
		{Repo: "front", Skill: "design", Wrong: "front note", Right: "r"},
	}})
	f.setExec(integ.SessionID, func(e *domain.LadoExecution) {
		e.PRs = []domain.LadoExecutionTrackedPR{
			{Repo: "back", Position: 0, PR: domain.LadoExecutionPR{URL: "back-pr", Merged: true}},
			{Repo: "front", Position: 1, PR: domain.LadoExecutionPR{URL: "front-pr"}},
		}
	})
	f.scan()
	view := f.card()
	if len(view.Open) != 1 || view.Open[0].Repo != "back" || view.Waiting != 1 {
		t.Fatalf("card = %+v, want back open and front waiting", view)
	}

	f.setExec(integ.SessionID, func(e *domain.LadoExecution) { e.PRs[1].PR.Closed = true })
	f.scan()
	notes, err := f.store.LadoSkillNotesOfSession(f.ctx, integ.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range notes {
		want := map[string]domain.LadoSkillNoteState{"back": domain.LadoSkillNoteOpen, "front": domain.LadoSkillNoteDropped}[n.Repo]
		if n.State != want {
			t.Fatalf("note %s = %s, want %s", n.Repo, n.State, want)
		}
	}
}

// openRepoNotes stores and opens one update note of repo per wrong
// statement.
func (f *fixture) openRepoNotes(session domain.SessionID, task domain.LadoTaskID, repo string, wrongs ...string) {
	f.t.Helper()
	var notes []domain.LadoSkillNote
	for _, w := range wrongs {
		notes = append(notes, domain.LadoSkillNote{ProjectID: f.project, TaskID: task, SessionID: session, Kind: domain.LadoSkillNoteUpdate, Repo: repo, Skill: "verify", Wrong: w, Right: "r"})
	}
	if err := f.store.ReplaceLadoSkillNotes(f.ctx, session, notes); err != nil {
		f.t.Fatal(err)
	}
	stored, err := f.store.LadoSkillNotesOfSession(f.ctx, session)
	if err != nil {
		f.t.Fatal(err)
	}
	var ids []domain.LadoSkillNoteID
	for _, n := range stored {
		ids = append(ids, n.ID)
	}
	if _, err := f.store.MoveLadoSkillNotes(f.ctx, ids, domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, ""); err != nil {
		f.t.Fatal(err)
	}
}

// Each repository has its own upkeep task: an open back task refuses a
// second back one but not a front one, and the card counts the notes of
// each repository.
func TestWorkspaceUpkeepByRepository(t *testing.T) {
	f := newWorkspace(t)
	src := f.addTask("src")
	f.openRepoNotes(f.addExec(src, "a", domain.LadoRoleSingle, "").SessionID, src.ID, "back", "b1", "b2")
	f.openRepoNotes(f.addExec(src, "b", domain.LadoRoleSingle, "").SessionID, src.ID, "front", "f1")
	f.openRepoNotes(f.addExec(src, "c", domain.LadoRoleSingle, "").SessionID, src.ID, domain.LadoSkillRepoRoot, "r1")
	f.openRepoNotes(f.addExec(src, "d", domain.LadoRoleSingle, "").SessionID, src.ID, "", "u1")
	f.openRepoNotes(f.addExec(src, "e", domain.LadoRoleSingle, "").SessionID, src.ID, "docs", "d1")

	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); !errors.Is(err, ladoskill.ErrRepoRequired) {
		t.Fatalf("workspace upkeep without a repository: %v, want ErrRepoRequired", err)
	}

	back := domain.LadoTask{ID: domain.LadoTaskID(f.id("back-upkeep")), ProjectID: f.project}
	f.store.tasks[back.ID] = back
	f.upkeep.task = back
	res, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "back")
	if err != nil || res.TaskID != back.ID || res.Items != 2 {
		t.Fatalf("back upkeep = %+v, %v", res, err)
	}
	if in := f.upkeep.inputs[0]; in.Folder != "back" || len(in.Items) != 2 {
		t.Fatalf("back upkeep input = %+v", in)
	}
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "back"); !errors.Is(err, domain.ErrLadoSkillUpkeepOpen) {
		t.Fatalf("second back upkeep: %v, want ErrLadoSkillUpkeepOpen", err)
	}

	front := domain.LadoTask{ID: domain.LadoTaskID(f.id("front-upkeep")), ProjectID: f.project}
	f.store.tasks[front.ID] = front
	f.upkeep.task = front
	res, err = f.svc.CreateSkillUpkeep(f.ctx, f.project, "front")
	if err != nil || res.TaskID != front.ID || res.Items != 1 {
		t.Fatalf("front upkeep with back's open = %+v, %v", res, err)
	}
	if in := f.upkeep.inputs[1]; in.Folder != "front" || len(in.Items) != 1 || in.Items[0].Wrong != "f1" {
		t.Fatalf("front upkeep input = %+v", in)
	}

	view := f.card()
	byRepo := map[string]domain.LadoSkillNoteRepo{}
	for _, r := range view.Repos {
		byRepo[r.Repo] = r
	}
	if r := byRepo["back"]; r.Open != 0 || r.UpkeepTaskID != back.ID || r.Blocked != "" {
		t.Fatalf("back = %+v", r)
	}
	if r := byRepo["front"]; r.Open != 0 || r.UpkeepTaskID != front.ID || r.Blocked != "" {
		t.Fatalf("front = %+v", r)
	}
	if r := byRepo[domain.LadoSkillRepoRoot]; r.Open != 1 || r.Blocked != domain.LadoSkillNoteRepoRoot {
		t.Fatalf("root = %+v", r)
	}
	if r := byRepo[""]; r.Open != 1 || r.Blocked != domain.LadoSkillNoteRepoUnknown {
		t.Fatalf("unplaced = %+v", r)
	}
	if r := byRepo["docs"]; r.Open != 1 || r.Blocked != domain.LadoSkillNoteRepoNoOrigin {
		t.Fatalf("docs = %+v", r)
	}
	if len(view.Repos) != 5 || view.Repos[len(view.Repos)-1].Repo != "" {
		t.Fatalf("repos = %+v, want five with the unplaced last", view.Repos)
	}

	// The back task's cancellation opens only back's notes again.
	f.setTask(back.ID, func(t *domain.LadoTask) { t.CancelledAt = now })
	f.scan()
	for _, r := range f.card().Repos {
		if r.Repo == "back" && (r.Open != 2 || r.UpkeepTaskID != "") {
			t.Fatalf("back after the cancellation = %+v", r)
		}
		if r.Repo == "front" && r.UpkeepTaskID != front.ID {
			t.Fatalf("front after back's cancellation = %+v", r)
		}
	}
}

// A folder the workspace does not register, one of another case and the
// root folder are not its repositories, whether or not notes of that name
// are open: the upkeep request says so before it looks at the notes, and
// creates no task (#242). A registered repository with no open note is
// still ErrLadoSkillNotesEmpty.
func TestWorkspaceUpkeepRefusesAnUnknownRepository(t *testing.T) {
	for _, repo := range []string{"nope", "Back", domain.LadoSkillRepoRoot} {
		for _, withNotes := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/notes=%v", repo, withNotes), func(t *testing.T) {
				f := newWorkspace(t)
				src := f.addTask("src")
				if withNotes {
					f.openRepoNotes(f.addExec(src, "a", domain.LadoRoleSingle, "").SessionID, src.ID, repo, "n1")
				}
				f.upkeep.task = domain.LadoTask{ID: domain.LadoTaskID(f.id("upkeep")), ProjectID: f.project}
				_, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, repo)
				var api *apierr.Error
				if !errors.As(err, &api) || api.Code != "LADO_REPOSITORY_NOT_IN_PROJECT" || api.Details["repository"] != repo {
					t.Fatalf("upkeep of %q: %v, want LADO_REPOSITORY_NOT_IN_PROJECT", repo, err)
				}
				if len(f.upkeep.inputs) != 0 {
					t.Fatalf("the upkeep task was created: %+v", f.upkeep.inputs)
				}
			})
		}
	}
	f := newWorkspace(t)
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "front"); !errors.Is(err, domain.ErrLadoSkillNotesEmpty) {
		t.Fatalf("upkeep of a registered repository without notes: %v, want ErrLadoSkillNotesEmpty", err)
	}
}

// A repository LADO could not read is marked unread on the card.
func TestWorkspaceCardMarksUnreadRepositories(t *testing.T) {
	f := newWorkspace(t)
	list := workspaceList
	list.Unread = []string{"front"}
	f.refs.by[f.project] = refsResult{list: &list}
	src := f.addTask("src")
	f.openRepoNotes(f.addExec(src, "a", domain.LadoRoleSingle, "").SessionID, src.ID, "front", "f1")
	view := f.card()
	if !slices.Equal(view.Unread, []string{"front"}) || len(view.Repos) != 1 || view.Repos[0].Blocked != domain.LadoSkillNoteRepoUnread {
		t.Fatalf("card = %+v", view)
	}
}

// A single-repository project has no repositories: the card lists none, and
// an upkeep task for a folder is refused.
func TestSingleRepoUpkeepRefusesARepository(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	f.openNotes(f.addExec(src, "a", domain.LadoRoleSingle, "").SessionID, src.ID, "verify", "w")
	_, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "back")
	var api *apierr.Error
	if !errors.As(err, &api) || api.Code != "LADO_REPOSITORY_NOT_IN_PROJECT" {
		t.Fatalf("single repository upkeep with a folder: %v", err)
	}
	if len(f.upkeep.inputs) != 0 {
		t.Fatal("the upkeep task was created")
	}
	if view := f.card(); view.Repos != nil || len(view.Open) != 1 {
		t.Fatalf("card = %+v", view)
	}
}

// A proposal's notes must be of one repository, and another repository's
// upkeep task does not hold them.
func TestWorkspaceCreateFromNotesByRepository(t *testing.T) {
	f := newWorkspace(t)
	src := f.addTask("src")
	f.openRepoNotes(f.addExec(src, "a", domain.LadoRoleSingle, "").SessionID, src.ID, "back", "b1")
	f.openRepoNotes(f.addExec(src, "b", domain.LadoRoleSingle, "").SessionID, src.ID, "front", "f1")
	idOf := map[string]domain.LadoSkillNoteID{}
	for _, n := range f.card().Open {
		idOf[n.Repo] = n.ID
	}
	c := &countingCreate{task: domain.LadoTask{ID: domain.LadoTaskID(f.id("proposal"))}}
	if _, err := f.svc.CreateFromNotes(f.ctx, f.project, []domain.LadoSkillNoteID{idOf["back"], idOf["front"]}, c.create); !errors.Is(err, ladoskill.ErrNotesChanged) {
		t.Fatalf("notes of two repositories: %v, want ErrNotesChanged", err)
	}

	back := domain.LadoTask{ID: domain.LadoTaskID(f.id("back-upkeep")), ProjectID: f.project}
	f.store.tasks[back.ID] = back
	f.upkeep.task = back
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "back"); err != nil {
		t.Fatal(err)
	}
	task, err := f.svc.CreateFromNotes(f.ctx, f.project, []domain.LadoSkillNoteID{idOf["front"]}, c.create)
	if err != nil || task.ID != c.task.ID || c.calls != 1 {
		t.Fatalf("front proposal with back's upkeep open = %+v, %v (calls %d)", task, err, c.calls)
	}
}
