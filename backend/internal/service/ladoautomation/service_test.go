package ladoautomation_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoautomation"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	now     = time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	dbOnce  sync.Once
	db      *sqlite.Store
	dbErr   error
	dbDir   string
	counter atomic.Int64
)

// sharedDB is one migrated database for the package, with project "lado" in
// LADO mode and project "plain" out of it: migrating takes long under -race.
func sharedDB(t *testing.T) *sqlite.Store {
	t.Helper()
	dbOnce.Do(func() {
		dbDir, dbErr = os.MkdirTemp("", "ladoautomation-test-")
		if dbErr != nil {
			return
		}
		db, dbErr = sqlite.Open(dbDir)
		if dbErr != nil {
			return
		}
		ctx := context.Background()
		for _, id := range []string{"lado", "plain"} {
			if dbErr = db.UpsertProject(ctx, domain.ProjectRecord{ID: id, Path: "/tmp/" + id, RegisteredAt: now}); dbErr != nil {
				return
			}
		}
		_, dbErr = db.SetLadoMode(ctx, "lado", true, now)
	})
	if dbErr != nil {
		t.Fatal(dbErr)
	}
	return db
}

func TestMain(m *testing.M) {
	code := m.Run()
	if db != nil {
		_ = db.Close()
	}
	if dbDir != "" {
		_ = os.RemoveAll(dbDir)
	}
	os.Exit(code)
}

// recordingStore keeps the audit events of allowance and access changes.
type recordingStore struct {
	*sqlite.Store
	audits       []domain.LadoAuditEvent
	accessAudits []domain.LadoAuditEvent
}

func (r *recordingStore) SetLadoAutomationAccess(ctx context.Context, id domain.AutomationID, access domain.LadoAutomationAccess,
	proof *domain.LadoPresenceProof, audit domain.LadoAuditEvent,
) (bool, error) {
	changed, err := r.Store.SetLadoAutomationAccess(ctx, id, access, proof, audit)
	if err == nil && changed {
		r.accessAudits = append(r.accessAudits, audit)
	}
	return changed, err
}

func (r *recordingStore) SetLadoAutomationAllowances(ctx context.Context, id domain.AutomationID, list []domain.LadoAutomationAllowance,
	base string, proof domain.LadoPresenceProof, audit domain.LadoAuditEvent, at time.Time,
) error {
	err := r.Store.SetLadoAutomationAllowances(ctx, id, list, base, proof, audit, at)
	if err == nil {
		r.audits = append(r.audits, audit)
	}
	return err
}

type fixture struct {
	svc   *ladoautomation.Service
	store *recordingStore
	id    domain.AutomationID
}

