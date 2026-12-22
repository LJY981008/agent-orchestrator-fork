package ladoqueue

// Part reviews (#106, docs/LJY-PRD/TDD.md §5.4). In a parts run whose plan
// requires review, a part whose worker reports done stays done, its worker
// still running, while a read-only part reviewer session reads the part's
// change. Only the head the reviewer approved merges: LADO stops the part's
// worker, reads the branch again and merges when it is still that head, and
// reviews what was added since otherwise. When the reviewer asks for changes,
// the findings go to the part's live worker and the part runs again; its next
// done report opens the next round over what it committed since. A part
// whose worker ended, or whose rounds ran out, merges with its findings
// handed to the integration worker (handed_off); one whose reviewer failed
// every attempt merges as failed. A reviewer is not an execution: it takes no
// worker slot, and LADO stops it once its verdict is read, when its attempt
// fails and when the run ends.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

const (
	// partReviewIdleGrace is how long a reviewer's turn must have been over
	// before LADO counts it as idle.
	partReviewIdleGrace = 2 * time.Minute
	// partReviewIDPrefix starts every part review id.
	partReviewIDPrefix = "lado-part-review-"
)

// PartReviewStore keeps the part reviews of parts runs (part_review.go).
type PartReviewStore interface {
	CreateLadoPartReview(ctx context.Context, r domain.LadoPartReview, ev *domain.LadoAuditEvent) error
	LinkLadoPartReviewSession(ctx context.Context, id domain.LadoPartReviewID, session domain.SessionID, at time.Time) (bool, error)
	SetLadoPartReviewState(ctx context.Context, id domain.LadoPartReviewID, from []domain.LadoPartReviewState, to domain.LadoPartReviewState, findings, errText string, at time.Time) (bool, error)
	MarkLadoPartReviewFixRequested(ctx context.Context, id domain.LadoPartReviewID, at time.Time) (bool, error)
	LadoPartReview(ctx context.Context, id domain.LadoPartReviewID) (domain.LadoPartReview, bool, error)
	LadoPartReviews(ctx context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoPartReview, error)
	// LatestSessionReportAt is LatestSessionReport with the report's time:
	// a part worker asked to fix findings counts only a done report after
	// the request.
	LatestSessionReportAt(ctx context.Context, sessionID domain.SessionID) (domain.ReportState, string, time.Time, bool, error)
}

// openReviewStates are the states of a reviewer attempt still under way.
var openReviewStates = []domain.LadoPartReviewState{domain.LadoPartReviewStarting, domain.LadoPartReviewRunning}

// partReviewerSupported reports whether LADO keeps a part reviewer of the
// agent read-only, as it keeps plan workers: Claude Code through AO's hook
// decision, Codex through its read-only sandbox.
func partReviewerSupported(harness domain.AgentHarness) bool {
	return harness == domain.HarnessClaudeCode || harness == domain.HarnessCodex
}

