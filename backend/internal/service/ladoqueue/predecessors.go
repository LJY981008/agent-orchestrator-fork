package ladoqueue

// The waits of an approval (issue #141): an approval from an approval bundle
// starts its worker only once the tasks it waits for merged. A task that
// cannot merge any more without a new approval of its own, or tasks that
// wait for each other, send the entry back to review with a notice to the
// orchestrator; otherwise the entry waits without spending its attempt.

import (
	"context"
	"log/slog"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Language reads the developer's response language for the notices the
// dispatcher sends. The daemon's response language reader implements it.
type Language interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// predecessors checks the tasks the entry's approval waits for, after the
// approval's own check. It reports whether it settled the entry: false lets
// the dispatch go on, which it does once every task waited for completed.
// One that was cancelled, closed unmerged or failed sends the entry to
// review (predecessor_failed), and so do waits that lead back to the task
// through the valid approvals of the tasks waited for (wait_cycle), each
// with one notice; otherwise the entry waits for the first task not merged
// (predecessors) until the next pass.
func (s *Service) predecessors(ctx context.Context, entry domain.LadoQueueEntry, task domain.LadoTask, now time.Time) (bool, error) {
	waits, err := s.deps.Store.LadoPlanApprovalWaits(ctx, entry.PlanApprovalID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read what a queued task waits for", "entry", entry.ID, "task", task.ID, "err", err)
		return true, s.recheck(ctx, entry, domain.LadoWaitingRetry, now)
	}
	if len(waits) == 0 {
		return false, nil
	}
	var pending domain.LadoTask
	for _, id := range waits {
		other, ok, err := s.deps.Store.LadoTask(ctx, id)
		if err != nil {
			s.deps.Log.Warn("LADO could not read a task a queued task waits for", "entry", entry.ID, "task", task.ID, "waits", id, "err", err)
			return true, s.recheck(ctx, entry, domain.LadoWaitingRetry, now)
		}
		state := domain.LadoTaskCancelled
		if ok {
			state = other.State()
		}
		switch state {
		case domain.LadoTaskCompleted:
			continue
		case domain.LadoTaskCancelled, domain.LadoTaskClosedUnmerged, domain.LadoTaskFailed:
			ref := other.IssueRef
			if ref == "" {
				ref = domain.IssueID(id)
			}
			s.deps.Log.Info("LADO sent a queued task back to review: a task it waits for will not merge", "entry", entry.ID, "task", task.ID,
				"waits", id, "state", state)
			return true, s.reviewWithNotice(ctx, entry, task, domain.LadoReviewPredecessorFailed,
				domain.LadoNoticePredecessorFailedIn(s.language(ctx), issueNumber(task.IssueRef), ref), now)
		}
		if pending.ID == "" {
			pending = other
		}
	}
	if pending.ID == "" {
		return false, nil
	}
	cycle, err := domain.LadoBundleWaitReaches(waits, map[domain.LadoTaskID]bool{task.ID: true}, s.validWaits(ctx))
	if err != nil {
		s.deps.Log.Warn("LADO could not read the waits of other approvals", "entry", entry.ID, "task", task.ID, "err", err)
		return true, s.recheck(ctx, entry, domain.LadoWaitingRetry, now)
	}
	if cycle != nil {
		s.deps.Log.Warn("LADO sent a queued task back to review: the tasks it waits for wait for it", "entry", entry.ID, "task", task.ID, "cycle", cycle)
		return true, s.reviewWithNotice(ctx, entry, task, domain.LadoReviewWaitCycle,
			domain.LadoNoticeWaitCycleIn(s.language(ctx), issueNumber(task.IssueRef)), now)
	}
	if ctx.Err() != nil {
		return true, s.handBack(ctx, entry)
	}
	return true, s.holdFor(ctx, entry, domain.LadoWaitingPredecessors, string(pending.IssueRef), now.Add(s.deps.Interval))
}

// validWaits reads the tasks a task's valid approval waits for.
func (s *Service) validWaits(ctx context.Context) func(domain.LadoTaskID) ([]domain.LadoTaskID, error) {
	return func(id domain.LadoTaskID) ([]domain.LadoTaskID, error) {
		return s.deps.Store.LadoValidApprovalWaits(ctx, id)
	}
}

// waitsFor reports whether other's valid approval waits, directly or through
// the tasks it waits for, for task: such a queued entry does not hold task's
// paths back, or the two would wait for each other.
func (s *Service) waitsFor(ctx context.Context, other, task domain.LadoTaskID) (bool, error) {
	waits, err := s.deps.Store.LadoValidApprovalWaits(ctx, other)
	if err != nil || len(waits) == 0 {
		return false, err
	}
	path, err := domain.LadoBundleWaitReaches(waits, map[domain.LadoTaskID]bool{task: true}, s.validWaits(ctx))
	return path != nil, err
}

// reviewWithNotice sends the entry to review for reason and, once that
// holds, queues text for the project's orchestrator under
// "<reason>:<entry id>", so it is told once.
func (s *Service) reviewWithNotice(ctx context.Context, entry domain.LadoQueueEntry, task domain.LadoTask, reason, text string, now time.Time) error {
	ok, err := s.deps.Store.MarkLadoQueueEntryReviewRequired(context.WithoutCancel(ctx), entry.ID, entry.LeaseToken, reason)
	if settled := s.settled(entry, "review required: "+reason, ok, err, slog.LevelInfo); settled != nil || !ok {
		return settled
	}
	if _, err := s.deps.Store.AddLadoOrchestratorNotice(context.WithoutCancel(ctx), domain.LadoOrchestratorNotice{
		ProjectID: task.ProjectID, Key: reason + ":" + string(entry.ID), Text: text, OccurredAt: now, CreatedAt: now,
	}); err != nil {
		s.deps.Log.Warn("LADO could not queue a notice for the orchestrator", "entry", entry.ID, "reason", reason, "err", err)
	}
	return nil
}

// language is the response language notices are written in now; Korean
// without a reader.
func (s *Service) language(ctx context.Context) domain.LadoResponseLanguage {
	if s.deps.Language == nil {
		return domain.LadoResponseLanguageKorean
	}
	return s.deps.Language.ResponseLanguage(ctx)
}

// issueNumber is the number of a canonical issue id, 0 when it has none.
func issueNumber(ref domain.IssueID) int {
	id, err := domain.ParseLadoIssueRef(ref)
	if err != nil {
		return 0
	}
	return domain.LadoIssueNumber(id)
}
