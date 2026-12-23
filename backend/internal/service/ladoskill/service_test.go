package ladoskill_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var now = time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)

var (
	dbOnce sync.Once
	db     *sqlite.Store
	dbErr  error
)

// sharedDB is one migrated database for the package; each test uses ids of
// its own.
func sharedDB(t *testing.T) *sqlite.Store {
	t.Helper()
	dbOnce.Do(func() {
		dir, err := os.MkdirTemp("", "ladoskill-test-")
		if err != nil {
			dbErr = err
			return
		}
		db, dbErr = sqlite.Open(dir)
	})
	if dbErr != nil {
		t.Fatal(dbErr)
	}
	return db
}

// fakeStore is the real store for the skill tables, with the tasks, the
// executions, the transcripts and the projects of the test.
type fakeStore struct {
	*sqlite.Store
	mu       sync.Mutex
	tasks    map[domain.LadoTaskID]domain.LadoTask
	execs    []domain.LadoExecution
	sources  map[domain.SessionID][]domain.LadoTranscriptSource
	projects []domain.ProjectRecord
	repos    map[string][]domain.WorkspaceRepoRecord
	// sourceReads counts the transcript lookups.
	sourceReads int
}

func (f *fakeStore) ListLadoTasksToObserve(context.Context) ([]domain.LadoTask, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoTask
	for _, task := range f.tasks {
		if task.CancelledAt.IsZero() {
			out = append(out, task)
		}
	}
	slices.SortFunc(out, func(a, b domain.LadoTask) int { return strings.Compare(string(a.ID), string(b.ID)) })
	return out, nil
}

func (f *fakeStore) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	task, ok := f.tasks[id]
	return task, ok, nil
}

func (f *fakeStore) LadoExecution(_ context.Context, session domain.SessionID) (domain.LadoExecution, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.execs {
		if e.SessionID == session {
			return e, true, nil
		}
	}
	return domain.LadoExecution{}, false, nil
}

