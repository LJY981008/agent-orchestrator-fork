package report

import (
	"context"
	stderrors "errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

type fakeQuestions struct {
	calls     int
	session   domain.SessionRecord
	rec       domain.ReportRecord
	questions []string
}

func (f *fakeQuestions) CreateReportWithQuestions(_ context.Context, session domain.SessionRecord, rec domain.ReportRecord, questions []string) (domain.ReportRecord, error) {
	f.calls++
	f.session, f.rec, f.questions = session, rec, questions
	return rec, nil
}

func questionWorker() *fakeStore {
	return &fakeStore{ok: true, session: domain.SessionRecord{ID: "ao-7", ProjectID: "ao", Kind: domain.KindWorker}}
}

func requireInvalidQuestions(t *testing.T, err error) {
	t.Helper()
	var apiErr *apierr.Error
	if !stderrors.As(err, &apiErr) || apiErr.Code != domain.InvalidReportQuestions || apiErr.Kind != apierr.KindInvalid {
		t.Fatalf("err = %v, want 400 %s", err, domain.InvalidReportQuestions)
	}
}

func TestCreateWithoutQuestionsKeepsTheStorePath(t *testing.T) {
	st := questionWorker()
	hook := &fakeQuestions{}
	r, err := New(Deps{Store: st, Questions: hook, NewID: func() string { return "rpt_1" }}).Create(context.Background(), CreateInput{
		SessionID: "ao-7", State: domain.ReportDone, Note: "done",
	})
	if err != nil {
		t.Fatal(err)
	}
	if hook.calls != 0 || st.created.ID != "rpt_1" || r.ID != "rpt_1" {
		t.Fatalf("hook calls = %d, store created = %+v", hook.calls, st.created)
	}
}

func TestCreateRefusesQuestionsOutsideADoneReport(t *testing.T) {
	for _, tc := range []struct {
		name  string
		hook  Questions
		input CreateInput
	}{
		{"checkpoint", &fakeQuestions{}, CreateInput{State: domain.ReportCheckpoint, Note: "half", Questions: []string{"q"}}},
		{"needs input", &fakeQuestions{}, CreateInput{State: domain.ReportNeedsInput, Note: "which?", Questions: []string{"q"}}},
		{"no state", &fakeQuestions{}, CreateInput{Message: "status", Questions: []string{"q"}}},
		{"no LADO hook", nil, CreateInput{State: domain.ReportDone, Note: "done", Questions: []string{"q"}}},
		{"blank question", &fakeQuestions{}, CreateInput{State: domain.ReportDone, Note: "done", Questions: []string{" \n"}}},
		{"too many", &fakeQuestions{}, CreateInput{State: domain.ReportDone, Note: "done", Questions: []string{"1", "2", "3", "4", "5", "6"}}},
		{"too long", &fakeQuestions{}, CreateInput{State: domain.ReportDone, Note: "done", Questions: []string{strings.Repeat("가", domain.LadoReportQuestionMaxRunes+1)}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := questionWorker()
			created := 0
			tc.input.SessionID = "ao-7"
			_, err := New(Deps{Store: st, Questions: tc.hook, OnCreated: func(context.Context, domain.ReportRecord) { created++ }}).Create(context.Background(), tc.input)
			requireInvalidQuestions(t, err)
			if st.created.ID != "" || created != 0 {
				t.Fatalf("a report was stored: %+v (onCreated %d)", st.created, created)
			}
			if hook, ok := tc.hook.(*fakeQuestions); ok && hook.calls != 0 {
				t.Fatalf("hook called %d times", hook.calls)
			}
		})
	}
}

func TestCreateDoneWithQuestionsSettlesLikeDone(t *testing.T) {
	now := time.Date(2026, 12, 17, 1, 2, 3, 0, time.UTC)
	st := questionWorker()
	hook := &fakeQuestions{}
	var seen []domain.ReportRecord
	s := New(Deps{Store: st, Questions: hook, Now: func() time.Time { return now }, NewID: func() string { return "rpt_q" },
		OnCreated: func(_ context.Context, r domain.ReportRecord) { seen = append(seen, r) }})
	questions := []string{"  keep\nas is ", "second?"}
	r, err := s.Create(context.Background(), CreateInput{SessionID: "ao-7", State: domain.ReportDone, Note: "finished", Questions: questions})
	if err != nil {
		t.Fatal(err)
	}
	if st.created.ID != "" {
		t.Fatalf("plain store path used: %+v", st.created)
	}
	if hook.calls != 1 || hook.session.ID != "ao-7" || !slices.Equal(hook.questions, questions) {
		t.Fatalf("hook = %+v", hook)
	}
	settles := now.Add(domain.ReportSettlementWindow)
	if r.ID != "rpt_q" || r.State != domain.ReportDone || !r.SettlementDeadline.Equal(settles) || !r.AvailableAt.Equal(settles) || r.DeliveryState != domain.ReportPending {
		t.Fatalf("report = %+v", r)
	}
	if len(seen) != 1 || seen[0].ID != "rpt_q" {
		t.Fatalf("onCreated = %+v", seen)
	}
}
