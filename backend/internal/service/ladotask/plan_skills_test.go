package ladotask

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeSkillRefs is the smallest stand-in for ladosetup.Service's
// SkillList: fixed skills of a single repository project, or list when it is
// a workspace's, whether the project is known, an error, and the calls it
// got.
type fakeSkillRefs struct {
	mu       sync.Mutex
	refs     []domain.LadoSkillRef
	list     *domain.LadoSkillList
	known    bool
	err      error
	calls    []domain.ProjectID
	deadline time.Duration
}

func (f *fakeSkillRefs) SkillList(ctx context.Context, id domain.ProjectID) (domain.LadoSkillList, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, id)
	if d, ok := ctx.Deadline(); ok {
		f.deadline = time.Until(d)
	}
	if f.list != nil {
		return *f.list, f.known, f.err
	}
	return domain.LadoSkillList{Refs: f.refs}, f.known, f.err
}

func (f *fakeSkillRefs) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// withSkills is a worker plan whose step marks skills, quoted as a plan
// quotes a step that holds a colon.
func (pf *planFixture) withSkills(plan, marks string) string {
	return strings.Replace(plan, "  - Add the login route\n", "  - 'Add the login route "+marks+"'\n", 1)
}

func projectSkills() *fakeSkillRefs {
	return &fakeSkillRefs{known: true, refs: []domain.LadoSkillRef{
		{Name: "verify", Path: ".claude/skills/verify/SKILL.md"},
		{Name: "verify", Path: ".agents/skills/verify/SKILL.md"},
	}}
}

