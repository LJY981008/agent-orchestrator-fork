package domain

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// A project without a stored row is off, with the plan's defaults, and they
// pass validation.
func TestDefaultLadoSkillProposalSettings(t *testing.T) {
	got := DefaultLadoSkillProposalSettings("p1")
	want := LadoSkillProposalSettings{
		ProjectID: "p1", Enabled: false, WindowDays: 90, MinTasks: 4, MinReports: 3, MinNotes: 3,
		MaxProposals: 2, IntervalHours: 24, MaxRunsPerDay: 2, MaxInputKiB: 64,
	}
	if got != want {
		t.Fatalf("defaults %+v, want %+v", got, want)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("defaults do not validate: %v", err)
	}
}

// Every setting takes its ends and refuses one step past either, naming the
// field; a missing project is refused too.
func TestLadoSkillProposalSettingsValidate(t *testing.T) {
	cases := []struct {
		field  string
		lo, hi int
		set    func(*LadoSkillProposalSettings, int)
	}{
		{"windowDays", 30, 180, func(s *LadoSkillProposalSettings, v int) { s.WindowDays = v }},
		{"minTasks", 3, 20, func(s *LadoSkillProposalSettings, v int) { s.MinTasks = v }},
		{"minReports", 2, 20, func(s *LadoSkillProposalSettings, v int) { s.MinReports = v }},
		{"minNotes", 1, 20, func(s *LadoSkillProposalSettings, v int) { s.MinNotes = v }},
		{"maxProposals", 1, 5, func(s *LadoSkillProposalSettings, v int) { s.MaxProposals = v }},
		{"intervalHours", 6, 720, func(s *LadoSkillProposalSettings, v int) { s.IntervalHours = v }},
		{"maxRunsPerDay", 1, 6, func(s *LadoSkillProposalSettings, v int) { s.MaxRunsPerDay = v }},
		{"maxInputKiB", 16, 256, func(s *LadoSkillProposalSettings, v int) { s.MaxInputKiB = v }},
	}
	for _, c := range cases {
		for _, v := range []int{c.lo, c.hi} {
			s := DefaultLadoSkillProposalSettings("p1")
			c.set(&s, v)
			if err := s.Validate(); err != nil {
				t.Errorf("%s=%d refused: %v", c.field, v, err)
			}
		}
		for _, v := range []int{c.lo - 1, c.hi + 1} {
			s := DefaultLadoSkillProposalSettings("p1")
			c.set(&s, v)
			err := s.Validate()
			if !errors.Is(err, ErrLadoSkillProposalSettings) {
				t.Errorf("%s=%d: err %v, want ErrLadoSkillProposalSettings", c.field, v, err)
				continue
			}
			if !strings.Contains(err.Error(), c.field) {
				t.Errorf("%s=%d: message %q does not name the field", c.field, v, err)
			}
		}
	}
	if err := DefaultLadoSkillProposalSettings(" ").Validate(); !errors.Is(err, ErrLadoSkillProposalSettings) {
		t.Errorf("blank project: err %v, want ErrLadoSkillProposalSettings", err)
	}
}

