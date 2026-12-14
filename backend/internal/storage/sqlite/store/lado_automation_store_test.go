package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// seedLadoAutomation creates an hourly worker automation of project.
func seedLadoAutomation(t *testing.T, s *sqlite.Store, project, id string, base time.Time) {
	t.Helper()
	if _, err := s.CreateAutomation(context.Background(), domain.Automation{
		ID: domain.AutomationID(id), ProjectID: domain.ProjectID(project), DisplayName: "Morning check " + id, Prompt: "Report",
		Kind: domain.KindWorker, RRuleText: "FREQ=HOURLY", Timezone: "UTC", Enabled: true,
		NextRunAt: base.Add(24 * time.Hour), CreatedAt: base, UpdatedAt: base,
	}); err != nil {
		t.Fatalf("create automation %s: %v", id, err)
	}
}

func seedLadoAutomationRun(t *testing.T, s *sqlite.Store, automation, id string, scheduled, created time.Time) {
	t.Helper()
	if _, _, err := s.CreateAutomationRun(context.Background(), domain.AutomationRun{
		ID: domain.AutomationRunID(id), AutomationID: domain.AutomationID(automation),
		ScheduledFor: scheduled, Status: domain.AutomationRunPending, CreatedAt: created, UpdatedAt: created,
	}); err != nil {
		t.Fatalf("create run %s: %v", id, err)
	}
}

func countLadoAudit(t *testing.T, raw *sql.DB, action string) int {
	t.Helper()
	var n int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = ?`, action).Scan(&n); err != nil {
		t.Fatalf("count audit %s: %v", action, err)
	}
	return n
}

// An automation of a project in LADO mode that missed six scheduled
// occurrences runs only the latest once claimed: upstream's supersede closes
// the five before it as failed (issue #135, item 3).
func TestLadoAutomationClaimSupersedesSixPendingRuns(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	seedProject(t, s, "lado")
	base := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	if _, err := s.SetLadoMode(ctx, "lado", true, base); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	seedLadoAutomation(t, s, "lado", "automation-1", base)
	for day := range 6 {
		scheduled := base.Add(time.Duration(day) * 24 * time.Hour)
		seedLadoAutomationRun(t, s, "automation-1", fmt.Sprintf("run-%d", day+1), scheduled, scheduled)
	}
	now := base.Add(5*24*time.Hour + time.Hour)
	claimed, ok, err := s.ClaimNextAutomationRun(ctx, now, now.Add(time.Minute))
	if err != nil || !ok || claimed.ID != "run-6" || claimed.Status != domain.AutomationRunSpawning {
		t.Fatalf("claim = %+v ok=%v err=%v, want run-6 spawning", claimed, ok, err)
	}
	for day := range 5 {
		id := domain.AutomationRunID(fmt.Sprintf("run-%d", day+1))
		run, ok, err := s.GetAutomationRun(ctx, id)
		if err != nil || !ok || run.Status != domain.AutomationRunFailed || run.AttemptCount != 0 || run.ErrorMessage != domain.AutomationSupersededMessage {
			t.Fatalf("%s = %+v ok=%v err=%v, want failed as superseded", id, run, ok, err)
		}
	}
	if second, ok, err := s.ClaimNextAutomationRun(ctx, now, now.Add(time.Minute)); err != nil || ok {
		t.Fatalf("second claim = %+v ok=%v err=%v, want none", second, ok, err)
	}
	// The superseded runs are no notice.
	facts, err := s.ListLadoAutomationFailureNoticeFacts(ctx, base)
	if err != nil || len(facts) != 0 {
		t.Fatalf("notice facts = %+v err=%v, want none", facts, err)
	}
}

// No row is read_only with no allowances; the access changes alone, writes
// nothing when it stays, and leaves an audit event when it changes.
func TestLadoAutomationAccessDefaultsAndChange(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

	rec, err := s.LadoAutomationAccess(ctx, "automation-1")
	if err != nil {
		t.Fatalf("LadoAutomationAccess: %v", err)
	}
	if rec.AutomationID != "automation-1" || rec.Access != domain.LadoAutomationReadOnly || rec.Allowances == nil || len(rec.Allowances) != 0 {
		t.Fatalf("default = %+v, want read_only with an empty list", rec)
	}

	event := domain.LadoAuditEvent{At: at, Actor: "human"}
	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationReadOnly, nil, event); err != nil || changed {
		t.Fatalf("set the default = %v, %v; want no change", changed, err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditAutomationAccessChanged); n != 0 {
		t.Fatalf("%d audit events for no change", n)
	}
	var rows int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_automation_access`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("%d rows (err %v) after no change, want none", rows, err)
	}

	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWrites, nil, event); err != nil || !changed {
		t.Fatalf("set writes = %v, %v; want a change", changed, err)
	}
	if rec, err := s.LadoAutomationAccess(ctx, "automation-1"); err != nil || rec.Access != domain.LadoAutomationWrites || len(rec.Allowances) != 0 {
		t.Fatalf("after writes = %+v, %v", rec, err)
	}
	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWrites, nil, event); err != nil || changed {
		t.Fatalf("set writes again = %v, %v; want no change", changed, err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditAutomationAccessChanged); n != 1 {
		t.Fatalf("%d access audit events, want 1", n)
	}
	var subject, payload string
	if err := raw.QueryRow(`SELECT subject_kind || ':' || subject_id, payload_json FROM lado_audit_events
		WHERE action = ?`, domain.LadoAuditAutomationAccessChanged).Scan(&subject, &payload); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if subject != "automation:automation-1" || payload != `{"from":"read_only","to":"writes"}` {
		t.Fatalf("audit subject %q payload %q", subject, payload)
	}
	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", "none", nil, event); err == nil {
		t.Fatal("an unknown access was stored")
	}
	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationReadOnly, nil, domain.LadoAuditEvent{}); err == nil {
		t.Fatal("a change without a time was stored")
	}
	if broken, err := s.VerifyLadoAuditChain(ctx); err != nil || broken != 0 {
		t.Fatalf("audit chain broken at %d, err %v", broken, err)
	}
}

