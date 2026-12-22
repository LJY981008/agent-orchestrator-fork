package report

// LADO fork (#192): the report service's CheckNote hook may refuse a report
// before it is stored.

import (
	"context"
	stderrors "errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

func TestCreateRefusedByCheckNoteStoresNothing(t *testing.T) {
	st := questionWorker()
	refusal := apierr.Invalid(domain.LadoAskQuestionFormatCode, "not a question", nil)
	var gotSession domain.SessionRecord
	var gotState domain.ReportState
	var gotNote string
	created := 0
	svc := New(Deps{
		Store:     st,
		OnCreated: func(context.Context, domain.ReportRecord) { created++ },
		CheckNote: func(_ context.Context, session domain.SessionRecord, state domain.ReportState, note string) error {
			gotSession, gotState, gotNote = session, state, note
			return refusal
		},
	})
	_, err := svc.Create(context.Background(), CreateInput{SessionID: "ao-7", State: domain.ReportNeedsInput, Note: "Tests pass."})
	var apiErr *apierr.Error
	if !stderrors.Is(err, refusal) || !stderrors.As(err, &apiErr) || apiErr.Code != domain.LadoAskQuestionFormatCode {
		t.Fatalf("err = %v, want the hook's error as it is", err)
	}
	if st.created.ID != "" || created != 0 {
		t.Fatalf("a report was stored: %+v (onCreated %d)", st.created, created)
	}
	if gotSession.ID != "ao-7" || gotState != domain.ReportNeedsInput || gotNote != "Tests pass." {
		t.Fatalf("hook got session %q, state %q, note %q", gotSession.ID, gotState, gotNote)
	}
}

func TestCreatePassedByCheckNoteStores(t *testing.T) {
	st := questionWorker()
	calls := 0
	svc := New(Deps{
		Store: st, NewID: func() string { return "rpt_1" },
		CheckNote: func(context.Context, domain.SessionRecord, domain.ReportState, string) error {
			calls++
			return nil
		},
	})
	r, err := svc.Create(context.Background(), CreateInput{SessionID: "ao-7", State: domain.ReportNeedsInput, Note: "Which one?"})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || r.ID != "rpt_1" || st.created.ID != "rpt_1" {
		t.Fatalf("calls = %d, created = %+v", calls, st.created)
	}
}

// The hook runs after the service's own checks: an invalid report, an
// unknown session, a session that is not a worker and a bot's worker are
// refused as before, without asking it.
func TestCheckNoteRunsAfterTheSessionChecks(t *testing.T) {
	for _, tc := range []struct {
		name  string
		store *fakeStore
		input CreateInput
		code  string
	}{
		{"invalid report", questionWorker(), CreateInput{SessionID: "ao-7", State: domain.ReportNeedsInput}, "INVALID_REPORT"},
		{"unknown session", &fakeStore{}, CreateInput{SessionID: "ao-7", State: domain.ReportNeedsInput, Note: "x"}, "SESSION_NOT_FOUND"},
		{"orchestrator", &fakeStore{ok: true, session: domain.SessionRecord{ID: "ao-7", ProjectID: "ao", Kind: domain.KindOrchestrator}},
			CreateInput{SessionID: "ao-7", State: domain.ReportNeedsInput, Note: "x"}, "REPORT_WORKER_REQUIRED"},
		{"bot worker", &fakeStore{ok: true, session: domain.SessionRecord{ID: "ao-7", BotID: "bot", Kind: domain.KindWorker}},
			CreateInput{SessionID: "ao-7", State: domain.ReportNeedsInput, Note: "x"}, "REPORT_BOT_WORKER_UNSUPPORTED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			_, err := New(Deps{Store: tc.store, CheckNote: func(context.Context, domain.SessionRecord, domain.ReportState, string) error {
				calls++
				return nil
			}}).Create(context.Background(), tc.input)
			var apiErr *apierr.Error
			if !stderrors.As(err, &apiErr) || apiErr.Code != tc.code {
				t.Fatalf("err = %v, want %s", err, tc.code)
			}
			if calls != 0 {
				t.Fatalf("hook called %d times", calls)
			}
		})
	}
}

func TestCreateWithoutCheckNoteIsUnchanged(t *testing.T) {
	st := questionWorker()
	r, err := New(Deps{Store: st, NewID: func() string { return "rpt_1" }}).Create(context.Background(), CreateInput{
		SessionID: "ao-7", State: domain.ReportNeedsInput, Note: "Tests pass. (A) merge (B) wait",
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID != "rpt_1" || st.created.Note != "Tests pass. (A) merge (B) wait" {
		t.Fatalf("created = %+v", st.created)
	}
}
