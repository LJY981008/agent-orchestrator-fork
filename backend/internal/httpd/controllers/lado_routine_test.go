package controllers_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

const (
	ladoRoutineURL       = "/api/v1/lado/projects/lado/routine"
	ladoAutoApprovalsURL = "/api/v1/lado/projects/lado/auto-approvals"
)

// fakeLadoRoutineStore keeps one project's routine settings in memory, the
// way the store does: the default when never set, a put only against the
// expected sha256, a nonce used once.
type fakeLadoRoutineStore struct {
	mu        sync.Mutex
	settings  map[domain.ProjectID]domain.LadoRoutineSettings
	nonces    map[string]bool
	audits    []domain.LadoAuditEvent
	puts      int
	records   []domain.LadoAutoApproval
	listArgs  []string
	putErr    error
	getErr    error
	raceAfter *domain.LadoRoutineSettings // stored by another writer before the put
}

func newFakeLadoRoutineStore() *fakeLadoRoutineStore {
	return &fakeLadoRoutineStore{settings: map[domain.ProjectID]domain.LadoRoutineSettings{}, nonces: map[string]bool{}}
}

func (s *fakeLadoRoutineStore) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	if id != "lado" {
		return domain.ProjectRecord{}, false, nil
	}
	return domain.ProjectRecord{ID: "lado", Path: "/tmp/lado"}, true, nil
}

func (s *fakeLadoRoutineStore) GetLadoRoutineSettings(_ context.Context, project domain.ProjectID) (domain.LadoRoutineSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.getErr != nil {
		return domain.LadoRoutineSettings{}, s.getErr
	}
	return s.settings[project].Normalized(), nil
}

func (s *fakeLadoRoutineStore) PutLadoRoutineSettings(_ context.Context, project domain.ProjectID, next domain.LadoRoutineSettings,
	base string, proof *domain.LadoPresenceProof, audit domain.LadoAuditEvent,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.putErr != nil {
		return false, s.putErr
	}
	if s.raceAfter != nil {
		s.settings[project] = *s.raceAfter
		s.raceAfter = nil
	}
	if !strings.EqualFold(s.settings[project].SHA256(), base) {
		return false, domain.ErrLadoRoutineSettingsChanged
	}
	if proof != nil {
		if s.nonces[proof.Nonce] {
			return false, domain.ErrLadoPresenceReplayed
		}
		s.nonces[proof.Nonce] = true
	}
	s.puts++
	s.settings[project] = next
	s.audits = append(s.audits, audit)
	return true, nil
}

func (s *fakeLadoRoutineStore) ListLadoAutoApprovals(_ context.Context, project domain.ProjectID, session domain.SessionID, limit int) ([]domain.LadoAutoApproval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listArgs = append(s.listArgs, fmt.Sprintf("%s|%s|%d", project, session, limit))
	var out []domain.LadoAutoApproval
	for _, record := range s.records {
		if record.ProjectID == project && (session == "" || record.SessionID == session) {
			out = append(out, record)
		}
	}
	return out, nil
}

func (s *fakeLadoRoutineStore) stored() domain.LadoRoutineSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings["lado"].Normalized()
}

// newLadoRoutineServer serves the routine routes over store, with the
// desktop app's presence verifier when presence is true.
func newLadoRoutineServer(t *testing.T, store controllers.LadoRoutineStore, presence bool) *httptest.Server {
	t.Helper()
	c := &controllers.LadoRoutineController{Store: store}
	if presence {
		c.Presence = presenceVerifier()
	}
	r := chi.NewRouter()
	r.Route("/api/v1", c.Register)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func routineBody(t *testing.T, disabled bool, extra []string, base string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"disabled": disabled, "extraCommands": extra, "baseSha256": base})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// okBody returns a check that a response answered 200 and gives its body,
// for okBody(t)(request(...)).
func okBody(t *testing.T) func(body []byte, status int) []byte {
	t.Helper()
	return func(body []byte, status int) []byte {
		t.Helper()
		if status != http.StatusOK {
			t.Fatalf("status = %d, body %s", status, body)
		}
		return body
	}
}

