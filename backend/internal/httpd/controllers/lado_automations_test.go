package controllers_test

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoautomation"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

const (
	ladoAutomationAccessURL     = "/api/v1/lado/automations/automation-1/access"
	ladoAutomationAllowancesURL = "/api/v1/lado/automations/automation-1/allowances"
	ladoAutomationRunReportsURL = "/api/v1/lado/automations/automation-1/run-reports"
)

// newLadoAutomationServer serves the automation routes over a real store with
// automation-1 in project "lado", which is in LADO mode, and the desktop
// app's presence verifier when presence is true.
func newLadoAutomationServer(t *testing.T, presence bool) (*httptest.Server, *sqlite.Store, string) {
	t.Helper()
	dir := t.TempDir()
	store, err := sqlite.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "lado", Path: "/tmp/lado", RegisteredAt: at}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetLadoMode(ctx, "lado", true, at); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAutomation(ctx, domain.Automation{
		ID: "automation-1", ProjectID: "lado", DisplayName: "Morning check", Prompt: "Report",
		Kind: domain.KindWorker, RRuleText: "FREQ=DAILY", Timezone: "UTC", Enabled: true,
		NextRunAt: at.Add(24 * time.Hour), CreatedAt: at, UpdatedAt: at,
	}); err != nil {
		t.Fatal(err)
	}
	deps := httpd.APIDeps{LadoAutomations: ladoautomation.New(ladoautomation.Deps{Store: store})}
	if presence {
		deps.LadoPresence = presenceVerifier()
	}
	return newLadoTestServer(t, deps), store, dir
}

// signedWithNonce sends body with a presence proof over it made with nonce
// byte b, the way the desktop app signs.
func signedWithNonce(t *testing.T, srv *httptest.Server, method, path, body string, b byte) ([]byte, int) {
	t.Helper()
	nonce := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat(string(b), 16)))
	proof := ladopresence.Sign(ladopresence.Key(presenceToken), method, path, []byte(body), nonce, presenceNow.Add(time.Minute))
	return ladoHeaderRequest(t, srv, method, path, body, map[string]string{ladopresence.Header: proof})
}

func decodeLadoAutomationAccess(t *testing.T, body []byte, status int) controllers.LadoAutomationAccessResponse {
	t.Helper()
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	var resp controllers.LadoAutomationAccessResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return resp
}

