package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoqueue"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// The store is what the daemon wires as the parts read's review reader.
var _ controllers.LadoPartReviewReader = (*sqlite.Store)(nil)

// newLadoPartReviewServer serves one LADO controller as the API mounts it.
func newLadoPartReviewServer(t *testing.T, ctrl *controllers.LadoController) *httptest.Server {
	t.Helper()
	r := chi.NewRouter()
	r.Route("/api/v1", ctrl.Register)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// fakePartReviewSubmitter takes one verdict per running row, from its
// reviewer session, as the queue service does.
type fakePartReviewSubmitter struct {
	mu    sync.Mutex
	rows  map[domain.LadoPartReviewID]domain.LadoPartReview
	calls []controllers.LadoPartReviewSubmitInput
}

func (f *fakePartReviewSubmitter) SubmitPartReview(_ context.Context, in controllers.LadoPartReviewSubmitInput) (domain.LadoPartReview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	row, ok := f.rows[in.ReviewID]
	if !ok {
		return domain.LadoPartReview{}, apierr.NotFound("LADO_PART_REVIEW_NOT_FOUND", "Unknown part review")
	}
	if row.State != domain.LadoPartReviewRunning || row.ReviewerSessionID != in.SessionID {
		return domain.LadoPartReview{}, apierr.Conflict("LADO_PART_REVIEW_SUBMIT_REFUSED", "The review takes no verdict from this session now", nil)
	}
	row.State = domain.LadoPartReviewState(in.Verdict)
	row.Findings = in.Findings
	row.SubmittedAt = row.StartedAt.Add(90 * time.Second)
	f.rows[in.ReviewID] = row
	return row, nil
}

// A part reviewer's verdict goes through POST
// /lado/part-reviews/{reviewId}/submit: once, from the row's running reviewer
// session; another session, a second verdict and an ended row are refused
// with 409, an unknown id is 404, and a bad body is 400 before the queue
// sees it.
func TestLadoAPI_SubmitPartReview(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	fake := &fakePartReviewSubmitter{rows: map[domain.LadoPartReviewID]domain.LadoPartReview{
		"lado-part-review-1": {
			ID: "lado-part-review-1", PartID: "api", Round: 1, Attempt: 1, State: domain.LadoPartReviewRunning,
			ReviewerSessionID: "mer-9", Harness: domain.AgentHarness("claude-code"), Model: "sonnet", Effort: "medium",
			PartDoneAt: now.Add(-time.Minute), StartedAt: now,
		},
		"lado-part-review-2": {ID: "lado-part-review-2", State: domain.LadoPartReviewCancelled, ReviewerSessionID: "mer-8"},
	}}
	srv := newLadoPartReviewServer(t, &controllers.LadoController{PartReviewSubmitter: fake})
	path := func(id string) string { return "/api/v1/lado/part-reviews/" + id + "/submit" }

	for _, tc := range []struct{ name, body string }{
		{"bad verdict", `{"sessionId":"mer-9","verdict":"lgtm","findings":""}`},
		{"no session", `{"sessionId":" ","verdict":"approved","findings":""}`},
		{"findings over the cap", `{"sessionId":"mer-9","verdict":"changes_requested","findings":"` + strings.Repeat("x", domain.LadoPartReviewFindingsMaxBytes+1) + `"}`},
	} {
		body, status, _ := doRequest(t, srv, "POST", path("lado-part-review-1"), tc.body)
		if status != http.StatusBadRequest || ladoErrorCode(t, body) != "LADO_PART_REVIEW_INVALID" {
			t.Fatalf("%s = %d %s, want 400 LADO_PART_REVIEW_INVALID", tc.name, status, body)
		}
	}
	if body, status, _ := doRequest(t, srv, "POST", path("lado-part-review-1"), `{"sessionId":"mer-9","verdict":"approved","extra":1}`); status != http.StatusBadRequest {
		t.Fatalf("unknown field = %d %s, want 400", status, body)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("the queue saw %d bad bodies", len(fake.calls))
	}

	body, status, _ := doRequest(t, srv, "POST", path("lado-part-review-9"), `{"sessionId":"mer-9","verdict":"approved","findings":""}`)
	if status != http.StatusNotFound || ladoErrorCode(t, body) != "LADO_PART_REVIEW_NOT_FOUND" {
		t.Fatalf("unknown review = %d %s, want 404", status, body)
	}
	body, status, _ = doRequest(t, srv, "POST", path("lado-part-review-1"), `{"sessionId":"mer-7","verdict":"approved","findings":""}`)
	if status != http.StatusConflict || ladoErrorCode(t, body) != "LADO_PART_REVIEW_SUBMIT_REFUSED" {
		t.Fatalf("another session = %d %s, want 409", status, body)
	}
	body, status, _ = doRequest(t, srv, "POST", path("lado-part-review-2"), `{"sessionId":"mer-8","verdict":"approved","findings":""}`)
	if status != http.StatusConflict || ladoErrorCode(t, body) != "LADO_PART_REVIEW_SUBMIT_REFUSED" {
		t.Fatalf("ended row = %d %s, want 409", status, body)
	}

	findings := "- [P1] api/x.go:3 — 오류를 삼킨다"
	reqBody, _ := json.Marshal(controllers.SubmitLadoPartReviewRequest{SessionID: "mer-9", Verdict: "changes_requested", Findings: findings})
	body, status, _ = doRequest(t, srv, "POST", path("lado-part-review-1"), string(reqBody))
	got := decodeLadoJSON[controllers.LadoPartReviewResponse](t, body)
	if status != http.StatusOK || got.State != "changes_requested" || got.Round != 1 || got.Attempt != 1 || got.Findings != findings ||
		got.Model != "sonnet" || got.Effort != "medium" || got.Harness != "claude-code" || got.ReviewerSessionID != "mer-9" {
		t.Fatalf("submit = %d %s", status, body)
	}
	if got.WaitMs == nil || *got.WaitMs != 150_000 || got.ReviewMs == nil || *got.ReviewMs != 90_000 {
		t.Fatalf("wait %v, review %v; want 150s and 90s", got.WaitMs, got.ReviewMs)
	}
	if last := fake.calls[len(fake.calls)-1]; last != (controllers.LadoPartReviewSubmitInput{
		ReviewID: "lado-part-review-1", SessionID: "mer-9", Verdict: domain.LadoPartReviewVerdictChangesRequested, Findings: findings,
	}) {
		t.Fatalf("queue got %+v", last)
	}
	body, status, _ = doRequest(t, srv, "POST", path("lado-part-review-1"), `{"sessionId":"mer-9","verdict":"approved","findings":""}`)
	if status != http.StatusConflict || ladoErrorCode(t, body) != "LADO_PART_REVIEW_SUBMIT_REFUSED" {
		t.Fatalf("second verdict = %d %s, want 409", status, body)
	}

	// Without a submitter the route answers 501, like every LADO route.
	plain := newLadoPartReviewServer(t, &controllers.LadoController{})
	if _, status, _ := doRequest(t, plain, "POST", path("lado-part-review-1"), `{"sessionId":"mer-9","verdict":"approved","findings":""}`); status != http.StatusNotImplemented {
		t.Fatalf("without a submitter = %d, want 501", status)
	}
}

// fakePartReviewReader is the store's part review reads.
type fakePartReviewReader struct {
	rows  map[domain.LadoQueueEntryID][]domain.LadoPartReview
	usage map[domain.SessionID]domain.LadoPlanSessionUsage
	read  []domain.SessionID
}

func (f *fakePartReviewReader) LadoPartReviews(_ context.Context, entry domain.LadoQueueEntryID) ([]domain.LadoPartReview, error) {
	return f.rows[entry], nil
}

func (f *fakePartReviewReader) LadoSessionUsage(_ context.Context, id domain.SessionID) (domain.LadoPlanSessionUsage, error) {
	f.read = append(f.read, id)
	return f.usage[id], nil
}

// The parts read shows each part's last review row, with its wait and review
// times and its reviewer session's tokens, and how many rounds the review
// took; a part without a review has neither.
func TestLadoAPI_TaskPartsCarryTheirReviews(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	now := time.Now().UTC().Truncate(time.Second)
	seed := seedLadoQueued(t, store, "mer", 1, now.Add(-time.Hour))
	token := claimLado(t, store, seed.entry, now)
	base := strings.Repeat("a", 40)
	if err := store.StartLadoPartRun(ctx, token, domain.LadoPartRun{
		QueueEntryID: seed.entry, TaskID: seed.task, ProjectID: "mer", PlanRevisionID: "lado-plan-1", RepoDir: "/tmp/mer",
		Branch: "lado/task-1/integration", BaseSHA: base, HeadSHA: base, StartedAt: now,
	}, []domain.LadoTaskPart{
		{PartID: "api", Title: "API", Phase: 1, Steps: []int{1}, AffectedPaths: []string{"api/**"}},
		{PartID: "web", Title: "Web", Position: 1, Phase: 1, Steps: []int{2}, AffectedPaths: []string{"web/**"}},
	}, domain.LadoAuditEvent{At: now, Actor: "lado", Action: "parts.started", SubjectKind: "queue_entry", SubjectID: string(seed.entry)}); err != nil {
		t.Fatalf("start the parts run: %v", err)
	}
	cost := int64(42_000)
	done := now.Add(10 * time.Minute)
	reader := &fakePartReviewReader{
		rows: map[domain.LadoQueueEntryID][]domain.LadoPartReview{seed.entry: {
			{ID: "r1", PartID: "api", Round: 1, Attempt: 1, State: domain.LadoPartReviewChanges, ReviewerSessionID: "mer-5",
				PartDoneAt: now, StartedAt: now.Add(time.Minute), SubmittedAt: now.Add(5 * time.Minute), Findings: "- [P1] api/x.go:1 — fix"},
			{ID: "r2", PartID: "api", Round: 2, Attempt: 1, State: domain.LadoPartReviewCancelled, ReviewerSessionID: "mer-6", PartDoneAt: done},
			{ID: "r3", PartID: "api", Round: 2, Attempt: 2, State: domain.LadoPartReviewApproved, ReviewerSessionID: "mer-7",
				Harness: domain.AgentHarness("claude-code"), Model: "sonnet", Effort: "low",
				PartDoneAt: done, StartedAt: done.Add(2 * time.Minute), SubmittedAt: done.Add(3 * time.Minute)},
		}},
		usage: map[domain.SessionID]domain.LadoPlanSessionUsage{
			"mer-7": {SessionID: "mer-7", InputTokens: 1200, OutputTokens: 300, CostNanos: &cost},
		},
	}
	srv := newLadoPartReviewServer(t, &controllers.LadoController{Queue: ladoqueue.New(ladoqueue.Deps{Store: store}), PartReviews: reader})

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/tasks/"+string(seed.task)+"/parts", "")
	got := decodeLadoJSON[controllers.LadoTaskPartsResponse](t, body)
	if status != http.StatusOK || len(got.Parts) != 2 {
		t.Fatalf("parts = %d %s", status, body)
	}
	api, web := got.Parts[0], got.Parts[1]
	if web.Review != nil || web.ReviewRounds != 0 {
		t.Fatalf("part web = %+v, want no review", web)
	}
	review := api.Review
	if review == nil || api.ReviewRounds != 2 || review.State != "approved" || review.Round != 2 || review.Attempt != 2 ||
		review.Model != "sonnet" || review.Effort != "low" || review.Harness != "claude-code" || review.ReviewerSessionID != "mer-7" ||
		review.Findings != "" {
		t.Fatalf("part api = %s, want its last row r3 after 2 rounds", body)
	}
	if review.WaitMs == nil || *review.WaitMs != 180_000 || review.ReviewMs == nil || *review.ReviewMs != 60_000 {
		t.Fatalf("wait %v, review %v; want 3m and 1m", review.WaitMs, review.ReviewMs)
	}
	if review.InputTokens != 1200 || review.OutputTokens != 300 || review.CostNanos == nil || *review.CostNanos != cost {
		t.Fatalf("tokens = %+v, want the reviewer session's", review)
	}
	if len(reader.read) != 1 || reader.read[0] != "mer-7" {
		t.Fatalf("usage read for %v, want the last row's reviewer alone", reader.read)
	}

	// A row still spawning has no session, no times and no tokens yet.
	reader.rows[seed.entry] = []domain.LadoPartReview{{ID: "r4", PartID: "web", Round: 1, Attempt: 1, State: domain.LadoPartReviewStarting, PartDoneAt: now}}
	reader.read = nil
	body, _, _ = doRequest(t, srv, "GET", "/api/v1/lado/tasks/"+string(seed.task)+"/parts", "")
	got = decodeLadoJSON[controllers.LadoTaskPartsResponse](t, body)
	if w := got.Parts[1]; w.Review == nil || w.Review.State != "starting" || w.ReviewRounds != 1 || w.Review.WaitMs != nil ||
		w.Review.ReviewMs != nil || w.Review.SubmittedAt != nil || w.Review.PartDoneAt == nil || len(reader.read) != 0 {
		t.Fatalf("starting review = %s (usage reads %v)", body, reader.read)
	}
	if !strings.Contains(string(body), `"reviewRounds":0`) || strings.Count(string(body), `"review":`) != 1 {
		t.Fatalf("body %s, want reviewRounds on every part and review only where there is one", body)
	}
}

// The review item's details carry a parts run's part reviews and the
// boundary mark under the keys the record stores; a record without part
// reviews has neither key.
func TestLadoVerifyDetailsCarryPartReviews(t *testing.T) {
	raw, err := json.Marshal(domain.LadoReviewDetails{
		Rounds: 1, RunID: "run-1", Verdict: "approved", Harness: "claude-code", Boundary: true,
		Parts: []domain.LadoPartReviewSummary{
			{Part: "api", Round: 2, State: string(domain.LadoPartReviewApproved), Model: "sonnet", Effort: "low"},
			{Part: "web", Round: 3, State: string(domain.LadoPartReviewHandedOff)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got controllers.LadoVerifyItemDetailsResponse
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := []controllers.LadoVerifyPartReviewResponse{
		{Part: "api", Round: 2, State: "approved", Model: "sonnet", Effort: "low"},
		{Part: "web", Round: 3, State: "handed_off"},
	}
	if !got.Boundary || len(got.Parts) != 2 || got.Parts[0] != want[0] || got.Parts[1] != want[1] || got.Verdict != "approved" {
		t.Fatalf("details = %+v", got)
	}

	raw, err = json.Marshal(domain.LadoReviewDetails{Rounds: 1, RunID: "run-1", Verdict: "approved", Harness: "claude-code"})
	if err != nil {
		t.Fatal(err)
	}
	var plain controllers.LadoVerifyItemDetailsResponse
	if err := json.Unmarshal(raw, &plain); err != nil {
		t.Fatal(err)
	}
	out, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), `"parts"`) || strings.Contains(string(out), `"boundary"`) {
		t.Fatalf("details without part reviews = %s, want no parts or boundary", out)
	}
}