// newFixture creates a new automation of project.
func newFixture(t *testing.T, project string) fixture {
	t.Helper()
	store := &recordingStore{Store: sharedDB(t)}
	id := domain.AutomationID(fmt.Sprintf("automation-%d", counter.Add(1)))
	if _, err := store.CreateAutomation(context.Background(), domain.Automation{
		ID: id, ProjectID: domain.ProjectID(project), DisplayName: "Morning check", Prompt: "Report",
		Kind: domain.KindWorker, RRuleText: "FREQ=DAILY", Timezone: "UTC", Enabled: true,
		NextRunAt: now.Add(24 * time.Hour), CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	return fixture{svc: ladoautomation.New(ladoautomation.Deps{Store: store, Now: func() time.Time { return now }}), store: store, id: id}
}

// presence answers a proof with nonce for whatever it is asked, and counts
// the calls.
type presence struct {
	nonce   string
	dev     bool
	calls   int
	action  string
	subject string
}

func (p *presence) check(action, subject string) (domain.LadoPresenceProof, error) {
	p.calls++
	p.action, p.subject = action, subject
	return domain.LadoPresenceProof{Nonce: p.nonce, Action: action, SubjectID: subject, Dev: p.dev}, nil
}

func wantCode(t *testing.T, err error, kind apierr.Kind, code string) *apierr.Error {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != kind || apiErr.Code != code {
		t.Fatalf("err = %#v, want %s", err, code)
	}
	return apiErr
}

var (
	psql   = domain.LadoAutomationAllowance{Kind: domain.LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"}
	api    = domain.LadoAutomationAllowance{Kind: domain.LadoAllowanceHTTPGet, Value: "https://api.example.com/v1/"}
	chrome = domain.LadoAutomationAllowance{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"}
	empty  = domain.LadoAutomationAllowancesSHA256(nil)
)

func TestAccessDefaultsToReadOnlyWithoutAllowances(t *testing.T) {
	f := newFixture(t, "lado")
	view, err := f.svc.Access(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	want := ladoautomation.View{
		AutomationID: f.id, Name: "Morning check", ProjectID: "lado", LadoMode: true,
		Access: domain.LadoAutomationReadOnly, Allowances: []domain.LadoAutomationAllowance{}, AllowancesSHA256: empty,
	}
	if !reflect.DeepEqual(view, want) {
		t.Fatalf("view = %+v\nwant %+v", view, want)
	}
	plain := newFixture(t, "plain")
	if view, err := plain.svc.Access(context.Background(), plain.id); err != nil || view.LadoMode {
		t.Fatalf("plain view = %+v err %v, want ladoMode false", view, err)
	}
}

func TestUnknownAutomationIsNotFound(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	_, err := f.svc.Access(ctx, "missing")
	wantCode(t, err, apierr.KindNotFound, ladoautomation.CodeAutomationNotFound)
	_, err = f.svc.SetAccess(ctx, "missing", domain.LadoAutomationWrites, nil)
	wantCode(t, err, apierr.KindNotFound, ladoautomation.CodeAutomationNotFound)
	p := &presence{nonce: "nonce-missing"}
	_, err = f.svc.SetAllowances(ctx, "missing", []domain.LadoAutomationAllowance{psql}, empty, p.check)
	wantCode(t, err, apierr.KindNotFound, ladoautomation.CodeAutomationNotFound)
	if p.calls != 0 {
		t.Fatalf("presence asked %d times for an unknown automation", p.calls)
	}
}

func TestSetAccess(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	view, err := f.svc.SetAccess(ctx, f.id, domain.LadoAutomationWrites, nil)
	if err != nil || view.Access != domain.LadoAutomationWrites {
		t.Fatalf("SetAccess = %+v %v", view, err)
	}
	if view, err := f.svc.Access(ctx, f.id); err != nil || view.Access != domain.LadoAutomationWrites {
		t.Fatalf("Access after writes = %+v %v", view, err)
	}
	_, err = f.svc.SetAccess(ctx, f.id, "admin", nil)
	wantCode(t, err, apierr.KindInvalid, ladoautomation.CodeAccessInvalid)
	if view, _ := f.svc.Access(ctx, f.id); view.Access != domain.LadoAutomationWrites {
		t.Fatalf("an invalid access changed it to %q", view.Access)
	}
}

func TestSetAllowancesNeedsPresence(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	_, err := f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql}, empty, nil)
	wantCode(t, err, apierr.KindForbidden, ladoautomation.CodePresenceRequired)
	if view, _ := f.svc.Access(ctx, f.id); len(view.Allowances) != 0 {
		t.Fatalf("a change without presence stored %+v", view.Allowances)
	}
	// A refused proof is the presence check's own error.
	refused := apierr.Forbidden("LADO_PRESENCE_INVALID", "bad proof")
	_, err = f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql}, empty,
		func(string, string) (domain.LadoPresenceProof, error) { return domain.LadoPresenceProof{}, refused })
	wantCode(t, err, apierr.KindForbidden, "LADO_PRESENCE_INVALID")
}

func TestSetAllowancesStoresWithProofAndAudit(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	p := &presence{nonce: "nonce-" + string(f.id)}
	padded := []domain.LadoAutomationAllowance{{Kind: psql.Kind, Value: "  " + psql.Value + " "}, api, chrome}
	view, err := f.svc.SetAllowances(ctx, f.id, padded, empty, p.check)
	if err != nil {
		t.Fatal(err)
	}
	want := []domain.LadoAutomationAllowance{psql, api, chrome}
	if !reflect.DeepEqual(view.Allowances, want) || view.AllowancesSHA256 != domain.LadoAutomationAllowancesSHA256(want) {
		t.Fatalf("view = %+v", view)
	}
	if p.calls != 1 || p.action != domain.LadoPresenceAutomationAllowances || p.subject != string(f.id) {
		t.Fatalf("presence = %+v, want one automation.allowances on %s", p, f.id)
	}
	if used, err := f.store.LadoPresenceProofUsed(ctx, p.nonce); err != nil || !used {
		t.Fatalf("proof used = %v %v, want stored", used, err)
	}
	if len(f.store.audits) != 1 {
		t.Fatalf("audits = %+v, want one", f.store.audits)
	}
	audit := f.store.audits[0]
	if audit.Action != domain.LadoAuditAutomationAllowancesChanged || audit.Actor != "human" || !audit.At.Equal(now) {
		t.Fatalf("audit = %+v", audit)
	}
	var payload struct {
		Added          []domain.LadoAutomationAllowance `json:"added"`
		Removed        []domain.LadoAutomationAllowance `json:"removed"`
		PreviousSha256 string                           `json:"previousSha256"`
		Sha256         string                           `json:"sha256"`
		Proof          string                           `json:"proof"`
		Dev            bool                             `json:"dev"`
	}
	if err := json.Unmarshal(audit.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(payload.Added, want) || len(payload.Removed) != 0 || payload.PreviousSha256 != empty ||
		payload.Sha256 != view.AllowancesSHA256 || payload.Proof != p.nonce || payload.Dev {
		t.Fatalf("payload = %+v", payload)
	}

	// Removing one is a change, confirmed the same way, from a dev proof.
	dev := &presence{nonce: "nonce-dev-" + string(f.id), dev: true}
	view, err = f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{api}, view.AllowancesSHA256, dev.check)
	if err != nil || !reflect.DeepEqual(view.Allowances, []domain.LadoAutomationAllowance{api}) || dev.calls != 1 {
		t.Fatalf("remove = %+v %v, presence %d", view, err, dev.calls)
	}
	audit = f.store.audits[1]
	if err := json.Unmarshal(audit.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if audit.Actor != "human:dev-presence" || len(payload.Added) != 0 || !reflect.DeepEqual(payload.Removed, []domain.LadoAutomationAllowance{psql, chrome}) || !payload.Dev {
		t.Fatalf("remove audit = %+v payload %+v", audit, payload)
	}
}

func TestSetAllowancesRefusesInvalidList(t *testing.T) {
	f := newFixture(t, "lado")
	p := &presence{nonce: "nonce-" + string(f.id)}
	_, err := f.svc.SetAllowances(context.Background(), f.id, []domain.LadoAutomationAllowance{
		psql, {Kind: domain.LadoAllowanceCommand, Value: "git push"}, {Kind: "shell", Value: "x"},
	}, empty, p.check)
	apiErr := wantCode(t, err, apierr.KindInvalid, ladoautomation.CodeAllowancesInvalid)
	problems, ok := apiErr.Details["problems"].([]domain.LadoAutomationAllowanceProblem)
	if !ok || len(problems) != 2 || problems[0].Index != 1 || problems[0].Reason != domain.LadoAllowanceProblemDenied ||
		problems[1].Index != 2 || problems[1].Field != "kind" {
		t.Fatalf("problems = %#v", apiErr.Details["problems"])
	}
	if p.calls != 0 {
		t.Fatal("an invalid list asked for presence")
	}
}

func TestSetAllowancesRefusesStaleBase(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	if _, err := f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql}, empty, (&presence{nonce: "nonce-a-" + string(f.id)}).check); err != nil {
		t.Fatal(err)
	}
	p := &presence{nonce: "nonce-b-" + string(f.id)}
	_, err := f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql, api}, empty, p.check)
	apiErr := wantCode(t, err, apierr.KindConflict, ladoautomation.CodeAllowancesChanged)
	if got := apiErr.Details["allowancesSha256"]; got != domain.LadoAutomationAllowancesSHA256([]domain.LadoAutomationAllowance{psql}) {
		t.Fatalf("details = %+v", apiErr.Details)
	}
	if p.calls != 0 {
		t.Fatal("a stale base asked for presence")
	}
}