func decodeLadoRoutine(t *testing.T, body []byte) controllers.LadoRoutineSettingsResponse {
	t.Helper()
	return decodeLadoJSON[controllers.LadoRoutineSettingsResponse](t, body)
}

func wantLadoError(t *testing.T, body []byte, status, wantStatus int, wantCode string) envelope.APIError {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("status = %d, want %d, body %s", status, wantStatus, body)
	}
	apiErr := decodeLadoJSON[envelope.APIError](t, body)
	if apiErr.Code != wantCode {
		t.Fatalf("code = %q, want %q (body %s)", apiErr.Code, wantCode, body)
	}
	return apiErr
}

var defaultRoutineSHA = domain.LadoRoutineSettings{}.SHA256()

func TestLadoRoutine_GetReturnsTheDefault(t *testing.T) {
	srv := newLadoRoutineServer(t, newFakeLadoRoutineStore(), true)
	resp := decodeLadoRoutine(t, okBody(t)(ladoHeaderRequestOK(t, srv, http.MethodGet, ladoRoutineURL, "")))
	if resp.ProjectID != "lado" || resp.Disabled || resp.ExtraCommands == nil || len(resp.ExtraCommands) != 0 {
		t.Fatalf("default = %+v, want on with no extra commands", resp)
	}
	if resp.Sha256 != defaultRoutineSHA || resp.MaxExtraCommands != domain.LadoRoutineMaxExtraCommands {
		t.Fatalf("sha256 = %q max = %d, want %q %d", resp.Sha256, resp.MaxExtraCommands, defaultRoutineSHA, domain.LadoRoutineMaxExtraCommands)
	}
}

func TestLadoRoutine_UnknownProjectIs404(t *testing.T) {
	srv := newLadoRoutineServer(t, newFakeLadoRoutineStore(), true)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/lado/projects/nope/routine", ""},
		{http.MethodPut, "/api/v1/lado/projects/nope/routine", routineBody(t, true, []string{}, defaultRoutineSHA)},
		{http.MethodGet, "/api/v1/lado/projects/nope/auto-approvals", ""},
	} {
		body, status := ladoHeaderRequest(t, srv, tc.method, tc.path, tc.body, nil)
		wantLadoError(t, body, status, http.StatusNotFound, "PROJECT_NOT_FOUND")
	}
}

func TestLadoRoutine_NarrowingNeedsNoPresence(t *testing.T) {
	store := newFakeLadoRoutineStore()
	store.settings["lado"] = domain.LadoRoutineSettings{ExtraCommands: []string{"npm run e2e", "make check"}}
	// No presence verifier at all: a narrowing change still goes through.
	srv := newLadoRoutineServer(t, store, false)
	base := store.stored().SHA256()

	// Removing a command narrows.)
	resp := decodeLadoRoutine(t, okBody(t)(ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, false, []string{"make check"}, base), nil)))
	if resp.Disabled || len(resp.ExtraCommands) != 1 || resp.ExtraCommands[0] != "make check" {
		t.Fatalf("after removing = %+v", resp)
	}
	// Turning it off narrows, even while adding a command: nothing runs
	// without a question while it is off.)
	resp = decodeLadoRoutine(t, okBody(t)(ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, true, []string{"make check", "npm run e2e"}, resp.Sha256), nil)))
	if !resp.Disabled || len(resp.ExtraCommands) != 2 {
		t.Fatalf("after turning off = %+v", resp)
	}
	if got := store.stored(); !got.Disabled || got.SHA256() != resp.Sha256 {
		t.Fatalf("stored = %+v (sha %s), response sha %s", got, got.SHA256(), resp.Sha256)
	}
	if len(store.nonces) != 0 {
		t.Fatalf("a narrowing change used a presence proof: %v", store.nonces)
	}
	if len(store.audits) != 2 {
		t.Fatalf("audits = %d, want 2", len(store.audits))
	}
	audit := store.audits[1]
	if audit.Action != domain.LadoAuditRoutineSettingsChanged || audit.SubjectKind != "project" || audit.SubjectID != "lado" || audit.Actor != "human" {
		t.Fatalf("audit = %+v", audit)
	}
	var payload map[string]any
	if err := json.Unmarshal(audit.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["widens"] != false || payload["sha256"] != resp.Sha256 || payload["proof"] != nil {
		t.Fatalf("audit payload = %v", payload)
	}
}

