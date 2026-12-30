// Package ladonotify tells each LADO project's orchestrator what happened to
// its tasks, one line per event (docs/LJY-PRD/TDD.md §5.1): a plan request
// taken, a revision pinned, a plan request that failed, a run that started, a
// pull request that opened, work that completed, a run that failed and an
// automation run that failed (#135). The
// orchestrator relays them to the developer; plan text never goes with them.
//
// The service reads LADO's stored facts on the plan loop's timer and keeps one
// notice per
// event in an outbox, keyed so a fact read again adds nothing. LADO's
// one-line watch alerts (issue #42: usage thresholds, usage limits, stalls)
// go the same way, one notice per alert row. Results waiting for the
// developer's approval are told once an ISO week, and material piled up for
// a feature that is off each time it doubles from 5 (#278). Events from
// before the outbox existed are never told. Notices wait while the
// orchestrator works, and go together in one message once it is idle; LADO
// never starts an orchestrator for them, and a notice nobody takes within a
// day is dropped.
package ladonotify

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// quietFor is how long no new notice must have come before LADO sends,
	// so a burst of events goes in one message; oldestWaits sends anyway.
	quietFor    = 10 * time.Second
	oldestWaits = time.Minute
)

// Store keeps the outbox and reads the facts notices tell of.
type Store interface {
	LadoNoticeSince(ctx context.Context) (time.Time, error)
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
	ListWaitingLadoOrchestratorNotices(ctx context.Context) ([]domain.LadoOrchestratorNotice, error)
	MarkLadoOrchestratorNoticesSent(ctx context.Context, ids []int64, to domain.SessionID, at time.Time) error
	DropLadoOrchestratorNotices(ctx context.Context, ids []int64, at time.Time) error
	ListLadoPlanRequestNoticeFacts(ctx context.Context, since time.Time) ([]domain.LadoPlanRequestNoticeFact, error)
	ListLadoPlanRevisionNoticeFacts(ctx context.Context, since time.Time) ([]domain.LadoPlanRevisionNoticeFact, error)
	ListLadoProjectsWithRunsSince(ctx context.Context, since time.Time) ([]domain.ProjectID, error)
	ListLadoTasks(ctx context.Context, projectID domain.ProjectID, includeCancelled bool) ([]domain.LadoTask, error)
	// ListLadoAlertsSince reads the watch alerts raised at or after a time,
	// oldest first, with their tasks' projects and issues.
	ListLadoAlertsSince(ctx context.Context, since time.Time) ([]domain.LadoAlert, error)
	// ListLadoAutomationFailureNoticeFacts reads the failed automation runs
	// of projects in LADO mode that finished at or after a time, oldest
	// first, without the runs a newer occurrence superseded (#135).
	ListLadoAutomationFailureNoticeFacts(ctx context.Context, since time.Time) ([]domain.LadoAutomationFailureNoticeFact, error)
}

// Orchestrators finds a project's live orchestrator, without starting one, and
// messages it.
type Orchestrators interface {
	// Orchestrator returns the project's newest live orchestrator and its
	// activity; ok is false when the project has none.
	Orchestrator(ctx context.Context, projectID domain.ProjectID) (id domain.SessionID, activity domain.ActivityState, ok bool, err error)
	// Send delivers a message from the daemon.
	Send(ctx context.Context, id domain.SessionID, message string) error
}

// Deps wires a Service.
type Deps struct {
	Store         Store
	Orchestrators Orchestrators
	// Language tells the developer's response language, read when notices
	// are made (issue #116); nil writes them in Korean. A notice already
	// queued keeps its words.
	Language Language
	// Webhook gets each notice that is new since this process started, once,
	// beside the orchestrator line (#140); nil sends none.
	Webhook Webhook
	// Waiting reads the waiting results and piled-up material of each
	// project; nil collects none.
	Waiting Waiting
	// Clock stamps notices; nil uses time.Now.
	Clock func() time.Time
	// Local is the time zone the weekly waiting notice's week is read in
	// (#285); nil uses time.Local. Notices are still stamped in UTC.
	Local *time.Location
	Log   *slog.Logger
}

// Language reads the developer's response language.
type Language interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// Webhook is the user's saved webhook: *webhook.Dispatcher. LadoNotice
// queues a notice without blocking.
type Webhook interface {
	LadoNotice(n domain.LadoOrchestratorNotice)
}

