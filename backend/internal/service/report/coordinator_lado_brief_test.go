package report

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LADO fork (#129): the Brief hook swaps a claimed report's note for a short
// notice in the rendered batch only.

const ladoBriefNotice = "LADO notice: #129 worker question - answer it in the app's Ask tab"

func ladoBriefQuestionOnly(_ context.Context, r domain.ReportRecord) (string, bool) {
	if r.State != domain.ReportNeedsInput {
		return "", false
	}
	return ladoBriefNotice, true
}

func ladoBriefStore(now time.Time) *coordinatorStore {
	store := newCoordinatorStore(now)
	store.sessions = []domain.SessionRecord{{ID: "orch", ProjectID: "p", Kind: domain.KindOrchestrator, Mode: domain.SessionModeChat}}
	question := reportAt("ask", "worker", now, now, "Which database should the migration target, staging or prod?")
	question.State = domain.ReportNeedsInput
	store.add(question)
	store.add(reportAt("progress", "worker", now.Add(time.Second), now, "tests pass"))
	return store
}

func TestCoordinatorLadoBriefReplacesNoteInSubmit(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	store := ladoBriefStore(now)
	delivery := &coordinatorDelivery{}
	var seen []domain.ReportState
	c := NewCoordinator(CoordinatorDeps{
		Store: store, Delivery: delivery,
		Now:      func() time.Time { return now },
		NewToken: func() string { return "brief-token" },
		Brief: func(ctx context.Context, r domain.ReportRecord) (string, bool) {
			seen = append(seen, r.State)
			return ladoBriefQuestionOnly(ctx, r)
		},
	})
	if _, err := c.RunDue(context.Background()); err != nil {
		t.Fatal(err)
	}
	subs := delivery.submitted()
	if len(subs) != 1 {
		t.Fatalf("submissions = %#v, want one", subs)
	}
	msg := subs[0].message
	if strings.Contains(msg, "Which database") {
		t.Fatalf("submit body keeps the question text: %q", msg)
	}
	if !strings.Contains(msg, "[needs_input] [worker](ao://sessions/p/worker)\n"+ladoBriefNotice) {
		t.Fatalf("submit body lacks the notice: %q", msg)
	}
	if !strings.Contains(msg, "tests pass") {
		t.Fatalf("submit body lost the unbriefed report: %q", msg)
	}
	if len(seen) != 2 {
		t.Fatalf("Brief called for %v, want both reports", seen)
	}
	// Stored reports keep the original note and are acknowledged by the token.
	if store.acked != 2 {
		t.Fatalf("acknowledged = %d, want 2", store.acked)
	}
	for _, r := range store.reports {
		if r.ClaimToken != "brief-token" || r.DeliveryState != domain.ReportAcknowledged {
			t.Fatalf("report %s token %q state %s", r.ID, r.ClaimToken, r.DeliveryState)
		}
		if r.ID == "ask" && !strings.HasPrefix(r.Note, "Which database") {
			t.Fatalf("stored note changed: %q", r.Note)
		}
	}
}

func TestCoordinatorLadoBriefReplacesNoteInPiggyback(t *testing.T) {
	now := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	store := ladoBriefStore(now)
	c := NewCoordinator(CoordinatorDeps{
		Store: store, Delivery: &coordinatorDelivery{},
		Now:      func() time.Time { return now },
		NewToken: func() string { return "piggy-token" },
		Brief:    ladoBriefQuestionOnly,
	})
	batch, err := c.PreparePiggyback(context.Background(), "orch")
	if err != nil || len(batch.Reports) != 2 {
		t.Fatalf("prepare = %#v, err = %v", batch, err)
	}
	combined := batch.AppendToUserMessage("hello")
	if strings.Contains(combined, "Which database") || !strings.Contains(combined, ladoBriefNotice) {
		t.Fatalf("piggyback text = %q", combined)
	}
	if !strings.Contains(combined, "tests pass") {
		t.Fatalf("piggyback lost the unbriefed report: %q", combined)
	}
	if err := c.AcceptPiggyback(context.Background(), batch, ""); err != nil {
		t.Fatal(err)
	}
	if store.acked != 2 {
		t.Fatalf("acknowledged = %d, want 2", store.acked)
	}
	for _, r := range store.reports {
		if r.ClaimToken != "piggy-token" || r.DeliveryState != domain.ReportAcknowledged {
			t.Fatalf("report %s token %q state %s", r.ID, r.ClaimToken, r.DeliveryState)
		}
	}
}

func TestCoordinatorLadoBriefFalseOrNilKeepsRender(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	render := func(brief func(context.Context, domain.ReportRecord) (string, bool)) string {
		t.Helper()
		c := NewCoordinator(CoordinatorDeps{
			Store: ladoBriefStore(now), Delivery: &coordinatorDelivery{},
			Now:      func() time.Time { return now },
			NewToken: func() string { return "t" },
			Brief:    brief,
		})
		batch, err := c.PreparePiggyback(context.Background(), "orch")
		if err != nil || len(batch.Reports) != 2 {
			t.Fatalf("prepare = %#v, err = %v", batch, err)
		}
		return batch.Render()
	}
	withNil := render(nil)
	if !strings.Contains(withNil, "Which database should the migration target, staging or prod?") {
		t.Fatalf("nil Brief render = %q", withNil)
	}
	withFalse := render(func(context.Context, domain.ReportRecord) (string, bool) { return "ignored", false })
	if withFalse != withNil {
		t.Fatalf("false Brief render = %q, want %q", withFalse, withNil)
	}
}
