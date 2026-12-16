package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	sqlite "github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/store"
)

// mustLadoDoneReport writes a done report of session at at.
func mustLadoDoneReport(t *testing.T, s *sqlite.Store, exec domain.LadoExecution, id string, at time.Time) {
	t.Helper()
	rec := mustLadoReportedSession(t, s, exec)
	if _, err := s.CreateReport(context.Background(), domain.ReportRecord{
		ID: id, SessionID: rec.ID, ProjectID: rec.ProjectID, State: domain.ReportDone, Note: "done",
		CreatedAt: at, AvailableAt: at, SettlementDeadline: at.Add(time.Hour), DeliveryState: domain.ReportPending, RepeatCount: 1,
	}); err != nil {
		t.Fatalf("CreateReport %s: %v", id, err)
	}
}

func completionStoreCheck(t *testing.T, exec domain.LadoExecution, id, report string, at time.Time, mode domain.LadoCompletionMode) domain.LadoCompletionCheck {
	t.Helper()
	c, err := domain.NewLadoCompletionCheck(domain.LadoCompletionCheckInput{
		ID: domain.LadoCompletionCheckID(id), TaskID: exec.TaskID, ExecutionSessionID: exec.SessionID,
		ReportID: report, ReportedAt: at, Mode: mode, Role: domain.LadoRoleSingle,
		Plan:  domain.LadoPlan{Steps: []string{"one", "two"}, TestCommands: []string{"go test ./..."}},
		Heads: map[string]string{"": ladoHead('a')}, Dirty: []string{"b.go", "a.go"}, Now: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func completionAudit(action, id string, at time.Time) domain.LadoAuditEvent {
	return domain.LadoAuditEvent{At: at, Actor: "lado", Action: action, SubjectKind: domain.LadoCompletionAuditSubjectKind, SubjectID: id}
}

// A check goes from waiting through its judges to a verdict, an escalation
// and an acceptance; every write is conditional and audits only what it
// changed.
func TestLadoCompletionCheckLifecycle(t *testing.T) {
	ctx := context.Background()
	s := openLadoVerifyStore(t)
	exec := mustLadoExecution(t, s, "completion-a", ladoVerifyAt, false)
	at := func(minutes int) time.Time { return ladoVerifyAt.Add(time.Duration(minutes) * time.Minute) }

	if _, ok, err := s.LatestLadoDoneReport(ctx, exec.SessionID); err != nil || ok {
		t.Fatalf("done report before any = (%v, %v)", ok, err)
	}
	mustLadoDoneReport(t, s, exec, "r1", at(1))
	mustLadoDoneReport(t, s, exec, "r2", at(3))
	done, ok, err := s.LatestLadoDoneReport(ctx, exec.SessionID)
	if err != nil || !ok || done.ReportID != "r2" || !done.At.Equal(at(3)) {
		t.Fatalf("newest done = %+v (%v, %v), want r2", done, ok, err)
	}

	c := completionStoreCheck(t, exec, "lado-completion-1", "r1", at(1), domain.LadoCompletionEnforce)
	stored, created, err := s.CreateLadoCompletionCheck(ctx, c, completionAudit(domain.LadoCompletionAuditCheckStarted, "lado-completion-1", at(1)))
	if err != nil || !created {
		t.Fatalf("create = (%v, %v)", created, err)
	}
	if stored.State != domain.LadoCompletionWaiting || stored.Heads[""] != ladoHead('a') || !slices.Equal(stored.Dirty, []string{"a.go", "b.go"}) ||
		len(stored.Conditions) != 4 || stored.Conditions[3].ID != "T1" || stored.Mode != domain.LadoCompletionEnforce ||
		!stored.CreatedAt.Equal(at(1)) || len(stored.JudgeSessions) != 0 || stored.Missing == nil {
		t.Fatalf("stored = %+v", stored)
	}
	again := completionStoreCheck(t, exec, "lado-completion-other", "r1", at(2), domain.LadoCompletionEnforce)
	if got, created, err := s.CreateLadoCompletionCheck(ctx, again); err != nil || created || got.ID != "lado-completion-1" {
		t.Fatalf("a second check of the report = %s (%v, %v), want the first", got.ID, created, err)
	}

	// Two judge attempts: each start is conditional on the attempts read,
	// and each attempt records one session.
	if ok, err := s.StartLadoCompletionJudge(ctx, c.ID, 0, "opus", "high", at(2)); err != nil || !ok {
		t.Fatalf("start attempt 1 = (%v, %v)", ok, err)
	}
	if ok, _ := s.StartLadoCompletionJudge(ctx, c.ID, 0, "opus", "high", at(2)); ok {
		t.Fatal("a stale start went through")
	}
	if ok, err := s.RecordLadoCompletionJudgeSession(ctx, c.ID, 1, "judge-1"); err != nil || !ok {
		t.Fatalf("record session 1 = (%v, %v)", ok, err)
	}
	if ok, _ := s.RecordLadoCompletionJudgeSession(ctx, c.ID, 1, "judge-x"); ok {
		t.Fatal("an attempt took a second session")
	}
	if ok, _ := s.RecordLadoCompletionJudgeSession(ctx, c.ID, 2, "judge-x"); ok {
		t.Fatal("a session of an attempt not started was recorded")
	}
	if ok, err := s.StartLadoCompletionJudge(ctx, c.ID, 1, "sonnet", "", at(4)); err != nil || !ok {
		t.Fatalf("start attempt 2 = (%v, %v)", ok, err)
	}
	if ok, err := s.RecordLadoCompletionJudgeSession(ctx, c.ID, 2, "judge-2"); err != nil || !ok {
		t.Fatalf("record session 2 = (%v, %v)", ok, err)
	}
	got, _, _ := s.LadoCompletionCheck(ctx, c.ID)
	if got.State != domain.LadoCompletionJudging || got.Attempts != 2 || got.JudgeSessionID != "judge-2" ||
		!slices.Equal(got.JudgeSessions, []domain.SessionID{"judge-1", "judge-2"}) || got.JudgeModel != "sonnet" || got.JudgeEffort != "" ||
		!got.StartedAt.Equal(at(2)) {
		t.Fatalf("judging = %+v", got)
	}

	// Rating needs a verdict.
	if ok, _ := s.RateLadoCompletionCheck(ctx, c.ID, domain.LadoCompletionAgree, at(5)); ok {
		t.Fatal("a check without a verdict was rated")
	}
	verdict := domain.LadoCompletionVerdict{Result: domain.LadoCompletionResultIncomplete, Summary: "half",
		Missing: []domain.LadoCompletionMissing{{ID: "S2", Reason: "no store"}}}
	if _, err := s.RecordLadoCompletionVerdict(ctx, c.ID, verdict, domain.LadoCompletionEscalated, "", at(6)); err == nil {
		t.Fatal("an escalated verdict without a reason was accepted")
	}
	if ok, err := s.RecordLadoCompletionVerdict(ctx, c.ID, verdict, domain.LadoCompletionEscalated, domain.LadoCompletionSameReason, at(6),
		completionAudit(domain.LadoCompletionAuditVerdict, string(c.ID), at(6)), completionAudit(domain.LadoCompletionAuditEscalated, string(c.ID), at(6))); err != nil || !ok {
		t.Fatalf("verdict = (%v, %v)", ok, err)
	}
	if ok, _ := s.RecordLadoCompletionVerdict(ctx, c.ID, verdict, domain.LadoCompletionIncomplete, "", at(7)); ok {
		t.Fatal("a second verdict was recorded")
	}
	got, _, _ = s.LadoCompletionCheck(ctx, c.ID)
	if got.State != domain.LadoCompletionEscalated || got.Result != domain.LadoCompletionResultIncomplete || got.Escalation != domain.LadoCompletionSameReason ||
		got.Summary != "half" || len(got.Missing) != 1 || got.Missing[0].Reason != "no store" || !got.JudgedAt.Equal(at(6)) {
		t.Fatalf("escalated = %+v", got)
	}
	if ev, ok, err := s.LatestLadoAuditEvent(ctx, domain.LadoCompletionAuditSubjectKind, string(c.ID)); err != nil || !ok || ev.Action != domain.LadoCompletionAuditEscalated {
		t.Fatalf("newest audit = %+v (%v, %v)", ev, ok, err)
	}

	if ok, err := s.RateLadoCompletionCheck(ctx, c.ID, domain.LadoCompletionDisagree, at(8)); err != nil || !ok {
		t.Fatalf("rate = (%v, %v)", ok, err)
	}
	if _, err := s.RateLadoCompletionCheck(ctx, c.ID, "", at(8)); err == nil {
		t.Fatal("an empty rating was accepted")
	}

	// An acceptance keeps the escalation; a state change from the wrong
	// state does nothing.
	if ok, _ := s.SetLadoCompletionCheckState(ctx, c.ID, domain.LadoCompletionIncomplete, domain.LadoCompletionAccepted, "", time.Time{}); ok {
		t.Fatal("a check moved from a state it is not in")
	}
	if _, err := s.SetLadoCompletionCheckState(ctx, c.ID, domain.LadoCompletionEscalated, domain.LadoCompletionComplete, domain.LadoCompletionSameReason, time.Time{}); err == nil {
		t.Fatal("a complete check with an escalation was accepted")
	}
	if ok, err := s.SetLadoCompletionCheckState(ctx, c.ID, domain.LadoCompletionEscalated, domain.LadoCompletionAccepted, domain.LadoCompletionSameReason, time.Time{},
		completionAudit(domain.LadoCompletionAuditAccepted, string(c.ID), at(9))); err != nil || !ok {
		t.Fatalf("accept = (%v, %v)", ok, err)
	}
	got, _, _ = s.LadoCompletionCheck(ctx, c.ID)
	if got.State != domain.LadoCompletionAccepted || got.Escalation != domain.LadoCompletionSameReason || got.Rating != domain.LadoCompletionDisagree || !got.JudgedAt.Equal(at(6)) {
		t.Fatalf("accepted = %+v", got)
	}

	// A second check of the newer report, which fails its judges.
	second := completionStoreCheck(t, exec, "lado-completion-2", "r2", at(10), domain.LadoCompletionObserve)
	if _, created, err := s.CreateLadoCompletionCheck(ctx, second); err != nil || !created {
		t.Fatalf("create the second = (%v, %v)", created, err)
	}
	open, err := s.OpenLadoCompletionChecks(ctx)
	if err != nil || len(open) != 1 || open[0].ID != second.ID {
		t.Fatalf("open checks = %v (%v)", open, err)
	}
	if ok, err := s.SetLadoCompletionCheckState(ctx, second.ID, domain.LadoCompletionWaiting, domain.LadoCompletionJudgeFailed, "", at(11)); err != nil || !ok {
		t.Fatalf("judge failed = (%v, %v)", ok, err)
	}
	if open, _ := s.OpenLadoCompletionChecks(ctx); len(open) != 0 {
		t.Fatalf("open checks after the failure = %v", open)
	}

	byTask, err := s.LadoCompletionChecksByTask(ctx, exec.TaskID)
	if err != nil || len(byTask) != 2 || byTask[0].ID != c.ID || byTask[1].ID != second.ID {
		t.Fatalf("by task = %v (%v)", byTask, err)
	}
	bySession, err := s.LadoCompletionChecksBySession(ctx, exec.SessionID)
	if err != nil || len(bySession) != 2 {
		t.Fatalf("by session = %v (%v)", bySession, err)
	}
	if other, err := s.LadoCompletionChecksBySession(ctx, "nobody"); err != nil || len(other) != 0 {
		t.Fatalf("checks of another session = %v (%v)", other, err)
	}
	period, err := s.LadoCompletionChecksSince(ctx, at(5), at(11))
	if err != nil || len(period) != 1 || period[0].ID != second.ID {
		t.Fatalf("checks of the period = %v (%v)", period, err)
	}
	if all, err := s.LadoCompletionChecksSince(ctx, at(0), time.Time{}); err != nil || len(all) != 2 {
		t.Fatalf("checks without an end = %v (%v)", all, err)
	}
	if _, ok, err := s.LadoCompletionCheck(ctx, "lado-completion-none"); err != nil || ok {
		t.Fatalf("an unknown check = (%v, %v)", ok, err)
	}
}

// The migration stores observe settings; a change of the mode moves
// ModeSince, another change keeps it, and invalid settings are refused.
func TestLadoCompletionSettingsStore(t *testing.T) {
	ctx := context.Background()
	s := openLadoVerifyStore(t)
	settings, err := s.LadoCompletionSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Mode != domain.LadoCompletionObserve || settings.Parts || settings.MaxChecks != 5 || settings.ModeSince.IsZero() {
		t.Fatalf("migrated settings = %+v", settings)
	}
	since := settings.ModeSince

	later := since.Add(time.Hour)
	stored, err := s.SetLadoCompletionSettings(ctx, domain.LadoCompletionSettings{Mode: domain.LadoCompletionObserve, Parts: true, MaxChecks: 3, ModeSince: later}, later,
		domain.LadoAuditEvent{At: later, Actor: "api", Action: domain.LadoCompletionAuditSettingsChanged, SubjectKind: domain.LadoCompletionAuditSettingsSubject, SubjectID: "global"})
	if err != nil || !stored.ModeSince.Equal(since) || !stored.Parts || stored.MaxChecks != 3 {
		t.Fatalf("a change without a new mode = %+v (%v)", stored, err)
	}
	enforce := since.Add(2 * time.Hour)
	stored, err = s.SetLadoCompletionSettings(ctx, domain.LadoCompletionSettings{Mode: domain.LadoCompletionEnforce, Parts: true, MaxChecks: 3}, enforce)
	if err != nil || !stored.ModeSince.Equal(enforce) || stored.Mode != domain.LadoCompletionEnforce {
		t.Fatalf("a switch to enforce = %+v (%v)", stored, err)
	}
	read, err := s.LadoCompletionSettings(ctx)
	if err != nil || read != stored {
		t.Fatalf("read back = %+v (%v), want %+v", read, err, stored)
	}
	if _, err := s.SetLadoCompletionSettings(ctx, domain.LadoCompletionSettings{Mode: domain.LadoCompletionEnforce, MaxChecks: 11}, enforce); !errors.Is(err, domain.ErrLadoCompletionSettingsInvalid) {
		t.Fatalf("11 checks: %v", err)
	}
	if ev, ok, err := s.LatestLadoAuditEvent(ctx, domain.LadoCompletionAuditSettingsSubject, "global"); err != nil || !ok || ev.Action != domain.LadoCompletionAuditSettingsChanged {
		t.Fatalf("settings audit = %+v (%v, %v)", ev, ok, err)
	}
}

// A presence proof of a completion acceptance or settings change is used
// once (#122).
func TestUseLadoPresenceProofOnce(t *testing.T) {
	ctx := context.Background()
	s := openLadoVerifyStore(t)
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	proof := domain.LadoPresenceProof{Nonce: "nonce-completion-AAAAAAAAAAAA", Action: domain.LadoPresenceCompletionAccept,
		SubjectID: "lado-completion-1", ExpiresAt: at.Add(time.Minute), UsedAt: at}
	if used, err := s.LadoPresenceProofUsed(ctx, proof.Nonce); err != nil || used {
		t.Fatalf("LadoPresenceProofUsed before = %v, %v", used, err)
	}
	if err := s.UseLadoPresenceProof(ctx, proof); err != nil {
		t.Fatalf("UseLadoPresenceProof: %v", err)
	}
	if used, err := s.LadoPresenceProofUsed(ctx, proof.Nonce); err != nil || !used {
		t.Fatalf("LadoPresenceProofUsed after = %v, %v", used, err)
	}
	if err := s.UseLadoPresenceProof(ctx, proof); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("a second use = %v, want ErrLadoPresenceReplayed", err)
	}
	if err := s.UseLadoPresenceProof(ctx, domain.LadoPresenceProof{Nonce: "n"}); err == nil {
		t.Fatal("a proof without an action was stored")
	}
}
