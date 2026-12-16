package ladometrics

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const (
	prA = "https://github.com/acme/app/pull/1"
	prB = "https://github.com/acme/app/pull/2"
)

func item(kind domain.LadoVerifyKind, outcome domain.LadoVerifyOutcome, code string) domain.LadoVerifyItem {
	return domain.LadoVerifyItem{Kind: kind, Outcome: outcome, Code: code}
}

func record(session, pr, head string, minutes int, items ...domain.LadoVerifyItem) domain.LadoMetricsVerification {
	return domain.LadoMetricsVerification{
		SessionID: domain.SessionID(session), PRURL: pr, HeadSHA: head,
		Items: items, ComputedAt: at(minutes), FirstSeenAt: at(minutes),
	}
}

func failRow(session, pr, head string, kind domain.LadoVerifyKind, code string, failed int, cleared *int, outcome domain.LadoVerifyOutcome) domain.LadoVerifyItemFail {
	f := domain.LadoVerifyItemFail{
		ID: session + head + string(kind), ExecutionSessionID: domain.SessionID(session), PRURL: pr, HeadSHA: head,
		Kind: kind, Code: code, FailedAt: at(failed),
	}
	if cleared != nil {
		c := at(*cleared)
		f.ClearedAt, f.ClearedOutcome = &c, outcome
	}
	return f
}

func minutes(n int) *int { return &n }

// summaryOf returns the summary of kind.
func summaryOf(t *testing.T, bs blocks, kind domain.LadoVerifyKind) VerifyKindSummary {
	t.Helper()
	for _, sum := range bs.summaries() {
		if sum.Kind == kind {
			return sum
		}
	}
	t.Fatalf("no summary for %s", kind)
	return VerifyKindSummary{}
}

