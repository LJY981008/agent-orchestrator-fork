package controllers_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladousage"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// newLadoCompletionServer serves the completion routes over the real task
// and usage services on store, with presence verified as the desktop app
// signs it, or no presence verifier at all.
func newLadoCompletionServer(t *testing.T, store *sqlite.Store, presence bool) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	deps := httpd.APIDeps{
		LadoTasks: ladotask.New(ladotask.Deps{Store: store, Projects: store, Log: log}),
		LadoUsage: ladousage.New(ladousage.Deps{Store: store, Log: log}),
	}
	if presence {
		deps.LadoPresence = presenceVerifier()
	}
	return newLadoTestServer(t, deps)
}

// The settings read with their observation period, and every change needs
// the desktop app's presence: none, or a body the proof does not sign, is
// refused; settings out of range or incomplete are refused before that; the
// same settings need nothing; a signed change applies and moves modeSince.
func TestLadoAPI_CompletionSettings(t *testing.T) {
	store := sqlitetest.MustOpen(t)
	srv := newLadoCompletionServer(t, store, true)

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/completion-settings", "")
	got := decodeLadoJSON[controllers.LadoCompletionSettingsResponse](t, body)
	if status != http.StatusOK || got.Mode != "observe" || got.Parts || got.MaxChecks != 5 || got.ModeSince.IsZero() ||
		got.ObservationEndsAt == nil || !got.ObservationEndsAt.Equal(got.ModeSince.Add(domain.LadoCompletionObservation)) || got.ObservationDue {
		t.Fatalf("default settings = %d %s", status, body)
	}
	since := got.ModeSince

	enforce := `{"mode":"enforce","parts":false,"maxChecks":5}`
	if body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/completion-settings", enforce); status != http.StatusForbidden {
		t.Fatalf("change without presence = %d %s, want 403", status, body)
	}
	if _, status := signedRequest(t, srv, "PUT", "/api/v1/lado/completion-settings", `{"mode":"off","parts":false,"maxChecks":5}`, enforce); status != http.StatusForbidden {
		t.Fatalf("change the proof does not sign = %d, want 403", status)
	}
	for _, bad := range []string{`{"mode":"enforce","parts":false,"maxChecks":11}`, `{"mode":"enforce","parts":false,"maxChecks":0}`,
		`{"mode":"sometimes","parts":false,"maxChecks":5}`, `{"mode":"enforce","maxChecks":5}`} {
		body, status := signedRequest(t, srv, "PUT", "/api/v1/lado/completion-settings", bad, bad)
		if status != http.StatusBadRequest || ladoErrorCode(t, body) != ladotask.CodeCompletionSettingsInvalid {
			t.Fatalf("settings %s = %d %s, want 400 %s", bad, status, body, ladotask.CodeCompletionSettingsInvalid)
		}
	}
	same := `{"mode":"observe","parts":false,"maxChecks":5}`
	if body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/completion-settings", same); status != http.StatusOK ||
		!decodeLadoJSON[controllers.LadoCompletionSettingsResponse](t, body).ModeSince.Equal(since) {
		t.Fatalf("the same settings = %d %s, want 200 unchanged", status, body)
	}

	body, status = signedRequest(t, srv, "PUT", "/api/v1/lado/completion-settings", enforce, enforce)
	got = decodeLadoJSON[controllers.LadoCompletionSettingsResponse](t, body)
	if status != http.StatusOK || got.Mode != "enforce" || got.ModeSince.Before(since) || got.ObservationEndsAt != nil || got.ObservationDue {
		t.Fatalf("signed change = %d %s", status, body)
	}
	body, _, _ = doRequest(t, srv, "GET", "/api/v1/lado/completion-settings", "")
	if decodeLadoJSON[controllers.LadoCompletionSettingsResponse](t, body).Mode != "enforce" {
		t.Fatalf("settings after the change = %s", body)
	}
}

// Without the desktop app's presence verifier no change goes through.
func TestLadoAPI_CompletionSettingsNeedThePresenceVerifier(t *testing.T) {
	store := sqlitetest.MustOpen(t)
	srv := newLadoCompletionServer(t, store, false)
	body, status, _ := doRequest(t, srv, "PUT", "/api/v1/lado/completion-settings", `{"mode":"off","parts":false,"maxChecks":5}`)
	if status != http.StatusForbidden {
		t.Fatalf("change without a verifier = %d %s, want 403", status, body)
	}
	settings, err := store.LadoCompletionSettings(context.Background())
	if err != nil || settings.Mode != domain.LadoCompletionObserve {
		t.Fatalf("settings = %+v, %v; want observe", settings, err)
	}
}

