package ladotask

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeRunPlans answers RunPlan with the plan of a session, or err.
type fakeRunPlans struct {
	plans map[domain.SessionID]RunPlan
	err   error
}

func (f fakeRunPlans) RunPlan(_ context.Context, rec domain.SessionRecord) (RunPlan, bool, error) {
	if f.err != nil {
		return RunPlan{}, false, f.err
	}
	plan, ok := f.plans[rec.ID]
	return plan, ok, nil
}

// fakePartReviews answers LadoPartReview with its reviews, or err.
type fakePartReviews struct {
	reviews map[domain.LadoPartReviewID]domain.LadoPartReview
	err     error
}

func (f fakePartReviews) LadoPartReview(_ context.Context, id domain.LadoPartReviewID) (domain.LadoPartReview, bool, error) {
	if f.err != nil {
		return domain.LadoPartReview{}, false, f.err
	}
	review, ok := f.reviews[id]
	return review, ok, nil
}

// workspacesReader is the type of PromptSource.Workspaces.
type workspacesReader = interface {
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
	ListWorkspaceRepos(ctx context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error)
}

// fakeWorkspaces answers LadoTask with its tasks and ListWorkspaceRepos
// with the demo workspace's children, or taskErr and reposErr.
type fakeWorkspaces struct {
	tasks    map[domain.LadoTaskID]domain.LadoTask
	children []domain.WorkspaceRepoRecord
	taskErr  error
	reposErr error
}

func (f fakeWorkspaces) LadoTask(_ context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	if f.taskErr != nil {
		return domain.LadoTask{}, false, f.taskErr
	}
	task, ok := f.tasks[id]
	return task, ok, nil
}

func (f fakeWorkspaces) ListWorkspaceRepos(_ context.Context, project string) ([]domain.WorkspaceRepoRecord, error) {
	if f.reposErr != nil {
		return nil, f.reposErr
	}
	if project != "demo" {
		return nil, nil
	}
	return f.children, nil
}

// issueWorkspaces is the demo workspace's children, each with its own
// origin, and the task lado-task-docs, whose issue is in issueRepo
// ("acme/<name>").
func issueWorkspaces(t *testing.T, issueRepo string) fakeWorkspaces {
	t.Helper()
	repo, err := domain.LadoTrackerRepoFromOrigin("https://github.com/" + issueRepo + ".git")
	if err != nil {
		t.Fatal(err)
	}
	return fakeWorkspaces{
		tasks: map[domain.LadoTaskID]domain.LadoTask{"lado-task-docs": {ID: "lado-task-docs", ProjectID: "demo", Repo: repo}},
		children: []domain.WorkspaceRepoRecord{
			{ProjectID: "demo", Name: "front", RelativePath: "front", RepoOriginURL: "git@github.com:acme/front.git"},
			{ProjectID: "demo", Name: "back", RelativePath: "back", RepoOriginURL: "https://github.com/acme/back.git"},
			{ProjectID: "demo", Name: "shared", RelativePath: "shared", RepoOriginURL: "https://github.com/acme/shared.git"},
		},
	}
}

// pathsPlan is a plan without repos or parts that changes paths, whose step
// names front's ui-kit; its revision is of the task lado-task-docs.
func pathsPlan(role string, paths ...string) RunPlan {
	return RunPlan{
		Run:      domain.LadoRunRequest{Role: role},
		Revision: domain.LadoPlanRevision{TaskID: "lado-task-docs"},
		Plan:     domain.LadoPlan{Steps: []string{"Change it (스킬: front/ui-kit)"}, AffectedPaths: paths},
	}
}

