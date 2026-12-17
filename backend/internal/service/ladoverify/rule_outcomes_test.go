package ladoverify

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

// The rule behind the fixture's commit message validator (#124).
const (
	ruleKorean        domain.LadoRuleID        = "git.commit.message.korean"
	ruleKoreanVersion domain.LadoRuleVersionID = "rv-korean-1"
)

var verifyEnglishCommit = Commit{SHA: strings.Repeat("cd", 20), Message: "Add the login page for users"}

// verifyRuleOutcomes is lado_rule_outcomes as the store keeps it: one row
// per rule, execution, PR, head and item, changed only when its verdict
// differs. upserts counts the writes asked for, changes the rows the store
// added, changed or removed (one change_log row each), deletes the removals
// asked for; err fails every call.
type verifyRuleOutcomes struct {
	rows    []domain.LadoRuleOutcome
	upserts int
	changes int
	deletes int
	err     error
}

func sameRuleOutcomeRow(row domain.LadoRuleOutcome, ruleID domain.LadoRuleID, session, prURL, head string, kind domain.LadoVerifyKind) bool {
	return row.RuleID == ruleID && row.ExecutionSessionID == session && row.PRURL == prURL && row.HeadSHA == head && row.ItemKind == kind
}

func (s *verifyStore) UpsertLadoRuleOutcome(_ context.Context, o domain.LadoRuleOutcome) (bool, error) {
	switch {
	case o.RuleID == "" || o.RuleVersionID == "" || o.TaskID == "" || o.ExecutionSessionID == "" || o.HeadSHA == "" || o.ItemKind == "":
		return false, errors.New("a rule, a rule version, a task, an execution, a head and an item are required")
	case !domain.ValidLadoRuleOperation(o.Operation):
		return false, errors.New("operation is neither observe nor enforce")
	case o.Outcome != domain.LadoVerifyFail && o.Outcome != domain.LadoVerifyConfirm:
		return false, errors.New("outcome is neither fail nor confirm")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.ruleOutcomes
	r.upserts++
	if r.err != nil {
		return false, r.err
	}
	for i, row := range r.rows {
		if !sameRuleOutcomeRow(row, o.RuleID, o.ExecutionSessionID, o.PRURL, o.HeadSHA, o.ItemKind) {
			continue
		}
		if row.Outcome == o.Outcome && row.Code == o.Code && row.Summary == o.Summary {
			return false, nil
		}
		r.rows[i].Outcome, r.rows[i].Code, r.rows[i].Summary, r.rows[i].UpdatedAt = o.Outcome, o.Code, o.Summary, o.UpdatedAt
		r.changes++
		return true, nil
	}
	o.FixRequested = false
	r.rows = append(r.rows, o)
	r.changes++
	return true, nil
}

func (s *verifyStore) MarkLadoRuleOutcomeFixRequested(_ context.Context, ruleID domain.LadoRuleID, session, prURL, head string, kind domain.LadoVerifyKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.ruleOutcomes
	if r.err != nil {
		return r.err
	}
	for i, row := range r.rows {
		if sameRuleOutcomeRow(row, ruleID, session, prURL, head, kind) {
			r.rows[i].FixRequested = true
		}
	}
	return nil
}

func (s *verifyStore) DeleteLadoRuleOutcome(_ context.Context, ruleID domain.LadoRuleID, session, prURL, head string, kind domain.LadoVerifyKind) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.ruleOutcomes
	r.deletes++
	if r.err != nil {
		return false, r.err
	}
	i := slices.IndexFunc(r.rows, func(row domain.LadoRuleOutcome) bool {
		return sameRuleOutcomeRow(row, ruleID, session, prURL, head, kind)
	})
	if i < 0 {
		return false, nil
	}
	r.rows = slices.Delete(r.rows, i, i+1)
	r.changes++
	return true, nil
}

