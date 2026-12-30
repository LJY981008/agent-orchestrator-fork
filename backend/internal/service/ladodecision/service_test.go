package ladodecision

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type fakeStore struct {
	plans        []PlanApproval
	integrations []IntegrationApproval
	asks         []AskAnswer
	reports      []NeedsInputReport
	chats        []ChatRequest
	questions    []ReportQuestion
	applies      []DBChangeRequest
	handled      []Handled
	messages     []UserMessage
	calls        int
}

func (f *fakeStore) ListLadoDecisionPlanApprovals(context.Context, time.Time, time.Time) ([]PlanApproval, error) {
	f.calls++
	return f.plans, nil
}

func (f *fakeStore) ListLadoDecisionIntegrationApprovals(context.Context, time.Time, time.Time) ([]IntegrationApproval, error) {
	return f.integrations, nil
}

func (f *fakeStore) ListLadoDecisionAskAnswers(context.Context, time.Time, time.Time) ([]AskAnswer, error) {
	return f.asks, nil
}

func (f *fakeStore) ListLadoDecisionNeedsInputReports(context.Context, []domain.SessionID, time.Time) ([]NeedsInputReport, error) {
	return f.reports, nil
}

func (f *fakeStore) ListLadoDecisionChatRequests(context.Context, []domain.SessionID, []string) ([]ChatRequest, error) {
	return f.chats, nil
}

func (f *fakeStore) ListLadoDecisionReportQuestions(context.Context, []string) ([]ReportQuestion, error) {
	return f.questions, nil
}

func (f *fakeStore) ListLadoDecisionDBChangeRequests(context.Context, time.Time, time.Time) ([]DBChangeRequest, error) {
	return f.applies, nil
}

func (f *fakeStore) ListLadoDecisionHandled(context.Context, time.Time) ([]Handled, error) {
	f.calls++
	return f.handled, nil
}

func (f *fakeStore) ListLadoDecisionUserMessages(context.Context, time.Time, time.Time) ([]UserMessage, error) {
	return f.messages, nil
}

// Two local (KST) days. Day one has four decisions in alternating projects:
// the first pair are both handled in my turn, the second has one handled and
// the third none, so only the first pair leaves outsideMyTurn. Day two, which
// starts at 15:00 UTC, has a bundle of two approvals (one handled) counted as
// one decision and a report question answered 45 seconds later.
func TestMetricsCountsDecisionsWaitsSwitchesAndStatusMessages(t *testing.T) {
	kst := time.FixedZone("KST", 9*3600)
	utc := func(day, hour, minute, second int) time.Time {
		return time.Date(2026, 12, day, hour, minute, second, 0, time.UTC)
	}
	from, to := time.Date(2026, 12, 1, 0, 0, 0, 0, kst), time.Date(2026, 12, 3, 0, 0, 0, 0, kst)
	p1 := PlanApproval{ID: "p1", ProjectID: "a", ApprovedAt: utc(1, 1, 0, 0), RevisionCreatedAt: utc(1, 0, 0, 0)}
	store := &fakeStore{
		plans: []PlanApproval{
			p1, p1,
			{ID: "b1", ProjectID: "a", ApprovedAt: utc(1, 16, 0, 0), RevisionCreatedAt: utc(1, 14, 0, 0), BundleID: "bundle"},
			{ID: "b2", ProjectID: "a", ApprovedAt: utc(1, 16, 0, 10), RevisionCreatedAt: utc(1, 14, 30, 0), BundleID: "bundle"},
		},
		integrations: []IntegrationApproval{{ID: "i1", ProjectID: "b", ApprovedAt: utc(1, 1, 0, 30), VerifiedAt: utc(1, 0, 30, 0)}},
		asks: []AskAnswer{
			{ID: "ask-other", ProjectID: "a", SessionID: "s", AskKey: "chat:req-8", Kind: domain.LadoAskChatApproval, Outcome: domain.LadoAskResolved, CreatedAt: utc(1, 1, 30, 0)},
			{ID: "ask-chat", ProjectID: "a", SessionID: "s", AskKey: "chat:req-9", Kind: domain.LadoAskChatApproval, Outcome: domain.LadoAskAnswered, CreatedAt: utc(1, 2, 0, 0)},
			{ID: "ask-rq", ProjectID: "a", SessionID: "s", AskKey: "rq:q-1", Kind: domain.LadoAskReportQuestion, Outcome: domain.LadoAskAnswered, CreatedAt: utc(1, 16, 0, 45)},
		},
		chats: []ChatRequest{
			{SessionID: "s", RequestID: "req-9", CreatedAt: utc(1, 1, 55, 0)},
			{SessionID: "s", RequestID: "req-9", CreatedAt: utc(1, 1, 50, 0)},
		},
		questions: []ReportQuestion{{ID: "q-1", CreatedAt: utc(1, 16, 0, 0)}},
		applies:   []DBChangeRequest{{At: utc(1, 2, 59, 0), RunID: "run-1", ProjectID: "b", RunCreatedAt: utc(1, 2, 0, 0), UsedAt: utc(1, 3, 0, 0)}},
		handled: []Handled{
			{"plan_approval", "p1"}, {"plan_approval", "p1"}, {"integration_approval", "i1"},
			{"plan_approval", "b2"}, {"ask_answer", "ask-other"},
		},
		messages: []UserMessage{
			{CreatedAt: utc(1, 5, 0, 0), Text: "진행 상황 어때?"},
			{CreatedAt: utc(1, 5, 0, 0), Text: "진행 상황 어때?"},
			{CreatedAt: utc(1, 6, 0, 0), Text: "What's the status?"},
			{CreatedAt: utc(1, 7, 0, 0), Text: "고마워"},
		},
	}
	m, err := New(Deps{Store: store, Location: kst}).Metrics(context.Background(), Query{From: from, To: to})
	if err != nil {
		t.Fatalf("Metrics: %v", err)
	}
	if want := (Decisions{Count: 6, PerDayMedian: 3, PerDayMax: 4, WithinOneMinute: 2}); m.Decisions != want {
		t.Fatalf("decisions = %+v, want %+v", m.Decisions, want)
	}
	if want := (ProjectSwitches{PerDayAverage: 1.5, OutsideMyTurnPerDayAverage: 1, ProjectsPerDayMedian: 1.5}); m.ProjectSwitches != want {
		t.Fatalf("switches = %+v, want %+v", m.ProjectSwitches, want)
	}
	wantWaits := []Wait{
		{Kind: WaitPlanApproval, Count: 2, MedianSeconds: 5400, P90Seconds: 7200},
		{Kind: WaitIntegrationApproval, Count: 1, MedianSeconds: 1830, P90Seconds: 1830},
		{Kind: WaitAsk, Count: 2, MedianSeconds: 322.5, P90Seconds: 600},
		{Kind: WaitDBChange, Count: 1, MedianSeconds: 3600, P90Seconds: 3600},
	}
	if !slices.Equal(m.Waits, wantWaits) {
		t.Fatalf("waits = %+v, want %+v", m.Waits, wantWaits)
	}
	if want := (StatusMessages{Count: 2, PerDayAverage: 1}); m.StatusMessages != want {
		t.Fatalf("status messages = %+v, want %+v", m.StatusMessages, want)
	}
}