func TestLadoRoutine_WideningNeedsPresence(t *testing.T) {
	store := newFakeLadoRoutineStore()
	srv := newLadoRoutineServer(t, store, true)
	adding := routineBody(t, false, []string{"npm run e2e"}, defaultRoutineSHA)

	// Adding a command without the desktop app's proof is refused.
	body, status := ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL, adding, nil)
	wantLadoError(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	if store.puts != 0 || len(store.audits) != 0 {
		t.Fatalf("a refused change was stored: puts %d audits %d", store.puts, len(store.audits))
	}

	// With it, the change is stored and audited with the proof's nonce.)
	resp := decodeLadoRoutine(t, okBody(t)(signedWithNonce(t, srv, http.MethodPut, ladoRoutineURL, adding, 'r')))
	if len(resp.ExtraCommands) != 1 || resp.ExtraCommands[0] != "npm run e2e" {
		t.Fatalf("after adding = %+v", resp)
	}
	if len(store.audits) != 1 {
		t.Fatalf("audits = %d, want 1", len(store.audits))
	}
	var payload map[string]any
	if err := json.Unmarshal(store.audits[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["widens"] != true || payload["proof"] == nil || payload["proof"] == "" {
		t.Fatalf("audit payload = %v", payload)
	}

	// The same proof cannot be used again.
	again := routineBody(t, false, []string{"npm run e2e", "make check"}, resp.Sha256)
	body, status = signedWithNonce(t, srv, http.MethodPut, ladoRoutineURL, again, 'r')
	wantLadoError(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REPLAYED")

	// A proof signed over other bytes does not pass.
	body, status = signedRequest(t, srv, http.MethodPut, ladoRoutineURL, adding, again)
	if status != http.StatusForbidden {
		t.Fatalf("proof over other bytes: status = %d, body %s", status, body)
	}

	// Turning it on from off widens too.)
	off := decodeLadoRoutine(t, okBody(t)(ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, true, []string{"npm run e2e"}, resp.Sha256), nil)))
	on := routineBody(t, false, []string{"npm run e2e"}, off.Sha256)
	body, status = ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL, on, nil)
	wantLadoError(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	if got := store.stored(); !got.Disabled {
		t.Fatalf("turned on without presence: %+v", got)
	}
	decodeLadoRoutine(t, okBody(t)(signedWithNonce(t, srv, http.MethodPut, ladoRoutineURL, on, 's')))
	if got := store.stored(); got.Disabled {
		t.Fatalf("not turned on with presence: %+v", got)
	}
}

// The store has the last word on a change that widens: its refusal without a
// proof is the desktop app's 403, not a 500.
func TestLadoRoutine_StoreRefusingWithoutPresenceIs403(t *testing.T) {
	store := newFakeLadoRoutineStore()
	store.putErr = domain.ErrLadoRoutineSettingsNeedsPresence
	srv := newLadoRoutineServer(t, store, true)
	body, status := ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, true, []string{}, defaultRoutineSHA), nil)
	wantLadoError(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
}

func TestLadoRoutine_WideningWithoutTheDesktopAppIsUnavailable(t *testing.T) {
	store := newFakeLadoRoutineStore()
	srv := newLadoRoutineServer(t, store, false)
	body, status := ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, false, []string{"npm run e2e"}, defaultRoutineSHA), nil)
	wantLadoError(t, body, status, http.StatusForbidden, "LADO_PRESENCE_UNAVAILABLE")
	if store.puts != 0 {
		t.Fatalf("stored without presence")
	}
}