// completionSeed is a single run of task lado-task-1 with one completion
// check of its done report.
type completionSeed struct {
	task   domain.LadoTaskID
	worker domain.SessionID
	check  domain.LadoCompletionCheckID
}

func seedLadoCompletionCheck(t *testing.T, store *sqlite.Store, mode domain.LadoCompletionMode, now time.Time) completionSeed {
	t.Helper()
	ctx := context.Background()
	seed := seedLadoQueued(t, store, "mer", 1, now.Add(-time.Hour))
	worker := runLado(t, store, "mer", seed, now.Add(-30*time.Minute), domain.LadoExecution{})
	check, err := domain.NewLadoCompletionCheck(domain.LadoCompletionCheckInput{
		ID: "lado-completion-1", TaskID: seed.task, ExecutionSessionID: worker,
		ReportID: "report-1", ReportedAt: now.Add(-10 * time.Minute), Mode: mode, Role: domain.LadoRoleSingle,
		Plan:  domain.LadoPlan{Steps: []string{"write the route", "test it"}, TestCommands: []string{"go test ./..."}},
		Heads: map[string]string{"": strings.Repeat("a", 40)}, Dirty: []string{"notes.txt"}, Now: now.Add(-10 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, created, err := store.CreateLadoCompletionCheck(ctx, check); err != nil || !created {
		t.Fatalf("create the check = %v, %v", created, err)
	}
	return completionSeed{task: seed.task, worker: worker, check: check.ID}
}

// A task's checks read as the routes show them; a verdict from a session
// that is not the check's judge is refused; only an escalated or incomplete
// enforce check is accepted, and only with presence; a rating needs a known
// value and a judged check.
func TestLadoAPI_CompletionChecks(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	srv := newLadoCompletionServer(t, store, true)
	now := time.Now().UTC().Truncate(time.Second)
	seed := seedLadoCompletionCheck(t, store, domain.LadoCompletionEnforce, now)
	checkPath := "/api/v1/lado/completion-checks/" + string(seed.check)

	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/tasks/"+string(seed.task)+"/completion-checks", "")
	list := decodeLadoJSON[controllers.LadoCompletionCheckListResponse](t, body)
	if status != http.StatusOK || len(list.Checks) != 1 {
		t.Fatalf("checks = %d %s", status, body)
	}
	got := list.Checks[0]
	if got.ID != string(seed.check) || got.TaskID != string(seed.task) || got.ExecutionSessionID != string(seed.worker) ||
		got.Mode != "enforce" || got.Role != "single" || got.State != "waiting" || got.Result != "" ||
		len(got.Heads) != 1 || got.Heads[0] != (controllers.LadoCompletionHeadResponse{SHA: strings.Repeat("a", 40)}) ||
		!slices.Equal(got.Dirty, []string{"notes.txt"}) || len(got.Conditions) != 4 || got.Conditions[0].ID != "W1" ||
		got.Conditions[0].Kind != "commit" || got.Conditions[3].ID != "T1" || got.Missing == nil || got.JudgeSessions == nil ||
		got.StartedAt != nil || got.JudgedAt != nil {
		t.Fatalf("check = %+v", got)
	}
	if body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/tasks/lado-task-9/completion-checks", ""); status != http.StatusNotFound {
		t.Fatalf("checks of an unknown task = %d %s, want 404", status, body)
	}

	// The worker itself cannot hand in the verdict on its own work.
	if _, err := store.StartLadoCompletionJudge(ctx, seed.check, 0, "judge-model", "high", now.Add(-5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	verdict := `{"sessionId":"` + string(seed.worker) + `","content":"{\"result\":\"complete\",\"summary\":\"all done\",\"missing\":[]}"}`
	body, status, _ = doRequest(t, srv, "POST", checkPath+"/verdict", verdict)
	if status != http.StatusConflict || ladoErrorCode(t, body) != ladotask.CodeCompletionSubmitRefused {
		t.Fatalf("verdict from the worker = %d %s, want 409 %s", status, body, ladotask.CodeCompletionSubmitRefused)
	}
	if body, status, _ := doRequest(t, srv, "POST", "/api/v1/lado/completion-checks/lado-completion-9/verdict", verdict); status != http.StatusNotFound ||
		ladoErrorCode(t, body) != ladotask.CodeCompletionCheckNotFound {
		t.Fatalf("verdict on an unknown check = %d %s, want 404", status, body)
	}

	// A judging check is not accepted, presence or not.
	body, status = signedRequest(t, srv, "POST", checkPath+"/accept", "{}", "{}")
	if status != http.StatusConflict || ladoErrorCode(t, body) != ladotask.CodeCompletionAcceptRefused {
		t.Fatalf("accept a judging check = %d %s, want 409 %s", status, body, ladotask.CodeCompletionAcceptRefused)
	}
	if ok, err := store.SetLadoCompletionCheckState(ctx, seed.check, domain.LadoCompletionJudging, domain.LadoCompletionEscalated,
		domain.LadoCompletionJudgeFailedEscalation, now.Add(-time.Minute)); err != nil || !ok {
		t.Fatalf("escalate = %v, %v", ok, err)
	}
	if body, status, _ := doRequest(t, srv, "POST", checkPath+"/accept", "{}"); status != http.StatusForbidden {
		t.Fatalf("accept without presence = %d %s, want 403", status, body)
	}
	if _, status := signedRequest(t, srv, "POST", "/api/v1/lado/completion-checks/lado-completion-other/accept", "{}", "{}"); status != http.StatusNotFound {
		t.Fatalf("accept an unknown check = %d, want 404", status)
	}
	body, status = signedRequest(t, srv, "POST", checkPath+"/accept", "{}", "{}")
	accepted := decodeLadoJSON[controllers.LadoCompletionCheckResponse](t, body)
	if status != http.StatusOK || accepted.State != "accepted" || accepted.Escalation != "judge_failed" || accepted.JudgeModel != "judge-model" ||
		accepted.Attempts != 1 || accepted.StartedAt == nil || accepted.JudgedAt == nil || accepted.JudgeMs != (4*time.Minute).Milliseconds() {
		t.Fatalf("accept = %d %s", status, body)
	}

	if body, status, _ := doRequest(t, srv, "POST", checkPath+"/rating", `{"rating":"maybe"}`); status != http.StatusBadRequest {
		t.Fatalf("rating maybe = %d %s, want 400", status, body)
	}
	if body, status, _ := doRequest(t, srv, "POST", checkPath+"/rating", `{"rating":"agree"}`); status != http.StatusConflict {
		t.Fatalf("rating a check without a verdict = %d %s, want 409", status, body)
	}

	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/completion-stats?since="+now.Add(-time.Hour).Format(time.RFC3339), "")
	stats := decodeLadoJSON[controllers.LadoCompletionStatsResponse](t, body)
	if status != http.StatusOK || stats.Checks != 1 || stats.Judged != 0 || len(stats.ByState) != len(domain.LadoCompletionStates) ||
		stats.ByState[len(stats.ByState)-1] != (controllers.LadoCompletionStateCountResponse{State: "accepted", Count: 1}) {
		t.Fatalf("stats = %d %s", status, body)
	}
	if body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/completion-stats?since=yesterday", ""); status != http.StatusBadRequest {
		t.Fatalf("stats since yesterday = %d %s, want 400", status, body)
	}
	// Without since, the stats start at the settings' modeSince, which the
	// migration set when the store opened, after the check.
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/completion-stats", "")
	settings, err := store.LadoCompletionSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stats := decodeLadoJSON[controllers.LadoCompletionStatsResponse](t, body); status != http.StatusOK || !stats.Since.Equal(settings.ModeSince) {
		t.Fatalf("stats since modeSince = %d %s, want since %s", status, body, settings.ModeSince)
	}
}

// Without the completion services every route answers 501.
func TestLadoAPI_CompletionNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{LadoTasks: &fakeLadoTaskService{}})
	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/v1/lado/completion-settings", ""},
		{"PUT", "/api/v1/lado/completion-settings", `{"mode":"off","parts":false,"maxChecks":5}`},
		{"GET", "/api/v1/lado/completion-stats", ""},
		{"GET", "/api/v1/lado/tasks/lado-task-1/completion-checks", ""},
		{"POST", "/api/v1/lado/completion-checks/lado-completion-1/verdict", `{"sessionId":"s","content":"{}"}`},
		{"POST", "/api/v1/lado/completion-checks/lado-completion-1/accept", "{}"},
		{"POST", "/api/v1/lado/completion-checks/lado-completion-1/rating", `{"rating":"agree"}`},
	} {
		if body, status, _ := doRequest(t, srv, route.method, route.path, route.body); status != http.StatusNotImplemented {
			t.Fatalf("%s %s = %d %s, want 501", route.method, route.path, status, body)
		}
	}
}