// workspaceReferences is a workspace project's list: the root folder's
// skill and instructions, a root skill git does not track, the skills,
// agent and instructions of back and front, both with a skill verify, and
// shared, which LADO could not read.
func workspaceReferences() *domain.LadoReferenceList {
	return &domain.LadoReferenceList{
		Workspace: true,
		Repos:     []string{"back", "front", "shared"},
		Unread:    []string{"shared"},
		Refs: []domain.LadoProjectReference{
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: ".claude/skills/root-guide/SKILL.md", Name: "root-guide", Description: "How the workspace is laid out.", Repo: domain.LadoSkillRepoRoot},
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: ".claude/skills/scratch/SKILL.md", Name: "scratch", Description: "Untracked notes.", Repo: domain.LadoSkillRepoRoot, Untracked: true},
			{Kind: domain.LadoSetupKindInstructions, Loader: domain.LadoSetupToolClaudeCode, Path: "CLAUDE.md", Name: "CLAUDE.md", Repo: domain.LadoSkillRepoRoot},
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: "back/.claude/skills/verify/SKILL.md", Name: "verify", Description: "Back checks.", Repo: "back"},
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolCodex, Path: "back/.agents/skills/verify/SKILL.md", Name: "verify", Description: "Back checks, Codex copy.", Repo: "back"},
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: "back/.claude/skills/api-flow/SKILL.md", Name: "api-flow", Description: "How requests move.", Repo: "back"},
			{Kind: domain.LadoSetupKindAgent, Loader: domain.LadoSetupToolClaudeCode, Path: "back/.claude/agents/db-debugger.md", Name: "db-debugger", Description: "Finds slow queries.", Repo: "back"},
			{Kind: domain.LadoSetupKindInstructions, Loader: domain.LadoSetupToolCodex, Path: "back/AGENTS.md", Name: "AGENTS.md", Repo: "back"},
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: "front/.claude/skills/verify/SKILL.md", Name: "verify", Description: "Front checks.", Repo: "front"},
			{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode, Path: "front/.claude/skills/ui-kit/SKILL.md", Name: "ui-kit", Description: "The component kit.", Repo: "front"},
			{Kind: domain.LadoSetupKindInstructions, Loader: domain.LadoSetupToolClaudeCode, Path: "front/CLAUDE.md", Name: "CLAUDE.md", Repo: "front"},
		},
	}
}

// recordSession records a demo project worker session of clientRequestID.
func recordSession(t *testing.T, pf *planFixture, clientRequestID string) domain.SessionID {
	t.Helper()
	rec, err := pf.store.CreateSession(context.Background(), domain.SessionRecord{ProjectID: "demo", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		ClientRequestID: clientRequestID, ClientRequestHash: strings.Repeat("e", 64), CreatedAt: pf.now, UpdatedAt: pf.now})
	if err != nil {
		t.Fatal(err)
	}
	return rec.ID
}

// workspacePlan has a part of back whose step names front's ui-kit and a
// part of front.
func workspacePlan() domain.LadoPlan {
	return domain.LadoPlan{
		Steps: []string{"Change the API (스킬: api-flow, front/ui-kit)", "Change the screen (스킬: front/verify)"},
		Repos: []string{"back", "front"},
		Parts: []domain.LadoPlanPart{
			{ID: "api", Steps: []int{1}, AffectedPaths: []string{"back/internal/**"}},
			{ID: "ui", Steps: []int{2}, AffectedPaths: []string{"front/src/**"}},
		},
	}
}

// A workspace project's section (#239) groups the root folder and every
// repository under headings, with paths from the working folder, leaves out
// the root's untracked skill and names the unread repository in one line;
// the designer hears how to name a skill two repositories have.
func TestWorkspaceReferencesGroupByRepository(t *testing.T) {
	pf := newPlanFixture(t)
	sessions := recordReferenceSessions(t, pf, domain.HarnessClaudeCode)
	source := PromptSource{Settings: pf.store, Sessions: pf.store, Policies: pf.store, References: &fakeReferences{list: workspaceReferences()}}

	for name, id := range map[string]domain.SessionID{"worker": sessions.worker, "designer": sessions.designer} {
		_, section := referencesOf(t, source, domain.KindWorker, id, domain.HarnessClaudeCode)
		root := strings.Index(section, "\n### Root folder\n")
		back := strings.Index(section, "\n### Repository `back`\n")
		front := strings.Index(section, "\n### Repository `front`\n")
		if !strings.Contains(section, referencesWorkspaceIntro) || strings.Contains(section, referencesIntro) ||
			root < 0 || back < root || front < back || strings.Contains(section, "### Repository `shared`") {
			t.Fatalf("%s: section without its groups:\n%s", name, section)
		}
		for _, want := range []string{
			"(back/.claude/skills/verify/SKILL.md)", "(front/.claude/skills/verify/SKILL.md)",
			"(back/.claude/agents/db-debugger.md)", "- instructions back/AGENTS.md", "- instructions front/CLAUDE.md",
			"skill root-guide", fmt.Sprintf(referencesWorkspaceUnread, "`shared`"),
		} {
			if !strings.Contains(section, want) {
				t.Fatalf("%s: section without %q:\n%s", name, want, section)
			}
		}
		// The root folder's CLAUDE.md is the one Claude Code reads by
		// itself; the untracked skill and back's Codex copy are left out.
		for _, unwanted := range []string{"scratch", "back/.agents/skills/verify", "- instructions CLAUDE.md", "These lists hold"} {
			if strings.Contains(section, unwanted) {
				t.Fatalf("%s: section with %q:\n%s", name, unwanted, section)
			}
		}
		// A child repository's skills are read with the file reading tool.
		backGroup := section[back:front]
		if !strings.Contains(listOf(backGroup, "Not loaded by Claude Code; read them with your file reading tool:"), "skill verify — Back checks.") {
			t.Fatalf("%s: back's skills are not to be read:\n%s", name, backGroup)
		}
		if designer := strings.Contains(section, referencesWorkspaceDesigner); designer != (name == "designer") {
			t.Fatalf("%s: the designer's naming sentence is there: %v", name, designer)
		}
		// A worker reports its skill findings with their repository, in the
		// lines ladoqueue's workspace prompts give (#239 integration).
		if name == "worker" && (!strings.Contains(section, SkillReportWorkspaceLines) || strings.Contains(section, SkillReportLines)) {
			t.Fatalf("worker: section without the workspace report lines:\n%s", section)
		}
	}
}

