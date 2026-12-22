package domain_test

import (
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestLadoSkillStateOf(t *testing.T) {
	at := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	scanned := []domain.LadoSkillScan{{SessionID: "s", SourcePath: "/t.jsonl", ScannedAt: at}}
	troubled := []domain.LadoSkillScan{scanned[0], {SessionID: "s", SourcePath: "/u.jsonl", Problem: "unreadable", ScannedAt: at}}
	listed := &domain.LadoSkillReadRecord{SessionID: "s", Skill: "verify", Listed: true}
	read := &domain.LadoSkillReadRecord{SessionID: "s", Skill: "verify", SkillPath: ".claude/skills/verify/SKILL.md",
		How: domain.LadoSkillHowFileRead, ReadAt: at}
	cases := []struct {
		name   string
		record *domain.LadoSkillReadRecord
		scans  []domain.LadoSkillScan
		want   domain.LadoSkillReadState
	}{
		{"read", read, scanned, domain.LadoSkillRead},
		// A stored read stays read even when the skill left the list, the
		// transcript is gone or a later scan had a problem.
		{"read, no longer listed, no scan", read, nil, domain.LadoSkillRead},
		{"read, a problem", read, troubled, domain.LadoSkillRead},
		{"no record", nil, scanned, domain.LadoSkillUnconfirmed},
		{"not listed", &domain.LadoSkillReadRecord{Skill: "verify"}, scanned, domain.LadoSkillUnconfirmed},
		{"ambiguous", &domain.LadoSkillReadRecord{Skill: "verify", Listed: true, Ambiguous: true}, scanned, domain.LadoSkillUnconfirmed},
		{"never scanned", listed, nil, domain.LadoSkillUnconfirmed},
		{"a scan with a problem", listed, troubled, domain.LadoSkillUnconfirmed},
		{"scanned, not read", listed, scanned, domain.LadoSkillNotRead},
	}
	for _, tc := range cases {
		if got := domain.LadoSkillStateOf(tc.record, tc.scans); got != tc.want {
			t.Errorf("%s: state = %q, want %q", tc.name, got, tc.want)
		}
		if !tc.want.Valid() {
			t.Errorf("%s: %q is not a valid state", tc.name, tc.want)
		}
	}
	if domain.LadoSkillReadState("seen").Valid() {
		t.Error(`"seen" is a valid read state`)
	}
}

func TestLadoSkillNoteMoves(t *testing.T) {
	allowed := map[[2]domain.LadoSkillNoteState]bool{
		{domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen}:    true,
		{domain.LadoSkillNoteWaiting, domain.LadoSkillNoteDropped}: true,
		{domain.LadoSkillNoteOpen, domain.LadoSkillNoteDismissed}:  true,
		{domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned}:   true,
		{domain.LadoSkillNoteAssigned, domain.LadoSkillNoteDone}:   true,
		{domain.LadoSkillNoteAssigned, domain.LadoSkillNoteOpen}:   true,
	}
	states := []domain.LadoSkillNoteState{
		domain.LadoSkillNoteWaiting, domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned,
		domain.LadoSkillNoteDone, domain.LadoSkillNoteDismissed, domain.LadoSkillNoteDropped,
	}
	for _, from := range states {
		if !from.Valid() {
			t.Errorf("%q is not valid", from)
		}
		for _, to := range states {
			if got := from.CanMoveTo(to); got != allowed[[2]domain.LadoSkillNoteState{from, to}] {
				t.Errorf("%s -> %s allowed = %v", from, to, got)
			}
		}
	}
	if domain.LadoSkillNoteState("closed").Valid() || domain.LadoSkillNoteState("closed").CanMoveTo(domain.LadoSkillNoteOpen) {
		t.Error(`"closed" is a state that moves`)
	}
}

func TestLadoSkillNoteValidate(t *testing.T) {
	good := domain.LadoSkillNote{ProjectID: "p", TaskID: "t", SessionID: "s", Kind: domain.LadoSkillNoteUpdate, Skill: "verify",
		Wrong: "runs npm test", Right: "runs npm run test:unit"}
	if err := good.Validate(); err != nil {
		t.Fatalf("a good note: %v", err)
	}
	for name, change := range map[string]func(*domain.LadoSkillNote){
		"no project":   func(n *domain.LadoSkillNote) { n.ProjectID = "" },
		"no task":      func(n *domain.LadoSkillNote) { n.TaskID = "" },
		"no session":   func(n *domain.LadoSkillNote) { n.SessionID = "" },
		"unknown kind": func(n *domain.LadoSkillNote) { n.Kind = "fix" },
		"blank skill":  func(n *domain.LadoSkillNote) { n.Skill = "  " },
	} {
		bad := good
		change(&bad)
		if bad.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, kind := range []domain.LadoSkillNoteKind{domain.LadoSkillNoteCandidate, domain.LadoSkillNoteExtra} {
		if !kind.Valid() {
			t.Errorf("%q is not valid", kind)
		}
	}
}

func TestValidLadoSkillHow(t *testing.T) {
	for _, how := range []string{"", domain.LadoSkillHowSkillTool, domain.LadoSkillHowFileRead, domain.LadoSkillHowShellRead} {
		if !domain.ValidLadoSkillHow(how) {
			t.Errorf("%q is not valid", how)
		}
	}
	if domain.ValidLadoSkillHow("grep") {
		t.Error(`"grep" is valid`)
	}
}
