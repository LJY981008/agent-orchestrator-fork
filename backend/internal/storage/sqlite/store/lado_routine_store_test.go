package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoroutine"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// The store is where the daemon sends auto-approval records.
var _ ladoroutine.Sink = (*sqlite.Store)(nil)

func ladoRoutineProof(nonce string, at time.Time) *domain.LadoPresenceProof {
	return &domain.LadoPresenceProof{Nonce: nonce, Action: domain.LadoPresenceRoutineSettings, SubjectID: "routine",
		ExpiresAt: at.Add(time.Minute), UsedAt: at}
}

func TestLadoRoutineSettingsDefaultsAndChange(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	event := domain.LadoAuditEvent{At: at, Actor: "user"}

	got, err := s.GetLadoRoutineSettings(ctx, "routine")
	if err != nil {
		t.Fatalf("GetLadoRoutineSettings: %v", err)
	}
	if got.Disabled || got.ExtraCommands == nil || len(got.ExtraCommands) != 0 {
		t.Fatalf("default settings = %+v, want on with an empty, non-nil list", got)
	}
	defaultSHA := got.SHA256()

	// Turning the list off narrows it: no proof needed, the base in any case.
	off := domain.LadoRoutineSettings{Disabled: true}
	changed, err := s.PutLadoRoutineSettings(ctx, "routine", off, strings.ToUpper(defaultSHA), nil, event)
	if err != nil || !changed {
		t.Fatalf("turn off = %v, %v; want changed", changed, err)
	}
	if got, _ := s.GetLadoRoutineSettings(ctx, "routine"); !got.Disabled || got.ExtraCommands == nil {
		t.Fatalf("after turning off = %+v", got)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditRoutineSettingsChanged); n != 1 {
		t.Fatalf("audit events = %d, want 1", n)
	}
	var subject, payload string
	if err := raw.QueryRow(`SELECT subject_kind || ':' || subject_id, payload_json FROM lado_audit_events
		WHERE action = ?`, domain.LadoAuditRoutineSettingsChanged).Scan(&subject, &payload); err != nil {
		t.Fatalf("read audit: %v", err)
	}
	var change map[string]domain.LadoRoutineSettings
	if err := json.Unmarshal([]byte(payload), &change); err != nil {
		t.Fatalf("decode payload %s: %v", payload, err)
	}
	if subject != "project:routine" || change["from"].Disabled || !change["to"].Disabled {
		t.Fatalf("audit = %s %s", subject, payload)
	}

	// A change made against the old settings is refused.
	on := domain.LadoRoutineSettings{ExtraCommands: []string{"npm run e2e"}}
	if _, err := s.PutLadoRoutineSettings(ctx, "routine", on, defaultSHA, ladoRoutineProof("nonce-1", at), event); !errors.Is(err, domain.ErrLadoRoutineSettingsChanged) {
		t.Fatalf("stale base: err = %v, want ErrLadoRoutineSettingsChanged", err)
	}
	// Turning it back on with a command widens it: refused without a proof.
	if _, err := s.PutLadoRoutineSettings(ctx, "routine", on, off.SHA256(), nil, event); !errors.Is(err, domain.ErrLadoRoutineSettingsNeedsPresence) {
		t.Fatalf("widening without a proof: err = %v, want ErrLadoRoutineSettingsNeedsPresence", err)
	}
	if got, _ := s.GetLadoRoutineSettings(ctx, "routine"); got.SHA256() != off.SHA256() {
		t.Fatalf("a refused change was stored: %+v", got)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditRoutineSettingsChanged); n != 1 {
		t.Fatalf("audit events after a refused change = %d, want 1", n)
	}
	later := at.Add(time.Hour)
	changed, err = s.PutLadoRoutineSettings(ctx, "routine", on, off.SHA256(), ladoRoutineProof("nonce-1", later), domain.LadoAuditEvent{At: later, Actor: "user"})
	if err != nil || !changed {
		t.Fatalf("widen with a proof = %v, %v; want changed", changed, err)
	}
	if got, _ := s.GetLadoRoutineSettings(ctx, "routine"); got.Disabled || !slices.Equal(got.ExtraCommands, on.ExtraCommands) {
		t.Fatalf("after widening = %+v", got)
	}
	// A proof used before is refused, even for a narrowing change.
	if _, err := s.PutLadoRoutineSettings(ctx, "routine", domain.LadoRoutineSettings{}, on.SHA256(), ladoRoutineProof("nonce-1", later), event); !errors.Is(err, domain.ErrLadoPresenceReplayed) {
		t.Fatalf("replayed proof: err = %v, want ErrLadoPresenceReplayed", err)
	}
	// The same settings again change nothing and add no audit event.
	changed, err = s.PutLadoRoutineSettings(ctx, "routine", on, on.SHA256(), nil, event)
	if err != nil || changed {
		t.Fatalf("same settings = %v, %v; want unchanged", changed, err)
	}
	if n := countLadoAudit(t, raw, domain.LadoAuditRoutineSettingsChanged); n != 2 {
		t.Fatalf("audit events = %d, want 2", n)
	}
	// Removing the command narrows it.
	changed, err = s.PutLadoRoutineSettings(ctx, "routine", domain.LadoRoutineSettings{}, on.SHA256(), nil, event)
	if err != nil || !changed {
		t.Fatalf("remove a command = %v, %v; want changed", changed, err)
	}

	// Invalid settings and missing inputs are refused before anything is read.
	bad := domain.LadoRoutineSettings{Disabled: true, ExtraCommands: []string{"rm -rf"}}
	if _, err := s.PutLadoRoutineSettings(ctx, "routine", bad, defaultSHA, nil, event); err == nil {
		t.Fatal("an invalid extra command was stored")
	}
	if _, err := s.PutLadoRoutineSettings(ctx, "routine", off, defaultSHA, nil, domain.LadoAuditEvent{}); err == nil {
		t.Fatal("a change without a time was stored")
	}
	if _, err := s.PutLadoRoutineSettings(ctx, "", off, defaultSHA, nil, event); err == nil {
		t.Fatal("a change without a project was stored")
	}
	if _, err := s.PutLadoRoutineSettings(ctx, "routine", off, defaultSHA, &domain.LadoPresenceProof{}, event); err == nil {
		t.Fatal("a proof without a nonce was taken")
	}

	// Another project keeps the default.
	if got, _ := s.GetLadoRoutineSettings(ctx, "other"); got.Disabled || len(got.ExtraCommands) != 0 {
		t.Fatalf("other project = %+v, want the default", got)
	}
}