func ladoAllowanceProof(nonce string, at time.Time) domain.LadoPresenceProof {
	return domain.LadoPresenceProof{Nonce: nonce, Action: domain.LadoPresenceAutomationAllowances, SubjectID: "automation-1",
		ExpiresAt: at.Add(time.Minute), UsedAt: at}
}

// The allowances are stored against the base the change read, with a proof
// used once; the access stays.
func TestLadoAutomationAllowancesStore(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	list := []domain.LadoAutomationAllowance{
		{Kind: domain.LadoAllowanceCommand, Value: "psql -X -h db.internal -U readonly app"},
		{Kind: domain.LadoAllowanceHTTPGet, Value: "https://api.example.com/v1/"},
		{Kind: domain.LadoAllowanceTool, Value: "mcp__claude-in-chrome__read_page"},
	}
	emptySHA := domain.LadoAutomationAllowancesSHA256(nil)
	event := domain.LadoAuditEvent{Actor: "human", Payload: json.RawMessage(`{"added":3}`)}

	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWrites, nil, domain.LadoAuditEvent{At: at, Actor: "human"}); err != nil {
		t.Fatalf("SetLadoAutomationAccess: %v", err)
	}
	if err := s.SetLadoAutomationAllowances(ctx, "automation-1", list, strings.ToUpper(emptySHA), ladoAllowanceProof("nonce-1", at), event, at); err != nil {
		t.Fatalf("SetLadoAutomationAllowances: %v", err)
	}
	rec, err := s.LadoAutomationAccess(ctx, "automation-1")
	if err != nil || rec.Access != domain.LadoAutomationWrites || !slices.Equal(rec.Allowances, list) {
		t.Fatalf("after save = %+v, %v; want writes with the list", rec, err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditAutomationAllowancesChanged); n != 1 {
		t.Fatalf("%d allowances audit events, want 1", n)
	}
	if used, err := s.LadoPresenceProofUsed(ctx, "nonce-1"); err != nil || !used {
		t.Fatalf("proof used = %v, %v", used, err)
	}

	// A stale base keeps nothing, not even the proof.
	shorter := list[:1]
	if err := s.SetLadoAutomationAllowances(ctx, "automation-1", shorter, emptySHA, ladoAllowanceProof("nonce-2", at), event, at); !errors.Is(err, domain.ErrLadoAutomationAllowancesChanged) {
		t.Fatalf("stale base = %v, want ErrLadoAutomationAllowancesChanged", err)
	}
	if used, err := s.LadoPresenceProofUsed(ctx, "nonce-2"); err != nil || used {
		t.Fatalf("proof of a refused change used = %v, %v", used, err)
	}
	// A used nonce keeps nothing.
	current := domain.LadoAutomationAllowancesSHA256(list)
	if err := s.SetLadoAutomationAllowances(ctx, "automation-1", shorter, current, ladoAllowanceProof("nonce-1", at), event, at); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("used nonce = %v, want ErrLadoPresenceReplayed", err)
	}
	if rec, err := s.LadoAutomationAccess(ctx, "automation-1"); err != nil || !slices.Equal(rec.Allowances, list) {
		t.Fatalf("after refused changes = %+v, %v; want the list unchanged", rec, err)
	}
	// An invalid list or no proof is refused before anything.
	bad := []domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceCommand, Value: "git push"}}
	if err := s.SetLadoAutomationAllowances(ctx, "automation-1", bad, current, ladoAllowanceProof("nonce-3", at), event, at); err == nil {
		t.Fatal("an invalid list was stored")
	}
	if err := s.SetLadoAutomationAllowances(ctx, "automation-1", shorter, current, domain.LadoPresenceProof{}, event, at); err == nil {
		t.Fatal("a list without a proof was stored")
	}

	// Clearing the list stores "[]".
	later := at.Add(time.Hour)
	if err := s.SetLadoAutomationAllowances(ctx, "automation-1", nil, current, ladoAllowanceProof("nonce-4", later), event, later); err != nil {
		t.Fatalf("clear: %v", err)
	}
	var stored string
	if err := raw.QueryRow(`SELECT allowances FROM lado_automation_access WHERE automation_id = 'automation-1'`).Scan(&stored); err != nil || stored != "[]" {
		t.Fatalf("stored %q (err %v), want []", stored, err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditAutomationAllowancesChanged); n != 2 {
		t.Fatalf("%d allowances audit events, want 2", n)
	}

	// A new automation's allowances leave it read_only.
	if err := s.SetLadoAutomationAllowances(ctx, "automation-2", list, emptySHA, ladoAllowanceProof("nonce-5", at), event, at); err != nil {
		t.Fatalf("new automation: %v", err)
	}
	if rec, err := s.LadoAutomationAccess(ctx, "automation-2"); err != nil || rec.Access != domain.LadoAutomationReadOnly || !slices.Equal(rec.Allowances, list) {
		t.Fatalf("new automation = %+v, %v", rec, err)
	}
	if broken, err := s.VerifyLadoAuditChain(ctx); err != nil || broken != 0 {
		t.Fatalf("audit chain broken at %d, err %v", broken, err)
	}
}