func TestLadoSkillProposalEnums(t *testing.T) {
	for _, k := range []LadoSkillProposalKind{"create", "update"} {
		if !k.Valid() {
			t.Errorf("kind %q invalid", k)
		}
	}
	if LadoSkillProposalKind("delete").Valid() {
		t.Error("kind delete valid")
	}
	for _, s := range []LadoSkillProposalState{"pending", "approved", "rejected", "stale"} {
		if !s.Valid() {
			t.Errorf("state %q invalid", s)
		}
	}
	if LadoSkillProposalState("").Valid() {
		t.Error("empty state valid")
	}
	for _, f := range []LadoSkillProposalFilingState{"", "filing", "filed", "unconfirmed", "interrupted"} {
		if !f.Valid() {
			t.Errorf("filing %q invalid", f)
		}
	}
	if LadoSkillProposalFilingState("done").Valid() {
		t.Error("filing done valid")
	}
	for _, s := range []LadoSkillProposalRunState{"running", "done", "nothing_to_do", "failed"} {
		if !s.Valid() {
			t.Errorf("run state %q invalid", s)
		}
	}
	judged := map[LadoSkillProposalRunState]bool{"running": false, "done": true, "nothing_to_do": true, "failed": false}
	for s, want := range judged {
		if s.Judged() != want {
			t.Errorf("%q judged %v, want %v", s, !want, want)
		}
	}
	for _, tr := range []LadoSkillProposalRunTrigger{"schedule", "manual"} {
		if !tr.Valid() {
			t.Errorf("trigger %q invalid", tr)
		}
	}
	for _, k := range []LadoSkillSignalKind{"task", "note", "knowledge"} {
		if !k.Valid() {
			t.Errorf("signal kind %q invalid", k)
		}
	}
	if LadoSkillSignalKind("pr").Valid() {
		t.Error("signal kind pr valid")
	}
	if got := (LadoSkillSignal{Kind: LadoSkillSignalNote, Ref: "12"}).Key(); got != "note:12" {
		t.Errorf("signal key %q, want note:12", got)
	}
}

// Each error names its API code in the comment the routes rely on; here they
// only need to be distinct.
func TestLadoSkillProposalErrorsDistinct(t *testing.T) {
	all := []error{
		ErrLadoSkillProposalSettings, ErrLadoSkillProposalNotFound, ErrLadoSkillProposalDecided,
		ErrLadoSkillProposalStale, ErrLadoSkillProposalInterrupted, ErrLadoSkillProposalDailyLimit,
		ErrLadoSkillProposalUnsupported, ErrLadoSkillUpkeepOpen,
	}
	for i, a := range all {
		for j, b := range all {
			if i != j && errors.Is(a, b) {
				t.Errorf("%v is %v", a, b)
			}
		}
	}
}

func TestLadoNoticeSkillProposedIn(t *testing.T) {
	got := LadoNoticeSkillProposedIn(LadoResponseLanguageKorean, 2, []string{"큐 파트 스킬", "  log\nwatch  "})
	want := LadoNoticePrefix + `스킬 제안 2개 — 프로젝트 설정의 스킬 제안에서 승인하거나 거절: "큐 파트 스킬", "log watch"`
	if got != want {
		t.Fatalf("ko:\n got %q\nwant %q", got, want)
	}
	got = LadoNoticeSkillProposedIn(LadoResponseLanguageEnglish, 1, []string{"queue parts"})
	want = LadoNoticePrefix + `1 skill proposal(s) — approve or reject them in the project's skill proposals: "queue parts"`
	if got != want {
		t.Fatalf("en:\n got %q\nwant %q", got, want)
	}
	// Any language but Korean gets the English line.
	if got := LadoNoticeSkillProposedIn(LadoResponseLanguageJapanese, 1, []string{"queue parts"}); got != want {
		t.Fatalf("ja: %q, want the English line", got)
	}
	got = LadoNoticeSkillProposedIn(LadoResponseLanguageKorean, 1, []string{" ", ""})
	if want := LadoNoticePrefix + "스킬 제안 1개 — 프로젝트 설정의 스킬 제안에서 승인하거나 거절"; got != want {
		t.Fatalf("no titles: %q, want %q", got, want)
	}
	long := LadoNoticeSkillProposedIn(LadoResponseLanguageKorean, 5, []string{strings.Repeat("가", 200), "b"})
	if n := utf8.RuneCountInString(long); n != LadoNoticeMaxRunes || strings.Contains(long, "\n") {
		t.Fatalf("long line has %d runes (want %d) or a newline: %q", n, LadoNoticeMaxRunes, long)
	}
}

func TestLadoSkillProposalRepoTarget(t *testing.T) {
	if got := LadoSkillProposalRepoTarget("", "update:verify"); got != "update:verify" {
		t.Fatalf("single repository = %q, want the #237 key as it is", got)
	}
	if got := LadoSkillProposalRepoTarget("services/app", "create:src/billing"); got != "repo:services/app:create:src/billing" {
		t.Fatalf("workspace child = %q", got)
	}
}