func TestLadoAutoApprovalRecordListAndPrune(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	seedProject(t, s, "routine")
	rec := sampleRecord("routine")
	rec.Mode = domain.SessionModeChat
	session, err := s.CreateSession(ctx, rec)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	now := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	record := func(project domain.ProjectID, sessionID domain.SessionID, command string, at time.Time) int64 {
		t.Helper()
		id, err := s.InsertLadoAutoApproval(ctx, domain.LadoAutoApproval{
			ProjectID: project, SessionID: sessionID, Harness: domain.HarnessClaudeCode,
			Category: domain.LadoRoutineBuildTest, Command: command, Cwd: "/ws", CreatedAt: at,
		})
		if err != nil {
			t.Fatalf("InsertLadoAutoApproval(%s): %v", command, err)
		}
		return id
	}
	record("routine", session.ID, "old", now.Add(-domain.LadoAutoApprovalRetention-time.Minute))
	record("routine", session.ID, "edge", now.Add(-domain.LadoAutoApprovalRetention))
	record("routine", session.ID, "recent", now.Add(-time.Hour))
	record("routine", "other-session", "elsewhere", now.Add(-2*time.Hour))
	record("other", "other-session", "other project", now.Add(-time.Minute))
	// Through the sink, as ladoroutine.Record stores.
	if err := s.RecordLadoAutoApproval(ctx, domain.LadoAutoApproval{
		ProjectID: "routine", SessionID: session.ID, Harness: domain.HarnessCodex,
		Category: domain.LadoRoutineAOSelf, Command: "ao report --done", Cwd: "/ws", CreatedAt: now,
	}); err != nil {
		t.Fatalf("RecordLadoAutoApproval: %v", err)
	}

	commands := func(list []domain.LadoAutoApproval) []string {
		out := make([]string, 0, len(list))
		for _, a := range list {
			out = append(out, a.Command)
		}
		return out
	}
	list, err := s.ListLadoAutoApprovals(ctx, "routine", "", 100)
	if err != nil {
		t.Fatalf("ListLadoAutoApprovals: %v", err)
	}
	if want := []string{"ao report --done", "recent", "elsewhere", "edge", "old"}; !slices.Equal(commands(list), want) {
		t.Fatalf("project list = %v, want %v", commands(list), want)
	}
	first := list[0]
	if first.ID == 0 || first.ProjectID != "routine" || first.SessionID != session.ID || first.Harness != domain.HarnessCodex ||
		first.Category != domain.LadoRoutineAOSelf || first.Cwd != "/ws" || !first.CreatedAt.Equal(now) {
		t.Fatalf("first record = %+v", first)
	}
	list, _ = s.ListLadoAutoApprovals(ctx, "routine", "", 2)
	if want := []string{"ao report --done", "recent"}; !slices.Equal(commands(list), want) {
		t.Fatalf("limited list = %v, want %v", commands(list), want)
	}
	list, _ = s.ListLadoAutoApprovals(ctx, "routine", session.ID, 100)
	if want := []string{"ao report --done", "recent", "edge", "old"}; !slices.Equal(commands(list), want) {
		t.Fatalf("session list = %v, want %v", commands(list), want)
	}
	list, _ = s.ListLadoAutoApprovals(ctx, "routine", "other-session", 100)
	if want := []string{"elsewhere"}; !slices.Equal(commands(list), want) {
		t.Fatalf("other session in the project = %v, want %v", commands(list), want)
	}
	if _, err := s.ListLadoAutoApprovals(ctx, "routine", "", 0); err == nil {
		t.Fatal("a zero limit was taken")
	}
	if _, err := s.ListLadoAutoApprovals(ctx, "", "", 10); err == nil {
		t.Fatal("a list without a project was taken")
	}

	// A record keeps a long command cut at a character boundary.
	long := strings.Repeat("가", domain.LadoAutoApprovalCommandMaxLen)
	record("routine", session.ID, long, now.Add(time.Minute))
	list, _ = s.ListLadoAutoApprovals(ctx, "routine", session.ID, 1)
	if got := list[0].Command; len(got) > domain.LadoAutoApprovalCommandMaxLen || !utf8.ValidString(got) || !strings.HasPrefix(long, got) || len(got) < domain.LadoAutoApprovalCommandMaxLen-2 {
		t.Fatalf("long command kept %d bytes, valid %v", len(got), utf8.ValidString(got))
	}

	// Bad records are refused.
	for name, a := range map[string]domain.LadoAutoApproval{
		"no project":       {SessionID: session.ID, Category: domain.LadoRoutineRead, Command: "ls"},
		"no session":       {ProjectID: "routine", Category: domain.LadoRoutineRead, Command: "ls"},
		"unknown category": {ProjectID: "routine", SessionID: session.ID, Category: "push", Command: "git push"},
	} {
		if _, err := s.InsertLadoAutoApproval(ctx, a); err == nil {
			t.Fatalf("%s: record was stored", name)
		}
	}

	// The records outlive their session.
	if _, err := s.DeleteSession(ctx, session.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	list, _ = s.ListLadoAutoApprovals(ctx, "routine", session.ID, 100)
	if len(list) != 5 {
		t.Fatalf("after the session was deleted the session lists %d records, want 5", len(list))
	}

	// Pruning deletes only the records older than the retention.
	n, err := s.PruneLadoAutoApprovals(ctx, now)
	if err != nil || n != 1 {
		t.Fatalf("PruneLadoAutoApprovals = %d, %v; want 1", n, err)
	}
	list, _ = s.ListLadoAutoApprovals(ctx, "routine", "", 100)
	if slices.Contains(commands(list), "old") || !slices.Contains(commands(list), "edge") || len(list) != 5 {
		t.Fatalf("after pruning = %v", commands(list))
	}
	var total int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_auto_approvals`).Scan(&total); err != nil || total != 6 {
		t.Fatalf("rows left = %d, %v; want 6", total, err)
	}
	if n, err := s.PruneLadoAutoApprovals(ctx, now); err != nil || n != 0 {
		t.Fatalf("second prune = %d, %v; want 0", n, err)
	}
	if _, err := s.PruneLadoAutoApprovals(ctx, time.Time{}); err == nil {
		t.Fatal("a prune without a time ran")
	}
}