// ladoEnum is the enum tag of field name of the DTO v.
func ladoEnum(t *testing.T, v any, name string) []string {
	t.Helper()
	field, ok := reflect.TypeOf(v).FieldByName(name)
	if !ok {
		t.Fatalf("%T has no field %s", v, name)
	}
	return strings.Split(field.Tag.Get("enum"), ",")
}

func requireLadoEnum[T ~string](t *testing.T, v any, name string, want ...T) {
	t.Helper()
	enum := ladoEnum(t, v, name)
	for _, value := range want {
		if !slices.Contains(enum, string(value)) {
			t.Errorf("%T.%s enum %v lacks %q", v, name, enum, value)
		}
	}
}

// The fixed enums of the API, and so of schema.ts, name every value the
// completion checks add (#122).
func TestLadoAPI_CompletionEnums(t *testing.T) {
	requireLadoEnum(t, controllers.LadoCompletionSettingsResponse{}, "Mode", domain.LadoCompletionModes...)
	requireLadoEnum(t, controllers.LadoCompletionCheckResponse{}, "State", domain.LadoCompletionStates...)
	requireLadoEnum(t, controllers.LadoCompletionCheckResponse{}, "Escalation", domain.LadoCompletionEscalations...)
	requireLadoEnum(t, controllers.LadoCompletionStateCountResponse{}, "State", domain.LadoCompletionStates...)
	requireLadoEnum(t, controllers.LadoCompletionConditionResponse{}, "Kind", domain.LadoCompletionConditionCommit,
		domain.LadoCompletionConditionStep, domain.LadoCompletionConditionAcceptance, domain.LadoCompletionConditionTest)
	requireLadoEnum(t, controllers.LadoTaskPartResponse{}, "WaitingReason", domain.LadoWaitingCompletionCheck, domain.LadoWaitingCompletionEscalated)
	requireLadoEnum(t, controllers.LadoVerifyItemResponse{}, "Kind", domain.LadoVerifyCompletion)
	codes := []string{domain.LadoCodeCompletionPending, domain.LadoCodeCompletionIncomplete, domain.LadoCodeCompletionStale,
		domain.LadoCodeCompletionEscalated, domain.LadoCodeCompletionReleased}
	requireLadoEnum(t, controllers.LadoVerifyItemResponse{}, "Code", codes...)
	requireLadoEnum(t, controllers.LadoVerificationResponse{}, "Reason", codes[:4]...)
	requireLadoEnum(t, controllers.LadoTaskResponse{}, "StateReason", codes[:4]...)
	requireLadoEnum(t, controllers.LadoVerifyItemDetailsResponse{}, "Escalation", domain.LadoCompletionEscalations...)
	requireLadoEnum(t, controllers.LadoAlertResponse{}, "Kind", domain.LadoAlertKinds...)
	requireLadoEnum(t, controllers.LadoSessionUsageResponse{}, "Role", domain.LadoUsageSessionRoles...)
	requireLadoEnum(t, controllers.LadoProjectStageAgentResponse{}, "Stage", domain.LadoStages...)
	requireLadoEnum(t, controllers.LadoStageResolvedResponse{}, "Source", domain.LadoStageSources...)
}

// Every stage, the completion judge's included, has its field in a scope's
// stage settings, so a PUT with every stage reads them all.
func TestLadoAPI_CompletionStageAgentField(t *testing.T) {
	fields := reflect.TypeOf(controllers.LadoStageAgentsByStage{})
	for _, stage := range domain.LadoStages {
		found := false
		for i := range fields.NumField() {
			if strings.Split(fields.Field(i).Tag.Get("json"), ",")[0] == string(stage) {
				found = true
			}
		}
		if !found {
			t.Errorf("LadoStageAgentsByStage has no field for stage %s", stage)
		}
	}
}