func TestIsStatusMessageReadsOnlyWhatTheDeveloperTyped(t *testing.T) {
	long := strings.Repeat("가", 300)
	for text, want := range map[string]bool{
		"배포 됐나요":                true,
		"빌드 끝났어?":               true,
		"오늘 현황 알려 줘":            true,
		"그 작업도 진행중인 거야?":        true,
		"아직도 돌고 있어?":            true,
		"지금 무슨 상태야":             true,
		"뭐 남았어?":                true,
		"어케된 거야":                true,
		"진행 상황 어때?":             true,
		"막혔던 부분은 내가 풀었어":        false,
		"어제 멈췄던 테스트는 지웠어":       false,
		"멈춘 거 같은 창은 닫았어":        false,
		"다 끝났어 고마워":             false,
		"이 버튼은 어떻게 돼 있는지 설명해 줘": false,
		"고마워\n\n<ao-worker-reports>\n진행 상황 보고</ao-worker-reports>":      false,
		"고마워\nAttached files (read them first): 현황.md":                  false,
		"현황 어때?\n\n<ao-worker-reports>" + long + "</ao-worker-reports>": true,
		"현황" + strings.Repeat("가", 198):                                 true,
		"현황" + strings.Repeat("가", 199):                                 false,
		"현황 어때?\n" + long:                                               false,
		"LADO 알림: 진행 상황이 바뀌었습니다":                                        false,
	} {
		if got := IsStatusMessage(text); got != want {
			t.Errorf("IsStatusMessage(%.40q) = %v, want %v", text, got, want)
		}
	}
}

func TestMetricsRefusesAMissingOrReversedPeriod(t *testing.T) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for name, q := range map[string]Query{
		"no from":  {To: at},
		"no to":    {From: at},
		"reversed": {From: at.Add(time.Hour), To: at},
	} {
		store := &fakeStore{}
		if _, err := New(Deps{Store: store}).Metrics(context.Background(), q); err == nil || store.calls != 0 {
			t.Fatalf("%s: err = %v, store calls = %d, want a refusal before any read", name, err, store.calls)
		}
	}
}