func TestReplayBlocks(t *testing.T) {
	commands, titles, base := domain.LadoVerifyCommands, domain.LadoVerifyCommitMessages, domain.LadoVerifyBaseBranch
	fail, pass, wait := domain.LadoVerifyFail, domain.LadoVerifyPass, domain.LadoVerifyWait
	for _, tc := range []struct {
		name    string
		state   domain.PRState
		cancel  bool
		extra   []domain.LadoMetricsPR
		records []domain.LadoMetricsVerification
		fails   []domain.LadoVerifyItemFail
		kind    domain.LadoVerifyKind
		want    VerifyKindSummary
	}{
		{
			name: "a fail fixed by a push", kind: commands,
			records: []domain.LadoMetricsVerification{
				record("s", prA, "h1", 10, item(commands, fail, "commands_failed")),
				record("s", prA, "h2", 20, item(commands, pass, "")),
			},
			want: VerifyKindSummary{Blocked: 1, Fixed: 1},
		},
		{
			name: "a commands fail cleared on its head is a false alarm", kind: commands,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 20, item(commands, pass, ""))},
			fails:   []domain.LadoVerifyItemFail{failRow("s", prA, "h1", commands, "commands_failed", 10, minutes(20), pass)},
			want:    VerifyKindSummary{Blocked: 1, SameHead: 1},
		},
		{
			name: "fail, wait, pass on one head", kind: commands,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 30, item(commands, pass, ""))},
			fails:   []domain.LadoVerifyItemFail{failRow("s", prA, "h1", commands, "commands_failed", 10, minutes(30), pass)},
			want:    VerifyKindSummary{Blocked: 1, SameHead: 1},
		},
		{
			name: "a PR title fixed on the same head is resolved off the code", kind: titles,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 20, item(titles, pass, ""))},
			fails:   []domain.LadoVerifyItemFail{failRow("s", prA, "h1", titles, "bad_title", 10, minutes(20), pass)},
			want:    VerifyKindSummary{Blocked: 1, ResolvedOffCode: 1},
		},
		{
			name: "a base overlap still open when the PR merged", kind: base, state: domain.PRStateMerged,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 10, item(base, fail, domain.LadoCodeBaseOverlap))},
			want:    VerifyKindSummary{Blocked: 1, Overridden: 1},
		},
		{
			name: "still failing when the PR closed", kind: commands, state: domain.PRStateClosed,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 10, item(commands, fail, "commands_failed"))},
			want:    VerifyKindSummary{Blocked: 1, Abandoned: 1},
		},
		{
			name: "still failing when the task was cancelled", kind: commands, cancel: true,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 10, item(commands, fail, "commands_failed"))},
			want:    VerifyKindSummary{Blocked: 1, Abandoned: 1},
		},
		{
			name: "still failing", kind: commands,
			records: []domain.LadoMetricsVerification{
				record("s", prA, "h1", 10, item(commands, fail, "commands_failed")),
				record("s", prA, "h2", 20, item(commands, wait, "commands_running")),
			},
			want: VerifyKindSummary{Blocked: 1, Open: 1},
		},
		{
			name: "fail on two heads is one block", kind: commands,
			records: []domain.LadoMetricsVerification{
				record("s", prA, "h1", 10, item(commands, fail, "commands_failed")),
				record("s", prA, "h2", 20, item(commands, fail, "commands_failed")),
				record("s", prA, "h3", 30, item(commands, pass, "")),
			},
			want: VerifyKindSummary{Blocked: 1, Fixed: 1},
		},
		{
			name: "another PR's pass does not end a block", kind: commands,
			extra: []domain.LadoMetricsPR{pullRequest("s", prB, 2, domain.PRStateOpen)},
			records: []domain.LadoMetricsVerification{
				record("s", prA, "h1", 10, item(commands, fail, "commands_failed")),
				record("s", prB, "g1", 20, item(commands, pass, "")),
			},
			want: VerifyKindSummary{Blocked: 1, Open: 1},
		},
		{
			name: "a fail row cleared and a later fail on the same head are two blocks", kind: commands,
			records: []domain.LadoMetricsVerification{record("s", prA, "h1", 40, item(commands, fail, "commands_failed"))},
			fails: []domain.LadoVerifyItemFail{
				failRow("s", prA, "h1", commands, "commands_failed", 10, minutes(20), pass),
				failRow("s", prA, "h1", commands, "commands_failed", 30, nil, ""),
			},
			want: VerifyKindSummary{Blocked: 2, SameHead: 1, Open: 1},
		},
		{
			name: "a fail row of another head does not end the block on the new head", kind: commands,
			records: []domain.LadoMetricsVerification{record("s", prA, "h2", 40, item(commands, fail, "commands_failed"))},
			fails: []domain.LadoVerifyItemFail{
				failRow("s", prA, "h1", commands, "commands_failed", 10, nil, ""),
				failRow("s", prA, "h2", commands, "commands_failed", 20, nil, ""),
			},
			want: VerifyKindSummary{Blocked: 1, Open: 1},
		},
		{
			name: "a PR the execution no longer counts is left out", kind: commands,
			records: []domain.LadoMetricsVerification{
				record("s", "https://github.com/acme/app/pull/9", "h1", 10, item(commands, fail, "commands_failed")),
			},
			want: VerifyKindSummary{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := execution("s", 0)
			if tc.cancel {
				exec.TaskCancelledAt = at(50)
			}
			state := tc.state
			if state == "" {
				state = domain.PRStateOpen
			}
			f := facts{
				executions: []domain.LadoMetricsExecution{exec},
				prs:        append([]domain.LadoMetricsPR{pullRequest("s", prA, 1, state)}, tc.extra...),
				records:    tc.records,
				fails:      tc.fails,
			}
			got := summaryOf(t, replayBlocks(f), tc.kind)
			tc.want.Kind = tc.kind
			if got != tc.want {
				t.Fatalf("summary = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestReplayBlocksKeepTheOpeningCode(t *testing.T) {
	base := domain.LadoVerifyBaseBranch
	f := facts{
		executions: []domain.LadoMetricsExecution{execution("s", 0)},
		prs:        []domain.LadoMetricsPR{pullRequest("s", prA, 1, domain.PRStateMerged)},
		records: []domain.LadoMetricsVerification{
			record("s", prA, "h1", 10, item(base, domain.LadoVerifyFail, domain.LadoCodeBaseOverlap)),
		},
	}
	bs := replayBlocks(f)
	if len(bs) != 1 || bs[0].Code != domain.LadoCodeBaseOverlap || bs[0].End != EndOverridden || !bs[0].OpenedAt.Equal(at(10)) || bs[0].Head != "h1" {
		t.Fatalf("blocks = %+v", bs)
	}
}

func TestSameHeadFalseAlarmKinds(t *testing.T) {
	alarms := map[domain.LadoVerifyKind]bool{
		domain.LadoVerifyCommands: true, domain.LadoVerifyRequiredChecks: true, domain.LadoVerifyReview: true,
	}
	for _, kind := range append(domain.LadoVerifyKinds(), domain.LadoVerifyDBChanges) {
		if sameHeadIsFalseAlarm(kind) != alarms[kind] {
			t.Fatalf("sameHeadIsFalseAlarm(%s) = %v", kind, !alarms[kind])
		}
	}
}
