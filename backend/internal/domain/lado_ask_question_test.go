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