func TestSetAllowancesRefusesReplayedProof(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	p := &presence{nonce: "nonce-replay-" + string(f.id)}
	view, err := f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql}, empty, p.check)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql, api}, view.AllowancesSHA256, p.check)
	wantCode(t, err, apierr.KindForbidden, "LADO_PRESENCE_REPLAYED")
	if view, _ := f.svc.Access(ctx, f.id); len(view.Allowances) != 1 {
		t.Fatalf("a replayed proof stored %+v", view.Allowances)
	}
}

func TestSetAllowancesSameListNeedsNoPresence(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	view, err := f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{}, empty, nil)
	if err != nil || len(view.Allowances) != 0 || view.AllowancesSHA256 != empty {
		t.Fatalf("empty to empty = %+v %v", view, err)
	}
	if view, err = f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{psql}, empty, (&presence{nonce: "nonce-s-" + string(f.id)}).check); err != nil {
		t.Fatal(err)
	}
	p := &presence{nonce: "nonce-same-" + string(f.id)}
	again, err := f.svc.SetAllowances(ctx, f.id, []domain.LadoAutomationAllowance{{Kind: psql.Kind, Value: psql.Value + " "}}, view.AllowancesSHA256, p.check)
	if err != nil || !reflect.DeepEqual(again, view) || p.calls != 0 || len(f.store.audits) != 1 {
		t.Fatalf("same list = %+v %v, presence %d, audits %d", again, err, p.calls, len(f.store.audits))
	}
}