// A part worker, a part's merge worker and a part reviewer of back alone get
// the root folder, back and the skill of front their steps name, and not
// front's others; a run worker gets its plan's repositories.
func TestWorkspaceReferencesScopeOfRunSessions(t *testing.T) {
	pf := newPlanFixture(t)
	part := recordSession(t, pf, "lado:lado-queue-part/1")
	merge := recordSession(t, pf, "lado:lado-queue-merge/1")
	single := recordSession(t, pf, "lado:lado-queue-single/1")
	reviewer := recordSession(t, pf, domain.LadoPartReviewerClientRequestID("review-api"))
	plan := workspacePlan()
	frontOnly := plan
	frontOnly.Repos = []string{"front"}
	plans := fakeRunPlans{plans: map[domain.SessionID]RunPlan{
		part:   {Run: domain.LadoRunRequest{Role: domain.LadoRolePart, Part: "api"}, Plan: plan},
		merge:  {Run: domain.LadoRunRequest{Role: domain.LadoRoleMerge, Part: "api"}, Plan: plan},
		single: {Run: domain.LadoRunRequest{Role: domain.LadoRoleSingle}, Plan: frontOnly},
	}}
	// The review's range of front holds no commit, as part_review.go gives
	// every run repository a range.
	reviews := fakePartReviews{reviews: map[domain.LadoPartReviewID]domain.LadoPartReview{
		"review-api": {ID: "review-api", PartID: "api", PartSessionID: part, Ranges: []domain.LadoPartReviewRange{
			{Repo: "back", BaseSHA: strings.Repeat("a", 40), HeadSHA: strings.Repeat("b", 40)},
			{Repo: "front", BaseSHA: strings.Repeat("c", 40), HeadSHA: strings.Repeat("c", 40)},
		}},
	}}
	source := PromptSource{Settings: pf.store, Sessions: pf.store, Policies: pf.store,
		References: &fakeReferences{list: workspaceReferences()}, Plans: plans, PartReviews: reviews}

	for name, id := range map[string]domain.SessionID{"part worker": part, "merge worker": merge, "part reviewer": reviewer} {
		_, section := referencesOf(t, source, domain.KindWorker, id, domain.HarnessClaudeCode)
		for _, want := range []string{
			"### Root folder", "### Repository `back`", "(back/.claude/skills/api-flow/SKILL.md)",
			"### Repository `front`", "(front/.claude/skills/ui-kit/SKILL.md)", fmt.Sprintf(referencesWorkspaceScope, "`back`"),
		} {
			if !strings.Contains(section, want) {
				t.Fatalf("%s: section without %q:\n%s", name, want, section)
			}
		}
		for _, unwanted := range []string{"front/.claude/skills/verify", "front/CLAUDE.md", "shared"} {
			if strings.Contains(section, unwanted) {
				t.Fatalf("%s: section with %q:\n%s", name, unwanted, section)
			}
		}
	}

	// A single worker takes every step, so back's api-flow, which the first
	// one names, is listed, and back's other files are not.
	_, section := referencesOf(t, source, domain.KindWorker, single, domain.HarnessClaudeCode)
	if !strings.Contains(section, fmt.Sprintf(referencesWorkspaceScope, "`front`")) || !strings.Contains(section, "(back/.claude/skills/api-flow/SKILL.md)") ||
		strings.Contains(section, "back/.claude/skills/verify") || strings.Contains(section, "back/AGENTS.md") ||
		!strings.Contains(section, "(front/.claude/skills/verify/SKILL.md)") {
		t.Fatalf("run worker of front:\n%s", section)
	}

	// A plan without repos runs in the repository its paths lie in, by
	// domain.LadoPlanRepos (#242): a single and an integration worker of a
	// plan of front/** get the root folder and front, and from back only
	// the skill their step names; no task or child is read for it.
	integration := recordSession(t, pf, "lado:lado-queue-integ/1")
	singleFront := pathsPlan(domain.LadoRoleSingle, "front/src/**", "front/CLAUDE.md")
	singleFront.Plan.Steps = []string{"Change the screen (스킬: back/api-flow)"}
	frontPaths := source
	frontPaths.Plans = fakeRunPlans{plans: map[domain.SessionID]RunPlan{
		single:      singleFront,
		integration: pathsPlan(domain.LadoRoleIntegration, "front/src/**"),
	}}
	frontPaths.Workspaces = fakeWorkspaces{taskErr: errors.New("the task is not read for paths inside a child")}
	for name, id := range map[string]domain.SessionID{"single worker": single, "integration worker": integration} {
		_, section := referencesOf(t, frontPaths, domain.KindWorker, id, domain.HarnessClaudeCode)
		for _, want := range []string{
			"### Root folder", "skill root-guide", "### Repository `front`", "(front/.claude/skills/verify/SKILL.md)",
			"(front/.claude/skills/ui-kit/SKILL.md)", "- instructions front/CLAUDE.md", fmt.Sprintf(referencesWorkspaceScope, "`front`"),
		} {
			if !strings.Contains(section, want) {
				t.Fatalf("%s of front/**: section without %q:\n%s", name, want, section)
			}
		}
		for _, unwanted := range []string{"back/.claude/skills/verify", "back/AGENTS.md", "back/.claude/agents/", "shared"} {
			if strings.Contains(section, unwanted) {
				t.Fatalf("%s of front/**: section with %q:\n%s", name, unwanted, section)
			}
		}
		if named := strings.Contains(section, "(back/.claude/skills/api-flow/SKILL.md)"); named != (name == "single worker") {
			t.Fatalf("%s of front/**: back's api-flow, which only the single worker's step names, listed: %v\n%s", name, named, section)
		}
	}

	// Paths in no child, docs/** or **, run in the repository that holds
	// the issue, back: it is listed with the root folder, and from front
	// only the ui-kit the step names.
	for _, paths := range []string{"docs/**", "**"} {
		issue := source
		issue.Plans = fakeRunPlans{plans: map[domain.SessionID]RunPlan{single: pathsPlan(domain.LadoRoleSingle, paths)}}
		issue.Workspaces = issueWorkspaces(t, "acme/back")
		_, section := referencesOf(t, issue, domain.KindWorker, single, domain.HarnessClaudeCode)
		for _, want := range []string{
			"### Root folder", "skill root-guide", "### Repository `back`", "(back/.claude/skills/verify/SKILL.md)", "(back/.claude/skills/api-flow/SKILL.md)",
			"- instructions back/AGENTS.md", "(front/.claude/skills/ui-kit/SKILL.md)", fmt.Sprintf(referencesWorkspaceScope, "`back`"),
		} {
			if !strings.Contains(section, want) {
				t.Fatalf("plan of %s with back's issue: section without %q:\n%s", paths, want, section)
			}
		}
		for _, unwanted := range []string{"front/.claude/skills/verify", "front/CLAUDE.md", "shared"} {
			if strings.Contains(section, unwanted) {
				t.Fatalf("plan of %s with back's issue: section with %q:\n%s", paths, unwanted, section)
			}
		}
	}
}