func TestLadoAPI_AutomationAccess(t *testing.T) {
	srv, _, _ := newLadoAutomationServer(t, false)

	body, status, _ := doRequest(t, srv, "GET", ladoAutomationAccessURL, "")
	got := decodeLadoAutomationAccess(t, body, status)
	want := controllers.LadoAutomationAccessResponse{
		AutomationID: "automation-1", Name: "Morning check", ProjectID: "lado", LadoMode: true, Access: "read_only",
		Allowances: []controllers.LadoAutomationAllowanceBody{}, AllowancesSha256: domain.LadoAutomationAllowancesSHA256(nil),
	}
	if !reflect.DeepEqual(got, want) || !strings.Contains(string(body), `"allowances":[]`) {
		t.Fatalf("GET = %s\nwant %+v", body, want)
	}

	body, status, _ = doRequest(t, srv, "PUT", ladoAutomationAccessURL, `{"access":"writes"}`)
	if got := decodeLadoAutomationAccess(t, body, status); got.Access != "writes" {
		t.Fatalf("PUT writes = %s", body)
	}
	body, status, _ = doRequest(t, srv, "GET", ladoAutomationAccessURL, "")
	if got := decodeLadoAutomationAccess(t, body, status); got.Access != "writes" {
		t.Fatalf("GET after writes = %s", body)
	}

	body, status, _ = doRequest(t, srv, "PUT", ladoAutomationAccessURL, `{"access":"admin"}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "LADO_AUTOMATION_ACCESS_INVALID")
	body, status, _ = doRequest(t, srv, "PUT", ladoAutomationAccessURL, `{"access":"writes","extra":1}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_JSON")

	for _, route := range []struct{ method, path, body string }{
		{"GET", "/api/v1/lado/automations/missing/access", ""},
		{"PUT", "/api/v1/lado/automations/missing/access", `{"access":"writes"}`},
		{"PUT", "/api/v1/lado/automations/missing/allowances", `{"allowances":[],"allowancesBase":""}`},
	} {
		body, status, _ := doRequest(t, srv, route.method, route.path, route.body)
		wantLadoErrorCode(t, body, status, http.StatusNotFound, "AUTOMATION_NOT_FOUND")
	}
}

func TestLadoAPI_AutomationAllowances(t *testing.T) {
	srv, store, dir := newLadoAutomationServer(t, true)
	ctx := context.Background()
	empty := domain.LadoAutomationAllowancesSHA256(nil)
	sent := `{"allowances":[{"kind":"command","value":"psql -X -h db.internal -U readonly app"},` +
		`{"kind":"http_get","value":"https://api.example.com/v1/"},{"kind":"tool","value":"mcp__claude-in-chrome__read_page"}],` +
		`"allowancesBase":"` + empty + `"}`

	// Without the app's proof nothing is stored.
	body, status := ladoHeaderRequest(t, srv, "PUT", ladoAutomationAllowancesURL, sent, nil)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	// A proof over other bytes is refused.
	nonce := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 16)))
	forged := ladopresence.Sign(ladopresence.Key(presenceToken), "PUT", ladoAutomationAllowancesURL, []byte(`{"allowances":[],"allowancesBase":""}`), nonce, presenceNow.Add(time.Minute))
	body, status = ladoHeaderRequest(t, srv, "PUT", ladoAutomationAllowancesURL, sent, map[string]string{ladopresence.Header: forged})
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_INVALID")
	if record, _ := store.LadoAutomationAccess(ctx, "automation-1"); len(record.Allowances) != 0 {
		t.Fatalf("a refused change stored %+v", record.Allowances)
	}

	// The app's proof over these bytes stores them, with the audit event.
	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAllowancesURL, sent, 'a')
	got := decodeLadoAutomationAccess(t, body, status)
	want := []domain.LadoAutomationAllowance{
		{Kind: domain.LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"},
		{Kind: domain.LadoAllowanceHTTPGet, Value: "https://api.example.com/v1/"},
		{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"},
	}
	if len(got.Allowances) != 3 || got.AllowancesSha256 != domain.LadoAutomationAllowancesSHA256(want) {
		t.Fatalf("signed PUT = %s", body)
	}
	if record, err := store.LadoAutomationAccess(ctx, "automation-1"); err != nil || !reflect.DeepEqual(record.Allowances, want) {
		t.Fatalf("stored = %+v %v", record.Allowances, err)
	}
	if n := countAutomationAudit(t, dir); n != 1 {
		t.Fatalf("audit events = %d, want 1", n)
	}

	// The same list needs no proof.
	same := strings.Replace(sent, empty, got.AllowancesSha256, 1)
	body, status = ladoHeaderRequest(t, srv, "PUT", ladoAutomationAllowancesURL, same, nil)
	if again := decodeLadoAutomationAccess(t, body, status); !reflect.DeepEqual(again, got) {
		t.Fatalf("same list = %s", body)
	}

	// An invalid list names its problems.
	invalid := `{"allowances":[{"kind":"command","value":"git push"}],"allowancesBase":"` + got.AllowancesSha256 + `"}`
	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAllowancesURL, invalid, 'b')
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "LADO_AUTOMATION_ALLOWANCES_INVALID")
	if !strings.Contains(string(body), `"problems":[{"index":0,"field":"value","reason":"denied"}]`) {
		t.Fatalf("invalid details = %s", body)
	}

	// A stale base is refused with the current sha256.
	stale := `{"allowances":[],"allowancesBase":"` + empty + `"}`
	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAllowancesURL, stale, 'c')
	wantLadoErrorCode(t, body, status, http.StatusConflict, "LADO_AUTOMATION_ALLOWANCES_CHANGED")
	if !strings.Contains(string(body), `"allowancesSha256":"`+got.AllowancesSha256+`"`) {
		t.Fatalf("stale details = %s", body)
	}

	// A proof used before is refused.
	emptied := `{"allowances":[],"allowancesBase":"` + got.AllowancesSha256 + `"}`
	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAllowancesURL, emptied, 'a')
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REPLAYED")
	if record, _ := store.LadoAutomationAccess(ctx, "automation-1"); len(record.Allowances) != 3 {
		t.Fatalf("a replayed proof stored %+v", record.Allowances)
	}
	// A fresh one clears the list.
	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAllowancesURL, emptied, 'd')
	if cleared := decodeLadoAutomationAccess(t, body, status); len(cleared.Allowances) != 0 || cleared.AllowancesSha256 != empty {
		t.Fatalf("clear = %s", body)
	}
}

