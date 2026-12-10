package ladotask

// LADO fork: the sync issue and task the periodic upstream check creates
// (issue #136, service/ladoupstream). The text is domain's
// (LadoUpstreamSyncIssueTitleIn/BodyIn), and the task goes through the same
// path as the New Task composer, with an empty source, so the marker, the
// lost-answer search and the pending-task cleanup work alike.

import (
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// UpstreamCreateInput is what a sync issue reports, in the developer's
// response language.
type UpstreamCreateInput struct {
	ProjectID domain.ProjectID
	Language  domain.LadoResponseLanguage
	Issue     domain.LadoUpstreamSyncIssue
}

// CreateFromUpstreamSync creates a sync issue and its task, with an empty
// source. The title is cut to 256 characters and the body to 65,000, where
// Create would refuse them. It fails like CreateFromLog: when the issue may
// exist while the task stays pending (LADO_ISSUE_CREATE_UNCONFIRMED,
// LADO_TASK_LINK_FAILED), it also returns the pending task, so the caller can
// keep its id and does not create a second issue.
func (s *Service) CreateFromUpstreamSync(ctx context.Context, in UpstreamCreateInput) (domain.LadoTask, error) {
	title := logCut(strings.Join(strings.Fields(domain.LadoUpstreamSyncIssueTitleIn(in.Language, in.Issue)), " "), maxTitleRunes)
	return s.create(ctx, newTask{
		ProjectID: in.ProjectID,
		Title:     title,
		Body:      logCut(strings.TrimSpace(domain.LadoUpstreamSyncIssueBodyIn(in.Language, in.Issue)), maxBodyRunes),
	})
}

// UpstreamSyncTask returns the sync task id names, and whether it is still
// there. Unlike Get it also returns a pending task, one whose issue LADO has
// not confirmed yet: that issue may exist, so the task counts as open. A task
// with an issue is read like Get, with its issue observed again, so an issue
// closed by hand closes the task.
func (s *Service) UpstreamSyncTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error) {
	task, ok, err := s.deps.Store.LadoTask(ctx, id)
	if err != nil {
		return domain.LadoTask{}, false, apierr.Internal("LADO_TASK_LOAD_FAILED", "Failed to load the task")
	}
	if !ok {
		return domain.LadoTask{}, false, nil
	}
	if task.IssueRef == "" {
		return task, true, nil
	}
	task, err = s.Get(ctx, id)
	if err != nil {
		return domain.LadoTask{}, false, err
	}
	return task, true, nil
}