func (s *verifyStore) CountLadoRuleEnforceFailHeads(_ context.Context, ruleID domain.LadoRuleID, session, prURL, exceptHead string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ruleOutcomes.err != nil {
		return 0, s.ruleOutcomes.err
	}
	heads := map[string]bool{}
	for _, row := range s.ruleOutcomes.rows {
		if row.RuleID == ruleID && row.ExecutionSessionID == session && row.PRURL == prURL && row.HeadSHA != exceptHead &&
			row.Operation == domain.LadoRuleEnforce && row.Outcome == domain.LadoVerifyFail && row.FixRequested {
			heads[row.HeadSHA] = true
		}
	}
	return len(heads), nil
}

// ruleOutcome returns the row of the commit message rule on the PR's head.
func (s *verifyStore) ruleOutcome(session domain.SessionID, prURL, head string) (domain.LadoRuleOutcome, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, row := range s.ruleOutcomes.rows {
		if sameRuleOutcomeRow(row, ruleKorean, string(session), prURL, head, domain.LadoVerifyCommitMessages) {
			return row, true
		}
	}
	return domain.LadoRuleOutcome{}, false
}

func (s *verifyStore) ruleOutcomeCounts() (upserts, changes, deletes int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ruleOutcomes.upserts, s.ruleOutcomes.changes, s.ruleOutcomes.deletes
}