func TestLadoRoutine_StaleBaseIs409(t *testing.T) {
	store := newFakeLadoRoutineStore()
	store.settings["lado"] = domain.LadoRoutineSettings{ExtraCommands: []string{"make check"}}
	srv := newLadoRoutineServer(t, store, true)
	current := store.stored().SHA256()

	body, status := ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, true, []string{}, defaultRoutineSHA), nil)
	apiErr := wantLadoError(t, body, status, http.StatusConflict, controllers.CodeLadoRoutineSettingsChanged)
	if apiErr.Details["sha256"] != current {
		t.Fatalf("details = %v, want sha256 %s", apiErr.Details, current)
	}

	// Another writer changes the settings between the read and the write.
	raced := domain.LadoRoutineSettings{Disabled: true, ExtraCommands: []string{}}
	store.raceAfter = &raced
	body, status = ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, true, []string{"make check"}, current), nil)
	apiErr = wantLadoError(t, body, status, http.StatusConflict, controllers.CodeLadoRoutineSettingsChanged)
	if apiErr.Details["sha256"] != raced.SHA256() {
		t.Fatalf("details after race = %v, want sha256 %s", apiErr.Details, raced.SHA256())
	}
	if len(store.audits) != 0 {
		t.Fatalf("a refused change was audited")
	}
}

func TestLadoRoutine_InvalidSettingsAre400(t *testing.T) {
	store := newFakeLadoRoutineStore()
	srv := newLadoRoutineServer(t, store, true)
	tooMany := make([]string, domain.LadoRoutineMaxExtraCommands+1)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf("make check%d", i)
	}
	for name, body := range map[string]string{
		"empty command":     routineBody(t, false, []string{"  "}, defaultRoutineSHA),
		"shell":             routineBody(t, false, []string{"make check && rm -rf ."}, defaultRoutineSHA),
		"git":               routineBody(t, false, []string{"git push"}, defaultRoutineSHA),
		"curl":              routineBody(t, false, []string{"curl https://example.invalid"}, defaultRoutineSHA),
		"duplicate":         routineBody(t, false, []string{"make check", " make check "}, defaultRoutineSHA),
		"too many":          routineBody(t, false, tooMany, defaultRoutineSHA),
		"missing disabled":  `{"extraCommands":[],"baseSha256":"` + defaultRoutineSHA + `"}`,
		"missing commands":  `{"disabled":false,"baseSha256":"` + defaultRoutineSHA + `"}`,
		"null commands":     `{"disabled":false,"extraCommands":null,"baseSha256":"` + defaultRoutineSHA + `"}`,
		"invalid first arg": routineBody(t, false, []string{"rm -rf build"}, defaultRoutineSHA),
	} {
		t.Run(name, func(t *testing.T) {
			resp, status := signedWithNonce(t, srv, http.MethodPut, ladoRoutineURL, body, 'v')
			wantLadoError(t, resp, status, http.StatusBadRequest, controllers.CodeLadoRoutineSettingsInvalid)
		})
	}
	resp, status := ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL, `{"disabled":false,"extraCommands":[],"other":1}`, nil)
	wantLadoError(t, resp, status, http.StatusBadRequest, "INVALID_JSON")
	if store.puts != 0 || len(store.nonces) != 0 {
		t.Fatalf("an invalid change was stored or used a proof: puts %d nonces %d", store.puts, len(store.nonces))
	}
}

func TestLadoRoutine_TrimsCommandsAndKeepsTheSameSettingsWithoutAWrite(t *testing.T) {
	store := newFakeLadoRoutineStore()
	store.settings["lado"] = domain.LadoRoutineSettings{ExtraCommands: []string{"make check"}}
	srv := newLadoRoutineServer(t, store, false)
	base := store.stored().SHA256()
	// The same settings, sent with spaces around the command: no widening,
	// no write, no audit.)
	resp := decodeLadoRoutine(t, okBody(t)(ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL,
		routineBody(t, false, []string{"  make check "}, strings.ToUpper(base)), nil)))
	if resp.Sha256 != base || store.puts != 0 || len(store.audits) != 0 {
		t.Fatalf("same settings: resp %+v puts %d audits %d", resp, store.puts, len(store.audits))
	}
}

func TestLadoRoutine_StoreFailuresAre500(t *testing.T) {
	store := newFakeLadoRoutineStore()
	srv := newLadoRoutineServer(t, store, false)
	store.putErr = errors.New("disk full")
	body, status := ladoHeaderRequest(t, srv, http.MethodPut, ladoRoutineURL, routineBody(t, true, []string{}, defaultRoutineSHA), nil)
	wantLadoError(t, body, status, http.StatusInternalServerError, controllers.CodeLadoRoutineSaveFailed)
	store.getErr = errors.New("disk gone")
	body, status = ladoHeaderRequest(t, srv, http.MethodGet, ladoRoutineURL, "", nil)
	wantLadoError(t, body, status, http.StatusInternalServerError, controllers.CodeLadoRoutineReadFailed)
}