func TestLadoAutomationLaunchRecord(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)

	if _, ok, err := s.LadoAutomationLaunch(ctx, "session-1"); err != nil || ok {
		t.Fatalf("launch before any = ok %v err %v", ok, err)
	}
	first := domain.LadoAutomationLaunch{SessionID: "session-1", AutomationID: "automation-1", Access: domain.LadoAutomationReadOnly,
		AllowancesSHA256: domain.LadoAutomationAllowancesSHA256(nil), LaunchedAt: at}
	if err := s.RecordLadoAutomationLaunch(ctx, first); err != nil {
		t.Fatalf("RecordLadoAutomationLaunch: %v", err)
	}
	if got, ok, err := s.LadoAutomationLaunch(ctx, "session-1"); err != nil || !ok || got != first {
		t.Fatalf("launch = %+v ok %v err %v, want %+v", got, ok, err, first)
	}
	again := first
	again.AllowancesSHA256 = domain.LadoAutomationAllowancesSHA256([]domain.LadoAutomationAllowance{{Kind: domain.LadoAllowanceTool, Value: "WebFetch"}})
	again.LaunchedAt = at.Add(time.Hour)
	again.Access = domain.LadoAutomationWorker
	if err := s.RecordLadoAutomationLaunch(ctx, again); err != nil {
		t.Fatalf("record again: %v", err)
	}
	if got, ok, err := s.LadoAutomationLaunch(ctx, "session-1"); err != nil || !ok || got != again {
		t.Fatalf("launch after the second = %+v ok %v err %v, want %+v", got, ok, err, again)
	}
	if _, ok, err := s.LadoAutomationLaunch(ctx, "session-2"); err != nil || ok {
		t.Fatalf("another session = ok %v err %v", ok, err)
	}
	// A launch without an access is read_only.
	plain := domain.LadoAutomationLaunch{SessionID: "session-2", AutomationID: "automation-1",
		AllowancesSHA256: first.AllowancesSHA256, LaunchedAt: at}
	if err := s.RecordLadoAutomationLaunch(ctx, plain); err != nil {
		t.Fatalf("record without access: %v", err)
	}
	if got, ok, err := s.LadoAutomationLaunch(ctx, "session-2"); err != nil || !ok || got.Access != domain.LadoAutomationReadOnly {
		t.Fatalf("launch without access = %+v ok %v err %v, want read_only", got, ok, err)
	}
	for name, bad := range map[string]domain.LadoAutomationLaunch{
		"no session":    {AutomationID: "a", AllowancesSHA256: first.AllowancesSHA256, LaunchedAt: at},
		"no automation": {SessionID: "s", AllowancesSHA256: first.AllowancesSHA256, LaunchedAt: at},
		"short sha":     {SessionID: "s", AutomationID: "a", AllowancesSHA256: "abc", LaunchedAt: at},
		"no time":       {SessionID: "s", AutomationID: "a", AllowancesSHA256: first.AllowancesSHA256},
		"writes access": {SessionID: "s", AutomationID: "a", Access: domain.LadoAutomationWrites, AllowancesSHA256: first.AllowancesSHA256, LaunchedAt: at},
	} {
		if err := s.RecordLadoAutomationLaunch(ctx, bad); err == nil {
			t.Errorf("%s: recorded", name)
		}
	}
}

