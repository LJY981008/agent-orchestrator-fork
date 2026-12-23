package ladotask

// The open tasks a plan critic checks the draft against (#128): parallel
// tasks that create a table, index, column or trigger of the same name break
// the migration that merges second, which no machine check catches before
// the merge. LADO lists the project's approved, unfinished tasks with their
// open pull requests, their approved plans when they have none, and their
// migration number reservations.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// criticOpenTasksLimit caps the open tasks a critic's first message lists:
// the project's newest ones.
const criticOpenTasksLimit = 10

// criticOpenPlansDir is the request folder's subfolder that keeps the
// approved plans of open tasks without a pull request, one <task>.md each.
const criticOpenPlansDir = "open-plans"

// criticMessage is a critic's first message: criticPrompt with the skill
// names the draft marks that the project has no skill of or more than one of
// its repositories has (plan_skills.go) and the open tasks of the project.
func (s *Service) criticMessage(ctx context.Context, task domain.LadoTask, req domain.LadoPlanRequest, draft []byte) string {
	skills := skillNamesSection(s.draftSkillNames(ctx, task, draft))
	return criticPromptWith(req, draft, skills+s.openTasksSection(ctx, task, req))
}

// criticOpenTask is one open task as the critic's message lists it.
type criticOpenTask struct {
	task         domain.LadoTask
	state        domain.LadoTaskState
	prs          []string
	planFile     string
	reservations []domain.LadoMigrationReservation
}

// openTasksSection lists the project's approved tasks that are not finished,
// but the critic's own, and asks the critic to check them for name clashes.
// It is empty when LADO cannot read the project's tasks: the review goes on
// without it.
func (s *Service) openTasksSection(ctx context.Context, task domain.LadoTask, req domain.LadoPlanRequest) string {
	tasks, err := s.deps.Store.ListLadoTasks(ctx, task.ProjectID, false)
	if err != nil {
		s.deps.Log.Warn("LADO could not list the project's open tasks for a critic", "request", req.ID, "err", err)
		return ""
	}
	reservations := map[domain.LadoTaskID][]domain.LadoMigrationReservation{}
	if held, err := s.deps.Store.ListLadoMigrationReservations(ctx, task.ProjectID, ""); err != nil {
		s.deps.Log.Warn("LADO could not list the project's migration reservations for a critic", "request", req.ID, "err", err)
	} else {
		for _, r := range held {
			reservations[r.TaskID] = append(reservations[r.TaskID], r)
		}
	}
	now := s.deps.Clock()
	var open []criticOpenTask
	more := 0
	// The list is oldest first; the newest tasks are the likeliest to merge
	// near this plan's.
	for i := len(tasks) - 1; i >= 0; i-- {
		t := tasks[i]
		if t.ID == task.ID || t.Plan.Approval.ID == "" {
			continue
		}
		state := t.StateAt(now)
		if criticFinishedState(state) {
			continue
		}
		if len(open) == criticOpenTasksLimit {
			more++
			continue
		}
		entry := criticOpenTask{task: t, state: state, prs: openPRURLs(t), reservations: reservations[t.ID]}
		if len(entry.prs) == 0 {
			entry.planFile = s.writeOpenPlan(ctx, req, t)
		}
		open = append(open, entry)
	}
	return renderOpenTasks(open, more)
}

// criticFinishedState reports whether a task in state is done with its
// work: merged, cancelled, closed or out of attempts.
func criticFinishedState(state domain.LadoTaskState) bool {
	switch state {
	case domain.LadoTaskCompleted, domain.LadoTaskCancelled, domain.LadoTaskClosedUnmerged, domain.LadoTaskFailed:
		return true
	default:
		return false
	}
}

// openPRURLs returns the URLs of the task's newest execution's pull requests
// that are still open.
func openPRURLs(t domain.LadoTask) []string {
	if t.Execution.SessionID == "" {
		return nil
	}
	var urls []string
	for _, tracked := range t.Execution.TrackedPRs() {
		if pr := tracked.PR; pr.URL != "" && !pr.Merged && !pr.Closed {
			urls = append(urls, pr.URL)
		}
	}
	return urls
}

// writeOpenPlan writes the task's approved plan into the request folder,
// open-plans/<task>.md, and returns its path; empty when LADO cannot read or
// write it, which the critic's message then leaves out.
func (s *Service) writeOpenPlan(ctx context.Context, req domain.LadoPlanRequest, t domain.LadoTask) string {
	rev, ok, err := s.deps.Store.LadoPlanRevision(ctx, t.Plan.Approval.RevisionID)
	if err != nil || !ok {
		s.deps.Log.Debug("LADO could not read an open task's approved plan for a critic", "request", req.ID, "task", t.ID, "err", err)
		return ""
	}
	content, err := s.deps.Blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		s.deps.Log.Debug("LADO could not read an open task's approved plan for a critic", "request", req.ID, "task", t.ID, "err", err)
		return ""
	}
	path, err := s.writeRequestFile(req.ID, filepath.Join(criticOpenPlansDir, string(t.ID)+".md"), content)
	if err != nil {
		s.deps.Log.Debug("LADO could not write an open task's approved plan for a critic", "request", req.ID, "task", t.ID, "err", err)
		return ""
	}
	return filepath.ToSlash(path)
}

// renderOpenTasks is the critic's section on the project's open tasks.
func renderOpenTasks(open []criticOpenTask, more int) string {
	var b strings.Builder
	b.WriteString("## Open tasks of this project\n\n")
	if len(open) == 0 {
		b.WriteString("No other task of this project is approved and unfinished.\n\n")
		return b.String()
	}
	b.WriteString("These tasks of the project are approved and not finished: their changes may merge before or after this plan's. " +
		"Check whether this plan creates or renames a table, index, column or trigger with a name one of them also creates or renames. " +
		"Read an open pull request's changes with the provider's CLI, such as `gh pr diff <url>`, and a task without one from its approved plan file. " +
		"Report each such name clash as a P1 finding, with the failure scenario that the migration merged second fails on the name the first one took.\n\n")
	b.WriteString("Do not report that another task adds a migration to the same sequential track (files numbered 0001, 0002, …): " +
		"LADO reserves each task's number when it dispatches the task. The reservations below are for reference only.\n\n")
	for _, entry := range open {
		t := entry.task
		fmt.Fprintf(&b, "- %s: %s (task %s, %s)\n", t.IssueRef, oneLineText(t.Issue.Title), t.ID, entry.state)
		for _, url := range entry.prs {
			fmt.Fprintf(&b, "  - Open pull request: %s\n", url)
		}
		if entry.planFile != "" {
			fmt.Fprintf(&b, "  - Approved plan: %s\n", entry.planFile)
		}
		for _, r := range entry.reservations {
			fmt.Fprintf(&b, "  - Reserved migration number: %s on %s\n", r.Prefix(), reservationTrack(r))
		}
	}
	if more > 0 {
		fmt.Fprintf(&b, "\n%d older open tasks are not listed.\n", more)
	}
	b.WriteString("\n")
	return b.String()
}

// reservationTrack names a reservation's track with its repository's
// folder in a workspace.
func reservationTrack(r domain.LadoMigrationReservation) string {
	if r.Repo == "" {
		return "`" + r.Track + "`"
	}
	return "`" + r.Repo + "/" + r.Track + "`"
}