func TestLadoAPI_AutomationAllowancesWithoutDesktopApp(t *testing.T) {
	srv, _, _ := newLadoAutomationServer(t, false)
	sent := `{"allowances":[{"kind":"tool","value":"mcp__claude-in-chrome__read_page"}],"allowancesBase":"` + domain.LadoAutomationAllowancesSHA256(nil) + `"}`
	body, status := ladoHeaderRequest(t, srv, "PUT", ladoAutomationAllowancesURL, sent, nil)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_UNAVAILABLE")
}

func TestLadoAPI_AutomationRoutesAnswerNotImplementedWithoutAService(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	for _, route := range []struct{ method, path, body string }{
		{"GET", ladoAutomationAccessURL, ""},
		{"PUT", ladoAutomationAccessURL, `{"access":"writes"}`},
		{"PUT", ladoAutomationAllowancesURL, `{"allowances":[],"allowancesBase":""}`},
		{"GET", ladoAutomationRunReportsURL, ""},
	} {
		body, status, _ := doRequest(t, srv, route.method, route.path, route.body)
		wantLadoErrorCode(t, body, status, http.StatusNotImplemented, "NOT_IMPLEMENTED")
	}
}

// countAutomationAudit counts the stored allowance change events over a raw
// connection to the store's database file.
func countAutomationAudit(t *testing.T, dir string) int {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, domain.LadoAuditAutomationAllowancesChanged).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// accessAuditPayloads reads the stored access change events' actors and
// payloads, oldest first.
func accessAuditPayloads(t *testing.T, dir string) []string {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	rows, err := raw.Query(`SELECT actor || ' ' || payload_json FROM lado_audit_events WHERE action = ? ORDER BY id`, domain.LadoAuditAutomationAccessChanged)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Issue #164: worker access needs the desktop app's proof for
// automation.access over the exact bytes; lowering it needs none.
func TestLadoAPI_AutomationWorkerAccessNeedsPresence(t *testing.T) {
	srv, store, dir := newLadoAutomationServer(t, true)
	ctx := context.Background()
	worker := `{"access":"worker"}`

	body, status := ladoHeaderRequest(t, srv, "PUT", ladoAutomationAccessURL, worker, nil)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REQUIRED")
	if record, _ := store.LadoAutomationAccess(ctx, "automation-1"); record.Access != domain.LadoAutomationReadOnly {
		t.Fatalf("a worker change without presence stored %q", record.Access)
	}

	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAccessURL, worker, 'w')
	if got := decodeLadoAutomationAccess(t, body, status); got.Access != "worker" {
		t.Fatalf("signed worker = %s", body)
	}
	audits := accessAuditPayloads(t, dir)
	nonce := base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("w", 16)))
	if len(audits) != 1 || !strings.HasPrefix(audits[0], "human") || !strings.Contains(audits[0], `"proof":"`+nonce+`"`) ||
		!strings.Contains(audits[0], `"to":"worker"`) {
		t.Fatalf("audits = %v", audits)
	}

	// Lowering needs no proof.
	body, status, _ = doRequest(t, srv, "PUT", ladoAutomationAccessURL, `{"access":"read_only"}`)
	if got := decodeLadoAutomationAccess(t, body, status); got.Access != "read_only" {
		t.Fatalf("lower = %s", body)
	}
	// The same proof again is refused and changes nothing.
	body, status = signedWithNonce(t, srv, "PUT", ladoAutomationAccessURL, worker, 'w')
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_REPLAYED")
	if record, _ := store.LadoAutomationAccess(ctx, "automation-1"); record.Access != domain.LadoAutomationReadOnly {
		t.Fatalf("a replayed proof stored %q", record.Access)
	}
	body, status, _ = doRequest(t, srv, "PUT", ladoAutomationAccessURL, `{"access":"admin"}`)
	wantLadoErrorCode(t, body, status, http.StatusBadRequest, "LADO_AUTOMATION_ACCESS_INVALID")
	if !strings.Contains(string(body), "read_only, worker or writes") {
		t.Fatalf("invalid access message = %s", body)
	}
}

