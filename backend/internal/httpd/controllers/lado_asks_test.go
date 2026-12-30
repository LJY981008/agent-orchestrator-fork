package controllers_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
)

// fakeLadoAsks records what it was asked for.
type fakeLadoAsks struct {
	view   ladoask.View
	counts []ladoask.ProjectCount
	err    error

	listed   domain.ProjectID
	answer   *ladoask.AnswerInput
	resolved []string
}

func (f *fakeLadoAsks) List(_ context.Context, project domain.ProjectID) (ladoask.View, error) {
	f.listed = project
	return f.view, f.err
}

func (f *fakeLadoAsks) Counts(context.Context) ([]ladoask.ProjectCount, error) {
	return f.counts, f.err
}

func (f *fakeLadoAsks) Answer(_ context.Context, in ladoask.AnswerInput) (ladoask.View, error) {
	f.answer = &in
	return f.view, f.err
}

func (f *fakeLadoAsks) Resolve(_ context.Context, project domain.ProjectID, session domain.SessionID, key string) (ladoask.View, error) {
	f.resolved = []string{string(project), string(session), key}
	return f.view, f.err
}

func TestLadoAPI_ListProjectAsks(t *testing.T) {
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.FixedZone("KST", 9*3600))
	utc := at.UTC()
	activity := &domain.ConversationActivity{
		ID: "act-1", TurnID: "turn-1", Sequence: 7, Revision: 2,
		Kind: domain.ActivityKindApproval, Status: domain.ActivityStatusPending,
		Summary: "Run npm test", RequestID: "req-1", CreatedAt: at,
		Detail: []byte(`{"decisions":[{"id":"accept","label":"Allow"}]}`),
	}
	svc := &fakeLadoAsks{view: ladoask.View{
		ProjectID: "proj", LadoMode: true,
		Workers: []ladoask.Worker{{
			SessionID: "w-1", DisplayName: "part api", Harness: domain.AgentHarness("claude-code"), Activity: domain.ActivityState("waiting_input"),
			Live: true, CreatedAt: at, UpdatedAt: at, TaskID: "lado-task-1", Issue: 129,
		}},
		Open: []domain.LadoAsk{
			{Key: "ni:0123456789abcdef", Kind: domain.LadoAskNeedsInput, ProjectID: "proj", SessionID: "w-1", TaskID: "lado-task-1", Issue: 129,
				Question: "Which <b>port</b>?\nRecommendation: 3001, the default", RepeatCount: 2, FirstAskedAt: at, LastAskedAt: at},
			{Key: "chat:req-1", Kind: domain.LadoAskChatApproval, ProjectID: "proj", SessionID: "w-1", Question: "Run npm test\nRecommendation: allow",
				RepeatCount: 1, FirstAskedAt: at, LastAskedAt: at, RequestID: "req-1", Activity: activity},
		},
		Gone: []domain.LadoAsk{{Key: "ni:fedcba9876543210", Kind: domain.LadoAskNeedsInput, ProjectID: "proj", SessionID: "w-2",
			Question: "Still there?\nRecommendation: none", RepeatCount: 1, FirstAskedAt: at, LastAskedAt: at, Gone: true}},
		NonBlocking: []domain.LadoAsk{{Key: "rq:lado-report-question-1", Kind: domain.LadoAskReportQuestion, ProjectID: "proj", SessionID: "w-3",
			TaskID: "lado-task-1", Issue: 191, Question: "Keep port 3001?\n  or 3002\n권장: 3001", RepeatCount: 1, FirstAskedAt: at, LastAskedAt: at}},
		Resolved: []ladoask.Closed{
			{SessionID: "w-1", Key: "ni:1", Kind: domain.LadoAskNeedsInput, Issue: 129, Question: "Q1", Outcome: domain.LadoAskAnswered, Answer: "A1", At: at},
			{SessionID: "w-1", Key: "ni:2", Question: "Q2", By: domain.LadoAskClosedByRelay, At: at},
		},
	}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoAsk: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/projects/proj/asks", "")
	if status != http.StatusOK || svc.listed != "proj" {
		t.Fatalf("GET = %d %s, listed %q", status, body, svc.listed)
	}
	got := decodeLadoJSON[controllers.LadoAskListResponse](t, body)
	want := controllers.LadoAskListResponse{
		ProjectID: "proj", LadoMode: true,
		Workers: []controllers.LadoAskWorkerResponse{{
			SessionID: "w-1", DisplayName: "part api", Harness: "claude-code", Activity: "waiting_input",
			Live: true, CreatedAt: utc, UpdatedAt: utc, TaskID: "lado-task-1", Issue: 129,
		}},
		Open: []controllers.LadoAskResponse{
			{Key: "ni:0123456789abcdef", Kind: "needs_input", ProjectID: "proj", SessionID: "w-1", TaskID: "lado-task-1", Issue: 129,
				Question: "Which <b>port</b>?\nRecommendation: 3001, the default", Recommendation: "3001, the default", RepeatCount: 2, FirstAskedAt: utc, LastAskedAt: utc},
			{Key: "chat:req-1", Kind: "chat_approval", ProjectID: "proj", SessionID: "w-1", Question: "Run npm test\nRecommendation: allow",
				RepeatCount: 1, FirstAskedAt: utc, LastAskedAt: utc, RequestID: "req-1",
				Activity: &controllers.ConversationActivityResponse{
					Kind: "activity", ID: "act-1", TurnID: "turn-1", Sequence: 7, Revision: 2, ActivityKind: "approval", Status: "pending",
					Summary: "Run npm test", RequestID: "req-1", CreatedAt: utc.Format(time.RFC3339),
					Detail: map[string]any{"decisions": []any{map[string]any{"id": "accept", "label": "Allow"}}},
				}},
		},
		Gone: []controllers.LadoAskResponse{{Key: "ni:fedcba9876543210", Kind: "needs_input", ProjectID: "proj", SessionID: "w-2",
			Question: "Still there?\nRecommendation: none", RepeatCount: 1, FirstAskedAt: utc, LastAskedAt: utc, Gone: true}},
		NonBlocking: []controllers.LadoAskResponse{{Key: "rq:lado-report-question-1", Kind: "report_question", ProjectID: "proj", SessionID: "w-3",
			TaskID: "lado-task-1", Issue: 191, Question: "Keep port 3001?\n  or 3002\n권장: 3001", Recommendation: "3001", RepeatCount: 1, FirstAskedAt: utc, LastAskedAt: utc}},
		Resolved: []controllers.LadoAskClosedResponse{
			{SessionID: "w-1", Key: "ni:1", Kind: "needs_input", Issue: 129, Question: "Q1", Outcome: "answered", Answer: "A1", At: utc},
			{SessionID: "w-1", Key: "ni:2", Question: "Q2", By: "relay", At: utc},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("response = %+v\nwant %+v", got, want)
	}

	// A project without LADO mode is an empty list with arrays, not nulls.
	svc.view = ladoask.View{ProjectID: "plain"}
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/projects/plain/asks", "")
	if status != http.StatusOK || !strings.Contains(string(body), `"workers":[]`) || !strings.Contains(string(body), `"open":[]`) ||
		!strings.Contains(string(body), `"gone":[]`) || !strings.Contains(string(body), `"nonBlocking":[]`) || !strings.Contains(string(body), `"resolved":[]`) || !strings.Contains(string(body), `"ladoMode":false`) {
		t.Fatalf("GET = %d %s", status, body)
	}
}

func TestLadoAPI_AskCounts(t *testing.T) {
	svc := &fakeLadoAsks{counts: []ladoask.ProjectCount{{ProjectID: "a", Open: 2, NonBlocking: 3}, {ProjectID: "b", Open: 0}}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoAsk: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/asks/counts", "")
	if status != http.StatusOK {
		t.Fatalf("GET = %d %s", status, body)
	}
	got := decodeLadoJSON[controllers.LadoAskCountsResponse](t, body)
	want := controllers.LadoAskCountsResponse{Projects: []controllers.LadoAskProjectCountResponse{{ProjectID: "a", Open: 2, NonBlocking: 3}, {ProjectID: "b", Open: 0}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %+v", got)
	}
	svc.counts = nil
	if body, _, _ := doRequest(t, srv, "GET", "/api/v1/lado/asks/counts", ""); !strings.Contains(string(body), `"projects":[]`) {
		t.Fatalf("no counts = %s", body)
	}
}

func TestLadoAPI_AnswerAsk(t *testing.T) {
	svc := &fakeLadoAsks{view: ladoask.View{ProjectID: "proj", LadoMode: true}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoAsk: svc})
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/asks/answer",
		`{"projectId":"proj","sessionId":"w-1","key":"ni:0123456789abcdef","text":"Use 3002."}`)
	if status != http.StatusOK || !strings.Contains(string(body), `"projectId":"proj"`) {
		t.Fatalf("POST = %d %s", status, body)
	}
	if want := (ladoask.AnswerInput{ProjectID: "proj", SessionID: "w-1", Key: "ni:0123456789abcdef", Text: "Use 3002."}); !reflect.DeepEqual(*svc.answer, want) {
		t.Fatalf("answer = %+v", *svc.answer)
	}

	svc.answer = nil
	if body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/asks/answer",
		`{"projectId":"proj","sessionId":"w-1","key":"chat:req-2","action":"accept","content":{"name":"x"}}`); status != http.StatusOK {
		t.Fatalf("POST = %d %s", status, body)
	}
	if a := svc.answer; a == nil || a.Action != "accept" || !reflect.DeepEqual(a.Content, map[string]any{"name": "x"}) || a.Text != "" {
		t.Fatalf("answer = %+v", a)
	}

	svc.answer = nil
	if body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/asks/answer", `{"sessionId":"w-1","key":"k","presence":"x"}`); status != http.StatusBadRequest || svc.answer != nil {
		t.Fatalf("unknown field = %d %s", status, body)
	}
	if body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/asks/answer",
		`{"sessionId":"w-1","key":"k","text":"`+strings.Repeat("a", 70<<10)+`"}`); status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large = %d %s", status, body)
	}
}

