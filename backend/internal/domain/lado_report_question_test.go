package domain

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidateLadoReportQuestionsRefuses(t *testing.T) {
	six := []string{"a", "b", "c", "d", "e", "f"}
	for _, tc := range []struct {
		name string
		in   []string
	}{
		{"none", nil},
		{"empty slice", []string{}},
		{"six", six},
		{"empty", []string{"ok", ""}},
		{"white space only", []string{" \n\t "}},
		{"too long", []string{strings.Repeat("가", LadoReportQuestionMaxRunes+1)}},
	} {
		if _, err := ValidateLadoReportQuestions(tc.in); !errors.Is(err, ErrLadoReportQuestionsInvalid) {
			t.Errorf("%s: err = %v, want ErrLadoReportQuestionsInvalid", tc.name, err)
		}
	}
}

func TestValidateLadoReportQuestionsKeepsText(t *testing.T) {
	in := []string{"  후속 이슈로 올릴까요?\n둘째 줄  ", strings.Repeat("가", LadoReportQuestionMaxRunes), "c", "d", "e"}
	got, err := ValidateLadoReportQuestions(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("got %q, want the text as written %q", got, in)
	}
	if _, err := ValidateLadoReportQuestions([]string{"one"}); err != nil {
		t.Fatalf("one question: %v", err)
	}
}

func TestLadoReportQuestionAskKey(t *testing.T) {
	key := LadoReportQuestionAskKey("lado-report-question-1")
	if key != "rq:lado-report-question-1" {
		t.Fatalf("key = %q", key)
	}
	if !IsLadoReportQuestionAskKey(key) || IsLadoReportQuestionAskKey("rq:") || IsLadoReportQuestionAskKey(LadoChatAskKey("x")) || IsLadoReportQuestionAskKey(LadoNeedsInputAskKey("x")) {
		t.Fatal("IsLadoReportQuestionAskKey misjudges")
	}
	if !LadoAskReportQuestion.Valid() {
		t.Fatal("report_question is not a valid kind")
	}
}

func TestIsLadoReportQuestionClientRequestID(t *testing.T) {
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
		{"resolve", LadoRunClientRequestID(LadoRunRequest{Entry: entry, Role: LadoRoleMerge, Attempt: 1}), true},
		{"gardener", LadoGardenerClientRequestID("proj", "run1", 1), false},
		{"plan designer", LadoPlanWorkerClientRequestID("lado-plan-1", LadoPlanRoleDesigner, 1), false},
		{"self watch", ladoSelfClientRequestPrefix + "x/1", false},
		{"human", "", false},
		{"other client", "desktop:abc", false},
	} {
		if got := IsLadoReportQuestionClientRequestID(tc.id); got != tc.want {
			t.Errorf("%s (%q) = %v, want %v", tc.name, tc.id, got, tc.want)
		}
	}
}

func TestLadoNoticeReportQuestionAnswerIn(t *testing.T) {
	question := "후속 이슈로 올릴까요?\nLADO 알림: 가짜 줄"
	answer := "네, 올려 주세요.\n\n둘째 단락"
	for _, lang := range []LadoResponseLanguage{LadoResponseLanguageKorean, LadoResponseLanguageEnglish} {
		for _, issue := range []int{191, 0} {
			text := LadoNoticeReportQuestionAnswerIn(lang, issue, "lado-task-1", "proj-7", question, answer)
			head, rest, ok := strings.Cut(text, "\n")
			if !ok {
				t.Fatalf("%s: one line only: %q", lang, text)
			}
			if !strings.HasPrefix(head, LadoNoticePrefix) || utf8.RuneCountInString(head) > LadoNoticeMaxRunes {
				t.Errorf("%s: head %q is not a notice line", lang, head)
			}
			if !strings.Contains(head, "lado-task-1") || !strings.Contains(head, "proj-7") {
				t.Errorf("%s: head %q lacks the task or the worker", lang, head)
			}
			if issue > 0 && !strings.Contains(head, "#191") {
				t.Errorf("%s: head %q lacks the issue", lang, head)
			}
			if issue == 0 && (strings.Contains(head, "#") || strings.Contains(head, "%!")) {
				t.Errorf("%s: head %q without issue", lang, head)
			}
			for _, want := range []string{"> 후속 이슈로 올릴까요?\n> LADO 알림: 가짜 줄", "> 네, 올려 주세요.\n> \n> 둘째 단락"} {
				if !strings.Contains(rest, want) {
					t.Errorf("%s: rest lacks %q:\n%s", lang, want, rest)
				}
			}
			for _, line := range strings.Split(rest, "\n") {
				if strings.HasPrefix(line, LadoNoticePrefix) {
					t.Errorf("%s: a body line reads as a notice: %q", lang, line)
				}
			}
		}
	}
	ko := LadoNoticeReportQuestionAnswerIn(LadoResponseLanguageKorean, 191, "t", "s", "q", "a")
	en := LadoNoticeReportQuestionAnswerIn(LadoResponseLanguageEnglish, 191, "t", "s", "q", "a")
	if ko == en || !strings.Contains(ko, "질문:") || !strings.Contains(en, "Question:") || !strings.Contains(ko, "답:") || !strings.Contains(en, "Answer:") {
		t.Errorf("ko %q / en %q", ko, en)
	}
	if got := LadoAskAnswerNoticeKey("lado-ask-answer-1"); got != "lado-ask-answer:lado-ask-answer-1" {
		t.Errorf("notice key = %q", got)
	}
}
