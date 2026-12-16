package ladoverify

import (
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// failRecord is a record of the head of execution lado-1 computed at at,
// with one commands item of outcome.
func failRecord(head string, at time.Time, outcome domain.LadoVerifyOutcome) domain.LadoVerification {
	code := ""
	if outcome == domain.LadoVerifyFail || outcome == domain.LadoVerifyWait {
		code = "check_failed"
	}
	return domain.LadoVerification{
		ExecutionSessionID: "lado-1",
		HeadSHA:            head,
		PRURL:              "https://github.com/acme/demo/pull/1",
		Items:              []domain.LadoVerifyItem{{Kind: domain.LadoVerifyCommands, Outcome: outcome, Code: code}},
		ComputedAt:         at,
	}
}

// TestRecordItemFails: the loop keeps a fail row per execution, head and
// item, cleared by a pass on the same head even after a wait, never by
// another head's pass.
func TestRecordItemFails(t *testing.T) {
	type step struct {
		head    string
		outcome domain.LadoVerifyOutcome
	}
	type row struct {
		head    string
		cleared domain.LadoVerifyOutcome
	}
	cases := []struct {
		name  string
		steps []step
		want  []row
	}{
		{"fail then pass on the same head", []step{{verifyHead1, "fail"}, {verifyHead1, "pass"}}, []row{{verifyHead1, "pass"}}},
		{"fail, wait, pass on the same head", []step{{verifyHead1, "fail"}, {verifyHead1, "wait"}, {verifyHead1, "pass"}}, []row{{verifyHead1, "pass"}}},
		{"fail, wait, fail stays open", []step{{verifyHead1, "fail"}, {verifyHead1, "wait"}, {verifyHead1, "fail"}}, []row{{verifyHead1, ""}}},
		{"a new head's pass leaves the old head's fail", []step{{verifyHead1, "fail"}, {verifyHead2, "pass"}}, []row{{verifyHead1, ""}}},
		{"a first pass records nothing", []step{{verifyHead1, "pass"}}, nil},
		{"fails again keep one row", []step{{verifyHead1, "fail"}, {verifyHead1, "fail"}, {verifyHead1, "fail"}}, []row{{verifyHead1, ""}}},
		{"confirm and info clear too", []step{{verifyHead1, "fail"}, {verifyHead1, "confirm"}, {verifyHead2, "fail"}, {verifyHead2, "info"}},
			[]row{{verifyHead1, "confirm"}, {verifyHead2, "info"}}},
		{"a fail after the clearing is a new row", []step{{verifyHead1, "fail"}, {verifyHead1, "pass"}, {verifyHead1, "fail"}},
			[]row{{verifyHead1, "pass"}, {verifyHead1, ""}}},
		// A new head's first record is mostly a wait (CI pending, commands
		// running, review pending): the fail after it is still recorded.
		{"wait, fail, pass on a new head", []step{{verifyHead1, "wait"}, {verifyHead1, "fail"}, {verifyHead1, "pass"}},
			[]row{{verifyHead1, "pass"}}},
		{"wait, fail stays open", []step{{verifyHead1, "wait"}, {verifyHead1, "fail"}}, []row{{verifyHead1, ""}}},
		{"pass, wait, fail on the same head", []step{{verifyHead1, "pass"}, {verifyHead1, "wait"}, {verifyHead1, "fail"}},
			[]row{{verifyHead1, ""}}},
		{"back to a head after another", []step{{verifyHead1, "fail"}, {verifyHead2, "wait"}, {verifyHead1, "wait"}, {verifyHead1, "fail"}, {verifyHead1, "pass"}},
			[]row{{verifyHead1, "pass"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newVerifyFixture(t)
			for i, s := range tc.steps {
				f.svc.recordItemFails(f.ctx, failRecord(s.head, t0.Add(time.Duration(i)*time.Minute), s.outcome))
			}
			rows, _ := f.store.itemFailRows()
			if len(rows) != len(tc.want) {
				t.Fatalf("rows = %+v, want %d", rows, len(tc.want))
			}
			for i, want := range tc.want {
				got := rows[i]
				if got.HeadSHA != want.head || got.ClearedOutcome != want.cleared || got.Open() != (want.cleared == "") {
					t.Errorf("row %d = head %s cleared %q (open %v), want head %s cleared %q", i, got.HeadSHA, got.ClearedOutcome, got.Open(), want.head, want.cleared)
				}
				if got.Kind != domain.LadoVerifyCommands || got.Code != "check_failed" || got.PRURL == "" || got.FailedAt.IsZero() {
					t.Errorf("row %d = %+v, want the commands item's code, PR and fail time", i, got)
				}
			}
		})
	}
}

// TestRecordItemFailsWritesOnChange: after the loop wrote a head once it
// writes only when an item changes, a restarted loop clears what an earlier
// one left open, and a write that failed is tried again.
func TestRecordItemFailsWritesOnChange(t *testing.T) {
	f := newVerifyFixture(t)
	f.svc.recordItemFails(f.ctx, failRecord(verifyHead1, t0, domain.LadoVerifyFail))
	_, first := f.store.itemFailRows()
	for i := range 3 {
		f.svc.recordItemFails(f.ctx, failRecord(verifyHead1, t0.Add(time.Duration(i+1)*time.Minute), domain.LadoVerifyFail))
	}
	if _, writes := f.store.itemFailRows(); writes != first {
		t.Errorf("writes = %d after fails again, want still %d", writes, first)
	}

	// Another daemon does not know the row is open, and clears it.
	restarted := New(f.svc.deps)
	restarted.recordItemFails(f.ctx, failRecord(verifyHead1, t0.Add(time.Hour), domain.LadoVerifyPass))
	rows, writes := f.store.itemFailRows()
	if len(rows) != 1 || rows[0].Open() {
		t.Fatalf("rows = %+v, want the fail cleared by the restarted loop", rows)
	}
	restarted.recordItemFails(f.ctx, failRecord(verifyHead1, t0.Add(2*time.Hour), domain.LadoVerifyPass))
	if _, again := f.store.itemFailRows(); again != writes {
		t.Errorf("writes = %d after passes again, want still %d", again, writes)
	}

	// A restarted loop whose first record of the head waits still records
	// the fail after it, once.
	waited := New(f.svc.deps)
	waited.recordItemFails(f.ctx, failRecord(verifyHead2, t0.Add(150*time.Minute), domain.LadoVerifyWait))
	waited.recordItemFails(f.ctx, failRecord(verifyHead2, t0.Add(151*time.Minute), domain.LadoVerifyFail))
	_, opened := f.store.itemFailRows()
	waited.recordItemFails(f.ctx, failRecord(verifyHead2, t0.Add(152*time.Minute), domain.LadoVerifyFail))
	if rows, again := f.store.itemFailRows(); again != opened || len(rows) != 2 || rows[1].HeadSHA != verifyHead2 || !rows[1].Open() {
		t.Fatalf("rows = %+v writes %d (then %d), want one open fail of the new head written once", rows, opened, again)
	}

	// A failed write is tried at the next pass.
	f.store.mu.Lock()
	f.store.itemFailErr = errors.New("database is locked")
	f.store.mu.Unlock()
	restarted.recordItemFails(f.ctx, failRecord(verifyHead1, t0.Add(3*time.Hour), domain.LadoVerifyFail))
	f.store.mu.Lock()
	f.store.itemFailErr = nil
	f.store.mu.Unlock()
	restarted.recordItemFails(f.ctx, failRecord(verifyHead1, t0.Add(4*time.Hour), domain.LadoVerifyFail))
	if rows, _ := f.store.itemFailRows(); len(rows) != 3 || !rows[2].Open() || !rows[2].FailedAt.Equal(t0.Add(4*time.Hour)) {
		t.Errorf("rows = %+v, want a new open fail from the pass after the failed write", rows)
	}
}

// TestVerifyRecordsItemFails: a verification pass records the fail of its
// failing item.
func TestVerifyRecordsItemFails(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	f.git.setBranch(verifyHead1, nil, []string{".github/workflows/ci.yml"})
	f.tick()
	rows, _ := f.store.itemFailRows()
	var paths []domain.LadoVerifyItemFail
	for _, row := range rows {
		if row.Kind == domain.LadoVerifyPaths {
			paths = append(paths, row)
		}
	}
	if len(paths) != 1 || !paths[0].Open() || paths[0].ExecutionSessionID != exec.SessionID || paths[0].HeadSHA != verifyHead1 ||
		paths[0].PRURL != exec.PR.URL {
		t.Errorf("paths fails = %+v, want one open row of the head", paths)
	}
}
