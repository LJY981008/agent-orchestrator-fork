package domain_test

import (
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestLadoVerifyFailClears(t *testing.T) {
	for outcome, want := range map[domain.LadoVerifyOutcome]bool{
		domain.LadoVerifyPass:    true,
		domain.LadoVerifyConfirm: true,
		domain.LadoVerifyInfo:    true,
		domain.LadoVerifyFail:    false,
		domain.LadoVerifyWait:    false,
		"":                       false,
	} {
		if got := domain.LadoVerifyFailClears(outcome); got != want {
			t.Errorf("LadoVerifyFailClears(%q) = %v, want %v", outcome, got, want)
		}
	}
}

func TestLadoVerifyItemFailValidateOpen(t *testing.T) {
	at := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	valid := domain.LadoVerifyItemFail{
		ExecutionSessionID: "session", HeadSHA: "head", Kind: domain.LadoVerifyCommands, Code: "command_failed", FailedAt: at,
	}
	if err := valid.ValidateOpen(); err != nil {
		t.Fatalf("valid fail: %v", err)
	}
	if !valid.Open() {
		t.Fatal("a fail without a clearing is not open")
	}
	dbChanges := valid
	dbChanges.Kind = domain.LadoVerifyDBChanges
	if err := dbChanges.ValidateOpen(); err != nil {
		t.Fatalf("db_changes fail: %v", err)
	}
	for name, change := range map[string]func(*domain.LadoVerifyItemFail){
		"no execution":    func(f *domain.LadoVerifyItemFail) { f.ExecutionSessionID = "" },
		"no head":         func(f *domain.LadoVerifyItemFail) { f.HeadSHA = "" },
		"unknown kind":    func(f *domain.LadoVerifyItemFail) { f.Kind = "lint" },
		"no time":         func(f *domain.LadoVerifyItemFail) { f.FailedAt = time.Time{} },
		"cleared":         func(f *domain.LadoVerifyItemFail) { f.ClearedAt = &at },
		"cleared outcome": func(f *domain.LadoVerifyItemFail) { f.ClearedOutcome = domain.LadoVerifyPass },
	} {
		f := valid
		change(&f)
		if err := f.ValidateOpen(); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
