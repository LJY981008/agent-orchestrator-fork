package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func ladoUpstreamEvent(project domain.ProjectID, at time.Time) domain.LadoAuditEvent {
	return domain.LadoAuditEvent{At: at, Actor: "human", Action: domain.LadoAuditUpstreamSyncChanged, SubjectKind: "project",
		SubjectID: string(project), Payload: json.RawMessage(`{"remote":"upstream"}`)}
}

// The settings, the last check and the sync task are written apart: saving
// the settings keeps the other two, and a check keeps the sync task.
func TestLadoUpstreamSyncWritesStayApart(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	read := func(project domain.ProjectID) domain.LadoUpstreamSync {
		t.Helper()
		got, err := s.LadoUpstreamSync(ctx, project)
		if err != nil {
			t.Fatalf("LadoUpstreamSync(%q): %v", project, err)
		}
		return got
	}

	if got, want := read("mer"), domain.DefaultLadoUpstreamSync("mer"); got != want {
		t.Fatalf("settings before any save = %+v, want the defaults %+v", got, want)
	}
	if err := s.RecordLadoUpstreamCheck(ctx, "mer", domain.LadoUpstreamCheck{At: at, Outcome: domain.LadoUpstreamUpToDate}); !errors.Is(err, domain.ErrLadoUpstreamSyncNotFound) {
		t.Fatalf("a check before any save = %v, want not found", err)
	}
	if err := s.SetLadoUpstreamSyncTask(ctx, "mer", "task-1", ""); !errors.Is(err, domain.ErrLadoUpstreamSyncNotFound) {
		t.Fatalf("a sync task before any save = %v, want not found", err)
	}

	settings := domain.DefaultLadoUpstreamSync("mer")
	settings.Remote, settings.RemoteURL, settings.CheckEnabled, settings.IntervalDays = "upstream", "https://github.com/acme/up.git", true, 14
	settings.CommitThreshold, settings.OverlapThreshold = 150, 3
	stored, err := s.SetLadoUpstreamSync(ctx, settings, ladoUpstreamEvent("mer", at))
	if err != nil {
		t.Fatalf("SetLadoUpstreamSync: %v", err)
	}
	want := settings
	want.UpdatedAt = at
	if stored != want || read("mer") != want {
		t.Fatalf("stored = %+v, read %+v, want %+v", stored, read("mer"), want)
	}

	if err := s.SetLadoUpstreamSyncTask(ctx, "mer", "task-1", "github:acme/fork#136"); err != nil {
		t.Fatalf("SetLadoUpstreamSyncTask: %v", err)
	}
	check := domain.LadoUpstreamCheck{At: at.Add(time.Hour), UpstreamSHA: strings.Repeat("c", 40), BaseSHA: strings.Repeat("b", 40),
		NewCommits: 30, OverlapFiles: 2, Outcome: domain.LadoUpstreamNotified}
	if err := s.RecordLadoUpstreamCheck(ctx, "mer", check); err != nil {
		t.Fatalf("RecordLadoUpstreamCheck: %v", err)
	}
	got := read("mer")
	if got.SyncTaskID != "task-1" || got.SyncIssueRef != "github:acme/fork#136" {
		t.Fatalf("after a check the sync task = %q %q, want it kept", got.SyncTaskID, got.SyncIssueRef)
	}
	if got.LastCheck == nil || *got.LastCheck != check {
		t.Fatalf("last check = %+v, want %+v", got.LastCheck, check)
	}

	// Saving the settings again keeps the task and the check.
	settings.CheckEnabled = false
	if _, err := s.SetLadoUpstreamSync(ctx, settings, ladoUpstreamEvent("mer", at.Add(2*time.Hour))); err != nil {
		t.Fatalf("save again: %v", err)
	}
	got = read("mer")
	if got.CheckEnabled || got.SyncTaskID != "task-1" || got.LastCheck == nil || *got.LastCheck != check || !got.UpdatedAt.Equal(at.Add(2*time.Hour)) {
		t.Fatalf("after saving again = %+v", got)
	}

	// A failed check keeps the task too, with its reason cut.
	failed := domain.LadoUpstreamCheck{At: at.Add(3 * time.Hour), Outcome: domain.LadoUpstreamCheckError, Error: strings.Repeat("e", 1200)}
	if err := s.RecordLadoUpstreamCheck(ctx, "mer", failed); err != nil {
		t.Fatalf("record a failed check: %v", err)
	}
	got = read("mer")
	if got.SyncTaskID != "task-1" || got.LastCheck.Outcome != domain.LadoUpstreamCheckError || len(got.LastCheck.Error) != 1000 || got.LastCheck.NewCommits != 0 {
		t.Fatalf("after a failed check = %+v %+v", got, got.LastCheck)
	}
	if err := s.SetLadoUpstreamSyncTask(ctx, "mer", "", ""); err != nil || read("mer").SyncTaskID != "" {
		t.Fatalf("clear the sync task: %v", err)
	}

	var audits int
	if err := raw.QueryRow(`SELECT COUNT(*) FROM lado_audit_events WHERE action = 'upstream_sync.changed' AND subject_id = 'mer'`).Scan(&audits); err != nil || audits != 2 {
		t.Fatalf("audit events = %d (%v), want 2: only the saves", audits, err)
	}
	if got := read("other"); got != domain.DefaultLadoUpstreamSync("other") {
		t.Fatalf("another project = %+v, want the defaults", got)
	}
}