func TestLadoAPI_AskErrors(t *testing.T) {
	delivery := apierr.New(apierr.KindUnavailable, domain.LadoAskDeliveryFailed, "The answer did not reach the worker: closed", map[string]any{"sessionId": "w-1"})
	delivery.Cause = errors.New("closed")
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"not open":        {apierr.NotFound(domain.LadoAskNotOpen, "no"), http.StatusNotFound, domain.LadoAskNotOpen},
		"worker gone":     {apierr.Conflict(domain.LadoAskWorkerGone, "gone", map[string]any{"issue": 129}), http.StatusConflict, domain.LadoAskWorkerGone},
		"invalid":         {apierr.Invalid(domain.LadoAskInvalid, "bad", nil), http.StatusBadRequest, domain.LadoAskInvalid},
		"delivery failed": {errors.Errorf("answer: %w", delivery), http.StatusBadGateway, domain.LadoAskDeliveryFailed},
		"other":           {errors.New("disk"), http.StatusInternalServerError, "INTERNAL_ERROR"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := newLadoTestServer(t, httpd.APIDeps{LadoAsk: &fakeLadoAsks{err: tc.err}})
			for _, path := range []string{"/api/v1/lado/asks/answer", "/api/v1/lado/asks/resolve"} {
				body, status, _ := doRequest(t, srv, "POST", path, `{"projectId":"proj","sessionId":"w-1","key":"k"}`)
				if status != tc.status || !strings.Contains(string(body), `"code":"`+tc.code+`"`) {
					t.Fatalf("POST %s = %d %s", path, status, body)
				}
			}
		})
	}
}