// partReviews are the review rows of part's current worker attempt, in
// round and attempt order. Rows of an earlier attempt of the part reviewed
// another branch.
func (r *partRun) partReviews(part domain.LadoTaskPart) []domain.LadoPartReview {
	var rows []domain.LadoPartReview
	for _, row := range r.reviews {
		if row.PartID == part.PartID && row.PartSessionID == part.SessionID && part.SessionID != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

// lastReview is the newest review row of part's current worker attempt.
func (r *partRun) lastReview(part domain.LadoTaskPart) (domain.LadoPartReview, bool) {
	rows := r.partReviews(part)
	if len(rows) == 0 {
		return domain.LadoPartReview{}, false
	}
	return rows[len(rows)-1], true
}

// nextRound is the round number of part's next review: one past every round
// of the part, earlier worker attempts included, so that rows stay unique.
func (r *partRun) nextRound(partID string) int {
	n := 0
	for _, row := range r.reviews {
		if row.PartID == partID && row.Round > n {
			n = row.Round
		}
	}
	return n + 1
}

// roundsOf counts the rounds of part's current worker attempt.
func (r *partRun) roundsOf(part domain.LadoTaskPart) int {
	var rounds []int
	for _, row := range r.partReviews(part) {
		if !slices.Contains(rounds, row.Round) {
			rounds = append(rounds, row.Round)
		}
	}
	return len(rounds)
}

// setReview keeps row as the pass knows it.
func (r *partRun) setReview(row domain.LadoPartReview) {
	for k := range r.reviews {
		if r.reviews[k].ID == row.ID {
			r.reviews[k] = row
			return
		}
	}
	r.reviews = append(r.reviews, row)
}

// reviewRequired reports whether the run's approved plan requires review,
// which in a parts run means part reviews.
func (s *Service) reviewRequired(ctx context.Context, r *partRun) (bool, error) {
	in, err := s.input(ctx, r)
	if err != nil {
		return false, err
	}
	plan, _ := domain.ParseLadoPlan([]byte(in.PlanText), domain.LadoPlanExpectations{Task: r.task.ID, Issue: r.task.IssueRef})
	return plan.ReviewRequired && len(plan.Parts) > 0, nil
}

// partReviewRanges reads part's branch tip in each repository of the run as ranges
// from bases, which name each repository's base by its folder; a repository
// bases does not name starts at the part's start there. gone reports a
// repository whose branch is gone.
func (s *Service) partReviewRanges(ctx context.Context, r *partRun, i int, bases []domain.LadoPartReviewRange) ([]domain.LadoPartReviewRange, bool, error) {
	part := r.parts[i]
	baseOf := func(repo, start string) string {
		for _, b := range bases {
			if b.Repo == repo {
				return b.HeadSHA
			}
		}
		return start
	}
	if !r.multi() {
		tip, err := s.deps.PartGit.BranchSHA(ctx, r.run.RepoDir, part.Branch)
		if err != nil || tip == "" {
			return nil, tip == "", err
		}
		return []domain.LadoPartReviewRange{{BaseSHA: baseOf("", part.StartSHA), HeadSHA: tip}}, false, nil
	}
	ranges := make([]domain.LadoPartReviewRange, 0, len(r.repos))
	for k, repo := range r.repos {
		tip, err := s.deps.PartGit.BranchSHA(ctx, repo.Dir, part.Branch)
		if err != nil || tip == "" {
			return nil, tip == "", err
		}
		ranges = append(ranges, domain.LadoPartReviewRange{Repo: repo.Relative, BaseSHA: baseOf(repo.Relative, r.partRepo(part.PartID, k).StartSHA), HeadSHA: tip})
	}
	return ranges, false, nil
}

// checkedRanges ends each range at the tip the part's passing completion
// check read in this pass (#122), so the reviewer reads what the check
// passed; a commit after it is a newer tip the approved round reviews next.
// Without checked heads the ranges stay as they are.
func checkedRanges(ranges []domain.LadoPartReviewRange, heads map[string]string) []domain.LadoPartReviewRange {
	if len(heads) == 0 {
		return ranges
	}
	out := make([]domain.LadoPartReviewRange, len(ranges))
	for k, rg := range ranges {
		if head := heads[strings.Trim(rg.Repo, "/")]; head != "" {
			rg.HeadSHA = head
		}
		out[k] = rg
	}
	return out
}

// headsOf turns the ranges a review read into the bases of the next round.
func headsOf(ranges []domain.LadoPartReviewRange) []domain.LadoPartReviewRange {
	out := make([]domain.LadoPartReviewRange, len(ranges))
	for k, rg := range ranges {
		out[k] = domain.LadoPartReviewRange{Repo: rg.Repo, BaseSHA: rg.HeadSHA, HeadSHA: rg.HeadSHA}
	}
	return out
}

// emptyRanges reports whether no range holds a commit.
func emptyRanges(ranges []domain.LadoPartReviewRange) bool {
	return len(changedRanges(ranges)) == 0
}

// partDone moves a part whose worker reported done to done. A run whose plan
// requires review keeps the worker running and starts the part's first
// review round; otherwise, or when the part has no commit to read, LADO stops
// the worker and merges the part as before.
func (s *Service) partDone(ctx context.Context, r *partRun, i int, note string) error {
	part := &r.parts[i]
	review, err := s.reviewRequired(ctx, r)
	if err != nil {
		return err
	}
	var ranges []domain.LadoPartReviewRange
	if review {
		var gone bool
		if ranges, gone, err = s.partReviewRanges(ctx, r, i, nil); err != nil {
			return err
		}
		review = !gone && !emptyRanges(ranges)
	}
	if !review {
		s.stopFinished(ctx, r.task.ID, part.SessionID)
		r.markStopped(part.SessionID)
	}
	next := *part
	next.State, next.Summary, next.WaitingReason, next.WaitingDetail = domain.LadoPartDone, note, "", ""
	if err := s.writePart(ctx, part, next); err != nil {
		return err
	}
	if !review {
		return s.mergeDone(ctx, r, i)
	}
	return s.startReview(ctx, r, i, r.nextRound(part.PartID), 1, ranges, s.deps.Clock().UTC())
}

// reviewDone moves a done part on from its review: it starts the first round
// a stopped pass did not, watches the reviewer, and acts on its verdict. A
// part of a run without review merges.
func (s *Service) reviewDone(ctx context.Context, r *partRun, i int) error {
	part := r.parts[i]
	last, ok := r.lastReview(part)
	if !ok {
		review, err := s.reviewRequired(ctx, r)
		if err != nil {
			return err
		}
		var ranges []domain.LadoPartReviewRange
		if review {
			var gone bool
			if ranges, gone, err = s.partReviewRanges(ctx, r, i, nil); err != nil {
				return err
			}
			review = !gone && !emptyRanges(ranges)
		}
		if !review {
			s.stopPartWorker(ctx, r, part)
			return s.mergeDone(ctx, r, i)
		}
		return s.startReview(ctx, r, i, r.nextRound(part.PartID), 1, ranges, part.UpdatedAt)
	}
	switch last.State {
	case domain.LadoPartReviewStarting:
		return s.settleStarting(ctx, r, i, last)
	case domain.LadoPartReviewRunning:
		return s.watchReviewer(ctx, r, i, last)
	case domain.LadoPartReviewApproved:
		return s.reviewApproved(ctx, r, i, last)
	case domain.LadoPartReviewChanges:
		return s.reviewChanges(ctx, r, i, last)
	case domain.LadoPartReviewCancelled:
		// A stopped pass cancelled the attempt and did not start the next.
		if last.Attempt < domain.LadoPartReviewMaxAttempts {
			return s.startReview(ctx, r, i, last.Round, last.Attempt+1, last.Ranges, last.PartDoneAt)
		}
		if ok, err := s.deps.Store.SetLadoPartReviewState(ctx, last.ID, []domain.LadoPartReviewState{domain.LadoPartReviewCancelled},
			domain.LadoPartReviewFailed, "", "", r.now); err != nil || !ok {
			return err
		}
		last.State = domain.LadoPartReviewFailed
		r.setReview(last)
	}
	// Settled without approval: the part merges as it is.
	s.stopReviewer(ctx, r, last)
	s.stopPartWorker(ctx, r, part)
	return s.mergeDone(ctx, r, i)
}

// startReview starts attempt of round of part's review over ranges: it
// records the row, then spawns the reviewer and links it. A reviewer whose
// agent LADO cannot keep read-only fails the round at once; a start the
// launch holds, memory or disk keep back waits, with the reason on the part.
func (s *Service) startReview(ctx context.Context, r *partRun, i, round, attempt int, ranges []domain.LadoPartReviewRange, partDoneAt time.Time) error {
	part := &r.parts[i]
	// The worker may have to fix what the review finds, so a close of it that
	// failed before no longer counts (finished.go).
	s.forgetFinished(part.SessionID)
	ranges = checkedRanges(ranges, r.checkedHeads[part.PartID])
	in, err := s.input(ctx, r)
	if err != nil {
		return err
	}
	content, err := snapshotContent(in.Snapshot)
	if err != nil {
		return err
	}
	harness := content.Agent.Harness
	agent := stageAgentConfig(content, domain.LadoStagePartReview)
	now := s.deps.Clock().UTC()
	row := domain.LadoPartReview{
		ID: domain.LadoPartReviewID(partReviewIDPrefix + s.deps.NewID()), QueueEntryID: r.entry.ID, TaskID: r.task.ID, PartID: part.PartID,
		Round: round, Attempt: attempt, PartSessionID: part.SessionID, Ranges: ranges,
		Harness: harness, Model: agent.Model, Effort: agent.Effort, PartDoneAt: partDoneAt,
	}
	if !partReviewerSupported(harness) {
		row.State, row.Error, row.UpdatedAt = domain.LadoPartReviewFailed, fmt.Sprintf("LADO cannot keep %s read-only as a part reviewer", harness), now
		ev := s.audit("part_review.finished", r.entry.ID, s.reviewPayload(r, row, map[string]any{"reason": row.Error}))
		if err := s.deps.Store.CreateLadoPartReview(context.WithoutCancel(ctx), row, &ev); err != nil {
			return err
		}
		r.setReview(row)
		s.stopPartWorker(ctx, r, *part)
		return s.mergeDone(ctx, r, i)
	}
	hold := s.reviewHold(ctx, r)
	if hold.reason != "" {
		if part.WaitingReason != hold.reason || part.WaitingDetail != hold.detail {
			next := *part
			next.WaitingReason, next.WaitingDetail = hold.reason, hold.detail
			return s.writePart(ctx, part, next)
		}
		return nil
	}
	request := domain.LadoPartReviewerClientRequestID(row.ID)
	row.State, row.SpawnRequest, row.SpawnExpiresAt, row.StartedAt = domain.LadoPartReviewStarting, request, s.leaseEnd(now), now
	ev := s.audit("part_review.started", r.entry.ID, s.reviewPayload(r, row, hold.auditTo(map[string]any{"waitMs": now.Sub(partDoneAt).Milliseconds()})))
	if err := s.deps.Store.CreateLadoPartReview(context.WithoutCancel(ctx), row, &ev); err != nil {
		return err
	}
	r.setReview(row)
	if part.WaitingReason != "" || part.WaitingDetail != "" {
		next := *part
		next.WaitingReason, next.WaitingDetail = "", ""
		if err := s.writePart(ctx, part, next); err != nil {
			return err
		}
	}
	previous := slices.DeleteFunc(r.partReviews(*part), func(other domain.LadoPartReview) bool { return other.Round >= round })
	cfg := ports.SpawnConfig{
		ProjectID:         r.task.ProjectID,
		IssueID:           r.task.IssueRef,
		ClientRequestID:   request,
		ClientRequestHash: domain.LadoPartReviewerHash(request),
		Kind:              domain.KindWorker,
		Harness:           harness,
		Prompt:            partReviewerPrompt(r.task, in, *part, row, previous),
		AgentConfig:       agent,
		AgentAccountID:    hold.account,
		RequestedMode:     domain.SessionModeChat,
		DisplayName:       displayName("[review " + part.PartID + "] " + r.task.Issue.Title),
	}
	session, _, _, err := s.deps.Sessions.Spawn(ctx, cfg)
	id := session.ID
	if err != nil {
		rec, found, lookupErr := s.deps.Store.GetSessionByClientRequestID(context.WithoutCancel(ctx), request)
		if lookupErr != nil || !found || !rec.ClientRequestCommitted || !startedFor(rec, r.task.ProjectID, cfg.ClientRequestHash) {
			s.deps.Log.Warn("LADO could not start a part reviewer", "task", r.task.ID, "part", part.PartID, "review", row.ID,
				"problem", problem(err, "the reviewer session could not start"))
			return s.reviewAttemptFailed(ctx, r, i, row, "the reviewer could not start")
		}
		id = rec.ID
	}
	return s.linkReviewer(ctx, r, row, id, now)
}

// linkReviewer records session as the reviewer of a starting row. A row that
// left starting meanwhile, as when its run ended, keeps no reviewer.
func (s *Service) linkReviewer(ctx context.Context, r *partRun, row domain.LadoPartReview, session domain.SessionID, at time.Time) error {
	ok, err := s.deps.Store.LinkLadoPartReviewSession(context.WithoutCancel(ctx), row.ID, session, at)
	if err != nil {
		// The row stays starting; once its spawn expires, a pass links the
		// session AO started for it.
		return err
	}
	if !ok {
		if _, err := s.deps.Sessions.RequestKill(ctx, session); err != nil {
			s.deps.Log.Warn("LADO could not stop a part reviewer it no longer needs", "task", r.task.ID, "session", session,
				"problem", problem(err, "the session could not be stopped"))
		}
		return nil
	}
	row.State, row.ReviewerSessionID, row.SpawnRequest = domain.LadoPartReviewRunning, session, ""
	if row.StartedAt.IsZero() {
		row.StartedAt = at
	}
	r.setReview(row)
	s.deps.Log.Info("LADO started a part reviewer", "task", r.task.ID, "part", row.PartID, "round", row.Round, "attempt", row.Attempt, "session", session)
	return nil
}

// reviewHold is why a reviewer may not start now: memory, disk or the
// launch holds of its agent and the part review stage's model, as for a
// part's worker; it takes no worker slot. Without a reason it names the
// account the reviewer starts on (#161).
func (s *Service) reviewHold(ctx context.Context, r *partRun) launchHold {
	switch {
	case r.tight:
		return launchHold{reason: domain.LadoWaitingMemoryTight}
	case s.diskLow(r.settings, r.run.RepoDir):
		return launchHold{reason: domain.LadoWaitingDiskLow}
	}
	return s.runHold(ctx, r, domain.LadoStagePartReview, r.now)
}

// settleStarting settles a row a stopped pass left starting, once its spawn
// expired: the session AO finished starting for it is linked, and an attempt
// without one failed.
func (s *Service) settleStarting(ctx context.Context, r *partRun, i int, row domain.LadoPartReview) error {
	if r.now.Before(row.SpawnExpiresAt) {
		return nil
	}
	request := domain.LadoPartReviewerClientRequestID(row.ID)
	rec, found, err := s.deps.Store.GetSessionByClientRequestID(ctx, request)
	if err != nil {
		return err
	}
	if found && rec.ClientRequestCommitted && !rec.IsTerminated && startedFor(rec, r.task.ProjectID, domain.LadoPartReviewerHash(request)) {
		s.deps.Log.Info("LADO links a part reviewer a stopped pass had started", "task", r.task.ID, "part", row.PartID, "session", rec.ID)
		at := rec.CreatedAt.UTC()
		if at.IsZero() {
			at = r.now
		}
		return s.linkReviewer(ctx, r, row, rec.ID, at)
	}
	return s.reviewAttemptFailed(ctx, r, i, row, "the reviewer did not start")
}

// watchReviewer fails a running reviewer's attempt that ended, ran past its
// time or whose turn ended twice without a verdict, and reminds it once.
func (s *Service) watchReviewer(ctx context.Context, r *partRun, i int, row domain.LadoPartReview) error {
	rec, found, err := s.deps.Store.GetSessionByClientRequestID(ctx, domain.LadoPartReviewerClientRequestID(row.ID))
	if err != nil {
		// A read that failed says nothing about the reviewer.
		return err
	}
	switch {
	case !found || rec.IsTerminated || rec.Activity.State == domain.ActivityExited:
		return s.reviewAttemptFailed(ctx, r, i, row, "the reviewer ended without a verdict")
	case r.now.Sub(row.StartedAt) > domain.LadoPartReviewTimeout:
		return s.reviewAttemptFailed(ctx, r, i, row, fmt.Sprintf("no verdict within %s", domain.LadoPartReviewTimeout))
	case reviewerIdleSince(rec, row.StartedAt, r.now):
		reminded := s.reviewReminded(row.ID)
		switch {
		case reminded.IsZero():
			if s.deps.Sender != nil {
				if err := s.deps.Sender.Send(ctx, rec.ID, partReviewReminder(row)); err != nil {
					s.deps.Log.Debug("LADO could not remind a part reviewer", "review", row.ID, "err", err)
					return nil
				}
			}
			s.rememberReviewReminder(row.ID, r.now)
		case reviewerIdleSince(rec, reminded, r.now):
			return s.reviewAttemptFailed(ctx, r, i, row, "the reviewer's turn ended twice without a verdict")
		}
	}
	return nil
}

// reviewerIdleSince reports whether the reviewer's turn ended after at and
// has been over for partReviewIdleGrace by now.
func reviewerIdleSince(rec domain.SessionRecord, at, now time.Time) bool {
	state, last := rec.Activity.State, rec.Activity.LastActivityAt
	return (state == domain.ActivityIdle || state == domain.ActivityWaitingInput) && last.After(at) && now.Sub(last) >= partReviewIdleGrace
}

func (s *Service) reviewReminded(id domain.LadoPartReviewID) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reviewReminders[id]
}

func (s *Service) rememberReviewReminder(id domain.LadoPartReviewID, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviewReminders[id] = at
}

func (s *Service) forgetReviewReminder(id domain.LadoPartReviewID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.reviewReminders, id)
}