// When LADO cannot tell a session's repositories, it lists every one, and
// logs when reading them failed.
func TestWorkspaceReferencesWithoutAScope(t *testing.T) {
	pf := newPlanFixture(t)
	part := recordSession(t, pf, "lado:lado-queue-part/1")
	reviewer := recordSession(t, pf, domain.LadoPartReviewerClientRequestID("review-api"))
	noRepos := workspacePlan()
	noRepos.Repos = nil
	single := recordSession(t, pf, "lado:lado-queue-single/1")
	var logs bytes.Buffer
	base := PromptSource{Settings: pf.store, Sessions: pf.store, Policies: pf.store, References: &fakeReferences{list: workspaceReferences()},
		Log: slog.New(slog.NewTextHandler(&logs, nil))}
	// outside is base with the single worker's plan and workspaces (nil for
	// no Workspaces).
	outside := func(plan RunPlan, workspaces workspacesReader) PromptSource {
		s := base
		s.Plans = fakeRunPlans{plans: map[domain.SessionID]RunPlan{single: plan}}
		s.Workspaces = workspaces
		return s
	}

	cases := []struct {
		name    string
		session domain.SessionID
		plans   PromptSource
		logged  bool
	}{
		{"no Plans", part, base, false},
		{"no PartReviews", reviewer, func() PromptSource { s := base; s.Plans = fakeRunPlans{}; return s }(), false},
		{"a run LADO cannot read", part, func() PromptSource { s := base; s.Plans = fakeRunPlans{err: errors.New("blob gone")}; return s }(), true},
		{"a review LADO cannot read", reviewer, func() PromptSource {
			s := base
			s.PartReviews = fakePartReviews{err: errors.New("database is locked")}
			return s
		}(), true},
		{"no run", part, func() PromptSource { s := base; s.Plans = fakeRunPlans{}; return s }(), false},
		{"a plan without repos", single, func() PromptSource {
			s := base
			s.Plans = fakeRunPlans{plans: map[domain.SessionID]RunPlan{single: {Plan: noRepos}}}
			return s
		}(), false},
		// A plan without repos whose paths lie in two children (#242).
		{"paths in two children", single, outside(pathsPlan(domain.LadoRoleSingle, "back/**", "front/**"), issueWorkspaces(t, "acme/back")), false},
		// Paths in no child, and LADO cannot find the issue's repository.
		{"paths outside without Workspaces", single, outside(pathsPlan(domain.LadoRoleSingle, "docs/**"), nil), false},
		{"paths outside without the task", single, outside(pathsPlan(domain.LadoRoleSingle, "docs/**"), fakeWorkspaces{children: issueWorkspaces(t, "acme/back").children}), false},
		{"paths outside, issue in no child", single, outside(pathsPlan(domain.LadoRoleSingle, "docs/**"), issueWorkspaces(t, "acme/elsewhere")), false},
		{"paths outside, a task LADO cannot read", single, outside(pathsPlan(domain.LadoRoleSingle, "docs/**"), fakeWorkspaces{taskErr: errors.New("database is locked")}), true},
		{"paths outside, children LADO cannot read", single, outside(pathsPlan(domain.LadoRoleSingle, "**"), func() fakeWorkspaces {
			w := issueWorkspaces(t, "acme/back")
			w.reposErr = errors.New("database is locked")
			return w
		}()), true},
	}
	for _, c := range cases {
		logs.Reset()
		_, section := referencesOf(t, c.plans, domain.KindWorker, c.session, domain.HarnessClaudeCode)
		if !strings.Contains(section, "(front/.claude/skills/verify/SKILL.md)") || !strings.Contains(section, "(back/.claude/skills/verify/SKILL.md)") ||
			!strings.Contains(section, fmt.Sprintf(referencesWorkspaceUnread, "`shared`")) || strings.Contains(section, "These lists hold") {
			t.Fatalf("%s: section without every repository:\n%s", c.name, section)
		}
		if logged := strings.Contains(logs.String(), "could not read"); logged != c.logged {
			t.Fatalf("%s: logged %v, want %v: %s", c.name, logged, c.logged, logs.String())
		}
	}
}