// The plan view lists the names the project has no skill of, waits at most
// two seconds for the list, and the plan can still be approved.
func TestPlanViewListsUnknownSkills(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	refs := projectSkills()
	pf.svc.deps.References = refs
	rev := pf.pinLegacy(t, pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: `/verify`, missing-skill, 없음)"))
	view, err := pf.svc.Plan(ctx, rev.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !slices.Equal(view.UnknownSkills, []string{"missing-skill"}) {
		t.Fatalf("unknown skills = %q, want [missing-skill]", view.UnknownSkills)
	}
	if len(refs.calls) != 1 || refs.calls[0] != pf.task.ProjectID {
		t.Fatalf("SkillList calls = %v, want one for the task's project", refs.calls)
	}
	if refs.deadline <= 0 || refs.deadline > planViewSkillsTimeout {
		t.Fatalf("the plan view waited up to %s, want at most %s", refs.deadline, planViewSkillsTimeout)
	}
	if _, err := pf.svc.ApprovePlan(ctx, rev.ID, rev.SHA256, policyA, pf.proof(rev.ID)); err != nil {
		t.Fatalf("ApprovePlan with an unknown skill: %v", err)
	}
}

// A project References does not know, an error and no References give no
// warning, and the plan view goes on; a plan that names no skill does not
// ask for the list.
func TestPlanViewWithoutASkillCheck(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	rev := pf.pinLegacy(t, pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: missing-skill)"))
	for name, refs := range map[string]*fakeSkillRefs{
		"not known": {known: false},
		"an error":  {known: true, err: errors.New("git ls-files gave no answer")},
		"none":      nil,
	} {
		if refs == nil {
			pf.svc.deps.References = nil
		} else {
			pf.svc.deps.References = refs
		}
		view, err := pf.svc.Plan(ctx, rev.ID)
		if err != nil || view.Content == "" || view.UnknownSkills != nil {
			t.Fatalf("%s: view %+v, err %v, want the plan without a warning", name, view.UnknownSkills, err)
		}
	}

	plain := pf.pinLegacy(t, pf.workerPlan("issue", "", "backend/**", "docs/**"))
	refs := projectSkills()
	pf.svc.deps.References = refs
	if view, err := pf.svc.Plan(ctx, plain.ID); err != nil || view.UnknownSkills != nil {
		t.Fatalf("a plan without skills: %q, %v", view.UnknownSkills, err)
	}
	if refs.callCount() != 0 {
		t.Fatalf("a plan without skills asked for the list %d times", refs.callCount())
	}
}

// The critic's first message has a section on the names the project has no
// skill of; without them, or when the list cannot be read, it has none.
func TestCriticMessageNamesUnknownSkills(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	req := domain.LadoPlanRequest{ID: "req-critic"}
	pf.svc.deps.References = projectSkills()
	draft := []byte(pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: verify, missing-skill)"))
	message := pf.svc.criticMessage(ctx, pf.latest(t), req, draft)
	if !strings.Contains(message, "## Skill names") || !strings.Contains(message, "`missing-skill`") ||
		strings.Contains(message, "`verify`") || !strings.Contains(message, "do not block the approval") {
		t.Fatalf("critic message:\n%s", message)
	}
	if strings.Index(message, "## Skill names") > strings.Index(message, "## Draft") {
		t.Fatalf("the skill section comes after the draft:\n%s", message)
	}

	known := []byte(pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: verify)"))
	if message := pf.svc.criticMessage(ctx, pf.latest(t), req, known); strings.Contains(message, "## Skill names") {
		t.Fatalf("a draft of known skills has the section:\n%s", message)
	}
	pf.svc.deps.References = &fakeSkillRefs{err: errors.New("no answer")}
	if message := pf.svc.criticMessage(ctx, pf.latest(t), req, draft); strings.Contains(message, "## Skill names") || !strings.Contains(message, "## Draft") {
		t.Fatalf("with an error the critic message is:\n%s", message)
	}
}

// When LADO skips the review, the designer hears which names the project
// has no skill of, and can submit the final plan.
func TestSkippedReviewNamesUnknownSkills(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	pf.svc.deps.References = projectSkills()
	req := pf.requestAndStart(t, PlanRequestInput{TaskID: pf.task.ID})
	designer := pf.designer(t, req.ID)

	pf.now = pf.now.Add(5 * time.Minute)
	pf.submit(t, req.ID, designer, pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: verify, missing-skill)"), true)
	pf.svc.DrivePlanWorkers(ctx)
	critique, _, _ := pf.store.LadoPlanCritique(ctx, req.ID, 0)
	if critique.State != domain.LadoCritiqueSkipped {
		t.Fatalf("critique = %+v, want a skipped review", critique)
	}
	sent := pf.sessions.messages(designer)
	if len(sent) != 1 || !strings.Contains(sent[0], "skipped the review") ||
		!strings.Contains(sent[0], "no skill of the project named `missing-skill`") || strings.Contains(sent[0], "`verify`") ||
		!strings.Contains(sent[0], "does not block the approval") {
		t.Fatalf("designer messages = %q", sent)
	}

	pf.now = pf.now.Add(2 * time.Minute)
	final := pf.withSkills(pf.workerPlan("issue", "검수를 건너뜀: 영향 경로 1개", "backend/**"), "(스킬: verify, missing-skill)")
	pf.submit(t, req.ID, designer, final, false)
	pf.pin(t, designer)
	if task := pf.latest(t); task.Plan.Latest.ID == "" || !task.Plan.Latest.Valid() {
		t.Fatalf("the final plan with an unknown skill was not pinned as valid: %+v", task.Plan.Latest)
	}
}

// The skipped message without unknown names is as before, and a name with a
// format verb does not break it.
func TestSkippedMessageText(t *testing.T) {
	req := domain.LadoPlanRequest{ID: "req-1"}
	plain := skippedMessage(req, "1 affected path", skillNameCheck{})
	if strings.Contains(plain, "no skill of the project") || !strings.Contains(plain, "검수를 건너뜀") {
		t.Fatalf("plain skipped message:\n%s", plain)
	}
	odd := skippedMessage(req, "1 affected path", skillNameCheck{unknown: []string{"100%s"}})
	if !strings.Contains(odd, "`100%s`") || strings.Contains(odd, "%!") {
		t.Fatalf("skipped message with a format verb:\n%s", odd)
	}
	many := make([]string, unknownSkillsListed+3)
	for i := range many {
		many[i] = "s" + strings.Repeat("x", i)
	}
	if text := skillNamesText(many); !strings.HasSuffix(text, " and 3 more") || strings.Count(text, "`") != 2*unknownSkillsListed {
		t.Fatalf("names text = %q", text)
	}
}

// workspaceSkills is a workspace project's skills: verify in both child
// repositories, a skill of back alone and one in the root folder git does
// not track, with unread as the repositories LADO could not read.
func workspaceSkills(unread ...string) *fakeSkillRefs {
	return &fakeSkillRefs{known: true, list: &domain.LadoSkillList{
		Workspace: true,
		Repos:     []string{"back", "front"},
		Unread:    unread,
		Refs: []domain.LadoSkillRef{
			{Name: "root-only", Path: ".claude/skills/root-only/SKILL.md", Repo: domain.LadoSkillRepoRoot, Untracked: true},
			{Name: "api-flow", Path: "back/.claude/skills/api-flow/SKILL.md", Repo: "back"},
			{Name: "verify", Path: "back/.claude/skills/verify/SKILL.md", Repo: "back"},
			{Name: "verify", Path: "back/.agents/skills/verify/SKILL.md", Repo: "back"},
			{Name: "verify", Path: "front/.claude/skills/verify/SKILL.md", Repo: "front"},
		},
	}}
}

// In a workspace project (#239) a skill of the root folder alone is known,
// a name skills of two repositories have is ambiguous and not unknown, a
// name with its repository is neither, and a name no skill has is unknown
// once every repository was read; while one is unread, it is not.
func TestPlanViewWorkspaceSkillNames(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	rev := pf.pinLegacy(t, pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: verify, back/verify, root-only, api-flow, missing-skill)"))

	pf.svc.deps.References = workspaceSkills()
	view, err := pf.svc.Plan(ctx, rev.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if !slices.Equal(view.UnknownSkills, []string{"missing-skill"}) || !slices.Equal(view.AmbiguousSkills, []string{"verify"}) {
		t.Fatalf("unknown %q, ambiguous %q; want [missing-skill] and [verify]", view.UnknownSkills, view.AmbiguousSkills)
	}

	pf.svc.deps.References = workspaceSkills("shared")
	view, err = pf.svc.Plan(ctx, rev.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if view.UnknownSkills != nil || !slices.Equal(view.AmbiguousSkills, []string{"verify"}) {
		t.Fatalf("with an unread repository: unknown %q, ambiguous %q; want none and [verify]", view.UnknownSkills, view.AmbiguousSkills)
	}

	if _, err := pf.svc.ApprovePlan(ctx, rev.ID, rev.SHA256, policyA, pf.proof(rev.ID)); err != nil {
		t.Fatalf("ApprovePlan with an ambiguous skill: %v", err)
	}
}

// The critic hears which names are ambiguous, with the names that pick one
// repository's skill and the form to write them in; a single repository
// project's draft never gets that paragraph.
func TestCriticMessageNamesAmbiguousSkills(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	req := domain.LadoPlanRequest{ID: "req-critic"}
	pf.svc.deps.References = workspaceSkills()
	draft := []byte(pf.withSkills(pf.workerPlan("issue", "", "backend/**"), "(스킬: verify, api-flow)"))
	message := pf.svc.criticMessage(ctx, pf.latest(t), req, draft)
	if !strings.Contains(message, "## Skill names") || !strings.Contains(message, "`verify` (`back/verify`, `front/verify`)") ||
		!strings.Contains(message, ambiguousSkillsForm) || strings.Contains(message, "`api-flow`") ||
		strings.Contains(message, "tracks no skill of that name") {
		t.Fatalf("critic message:\n%s", message)
	}

	pf.svc.deps.References = projectSkills()
	if message := pf.svc.criticMessage(ctx, pf.latest(t), req, draft); strings.Contains(message, "more than one of the project's repositories") {
		t.Fatalf("a single repository's critic message names ambiguous skills:\n%s", message)
	}
}

// The skipped message names the ambiguous skills with the form to write
// them in, after the unknown ones.
func TestSkippedMessageNamesAmbiguousSkills(t *testing.T) {
	req := domain.LadoPlanRequest{ID: "req-1"}
	text := skippedMessage(req, "1 affected path", skillNameCheck{
		unknown:   []string{"missing-skill"},
		ambiguous: []string{"verify"},
		choices:   map[string][]string{"verify": {"back/verify", "./verify"}},
	})
	unknown := strings.Index(text, "no skill of the project named `missing-skill`")
	ambiguous := strings.Index(text, "has a skill named `verify` (`back/verify`, `./verify`)")
	if unknown < 0 || ambiguous < unknown || !strings.Contains(text, ambiguousSkillsForm) {
		t.Fatalf("skipped message:\n%s", text)
	}
}
