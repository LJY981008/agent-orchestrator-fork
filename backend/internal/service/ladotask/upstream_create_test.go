package ladotask

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func upstreamIssue() domain.LadoUpstreamSyncIssue {
	return domain.LadoUpstreamSyncIssue{
		Remote: "upstream", RemoteURL: "https://github.com/origin-org/tool.git", Branch: "main",
		BaseRef: "origin/main", UpstreamSHA: strings.Repeat("a", 40), BaseSHA: strings.Repeat("b", 40),
		MergeBase: strings.Repeat("c", 40), NewCommits: 240, OverlapFiles: []string{"backend/go.mod"},
	}
}

func TestCreateFromUpstreamSyncMakesASyncTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	task, err := fx.svc.CreateFromUpstreamSync(ctx, UpstreamCreateInput{
		ProjectID: "demo", Language: domain.LadoResponseLanguageKorean, Issue: upstreamIssue(),
	})
	if err != nil {
		t.Fatalf("CreateFromUpstreamSync: %v", err)
	}
	if task.Source != "" || task.IssueRef != "github:acme/demo#1" {
		t.Fatalf("task = %+v, want a linked task with an empty source", task)
	}
	issue := fx.tracker.issues["acme/demo#1"]
	if issue.Title != "upstream 동기화 — upstream/main 새 커밋 240개 (@aaaaaaa)" {
		t.Fatalf("title = %q", issue.Title)
	}
	for _, want := range []string{strings.Repeat("a", 40), "`backend/go.mod`", "docs/LJY-PRD/upstream-sync.md", domain.LadoTaskMarker(task.ID)} {
		if !strings.Contains(issue.Body, want) {
			t.Fatalf("body misses %q:\n%s", want, issue.Body)
		}
	}

	// Another language gets the English text.
	task, err = fx.svc.CreateFromUpstreamSync(ctx, UpstreamCreateInput{ProjectID: "demo", Language: "en", Issue: upstreamIssue()})
	if err != nil || !strings.HasPrefix(fx.tracker.issues["acme/demo#2"].Title, "upstream sync — 240 new commits") {
		t.Fatalf("English: %+v, %v, title %q", task, err, fx.tracker.issues["acme/demo#2"].Title)
	}
}

func TestCreateFromUpstreamSyncReturnsTheUnconfirmedTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	fx.tracker.lostAnswer = errors.New("connection reset by peer")
	fx.tracker.listErr = errors.New("rate limited")
	task, err := fx.svc.CreateFromUpstreamSync(context.Background(), UpstreamCreateInput{ProjectID: "demo", Issue: upstreamIssue()})
	if apiCode(err) != "LADO_ISSUE_CREATE_UNCONFIRMED" || task.ID == "" || task.IssueRef != "" {
		t.Fatalf("task = %+v, err = %v; want the pending task with the unconfirmed error", task, err)
	}

	// The pending task counts as there: its issue may exist.
	got, ok, err := fx.svc.UpstreamSyncTask(context.Background(), task.ID)
	if err != nil || !ok || got.ID != task.ID || domain.LadoUpstreamSyncTaskClosed(got.State()) {
		t.Fatalf("UpstreamSyncTask(pending) = %+v, %v, %v; want it open", got, ok, err)
	}
}

func TestUpstreamSyncTaskReadsTheIssueAgain(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	if _, ok, err := fx.svc.UpstreamSyncTask(ctx, "lado-task-gone"); err != nil || ok {
		t.Fatalf("UpstreamSyncTask(gone) = %v, %v; want not there", ok, err)
	}
	task, err := fx.svc.CreateFromUpstreamSync(ctx, UpstreamCreateInput{ProjectID: "demo", Issue: upstreamIssue()})
	if err != nil {
		t.Fatalf("CreateFromUpstreamSync: %v", err)
	}
	got, ok, err := fx.svc.UpstreamSyncTask(ctx, task.ID)
	if err != nil || !ok || domain.LadoUpstreamSyncTaskClosed(got.State()) {
		t.Fatalf("UpstreamSyncTask(open) = %+v, %v, %v; want it open", got.State(), ok, err)
	}

	// The developer closes the issue by hand: the task is closed unmerged.
	issue := fx.tracker.issues["acme/demo#1"]
	issue.State = domain.IssueDone
	fx.tracker.issues["acme/demo#1"] = issue
	got, ok, err = fx.svc.UpstreamSyncTask(ctx, task.ID)
	if err != nil || !ok || got.State() != domain.LadoTaskClosedUnmerged {
		t.Fatalf("UpstreamSyncTask(closed issue) = %q, %v, %v; want closed_unmerged", got.State(), ok, err)
	}
}
