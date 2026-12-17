package ladotask

// LADO fork: tasks LADO's self-watch creates about LADO itself (issue #170).
// Self-watch (service/ladoselfwatch) writes the issue's title and body from an
// analysis session's report, redacted, and creates the task through the same
// path as the New Task composer and the production log watch, so the marker,
// the lost-answer search and the pending-task cleanup work alike.

import (
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// selfDefaultTitle is the title of a self-watch issue whose title is blank.
const selfDefaultTitle = "자가 개선 사건"

// CreateFromSelfWatch creates the issue and the task of a self-watch
// incident: a task with no Source, like one the developer created, so it
// goes through the plan stage as any other. It cuts and fails like
// CreateFromLog: the title is cut to 256 characters and the body to 65,000,
// and when the issue may exist while the task stays pending
// (LADO_ISSUE_CREATE_UNCONFIRMED, LADO_TASK_LINK_FAILED) it also returns the
// pending task, without an issue ref, so self-watch keeps it and does not
// create a second issue.
func (s *Service) CreateFromSelfWatch(ctx context.Context, in domain.LadoSelfIssueInput) (domain.LadoTask, error) {
	title := logCut(strings.Join(strings.Fields(in.Title), " "), maxTitleRunes)
	if title == "" {
		title = selfDefaultTitle
	}
	return s.create(ctx, newTask{
		ProjectID:  in.ProjectID,
		Repository: in.Repository,
		Title:      title,
		Body:       logCut(strings.TrimSpace(in.Body), maxBodyRunes),
	})
}