// The failure facts are failed runs of automations of projects in LADO mode,
// without superseded runs, other projects' runs, other states or older runs.
func TestListLadoAutomationFailureNoticeFacts(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	seedProject(t, s, "lado")
	seedProject(t, s, "plain")
	if _, err := s.SetLadoMode(ctx, "lado", true, base); err != nil {
		t.Fatalf("SetLadoMode: %v", err)
	}
	seedLadoAutomation(t, s, "lado", "lado-auto", base)
	seedLadoAutomation(t, s, "plain", "plain-auto", base)

	fail := func(automation, run string, at time.Time, message string) {
		t.Helper()
		seedLadoAutomationRun(t, s, automation, run, at, at)
		if ok, err := s.FailAutomationRun(ctx, domain.AutomationRunID(run), message, at); err != nil || !ok {
			t.Fatalf("fail %s: %v %v", run, ok, err)
		}
	}
	fail("lado-auto", "old", base.Add(-time.Hour), "refused long ago")
	fail("lado-auto", "refused", base.Add(2*time.Hour), "LADO_AUTOMATION_REFUSED: writes")
	fail("lado-auto", "superseded", base.Add(time.Hour), domain.AutomationSupersededMessage)
	fail("lado-auto", "no-message", base.Add(3*time.Hour), "")
	fail("plain-auto", "plain", base.Add(time.Hour), "refused elsewhere")
	seedLadoAutomationRun(t, s, "lado-auto", "pending", base.Add(4*time.Hour), base)

	facts, err := s.ListLadoAutomationFailureNoticeFacts(ctx, base)
	if err != nil {
		t.Fatalf("ListLadoAutomationFailureNoticeFacts: %v", err)
	}
	want := []domain.LadoAutomationFailureNoticeFact{
		{RunID: "refused", AutomationID: "lado-auto", AutomationName: "Morning check lado-auto", ProjectID: "lado",
			ErrorMessage: "LADO_AUTOMATION_REFUSED: writes", FinishedAt: base.Add(2 * time.Hour)},
		{RunID: "no-message", AutomationID: "lado-auto", AutomationName: "Morning check lado-auto", ProjectID: "lado",
			FinishedAt: base.Add(3 * time.Hour)},
	}
	if len(facts) != len(want) {
		t.Fatalf("facts = %+v, want %+v", facts, want)
	}
	for i := range want {
		if facts[i].RunID != want[i].RunID || facts[i].AutomationID != want[i].AutomationID || facts[i].AutomationName != want[i].AutomationName ||
			facts[i].ProjectID != want[i].ProjectID || facts[i].ErrorMessage != want[i].ErrorMessage || !facts[i].FinishedAt.Equal(want[i].FinishedAt) {
			t.Fatalf("fact %d = %+v, want %+v", i, facts[i], want[i])
		}
	}

	// Turning LADO mode off takes the project's runs out.
	if _, err := s.SetLadoMode(ctx, "lado", false, base.Add(5*time.Hour)); err != nil {
		t.Fatalf("SetLadoMode off: %v", err)
	}
	if facts, err := s.ListLadoAutomationFailureNoticeFacts(ctx, base); err != nil || len(facts) != 0 {
		t.Fatalf("facts with LADO mode off = %+v, %v", facts, err)
	}
}

