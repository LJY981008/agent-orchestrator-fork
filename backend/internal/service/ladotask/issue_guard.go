package ladotask

// LADO fork: the decision behind the hook that keeps a LADO orchestrator
// from writing to the issue of a task with a plan (issue #134). LADO pins
// the issue with every plan revision; a new comment or an edited title or
// body changes the issue's snapshot, and the dispatcher then refuses the
// revision's approval as issue_edited. The hook reads the command and asks
// here; the daemon decides with the session, the project and the task in one
// place.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// Issue write check codes and the audit action of a refused write.
const (
	// LadoIssueWriteCheckInvalid is the error code of a check the daemon
	// cannot read.
	LadoIssueWriteCheckInvalid = "LADO_ISSUE_WRITE_CHECK_INVALID"
	// LadoAuditIssueWriteBlocked is the audit action LADO records each time
	// it refuses an orchestrator's issue write.
	LadoAuditIssueWriteBlocked = "lado.issue_write_blocked"
)

// Issue write actions.
const (
	IssueWriteComment = "comment"
	IssueWriteEdit    = "edit"
)

// IssueWriteCheck is a command an orchestrator is about to run that writes
// to an issue: a comment, or a new title or body.
type IssueWriteCheck struct {
	// SessionID is the session that runs the command (AO_SESSION_ID).
	SessionID domain.SessionID
	// Provider is the issue's tracker: github or gitlab.
	Provider domain.TrackerProvider
	// Repo is the issue's repository, owner/repo or group/project. It is
	// empty when the command names none and the hook could not read one from
	// the folder's origin; then any repository's issue of that number counts.
	Repo string
	// Number is the issue number.
	Number int
	// Action is IssueWriteComment or IssueWriteEdit.
	Action string
}

// IssueWriteDecision is the answer to an IssueWriteCheck.
type IssueWriteDecision struct {
	// Blocked says the write would change the issue a task's plan pinned.
	Blocked bool
	// TaskID, Issue and Revision name that task, its issue and its latest
	// plan revision (0 while the first plan is still being written).
	TaskID   domain.LadoTaskID
	Issue    domain.IssueID
	Revision int
	// Message tells the orchestrator why and what to do instead.
	Message string
}

// Validate reports a check the daemon cannot read as
// LadoIssueWriteCheckInvalid.
func (c IssueWriteCheck) Validate() error {
	invalid := func(field, message string) error {
		return apierr.Invalid(LadoIssueWriteCheckInvalid, message, map[string]any{"field": field})
	}
	switch {
	case strings.TrimSpace(string(c.SessionID)) == "":
		return invalid("sessionId", "Name the session that runs the command (AO_SESSION_ID).")
	case c.Provider != domain.TrackerProviderGitHub && c.Provider != domain.TrackerProviderGitLab:
		return invalid("provider", "The provider must be github or gitlab.")
	case c.Number <= 0:
		return invalid("number", "The issue number must be a positive integer.")
	case c.Action != IssueWriteComment && c.Action != IssueWriteEdit:
		return invalid("action", "The action must be comment or edit.")
	case strings.ContainsAny(normalizeIssueRepo(c.Repo), " \t\r\n#@"):
		return invalid("repo", "The repository must be owner/repo or group/project.")
	}
	return nil
}