// reviewAttemptFailed ends a reviewer attempt that gave no verdict: the next
// attempt of the round starts, or, once the round spent its attempts, the
// review fails and the part merges as it is.
func (s *Service) reviewAttemptFailed(ctx context.Context, r *partRun, i int, row domain.LadoPartReview, reason string) error {
	s.stopReviewer(ctx, r, row)
	s.forgetReviewReminder(row.ID)
	to := domain.LadoPartReviewCancelled
	if row.Attempt >= domain.LadoPartReviewMaxAttempts {
		to = domain.LadoPartReviewFailed
	}
	ok, err := s.deps.Store.SetLadoPartReviewState(context.WithoutCancel(ctx), row.ID, openReviewStates, to, "", reason, r.now)
	if err != nil || !ok {
		// A row that left its open state meanwhile, as to a verdict, is
		// read again by the next pass.
		return err
	}
	row.State, row.Error, row.SpawnRequest = to, reason, ""
	r.setReview(row)
	s.deps.Log.Warn("LADO's part reviewer attempt failed", "task", r.task.ID, "part", row.PartID, "round", row.Round, "attempt", row.Attempt, "problem", reason)
	if to == domain.LadoPartReviewCancelled {
		return s.startReview(ctx, r, i, row.Round, row.Attempt+1, row.Ranges, row.PartDoneAt)
	}
	s.appendAudit(ctx, s.audit("part_review.finished", r.entry.ID, s.reviewPayload(r, row, map[string]any{"reason": reason})))
	s.stopPartWorker(ctx, r, r.parts[i])
	return s.mergeDone(ctx, r, i)
}