// useRuleSnapshot gives the execution a lado-policy/4 snapshot whose
// commit message rule has the operation (empty for enforce) and whose
// protected paths rule is protected.
func (f *verifyFixture) useRuleSnapshot(exec domain.LadoExecution, operation domain.LadoRuleOperation) {
	f.t.Helper()
	locale, err := json.Marshal(domain.DefaultLadoCommitLocaleConfig())
	if err != nil {
		f.t.Fatal(err)
	}
	paths, err := json.Marshal(domain.LadoProtectedPathsConfig{Globs: domain.DefaultLadoProtectedPaths()})
	if err != nil {
		f.t.Fatal(err)
	}
	content, err := json.Marshal(ladopolicy.SnapshotContent{
		Compiler: ladopolicy.Compiler,
		Rules: []ladopolicy.SnapshotRule{
			{RuleID: ruleKorean, VersionID: ruleKoreanVersion, Version: 1, Name: "Korean commit messages", Operation: operation},
			{RuleID: domain.LadoRuleProtectedPaths, VersionID: "rv-paths-1", Version: 1, Name: "Protected paths", Protected: true},
		},
		Validators: []ladopolicy.SnapshotValidator{
			{RuleID: ruleKorean, Kind: ladopolicy.ValidatorCommitMessageLocale, Config: locale, Operation: operation},
			{RuleID: domain.LadoRuleProtectedPaths, Kind: ladopolicy.ValidatorProtectedPaths, Config: paths},
		},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.reads.mu.Lock()
	defer f.reads.mu.Unlock()
	f.reads.snapshots[exec.PlanApprovalID] = domain.LadoPolicySnapshot{ID: exec.PolicySnapshotID, ApprovalID: exec.PlanApprovalID, Content: content}
}

func (f *verifyFixture) nextPass() {
	f.t.Helper()
	f.clock.advance(time.Minute)
	f.tick()
}

func commitDetails(t *testing.T, item domain.LadoVerifyItem) domain.LadoCommitMessagesDetails {
	t.Helper()
	var details domain.LadoCommitMessagesDetails
	if err := json.Unmarshal(item.Details, &details); err != nil {
		t.Fatal(err)
	}
	return details
}

// messagesAbout returns the messages that name the item, as a fix request
// or the hand-over does.
func messagesAbout(messages []string, kind domain.LadoVerifyKind) []string {
	var out []string
	for _, message := range messages {
		if strings.Contains(message, "the "+string(kind)+" item failed") || strings.Contains(message, "The "+string(kind)+" item failed") {
			out = append(out, message)
		}
	}
	return out
}

// An observe rule's English commit does not block: the item is info
// rule_observed with the code it would have had, the record's overall does
// not fail for it, no fix request goes out, and the verdict is recorded as
// observe once, however often the head is computed again.
func TestObserveRuleRecordsCommitMessagesWithoutBlocking(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	f.useRuleSnapshot(exec, domain.LadoRuleObserve)
	f.git.setBranch(verifyHead1, []Commit{verifyEnglishCommit}, []string{"src/login.go"})

	f.tick()
	record := f.record(exec.SessionID, verifyHead1)
	item := verifyItemOf(t, record, domain.LadoVerifyCommitMessages)
	if item.Outcome != domain.LadoVerifyInfo || item.Code != domain.LadoCodeRuleObserved {
		t.Fatalf("commit_messages = %s/%s, want info/%s", item.Outcome, item.Code, domain.LadoCodeRuleObserved)
	}
	details := commitDetails(t, item)
	if details.Observed != domain.LadoCodeCommitMessagesFailed || details.BlockLimit != 0 || len(details.Commits) != 1 {
		t.Errorf("details = %+v, want the commit and observed %s", details, domain.LadoCodeCommitMessagesFailed)
	}
	passing := record
	passing.Items = slices.Clone(record.Items)
	for i := range passing.Items {
		if passing.Items[i].Kind == domain.LadoVerifyCommitMessages {
			passing.Items[i] = domain.LadoVerifyItem{Kind: domain.LadoVerifyCommitMessages, Outcome: domain.LadoVerifyPass, Details: json.RawMessage("{}")}
		}
	}
	got, _ := record.Overall()
	want, _ := passing.Overall()
	if got != want {
		t.Errorf("overall = %s, want %s as with a passing commit_messages item", got, want)
	}
	if asked := messagesAbout(f.sender.to(exec.SessionID), domain.LadoVerifyCommitMessages); len(asked) != 0 || slices.Contains(record.Notified, "commit_messages") {
		t.Errorf("an observe rule's item asked for a fix: %q, notified %v", asked, record.Notified)
	}
	row, ok := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead1)
	if !ok {
		t.Fatal("no rule outcome row for the observed head")
	}
	if row.Operation != domain.LadoRuleObserve || row.Outcome != domain.LadoVerifyFail || row.Code != domain.LadoCodeCommitMessagesFailed ||
		row.RuleVersionID != ruleKoreanVersion || row.TaskID != exec.TaskID || row.FixRequested ||
		!strings.Contains(row.Summary, "cdcdcdc Add the login page for users") {
		t.Errorf("row = %+v, want an observe fail of the version naming the English commit", row)
	}
	sum := verifySHA(t, record)

	f.nextPass()
	f.nextPass()
	if upserts, changes, deletes := f.store.ruleOutcomeCounts(); upserts != 1 || changes != 1 || deletes != 0 {
		t.Errorf("after two more passes: upserts %d, changes %d, deletes %d, want one write and one change", upserts, changes, deletes)
	}
	if again, _ := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead1); !again.UpdatedAt.Equal(row.UpdatedAt) {
		t.Errorf("updated_at moved from %v to %v", row.UpdatedAt, again.UpdatedAt)
	}
	if got := verifySHA(t, f.record(exec.SessionID, verifyHead1)); got != sum {
		t.Errorf("record hash moved from %s to %s", sum, got)
	}
}

// An enforce rule blocks the same commit as before, asks for a fix, and
// marks the head's row as asked.
func TestEnforceRuleBlocksAndMarksTheFixRequest(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	f.useRuleSnapshot(exec, "")
	f.git.setBranch(verifyHead1, []Commit{verifyEnglishCommit}, []string{"src/login.go"})

	f.tick()
	item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCommitMessages)
	if item.Outcome != domain.LadoVerifyFail || item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Fatalf("commit_messages = %s/%s, want fail/%s", item.Outcome, item.Code, domain.LadoCodeCommitMessagesFailed)
	}
	if details := commitDetails(t, item); details.Observed != "" || details.BlockLimit != 0 {
		t.Errorf("details = %+v, want neither observed nor a block limit", details)
	}
	if asked := messagesAbout(f.sender.to(exec.SessionID), domain.LadoVerifyCommitMessages); len(asked) != 1 {
		t.Errorf("fix requests = %d, want one", len(asked))
	}
	row, ok := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead1)
	if !ok || row.Operation != domain.LadoRuleEnforce || row.Outcome != domain.LadoVerifyFail || !row.FixRequested {
		t.Errorf("row = %+v (found %v), want an enforce fail asked to fix", row, ok)
	}
}