// Service collects and sends notices. LADO's plan loop runs Tick on its timer
// (service/ladotask).
type Service struct {
	deps Deps
	// queued holds the keys this process queued or found queued, so a fact
	// read again on the next tick costs no write.
	mu     sync.Mutex
	queued map[string]bool
	// forwarded is the highest notice id the webhook has had, or was
	// waiting when this process first read the outbox; forwardFrom tells
	// it is set.
	forwarded   int64
	forwardFrom bool
	// counted is when each project's waiting facts were last read.
	counted map[domain.ProjectID]time.Time
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.Local == nil {
		deps.Local = time.Local
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{deps: deps, queued: map[string]bool{}, counted: map[domain.ProjectID]time.Time{}}
}

// Tick adds a notice for each event since notices started, gives the webhook
// the waiting notices it has not had, then sends each project's waiting
// notices to its orchestrator when it is idle. It reads the waiting notices
// once, so a notice another service queued (the watch, the log watch, the DB
// change service) passes the webhook before send can mark or drop it.
func (s *Service) Tick(ctx context.Context) error {
	since, err := s.deps.Store.LadoNoticeSince(ctx)
	if err != nil {
		return err
	}
	now := s.deps.Clock().UTC()
	collected := s.collect(ctx, since, now)
	waiting, err := s.deps.Store.ListWaitingLadoOrchestratorNotices(ctx)
	if err != nil {
		return errors.Join(collected, err)
	}
	s.forward(waiting)
	return errors.Join(collected, s.send(ctx, waiting, now))
}

// forward gives the webhook, in id order, each waiting notice above the id
// cursor and moves the cursor past them. The first read only sets the cursor,
// so a restart sends nothing the webhook may have had before.
func (s *Service) forward(waiting []domain.LadoOrchestratorNotice) {
	if s.deps.Webhook == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var fresh []domain.LadoOrchestratorNotice
	top := s.forwarded
	for _, n := range waiting {
		if n.ID > top {
			top = n.ID
		}
		if s.forwardFrom && n.ID > s.forwarded {
			fresh = append(fresh, n)
		}
	}
	first := !s.forwardFrom
	s.forwarded, s.forwardFrom = top, true
	if first {
		return
	}
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].ID < fresh[j].ID })
	for _, n := range fresh {
		s.deps.Webhook.LadoNotice(n)
	}
}

// collect adds a notice for each event the stored facts show since a time.
func (s *Service) collect(ctx context.Context, since, now time.Time) error {
	var problems []error
	lang := s.language(ctx)
	requests, err := s.deps.Store.ListLadoPlanRequestNoticeFacts(ctx, since)
	if err != nil {
		problems = append(problems, err)
	}
	for _, req := range requests {
		if req.Kind != domain.LadoPlanRequestWorker {
			// A request made before plan workers went to the orchestrator
			// itself.
			continue
		}
		n := issueNumber(req.IssueRef)
		if !req.RequestedAt.Before(since) {
			s.add(ctx, req.ProjectID, "request:"+string(req.ID), domain.LadoNoticeRequestedIn(lang, n), req.RequestedAt, now)
		}
		if !req.FailedAt.IsZero() && !req.FailedAt.Before(since) && req.FailureCode != domain.LadoPlanRequestReplaced {
			s.add(ctx, req.ProjectID, "plan_failed:"+string(req.ID), domain.LadoNoticePlanFailedIn(lang, n, req.FailureCode), req.FailedAt, now)
		}
	}
	revisions, err := s.deps.Store.ListLadoPlanRevisionNoticeFacts(ctx, since)
	if err != nil {
		problems = append(problems, err)
	}
	for _, rev := range revisions {
		key := fmt.Sprintf("revision:%s:%d", rev.TaskID, rev.Number)
		s.add(ctx, rev.ProjectID, key, domain.LadoNoticeRevisionIn(lang, issueNumber(rev.IssueRef), rev.Number), rev.CreatedAt, now)
	}
	projects, err := s.deps.Store.ListLadoProjectsWithRunsSince(ctx, since)
	if err != nil {
		problems = append(problems, err)
	}
	for _, project := range projects {
		tasks, err := s.deps.Store.ListLadoTasks(ctx, project, true)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		for _, task := range tasks {
			s.collectRun(ctx, lang, task, since, now)
		}
	}
	if err := s.collectAlerts(ctx, lang, since, now); err != nil {
		problems = append(problems, err)
	}
	if err := s.collectAutomationFailures(ctx, lang, since, now); err != nil {
		problems = append(problems, err)
	}
	if err := s.collectWaiting(ctx, lang, now); err != nil {
		problems = append(problems, err)
	}
	return errors.Join(problems...)
}