// reviewApproved merges a part its reviewer approved. LADO first stops the
// part's worker, then reads the branch again: only the head the reviewer
// read merges, and commits the worker added meanwhile open the next round.
func (s *Service) reviewApproved(ctx context.Context, r *partRun, i int, row domain.LadoPartReview) error {
	s.stopReviewer(ctx, r, row)
	s.stopPartWorker(ctx, r, r.parts[i])
	ranges, gone, err := s.partReviewRanges(ctx, r, i, headsOf(row.Ranges))
	if err != nil {
		return err
	}
	if gone || emptyRanges(ranges) {
		return s.mergeDone(ctx, r, i)
	}
	s.deps.Log.Info("LADO's part reviewer approved a head the part's worker has since moved; it reviews the new commits",
		"task", r.task.ID, "part", row.PartID, "round", row.Round)
	return s.startReview(ctx, r, i, r.nextRound(row.PartID), 1, ranges, s.deps.Clock().UTC())
}

// reviewChanges acts on a reviewer that asked for changes: while the part's
// worker runs and rounds remain, the findings go to it and the part runs
// again; otherwise the integration worker gets them and the part merges.
func (s *Service) reviewChanges(ctx context.Context, r *partRun, i int, row domain.LadoPartReview) error {
	part := &r.parts[i]
	s.stopReviewer(ctx, r, row)
	if !row.FixRequestedAt.IsZero() {
		// The findings went to the worker, and the part is done again: its
		// worker reported done after them and the next round has not
		// started yet, as while a launch hold keeps its reviewer back. A
		// stopped pass may also have sent them without moving the part.
		done, note, ended, err := s.workerOutcomeSince(ctx, r, part.SessionID, row.FixRequestedAt)
		if err != nil {
			return err
		}
		if !done && !ended {
			return s.runAgain(ctx, r, i)
		}
		return s.fixOutcome(ctx, r, i, row, done, note)
	}
	if r.workerLive(part.SessionID) && r.roundsOf(*part) < domain.LadoReviewRoundCap && s.deps.Sender != nil {
		err := s.deps.Sender.Send(ctx, part.SessionID, partReviewFixMessage(*part, row))
		if err == nil {
			now := s.deps.Clock().UTC()
			ok, err := s.deps.Store.MarkLadoPartReviewFixRequested(context.WithoutCancel(ctx), row.ID, now)
			if err != nil {
				return err
			}
			if ok {
				row.FixRequestedAt = now
				r.setReview(row)
				s.appendAudit(ctx, s.audit("part_review.fix_requested", r.entry.ID, s.reviewPayload(r, row, nil)))
				s.deps.Log.Info("LADO sent a part reviewer's findings to the part's worker", "task", r.task.ID, "part", part.PartID, "round", row.Round)
				return s.runAgain(ctx, r, i)
			}
			return nil
		}
		s.deps.Log.Warn("LADO could not send a part reviewer's findings to the part's worker; the integration worker gets them",
			"task", r.task.ID, "part", part.PartID, "problem", problem(err, "the message could not be sent"))
	}
	reason := "the part's worker ended"
	if r.workerLive(part.SessionID) {
		reason = fmt.Sprintf("the part's review used its %d rounds", domain.LadoReviewRoundCap)
	}
	if err := s.handOff(ctx, r, row, reason); err != nil {
		return err
	}
	s.stopPartWorker(ctx, r, *part)
	return s.mergeDone(ctx, r, i)
}

