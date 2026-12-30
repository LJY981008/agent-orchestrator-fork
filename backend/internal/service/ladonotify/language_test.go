package ladonotify

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// fakeLanguage is a response language the test can change between ticks.
type fakeLanguage struct {
	mu   sync.Mutex
	lang domain.LadoResponseLanguage
	read int
}

func (l *fakeLanguage) ResponseLanguage(context.Context) domain.LadoResponseLanguage {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.read++
	return l.lang
}

func (l *fakeLanguage) set(lang domain.LadoResponseLanguage) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lang = lang
}

// requireEnglishBody fails unless line keeps the Korean prefix and has no
// Hangul after it.
func requireEnglishBody(t *testing.T, line string) {
	t.Helper()
	body, ok := strings.CutPrefix(line, domain.LadoNoticePrefix)
	if !ok {
		t.Fatalf("notice %q lost the prefix %q", line, domain.LadoNoticePrefix)
	}
	for _, r := range body {
		if unicode.Is(unicode.Hangul, r) {
			t.Fatalf("notice body %q is not English", body)
		}
	}
}

// With an English response language every notice the service makes, the
// alert lines too, is English after the Korean prefix.
func TestNoticesFollowTheResponseLanguage(t *testing.T) {
	f := newFixture()
	lang := &fakeLanguage{lang: domain.LadoResponseLanguageEnglish}
	f.svc.deps.Language = lang
	f.orch.live = false
	en := domain.LadoResponseLanguageEnglish
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{
		{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute), FailedAt: t0.Add(2 * time.Minute), FailureCode: domain.LadoPlanWorkerTimedOut},
	}
	f.store.revisions = []domain.LadoPlanRevisionNoticeFact{{TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Number: 2, CreatedAt: t0.Add(3 * time.Minute)}}
	f.store.tasks["demo"] = []domain.LadoTask{
		{ID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Execution: domain.LadoExecution{
			SessionID: "demo-9", StartedAt: t0.Add(4 * time.Minute), PR: domain.LadoExecutionPR{URL: "https://github.com/acme/demo/pull/41", Merged: true},
		}},
		{ID: "lado-task-2", ProjectID: "demo", IssueRef: "github:acme/demo#28", Execution: domain.LadoExecution{
			SessionID: "demo-10", StartedAt: t0.Add(5 * time.Minute), SessionTerminated: true,
		}},
		{ID: "lado-task-3", ProjectID: "demo", IssueRef: "github:acme/demo#29", Queue: domain.LadoQueueEntry{ID: "q-1", FailedAt: t0.Add(6 * time.Minute)}},
	}
	alert := domain.LadoAlert{ID: 1, TaskID: "lado-task-1", SessionID: "demo-7", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoAlertSessionCompactions, Level: 1, Value: 3, Threshold: 3, CreatedAt: f.now.Add(-time.Minute)}
	f.store.alerts = []domain.LadoAlert{alert}
	f.tick(t)

	got := f.store.texts(false)
	want := []string{
		domain.LadoNoticeRequestedIn(en, 27),
		domain.LadoNoticePlanFailedIn(en, 27, domain.LadoPlanWorkerTimedOut),
		domain.LadoNoticeRevisionIn(en, 27, 2),
		domain.LadoNoticeStartedIn(en, 27),
		domain.LadoNoticePROpenedIn(en, 27, "https://github.com/acme/demo/pull/41"),
		domain.LadoNoticeCompletedIn(en, 27),
		domain.LadoNoticeStartedIn(en, 28),
		domain.LadoNoticeRunFailedIn(en, 28, domain.LadoFailedEndedWithoutPR),
		domain.LadoNoticeRunFailedIn(en, 29, domain.LadoFailedAttemptsExhausted),
		alert.LineIn(en, 27),
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("notices =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, line := range got {
		requireEnglishBody(t, line)
	}
	if !slices.Contains(got, "LADO 알림: #27 PR #41 opened") {
		t.Fatalf("notices = %q, want the English PR line", got)
	}
}

// The language is read when a notice is made: a notice already queued keeps
// its words, and the next one takes the new language. A Korean language
// writes what no language writes.
func TestNoticeLanguageIsReadWhenTheNoticeIsMade(t *testing.T) {
	f := newFixture()
	lang := &fakeLanguage{lang: domain.LadoResponseLanguageEnglish}
	f.svc.deps.Language = lang
	f.orch.live = false
	ref := domain.IssueID("github:acme/demo#27")
	f.store.revisions = []domain.LadoPlanRevisionNoticeFact{{TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Number: 1, CreatedAt: t0.Add(time.Minute)}}
	f.tick(t)
	lang.set(domain.LadoResponseLanguageKorean)
	f.store.revisions = append(f.store.revisions, domain.LadoPlanRevisionNoticeFact{TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Number: 2, CreatedAt: t0.Add(2 * time.Minute)})
	f.tick(t)
	want := []string{
		"LADO 알림: #27 plan revision 1 — check it on the board",
		"LADO 알림: #27 계획 리비전 2 — 칸반에서 확인",
	}
	if got := f.store.texts(false); !slices.Equal(got, want) {
		t.Fatalf("notices =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if lang.read == 0 {
		t.Fatal("the language was never read")
	}
}

// Without a language source notices stay Korean, word for word.
func TestNoticesWithoutALanguageStayKorean(t *testing.T) {
	f := newFixture()
	f.orch.live = false
	ref := domain.IssueID("github:acme/demo#27")
	f.store.requests = []domain.LadoPlanRequestNoticeFact{{ID: "r-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoPlanRequestWorker, RequestedAt: t0.Add(time.Minute)}}
	f.store.alerts = []domain.LadoAlert{{ID: 1, TaskID: "lado-task-1", ProjectID: "demo", IssueRef: ref, Kind: domain.LadoAlertTaskCost, Level: 1, Value: 120_00, Threshold: 100_00, CreatedAt: f.now.Add(-time.Minute)}}
	f.tick(t)
	want := []string{
		"LADO 알림: #27 계획 요청 접수 — 계획 워커가 씁니다",
		"LADO 알림: #27 작업 비용 추정 $120.00, 기준 $100.00 넘음",
	}
	if got := f.store.texts(false); !slices.Equal(got, want) {
		t.Fatalf("notices =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The waiting and material notices follow the response language too.
func TestWaitingNoticesFollowTheResponseLanguage(t *testing.T) {
	en := domain.LadoResponseLanguageEnglish
	lines := []string{
		waitingNoticeIn(en, WaitingFacts{RuleProposals: 3, RetireProposals: 1, SkillProposals: 2}),
		waitingNoticeIn(en, WaitingFacts{SkillProposals: 2}),
		materialNoticeIn(en, "rule_proposals", 7),
		materialNoticeIn(en, "skill_proposals", 12),
		materialNoticeIn(en, "self_watch", 5),
		materialNoticeIn(en, "log_watch", 5),
	}
	for _, line := range lines {
		requireEnglishBody(t, line)
	}
	if want := "LADO 알림: waiting for approval — 2 skill proposal(s). Approve or reject them in the project's skill proposals"; lines[1] != want {
		t.Fatalf("line = %q, want %q", lines[1], want)
	}
	if ko := materialNoticeIn(domain.LadoResponseLanguageKorean, "log_watch", 5); ko != "LADO 알림: 꺼진 기능 log_watch 에 재료가 쌓임 — 5개" {
		t.Fatalf("line = %q", ko)
	}
}