// Refused settings keep nothing and append no audit event; turning the
// remote off drops its URL.
func TestLadoUpstreamSyncRefusals(t *testing.T) {
	s, raw := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	valid := domain.DefaultLadoUpstreamSync("mer")
	valid.Remote, valid.RemoteURL = "upstream", "https://github.com/acme/up.git"
	for field, edit := range map[string]func(*domain.LadoUpstreamSync){
		"remote":           func(v *domain.LadoUpstreamSync) { v.Remote = "up stream" },
		"remoteUrl":        func(v *domain.LadoUpstreamSync) { v.RemoteURL = "" },
		"intervalDays":     func(v *domain.LadoUpstreamSync) { v.IntervalDays = 31 },
		"commitThreshold":  func(v *domain.LadoUpstreamSync) { v.CommitThreshold = 0 },
		"overlapThreshold": func(v *domain.LadoUpstreamSync) { v.OverlapThreshold = -1 },
	} {
		v := valid
		edit(&v)
		_, err := s.SetLadoUpstreamSync(ctx, v, ladoUpstreamEvent("mer", at))
		var invalid *domain.LadoUpstreamSyncInvalidError
		if !errors.As(err, &invalid) || invalid.Field != field || !errors.Is(err, domain.ErrLadoUpstreamSyncInvalid) {
			t.Errorf("%s: err = %v, want invalid %s", field, err, field)
		}
	}
	var n int
	if err := raw.QueryRow(`SELECT (SELECT COUNT(*) FROM lado_upstream_sync) + (SELECT COUNT(*) FROM lado_audit_events)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after refusals = %d (%v), want 0", n, err)
	}

	off := valid
	off.Remote = ""
	stored, err := s.SetLadoUpstreamSync(ctx, off, ladoUpstreamEvent("mer", at))
	if err != nil || stored.Remote != "" || stored.RemoteURL != "" || stored.Enabled() {
		t.Fatalf("settings without a remote = %+v (%v), want no URL", stored, err)
	}
	if err := s.RecordLadoUpstreamCheck(ctx, "mer", domain.LadoUpstreamCheck{At: at, Outcome: "done"}); err == nil {
		t.Fatal("an unknown outcome was recorded")
	}
	if err := s.RecordLadoUpstreamCheck(ctx, "mer", domain.LadoUpstreamCheck{Outcome: domain.LadoUpstreamUpToDate}); err == nil {
		t.Fatal("a check without a time was recorded")
	}
}

// The periodic check lists the settings with an upstream and the check on.
func TestListCheckedLadoUpstreamSyncs(t *testing.T) {
	s, _ := openLadoAuditStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		project domain.ProjectID
		remote  string
		check   bool
	}{{"b", "upstream", true}, {"a", "upstream", true}, {"c", "upstream", false}, {"d", "", true}} {
		v := domain.DefaultLadoUpstreamSync(tc.project)
		v.Remote, v.CheckEnabled = tc.remote, tc.check
		if tc.remote != "" {
			v.RemoteURL = "https://github.com/acme/up.git"
		}
		if _, err := s.SetLadoUpstreamSync(ctx, v, ladoUpstreamEvent(tc.project, at)); err != nil {
			t.Fatalf("save %s: %v", tc.project, err)
		}
	}
	got, err := s.ListCheckedLadoUpstreamSyncs(ctx)
	if err != nil || len(got) != 2 || got[0].ProjectID != "a" || got[1].ProjectID != "b" {
		t.Fatalf("ListCheckedLadoUpstreamSyncs = %+v (%v), want a and b", got, err)
	}
}

// The execution summary's UpstreamSync follows the current head's record:
// true for commit_messages details with upstream.sync, false for a commit
// subject with the same characters, which the JSON escapes.
func TestLadoUpstreamSyncVerificationSummary(t *testing.T) {
	s := openLadoVerifyStore(t)
	ctx := context.Background()
	at := ladoVerifyAt
	summary := func(session domain.SessionID) domain.LadoExecutionVerification {
		t.Helper()
		read, _, err := s.LadoExecution(ctx, session)
		if err != nil {
			t.Fatalf("LadoExecution(%s): %v", session, err)
		}
		return read.Verification
	}

	synced := mustLadoExecution(t, s, "1", at, false)
	syncURL := mustWriteLadoMergeablePR(t, s, synced.SessionID, 7, domain.PRStateOpen, ladoHead('a'), domain.MergeMergeable, at)
	syncItem := mustLadoVerifyItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyPass, "", domain.LadoCommitMessagesDetails{
		Commits:  []domain.LadoVerifyCommit{{SHA: ladoHead('a'), Subject: "chore: upstream 병합", Result: "ok", Merge: true}},
		Upstream: &domain.LadoCommitUpstream{Sync: true, Ref: "refs/remotes/upstream/main", SHA: ladoHead('c'), Excluded: 12},
	})
	record := ladoVerification(t, synced.SessionID, syncURL, ladoHead('a'), at, syncItem)
	if ok, err := record.UpstreamSync(); err != nil || !ok {
		t.Fatalf("the record's UpstreamSync = %v (%v), want true", ok, err)
	}
	mustUpsertLadoVerification(t, s, record)
	if got := summary(synced.SessionID); !got.UpstreamSync || got.HeadSHA != ladoHead('a') {
		t.Fatalf("summary of the sync PR = %+v, want UpstreamSync", got)
	}
	// A new head without a record says nothing about the sync.
	mustWriteLadoMergeablePR(t, s, synced.SessionID, 7, domain.PRStateOpen, ladoHead('b'), domain.MergeMergeable, at.Add(time.Minute))
	if got := summary(synced.SessionID); got.UpstreamSync {
		t.Fatalf("summary after a new head = %+v, want no UpstreamSync", got)
	}

	lookalike := mustLadoExecution(t, s, "2", at, false)
	lookURL := mustWriteLadoMergeablePR(t, s, lookalike.SessionID, 8, domain.PRStateOpen, ladoHead('d'), domain.MergeMergeable, at)
	lookItem := mustLadoVerifyItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyPass, "", domain.LadoCommitMessagesDetails{
		Commits: []domain.LadoVerifyCommit{{SHA: ladoHead('d'), Subject: `fix: "upstream":{"sync":true} 흉내`, Result: "ok"}},
	})
	mustUpsertLadoVerification(t, s, ladoVerification(t, lookalike.SessionID, lookURL, ladoHead('d'), at, lookItem))
	if got := summary(lookalike.SessionID); got.UpstreamSync || got.HeadSHA != ladoHead('d') {
		t.Fatalf("summary of a look-alike subject = %+v, want no UpstreamSync", got)
	}

	failed := mustLadoExecution(t, s, "3", at, false)
	failURL := mustWriteLadoMergeablePR(t, s, failed.SessionID, 9, domain.PRStateOpen, ladoHead('e'), domain.MergeMergeable, at)
	failItem := mustLadoVerifyItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyPass, "", domain.LadoCommitMessagesDetails{
		Upstream: &domain.LadoCommitUpstream{Ref: "refs/remotes/upstream/main", Error: domain.LadoUpstreamErrorRemoteChanged},
	})
	mustUpsertLadoVerification(t, s, ladoVerification(t, failed.SessionID, failURL, ladoHead('e'), at, failItem))
	if got := summary(failed.SessionID); got.UpstreamSync {
		t.Fatalf("summary of an upstream error = %+v, want no UpstreamSync", got)
	}
}