// Issue #164: raising the access to worker needs automation.access presence;
// lowering it needs none, and worker again asks nothing.
func TestSetAccessWorkerNeedsPresence(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	_, err := f.svc.SetAccess(ctx, f.id, domain.LadoAutomationWorker, nil)
	wantCode(t, err, apierr.KindForbidden, ladoautomation.CodePresenceRequired)
	if view, _ := f.svc.Access(ctx, f.id); view.Access != domain.LadoAutomationReadOnly {
		t.Fatalf("a worker change without presence stored %q", view.Access)
	}
	refused := apierr.Forbidden("LADO_PRESENCE_INVALID", "bad proof")
	_, err = f.svc.SetAccess(ctx, f.id, domain.LadoAutomationWorker,
		func(string, string) (domain.LadoPresenceProof, error) { return domain.LadoPresenceProof{}, refused })
	wantCode(t, err, apierr.KindForbidden, "LADO_PRESENCE_INVALID")

	p := &presence{nonce: "nonce-worker-" + string(f.id), dev: true}
	view, err := f.svc.SetAccess(ctx, f.id, domain.LadoAutomationWorker, p.check)
	if err != nil || view.Access != domain.LadoAutomationWorker {
		t.Fatalf("worker with presence = %+v %v", view, err)
	}
	if p.calls != 1 || p.action != domain.LadoPresenceAutomationAccess || p.subject != string(f.id) {
		t.Fatalf("presence = %+v, want one automation.access on %s", p, f.id)
	}
	if used, err := f.store.LadoPresenceProofUsed(ctx, p.nonce); err != nil || !used {
		t.Fatalf("proof used = %v %v", used, err)
	}
	if len(f.store.accessAudits) != 1 {
		t.Fatalf("access audits = %+v", f.store.accessAudits)
	}
	audit := f.store.accessAudits[0]
	var payload struct {
		From, To, Proof string
		Dev             bool
	}
	if err := json.Unmarshal(audit.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if audit.Actor != "human:dev-presence" || audit.Action != domain.LadoAuditAutomationAccessChanged ||
		payload.From != "read_only" || payload.To != "worker" || payload.Proof != p.nonce || !payload.Dev {
		t.Fatalf("audit = %+v payload %+v", audit, payload)
	}

	// Worker again asks nothing; lowering needs no presence; the same proof
	// cannot raise it again.
	again := &presence{nonce: "nonce-again-" + string(f.id)}
	if view, err := f.svc.SetAccess(ctx, f.id, domain.LadoAutomationWorker, again.check); err != nil || view.Access != domain.LadoAutomationWorker || again.calls != 0 {
		t.Fatalf("worker again = %+v %v, presence %d", view, err, again.calls)
	}
	if view, err := f.svc.SetAccess(ctx, f.id, domain.LadoAutomationReadOnly, nil); err != nil || view.Access != domain.LadoAutomationReadOnly {
		t.Fatalf("lower = %+v %v", view, err)
	}
	if f.store.accessAudits[1].Actor != "api" {
		t.Fatalf("lowering audit actor = %q, want api", f.store.accessAudits[1].Actor)
	}
	_, err = f.svc.SetAccess(ctx, f.id, domain.LadoAutomationWorker, p.check)
	wantCode(t, err, apierr.KindForbidden, "LADO_PRESENCE_REPLAYED")
	if view, _ := f.svc.Access(ctx, f.id); view.Access != domain.LadoAutomationReadOnly {
		t.Fatalf("a replayed proof stored %q", view.Access)
	}
	_, err = f.svc.SetAccess(ctx, f.id, "admin", p.check)
	apiErr := wantCode(t, err, apierr.KindInvalid, ladoautomation.CodeAccessInvalid)
	if !strings.Contains(apiErr.Message, "read_only, worker or writes") {
		t.Fatalf("invalid access message = %q", apiErr.Message)
	}
}

// RunReports lists the automation's run reports newest first, within the
// limits; an unknown automation is 404.
func TestRunReports(t *testing.T) {
	f := newFixture(t, "lado")
	ctx := context.Background()
	if reports, err := f.svc.RunReports(ctx, f.id, 0); err != nil || len(reports) != 0 {
		t.Fatalf("no reports = %+v %v", reports, err)
	}
	for i := range 3 {
		if _, err := f.store.RecordLadoAutomationRunReport(ctx, domain.LadoAutomationRunReport{
			RunID: domain.AutomationRunID(fmt.Sprintf("%s-run-%d", f.id, i)), AutomationID: f.id, SessionID: "s", ReportID: fmt.Sprintf("r-%d", i),
			State: domain.ReportDone, Note: fmt.Sprintf("note %d", i), ReportedAt: now, SettledAt: now.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := f.svc.RunReports(ctx, f.id, 0)
	if err != nil || len(reports) != 3 || reports[0].Note != "note 2" {
		t.Fatalf("reports = %+v %v", reports, err)
	}
	if reports, err := f.svc.RunReports(ctx, f.id, 2); err != nil || len(reports) != 2 {
		t.Fatalf("limit 2 = %+v %v", reports, err)
	}
	if reports, err := f.svc.RunReports(ctx, f.id, 10_000); err != nil || len(reports) != 3 {
		t.Fatalf("limit above the cap = %+v %v", reports, err)
	}
	_, err = f.svc.RunReports(ctx, "missing", 0)
	wantCode(t, err, apierr.KindNotFound, ladoautomation.CodeAutomationNotFound)
}
