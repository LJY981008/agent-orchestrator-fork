package controllers_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoturn"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var myTurnAt = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

type emptyLadoAsks struct{}

func (emptyLadoAsks) List(_ context.Context, project domain.ProjectID) (ladoask.View, error) {
	return ladoask.View{ProjectID: project, LadoMode: true}, nil
}

func newLadoMyTurnServer(t *testing.T, tasks *fakeLadoTaskService) (*httptest.Server, *sqlite.Store, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := sqlite.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for _, id := range []string{"lado", "other", "plain"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: id, Path: "/tmp/" + id, DisplayName: strings.ToUpper(id), RegisteredAt: myTurnAt}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []domain.ProjectID{"lado", "other"} {
		if _, err := store.SetLadoMode(ctx, id, true, myTurnAt); err != nil {
			t.Fatal(err)
		}
	}
	svc := ladoturn.New(ladoturn.Deps{Store: store, Tasks: tasks, Asks: emptyLadoAsks{}, Now: func() time.Time { return myTurnAt }})
	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		(&controllers.LadoController{Tasks: tasks, Turns: svc}).Register(r)
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv, store, dir
}

func countLadoMyTurnAudit(t *testing.T, dir string) int {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, domain.LadoAuditMyTurnHandled).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLadoMyTurnHandledValidatesAndRecordsOnce(t *testing.T) {
	ctx := context.Background()
	srv, store, dir := newLadoMyTurnServer(t, &fakeLadoTaskService{})
	for _, answer := range []domain.LadoAskAnswer{
		{ID: domain.LadoAskAnswerIDPrefix + "1", ProjectID: "lado", SessionID: "worker-1", AskKey: "ni:1", Kind: domain.LadoAskNeedsInput, Outcome: domain.LadoAskAnswered, Answer: "yes", CreatedAt: myTurnAt},
		{ID: domain.LadoAskAnswerIDPrefix + "2", ProjectID: "other", SessionID: "worker-9", AskKey: "ni:9", Kind: domain.LadoAskNeedsInput, Outcome: domain.LadoAskAnswered, Answer: "yes", CreatedAt: myTurnAt},
	} {
		if err := store.AddLadoAskAnswer(ctx, answer, domain.LadoAuditEvent{At: myTurnAt, Actor: "api", Action: "ask.answered", SubjectKind: "ask_answer", SubjectID: answer.ID}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := store.EnsureLadoDBChangeRun(ctx, domain.LadoDBChangeRun{
		ProjectID: "lado", ExecutionSessionID: "worker-2", TaskID: "lado-task-2", PRURL: "https://github.com/acme/demo/pull/2",
		HeadSHA: strings.Repeat("a", 40), Kind: domain.LadoDBChangeRunPreMerge, Trigger: domain.LadoDBChangeTriggerApproval,
		State: domain.LadoDBChangeRunAwaitingHuman, CreatedAt: myTurnAt,
	}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/lado/my-turn/handled"
	for name, tc := range map[string]struct {
		body   string
		status int
		code   string
	}{
		"unknown kind":        {`{"projectId":"lado","kind":"later","ref":"x"}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"merge":               {`{"projectId":"lado","kind":"merge","ref":"worker-2"}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"attention":           {`{"projectId":"lado","kind":"attention","ref":"lado-task-2"}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"not a LADO project":  {`{"projectId":"plain","kind":"db_change","ref":"worker-2"}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"ref over limit":      {`{"projectId":"lado","kind":"db_change","ref":"` + strings.Repeat("r", 201) + `"}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"empty ref":           {`{"projectId":"lado","kind":"db_change","ref":""}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"ask without session": {`{"projectId":"lado","kind":"ask","ref":"ni:1"}`, http.StatusBadRequest, domain.LadoMyTurnInvalid},
		"missing record":      {`{"projectId":"lado","kind":"integration_approval","ref":"worker-2"}`, http.StatusNotFound, domain.LadoMyTurnNotFound},
		"other project's":     {`{"projectId":"lado","kind":"ask","ref":"ni:9","sessionId":"worker-9"}`, http.StatusNotFound, domain.LadoMyTurnNotFound},
		"missing plan":        {`{"projectId":"lado","kind":"plan_approval","ref":"rev-1"}`, http.StatusNotFound, domain.LadoMyTurnNotFound},
	} {
		body, status, _ := doRequest(t, srv, http.MethodPost, path, tc.body)
		if status != tc.status || ladoErrorCode(t, body) != tc.code {
			t.Fatalf("%s: %d %s, want %d %s", name, status, body, tc.status, tc.code)
		}
	}
	if n := countLadoMyTurnAudit(t, dir); n != 0 {
		t.Fatalf("refused requests wrote %d audit events", n)
	}
	for _, body := range []string{
		`{"projectId":"lado","kind":"ask","ref":"ni:1","sessionId":"worker-1"}`,
		`{"projectId":"lado","kind":"ask","ref":"ni:1","sessionId":"worker-1"}`,
		`{"projectId":"lado","kind":"db_change","ref":"worker-2"}`,
	} {
		if resp, status, _ := doRequest(t, srv, http.MethodPost, path, body); status != http.StatusNoContent {
			t.Fatalf("handled %s = %d %s", body, status, resp)
		}
	}
	if n := countLadoMyTurnAudit(t, dir); n != 2 {
		t.Fatalf("audit events = %d, want one per decision", n)
	}
	event, ok, err := store.LatestLadoAuditEvent(ctx, "ask_answer", domain.LadoAskAnswerIDPrefix+"1")
	if err != nil || !ok || event.Action != domain.LadoAuditMyTurnHandled || event.Actor != "api" || string(event.Payload) != `{"projectId":"lado"}` {
		t.Fatalf("ask audit = %+v, %v, %v", event, ok, err)
	}
}

func TestLadoMyTurnListsAndTaskListAgreeOnTurn(t *testing.T) {
	task := sampleLadoTask()
	task.ProjectID = "lado"
	task.Plan.Latest = domain.LadoPlanRevision{ID: "rev-1", TaskID: task.ID, CreatedAt: myTurnAt.Add(-time.Hour)}
	srv, _, _ := newLadoMyTurnServer(t, &fakeLadoTaskService{task: task})

	body, status, _ := doRequest(t, srv, http.MethodGet, "/api/v1/lado/my-turn", "")
	if status != http.StatusOK {
		t.Fatalf("my-turn = %d %s", status, body)
	}
	list := decodeLadoJSON[controllers.LadoMyTurnResponse](t, body)
	if len(list.Items) != 2 || len(list.FailedProjects) != 0 {
		t.Fatalf("my-turn = %s, want the plan approval of both LADO projects", body)
	}
	item := list.Items[0]
	if item.ID != "plan_approval:lado:rev-1" && item.ID != "plan_approval:other:rev-1" ||
		item.Turn.Owner != "developer" || item.Turn.Unblock != "approve_plan" || item.Issue != 12 || item.Title != "Add login" || !item.Blocking {
		t.Fatalf("item = %+v", item)
	}

	body, status, _ = doRequest(t, srv, http.MethodGet, "/api/v1/lado/tasks?projectId=lado", "")
	if status != http.StatusOK {
		t.Fatalf("tasks = %d %s", status, body)
	}
	tasks := decodeLadoJSON[controllers.LadoTaskListResponse](t, body)
	if len(tasks.Tasks) != 1 || tasks.Tasks[0].Turn == nil || *tasks.Tasks[0].Turn != item.Turn {
		t.Fatalf("task list turn = %+v, my-turn turn %+v", tasks.Tasks, item.Turn)
	}
}
