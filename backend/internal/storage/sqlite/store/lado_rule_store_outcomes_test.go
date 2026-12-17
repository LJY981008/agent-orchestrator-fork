package store_test

import (
	"context"
	"database/sql"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoValidatorRule is a user rule whose validator the operation applies to.
func ladoValidatorRule(id string, operation domain.LadoRuleOperation) domain.LadoRule {
	rule := ladoUserRule(id, ladoRuleAt)
	rule.Version.Content.Enforcement = []domain.LadoEnforcement{domain.LadoEnforcementValidator}
	rule.Version.Content.Operation = operation
	return rule
}

func ladoRuleVersionOperation(t *testing.T, raw *sql.DB, version domain.LadoRuleVersionID) string {
	t.Helper()
	var operation string
	if err := raw.QueryRow(`SELECT operation FROM lado_rule_versions WHERE id = ?`, string(version)).Scan(&operation); err != nil {
		t.Fatalf("read the operation of %s: %v", version, err)
	}
	return operation
}

// A version keeps observe through the store and reads back with the hash it
// was stored with; every other version is enforce in the column and the
// empty value in the content, as is a prompt-only rule asked to observe.
func TestLadoRuleVersionOperationRoundTrips(t *testing.T) {
	ctx := context.Background()
	s, raw := openLadoMultiRepoStore(t)
	for _, tc := range []struct {
		rule        domain.LadoRule
		wantContent domain.LadoRuleOperation
		wantColumn  string
	}{
		{ladoValidatorRule("lado-rule-observe", domain.LadoRuleObserve), domain.LadoRuleObserve, "observe"},
		{ladoValidatorRule("lado-rule-enforce", domain.LadoRuleEnforce), "", "enforce"},
		{ladoValidatorRule("lado-rule-default", ""), "", "enforce"},
		{func() domain.LadoRule {
			rule := ladoUserRule("lado-rule-prompt", ladoRuleAt)
			rule.Version.Content.Operation = domain.LadoRuleObserve
			return rule
		}(), "", "enforce"},
	} {
		created := mustCreateLadoRule(t, s, tc.rule)
		read := mustLadoRule(t, s, tc.rule.ID)
		if got := read.Version.Content.Operation; got != tc.wantContent {
			t.Errorf("%s: read operation = %q, want %q", tc.rule.ID, got, tc.wantContent)
		}
		if read.Version.SHA256 != read.Version.Content.SHA256() || read.Version.SHA256 != created.Version.SHA256 {
			t.Errorf("%s: the stored hash no longer matches the content read back", tc.rule.ID)
		}
		if got := ladoRuleVersionOperation(t, raw, read.Version.ID); got != tc.wantColumn {
			t.Errorf("%s: operation column = %q, want %q", tc.rule.ID, got, tc.wantColumn)
		}
		versions, err := s.ListLadoRuleVersions(ctx, tc.rule.ID)
		if err != nil || len(versions) != 1 || versions[0].Content.Operation != tc.wantContent {
			t.Errorf("%s: versions = (%+v, %v), want one with operation %q", tc.rule.ID, versions, err, tc.wantContent)
		}
	}
	rules, err := s.ListLadoRules(ctx, false)
	if err != nil {
		t.Fatalf("ListLadoRules: %v", err)
	}
	for _, rule := range rules {
		if rule.ID == "lado-rule-observe" && rule.Version.Content.Operation != domain.LadoRuleObserve {
			t.Errorf("the listed observe rule reads operation %q", rule.Version.Content.Operation)
		}
	}

	// A new version of the observe rule that drops the mode is enforce again.
	next := ladoNextVersion("lado-rule-observe", "lado-rule-observe-v2", "Write commit messages in English.", ladoRuleAt.Add(time.Hour))
	next.Content.Enforcement = []domain.LadoEnforcement{domain.LadoEnforcementValidator}
	updated, err := s.AddLadoRuleVersion(ctx, next, 1, ladoRuleProof("operation-nonce", "lado-rule-observe"), ladoRuleEvent("rule.updated", "lado-rule-observe", next.CreatedAt))
	if err != nil {
		t.Fatalf("AddLadoRuleVersion: %v", err)
	}
	if updated.Version.Content.Operation != "" || ladoRuleVersionOperation(t, raw, updated.Version.ID) != "enforce" {
		t.Errorf("the version without a mode reads operation %q", updated.Version.Content.Operation)
	}
}

// Rule outcomes (#124): writing the same verdict again changes no row, its
// updated_at or change_log; a changed verdict or summary publishes one
// change; a fix request publishes none and survives later writes; the
// counts and the list see observe rows only, and the block count sees
// enforce fails with a fix request on other heads of the same PR.
func TestLadoRuleOutcomesRecordCountAndList(t *testing.T) {
	ctx := context.Background()
	s, raw := openLadoMultiRepoStore(t)
	observe := mustCreateLadoRule(t, s, ladoValidatorRule("lado-rule-observe", domain.LadoRuleObserve))
	enforce := mustCreateLadoRule(t, s, ladoValidatorRule("lado-rule-enforce", ""))
	a := mustLadoExecution(t, s, "outcome-a", ladoVerifyAt, false)
	b := mustLadoExecution(t, s, "outcome-b", ladoVerifyAt, false)
	const pr1, pr2 = "https://github.com/acme/mer/pull/1", "https://github.com/acme/mer/pull/2"
	h1, h2, h3, h4, h5 := ladoHead('1'), ladoHead('2'), ladoHead('3'), ladoHead('4'), ladoHead('5')
	at := func(minutes int) time.Time { return ladoVerifyAt.Add(time.Duration(minutes) * time.Minute) }

	var seq int64
	if err := raw.QueryRow(`SELECT COALESCE(MAX(seq), 0) FROM change_log`).Scan(&seq); err != nil {
		t.Fatal(err)
	}
	// changes counts the changes since the last call: every one must be a
	// lado_rule_outcomes change of rule in project mer.
	changes := func(rule domain.LadoRuleID) int {
		t.Helper()
		var n, all int
		var last int64
		if err := raw.QueryRow(`SELECT COUNT(*), COALESCE(MAX(seq), ?) FROM change_log WHERE seq > ? AND project_id = 'mer'
			AND session_id IS NULL AND json_extract(payload, '$.kind') = 'lado_rule_outcomes'
			AND json_extract(payload, '$.ruleId') = ? AND json_extract(payload, '$.projectId') = 'mer'`, seq, seq, string(rule)).Scan(&n, &last); err != nil {
			t.Fatal(err)
		}
		if err := raw.QueryRow(`SELECT COUNT(*) FROM change_log WHERE seq > ?`, seq).Scan(&all); err != nil {
			t.Fatal(err)
		}
		if all != n {
			t.Fatalf("%d changes since %d, %d of them outcome changes of %s", all, seq, n, rule)
		}
		seq = max(seq, last)
		return n
	}
	record := func(rule domain.LadoRule, exec domain.LadoExecution, prURL, head string, kind domain.LadoVerifyKind, outcome domain.LadoVerifyOutcome, summary string, minutes int) bool {
		t.Helper()
		changed, err := s.UpsertLadoRuleOutcome(ctx, domain.LadoRuleOutcome{
			RuleID: rule.ID, RuleVersionID: rule.Version.ID, Operation: rule.Version.Content.EffectiveOperation(),
			TaskID: exec.TaskID, ExecutionSessionID: string(exec.SessionID), PRURL: prURL, HeadSHA: head,
			ItemKind: kind, Outcome: outcome, Code: string(kind) + "_failed", Summary: summary,
			CreatedAt: at(minutes), UpdatedAt: at(minutes),
		})
		if err != nil {
			t.Fatalf("record %s %s %s at %d: %v", rule.ID, head, kind, minutes, err)
		}
		return changed
	}
	observations := func(limit int) []domain.LadoRuleOutcome {
		t.Helper()
		list, err := s.ListLadoRuleObservations(ctx, observe.ID, limit)
		if err != nil {
			t.Fatalf("ListLadoRuleObservations: %v", err)
		}
		return list
	}

	if !record(observe, a, pr1, h1, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "subject in English", 1) || changes(observe.ID) != 1 {
		t.Fatal("the first outcome did not record with one change")
	}
	// The verification loop computes the same verdict again.
	if record(observe, a, pr1, h1, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "subject in English", 2) || changes(observe.ID) != 0 {
		t.Fatal("the same verdict again changed the row or published a change")
	}
	if got := observations(10); len(got) != 1 || !got[0].UpdatedAt.Equal(at(1)) || !got[0].CreatedAt.Equal(at(1)) {
		t.Fatalf("after the same verdict = %+v, want one row updated at minute 1", got)
	}
	if !record(observe, a, pr1, h1, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "body in English", 3) || changes(observe.ID) != 1 {
		t.Fatal("a changed summary did not publish one change")
	}
	if err := s.MarkLadoRuleOutcomeFixRequested(ctx, observe.ID, string(a.SessionID), pr1, h1, domain.LadoVerifyCommitMessages); err != nil {
		t.Fatalf("MarkLadoRuleOutcomeFixRequested: %v", err)
	}
	if err := s.MarkLadoRuleOutcomeFixRequested(ctx, observe.ID, string(a.SessionID), pr1, h2, domain.LadoVerifyCommitMessages); err != nil {
		t.Fatalf("MarkLadoRuleOutcomeFixRequested without a row: %v", err)
	}
	if n := changes(observe.ID); n != 0 {
		t.Fatalf("a fix request published %d changes", n)
	}
	if !record(observe, a, pr1, h1, domain.LadoVerifyCommitMessages, domain.LadoVerifyConfirm, "body in English", 4) || changes(observe.ID) != 1 {
		t.Fatal("a changed outcome did not publish one change")
	}
	got := observations(10)
	if len(got) != 1 || !got[0].FixRequested || !got[0].CreatedAt.Equal(at(1)) || !got[0].UpdatedAt.Equal(at(4)) ||
		got[0].Outcome != domain.LadoVerifyConfirm || got[0].Summary != "body in English" {
		t.Fatalf("after the changes = %+v, want the confirm kept with its fix request and first time", got)
	}
	want := domain.LadoRuleOutcome{
		RuleID: observe.ID, RuleVersionID: observe.Version.ID, RuleVersion: 1, Operation: domain.LadoRuleObserve,
		TaskID: a.TaskID, ExecutionSessionID: string(a.SessionID), PRURL: pr1, HeadSHA: h1,
		ItemKind: domain.LadoVerifyCommitMessages, Outcome: domain.LadoVerifyConfirm, Code: "commit_messages_failed",
		Summary: "body in English", FixRequested: true, CreatedAt: at(1), UpdatedAt: at(4),
	}
	if got[0] != want {
		t.Fatalf("observation = %+v, want %+v", got[0], want)
	}

	// Another item of the same head, another head, another execution and
	// another PR: runs are (execution, PR) pairs, heads distinct heads.
	record(observe, a, pr1, h1, domain.LadoVerifyPaths, domain.LadoVerifyFail, "", 5)
	record(observe, a, pr1, h2, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 6)
	record(observe, b, pr1, h2, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 7)
	record(observe, a, pr2, h3, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 8)
	if n := changes(observe.ID); n != 4 {
		t.Fatalf("four new outcomes published %d changes", n)
	}

	// Enforce rows of the other rule on PR 1 of execution a.
	record(enforce, a, pr1, h1, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 10)
	record(enforce, a, pr1, h2, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 11)
	record(enforce, a, pr1, h3, domain.LadoVerifyCommitMessages, domain.LadoVerifyConfirm, "", 12)
	record(enforce, a, pr1, h4, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 13)
	record(enforce, a, pr1, h4, domain.LadoVerifyPaths, domain.LadoVerifyFail, "", 13)
	record(enforce, a, pr2, h5, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 14)
	record(enforce, b, pr1, h5, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, "", 15)
	if n := changes(enforce.ID); n != 7 {
		t.Fatalf("seven enforce outcomes published %d changes", n)
	}
	for _, row := range []struct {
		exec domain.LadoExecution
		pr   string
		head string
		kind domain.LadoVerifyKind
	}{
		{a, pr1, h1, domain.LadoVerifyCommitMessages},
		{a, pr1, h3, domain.LadoVerifyCommitMessages},
		{a, pr1, h4, domain.LadoVerifyCommitMessages},
		{a, pr1, h4, domain.LadoVerifyPaths},
		{a, pr2, h5, domain.LadoVerifyCommitMessages},
		{b, pr1, h5, domain.LadoVerifyCommitMessages},
	} {
		if err := s.MarkLadoRuleOutcomeFixRequested(ctx, enforce.ID, string(row.exec.SessionID), row.pr, row.head, row.kind); err != nil {
			t.Fatalf("MarkLadoRuleOutcomeFixRequested: %v", err)
		}
	}
	if n := changes(enforce.ID); n != 0 {
		t.Fatalf("fix requests published %d changes", n)
	}
	blocked := func(exceptHead string) int {
		t.Helper()
		n, err := s.CountLadoRuleEnforceFailHeads(ctx, enforce.ID, string(a.SessionID), pr1, exceptHead)
		if err != nil {
			t.Fatalf("CountLadoRuleEnforceFailHeads: %v", err)
		}
		return n
	}
	// h1 and h4 failed with a fix request; h2 had none, h3 only a confirm,
	// and h5 is another PR or execution. h4's two items count once.
	if n := blocked(""); n != 2 {
		t.Errorf("enforce fail heads = %d, want 2", n)
	}
	if n := blocked(h4); n != 1 {
		t.Errorf("enforce fail heads other than h4 = %d, want 1", n)
	}
	if n, err := s.CountLadoRuleEnforceFailHeads(ctx, observe.ID, string(a.SessionID), pr1, ""); err != nil || n != 0 {
		t.Errorf("enforce fail heads of the observe rule = (%d, %v), want 0", n, err)
	}

	counts, err := s.LadoRuleObservationCounts(ctx, []domain.LadoRuleID{observe.ID, enforce.ID, "lado-rule-missing"})
	if err != nil {
		t.Fatalf("LadoRuleObservationCounts: %v", err)
	}
	if wantCounts := map[domain.LadoRuleID]domain.LadoRuleObservationCounts{
		observe.ID:          {Runs: 3, Heads: 3},
		enforce.ID:          {},
		"lado-rule-missing": {},
	}; !maps.Equal(counts, wantCounts) {
		t.Errorf("observation counts = %v, want %v", counts, wantCounts)
	}
	if counts, err := s.LadoRuleObservationCounts(ctx, nil); err != nil || len(counts) != 0 {
		t.Errorf("observation counts of no rule = (%v, %v), want none", counts, err)
	}

	heads := func(list []domain.LadoRuleOutcome) []string {
		out := make([]string, 0, len(list))
		for _, o := range list {
			out = append(out, o.HeadSHA+" "+string(o.ItemKind))
		}
		return out
	}
	if got := heads(observations(10)); !slices.Equal(got, []string{
		h3 + " commit_messages", h2 + " commit_messages", h2 + " commit_messages", h1 + " paths", h1 + " commit_messages",
	}) {
		t.Errorf("observations = %v, want newest first", got)
	}
	if got := observations(2); len(got) != 2 || got[0].HeadSHA != h3 || got[1].ExecutionSessionID != string(b.SessionID) {
		t.Errorf("two newest observations = %+v", got)
	}
	if got := observations(0); len(got) != 0 {
		t.Errorf("observations of limit 0 = %+v, want none", got)
	}
	if list, err := s.ListLadoRuleObservations(ctx, enforce.ID, 10); err != nil || len(list) != 0 {
		t.Errorf("observations of the enforce rule = (%+v, %v), want none", list, err)
	}

	// A passing head loses its row, once.
	deleted, err := s.DeleteLadoRuleOutcome(ctx, observe.ID, string(a.SessionID), pr1, h1, domain.LadoVerifyPaths)
	if err != nil || !deleted || changes(observe.ID) != 1 {
		t.Fatalf("delete = (%v, %v), want the row deleted with one change", deleted, err)
	}
	deleted, err = s.DeleteLadoRuleOutcome(ctx, observe.ID, string(a.SessionID), pr1, h1, domain.LadoVerifyPaths)
	if err != nil || deleted || changes(observe.ID) != 0 {
		t.Fatalf("second delete = (%v, %v), want nothing deleted", deleted, err)
	}

	for name, o := range map[string]domain.LadoRuleOutcome{
		"no operation": {RuleID: observe.ID, RuleVersionID: observe.Version.ID, TaskID: a.TaskID, ExecutionSessionID: string(a.SessionID),
			HeadSHA: h1, ItemKind: domain.LadoVerifyPaths, Outcome: domain.LadoVerifyFail},
		"a pass": {RuleID: observe.ID, RuleVersionID: observe.Version.ID, Operation: domain.LadoRuleObserve, TaskID: a.TaskID,
			ExecutionSessionID: string(a.SessionID), HeadSHA: h1, ItemKind: domain.LadoVerifyPaths, Outcome: domain.LadoVerifyPass},
		"no head": {RuleID: observe.ID, RuleVersionID: observe.Version.ID, Operation: domain.LadoRuleObserve, TaskID: a.TaskID,
			ExecutionSessionID: string(a.SessionID), ItemKind: domain.LadoVerifyPaths, Outcome: domain.LadoVerifyFail},
	} {
		if _, err := s.UpsertLadoRuleOutcome(ctx, o); err == nil {
			t.Errorf("an outcome with %s was recorded", name)
		}
	}
}
