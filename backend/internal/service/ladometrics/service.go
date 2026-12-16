// Package ladometrics computes a project's review and verification metrics
// at request time (issue #126, docs/LJY-PRD/TDD.md §5.11): what happened to
// LADO's merged PRs afterwards (a revert or a quick fix), how often the
// developer turned an execution back before its integration approval, whether
// the AO review's change requests led to a push, how the review's inline
// comments split by priority, what each verification item blocked and how
// the block ended, and how well parts runs worked in parallel. Everything is read from records LADO and AO already keep;
// nothing is stored.
package ladometrics

import (
	"context"
	"log/slog"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// Bounds of a request.
const (
	// DefaultDays is the period read when the caller names none.
	DefaultDays = 90
	// MaxDays is the longest period a caller may ask for.
	MaxDays = 3650
	// MaxExecutions is how many executions, newest first, the metrics read;
	// a period with more is reported truncated.
	MaxExecutions = 500
)

// Store is what the metrics read (*store.Store).
type Store interface {
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
	ListLadoMetricsExecutions(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsExecution, error)
	ListLadoTaskPlanRevisions(ctx context.Context, tasks []domain.LadoTaskID) ([]domain.LadoMetricsTaskRevision, error)
	ListLadoMetricsPRs(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsPR, error)
	ListLadoVerificationsForExecutions(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsVerification, error)
	ListReviewRunsForSessions(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsReviewRun, error)
	ListLadoRelaysForTasks(ctx context.Context, tasks []domain.LadoTaskID) ([]domain.LadoMetricsRelay, error)
	ListLadoIntegrationAuditEvents(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsAuditEvent, error)
	ListLadoPRReviewComments(ctx context.Context, prURLs []string) ([]domain.LadoMetricsPRComment, error)
	ListLadoVerifyItemFails(ctx context.Context, sessions []domain.SessionID) ([]domain.LadoVerifyItemFail, error)
	FirstLadoVerifyItemFailAt(ctx context.Context, project domain.ProjectID) (*time.Time, error)
	ListLadoMetricsPartRuns(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsPartRun, error)
	ListLadoMetricsWorkers(ctx context.Context, project domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsWorker, error)
	ListLadoPartAuditEvents(ctx context.Context, entries []domain.LadoQueueEntryID) ([]domain.LadoMetricsPartEvent, error)
	LadoMetricsOverlap(ctx context.Context, project domain.ProjectID, since time.Time) (domain.LadoMetricsOverlap, error)
}

// MergedCommits reads the first-parent commits after a PR's merge commit on
// its base (*ladoverify.Service). The daemon wiring checks the signature.
type MergedCommits interface {
	CommitsAfterMerge(ctx context.Context, session domain.SessionID, prURL, mergeSHA, targetBranch string) (domain.LadoMergedCommits, error)
}

// Deps are the service's collaborators. Commits may be nil: every merged PR
// is then unknown. Log and Now default to slog.Default and the wall clock.
type Deps struct {
	Store   Store
	Commits MergedCommits
	Log     *slog.Logger
	Now     func() time.Time
}

// Service computes the metrics.
type Service struct{ deps Deps }

// New makes the service.
func New(deps Deps) *Service {
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	if deps.Now == nil {
		deps.Now = time.Now
	}
	return &Service{deps: deps}
}

// Metrics is a project's review and verification metrics over a period.
type Metrics struct {
	ProjectID  domain.ProjectID
	Days       int
	Since      time.Time
	ComputedAt time.Time
	// Truncated is true when the period has more than MaxExecutions
	// executions, MaxPartRuns parts runs or MaxWorkers workers; the metrics
	// read the newest of them.
	Truncated bool
	// SameHeadSince is when the project's first fail row was recorded: same
	// head fails and their clearing are known only from then on. Nil while
	// there is none.
	SameHeadSince     *time.Time
	Merged            MergedSummary
	BeforeIntegration BeforeIntegration
	Review            ReviewSummary
	Verify            []VerifyKindSummary
	Parallel          ParallelSummary
}

// ProjectMetrics computes the metrics of the project's executions started
// in the last days days (DefaultDays when days is 0). An unknown project is
// an apierr NotFound PROJECT_NOT_FOUND; days outside 1..MaxDays an apierr
// Invalid INVALID_QUERY.
func (s *Service) ProjectMetrics(ctx context.Context, projectID domain.ProjectID, days int) (Metrics, error) {
	if days == 0 {
		days = DefaultDays
	}
	if days < 1 || days > MaxDays {
		return Metrics{}, apierr.Invalid("INVALID_QUERY", "days must be between 1 and 3650", map[string]any{"days": days})
	}
	if _, ok, err := s.deps.Store.GetProject(ctx, string(projectID)); err != nil {
		return Metrics{}, errors.Errorf("read the project of the LADO metrics: %w", err)
	} else if !ok {
		return Metrics{}, apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
	}
	now := s.deps.Now().UTC()
	out := Metrics{ProjectID: projectID, Days: days, Since: now.Add(-time.Duration(days) * 24 * time.Hour), ComputedAt: now}

	facts, err := s.readFacts(ctx, projectID, out.Since)
	if err != nil {
		return Metrics{}, err
	}
	out.Truncated = facts.truncated
	if out.SameHeadSince, err = s.deps.Store.FirstLadoVerifyItemFailAt(ctx, projectID); err != nil {
		return Metrics{}, errors.Errorf("read the first LADO verify item fail: %w", err)
	}

	parallel, truncated, err := s.readParallel(ctx, projectID, out.Since)
	if err != nil {
		return Metrics{}, err
	}
	out.Truncated = out.Truncated || truncated

	replayed := replayBlocks(facts)
	out.Verify = replayed.summaries()
	out.Review = summarizeReview(facts)
	out.BeforeIntegration = summarizeBeforeIntegration(facts, now)
	out.Merged = s.summarizeMerged(ctx, facts)
	parallel.blocks = replayed
	out.Parallel = summarizeParallel(parallel, now)
	return out, nil
}

// readParallel reads what the parallel efficiency of the period needs;
// truncated is true when the period has more parts runs or workers than
// the bounds.
func (s *Service) readParallel(ctx context.Context, project domain.ProjectID, since time.Time) (parallelInput, bool, error) {
	var in parallelInput
	truncated := false
	runs, err := s.deps.Store.ListLadoMetricsPartRuns(ctx, project, since, MaxPartRuns+1)
	if err != nil {
		return in, false, errors.Errorf("read the LADO metrics parts runs: %w", err)
	}
	if len(runs) > MaxPartRuns {
		runs, truncated = runs[:MaxPartRuns], true
	}
	workers, err := s.deps.Store.ListLadoMetricsWorkers(ctx, project, since, MaxWorkers+1)
	if err != nil {
		return in, false, errors.Errorf("read the LADO metrics workers: %w", err)
	}
	if len(workers) > MaxWorkers {
		workers, truncated = workers[:MaxWorkers], true
	}
	entries := make([]domain.LadoQueueEntryID, len(runs))
	for i, run := range runs {
		entries[i] = run.QueueEntryID
	}
	events, err := s.deps.Store.ListLadoPartAuditEvents(ctx, entries)
	if err != nil {
		return in, false, errors.Errorf("read the LADO metrics part audit events: %w", err)
	}
	overlap, err := s.deps.Store.LadoMetricsOverlap(ctx, project, since)
	if err != nil {
		return in, false, errors.Errorf("read the LADO metrics overlaps: %w", err)
	}
	return parallelInput{runs: runs, workers: workers, events: events, overlap: overlap}, truncated, nil
}

// facts is everything the metrics of one request read.
type facts struct {
	truncated  bool
	executions []domain.LadoMetricsExecution
	revisions  []domain.LadoMetricsTaskRevision
	prs        []domain.LadoMetricsPR
	records    []domain.LadoMetricsVerification
	runs       []domain.LadoMetricsReviewRun
	relays     []domain.LadoMetricsRelay
	events     []domain.LadoMetricsAuditEvent
	comments   []domain.LadoMetricsPRComment
	fails      []domain.LadoVerifyItemFail
}

// prsOf returns the PRs of an execution.
func (f facts) prsOf(session domain.SessionID) []domain.LadoMetricsPR {
	var out []domain.LadoMetricsPR
	for _, pr := range f.prs {
		if pr.SessionID == session {
			out = append(out, pr)
		}
	}
	return out
}

func (s *Service) readFacts(ctx context.Context, project domain.ProjectID, since time.Time) (facts, error) {
	var f facts
	executions, err := s.deps.Store.ListLadoMetricsExecutions(ctx, project, since, MaxExecutions+1)
	if err != nil {
		return f, errors.Errorf("read the LADO metrics executions: %w", err)
	}
	if len(executions) > MaxExecutions {
		executions, f.truncated = executions[:MaxExecutions], true
	}
	f.executions = executions

	var sessions []domain.SessionID
	var tasks []domain.LadoTaskID
	seenTask := map[domain.LadoTaskID]bool{}
	for _, exec := range executions {
		sessions = append(sessions, exec.SessionID)
		if !seenTask[exec.TaskID] {
			seenTask[exec.TaskID] = true
			tasks = append(tasks, exec.TaskID)
		}
	}
	if f.revisions, err = s.deps.Store.ListLadoTaskPlanRevisions(ctx, tasks); err != nil {
		return f, errors.Errorf("read the LADO metrics plan revisions: %w", err)
	}
	if f.prs, err = s.deps.Store.ListLadoMetricsPRs(ctx, sessions); err != nil {
		return f, errors.Errorf("read the LADO metrics PRs: %w", err)
	}
	if f.records, err = s.deps.Store.ListLadoVerificationsForExecutions(ctx, sessions); err != nil {
		return f, errors.Errorf("read the LADO metrics verifications: %w", err)
	}
	if f.runs, err = s.deps.Store.ListReviewRunsForSessions(ctx, sessions); err != nil {
		return f, errors.Errorf("read the LADO metrics review runs: %w", err)
	}
	if f.relays, err = s.deps.Store.ListLadoRelaysForTasks(ctx, tasks); err != nil {
		return f, errors.Errorf("read the LADO metrics relays: %w", err)
	}
	if f.events, err = s.deps.Store.ListLadoIntegrationAuditEvents(ctx, sessions); err != nil {
		return f, errors.Errorf("read the LADO metrics audit events: %w", err)
	}
	if f.fails, err = s.deps.Store.ListLadoVerifyItemFails(ctx, sessions); err != nil {
		return f, errors.Errorf("read the LADO metrics verify item fails: %w", err)
	}
	var urls []string
	seenURL := map[string]bool{}
	addURL := func(url string) {
		if url != "" && !seenURL[url] {
			seenURL[url] = true
			urls = append(urls, url)
		}
	}
	for _, pr := range f.prs {
		addURL(pr.URL)
	}
	for _, run := range f.runs {
		addURL(run.PRURL)
	}
	if f.comments, err = s.deps.Store.ListLadoPRReviewComments(ctx, urls); err != nil {
		return f, errors.Errorf("read the LADO metrics PR comments: %w", err)
	}
	return f, nil
}

// prMerged reports whether LADO or the provider saw the PR merge.
func prMerged(pr domain.LadoMetricsPR) bool {
	return pr.State == domain.PRStateMerged || pr.SettledPRState == string(domain.PRStateMerged)
}

// prClosed reports whether the PR was closed without a merge.
func prClosed(pr domain.LadoMetricsPR) bool {
	return !prMerged(pr) && (pr.State == domain.PRStateClosed || pr.SettledPRState == string(domain.PRStateClosed))
}
