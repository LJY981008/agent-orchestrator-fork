package domain

import (
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

func TestCheckLadoAskQuestion(t *testing.T) {
	long := strings.Repeat("가", LadoAskQuestionMaxFirstLine-1) + "?"
	for _, tc := range []struct {
		name    string
		note    string
		problem string
		length  int
	}{
		{name: "question", note: "Should the migration target Postgres?\nOptions: Postgres, SQLite"},
		{name: "full-width mark", note: "마이그레이션 대상은 Postgres 인가요？"},
		{name: "crlf and spaces", note: "  Keep the old flag?  \r\nBackground: it costs one line"},
		{name: "risk mark", note: "[risk] Apply the SQL to the production database?\nRecommendation: no"},
		{name: "korean risk mark", note: "[위험] 운영 DB 에 SQL 을 적용할까요?"},
		{name: "exactly the limit", note: long},
		{name: "limit counts the mark", note: "[risk]" + long, problem: LadoAskQuestionTooLong, length: LadoAskQuestionMaxFirstLine + 6},
		{name: "empty", note: "\nWhich one?", problem: LadoAskQuestionEmpty},
		{name: "blank first line", note: " \r\nWhich one?", problem: LadoAskQuestionEmpty},
		{name: "only the mark", note: "[RISK]  \nDrop the table?", problem: LadoAskQuestionEmpty, length: 6},
		{name: "too long", note: long + "x", problem: LadoAskQuestionTooLong, length: LadoAskQuestionMaxFirstLine + 1},
		{name: "statement", note: "Tests pass. (A) merge (B) wait", problem: LadoAskQuestionNotQuestion, length: 30},
		{name: "question on the second line", note: "Report.\nWhich one?", problem: LadoAskQuestionNotQuestion, length: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckLadoAskQuestion(tc.note)
			if tc.problem == "" {
				if err != nil {
					t.Fatalf("CheckLadoAskQuestion(%q) = %v, want nil", tc.note, err)
				}
				return
			}
			var typed *LadoAskQuestionError
			if !errors.As(err, &typed) || typed.Problem != tc.problem || typed.Length != tc.length {
				t.Fatalf("CheckLadoAskQuestion(%q) = %#v, want %s of length %d", tc.note, err, tc.problem, tc.length)
			}
			if !errors.Is(err, ErrLadoAskQuestionFormat) {
				t.Fatalf("error %v does not match ErrLadoAskQuestionFormat", err)
			}
		})
	}
}

func TestLadoAskQuestionRisky(t *testing.T) {
	for note, want := range map[string]bool{
		"[risk] Drop the table?":         true,
		"  [Risk]Drop the table?\nwhy":   true,
		"[위험] 테이블을 지울까요?":                true,
		"Drop the table? [risk]":         false,
		"Which one?\n[risk] second line": false,
		"[risky] Drop the table?":        false,
		"":                               false,
	} {
		if got := LadoAskQuestionRisky(note); got != want {
			t.Errorf("LadoAskQuestionRisky(%q) = %v, want %v", note, got, want)
		}
	}
}

func TestLadoAskQuestionFirstLine(t *testing.T) {
	if got := LadoAskQuestionFirstLine("  [risk] Drop it? \r\nwhy"); got != "[risk] Drop it?" {
		t.Fatalf("first line = %q", got)
	}
}

// #280: the recommendation line is read above the background only; a "none"
// line passes the check but offers no answer, and a missing line is refused.
func TestLadoAskRecommendation(t *testing.T) {
	for _, tc := range []struct {
		name    string
		note    string
		want    string
		refused bool
	}{
		{name: "english", note: "Include the locale?\nOptions: yes / no\nRecommendation:  include the locale, the pages differ  \nBackground: x", want: "include the locale, the pages differ"},
		{name: "case and crlf", note: "Q?\r\nRECOMMENDATION: yes\r\nIf no answer: waits", want: "yes"},
		{name: "korean", note: "Q?\n권장: 넣는다", want: "넣는다"},
		{name: "korean alt and full-width colon", note: "Q?\n  추천： 둘 다", want: "둘 다"},
		{name: "first of two", note: "Q?\nRecommendation: a\n권장: b", want: "a"},
		{name: "none", note: "Q?\nRecommendation: none\nBackground: x"},
		{name: "none with a period", note: "Q?\nRecommendation: None."},
		{name: "korean none", note: "Q?\n권장: 없음"},
		{name: "empty value", note: "Q?\nRecommendation:"},
		{name: "missing", note: "Q?\nOptions: a / b\nIf no answer: waits", refused: true},
		{name: "only below the background", note: "Q?\nBackground: x\nRecommendation: a", refused: true},
		{name: "only on the first line", note: "Recommendation: a?", refused: true},
		{name: "not at the line start", note: "Q?\nMy recommendation: a", refused: true},
		{name: "one line", note: "Q?", refused: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := LadoAskRecommendation(tc.note); got != tc.want {
				t.Fatalf("LadoAskRecommendation(%q) = %q, want %q", tc.note, got, tc.want)
			}
			err := CheckLadoAskRecommendation(tc.note)
			if !tc.refused {
				if err != nil {
					t.Fatalf("CheckLadoAskRecommendation(%q) = %v, want nil", tc.note, err)
				}
				return
			}
			var typed *LadoAskQuestionError
			if !errors.As(err, &typed) || typed.Problem != LadoAskQuestionNoRecommendation || !errors.Is(err, ErrLadoAskQuestionFormat) {
				t.Fatalf("CheckLadoAskRecommendation(%q) = %#v, want %s", tc.note, err, LadoAskQuestionNoRecommendation)
			}
		})
	}
}

func TestLadoAskNoteExamplePassesTheChecks(t *testing.T) {
	if err := CheckLadoAskQuestion(LadoAskNoteExample); err != nil {
		t.Fatalf("CheckLadoAskQuestion(example) = %v", err)
	}
	if err := CheckLadoAskRecommendation(LadoAskNoteExample); err != nil {
		t.Fatalf("CheckLadoAskRecommendation(example) = %v", err)
	}
	if got := LadoAskRecommendation(LadoAskNoteExample); got != "include the locale, the pages differ by locale." {
		t.Fatalf("recommendation = %q", got)
	}
}