// After LADO asked the worker to fix the commit messages on two heads of
// the PR, a third English head goes to the developer: confirm
// rule_block_limit, one hand-over message and no fix request, however often
// it is computed. The protected paths rule keeps failing.
func TestEnforceRuleHandsOverAfterTheBlockLimit(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	f.useRuleSnapshot(exec, "")
	changed := []string{".github/workflows/ci.yml", "src/login.go"}
	for _, head := range []string{verifyHead1, verifyHead2, verifyHead3} {
		f.git.setBranch(head, []Commit{verifyEnglishCommit}, changed)
	}

	f.tick()
	f.push(exec, verifyHead2)
	f.nextPass()
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead2), domain.LadoVerifyCommitMessages); item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Fatalf("second head commit_messages = %s, want %s: one earlier head is below the limit", item.Code, domain.LadoCodeCommitMessagesFailed)
	}
	f.push(exec, verifyHead3)
	f.nextPass()
	record := f.record(exec.SessionID, verifyHead3)
	item := verifyItemOf(t, record, domain.LadoVerifyCommitMessages)
	if item.Outcome != domain.LadoVerifyConfirm || item.Code != domain.LadoCodeRuleBlockLimit {
		t.Fatalf("third head commit_messages = %s/%s, want confirm/%s", item.Outcome, item.Code, domain.LadoCodeRuleBlockLimit)
	}
	if details := commitDetails(t, item); details.BlockLimit != domain.LadoRuleBlockLimit || details.Observed != "" {
		t.Errorf("details = %+v, want block limit %d", details, domain.LadoRuleBlockLimit)
	}
	if paths := verifyItemOf(t, record, domain.LadoVerifyPaths); paths.Outcome != domain.LadoVerifyFail {
		t.Errorf("paths = %s/%s, want the protected path to fail still", paths.Outcome, paths.Code)
	}
	sum := verifySHA(t, record)

	f.nextPass()
	messages := f.sender.to(exec.SessionID)
	about := messagesAbout(messages, domain.LadoVerifyCommitMessages)
	if len(about) != 3 || !strings.HasPrefix(about[2], "LADO checked head 9c0d1e2 of your pull request. The commit_messages item failed again") ||
		!strings.Contains(about[2], "Do not change anything for this item any more") {
		t.Errorf("commit_messages messages = %q, want two fix requests and one hand-over", about)
	}
	if paths := messagesAbout(messages, domain.LadoVerifyPaths); len(paths) != 3 {
		t.Errorf("paths fix requests = %d, want one per head", len(paths))
	}
	record = f.record(exec.SessionID, verifyHead3)
	if !slices.Contains(record.Notified, notifiedRuleBlockLimit) || slices.Contains(record.Notified, "commit_messages") {
		t.Errorf("notified = %v, want the hand-over and no commit_messages fix request", record.Notified)
	}
	if got := verifySHA(t, record); got != sum {
		t.Errorf("record hash moved from %s to %s", sum, got)
	}
	if row, ok := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead3); !ok || row.Outcome != domain.LadoVerifyFail ||
		row.Code != domain.LadoCodeCommitMessagesFailed || row.FixRequested {
		t.Errorf("third head row = %+v (found %v), want the validator's fail, not asked to fix", row, ok)
	}
}

// A head LADO did not ask the worker to fix, as one pushed before the
// request reached it, does not count toward the limit.
func TestBlockLimitCountsOnlyHeadsAskedToFix(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	f.useRuleSnapshot(exec, "")
	for _, head := range []string{verifyHead1, verifyHead2, verifyHead3} {
		f.git.setBranch(head, []Commit{verifyEnglishCommit}, []string{"src/login.go"})
	}
	f.sender.failNext(exec.SessionID, 1)

	f.tick()
	f.push(exec, verifyHead2)
	f.nextPass()
	f.push(exec, verifyHead3)
	f.nextPass()
	if row, ok := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead1); !ok || row.FixRequested {
		t.Fatalf("first head row = %+v (found %v), want a fail not asked to fix", row, ok)
	}
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead3), domain.LadoVerifyCommitMessages); item.Outcome != domain.LadoVerifyFail ||
		item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Errorf("third head commit_messages = %s/%s, want fail/%s: one head was asked to fix", item.Outcome, item.Code, domain.LadoCodeCommitMessagesFailed)
	}
}

