package ladotask

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// newGitLabWorkspaceFixture is a workspace whose child front has a GitLab
// origin, back a GitHub one and docs none.
func newGitLabWorkspaceFixture(t *testing.T) (*taskFixture, *fakeTracker, string) {
	t.Helper()
	fx := newTaskFixture(t, "git@github.com:acme/demo.git")
	children := []domain.WorkspaceRepoRecord{
		{Name: "back", RelativePath: "back", RepoOriginURL: "git@github.com:acme/back.git", RegisteredAt: taskEpoch},
		{Name: "docs", RelativePath: "docs", RegisteredAt: taskEpoch},
		{Name: "front", RelativePath: "apps/front", RepoOriginURL: "git@gitlab.com:acme/front.git", RegisteredAt: taskEpoch},
	}
	project := domain.ProjectRecord{ID: "demo", Kind: domain.ProjectKindWorkspace, Path: t.TempDir(), RegisteredAt: taskEpoch}
	if err := fx.store.UpsertWorkspaceProject(context.Background(), project, children); err != nil {
		t.Fatalf("seed workspace: %v", err)
	}
	repo, err := domain.LadoTrackerRepoFromOrigin("git@gitlab.com:acme/front.git")
	if err != nil {
		t.Fatalf("parse the GitLab origin: %v", err)
	}
	ref := domain.LadoRepoRef(repo)
	front := newFakeTracker()
	fx.clients.byRepo = map[string]*fakeTracker{ref: front, "github:acme/back": newFakeTracker()}
	return fx, front, ref
}

// onlyIssue is a tracker's one issue.
func onlyIssue(t *testing.T, tracker *fakeTracker) domain.Issue {
	t.Helper()
	if len(tracker.issues) != 1 {
		t.Fatalf("issues = %+v, want one", tracker.issues)
	}
	for _, issue := range tracker.issues {
		return issue
	}
	return domain.Issue{}
}

// A workspace's upkeep issue goes to the GitHub child's repository, names it,
// and names the skills as the repository has them.
func TestCreateFromSkillUpkeepInAWorkspaceChild(t *testing.T) {
	ws := newWorkspaceTaskFixture(t)
	ctx := context.Background()
	items := []SkillUpkeepItem{
		{Kind: "update", Skill: "`back/verify`", Wrong: "dev-web runs on port 3000", Right: "5173"},
		{Kind: "update", Skill: "verify", Wrong: "dev-web runs on port 3000", Right: "5173"},
		{Kind: "candidate", Skill: "back/billing-sync", Wrong: "how invoices sync"},
	}
	task, err := ws.svc.CreateFromSkillUpkeep(ctx, SkillUpkeepInput{ProjectID: "demo", Language: domain.LadoResponseLanguageKorean, Items: items, Folder: "back"})
	if err != nil {
		t.Fatalf("CreateFromSkillUpkeep: %v", err)
	}
	if task.IssueRef != "github:acme/back#1" || len(ws.frontTracker.issues) != 0 {
		t.Fatalf("task = %+v, front issues %v; want the issue in acme/back only", task, ws.frontTracker.issues)
	}
	issue := ws.backTracker.issues["acme/back#1"]
	if issue.Title != "스킬 정리 — 갱신 1건, 후보 1건" {
		t.Fatalf("title = %q", issue.Title)
	}
	for _, want := range []string{
		"### 저장소\n\n- 저장소: `back` (`github:acme/back`)\n- 스킬 이름과 경로는 이 저장소 폴더 기준입니다.\n\n### 규칙\n\n",
		"- `verify`\n  - 틀린 내용: dev-web runs on port 3000\n",
		"- `billing-sync` — how invoices sync\n",
		domain.LadoTaskMarker(task.ID),
	} {
		if !strings.Contains(issue.Body, want) {
			t.Fatalf("body misses %q:\n%s", want, issue.Body)
		}
	}
	if strings.Contains(issue.Body, "back/verify") || strings.Contains(issue.Body, "back/billing") {
		t.Fatalf("body names a skill with the folder:\n%s", issue.Body)
	}

	// In English.
	if _, err := ws.svc.CreateFromSkillUpkeep(ctx, SkillUpkeepInput{ProjectID: "demo", Language: domain.LadoResponseLanguageEnglish, Items: items, Folder: "front"}); err != nil {
		t.Fatalf("CreateFromSkillUpkeep in front: %v", err)
	}
	body := ws.frontTracker.issues["acme/front#1"].Body
	if !strings.Contains(body, "### Repository\n\n- Repository: `front` (`github:acme/front`)\n- Skill names and paths are relative to this repository's folder.\n\n### Rules\n\n") {
		t.Fatalf("English body misses the repository:\n%s", body)
	}
}