// Over the size limit, every repository keeps lines and says how many it
// left out, and the section stays within the limit.
func TestWorkspaceReferencesLimit(t *testing.T) {
	list := &domain.LadoReferenceList{Workspace: true, Repos: []string{"back", "front"}}
	for _, repo := range list.Repos {
		for i := range 35 {
			name := fmt.Sprintf("skill-%02d", i)
			list.Refs = append(list.Refs, domain.LadoProjectReference{Kind: domain.LadoSetupKindSkill, Loader: domain.LadoSetupToolClaudeCode,
				Path: repo + "/.claude/skills/" + name + "/SKILL.md", Name: name, Description: strings.Repeat("설명 ", 30), Repo: repo})
		}
	}
	section := renderWorkspaceReferences(referenceImplementer, domain.HarnessClaudeCode, *list, workspaceScope{all: true})
	if len(section) > referencesSectionMax || !utf8.ValidString(section) {
		t.Fatalf("section of %d bytes, want at most %d", len(section), referencesSectionMax)
	}
	back, front := strings.Index(section, "### Repository `back`"), strings.Index(section, "### Repository `front`")
	if back < 0 || front < back {
		t.Fatalf("section without both repositories:\n%s", section)
	}
	for name, group := range map[string]string{"back": section[back:front], "front": section[front:]} {
		if !strings.Contains(group, "skill skill-00") || !strings.Contains(group, "\n- … and ") {
			t.Fatalf("%s group:\n%s", name, group)
		}
	}
	if strings.Count(section, "skill skill-") < 10 {
		t.Fatalf("section keeps too few lines:\n%s", section)
	}
}
