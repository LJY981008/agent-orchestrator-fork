package domain

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

func TestLadoAskNeedsInputKeyFoldsWhiteSpace(t *testing.T) {
	key := LadoNeedsInputAskKey("Which base branch?\n  Use main or dev")
	if !strings.HasPrefix(key, "ni:") || len(key) != len("ni:")+16 {
		t.Fatalf("key = %q, want ni: and 16 hex digits", key)
	}
	for _, same := range []string{
		"  Which base branch? Use main or dev  ",
		"Which\tbase  branch?\r\nUse main or dev",
		"Which base branch? Use main or dev",
	} {
		if got := LadoNeedsInputAskKey(same); got != key {
			t.Errorf("LadoNeedsInputAskKey(%q) = %q, want %q", same, got, key)
		}
	}
	if got := LadoNeedsInputAskKey("Which base branch? Use main or develop"); got == key {
		t.Error("a different note has the same key")
	}
	if got := LadoChatAskKey("req-7"); got != "chat:req-7" {
		t.Errorf("LadoChatAskKey = %q", got)
	}
}

func TestLadoAskWorkerClientRequestID(t *testing.T) {
	entry := LadoQueueEntryID("lado-queue-1")
	for _, tc := range []struct {
		name string
		id   string
		want bool
	}{
		{"single execution", LadoClientRequestID(entry, 1), true},
		{"part", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRolePart, Part: "store", Attempt: 2}), true},
		{"merge", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleMerge, Part: "store", Attempt: 1}), true},
		{"integration", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleIntegration, Attempt: 1}), true},
		{"resolve", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleMerge, Attempt: 1}), false},
		{"gardener", LadoGardenerClientRequestID("proj", "run1", 1), false},
		{"plan designer", LadoPlanWorkerClientRequestID("lado-plan-1", LadoPlanRoleDesigner, 1), false},
		{"plan critic", LadoPlanWorkerClientRequestID("lado-plan-1", LadoPlanRoleCritic, 1), false},
		{"human", "", false},
		{"other client", "desktop:abc", false},
		{"bare prefix", "lado:", false},
	} {
		if got := IsLadoAskWorkerClientRequestID(tc.id); got != tc.want {
			t.Errorf("%s (%q) = %v, want %v", tc.name, tc.id, got, tc.want)
		}
	}
}

func TestLadoAskNoticeIn(t *testing.T) {
	ko := LadoNoticeAskIn(LadoResponseLanguageKorean, 129)
	en := LadoNoticeAskIn(LadoResponseLanguageEnglish, 129)
	for _, line := range []string{ko, en, LadoNoticeAskIn(LadoResponseLanguageKorean, 0), LadoNoticeAskIn(LadoResponseLanguageJapanese, 0)} {
		if !strings.HasPrefix(line, LadoNoticePrefix) {
			t.Errorf("%q does not start with the notice prefix", line)
		}
		if strings.Contains(line, "\n") || utf8.RuneCountInString(line) > LadoNoticeMaxRunes {
			t.Errorf("%q is not one short line", line)
		}
	}
	if ko == en {
		t.Error("ko and en lines are the same")
	}
	if !strings.Contains(ko, "#129") || !strings.Contains(en, "#129") {
		t.Errorf("lines without the issue: %q, %q", ko, en)
	}
	if got := LadoNoticeAskIn(LadoResponseLanguageFrench, 129); got != en {
		t.Errorf("fr = %q, want the English line", got)
	}
	for _, line := range []string{LadoNoticeAskIn(LadoResponseLanguageKorean, 0), LadoNoticeAskIn(LadoResponseLanguageEnglish, 0)} {
		if strings.Contains(line, "#") || strings.Contains(line, "%!") {
			t.Errorf("issue 0 line %q carries a number", line)
		}
	}
}