// collectAutomationFailures adds a notice for each failed automation run of a
// project in LADO mode since notices started and within the last
// LadoNoticeKeep (#135): a run LADO refused, or one that failed for any other
// reason, is told to the project's orchestrator once, with the automation's
// name and the run's reason.
func (s *Service) collectAutomationFailures(ctx context.Context, lang domain.LadoResponseLanguage, since, now time.Time) error {
	if from := now.Add(-domain.LadoNoticeKeep); from.After(since) {
		since = from
	}
	facts, err := s.deps.Store.ListLadoAutomationFailureNoticeFacts(ctx, since)
	if err != nil {
		return err
	}
	for _, f := range facts {
		if f.ProjectID == "" {
			continue
		}
		name := f.AutomationName
		if strings.TrimSpace(name) == "" {
			name = string(f.AutomationID)
		}
		s.add(ctx, f.ProjectID, "automation_failed:"+string(f.RunID), domain.LadoNoticeAutomationFailedIn(lang, name, f.ErrorMessage), f.FinishedAt, now)
	}
	return nil
}

// collectAlerts adds a notice for each watch alert raised since notices
// started and within the last LadoNoticeKeep: an older alert would only be
// dropped, and reading from it again on every tick costs a growing read.
func (s *Service) collectAlerts(ctx context.Context, lang domain.LadoResponseLanguage, since, now time.Time) error {
	if from := now.Add(-domain.LadoNoticeKeep); from.After(since) {
		since = from
	}
	alerts, err := s.deps.Store.ListLadoAlertsSince(ctx, since)
	if err != nil {
		return err
	}
	for _, a := range alerts {
		s.add(ctx, a.ProjectID, fmt.Sprintf("alert:%d", a.ID), a.LineIn(lang, issueNumber(a.IssueRef)), a.CreatedAt, now)
	}
	return nil
}

// collectRun adds the notices of a task's run: its start, its PR, and its
// end when it completed or failed. A queue entry that ran out of attempts
// failed without a run.
func (s *Service) collectRun(ctx context.Context, lang domain.LadoResponseLanguage, task domain.LadoTask, since, now time.Time) {
	n := issueNumber(task.IssueRef)
	if q := task.Queue; q.ID != "" && !q.FailedAt.IsZero() && !q.FailedAt.Before(since) {
		s.add(ctx, task.ProjectID, "entry_failed:"+string(q.ID), domain.LadoNoticeRunFailedIn(lang, n, domain.LadoFailedAttemptsExhausted), q.FailedAt, now)
	}
	e := task.Execution
	if e.SessionID == "" || e.StartedAt.Before(since) {
		return
	}
	run := string(e.SessionID)
	s.add(ctx, task.ProjectID, "started:"+run, domain.LadoNoticeStartedIn(lang, n), e.StartedAt, now)
	if e.PR.URL != "" {
		s.add(ctx, task.ProjectID, "pr:"+run+":"+e.PR.URL, domain.LadoNoticePROpenedIn(lang, n, e.PR.URL), now, now)
	}
	switch state, reason := e.State(); state {
	case domain.LadoTaskCompleted:
		s.add(ctx, task.ProjectID, "completed:"+run, domain.LadoNoticeCompletedIn(lang, n), now, now)
	case domain.LadoTaskFailed:
		s.add(ctx, task.ProjectID, "failed:"+run, domain.LadoNoticeRunFailedIn(lang, n, reason), now, now)
	}
}

// language is the response language notices are written in now.
func (s *Service) language(ctx context.Context) domain.LadoResponseLanguage {
	if s.deps.Language == nil {
		return domain.LadoResponseLanguageKorean
	}
	return s.deps.Language.ResponseLanguage(ctx)
}