// runAgain moves a done part back to running while its worker fixes the
// findings. LADO uses the worker again, so a close of it that failed before
// no longer counts (finished.go).
func (s *Service) runAgain(ctx context.Context, r *partRun, i int) error {
	part := &r.parts[i]
	s.forgetFinished(part.SessionID)
	next := *part
	next.State, next.WaitingReason, next.WaitingDetail = domain.LadoPartRunning, "", ""
	return s.writePart(ctx, part, next)
}

// handOff hands the findings of a row that asked for changes to the
// integration worker.
func (s *Service) handOff(ctx context.Context, r *partRun, row domain.LadoPartReview, reason string) error {
	ok, err := s.deps.Store.SetLadoPartReviewState(context.WithoutCancel(ctx), row.ID, []domain.LadoPartReviewState{domain.LadoPartReviewChanges},
		domain.LadoPartReviewHandedOff, "", reason, s.deps.Clock().UTC())
	if err != nil {
		return err
	}
	if !ok {
		return errors.Errorf("part review %s changed under the pass", row.ID)
	}
	row.State, row.Error = domain.LadoPartReviewHandedOff, reason
	r.setReview(row)
	s.appendAudit(ctx, s.audit("part_review.handed_off", r.entry.ID, s.reviewPayload(r, row, map[string]any{"reason": reason})))
	s.deps.Log.Info("LADO hands a part reviewer's findings to the integration worker", "task", r.task.ID, "part", row.PartID, "round", row.Round, "reason", reason)
	return nil
}