func (f *fakeStore) LadoExecutionsForEntry(_ context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoExecution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.LadoExecution
	for _, e := range f.execs {
		if e.QueueEntryID == entry {
			e.PR = domain.LadoExecutionPR{} // the store does not read PRs here
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeStore) ListLadoSessionTranscriptSources(_ context.Context, session domain.SessionID) ([]domain.LadoTranscriptSource, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sourceReads++
	return f.sources[session], nil
}

func (f *fakeStore) ListProjects(context.Context) ([]domain.ProjectRecord, error) {
	return f.projects, nil
}

func (f *fakeStore) ListWorkspaceRepos(_ context.Context, project string) ([]domain.WorkspaceRepoRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.repos[project], nil
}

type fakePlans map[domain.LadoPlanRevisionID]domain.LadoPlan

func (p fakePlans) SkillPlan(_ context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlan, error) {
	plan, ok := p[id]
	if !ok {
		return domain.LadoPlan{}, fmt.Errorf("no plan %s", id)
	}
	return plan, nil
}

type refsResult struct {
	refs  []domain.LadoSkillRef
	known bool
	// list, when set, is the whole list of a workspace project; refs and
	// known are then left out.
	list *domain.LadoSkillList
}

type fakeRefs struct {
	mu    sync.Mutex
	by    map[domain.ProjectID]refsResult
	calls int
}

func (r *fakeRefs) SkillList(_ context.Context, project domain.ProjectID) (domain.LadoSkillList, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	res := r.by[project]
	if res.list != nil {
		return *res.list, true, nil
	}
	return domain.LadoSkillList{Refs: res.refs}, res.known, nil
}

type fakeUpkeep struct {
	inputs []ladotask.SkillUpkeepInput
	task   domain.LadoTask
	err    error
}

func (u *fakeUpkeep) CreateFromSkillUpkeep(_ context.Context, in ladotask.SkillUpkeepInput) (domain.LadoTask, error) {
	u.inputs = append(u.inputs, in)
	return u.task, u.err
}

// The plan: part core does step 1, part ui step 2, and the integration
// worker step 3.
var skillPlan = domain.LadoPlan{
	Steps: []string{
		"[core] store (스킬: store-rules, api-rules)",
		"[ui] screen (스킬: design)",
		"[통합] docs (스킬: verify)",
	},
	Parts: []domain.LadoPlanPart{{ID: "core", Steps: []int{1}}, {ID: "ui", Steps: []int{2}}},
}

var skillRefs = []domain.LadoSkillRef{
	{Name: "store-rules", Path: ".claude/skills/store-rules/SKILL.md"},
	{Name: "api-rules", Path: ".agents/skills/api-rules/SKILL.md"},
	{Name: "design", Path: ".claude/skills/design/SKILL.md"},
	{Name: "verify", Path: ".claude/skills/verify/SKILL.md"},
	{Name: "verify", Path: ".agents/skills/verify/SKILL.md"},
	{Name: "bug-triage", Path: ".claude/skills/bug-triage/SKILL.md"},
}

type fixture struct {
	t       *testing.T
	ctx     context.Context
	prefix  string
	project domain.ProjectID
	store   *fakeStore
	refs    *fakeRefs
	plans   fakePlans
	upkeep  *fakeUpkeep
	svc     *ladoskill.Service
	dir     string
}

var unsafeID = regexp.MustCompile(`[^a-z0-9]+`)

func newFixture(t *testing.T) *fixture {
	t.Helper()
	prefix := unsafeID.ReplaceAllString(strings.ToLower(t.Name()), "-")
	f := &fixture{
		t: t, ctx: context.Background(), prefix: prefix, project: domain.ProjectID(prefix + "-p"),
		store:  &fakeStore{Store: sharedDB(t), tasks: map[domain.LadoTaskID]domain.LadoTask{}, sources: map[domain.SessionID][]domain.LadoTranscriptSource{}},
		refs:   &fakeRefs{by: map[domain.ProjectID]refsResult{}},
		plans:  fakePlans{domain.LadoPlanRevisionID(prefix + "-rev"): skillPlan},
		upkeep: &fakeUpkeep{},
		dir:    t.TempDir(),
	}
	f.store.projects = []domain.ProjectRecord{{ID: string(f.project)}}
	f.refs.by[f.project] = refsResult{refs: skillRefs, known: true}
	f.svc = ladoskill.New(ladoskill.Deps{
		Store: f.store, Plans: f.plans, References: f.refs, Upkeep: f.upkeep,
		Clock: func() time.Time { return now },
	})
	return f
}

func (f *fixture) id(s string) string { return f.prefix + "-" + s }

// addTask adds a running task of the fixture's project with one queue entry.
func (f *fixture) addTask(name string) domain.LadoTask {
	task := domain.LadoTask{
		ID: domain.LadoTaskID(f.id(name)), ProjectID: f.project, IssueRef: domain.IssueID("#" + name),
		Queue: domain.LadoQueueEntry{ID: domain.LadoQueueEntryID(f.id(name + "-entry"))},
	}
	f.store.tasks[task.ID] = task
	return task
}

// addExec adds an execution of the task's entry and a Claude transcript
// path for it, which does not exist until written.
func (f *fixture) addExec(task domain.LadoTask, session, role, part string) domain.LadoExecution {
	exec := domain.LadoExecution{
		SessionID: domain.SessionID(f.id(session)), TaskID: task.ID, QueueEntryID: task.Queue.ID,
		PlanRevisionID: domain.LadoPlanRevisionID(f.prefix + "-rev"), Role: role, PartID: part,
	}
	f.store.execs = append(f.store.execs, exec)
	f.store.sources[exec.SessionID] = []domain.LadoTranscriptSource{{Kind: domain.UsageSourceClaudeMain, Path: f.transcript(exec.SessionID)}}
	return exec
}

func (f *fixture) transcript(session domain.SessionID) string {
	return filepath.Join(f.dir, string(session)+".jsonl")
}

// readLines are a Claude Read call of path and its result.
func readLines(id, path string) string {
	return fmt.Sprintf(`{"isSidechain":false,"type":"assistant","timestamp":"2026-12-22T08:00:00.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_%[1]s","name":"Read","input":{"file_path":"/work/repo/%[2]s"}}]}}
{"isSidechain":false,"type":"user","timestamp":"2026-12-22T08:00:01.000Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_%[1]s","content":[{"type":"text","text":"1\t---\n"}]}]}}
`, id, path)
}

// otherCall is a tool call that reads no skill.
func otherCall(id string) string {
	return fmt.Sprintf(`{"isSidechain":false,"type":"assistant","timestamp":"2026-12-22T08:00:02.000Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_%s","name":"Bash","input":{"command":"go build ./..."}}]}}
`, id)
}

func (f *fixture) write(session domain.SessionID, content string) {
	f.t.Helper()
	file, err := os.OpenFile(f.transcript(session), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	if _, err := file.WriteString(content); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) scan() {
	f.t.Helper()
	if err := f.svc.ScanSkillUse(f.ctx); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) use(session domain.SessionID) domain.LadoSkillUseView {
	f.t.Helper()
	view, err := f.svc.SkillUse(f.ctx, session)
	if err != nil {
		f.t.Fatal(err)
	}
	return view
}

// states is "session/name=state" for every skill of the view, extras with a
// "+".
func states(view domain.LadoSkillUseView, prefix string) []string {
	var out []string
	for _, s := range view.Sessions {
		id := strings.TrimPrefix(string(s.SessionID), prefix+"-")
		for _, skill := range s.Skills {
			out = append(out, id+"/"+skill.Name+"="+string(skill.State))
		}
		for _, skill := range s.Extra {
			out = append(out, id+"/+"+skill.Name+"="+string(skill.State))
		}
	}
	return out
}

func (f *fixture) setExec(session domain.SessionID, change func(*domain.LadoExecution)) {
	for i := range f.store.execs {
		if f.store.execs[i].SessionID == session {
			change(&f.store.execs[i])
		}
	}
}

// exec is the session's execution as the store has it now.
func (f *fixture) exec(session domain.SessionID) domain.LadoExecution {
	f.t.Helper()
	for _, e := range f.store.execs {
		if e.SessionID == session {
			return e
		}
	}
	f.t.Fatalf("no execution of %s", session)
	return domain.LadoExecution{}
}

func (f *fixture) setTask(id domain.LadoTaskID, change func(*domain.LadoTask)) {
	task := f.store.tasks[id]
	change(&task)
	f.store.tasks[id] = task
}

// (a), (d): a part reads one of its two skills; each role gets only its own
// steps' skills and the merge worker none; the view shows every session of
// the approval.
func TestSkillUseByRole(t *testing.T) {
	f := newFixture(t)
	task := f.addTask("t")
	core := f.addExec(task, "core", domain.LadoRolePart, "core")
	ui := f.addExec(task, "ui", domain.LadoRolePart, "ui")
	merge := f.addExec(task, "merge", domain.LadoRoleMerge, "")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.write(core.SessionID, readLines("1", ".claude/skills/store-rules/SKILL.md")+otherCall("2"))
	f.write(ui.SessionID, otherCall("3"))
	f.write(merge.SessionID, readLines("4", ".claude/skills/design/SKILL.md"))
	f.write(integ.SessionID, readLines("5", ".claude/skills/verify/SKILL.md"))
	f.scan()

	got := states(f.use(integ.SessionID), f.prefix)
	want := []string{"core/store-rules=read", "core/api-rules=not_read", "ui/design=not_read", "integ/verify=read"}
	if !slices.Equal(got, want) {
		t.Fatalf("skill use = %q, want %q", got, want)
	}
	if !slices.Equal(states(f.use(core.SessionID), f.prefix), want) {
		t.Fatal("a part's view differs from the integration's")
	}
	view := f.use(core.SessionID)
	if s := view.Sessions[0]; s.Role != domain.LadoRolePart || s.PartID != "core" || !s.ScannedAt.Equal(now) || s.Problem != "" {
		t.Fatalf("core session = %+v", s)
	}
	if skill := view.Sessions[0].Skills[0]; skill.Path != ".claude/skills/store-rules/SKILL.md" || skill.How != domain.LadoSkillHowFileRead || skill.ReadAt.IsZero() {
		t.Fatalf("read skill = %+v", skill)
	}
	reads, err := f.store.LadoSkillReads(f.ctx, merge.SessionID)
	if err != nil || len(reads) != 0 {
		t.Fatalf("merge reads = %+v, %v; want none", reads, err)
	}
}

// (c): a skill in both .claude/skills and .agents/skills is read through
// either SKILL.md.
func TestSkillInTwoFolders(t *testing.T) {
	for _, path := range []string{".claude/skills/verify/SKILL.md", ".agents/skills/verify/SKILL.md"} {
		t.Run(strings.Split(path, "/")[0], func(t *testing.T) {
			f := newFixture(t)
			task := f.addTask("t")
			integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
			f.write(integ.SessionID, readLines("1", path))
			f.scan()
			view := f.use(integ.SessionID)
			if got := states(view, f.prefix); !slices.Equal(got, []string{"integ/verify=read"}) {
				t.Fatalf("skill use = %q", got)
			}
			if view.Sessions[0].Skills[0].Path != path {
				t.Fatalf("path = %q, want %q", view.Sessions[0].Skills[0].Path, path)
			}
		})
	}
}

// (b): without a transcript a skill is unconfirmed; a stored read stays
// after the transcript and the skill are gone.
func TestMissingTranscriptAndStoredReads(t *testing.T) {
	f := newFixture(t)
	task := f.addTask("t")
	core := f.addExec(task, "core", domain.LadoRolePart, "core")
	f.scan()
	view := f.use(core.SessionID)
	if got := states(view, f.prefix); !slices.Equal(got, []string{"core/store-rules=unconfirmed", "core/api-rules=unconfirmed"}) {
		t.Fatalf("skill use without a transcript = %q", got)
	}
	if view.Sessions[0].Problem == "" {
		t.Fatal("a missing transcript shows no problem")
	}

	f.write(core.SessionID, readLines("1", ".claude/skills/store-rules/SKILL.md"))
	f.scan()
	if got := states(f.use(core.SessionID), f.prefix); !slices.Equal(got, []string{"core/store-rules=read", "core/api-rules=not_read"}) {
		t.Fatalf("skill use after the read = %q", got)
	}

	if err := os.Remove(f.transcript(core.SessionID)); err != nil {
		t.Fatal(err)
	}
	f.refs.by[f.project] = refsResult{known: true} // every skill deleted
	f.scan()
	got := states(f.use(core.SessionID), f.prefix)
	if !slices.Equal(got, []string{"core/store-rules=read", "core/api-rules=unconfirmed"}) {
		t.Fatalf("skill use after the transcript and skills went = %q", got)
	}
}

// A transcript read to its end without one tool call is unconfirmed.
func TestTranscriptWithoutToolCalls(t *testing.T) {
	f := newFixture(t)
	task := f.addTask("t")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.write(integ.SessionID, `{"type":"something-new","text":"hello"}`+"\n")
	f.scan()
	view := f.use(integ.SessionID)
	if got := states(view, f.prefix); !slices.Equal(got, []string{"integ/verify=unconfirmed"}) || view.Sessions[0].Problem == "" {
		t.Fatalf("skill use = %q, problem %q", got, view.Sessions[0].Problem)
	}
}

// (e): a plan that names no skill reads no transcript and no skill list.
func TestPlanWithoutSkillsReadsNothing(t *testing.T) {
	f := newFixture(t)
	f.plans[domain.LadoPlanRevisionID(f.prefix+"-rev")] = domain.LadoPlan{Steps: []string{"Add the route", "Test it"}}
	f.refs.by[f.project] = refsResult{known: true} // a project without skills
	task := f.addTask("t")
	single := f.addExec(task, "single", domain.LadoRoleSingle, "")
	f.write(single.SessionID, otherCall("1"))
	f.scan()
	if f.store.sourceReads != 0 || f.refs.calls != 0 {
		t.Fatalf("transcript lookups %d, skill list reads %d; want none", f.store.sourceReads, f.refs.calls)
	}
	if view := f.use(single.SessionID); view.Sessions == nil || len(view.Sessions) != 0 {
		t.Fatalf("sessions = %+v, want an empty list", view.Sessions)
	}
}

// A project whose skill list is unknown (a scratch project, say): no
// check, no stored report, no sessions.
func TestUnknownSkillListIsLeftOut(t *testing.T) {
	f := newFixture(t)
	f.refs.by[f.project] = refsResult{known: false}
	task := f.addTask("t")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.write(integ.SessionID, readLines("1", ".claude/skills/verify/SKILL.md"))
	f.scan()
	if reads, _ := f.store.LadoSkillReads(f.ctx, integ.SessionID); len(reads) != 0 {
		t.Fatalf("reads = %+v, want none", reads)
	}
	if view := f.use(integ.SessionID); len(view.Sessions) != 0 {
		t.Fatalf("sessions = %+v", view.Sessions)
	}
	if err := f.svc.RecordSkillReport(f.ctx, integ.SessionID, domain.LadoSkillReport{Extra: []string{"bug-triage"}}); err != nil {
		t.Fatal(err)
	}
	if notes, _ := f.store.LadoSkillNotesOfSession(f.ctx, integ.SessionID); len(notes) != 0 {
		t.Fatalf("notes = %+v, want none", notes)
	}
}

// An extra skill reported after its read is found by reading again from the
// start; extra notes stay waiting and out of the card.
func TestExtraSkillRereadsFromStart(t *testing.T) {
	f := newFixture(t)
	task := f.addTask("t")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.write(integ.SessionID, readLines("1", ".claude/skills/bug-triage/SKILL.md")+readLines("2", ".claude/skills/verify/SKILL.md"))
	f.scan()
	if err := f.svc.RecordSkillReport(f.ctx, integ.SessionID, domain.LadoSkillReport{Extra: []string{"bug-triage", "verify"}}); err != nil {
		t.Fatal(err)
	}
	f.scan()
	if got := states(f.use(integ.SessionID), f.prefix); !slices.Equal(got, []string{"integ/verify=read", "integ/+bug-triage=read"}) {
		t.Fatalf("skill use = %q", got)
	}
	view, err := f.svc.SkillNotes(f.ctx, f.project)
	if err != nil || len(view.Open) != 0 || view.Waiting != 0 {
		t.Fatalf("card = %+v, %v; want no extra in it", view, err)
	}
}

// A finished task's sessions are read once more and then left; a session
// LADO never checked is not read after its task finished.
func TestFinishedTaskIsReadOnceMore(t *testing.T) {
	f := newFixture(t)
	task := f.addTask("t")
	integ := f.addExec(task, "integ", domain.LadoRoleIntegration, "")
	f.scan()
	f.write(integ.SessionID, readLines("1", ".claude/skills/verify/SKILL.md"))
	f.setTask(task.ID, func(t *domain.LadoTask) {
		t.Execution = integ
		t.Execution.PR = domain.LadoExecutionPR{URL: "u", Merged: true}
	})
	f.scan()
	if got := states(f.use(integ.SessionID), f.prefix); !slices.Equal(got, []string{"integ/verify=read"}) {
		t.Fatalf("skill use after the last read = %q", got)
	}
	reads := f.store.sourceReads
	f.scan()
	if f.store.sourceReads != reads {
		t.Fatal("a finished task was read again")
	}

	old := f.addTask("old")
	oldExec := f.addExec(old, "old", domain.LadoRoleIntegration, "")
	f.setTask(old.ID, func(t *domain.LadoTask) {
		t.Execution = oldExec
		t.Execution.PR = domain.LadoExecutionPR{URL: "u", Merged: true}
	})
	f.write(oldExec.SessionID, readLines("1", ".claude/skills/verify/SKILL.md"))
	f.scan()
	if r, _ := f.store.LadoSkillReads(f.ctx, oldExec.SessionID); len(r) != 0 {
		t.Fatalf("an unchecked finished session was read: %+v", r)
	}
}

func (f *fixture) report(session domain.SessionID, report domain.LadoSkillReport) {
	f.t.Helper()
	if err := f.svc.RecordSkillReport(f.ctx, session, report); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) card() domain.LadoSkillNotesView {
	f.t.Helper()
	view, err := f.svc.SkillNotes(f.ctx, f.project)
	if err != nil {
		f.t.Fatal(err)
	}
	return view
}

func update(skill, wrong string) domain.LadoSkillReport {
	return domain.LadoSkillReport{Updates: []domain.LadoSkillUpdate{{Skill: skill, Wrong: wrong, Right: "now right"}}}
}

// (f), (h): notes wait for their session's PR, a newer report replaces
// them, a merge opens them, and a closed PR or a cancelled task drops them.
func TestNotesFollowTheirPR(t *testing.T) {
	f := newFixture(t)
	merged := f.addTask("merged")
	mergedExec := f.addExec(merged, "a", domain.LadoRoleSingle, "")
	closed := f.addTask("closed")
	closedExec := f.addExec(closed, "b", domain.LadoRoleSingle, "")
	cancelled := f.addTask("cancelled")
	cancelledExec := f.addExec(cancelled, "c", domain.LadoRoleSingle, "")
	// A first attempt that ended without a PR, whose task another session's
	// PR completes, and one whose task the issue closes without any PR.
	takenOver := f.addTask("taken-over")
	firstExec := f.addExec(takenOver, "d", domain.LadoRoleSingle, "")
	issueClosed := f.addTask("issue-closed")
	noPRExec := f.addExec(issueClosed, "f", domain.LadoRoleSingle, "")

	f.report(mergedExec.SessionID, update("verify", "old statement"))
	f.report(mergedExec.SessionID, domain.LadoSkillReport{
		Updates:    []domain.LadoSkillUpdate{{Skill: "verify", Wrong: "new statement", Right: "right"}},
		Candidates: []domain.LadoSkillCandidate{{Name: "db-change", Covers: "the DB change flow"}},
	})
	f.report(closedExec.SessionID, update("design", "x"))
	f.report(cancelledExec.SessionID, update("design", "y"))
	f.report(firstExec.SessionID, update("design", "z"))
	f.report(noPRExec.SessionID, update("design", "w"))
	f.scan()
	if view := f.card(); len(view.Open) != 0 || view.Waiting != 6 {
		t.Fatalf("card before any merge = %+v, want 6 waiting", view)
	}

	f.setExec(mergedExec.SessionID, func(e *domain.LadoExecution) { e.PR = domain.LadoExecutionPR{URL: "u", Merged: true} })
	f.setExec(closedExec.SessionID, func(e *domain.LadoExecution) { e.PR = domain.LadoExecutionPR{URL: "u", Closed: true} })
	f.setTask(cancelled.ID, func(t *domain.LadoTask) { t.CancelledAt = now })
	f.setExec(firstExec.SessionID, func(e *domain.LadoExecution) { e.SessionTerminated = true })
	second := f.addExec(takenOver, "e", domain.LadoRoleSingle, "")
	f.setTask(takenOver.ID, func(t *domain.LadoTask) {
		t.Execution = second
		t.Execution.PR = domain.LadoExecutionPR{URL: "u2", Merged: true}
	})
	f.setExec(noPRExec.SessionID, func(e *domain.LadoExecution) { e.SessionTerminated = true })
	f.setTask(issueClosed.ID, func(t *domain.LadoTask) {
		t.Execution = f.exec(noPRExec.SessionID)
		t.Issue.State = domain.IssueDone
	})
	if got := f.store.tasks[takenOver.ID].State(); got != domain.LadoTaskCompleted {
		t.Fatalf("taken-over task state = %q, want completed", got)
	}
	if got := f.store.tasks[issueClosed.ID].State(); got != domain.LadoTaskClosedUnmerged {
		t.Fatalf("issue-closed task state = %q, want closed unmerged", got)
	}
	f.scan()
	view := f.card()
	if view.Waiting != 0 || len(view.Open) != 2 {
		t.Fatalf("card after the merge = %+v", view)
	}
	if n := view.Open[0]; n.Skill != "verify" || n.Wrong != "new statement" || n.IssueRef != "#merged" {
		t.Fatalf("open note = %+v", n)
	}
	// The finished tasks' notes of sessions without a merged PR drop too.
	for _, session := range []domain.SessionID{closedExec.SessionID, cancelledExec.SessionID, firstExec.SessionID, noPRExec.SessionID} {
		notes, err := f.store.LadoSkillNotesOfSession(f.ctx, session)
		if err != nil || len(notes) != 1 || notes[0].State != domain.LadoSkillNoteDropped {
			t.Fatalf("notes of %s = %+v, %v; want dropped", session, notes, err)
		}
	}
	// A report after the merge no longer changes the open notes.
	f.report(mergedExec.SessionID, domain.LadoSkillReport{})
	if view := f.card(); len(view.Open) != 2 {
		t.Fatalf("open notes after an empty report = %d", len(view.Open))
	}
}

// openNotes stores and opens one update note per wrong statement.
func (f *fixture) openNotes(session domain.SessionID, task domain.LadoTaskID, skill string, wrongs ...string) {
	f.t.Helper()
	var notes []domain.LadoSkillNote
	for _, w := range wrongs {
		notes = append(notes, domain.LadoSkillNote{ProjectID: f.project, TaskID: task, SessionID: session, Kind: domain.LadoSkillNoteUpdate, Skill: skill, Wrong: w, Right: "r"})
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

// (g): the upkeep task takes the open notes once, refuses a second one while
// open, finishes them on its merge and opens them again on its cancellation.
func TestSkillUpkeep(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); !errors.Is(err, domain.ErrLadoSkillNotesEmpty) {
		t.Fatalf("upkeep without notes: %v", err)
	}
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	b := f.addExec(src, "b", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "same", "other")
	f.openNotes(b.SessionID, src.ID, "verify", "same")

	upkeep := domain.LadoTask{ID: domain.LadoTaskID(f.id("upkeep")), ProjectID: f.project}
	f.store.tasks[upkeep.ID] = upkeep
	f.upkeep.task = upkeep
	res, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "")
	if err != nil || res.TaskID != upkeep.ID || res.Items != 3 {
		t.Fatalf("upkeep = %+v, %v", res, err)
	}
	in := f.upkeep.inputs[0]
	if in.ProjectID != f.project || len(in.Items) != 3 || in.Items[0].SourceIssue != "#src" || in.Items[0].Kind != "update" {
		t.Fatalf("upkeep input = %+v", in)
	}
	if view := f.card(); len(view.Open) != 0 || view.UpkeepTaskID != upkeep.ID {
		t.Fatalf("card with the upkeep task = %+v", view)
	}
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); !errors.Is(err, domain.ErrLadoSkillUpkeepOpen) {
		t.Fatalf("second upkeep: %v", err)
	}

	f.setTask(upkeep.ID, func(t *domain.LadoTask) { t.CancelledAt = now })
	f.scan()
	if view := f.card(); len(view.Open) != 3 || view.UpkeepTaskID != "" {
		t.Fatalf("card after the cancellation = %+v", view)
	}

	again := domain.LadoTask{ID: domain.LadoTaskID(f.id("again")), ProjectID: f.project}
	f.store.tasks[again.ID] = again
	f.upkeep.task = again
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); err != nil {
		t.Fatal(err)
	}
	f.setTask(again.ID, func(t *domain.LadoTask) {
		t.Execution = domain.LadoExecution{SessionID: "s", PR: domain.LadoExecutionPR{URL: "u", Merged: true}}
	})
	f.scan()
	view := f.card()
	if len(view.Open) != 0 || view.UpkeepTaskID != "" {
		t.Fatalf("card after the merge = %+v", view)
	}
	notes, _ := f.store.LadoSkillNotesOfSession(f.ctx, a.SessionID)
	for _, n := range notes {
		if n.State != domain.LadoSkillNoteDone {
			t.Fatalf("note after the merge = %+v, want done", n)
		}
	}
}

// An unconfirmed issue still ties the notes to the pending task.
func TestSkillUpkeepPendingTaskTakesTheNotes(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "w")
	pending := domain.LadoTask{ID: domain.LadoTaskID(f.id("pending")), ProjectID: f.project}
	f.store.tasks[pending.ID] = pending
	f.upkeep.task, f.upkeep.err = pending, errors.New("LADO_ISSUE_CREATE_UNCONFIRMED")
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); err == nil || !strings.Contains(err.Error(), "UNCONFIRMED") {
		t.Fatalf("upkeep error = %v", err)
	}
	if view := f.card(); view.UpkeepTaskID != pending.ID || len(view.Open) != 0 {
		t.Fatalf("card = %+v, want the notes on the pending task", view)
	}

}