func TestLadoRoutine_NoStoreIs501(t *testing.T) {
	r := chi.NewRouter()
	r.Route("/api/v1", (&controllers.LadoRoutineController{}).Register)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, ladoRoutineURL}, {http.MethodPut, ladoRoutineURL}, {http.MethodGet, ladoAutoApprovalsURL},
	} {
		body, status := ladoHeaderRequest(t, srv, tc.method, tc.path, "{}", nil)
		if status != http.StatusNotImplemented {
			t.Fatalf("%s %s: status = %d, body %s", tc.method, tc.path, status, body)
		}
	}
}

func TestLadoAutoApprovals_ListsWithLimitAndSession(t *testing.T) {
	store := newFakeLadoRoutineStore()
	at := time.Date(2026, 12, 17, 3, 0, 0, 0, time.FixedZone("KST", 9*3600))
	store.records = []domain.LadoAutoApproval{
		{ID: 2, ProjectID: "lado", SessionID: "lado-2", Harness: domain.AgentHarness("claude-code"), Category: domain.LadoRoutineBuildTest,
			Command: "go test ./...", Cwd: "/w/lado-2", CreatedAt: at},
		{ID: 1, ProjectID: "lado", SessionID: "lado-1", Harness: domain.AgentHarness("codex"), Category: domain.LadoRoutineAOSelf,
			Command: "ao report --done", Cwd: "/w/lado-1", CreatedAt: at.Add(-time.Hour)},
	}
	srv := newLadoRoutineServer(t, store, false)
	resp := decodeLadoJSON[controllers.LadoAutoApprovalsResponse](t, okBody(t)(ladoHeaderRequestOK(t, srv, http.MethodGet, ladoAutoApprovalsURL, "")))
	if len(resp.Items) != 2 || resp.Items[0].ID != 2 || resp.Items[0].Category != "build_test" || resp.Items[0].Command != "go test ./..." ||
		resp.Items[0].SessionID != "lado-2" || resp.Items[0].Harness != "claude-code" || resp.Items[0].Cwd != "/w/lado-2" ||
		!resp.Items[0].CreatedAt.Equal(at) || resp.Items[0].CreatedAt.Location() != time.UTC {
		t.Fatalf("items = %+v", resp.Items)
	}
	resp = decodeLadoJSON[controllers.LadoAutoApprovalsResponse](t,
		okBody(t)(ladoHeaderRequestOK(t, srv, http.MethodGet, ladoAutoApprovalsURL+"?sessionId=lado-1&limit=500", "")))
	if len(resp.Items) != 1 || resp.Items[0].SessionID != "lado-1" {
		t.Fatalf("session items = %+v", resp.Items)
	}
	empty := decodeLadoJSON[controllers.LadoAutoApprovalsResponse](t,
		okBody(t)(ladoHeaderRequestOK(t, srv, http.MethodGet, ladoAutoApprovalsURL+"?sessionId=gone", "")))
	if empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("no records = %+v, want an empty list", empty.Items)
	}
	want := []string{"lado||100", "lado|lado-1|500", "lado|gone|100"}
	if fmt.Sprint(store.listArgs) != fmt.Sprint(want) {
		t.Fatalf("store calls = %v, want %v", store.listArgs, want)
	}

	for _, limit := range []string{"0", "501", "-1", "ten"} {
		body, status := ladoHeaderRequest(t, srv, http.MethodGet, ladoAutoApprovalsURL+"?limit="+limit, "", nil)
		wantLadoError(t, body, status, http.StatusBadRequest, "INVALID_LIMIT")
	}
	if len(store.listArgs) != len(want) {
		t.Fatalf("a bad limit reached the store: %v", store.listArgs)
	}
}

// ladoHeaderRequestOK is ladoHeaderRequest without headers.
func ladoHeaderRequestOK(t *testing.T, srv *httptest.Server, method, path, body string) ([]byte, int) {
	t.Helper()
	return ladoHeaderRequest(t, srv, method, path, body, nil)
}
