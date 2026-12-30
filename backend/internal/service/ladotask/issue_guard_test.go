package ladotask

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// issueGuardSession records a session of kind in the demo project.
func issueGuardSession(t *testing.T, pf *planFixture, kind domain.SessionKind, clientRequestID string) domain.SessionID {
	t.Helper()
	rec, err := pf.store.CreateSession(context.Background(), domain.SessionRecord{
		ProjectID: "demo", Kind: kind, Harness: domain.HarnessClaudeCode,
		ClientRequestID: clientRequestID, ClientRequestHash: strings.Repeat("e", 64), CreatedAt: pf.now, UpdatedAt: pf.now,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return rec.ID
}

// issueWriteBlocks returns the payloads of the lado.issue_write_blocked
// audit events, oldest first, after checking each event's actor and
// subject.
func (pf *planFixture) issueWriteBlocks(t *testing.T) []map[string]any {
	t.Helper()
	rows, err := pf.raw.Query(`SELECT actor, subject_kind, subject_id, payload_json FROM lado_audit_events WHERE action = ? ORDER BY id`, LadoAuditIssueWriteBlocked)
	if err != nil {
		t.Fatalf("read audit events: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var events []map[string]any
	for rows.Next() {
		var actor, kind, subject, raw string
		if err := rows.Scan(&actor, &kind, &subject, &raw); err != nil {
			t.Fatalf("scan audit event: %v", err)
		}
		if actor != "lado" || kind != "task" || subject != string(pf.task.ID) {
			t.Fatalf("audit event by %q on %s %s, want lado on task %s", actor, kind, subject, pf.task.ID)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			t.Fatalf("decode audit payload %s: %v", raw, err)
		}
		events = append(events, payload)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read audit events: %v", err)
	}
	return events
}

func (pf *planFixture) checkIssueWrite(t *testing.T, in IssueWriteCheck) IssueWriteDecision {
	t.Helper()
	decision, err := pf.svc.CheckIssueWrite(context.Background(), in)
	if err != nil {
		t.Fatalf("CheckIssueWrite(%+v): %v", in, err)
	}
	return decision
}

// A task with a plan revision refuses its issue's comments and edits to the
// project's orchestrator, records each refusal and tells the orchestrator to
// ask for a plan change instead.
func TestCheckIssueWriteBlocksATaskWithAPlan(t *testing.T) {
	pf := newPlanFixture(t)
	orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
	rev := pf.planned(t)

	got := pf.checkIssueWrite(t, IssueWriteCheck{SessionID: orchestrator, Provider: domain.TrackerProviderGitHub, Repo: "acme/demo", Number: 1, Action: IssueWriteComment})
	if !got.Blocked || got.TaskID != pf.task.ID || got.Issue != pf.task.IssueRef || got.Revision != rev.Number || rev.Number != 1 {
		t.Fatalf("decision = %+v, want the task's revision %d blocked", got, rev.Number)
	}
	for _, want := range []string{"issue_edited", "/api/v1/lado/tasks/" + string(pf.task.ID) + "/plan-requests", "note", domain.LadoIssueWriteAlternative(), "plan revision 1"} {
		if !strings.Contains(got.Message, want) {
			t.Errorf("message %q lacks %q", got.Message, want)
		}
	}

	// The repository compares without case and may be left out; an edit is
	// refused as a comment is.
	for _, repo := range []string{"ACME/Demo", ""} {
		if got := pf.checkIssueWrite(t, IssueWriteCheck{SessionID: orchestrator, Provider: domain.TrackerProviderGitHub, Repo: repo, Number: 1, Action: IssueWriteEdit}); !got.Blocked {
			t.Fatalf("repo %q: decision = %+v, want blocked", repo, got)
		}
	}

	events := pf.issueWriteBlocks(t)
	if len(events) != 3 {
		t.Fatalf("%d audit events, want one per refusal", len(events))
	}
	want := map[string]any{"sessionId": string(orchestrator), "issue": string(pf.task.IssueRef), "action": "comment", "revision": float64(1)}
	for key, value := range want {
		if events[0][key] != value {
			t.Fatalf("audit payload %v, want %v", events[0], want)
		}
	}
	if events[1]["action"] != "edit" {
		t.Fatalf("second audit payload %v, want the edit", events[1])
	}
}

// A plan request still waiting for the first revision refuses writes too:
// the revision it brings would arrive already edited.
func TestCheckIssueWriteBlocksAPendingPlanRequest(t *testing.T) {
	pf := newPlanFixture(t)
	orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
	pf.legacyRequest(t, "", "", true)

	got := pf.checkIssueWrite(t, IssueWriteCheck{SessionID: orchestrator, Provider: domain.TrackerProviderGitHub, Repo: "acme/demo", Number: 1, Action: IssueWriteComment})
	if !got.Blocked || got.Revision != 0 || !strings.Contains(got.Message, "waiting for its first plan") {
		t.Fatalf("decision = %+v, want blocked while the request waits", got)
	}
	if n := len(pf.issueWriteBlocks(t)); n != 1 {
		t.Fatalf("%d audit events, want 1", n)
	}
}

// Writes LADO lets through: a draft without a plan request, another
// repository's issue of the same number, another provider or number, a
// session that is not an orchestrator, a project out of LADO mode, and a
// closed or completed task.
func TestCheckIssueWriteAllows(t *testing.T) {
	ctx := context.Background()
	check := func(session domain.SessionID) IssueWriteCheck {
		return IssueWriteCheck{SessionID: session, Provider: domain.TrackerProviderGitHub, Repo: "acme/demo", Number: 1, Action: IssueWriteComment}
	}
	allowed := func(t *testing.T, pf *planFixture, in IssueWriteCheck) {
		t.Helper()
		if got := pf.checkIssueWrite(t, in); got.Blocked || got.Message != "" || got.TaskID != "" {
			t.Fatalf("CheckIssueWrite(%+v) = %+v, want allowed", in, got)
		}
	}

	t.Run("draft", func(t *testing.T) {
		pf := newPlanFixture(t)
		allowed(t, pf, check(issueGuardSession(t, pf, domain.KindOrchestrator, "")))
	})

	t.Run("other issue", func(t *testing.T) {
		pf := newPlanFixture(t)
		orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
		pf.planned(t)
		other := check(orchestrator)
		other.Repo = "acme/other"
		allowed(t, pf, other)
		other = check(orchestrator)
		other.Number = 2
		allowed(t, pf, other)
		other = check(orchestrator)
		other.Provider = domain.TrackerProviderGitLab
		allowed(t, pf, other)
	})

	t.Run("not an orchestrator", func(t *testing.T) {
		pf := newPlanFixture(t)
		pf.planned(t)
		allowed(t, pf, check(issueGuardSession(t, pf, domain.KindWorker, "lado:lado-queue-1/1")))
		allowed(t, pf, check("no-such-session"))
	})

	t.Run("not LADO", func(t *testing.T) {
		pf := newPlanFixture(t)
		orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
		pf.planned(t)
		if _, err := pf.store.SetLadoMode(ctx, "demo", false, pf.now); err != nil {
			t.Fatal(err)
		}
		allowed(t, pf, check(orchestrator))
	})

	t.Run("closed unmerged", func(t *testing.T) {
		pf := newPlanFixture(t)
		orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
		pf.planned(t)
		task := pf.latest(t)
		closed := task.Issue
		closed.State = domain.IssueDone
		if err := pf.store.ObserveLadoTaskIssue(ctx, task.ID, closed, pf.now); err != nil {
			t.Fatal(err)
		}
		if state := pf.latest(t).State(); state != domain.LadoTaskClosedUnmerged {
			t.Fatalf("state = %s, want closed_unmerged", state)
		}
		allowed(t, pf, check(orchestrator))
	})

	t.Run("completed", func(t *testing.T) {
		pf := newPlanFixture(t)
		orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
		rev := pf.planned(t)
		if _, err := pf.svc.ApprovePlan(ctx, rev.ID, rev.SHA256, policyA, pf.proof(rev.ID)); err != nil {
			t.Fatalf("ApprovePlan: %v", err)
		}
		merged := pf.run(t, pf.claim(t))
		if err := pf.store.WritePR(ctx, domain.PullRequest{URL: "https://github.com/acme/demo/pull/9", SessionID: merged, Number: 9, Merged: true, UpdatedAt: pf.now}, nil, nil); err != nil {
			t.Fatalf("WritePR: %v", err)
		}
		if state := pf.latest(t).State(); state != domain.LadoTaskCompleted {
			t.Fatalf("state = %s, want completed", state)
		}
		allowed(t, pf, check(orchestrator))
	})

	t.Run("cancelled", func(t *testing.T) {
		pf := newPlanFixture(t)
		orchestrator := issueGuardSession(t, pf, domain.KindOrchestrator, "")
		pf.planned(t)
		if _, err := pf.svc.Cancel(ctx, pf.task.ID); err != nil {
			t.Fatalf("Cancel: %v", err)
		}
		allowed(t, pf, check(orchestrator))
	})
}

func TestCheckIssueWriteRefusesAnUnreadableCheck(t *testing.T) {
	pf := newPlanFixture(t)
	good := IssueWriteCheck{SessionID: "s-1", Provider: domain.TrackerProviderGitHub, Repo: "acme/demo", Number: 1, Action: IssueWriteComment}
	for field, change := range map[string]func(*IssueWriteCheck){
		"sessionId": func(c *IssueWriteCheck) { c.SessionID = " " },
		"provider":  func(c *IssueWriteCheck) { c.Provider = "bitbucket" },
		"number":    func(c *IssueWriteCheck) { c.Number = 0 },
		"action":    func(c *IssueWriteCheck) { c.Action = "close" },
		"repo":      func(c *IssueWriteCheck) { c.Repo = "acme/demo#1" },
	} {
		in := good
		change(&in)
		_, err := pf.svc.CheckIssueWrite(context.Background(), in)
		var apiErr *apierr.Error
		if apiCode(err) != LadoIssueWriteCheckInvalid || apiKind(err) != apierr.KindInvalid {
			t.Fatalf("%s: err = %v, want %s", field, err, LadoIssueWriteCheckInvalid)
		}
		if !errors.As(err, &apiErr) || apiErr.Details["field"] != field {
			t.Fatalf("%s: details = %+v", field, apiErr)
		}
	}
}
