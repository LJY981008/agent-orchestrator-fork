package ladotask

// What changed on a task's issue since the snapshot its plan must still
// match, for the task view's "ignore and approve" (issue #134).

import (
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// IssueChanges is what changed on an issue between two snapshots: the one
// the plan must still match and the issue as read now. Comments compare by
// id, and only the comments a snapshot pins count: a trusted author's, not
// LADO's own.
type IssueChanges struct {
	TitleChanged bool
	BodyChanged  bool
	// PlannedTitle and PlannedBody are the title and body as the plan saw
	// them, set only when they changed.
	PlannedTitle string
	PlannedBody  string
	// CommentsAdded and CommentsEdited are in the order the snapshot pins
	// comments now; CommentsRemoved in the order the plan's snapshot did.
	CommentsAdded   []IssueCommentChange
	CommentsEdited  []IssueCommentChange
	CommentsRemoved []IssueCommentChange
}

// IssueCommentChange is one comment that was added, edited or removed. An
// added or edited comment is as it reads now; a removed one as the plan saw
// it.
type IssueCommentChange struct {
	ID        string
	Author    string
	CreatedAt time.Time
	Body      string
	// URL is the comment's link when the tracker still lists it.
	URL string
	// PlannedBody is an edited comment's body as the plan saw it.
	PlannedBody string
}

// issueChanges compares the pinned snapshot expected with the issue as read
// now. It returns nil when the pinned snapshot cannot be read, so the view
// still says the issue changed without saying what.
func (s *Service) issueChanges(task domain.LadoTask, expected string, now domain.LadoIssueSnapshot, comments []domain.LadoIssueComment) *IssueChanges {
	planned, err := s.pinnedIssue(expected)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the issue snapshot a plan must match", "task", task.ID, "snapshot", expected, "err", err)
		return nil
	}
	urls := make(map[string]string, len(comments))
	for _, comment := range comments {
		urls[comment.ID] = comment.URL
	}
	changes := diffIssueSnapshots(planned, now, urls)
	return &changes
}

// diffIssueSnapshots lists what changed from planned to now. urls are the
// comments' links by id.
func diffIssueSnapshots(planned, now domain.LadoIssueSnapshot, urls map[string]string) IssueChanges {
	changes := IssueChanges{
		TitleChanged:    planned.Title != now.Title,
		BodyChanged:     planned.Body != now.Body,
		CommentsAdded:   []IssueCommentChange{},
		CommentsEdited:  []IssueCommentChange{},
		CommentsRemoved: []IssueCommentChange{},
	}
	if changes.TitleChanged {
		changes.PlannedTitle = planned.Title
	}
	if changes.BodyChanged {
		changes.PlannedBody = planned.Body
	}
	before := make(map[string]domain.LadoSnapshotComment, len(planned.Comments))
	for _, comment := range planned.Comments {
		before[comment.ID] = comment
	}
	seen := make(map[string]bool, len(now.Comments))
	for _, comment := range now.Comments {
		seen[comment.ID] = true
		old, ok := before[comment.ID]
		switch {
		case !ok:
			changes.CommentsAdded = append(changes.CommentsAdded, commentChange(comment, urls))
		case old.Body != comment.Body || old.Author != comment.Author:
			change := commentChange(comment, urls)
			change.PlannedBody = old.Body
			changes.CommentsEdited = append(changes.CommentsEdited, change)
		}
	}
	for _, comment := range planned.Comments {
		if !seen[comment.ID] {
			changes.CommentsRemoved = append(changes.CommentsRemoved, commentChange(comment, urls))
		}
	}
	return changes
}

func commentChange(comment domain.LadoSnapshotComment, urls map[string]string) IssueCommentChange {
	// A snapshot writes RFC 3339 in UTC; an unreadable time stays zero.
	at, _ := time.Parse(time.RFC3339, comment.CreatedAt)
	return IssueCommentChange{
		ID:        comment.ID,
		Author:    comment.Author,
		CreatedAt: at,
		Body:      comment.Body,
		URL:       urls[comment.ID],
	}
}