// CheckIssueWrite decides whether an orchestrator may write to an issue. It
// refuses a write to the issue of a task of the session's LADO project that
// has a plan revision or a plan request still waiting for one, unless the
// task is completed or closed unmerged: such a write changes the issue's
// pinned snapshot and keeps the plan from being approved. A session that is
// not an orchestrator of a project in LADO mode may write anywhere. Each
// refusal is recorded in the audit log.
func (s *Service) CheckIssueWrite(ctx context.Context, in IssueWriteCheck) (IssueWriteDecision, error) {
	if err := in.Validate(); err != nil {
		return IssueWriteDecision{}, err
	}
	rec, ok, err := s.deps.Store.GetSession(ctx, in.SessionID)
	if err != nil {
		return IssueWriteDecision{}, errors.Errorf("read session %s: %w", in.SessionID, err)
	}
	if !ok || rec.Kind != domain.KindOrchestrator || rec.ProjectID == "" {
		return IssueWriteDecision{}, nil
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, rec.ProjectID)
	if err != nil {
		return IssueWriteDecision{}, errors.Errorf("read LADO settings of project %s: %w", rec.ProjectID, err)
	}
	if !settings.LadoMode {
		return IssueWriteDecision{}, nil
	}
	tasks, err := s.deps.Store.ListLadoTasks(ctx, rec.ProjectID, false)
	if err != nil {
		return IssueWriteDecision{}, errors.Errorf("list LADO tasks of project %s: %w", rec.ProjectID, err)
	}
	now := s.deps.Clock()
	repo := normalizeIssueRepo(in.Repo)
	for _, task := range tasks {
		if !task.CancelledAt.IsZero() || !issueMatches(task.IssueRef, in.Provider, repo, in.Number) {
			continue
		}
		if task.Plan.Latest.ID == "" && !task.Plan.RequestPending() {
			continue
		}
		if state := task.StateAt(now); state == domain.LadoTaskCompleted || state == domain.LadoTaskClosedUnmerged {
			continue
		}
		decision := IssueWriteDecision{
			Blocked:  true,
			TaskID:   task.ID,
			Issue:    task.IssueRef,
			Revision: task.Plan.Latest.Number,
			Message:  issueWriteBlockedMessage(task, in.Action),
		}
		s.recordIssueWriteBlocked(ctx, in, decision)
		return decision, nil
	}
	return IssueWriteDecision{}, nil
}

// recordIssueWriteBlocked records a refused write. The refusal stands when
// the audit log cannot take it.
func (s *Service) recordIssueWriteBlocked(ctx context.Context, in IssueWriteCheck, d IssueWriteDecision) {
	payload, err := json.Marshal(map[string]any{
		"sessionId": string(in.SessionID),
		"issue":     string(d.Issue),
		"action":    in.Action,
		"revision":  d.Revision,
	})
	if err != nil {
		s.deps.Log.Warn("LADO could not encode a refused issue write", "task", d.TaskID, "err", err)
		return
	}
	if _, err := s.deps.Store.AppendLadoAuditEvent(context.WithoutCancel(ctx), domain.LadoAuditEvent{
		At:          s.deps.Clock().UTC(),
		Actor:       "lado",
		Action:      LadoAuditIssueWriteBlocked,
		SubjectKind: "task",
		SubjectID:   string(d.TaskID),
		Payload:     payload,
	}); err != nil {
		s.deps.Log.Warn("LADO could not record a refused issue write", "task", d.TaskID, "session", in.SessionID, "err", err)
	}
}

// issueMatches reports whether ref is the issue number of provider, in repo
// when repo is not empty. Repositories compare without case, as GitHub and
// GitLab paths do.
func issueMatches(ref domain.IssueID, provider domain.TrackerProvider, repo string, number int) bool {
	if ref == "" {
		return false
	}
	id, err := domain.ParseLadoIssueRef(ref)
	if err != nil || id.Provider != provider || domain.LadoIssueNumber(id) != number {
		return false
	}
	return repo == "" || strings.EqualFold(domain.LadoIssueRepo(id).Native, repo)
}

// normalizeIssueRepo trims what a command or a remote may wrap a
// repository path in.
func normalizeIssueRepo(repo string) string {
	repo = strings.Trim(strings.TrimSpace(repo), "/")
	return strings.TrimSuffix(repo, ".git")
}

// issueWriteBlockedMessage tells the orchestrator why LADO refused the write
// and what to do instead.
func issueWriteBlockedMessage(task domain.LadoTask, action string) string {
	what := "comment on"
	if action == IssueWriteEdit {
		what = "edit the title or body of"
	}
	plan := fmt.Sprintf("has plan revision %d", task.Plan.Latest.Number)
	if task.Plan.Latest.ID == "" {
		plan = "is waiting for its first plan"
	}
	return fmt.Sprintf("LADO refused to %s issue %s: LADO task %s %s. LADO pins the issue together with each plan, "+
		"so a new comment or an edited title or body changes the pinned issue (issue_edited): the plan revision can no "+
		"longer be approved and has to be written again. To change the plan, ask for a new revision with "+
		"POST /api/v1/lado/tasks/%s/plan-requests and a note. Record decisions in the project memo or a LADO knowledge "+
		"note instead of the issue.",
		what, task.IssueRef, task.ID, plan, task.ID)
}