func ladoAccessProof(nonce string, at time.Time) *domain.LadoPresenceProof {
	return &domain.LadoPresenceProof{Nonce: nonce, Action: domain.LadoPresenceAutomationAccess, SubjectID: "automation-1",
		ExpiresAt: at.Add(time.Minute), UsedAt: at}
}

// Raising the access to worker needs a proof, decided against the stored
// value in the store's transaction; lowering it does not, and a request
// without proof cannot undo a lowering that came first (#164, C7).
func TestLadoAutomationAccessWorkerNeedsPresence(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	event := domain.LadoAuditEvent{At: at, Actor: "human"}
	access := func() domain.LadoAutomationAccess {
		t.Helper()
		rec, err := s.LadoAutomationAccess(ctx, "automation-1")
		if err != nil {
			t.Fatalf("LadoAutomationAccess: %v", err)
		}
		return rec.Access
	}

	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWorker, nil, event); !errors.Is(err, domain.ErrLadoAutomationAccessNeedsPresence) || changed {
		t.Fatalf("worker without proof = %v, %v; want ErrLadoAutomationAccessNeedsPresence", changed, err)
	}
	if got := access(); got != domain.LadoAutomationReadOnly {
		t.Fatalf("access after the refused raise = %q", got)
	}
	var rows int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_automation_access`).Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("%d rows (err %v) after the refused raise, want none", rows, err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditAutomationAccessChanged); n != 0 {
		t.Fatalf("%d audit events after the refused raise", n)
	}

	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWorker, ladoAccessProof("nonce-1", at), event); err != nil || !changed {
		t.Fatalf("worker with proof = %v, %v", changed, err)
	}
	if got := access(); got != domain.LadoAutomationWorker {
		t.Fatalf("access = %q, want worker", got)
	}
	if used, err := s.LadoPresenceProofUsed(ctx, "nonce-1"); err != nil || !used {
		t.Fatalf("proof used = %v, %v", used, err)
	}
	// Worker again without proof is no change.
	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWorker, nil, event); err != nil || changed {
		t.Fatalf("worker again = %v, %v; want no change", changed, err)
	}

	// A lowering needs no proof; then the stale request without proof that
	// thought the value was still worker is refused.
	if changed, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationReadOnly, nil, event); err != nil || !changed {
		t.Fatalf("lower = %v, %v", changed, err)
	}
	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWorker, nil, event); !errors.Is(err, domain.ErrLadoAutomationAccessNeedsPresence) {
		t.Fatalf("raise after the lowering = %v, want ErrLadoAutomationAccessNeedsPresence", err)
	}
	if got := access(); got != domain.LadoAutomationReadOnly {
		t.Fatalf("access after the stale raise = %q, want read_only", got)
	}
	// A used proof is refused and writes nothing.
	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWorker, ladoAccessProof("nonce-1", at), event); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("replayed proof = %v, want ErrLadoPresenceReplayed", err)
	}
	if got := access(); got != domain.LadoAutomationReadOnly {
		t.Fatalf("access after the replay = %q, want read_only", got)
	}
	// Writes to worker needs proof too.
	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWrites, nil, event); err != nil {
		t.Fatalf("writes: %v", err)
	}
	if _, err := s.SetLadoAutomationAccess(ctx, "automation-1", domain.LadoAutomationWorker, nil, event); !errors.Is(err, domain.ErrLadoAutomationAccessNeedsPresence) {
		t.Fatalf("writes to worker = %v, want ErrLadoAutomationAccessNeedsPresence", err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditAutomationAccessChanged); n != 3 {
		t.Fatalf("%d access audit events, want 3", n)
	}
	if broken, err := s.VerifyLadoAuditChain(ctx); err != nil || broken != 0 {
		t.Fatalf("audit chain broken at %d, err %v", broken, err)
	}
}

// The session report is the newest at or after since; a run keeps the first
// report it was closed with; the list is newest first and per automation.
func TestLadoAutomationRunReports(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	seedProject(t, s, "lado")
	rec := sampleRecord("lado")
	rec.Kind = domain.KindWorker
	session, err := s.CreateSession(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	at := session.CreatedAt.Add(time.Hour)
	if _, ok, err := s.LadoAutomationSessionReport(ctx, session.ID, session.CreatedAt); err != nil || ok {
		t.Fatalf("report before any = ok %v err %v", ok, err)
	}
	for i, state := range []domain.ReportState{domain.ReportDone, domain.ReportCheckpoint, domain.ReportStuck} {
		report := domain.ReportRecord{
			ID: fmt.Sprintf("report-%d", i), SessionID: session.ID, ProjectID: session.ProjectID, State: state, Note: fmt.Sprintf("note %d", i),
			CreatedAt: at.Add(time.Duration(i) * time.Minute), DeliveryState: domain.ReportPending, AvailableAt: at, RepeatCount: 1,
		}
		if state == domain.ReportDone {
			report.SettlementDeadline = at.Add(time.Hour)
		}
		if _, err := s.CreateReport(ctx, report); err != nil {
			t.Fatalf("CreateReport: %v", err)
		}
	}
	got, ok, err := s.LadoAutomationSessionReport(ctx, session.ID, at)
	if err != nil || !ok || got.ReportID != "report-2" || got.State != domain.ReportStuck || got.Note != "note 2" ||
		!got.ReportedAt.Equal(at.Add(2*time.Minute)) || got.SessionID != session.ID {
		t.Fatalf("newest report = %+v ok %v err %v", got, ok, err)
	}
	if _, ok, err := s.LadoAutomationSessionReport(ctx, session.ID, at.Add(3*time.Minute)); err != nil || ok {
		t.Fatalf("report after since = ok %v err %v, want none", ok, err)
	}
	if got, ok, err := s.LadoAutomationSessionReport(ctx, session.ID, at.Add(2*time.Minute)); err != nil || !ok || got.ReportID != "report-2" {
		t.Fatalf("report at since = %+v ok %v err %v", got, ok, err)
	}

	report := got
	report.RunID, report.AutomationID, report.SettledAt = "run-1", "auto-1", at.Add(time.Hour)
	if wrote, err := s.RecordLadoAutomationRunReport(ctx, report); err != nil || !wrote {
		t.Fatalf("record = %v, %v", wrote, err)
	}
	again := report
	again.ReportID, again.State, again.Note = "report-0", domain.ReportDone, "other"
	if wrote, err := s.RecordLadoAutomationRunReport(ctx, again); err != nil || wrote {
		t.Fatalf("record again = %v, %v; want the first kept", wrote, err)
	}
	second := report
	second.RunID, second.ReportID, second.State, second.Note, second.SettledAt = "run-2", "report-0", domain.ReportDone, "note 0", at.Add(2*time.Hour)
	if _, err := s.RecordLadoAutomationRunReport(ctx, second); err != nil {
		t.Fatalf("record second: %v", err)
	}
	other := report
	other.RunID, other.AutomationID = "run-3", "auto-2"
	if _, err := s.RecordLadoAutomationRunReport(ctx, other); err != nil {
		t.Fatalf("record other: %v", err)
	}
	list, err := s.ListLadoAutomationRunReports(ctx, "auto-1", 50)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	if list[0].RunID != "run-2" || list[1].RunID != "run-1" || list[1].ReportID != "report-2" || list[1].State != domain.ReportStuck ||
		list[1].Note != "note 2" || !list[1].SettledAt.Equal(at.Add(time.Hour)) || !list[1].ReportedAt.Equal(at.Add(2*time.Minute)) {
		t.Fatalf("list = %+v", list)
	}
	if list, err := s.ListLadoAutomationRunReports(ctx, "auto-1", 1); err != nil || len(list) != 1 || list[0].RunID != "run-2" {
		t.Fatalf("list with limit 1 = %+v, %v", list, err)
	}
	for name, bad := range map[string]domain.LadoAutomationRunReport{
		"checkpoint": {RunID: "r", AutomationID: "a", SessionID: "s", ReportID: "x", State: domain.ReportCheckpoint, ReportedAt: at, SettledAt: at},
		"no run":     {AutomationID: "a", SessionID: "s", ReportID: "x", State: domain.ReportDone, ReportedAt: at, SettledAt: at},
		"no report":  {RunID: "r", AutomationID: "a", SessionID: "s", State: domain.ReportDone, ReportedAt: at, SettledAt: at},
		"no time":    {RunID: "r", AutomationID: "a", SessionID: "s", ReportID: "x", State: domain.ReportDone},
	} {
		if _, err := s.RecordLadoAutomationRunReport(ctx, bad); err == nil {
			t.Errorf("%s: recorded", name)
		}
	}
}