// fixOutcome moves on a running part whose worker was asked to fix its
// reviewer's findings (row) and reported done after the request, or ended
// without. A done report with new commits opens the next round over them;
// one without commits, or a worker that ended, hands the findings to the
// integration worker and merges the branch as it is, rather than start the
// part again and lose what was reviewed.
func (s *Service) fixOutcome(ctx context.Context, r *partRun, i int, row domain.LadoPartReview, done bool, note string) error {
	part := &r.parts[i]
	next := *part
	next.State, next.WaitingReason, next.WaitingDetail = domain.LadoPartDone, "", ""
	if note != "" {
		next.Summary = note
	}
	if !done {
		if err := s.handOff(ctx, r, row, "the part's worker ended while it fixed the findings"); err != nil {
			return err
		}
		if err := s.writePart(ctx, part, next); err != nil {
			return err
		}
		return s.mergeDone(ctx, r, i)
	}
	ranges, gone, err := s.partReviewRanges(ctx, r, i, headsOf(row.Ranges))
	if err != nil {
		return err
	}
	if gone || emptyRanges(ranges) {
		if err := s.handOff(ctx, r, row, "the part's worker reported done without a commit after the findings"); err != nil {
			return err
		}
		s.stopPartWorker(ctx, r, *part)
		if err := s.writePart(ctx, part, next); err != nil {
			return err
		}
		return s.mergeDone(ctx, r, i)
	}
	if err := s.writePart(ctx, part, next); err != nil {
		return err
	}
	return s.startReview(ctx, r, i, r.nextRound(part.PartID), 1, ranges, s.deps.Clock().UTC())
}

