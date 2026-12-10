package ladoverify

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// mergeMethodRecord stores exec's record at head with a commit_messages item
// whose details have upstream, or none.
func mergeMethodRecord(t *testing.T, f *verifyFixture, exec domain.LadoExecution, head string, upstream *domain.LadoCommitUpstream) {
	t.Helper()
	details, err := json.Marshal(domain.LadoCommitMessagesDetails{
		Commits: []domain.LadoVerifyCommit{}, PRTitle: domain.LadoVerifyText{Text: exec.PR.Title, Result: MessageOK}, Upstream: upstream,
	})
	if err != nil {
		t.Fatal(err)
	}
	record := domain.LadoVerification{
		ExecutionSessionID: exec.SessionID, HeadSHA: head, PRURL: exec.PR.URL, Notified: []string{}, ComputedAt: t0,
		Items: []domain.LadoVerifyItem{{Kind: domain.LadoVerifyCommitMessages, Outcome: domain.LadoVerifyPass, Details: details}},
	}
	if _, err := f.store.UpsertLadoVerification(f.ctx, record); err != nil {
		t.Fatal(err)
	}
}

// #136: AO's merge without a method merges the approved head of an upstream
// sync record with a merge commit; any other PR keeps AO's default.
func TestUpstreamDefaultMergeMethod(t *testing.T) {
	f := newVerifyFixture(t)
	sync := f.addExecution("1", verifyHead1)
	plain := f.addExecution("2", verifyHead2)
	prOf := func(exec domain.LadoExecution, head string) domain.PullRequest {
		return domain.PullRequest{URL: exec.PR.URL, SessionID: exec.SessionID, Number: exec.PR.Number, HeadSHA: head, TargetBranch: "main", Provider: "github"}
	}
	method := func(t *testing.T, pr domain.PullRequest, head, want string) {
		t.Helper()
		got, err := f.svc.DefaultMergeMethod(f.ctx, pr, head)
		if err != nil || got != want {
			t.Fatalf("DefaultMergeMethod(%s at %s into %s) = (%q, %v), want %q", pr.URL, shortCommit(head), pr.TargetBranch, got, err, want)
		}
	}
	mergeMethodRecord(t, f, sync, verifyHead1, &domain.LadoCommitUpstream{Sync: true, Ref: "refs/remotes/upstream/main", SHA: verifyHead3, Excluded: 3})
	mergeMethodRecord(t, f, plain, verifyHead2, nil)

	// Without an approval of the head nothing is advised.
	method(t, prOf(sync, verifyHead1), verifyHead1, "")
	f.store.addApproval(domain.LadoIntegrationApproval{ID: "approval-1", ExecutionSessionID: sync.SessionID, PRURL: sync.PR.URL, HeadSHA: verifyHead1, TargetBranch: "main"})
	f.store.addApproval(domain.LadoIntegrationApproval{ID: "approval-2", ExecutionSessionID: plain.SessionID, PRURL: plain.PR.URL, HeadSHA: verifyHead2, TargetBranch: "main"})
	method(t, prOf(sync, verifyHead1), verifyHead1, "merge")
	method(t, prOf(plain, verifyHead2), verifyHead2, "")
	release := prOf(sync, verifyHead1)
	release.TargetBranch = "release"
	method(t, release, verifyHead1, "")
	other := domain.PullRequest{URL: "https://github.com/acme/demo/pull/99", SessionID: "outside-1", Number: 99, TargetBranch: "main"}
	method(t, other, verifyHead1, "")

	// A record whose upstream is not a sync, as one that says why nothing
	// was left out, keeps the default.
	mergeMethodRecord(t, f, sync, verifyHead1, &domain.LadoCommitUpstream{Ref: "refs/remotes/upstream/main", Error: domain.LadoUpstreamErrorRemoteChanged})
	method(t, prOf(sync, verifyHead1), verifyHead1, "")

	// A read that fails refuses the merge with the gate's failure.
	for _, fail := range []string{"execution", "naming", "approval"} {
		svc := New(Deps{Store: failingGateStore{verifyStore: f.store, fail: fail}, Sessions: f.reads, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		got, err := svc.DefaultMergeMethod(context.Background(), prOf(sync, verifyHead1), verifyHead1)
		if got != "" {
			t.Errorf("%s: a failed read advised %q", fail, got)
		}
		requireAPIError(t, err, apierr.KindInternal, "LADO_MERGE_GATE_FAILED")
	}
}
