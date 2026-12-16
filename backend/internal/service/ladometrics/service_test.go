package ladometrics

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

var t0 = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

func at(minutes int) time.Time { return t0.Add(time.Duration(minutes) * time.Minute) }

// fakeStore holds the facts as rows; the list reads filter them the way the
// store does.
type fakeStore struct {
	projects   map[string]bool
	executions []domain.LadoMetricsExecution
	revisions  []domain.LadoMetricsTaskRevision
	prs        []domain.LadoMetricsPR
	records    []domain.LadoMetricsVerification
	runs       []domain.LadoMetricsReviewRun
	relays     []domain.LadoMetricsRelay
	events     []domain.LadoMetricsAuditEvent
	comments   []domain.LadoMetricsPRComment
	fails      []domain.LadoVerifyItemFail
	firstFail  *time.Time
	partRuns   []domain.LadoMetricsPartRun
	workers    []domain.LadoMetricsWorker
	partEvents []domain.LadoMetricsPartEvent
	overlap    domain.LadoMetricsOverlap

	since time.Time
	limit int
}

func newFakeStore() *fakeStore {
	return &fakeStore{projects: map[string]bool{"proj": true}}
}

func (f *fakeStore) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	return domain.ProjectRecord{}, f.projects[id], nil
}

func (f *fakeStore) ListLadoMetricsExecutions(_ context.Context, _ domain.ProjectID, since time.Time, limit int) ([]domain.LadoMetricsExecution, error) {
	f.since, f.limit = since, limit
	out := slices.Clone(f.executions)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) ListLadoTaskPlanRevisions(context.Context, []domain.LadoTaskID) ([]domain.LadoMetricsTaskRevision, error) {
	return f.revisions, nil
}

func inSessions[T any](rows []T, sessions []domain.SessionID, of func(T) domain.SessionID) []T {
	var out []T
	for _, row := range rows {
		if slices.Contains(sessions, of(row)) {
			out = append(out, row)
		}
	}
	return out
}

func (f *fakeStore) ListLadoMetricsPRs(_ context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsPR, error) {
	return inSessions(f.prs, sessions, func(r domain.LadoMetricsPR) domain.SessionID { return r.SessionID }), nil
}

func (f *fakeStore) ListLadoVerificationsForExecutions(_ context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsVerification, error) {
	return inSessions(f.records, sessions, func(r domain.LadoMetricsVerification) domain.SessionID { return r.SessionID }), nil
}

func (f *fakeStore) ListReviewRunsForSessions(_ context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsReviewRun, error) {
	return inSessions(f.runs, sessions, func(r domain.LadoMetricsReviewRun) domain.SessionID { return r.SessionID }), nil
}

func (f *fakeStore) ListLadoRelaysForTasks(context.Context, []domain.LadoTaskID) ([]domain.LadoMetricsRelay, error) {
	return f.relays, nil
}

func (f *fakeStore) ListLadoIntegrationAuditEvents(_ context.Context, sessions []domain.SessionID) ([]domain.LadoMetricsAuditEvent, error) {
	return inSessions(f.events, sessions, func(r domain.LadoMetricsAuditEvent) domain.SessionID { return r.SessionID }), nil
}