// add queues a notice once per key. A key this process already queued, or
// found queued, is not written again.
func (s *Service) add(ctx context.Context, project domain.ProjectID, key, text string, occurred, now time.Time) {
	s.mu.Lock()
	known := s.queued[key]
	s.mu.Unlock()
	if known {
		return
	}
	if _, err := s.deps.Store.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{
		ProjectID: project, Key: key, Text: text, OccurredAt: occurred, CreatedAt: now,
	}); err != nil {
		s.deps.Log.Warn("LADO could not queue a notice", "project", project, "key", key, "err", err)
		return
	}
	s.mu.Lock()
	s.queued[key] = true
	s.mu.Unlock()
}

// send drops the waiting notices nobody can take any more, then sends each
// project's waiting notices together to its idle orchestrator.
func (s *Service) send(ctx context.Context, waiting []domain.LadoOrchestratorNotice, now time.Time) error {
	byProject := map[domain.ProjectID][]domain.LadoOrchestratorNotice{}
	var projects []domain.ProjectID
	for _, n := range waiting {
		if _, ok := byProject[n.ProjectID]; !ok {
			projects = append(projects, n.ProjectID)
		}
		byProject[n.ProjectID] = append(byProject[n.ProjectID], n)
	}
	var problems []error
	for _, project := range projects {
		notices, dropped := keep(byProject[project], now)
		if len(dropped) > 0 {
			if err := s.deps.Store.DropLadoOrchestratorNotices(ctx, dropped, now); err != nil {
				problems = append(problems, err)
			}
		}
		if len(notices) == 0 || !due(notices, now) {
			continue
		}
		id, activity, ok, err := s.deps.Orchestrators.Orchestrator(ctx, project)
		if err != nil {
			problems = append(problems, errors.Errorf("find the orchestrator of %s: %w", project, err))
			continue
		}
		if !ok || (activity != domain.ActivityIdle && activity != domain.ActivityWaitingInput) {
			continue
		}
		lines := make([]string, 0, len(notices))
		ids := make([]int64, 0, len(notices))
		for _, n := range notices {
			lines = append(lines, n.Text)
			ids = append(ids, n.ID)
		}
		if err := s.deps.Orchestrators.Send(ctx, id, strings.Join(lines, "\n")); err != nil {
			s.deps.Log.Debug("LADO could not send notices; it tries again", "project", project, "orchestrator", id, "err", err)
			continue
		}
		if err := s.deps.Store.MarkLadoOrchestratorNoticesSent(ctx, ids, id, now); err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

// keep splits a project's waiting notices, oldest first, into those still to
// send and those to drop: older than a day, or beyond the newest
// LadoNoticeMaxPending.
func keep(notices []domain.LadoOrchestratorNotice, now time.Time) ([]domain.LadoOrchestratorNotice, []int64) {
	sort.SliceStable(notices, func(i, j int) bool { return notices[i].OccurredAt.Before(notices[j].OccurredAt) })
	var kept []domain.LadoOrchestratorNotice
	var dropped []int64
	for _, n := range notices {
		if now.Sub(n.CreatedAt) > domain.LadoNoticeKeep {
			dropped = append(dropped, n.ID)
			continue
		}
		kept = append(kept, n)
	}
	if extra := len(kept) - domain.LadoNoticeMaxPending; extra > 0 {
		for _, n := range kept[:extra] {
			dropped = append(dropped, n.ID)
		}
		kept = kept[extra:]
	}
	return kept, dropped
}

// due reports whether notices should go now: no new one came for quietFor,
// or the oldest has waited oldestWaits.
func due(notices []domain.LadoOrchestratorNotice, now time.Time) bool {
	newest, oldest := notices[0].CreatedAt, notices[0].CreatedAt
	for _, n := range notices {
		if n.CreatedAt.After(newest) {
			newest = n.CreatedAt
		}
		if n.CreatedAt.Before(oldest) {
			oldest = n.CreatedAt
		}
	}
	return now.Sub(newest) >= quietFor || now.Sub(oldest) >= oldestWaits
}

// issueNumber returns the issue number of a canonical issue id, 0 when it
// has none.
func issueNumber(ref domain.IssueID) int {
	id, err := domain.ParseLadoIssueRef(ref)
	if err != nil {
		return 0
	}
	return domain.LadoIssueNumber(id)
}