// workerOutcomeSince is workerOutcome counting only a done report after
// since; a zero since counts any.
func (s *Service) workerOutcomeSince(ctx context.Context, r *partRun, session domain.SessionID, since time.Time) (bool, string, bool, error) {
	if since.IsZero() {
		return s.workerOutcome(ctx, r, session)
	}
	state, note, at, found, err := s.deps.Store.LatestSessionReportAt(ctx, session)
	if err != nil {
		return false, "", false, err
	}
	if found && state == domain.ReportDone && at.After(since) {
		return true, note, true, nil
	}
	return false, "", !r.workerLive(session), nil
}

// workerLive reports whether the run's worker session still runs.
func (r *partRun) workerLive(session domain.SessionID) bool {
	exec, ok := r.execs[session]
	return ok && !exec.SessionTerminated
}

// markStopped records that the pass stopped a worker session.
func (r *partRun) markStopped(session domain.SessionID) {
	if exec, ok := r.execs[session]; ok {
		exec.SessionTerminated = true
		r.execs[session] = exec
	}
}

// stopPartWorker stops a part's worker that still runs once its review no
// longer needs it.
func (s *Service) stopPartWorker(ctx context.Context, r *partRun, part domain.LadoTaskPart) {
	if !r.workerLive(part.SessionID) {
		return
	}
	s.stopFinished(ctx, r.task.ID, part.SessionID)
	r.markStopped(part.SessionID)
}

// stopReviewer stops a row's reviewer session while it still runs. A stop
// that failed is logged; the session is read-only and its verdict, if any,
// is no longer taken.
func (s *Service) stopReviewer(ctx context.Context, r *partRun, row domain.LadoPartReview) {
	if err := s.stopReviewerSession(ctx, row); err != nil {
		s.deps.Log.Warn("LADO could not stop a part reviewer", "task", r.task.ID, "review", row.ID, "err", err)
	}
}

