package ladotask

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestDiffIssueSnapshotsListsEachChange(t *testing.T) {
	at := "2026-12-09T01:02:03Z"
	planned := domain.LadoIssueSnapshot{
		Title: "Add login", Body: "Old body",
		Comments: []domain.LadoSnapshotComment{
			{ID: "1", Author: "ljy", CreatedAt: at, Body: "## Plan"},
			{ID: "2", Author: "ljy", CreatedAt: at, Body: "Keep this"},
			{ID: "3", Author: "teammate", CreatedAt: at, Body: "Gone soon"},
		},
	}
	now := domain.LadoIssueSnapshot{
		Title: "Add login", Body: "New body",
		Comments: []domain.LadoSnapshotComment{
			{ID: "1", Author: "ljy", CreatedAt: at, Body: "## Plan v2"},
			{ID: "2", Author: "ljy", CreatedAt: at, Body: "Keep this"},
			{ID: "4", Author: "orchestrator", CreatedAt: at, Body: "Decision recorded"},
		},
	}
	urls := map[string]string{"1": "https://example.com/c/1", "4": "https://example.com/c/4"}
	when, _ := time.Parse(time.RFC3339, at)

	got := diffIssueSnapshots(planned, now, urls)
	want := IssueChanges{
		BodyChanged: true,
		PlannedBody: "Old body",
		CommentsAdded: []IssueCommentChange{
			{ID: "4", Author: "orchestrator", CreatedAt: when, Body: "Decision recorded", URL: "https://example.com/c/4"},
		},
		CommentsEdited: []IssueCommentChange{
			{ID: "1", Author: "ljy", CreatedAt: when, Body: "## Plan v2", URL: "https://example.com/c/1", PlannedBody: "## Plan"},
		},
		CommentsRemoved: []IssueCommentChange{
			{ID: "3", Author: "teammate", CreatedAt: when, Body: "Gone soon"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diff =\n%+v\nwant\n%+v", got, want)
	}

	same := diffIssueSnapshots(planned, planned, nil)
	if same.TitleChanged || same.BodyChanged || len(same.CommentsAdded)+len(same.CommentsEdited)+len(same.CommentsRemoved) != 0 || same.CommentsAdded == nil {
		t.Fatalf("diff of a snapshot with itself = %+v, want nothing and empty lists", same)
	}
}

// The task view compares the issue with the snapshot the plan must match:
// the revision's, then the one an approval accepted.
func TestViewShowsWhatChangedSinceTheExpectedSnapshot(t *testing.T) {
	pf := newPlanFixture(t)
	ctx := context.Background()
	pf.comment("30", "ljy", true, "## Plan")
	rev := pf.planned(t)

	view, err := pf.svc.View(ctx, pf.task.ID)
	if err != nil || view.IssueChanged || view.IssueChanges != nil || view.CurrentIssueSHA256 != rev.IssueSnapshotSHA256 {
		t.Fatalf("view of an unchanged issue = %+v, %v", view, err)
	}

	pf.tracker.edit(pf.native, func(issue *domain.Issue) { issue.Title = "Add login and logout" })
	pf.editComment("30", "## Plan, revised")
	pf.comment("31", "drive-by", false, "spam")
	view, err = pf.svc.View(ctx, pf.task.ID)
	if err != nil || !view.IssueChanged || view.IssueChanges == nil {
		t.Fatalf("view of a changed issue = %+v, %v", view, err)
	}
	changes := *view.IssueChanges
	if !changes.TitleChanged || changes.PlannedTitle != "Add login" || changes.BodyChanged || changes.PlannedBody != "" ||
		len(changes.CommentsEdited) != 1 || changes.CommentsEdited[0].PlannedBody != "## Plan" || changes.CommentsEdited[0].Body != "## Plan, revised" ||
		changes.CommentsEdited[0].URL != "https://example.com/comment/30" || len(changes.CommentsAdded) != 0 || len(changes.CommentsRemoved) != 0 {
		t.Fatalf("changes = %+v, want the title and the edited comment only", changes)
	}

	// Once an approval accepts this issue, only what changes after it shows.
	if _, err := pf.svc.ApprovePlanAcceptingIssue(ctx, rev.ID, rev.SHA256, policyA, view.CurrentIssueSHA256, pf.proof(rev.ID)); err != nil {
		t.Fatalf("ApprovePlanAcceptingIssue: %v", err)
	}
	pf.comment("32", "teammate", true, "One more thing")
	view, err = pf.svc.View(ctx, pf.task.ID)
	if err != nil || !view.IssueChanged || view.IssueChanges == nil {
		t.Fatalf("view after another comment = %+v, %v", view, err)
	}
	changes = *view.IssueChanges
	if changes.TitleChanged || len(changes.CommentsEdited) != 0 || len(changes.CommentsAdded) != 1 || changes.CommentsAdded[0].ID != "32" {
		t.Fatalf("changes since the accepted snapshot = %+v, want only the new comment", changes)
	}

	// A snapshot LADO cannot read back says nothing about what changed.
	now, _ := domain.NewLadoIssueSnapshot(pf.task.IssueRef, "x", "y", nil)
	if got := pf.svc.issueChanges(pf.latest(t), strings.Repeat("0", 64), now, nil); got != nil {
		t.Fatalf("changes against a missing snapshot = %+v, want nil", got)
	}
}

// editComment changes a comment's body on the tracker.
func (pf *planFixture) editComment(id, body string) {
	pf.tracker.mu.Lock()
	defer pf.tracker.mu.Unlock()
	for i, comment := range pf.tracker.comments[pf.native] {
		if comment.ID == id {
			pf.tracker.comments[pf.native][i].Body = body
		}
	}
}