func TestLadoAskAnswerTextQuotesQuestion(t *testing.T) {
	question := strings.Repeat("가", 290) + "\n" + strings.Repeat("나", 50)
	text := LadoAskAnswerTextIn(LadoResponseLanguageKorean, question, "  main 으로 해 주세요  ")
	if !strings.Contains(text, "> "+strings.Repeat("가", 290)+"\n> "+strings.Repeat("나", 9)+"…") {
		t.Errorf("the quote is not the first %d characters:\n%s", LadoAskQuoteMaxRunes, text)
	}
	if strings.Contains(text, strings.Repeat("나", 10)) {
		t.Error("the quote runs past the limit")
	}
	if !strings.HasSuffix(text, "\nmain 으로 해 주세요") || !strings.HasPrefix(text, ladoAskAnswerHead) {
		t.Errorf("text = %q", text)
	}
	en := LadoAskAnswerTextIn(LadoResponseLanguageEnglish, "Short?", "Yes")
	if en != ladoAskAnswerHeadEn+"\n\nQuestion:\n> Short?\n\nAnswer:\nYes" {
		t.Errorf("en = %q", en)
	}
	if text == LadoAskAnswerTextIn(LadoResponseLanguageEnglish, question, "main 으로 해 주세요") {
		t.Error("ko and en answers are the same")
	}
}

func TestLadoAskAnswerValidate(t *testing.T) {
	valid := LadoAskAnswer{
		ID: LadoAskAnswerIDPrefix + "1", ProjectID: "p", SessionID: "s", AskKey: "ni:0123456789abcdef",
		Kind: LadoAskNeedsInput, Outcome: LadoAskAnswered, Issue: 129, Question: "q", Answer: "a",
		CreatedAt: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid: %v", err)
	}
	resolved := valid
	resolved.Outcome, resolved.Answer = LadoAskResolved, ""
	if err := resolved.Validate(); err != nil {
		t.Fatalf("resolved: %v", err)
	}
	for name, change := range map[string]func(*LadoAskAnswer){
		"no id prefix":        func(a *LadoAskAnswer) { a.ID = "1" },
		"bare id prefix":      func(a *LadoAskAnswer) { a.ID = LadoAskAnswerIDPrefix },
		"no session":          func(a *LadoAskAnswer) { a.SessionID = "" },
		"no key":              func(a *LadoAskAnswer) { a.AskKey = "" },
		"unknown kind":        func(a *LadoAskAnswer) { a.Kind = "verify" },
		"unknown outcome":     func(a *LadoAskAnswer) { a.Outcome = "dismissed" },
		"resolved answer":     func(a *LadoAskAnswer) { a.Outcome = LadoAskResolved },
		"answered no answer":  func(a *LadoAskAnswer) { a.Answer = " " },
		"negative issue":      func(a *LadoAskAnswer) { a.Issue = -1 },
		"no time":             func(a *LadoAskAnswer) { a.CreatedAt = time.Time{} },
		"no project":          func(a *LadoAskAnswer) { a.ProjectID = "" },
		"resolved with space": func(a *LadoAskAnswer) { a.Outcome, a.Answer = LadoAskResolved, " " },
	} {
		a := valid
		change(&a)
		if err := a.Validate(); !errors.Is(err, ErrLadoAskInvalid) {
			t.Errorf("%s: err = %v, want ErrLadoAskInvalid", name, err)
		}
	}
	if LadoAskAuditAction(LadoAskAnswered) != "lado.ask.answered" || LadoAskAuditAction(LadoAskResolved) != "lado.ask.resolved" {
		t.Error("audit actions")
	}
}

// The store leaves the Ask list's own answers out of "the developer wrote to
// the worker" with LIKE prefix patterns of these heads, so each answer must
// start with its head and no head may hold a LIKE wildcard.
func TestLadoAskAnswerHeads(t *testing.T) {
	heads := LadoAskAnswerHeads()
	if len(heads) != 2 {
		t.Fatalf("heads = %q, want one per language", heads)
	}
	for i, lang := range []LadoResponseLanguage{LadoResponseLanguageKorean, "en"} {
		if text := LadoAskAnswerTextIn(lang, "q", "a"); !strings.HasPrefix(text, heads[i]) {
			t.Errorf("answer in %q = %q, want it to start with %q", lang, text, heads[i])
		}
		if strings.ContainsAny(heads[i], `%_\`) {
			t.Errorf("head %q holds a LIKE wildcard", heads[i])
		}
	}
}