// stopReviewerSession stops the reviewer AO keeps for a row's client request
// id while it runs. It returns why a running reviewer could not be stopped.
func (s *Service) stopReviewerSession(ctx context.Context, row domain.LadoPartReview) error {
	ctx = context.WithoutCancel(ctx)
	rec, found, err := s.deps.Store.GetSessionByClientRequestID(ctx, domain.LadoPartReviewerClientRequestID(row.ID))
	if err != nil {
		return err
	}
	if !found || rec.IsTerminated {
		return nil
	}
	if _, err := s.deps.Sessions.RequestKill(ctx, rec.ID); err != nil {
		return errors.Errorf("stop part reviewer %s: %s", rec.ID, problem(err, "the session could not be stopped"))
	}
	return nil
}

// stopRunReviews stops every reviewer of a parts run its task no longer
// wants or that failed, and cancels the attempts under way. It returns the
// reviewers that could not be stopped, whose attempts stay open for the next
// pass to stop.
func (s *Service) stopRunReviews(ctx context.Context, entry domain.LadoQueueEntryID, reason string) error {
	rows, err := s.deps.Store.LadoPartReviews(ctx, entry)
	if err != nil {
		return errors.Errorf("list the part reviews of %s: %w", entry, err)
	}
	var problems []error
	for _, row := range rows {
		if err := s.stopReviewerSession(ctx, row); err != nil {
			problems = append(problems, err)
			continue
		}
		if !slices.Contains(openReviewStates, row.State) {
			continue
		}
		s.forgetReviewReminder(row.ID)
		if _, err := s.deps.Store.SetLadoPartReviewState(context.WithoutCancel(ctx), row.ID, openReviewStates, domain.LadoPartReviewCancelled, "", reason,
			s.deps.Clock().UTC()); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// reviewPayload is the audit payload of a part review row.
func (s *Service) reviewPayload(r *partRun, row domain.LadoPartReview, extra map[string]any) map[string]any {
	payload := map[string]any{
		"task": r.task.ID, "part": row.PartID, "review": row.ID, "round": row.Round, "attempt": row.Attempt, "state": row.State,
		"stage": string(domain.LadoStagePartReview), "harness": row.Harness, "model": row.Model, "effort": row.Effort,
	}
	if !row.SubmittedAt.IsZero() {
		payload["waitMs"] = row.SubmittedAt.Sub(row.PartDoneAt).Milliseconds()
		if !row.StartedAt.IsZero() {
			payload["reviewMs"] = row.SubmittedAt.Sub(row.StartedAt).Milliseconds()
		}
	}
	for k, v := range extra {
		payload[k] = v
	}
	return payload
}

// reviewHandoffs are the run's parts whose current review did not end
// approved, for the integration worker's prompt: the findings handed to it
// and the ranges no reviewer approved, up to the tip each part merged.
func (r *partRun) reviewHandoffs() []partReviewHandoff {
	var out []partReviewHandoff
	for _, part := range r.parts {
		row, ok := r.lastReview(part)
		if !ok || (row.State != domain.LadoPartReviewHandedOff && row.State != domain.LadoPartReviewFailed) {
			continue
		}
		h := partReviewHandoff{part: part.PartID, state: row.State, round: row.Round, findings: row.Findings}
		for _, rg := range row.Ranges {
			tip := r.mergedTip(part, rg)
			base := rg.BaseSHA
			if row.State == domain.LadoPartReviewHandedOff {
				// The reviewer read up to its head; what came after it did not.
				base = rg.HeadSHA
			}
			if tip != "" && tip != base {
				h.unreviewed = append(h.unreviewed, domain.LadoPartReviewRange{Repo: rg.Repo, BaseSHA: base, HeadSHA: tip})
			}
		}
		out = append(out, h)
	}
	return out
}

// mergedTip is the part's tip LADO merged in the range's repository, the
// range's head when it is not known.
func (r *partRun) mergedTip(part domain.LadoTaskPart, rg domain.LadoPartReviewRange) string {
	tip := part.MergeTipSHA
	if r.multi() {
		tip = ""
		if k := r.repoIndex(rg.Repo); k >= 0 {
			tip = r.partRepo(part.PartID, k).MergeTipSHA
		}
	}
	if tip == "" {
		return rg.HeadSHA
	}
	return tip
}
