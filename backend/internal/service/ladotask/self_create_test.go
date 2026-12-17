package ladotask

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A self-watch issue makes a task with no source, like one the developer
// created, with a one-line title and the body and marker (#170).
func TestCreateFromSelfWatchMakesAPlainTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	task, err := fx.svc.CreateFromSelfWatch(context.Background(), domain.LadoSelfIssueInput{
		ProjectID: "demo",
		Title:     "자가 개선: plan worker\nspawn_failed",
		Body:      "## 원인 후보\n\n1. x\n",
	})
	if err != nil {
		t.Fatalf("CreateFromSelfWatch: %v", err)
	}
	if task.Source != "" || task.IssueRef != "github:acme/demo#1" || task.Agent != "" {
		t.Fatalf("task = %+v, want a linked task with no source", task)
	}
	issue := fx.tracker.issues["acme/demo#1"]
	if issue.Title != "자가 개선: plan worker spawn_failed" {
		t.Fatalf("title = %q, want one line", issue.Title)
	}
	if issue.Body != "## 원인 후보\n\n1. x\n\n<!-- lado-task:lado-task-1 -->" {
		t.Fatalf("body = %q, want the text and the task marker", issue.Body)
	}
	if stored := fx.tasks(t, false); len(stored) != 1 || stored[0].Source != "" {
		t.Fatalf("stored tasks = %+v, want no source", stored)
	}
}

// The title and the body are cut where Create would refuse them, and a blank
// title still makes an issue (#170).
func TestCreateFromSelfWatchCutsWhatCreateWouldRefuse(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	task, err := fx.svc.CreateFromSelfWatch(context.Background(), domain.LadoSelfIssueInput{
		ProjectID: "demo",
		Title:     strings.Repeat("가", 300),
		Body:      strings.Repeat("y", 70000),
	})
	if err != nil {
		t.Fatalf("CreateFromSelfWatch: %v", err)
	}
	issue := fx.tracker.issues[strings.TrimPrefix(string(task.IssueRef), "github:")]
	if n := utf8.RuneCountInString(issue.Title); n != maxTitleRunes {
		t.Fatalf("title runes = %d, want %d", n, maxTitleRunes)
	}
	marker := "\n\n" + domain.LadoTaskMarker(task.ID)
	if !strings.HasSuffix(issue.Body, marker) || utf8.RuneCountInString(strings.TrimSuffix(issue.Body, marker)) != maxBodyRunes {
		t.Fatalf("body runes = %d, want %d and the marker", utf8.RuneCountInString(issue.Body), maxBodyRunes)
	}

	task, err = fx.svc.CreateFromSelfWatch(context.Background(), domain.LadoSelfIssueInput{ProjectID: "demo", Title: " \n ", Body: "x"})
	if err != nil || fx.tracker.issues[strings.TrimPrefix(string(task.IssueRef), "github:")].Title != selfDefaultTitle {
		t.Fatalf("blank title: %+v, %v", task, err)
	}
}

// When LADO cannot confirm the issue, self-watch gets the pending task with
// the error, so it does not create a second issue (#170).
func TestCreateFromSelfWatchReturnsTheUnconfirmedTask(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	fx.tracker.lostAnswer = errors.New("connection reset by peer")
	fx.tracker.listErr = errors.New("rate limited")
	task, err := fx.svc.CreateFromSelfWatch(context.Background(), domain.LadoSelfIssueInput{ProjectID: "demo", Title: "자가 개선", Body: "x"})
	if apiCode(err) != "LADO_ISSUE_CREATE_UNCONFIRMED" {
		t.Fatalf("err = %v, want LADO_ISSUE_CREATE_UNCONFIRMED", err)
	}
	pending := fx.pending(t)
	if task.ID == "" || task.IssueRef != "" || len(pending) != 1 || pending[0].ID != task.ID || pending[0].Source != "" {
		t.Fatalf("task = %+v, pending = %+v; want the pending task returned", task, pending)
	}
}

// When the issue exists but LADO could not save it on the task, self-watch
// gets the pending task, and ResolvePending links the issue later (#170).
func TestCreateFromSelfWatchReturnsThePendingTaskWhenTheLinkFails(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	fx.svc.deps.Store = &linkFailStore{Store: fx.store, fails: 1}
	task, err := fx.svc.CreateFromSelfWatch(ctx, domain.LadoSelfIssueInput{ProjectID: "demo", Title: "자가 개선", Body: "x"})
	if apiCode(err) != "LADO_TASK_LINK_FAILED" {
		t.Fatalf("err = %v, want LADO_TASK_LINK_FAILED", err)
	}
	if pending := fx.pending(t); task.ID == "" || task.IssueRef != "" || len(pending) != 1 || pending[0].ID != task.ID {
		t.Fatalf("task = %+v, pending = %+v; want the pending task returned", task, pending)
	}
	fx.svc.ResolvePending(ctx, fx.now.Add(time.Hour))
	linked, ok, err := fx.store.LadoTask(ctx, task.ID)
	if err != nil || !ok || linked.IssueRef != "github:acme/demo#1" {
		t.Fatalf("task after ResolvePending = %+v, %v, %v; want the created issue linked", linked, ok, err)
	}
	if creates, _ := fx.tracker.counts(); creates != 1 {
		t.Fatalf("issues created = %d, want 1", creates)
	}
}

// A tracker that refuses the issue leaves no task, and outside LADO mode
// nothing is created (#170).
func TestCreateFromSelfWatchFailsLikeCreate(t *testing.T) {
	fx := newGitHubTaskFixture(t)
	ctx := context.Background()
	fx.tracker.createErr = errors.New("github tracker: 502 Bad Gateway")
	task, err := fx.svc.CreateFromSelfWatch(ctx, domain.LadoSelfIssueInput{ProjectID: "demo", Title: "자가 개선", Body: "x"})
	if apiCode(err) != "LADO_ISSUE_CREATE_FAILED" || task.ID != "" || len(fx.pending(t)) != 0 {
		t.Fatalf("CreateFromSelfWatch = %+v, %v; want LADO_ISSUE_CREATE_FAILED and nothing kept", task, err)
	}

	fx.tracker.createErr = nil
	if _, err := fx.store.SetLadoMode(ctx, "demo", false, fx.now); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.CreateFromSelfWatch(ctx, domain.LadoSelfIssueInput{ProjectID: "demo", Title: "자가 개선", Body: "x"}); apiCode(err) != "LADO_MODE_OFF" {
		t.Fatalf("err = %v, want LADO_MODE_OFF", err)
	}
}
