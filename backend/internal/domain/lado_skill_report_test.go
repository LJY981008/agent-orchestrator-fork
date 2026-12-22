package domain

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestCleanLadoSkillReport(t *testing.T) {
	t.Run("names, text and repeats", func(t *testing.T) {
		got := CleanLadoSkillReport(LadoSkillReport{
			Extra: []string{"`/verify`", "verify", "없음", "  ", "pr-description"},
			Updates: []LadoSkillUpdate{
				{Skill: "`ao-desktop-dev`", Wrong: "runs   on\nport 3000", Right: "port 3001 (frontend/vite.config.ts)"},
				{Skill: "ao-desktop-dev", Wrong: "runs on port 3000", Right: "another right"},
				{Skill: "verify", Wrong: ""},
				{Skill: "", Wrong: "no skill"},
			},
			Candidates: []LadoSkillCandidate{
				{Name: "log-watch", Covers: "how the log watch\tpicks targets"},
				{Name: "log-watch", Covers: "how the log watch picks targets"},
				{Name: "none", Covers: "dropped"},
			},
		})
		want := LadoSkillReport{
			Extra:      []string{"verify", "pr-description"},
			Updates:    []LadoSkillUpdate{{Skill: "ao-desktop-dev", Wrong: "runs on port 3000", Right: "port 3001 (frontend/vite.config.ts)"}},
			Candidates: []LadoSkillCandidate{{Name: "log-watch", Covers: "how the log watch picks targets"}},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("CleanLadoSkillReport = %+v\nwant %+v", got, want)
		}
	})

	t.Run("an empty report has empty lists", func(t *testing.T) {
		got := CleanLadoSkillReport(LadoSkillReport{})
		if got.Extra == nil || got.Updates == nil || got.Candidates == nil || !got.Empty() {
			t.Fatalf("CleanLadoSkillReport(empty) = %#v, want empty lists", got)
		}
	})

	t.Run("limits", func(t *testing.T) {
		var in LadoSkillReport
		for i := range LadoSkillReportMaxItems + 5 {
			n := strconv.Itoa(i)
			in.Extra = append(in.Extra, "skill-"+n)
			in.Updates = append(in.Updates, LadoSkillUpdate{Skill: "s", Wrong: "wrong " + n})
			in.Candidates = append(in.Candidates, LadoSkillCandidate{Name: "c-" + n})
		}
		in.Updates[0].Right = strings.Repeat("가", LadoSkillReportMaxRunes+10)
		got := CleanLadoSkillReport(in)
		if len(got.Extra) != LadoSkillReportMaxItems || len(got.Updates) != LadoSkillReportMaxItems || len(got.Candidates) != LadoSkillReportMaxItems {
			t.Fatalf("kept %d extra, %d updates, %d candidates; want %d of each", len(got.Extra), len(got.Updates), len(got.Candidates), LadoSkillReportMaxItems)
		}
		if want := strings.Repeat("가", LadoSkillReportMaxRunes) + "…"; got.Updates[0].Right != want {
			t.Fatalf("long right = %q, want it cut to %d characters", got.Updates[0].Right, LadoSkillReportMaxRunes)
		}
	})

	t.Run("a line with a credential form is dropped", func(t *testing.T) {
		token := "ghp_" + strings.Repeat("a", 36)
		got := CleanLadoSkillReport(LadoSkillReport{
			Extra:      []string{token, "verify"},
			Updates:    []LadoSkillUpdate{{Skill: "verify", Wrong: "uses the token", Right: "export GITHUB_TOKEN=" + token}, {Skill: "verify", Wrong: "w", Right: "r"}},
			Candidates: []LadoSkillCandidate{{Name: "deploy", Covers: "pushes with " + token}},
		})
		want := LadoSkillReport{Extra: []string{"verify"}, Updates: []LadoSkillUpdate{{Skill: "verify", Wrong: "w", Right: "r"}}, Candidates: []LadoSkillCandidate{}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("CleanLadoSkillReport = %+v\nwant %+v", got, want)
		}
	})
}

func TestLadoSkillReportNotes(t *testing.T) {
	report := LadoSkillReport{
		Extra:      []string{"verify"},
		Updates:    []LadoSkillUpdate{{Skill: "ao-desktop-dev", Wrong: "w", Right: "r"}},
		Candidates: []LadoSkillCandidate{{Name: "log-watch", Covers: "c"}},
	}
	got := report.Notes("p1", "task-1", "app-1")
	want := []LadoSkillNote{
		{ProjectID: "p1", TaskID: "task-1", SessionID: "app-1", Kind: LadoSkillNoteUpdate, Skill: "ao-desktop-dev", Wrong: "w", Right: "r", State: LadoSkillNoteWaiting},
		{ProjectID: "p1", TaskID: "task-1", SessionID: "app-1", Kind: LadoSkillNoteCandidate, Skill: "log-watch", Wrong: "c", State: LadoSkillNoteWaiting},
		{ProjectID: "p1", TaskID: "task-1", SessionID: "app-1", Kind: LadoSkillNoteExtra, Skill: "verify", State: LadoSkillNoteWaiting},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Notes = %+v\nwant %+v", got, want)
	}
	for _, note := range got {
		if err := note.Validate(); err != nil {
			t.Fatalf("note %+v: %v", note, err)
		}
	}
}
