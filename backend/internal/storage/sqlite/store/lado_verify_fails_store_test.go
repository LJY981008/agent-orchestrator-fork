package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// The fails of verification items (#126): a second open fail of the same
// execution, head and kind is ignored, a clearing closes only the open fail
// of its head, a fail after the clearing opens a new row, and the project's
// first fail time is nil until a fail is recorded.
func TestLadoVerifyItemFailsOpenClearAndList(t *testing.T) {
	ctx := context.Background()
	s := openLadoVerifyStore(t)
	first, err := s.FirstLadoVerifyItemFailAt(ctx, "mer")
	if err != nil || first != nil {
		t.Fatalf("first fail of an empty project = (%v, %v), want nil", first, err)
	}
	if got, err := s.ListLadoVerifyItemFails(ctx, nil); err != nil || got != nil {
		t.Fatalf("fails of no executions = (%v, %v), want none", got, err)
	}

	a := mustLadoExecution(t, s, "fails-a", ladoVerifyAt, false).SessionID
	b := mustLadoExecution(t, s, "fails-b", ladoVerifyAt, false).SessionID
	const prURL = "https://github.com/acme/mer/pull/7"
	h1, h2 := ladoHead('1'), ladoHead('2')
	at := func(minutes int) time.Time { return ladoVerifyAt.Add(time.Duration(minutes) * time.Minute) }
	open := func(session domain.SessionID, head string, kind domain.LadoVerifyKind, code string, minutes int) bool {
		t.Helper()
		opened, err := s.OpenLadoVerifyItemFail(ctx, domain.LadoVerifyItemFail{
			ExecutionSessionID: session, PRURL: prURL, HeadSHA: head, Kind: kind, Code: code, FailedAt: at(minutes),
		})
		if err != nil {
			t.Fatalf("open %s %s fail at %d: %v", session, kind, minutes, err)
		}
		return opened
	}
	clearFail := func(session domain.SessionID, head string, kind domain.LadoVerifyKind, outcome domain.LadoVerifyOutcome, minutes int) bool {
		t.Helper()
		cleared, err := s.ClearLadoVerifyItemFail(ctx, session, head, kind, outcome, at(minutes))
		if err != nil {
			t.Fatalf("clear %s %s fail at %d: %v", session, kind, minutes, err)
		}
		return cleared
	}

	if !open(a, h1, domain.LadoVerifyCommands, "command_failed", 1) {
		t.Fatal("the first fail did not open")
	}
	// The same head and kind again keeps the first row, its time and code.
	if open(a, h1, domain.LadoVerifyCommands, "command_timed_out", 2) {
		t.Fatal("a second open fail of the same head and kind was added")
	}
	if !open(a, h1, domain.LadoVerifyRequiredChecks, "checks_failed", 2) {
		t.Fatal("a fail of another kind did not open")
	}
	if !open(a, h2, domain.LadoVerifyCommands, "command_failed", 3) {
		t.Fatal("a fail of another head did not open")
	}
	if !open(b, h1, domain.LadoVerifyCommands, "command_failed", 4) {
		t.Fatal("a fail of another execution did not open")
	}

	// A pass on h2 clears only h2's fail: h1's stays open.
	if !clearFail(a, h2, domain.LadoVerifyCommands, domain.LadoVerifyPass, 5) {
		t.Fatal("the open fail of h2 did not clear")
	}
	if clearFail(a, h2, domain.LadoVerifyCommands, domain.LadoVerifyPass, 6) {
		t.Fatal("a cleared fail cleared again")
	}
	if clearFail(a, ladoHead('3'), domain.LadoVerifyCommands, domain.LadoVerifyPass, 6) {
		t.Fatal("a head without a fail reported a clearing")
	}
	if !clearFail(a, h1, domain.LadoVerifyRequiredChecks, domain.LadoVerifyConfirm, 7) {
		t.Fatal("the required_checks fail of h1 did not clear")
	}
	// After the clearing a new fail of the same head and kind is a new row.
	if !open(a, h2, domain.LadoVerifyCommands, "command_failed", 8) {
		t.Fatal("a fail after the clearing did not open a new row")
	}
	for name, err := range map[string]error{
		"a wait clearing": func() error {
			_, err := s.ClearLadoVerifyItemFail(ctx, a, h1, domain.LadoVerifyCommands, domain.LadoVerifyWait, at(9))
			return err
		}(),
		"a fail clearing": func() error {
			_, err := s.ClearLadoVerifyItemFail(ctx, a, h1, domain.LadoVerifyCommands, domain.LadoVerifyFail, at(9))
			return err
		}(),
		"an unknown kind": func() error {
			_, err := s.OpenLadoVerifyItemFail(ctx, domain.LadoVerifyItemFail{ExecutionSessionID: a, HeadSHA: h1, Kind: "lint", FailedAt: at(9)})
			return err
		}(),
		"a fail of no execution": func() error {
			_, err := s.OpenLadoVerifyItemFail(ctx, domain.LadoVerifyItemFail{ExecutionSessionID: "missing", HeadSHA: h1, Kind: domain.LadoVerifyCommands, FailedAt: at(9)})
			return err
		}(),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}

	got, err := s.ListLadoVerifyItemFails(ctx, []domain.SessionID{a})
	if err != nil {
		t.Fatalf("list the fails of a: %v", err)
	}
	type row struct {
		head    string
		kind    domain.LadoVerifyKind
		code    string
		failed  time.Time
		cleared time.Time
		outcome domain.LadoVerifyOutcome
	}
	want := []row{
		{h1, domain.LadoVerifyCommands, "command_failed", at(1), time.Time{}, ""},
		{h1, domain.LadoVerifyRequiredChecks, "checks_failed", at(2), at(7), domain.LadoVerifyConfirm},
		{h2, domain.LadoVerifyCommands, "command_failed", at(3), at(5), domain.LadoVerifyPass},
		{h2, domain.LadoVerifyCommands, "command_failed", at(8), time.Time{}, ""},
	}
	if len(got) != len(want) {
		t.Fatalf("fails of a = %+v, want %d rows", got, len(want))
	}
	for i, f := range got {
		r := row{head: f.HeadSHA, kind: f.Kind, code: f.Code, failed: f.FailedAt, outcome: f.ClearedOutcome}
		if f.ClearedAt != nil {
			r.cleared = *f.ClearedAt
		}
		if f.ID == "" || f.ExecutionSessionID != a || f.PRURL != prURL || r.head != want[i].head || r.kind != want[i].kind ||
			r.code != want[i].code || !r.failed.Equal(want[i].failed) || !r.cleared.Equal(want[i].cleared) ||
			r.outcome != want[i].outcome || f.Open() != want[i].cleared.IsZero() {
			t.Errorf("fail %d = %+v, want %+v", i, f, want[i])
		}
	}
	both, err := s.ListLadoVerifyItemFails(ctx, []domain.SessionID{a, b})
	if err != nil || len(both) != 5 || both[4].ExecutionSessionID != b || !both[4].Open() {
		t.Fatalf("fails of a and b = (%+v, %v), want a's four then b's open one", both, err)
	}

	first, err = s.FirstLadoVerifyItemFailAt(ctx, "mer")
	if err != nil || first == nil || !first.Equal(at(1)) {
		t.Fatalf("first fail of mer = (%v, %v), want %v", first, err, at(1))
	}
	if first, err := s.FirstLadoVerifyItemFailAt(ctx, "other"); err != nil || first != nil {
		t.Fatalf("first fail of another project = (%v, %v), want nil", first, err)
	}
}