func TestLadoAPI_AutomationWorkerAccessWithoutDesktopApp(t *testing.T) {
	srv, _, _ := newLadoAutomationServer(t, false)
	body, status := ladoHeaderRequest(t, srv, "PUT", ladoAutomationAccessURL, `{"access":"worker"}`, nil)
	wantLadoErrorCode(t, body, status, http.StatusForbidden, "LADO_PRESENCE_UNAVAILABLE")
}

// The run reports come newest first with their run, session, report, state
// and note; limits outside 1..200 are refused.
func TestLadoAPI_AutomationRunReports(t *testing.T) {
	srv, store, _ := newLadoAutomationServer(t, false)
	ctx := context.Background()
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	body, status, _ := doRequest(t, srv, "GET", ladoAutomationRunReportsURL, "")
	if status != http.StatusOK || !strings.Contains(string(body), `"items":[]`) {
		t.Fatalf("empty list = %d %s", status, body)
	}
	for i, state := range []domain.ReportState{domain.ReportDone, domain.ReportStuck} {
		if _, err := store.RecordLadoAutomationRunReport(ctx, domain.LadoAutomationRunReport{
			RunID: domain.AutomationRunID("run-" + string(state)), AutomationID: "automation-1", SessionID: "session-1",
			ReportID: "report-" + string(state), State: state, Note: "note " + string(state),
			ReportedAt: at, SettledAt: at.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	body, status, _ = doRequest(t, srv, "GET", ladoAutomationRunReportsURL, "")
	var resp controllers.LadoAutomationRunReportsResponse
	if status != http.StatusOK || json.Unmarshal(body, &resp) != nil || len(resp.Items) != 2 {
		t.Fatalf("list = %d %s", status, body)
	}
	first := resp.Items[0]
	if first.RunID != "run-stuck" || first.SessionID != "session-1" || first.ReportID != "report-stuck" || first.State != "stuck" ||
		first.Note != "note stuck" || !first.ReportedAt.Equal(at) || !first.SettledAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("first = %+v", first)
	}
	body, status, _ = doRequest(t, srv, "GET", ladoAutomationRunReportsURL+"?limit=1", "")
	if status != http.StatusOK || json.Unmarshal(body, &resp) != nil || len(resp.Items) != 1 {
		t.Fatalf("limit 1 = %d %s", status, body)
	}
	for _, bad := range []string{"0", "201", "x"} {
		body, status, _ = doRequest(t, srv, "GET", ladoAutomationRunReportsURL+"?limit="+bad, "")
		wantLadoErrorCode(t, body, status, http.StatusBadRequest, "INVALID_LIMIT")
	}
	body, status, _ = doRequest(t, srv, "GET", "/api/v1/lado/automations/missing/run-reports", "")
	wantLadoErrorCode(t, body, status, http.StatusNotFound, "AUTOMATION_NOT_FOUND")
}