func TestLadoAPI_ResolveAsk(t *testing.T) {
	svc := &fakeLadoAsks{view: ladoask.View{ProjectID: "proj", LadoMode: true}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoAsk: svc})
	body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/asks/resolve", `{"projectId":"proj","sessionId":"w-2","key":"ni:fedcba9876543210"}`)
	if status != http.StatusOK || !reflect.DeepEqual(svc.resolved, []string{"proj", "w-2", "ni:fedcba9876543210"}) {
		t.Fatalf("POST = %d %s, resolved %v", status, body, svc.resolved)
	}
	if body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/asks/resolve", `{"projectId":"proj","sessionId":"w-2","key":"k","text":"x"}`); status != http.StatusBadRequest {
		t.Fatalf("resolve with text = %d %s", status, body)
	}
}

func TestLadoAPI_AsksNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, req := range [][2]string{
		{"GET", "/api/v1/lado/projects/proj/asks"}, {"GET", "/api/v1/lado/asks/counts"},
		{"POST", "/api/v1/lado/asks/answer"}, {"POST", "/api/v1/lado/asks/resolve"},
	} {
		if body, status, _ := doRequest(t, srv, req[0], req[1], `{}`); status != http.StatusNotImplemented {
			t.Fatalf("%s %s = %d %s", req[0], req[1], status, body)
		}
	}
}
