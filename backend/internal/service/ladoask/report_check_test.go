package ladoask

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// checkReport runs the CheckNote hook for session id, as the report service
// does after it read the session.
func (f *fixture) checkReport(t *testing.T, id domain.SessionID, state domain.ReportState, note string) error {
	t.Helper()
	session, ok, err := f.store.GetSession(context.Background(), id)
	if err != nil || !ok {
		t.Fatalf("session %s: %v %v", id, ok, err)
	}
	return f.CheckReport(context.Background(), session, state, note)
}

func TestCheckReportRefusesANeedsInputThatIsNotAQuestion(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	f.store.addWorker("part", project, partID)
	for _, tc := range []struct {
		name string
		note string
		want string
	}{
		{"empty first line", "\nWhich one?", "its first line is empty"},
		{"only the mark", "[risk]\nDrop the table?", "its first line is empty"},
		{"too long", strings.Repeat("a", domain.LadoAskQuestionMaxFirstLine) + "?", "its first line is 141 characters, more than 140"},
		{"statement", "Tests pass. (A) merge (B) wait", `its first line does not end in "?"`},
		{"no recommendation", note, "it has no Recommendation: line above Background:"},
		{"recommendation only in the background", "Which one?\nBackground: x\nRecommendation: a", "it has no Recommendation: line above Background:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, id := range []domain.SessionID{"w1", "part"} {
				typed := requireCode(t, f.checkReport(t, id, domain.ReportNeedsInput, tc.note), domain.LadoAskQuestionFormatCode)
				if typed.Kind != apierr.KindInvalid {
					t.Fatalf("kind = %v, want invalid (400)", typed.Kind)
				}
				for _, want := range []string{
					tc.want,
					"one question for the developer, at most 140 characters, ending in \"?\"",
					"start it with [risk]",
					"Options:", "Recommendation:", "If no answer:", "Background:",
					"Recommendation: none when you recommend none",
					"sends it back to you as written",
					"the whole note at most 1000 characters",
					"For example:\n" + domain.LadoAskNoteExample,
					"A tool, permission or precondition error is not a question for the developer: report it with `ao report --stuck`.",
				} {
					if !strings.Contains(typed.Message, want) {
						t.Fatalf("message lacks %q:\n%s", want, typed.Message)
					}
				}
			}
		})
	}
}

func TestCheckReportPassesAQuestion(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	for _, n := range []string{
		note + "\nRecommendation: Postgres",
		"[risk] Apply the SQL to the production database?\nOptions: apply / skip\nRecommendation: skip",
		"[위험] 운영 DB 에 적용할까요？\n권장: 적용하지 않는다",
		"Which one?\nOptions: a / b\nRecommendation: none\nBackground: both work",
		domain.LadoAskNoteExample,
	} {
		if err := f.checkReport(t, "w1", domain.ReportNeedsInput, n); err != nil {
			t.Fatalf("CheckReport(%q) = %v", n, err)
		}
	}
	// #280: a "none" line passes but offers the Ask list no answer.
	if got := domain.LadoAskRecommendation("Which one?\nRecommendation: none"); got != "" {
		t.Fatalf("recommendation of a none line = %q, want empty", got)
	}
}

// Only a needs-input report of an Ask worker in a LADO mode project is
// checked.
func TestCheckReportChecksOnlyLadoAskWorkersNeedsInput(t *testing.T) {
	f := newFixture(t)
	f.store.lado[otherPrj] = false
	f.store.addWorker("w1", project, execID)
	f.store.addWorker("garden", project, garden)
	f.store.addWorker("plan", project, planner)
	f.store.addWorker("resolve", project, resolve)
	f.store.addWorker("off", otherPrj, execID)
	f.store.addWorker("plain", project, "")
	const statement = "Tests pass. (A) merge (B) wait"
	for _, id := range []domain.SessionID{"garden", "plan", "resolve", "off", "plain"} {
		if err := f.checkReport(t, id, domain.ReportNeedsInput, statement); err != nil {
			t.Fatalf("%s: CheckReport = %v, want no check", id, err)
		}
	}
	for _, state := range []domain.ReportState{domain.ReportCheckpoint, domain.ReportStuck, domain.ReportDone} {
		if err := f.checkReport(t, "w1", state, statement); err != nil {
			t.Fatalf("%s report: CheckReport = %v, want no check", state, err)
		}
	}
	// An orchestrator never reaches the hook through the report service, and
	// the hook leaves it alone too.
	session, _, _ := f.store.GetSession(context.Background(), "w1")
	session.Kind = domain.KindOrchestrator
	if err := f.CheckReport(context.Background(), session, domain.ReportNeedsInput, statement); err != nil {
		t.Fatalf("orchestrator: CheckReport = %v", err)
	}
}

// A store failure lets the report through: the question is not lost.
func TestCheckReportPassesWhenTheSettingsCannotBeRead(t *testing.T) {
	f := newFixture(t)
	f.store.addWorker("w1", project, execID)
	session, _, _ := f.store.GetSession(context.Background(), "w1")
	f.store.fail = "settings"
	if err := f.CheckReport(context.Background(), session, domain.ReportNeedsInput, "Tests pass."); err != nil {
		t.Fatalf("CheckReport = %v, want nil on a store failure", err)
	}
}