func (f *fakeStore) ListLadoPRReviewComments(_ context.Context, urls []string) ([]domain.LadoMetricsPRComment, error) {
	var out []domain.LadoMetricsPRComment
	for _, c := range f.comments {
		if slices.Contains(urls, c.PRURL) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeStore) ListLadoVerifyItemFails(_ context.Context, sessions []domain.SessionID) ([]domain.LadoVerifyItemFail, error) {
	return inSessions(f.fails, sessions, func(r domain.LadoVerifyItemFail) domain.SessionID { return r.ExecutionSessionID }), nil
}

func (f *fakeStore) FirstLadoVerifyItemFailAt(context.Context, domain.ProjectID) (*time.Time, error) {
	return f.firstFail, nil
}

func (f *fakeStore) ListLadoMetricsPartRuns(_ context.Context, _ domain.ProjectID, _ time.Time, limit int) ([]domain.LadoMetricsPartRun, error) {
	out := slices.Clone(f.partRuns)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) ListLadoMetricsWorkers(_ context.Context, _ domain.ProjectID, _ time.Time, limit int) ([]domain.LadoMetricsWorker, error) {
	out := slices.Clone(f.workers)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeStore) ListLadoPartAuditEvents(_ context.Context, entries []domain.LadoQueueEntryID) ([]domain.LadoMetricsPartEvent, error) {
	var out []domain.LadoMetricsPartEvent
	for _, ev := range f.partEvents {
		if slices.Contains(entries, ev.QueueEntryID) {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (f *fakeStore) LadoMetricsOverlap(context.Context, domain.ProjectID, time.Time) (domain.LadoMetricsOverlap, error) {
	return f.overlap, nil
}

// fakeCommits answers CommitsAfterMerge from a table by merge commit.
type fakeCommits struct {
	byMerge map[string]domain.LadoMergedCommits
	err     error
	calls   []string
}

func (c *fakeCommits) CommitsAfterMerge(_ context.Context, _ domain.SessionID, _ string, mergeSHA, target string) (domain.LadoMergedCommits, error) {
	c.calls = append(c.calls, mergeSHA+"@"+target)
	if c.err != nil {
		return domain.LadoMergedCommits{}, c.err
	}
	return c.byMerge[mergeSHA], nil
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func newService(store *fakeStore, commits MergedCommits) *Service {
	return New(Deps{Store: store, Commits: commits, Log: quietLog(), Now: func() time.Time { return at(24 * 60) }})
}

func execution(session string, started int) domain.LadoMetricsExecution {
	return domain.LadoMetricsExecution{
		SessionID: domain.SessionID(session), TaskID: domain.LadoTaskID("task-" + session),
		QueueEntryID: domain.LadoQueueEntryID("entry-" + session), RevisionID: "rev-1",
		IssueRef: "github:acme/app#7", StartedAt: at(started), BaseRemote: "origin", BaseBranch: "main",
	}
}

func pullRequest(session, url string, number int, state domain.PRState) domain.LadoMetricsPR {
	return domain.LadoMetricsPR{
		SessionID: domain.SessionID(session), URL: url, Number: number, Title: "feat(x): y",
		State: state, TargetBranch: "main", Provider: "github", Repo: "acme/app",
	}
}

func TestProjectMetricsUnknownProject(t *testing.T) {
	svc := newService(newFakeStore(), nil)
	_, err := svc.ProjectMetrics(context.Background(), "nope", 30)
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindNotFound || apiErr.Code != "PROJECT_NOT_FOUND" {
		t.Fatalf("err = %v, want PROJECT_NOT_FOUND", err)
	}
}

func TestProjectMetricsDays(t *testing.T) {
	for _, tc := range []struct {
		days, want int
		invalid    bool
	}{
		{days: 0, want: DefaultDays},
		{days: 1, want: 1},
		{days: 30, want: 30},
		{days: MaxDays, want: MaxDays},
		{days: MaxDays + 1, invalid: true},
		{days: -1, invalid: true},
	} {
		store := newFakeStore()
		svc := newService(store, nil)
		got, err := svc.ProjectMetrics(context.Background(), "proj", tc.days)
		if tc.invalid {
			var apiErr *apierr.Error
			if !errors.As(err, &apiErr) || apiErr.Kind != apierr.KindInvalid || apiErr.Code != "INVALID_QUERY" {
				t.Fatalf("days %d: err = %v, want INVALID_QUERY", tc.days, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("days %d: %v", tc.days, err)
		}
		now := at(24 * 60)
		wantSince := now.Add(-time.Duration(tc.want) * 24 * time.Hour)
		if got.Days != tc.want || !got.Since.Equal(wantSince) || !store.since.Equal(wantSince) || !got.ComputedAt.Equal(now) {
			t.Fatalf("days %d: got days %d since %v (store %v)", tc.days, got.Days, got.Since, store.since)
		}
		if store.limit != MaxExecutions+1 {
			t.Fatalf("limit = %d", store.limit)
		}
	}
}

func TestProjectMetricsTruncatedAndSameHeadSince(t *testing.T) {
	store := newFakeStore()
	for i := range MaxExecutions + 1 {
		store.executions = append(store.executions, execution("s"+string(rune('a'+i%26))+time.Duration(i).String(), -i))
	}
	got, err := newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || got.BeforeIntegration.Executions != MaxExecutions || got.SameHeadSince != nil {
		t.Fatalf("truncated %v executions %d sameHeadSince %v", got.Truncated, got.BeforeIntegration.Executions, got.SameHeadSince)
	}

	first := at(5)
	store = newFakeStore()
	store.firstFail = &first
	got, err = newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil || got.Truncated || got.SameHeadSince == nil || !got.SameHeadSince.Equal(first) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if len(got.Verify) != len(domain.LadoVerifyKinds())+1 || got.Verify[len(got.Verify)-1].Kind != domain.LadoVerifyDBChanges {
		t.Fatalf("verify kinds = %+v", got.Verify)
	}
}

func TestBeforeIntegration(t *testing.T) {
	store := newFakeStore()
	approved := func(session, pr string, minutes int) domain.LadoMetricsAuditEvent {
		payload, _ := json.Marshal(map[string]any{"pr": pr})
		return domain.LadoMetricsAuditEvent{SessionID: domain.SessionID(session), Action: "integration.approved", At: at(minutes), Payload: payload}
	}
	// merged: approved, then merged.
	merged := execution("merged", 0)
	merged.SettledAt, merged.SettledPRState = at(100), "merged"
	store.prs = append(store.prs, pullRequest("merged", "https://github.com/acme/app/pull/1", 1, domain.PRStateMerged))
	store.events = append(store.events, approved("merged", "https://github.com/acme/app/pull/1", 90))
	// A relay after the approval does not count.
	store.relays = append(store.relays, domain.LadoMetricsRelay{TaskID: merged.TaskID, DeliveredAt: at(95)})

	// closed: settled closed without a merge, after a relay.
	closed := execution("closed", 0)
	closed.SettledAt, closed.SettledPRState = at(100), "closed"
	store.prs = append(store.prs, pullRequest("closed", "https://github.com/acme/app/pull/2", 2, domain.PRStateClosed))
	store.relays = append(store.relays, domain.LadoMetricsRelay{TaskID: closed.TaskID, DeliveredAt: at(50)})

	// cancelled: the task was cancelled while the PR was open, and re-planned.
	cancelled := execution("cancelled", 0)
	cancelled.TaskCancelledAt = at(70)
	store.prs = append(store.prs, pullRequest("cancelled", "https://github.com/acme/app/pull/3", 3, domain.PRStateOpen))
	store.revisions = append(store.revisions,
		domain.LadoMetricsTaskRevision{TaskID: cancelled.TaskID, EntryID: cancelled.QueueEntryID, RevisionID: "rev-1", EnqueuedAt: at(-1)},
		domain.LadoMetricsTaskRevision{TaskID: cancelled.TaskID, EntryID: "entry-2", RevisionID: "rev-2", EnqueuedAt: at(60)},
	)

	// replanned but merged later: not counted as replanned.
	mergedReplanned := execution("merged-replanned", 0)
	store.prs = append(store.prs, pullRequest("merged-replanned", "https://github.com/acme/app/pull/4", 4, domain.PRStateMerged))
	store.revisions = append(store.revisions, domain.LadoMetricsTaskRevision{TaskID: mergedReplanned.TaskID, EntryID: "entry-x", RevisionID: "rev-2", EnqueuedAt: at(60)})

	// open: a relay before now and no approval.
	open := execution("open", 0)
	store.prs = append(store.prs, pullRequest("open", "https://github.com/acme/app/pull/5", 5, domain.PRStateOpen))
	store.relays = append(store.relays, domain.LadoMetricsRelay{TaskID: open.TaskID, DeliveredAt: at(200)}, domain.LadoMetricsRelay{TaskID: open.TaskID})

	// multi: two PRs, one approved; a relay after the first approval still
	// counts while the other PR waits.
	multi := execution("multi", 0)
	store.prs = append(store.prs,
		pullRequest("multi", "https://github.com/acme/back/pull/6", 6, domain.PRStateOpen),
		pullRequest("multi", "https://github.com/acme/front/pull/7", 7, domain.PRStateOpen))
	store.events = append(store.events, approved("multi", "https://github.com/acme/back/pull/6", 30))
	store.relays = append(store.relays, domain.LadoMetricsRelay{TaskID: multi.TaskID, DeliveredAt: at(40)})

	store.executions = []domain.LadoMetricsExecution{merged, closed, cancelled, mergedReplanned, open, multi}
	got, err := newService(store, nil).ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatal(err)
	}
	want := BeforeIntegration{Executions: 6, Approved: 2, Merged: 2, Rejected: 2, Replanned: 1, Relayed: 3}
	if got.BeforeIntegration != want {
		t.Fatalf("before integration = %+v, want %+v", got.BeforeIntegration, want)
	}
}

func TestFirstApprovalsReadsEveryPRAndTheEarliest(t *testing.T) {
	multi, _ := json.Marshal(map[string]any{"prs": []map[string]string{{"pr": "a"}, {"pr": "b"}}})
	single, _ := json.Marshal(map[string]any{"pr": "a"})
	revoked, _ := json.Marshal(map[string]any{"pr": "c"})
	got := firstApprovals([]domain.LadoMetricsAuditEvent{
		{SessionID: "s", Action: "integration.approved", At: at(10), Payload: multi},
		{SessionID: "s", Action: "integration.approved", At: at(5), Payload: single},
		{SessionID: "s", Action: domain.LadoAuditIntegrationRevoked, At: at(1), Payload: revoked},
	})
	if len(got["s"]) != 2 || !got["s"]["a"].Equal(at(5)) || !got["s"]["b"].Equal(at(10)) {
		t.Fatalf("first approvals = %v", got)
	}
}

var errListFailed = errors.New("list failed")

// failingStore fails the read of the executions.
type failingStore struct{ *fakeStore }

func (failingStore) ListLadoMetricsExecutions(context.Context, domain.ProjectID, time.Time, int) ([]domain.LadoMetricsExecution, error) {
	return nil, errListFailed
}

func TestErrorCarriesOriginStack(t *testing.T) {
	svc := New(Deps{Store: failingStore{newFakeStore()}, Log: quietLog()})
	_, err := svc.ProjectMetrics(context.Background(), "proj", 30)
	errorstest.RequireOriginStack(t, err, "service/ladometrics")
	errorstest.RequireStackless(t, errListFailed)
	if !errors.Is(err, errListFailed) {
		t.Fatalf("lost the store error: %v", err)
	}
}