// A workspace's proposal issue goes to the GitLab child's repository, found by
// its exact folder, and names it in the target.
func TestCreateFromSkillProposalInAGitLabChild(t *testing.T) {
	fx, front, ref := newGitLabWorkspaceFixture(t)
	in := proposalInput("update")
	in.Skill = "apps/front/queue-parts"
	in.Folder = "apps/front"
	task, err := fx.svc.CreateFromSkillProposal(context.Background(), in)
	if err != nil {
		t.Fatalf("CreateFromSkillProposal: %v", err)
	}
	issue := onlyIssue(t, front)
	if !strings.HasPrefix(string(task.IssueRef), "gitlab:") || issue.Title != "스킬 수정 제안 — queue-parts: 파트 대기열의 규칙" {
		t.Fatalf("task = %+v, issue title %q; want a GitLab issue for queue-parts", task, issue.Title)
	}
	want := "- 종류: 기존 스킬 수정 `queue-parts`\n- 저장소: `apps/front` (`" + ref + "`)\n- 스킬 이름과 경로는 이 저장소 폴더 기준입니다.\n- 기능: "
	if !strings.Contains(issue.Body, want) {
		t.Fatalf("body misses %q:\n%s", want, issue.Body)
	}
	if len(fx.tracker.issues) != 0 {
		t.Fatalf("the project tracker has issues %v, want none", fx.tracker.issues)
	}

	// The upkeep issue goes there too.
	if _, err := fx.svc.CreateFromSkillUpkeep(context.Background(), SkillUpkeepInput{
		ProjectID: "demo", Items: []SkillUpkeepItem{{Kind: "update", Skill: "queue-parts", Wrong: "x"}}, Folder: "apps/front",
	}); err != nil {
		t.Fatalf("CreateFromSkillUpkeep in the GitLab child: %v", err)
	}
	if len(front.issues) != 2 {
		t.Fatalf("GitLab issues = %v, want the proposal and the upkeep issue", front.issues)
	}
}

// A child without an origin, a folder the workspace does not register (or
// only a part of one), the root folder and a folder of a single-repository
// project make no issue and call no tracker.
func TestSkillIssuesRefuseAFolderWithoutARepository(t *testing.T) {
	ctx := context.Background()
	items := []SkillUpkeepItem{{Kind: "update", Skill: "verify", Wrong: "port 3000", Right: "5173"}}
	for _, c := range []struct {
		name, folder, code string
		single             bool
	}{
		{name: "no origin", folder: "docs", code: "LADO_REPOSITORY_NOT_CONNECTED"},
		{name: "not registered", folder: "nope", code: "LADO_REPOSITORY_NOT_IN_PROJECT"},
		{name: "part of a folder", folder: "apps", code: "LADO_REPOSITORY_NOT_IN_PROJECT"},
		{name: "another case", folder: "Back", code: "LADO_REPOSITORY_NOT_IN_PROJECT"},
		{name: "root", folder: domain.LadoSkillRepoRoot, code: "LADO_REPOSITORY_NOT_IN_PROJECT"},
		{name: "single repository", folder: "back", code: "LADO_REPOSITORY_NOT_IN_PROJECT", single: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			var fx *taskFixture
			if c.single {
				fx = newGitHubTaskFixture(t)
			} else {
				fx, _, _ = newGitLabWorkspaceFixture(t)
			}
			_, err := fx.svc.CreateFromSkillUpkeep(ctx, SkillUpkeepInput{ProjectID: "demo", Items: items, Folder: c.folder})
			if apiCode(err) != c.code {
				t.Fatalf("upkeep error = %v, want %s", err, c.code)
			}
			in := proposalInput("create")
			in.Folder = c.folder
			if _, err := fx.svc.CreateFromSkillProposal(ctx, in); apiCode(err) != c.code {
				t.Fatalf("proposal error = %v, want %s", err, c.code)
			}
			if len(fx.clients.repos) != 0 {
				t.Fatalf("tracker calls = %v, want none", fx.clients.repos)
			}
			if tasks := fx.tasks(t, true); len(tasks) != 0 {
				t.Fatalf("tasks = %+v, want none", tasks)
			}
		})
	}
}