// In an execution with two PRs (#64), the blocks of one PR do not count
// toward the other's limit, and the other's record keeps its hash while
// the first PR moves on.
func TestBlockLimitIsPerPullRequest(t *testing.T) {
	f := newVerifyFixture(t)
	exec, back, front := f.addMultiRepoExecution("7", verifyHead1, verifyHead2)
	f.useRuleSnapshot(exec, "")
	for _, head := range []string{verifyHead1, verifyHead2, verifyHead3, verifyHead4} {
		f.git.setBranch(head, []Commit{verifyEnglishCommit}, []string{"src/login.go"})
	}

	f.tick()
	backRecord := f.record(exec.SessionID, verifyHead1)
	if item := verifyItemOf(t, backRecord, domain.LadoVerifyCommitMessages); item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Fatalf("back commit_messages = %s, want %s", item.Code, domain.LadoCodeCommitMessagesFailed)
	}
	sum := verifySHA(t, backRecord)

	f.pushPR(exec, front, "front", verifyHead3)
	f.nextPass()
	f.pushPR(exec, front, "front", verifyHead4)
	f.nextPass()
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead4), domain.LadoVerifyCommitMessages); item.Code != domain.LadoCodeRuleBlockLimit {
		t.Fatalf("front's third head commit_messages = %s, want %s", item.Code, domain.LadoCodeRuleBlockLimit)
	}
	backRecord = f.record(exec.SessionID, verifyHead1)
	if item := verifyItemOf(t, backRecord, domain.LadoVerifyCommitMessages); item.Code != domain.LadoCodeCommitMessagesFailed {
		t.Errorf("back commit_messages = %s after front's blocks, want %s", item.Code, domain.LadoCodeCommitMessagesFailed)
	}
	if got := verifySHA(t, backRecord); got != sum {
		t.Errorf("back record hash moved from %s to %s while front moved on", sum, got)
	}
	if n, err := f.store.CountLadoRuleEnforceFailHeads(f.ctx, ruleKorean, string(exec.SessionID), back.URL, verifyHead1); err != nil || n != 0 {
		t.Errorf("blocked heads of back = %d, %v, want none", n, err)
	}
}

// When the head's commits pass, its row goes, once.
func TestRuleOutcomeRemovedWhenTheHeadPasses(t *testing.T) {
	f := newVerifyFixture(t)
	exec := f.addExecution("1", verifyHead1)
	f.useRuleSnapshot(exec, domain.LadoRuleObserve)
	f.git.setBranch(verifyHead1, []Commit{verifyEnglishCommit}, []string{"src/login.go"})

	f.tick()
	if _, ok := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead1); !ok {
		t.Fatal("no row for the observed head")
	}
	f.git.setBranch(verifyHead1, []Commit{verifyKoreanCommit}, []string{"src/login.go"})
	f.nextPass()
	f.nextPass()
	if row, ok := f.store.ruleOutcome(exec.SessionID, exec.PR.URL, verifyHead1); ok {
		t.Errorf("row = %+v, want it removed once the head passes", row)
	}
	if item := verifyItemOf(t, f.record(exec.SessionID, verifyHead1), domain.LadoVerifyCommitMessages); item.Outcome != domain.LadoVerifyPass {
		t.Errorf("commit_messages = %s, want pass", item.Outcome)
	}
	if _, changes, deletes := f.store.ruleOutcomeCounts(); deletes != 1 || changes != 2 {
		t.Errorf("deletes %d, changes %d, want one removal after one write", deletes, changes)
	}
}