// A failure without a task leaves the notes open.
func TestSkillUpkeepFailureKeepsTheNotesOpen(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "w")
	f.upkeep.err = errors.New("boom")
	if _, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, ""); err == nil {
		t.Fatal("no error")
	}
	if view := f.card(); len(view.Open) != 1 {
		t.Fatalf("card = %+v, want the note open", view)
	}
}

// One issue lists at most 50 distinct items; the rest stay open.
func TestSkillUpkeepTakesFiftyItems(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	var wrongs []string
	for i := range 51 {
		wrongs = append(wrongs, fmt.Sprintf("wrong %02d", i))
	}
	f.openNotes(a.SessionID, src.ID, "verify", wrongs...)
	f.upkeep.task = domain.LadoTask{ID: domain.LadoTaskID(f.id("upkeep"))}
	res, err := f.svc.CreateSkillUpkeep(f.ctx, f.project, "")
	if err != nil || res.Items != 50 || len(f.upkeep.inputs[0].Items) != 50 {
		t.Fatalf("upkeep = %+v, %v", res, err)
	}
	if view := f.card(); len(view.Open) != 1 || view.Open[0].Wrong != "wrong 50" {
		t.Fatalf("card = %+v, want the 51st open", view)
	}
}

func TestDismissSkillNote(t *testing.T) {
	f := newFixture(t)
	src := f.addTask("src")
	a := f.addExec(src, "a", domain.LadoRoleSingle, "")
	f.openNotes(a.SessionID, src.ID, "verify", "w")
	id := f.card().Open[0].ID
	if err := f.svc.DismissSkillNote(f.ctx, "another-project", id); !errors.Is(err, domain.ErrLadoSkillNoteNotFound) {
		t.Fatalf("dismiss in another project: %v", err)
	}
	if err := f.svc.DismissSkillNote(f.ctx, f.project, id); err != nil {
		t.Fatal(err)
	}
	if view := f.card(); len(view.Open) != 0 {
		t.Fatalf("card = %+v", view)
	}
	if err := f.svc.DismissSkillNote(f.ctx, f.project, id); !errors.Is(err, domain.ErrLadoSkillNoteNotFound) {
		t.Fatalf("second dismiss: %v", err)
	}
}
