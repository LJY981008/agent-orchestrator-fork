package controllers_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoqueue"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Issue #124: a commit_messages item whose rule observes says what it would
// have given in details.observed, and one whose rule blocked the PR's heads
// the limit's times says the limit in details.blockLimit. A plain item leaves
// both out of the JSON.
func TestLadoAPI_VerificationCarriesRuleOperation(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	now := time.Now().UTC().Truncate(time.Second)
	seed := seedLadoQueued(t, store, "mer", 1, now.Add(-time.Hour))
	worker := runLado(t, store, "mer", seed, now.Add(-30*time.Minute), domain.LadoExecution{})
	prURL := writeLadoHeadPR(t, store, worker, 7, ladoVerifyHead, now.Add(-time.Minute))
	srv := newLadoTestServer(t, httpd.APIDeps{
		LadoQueue:  ladoqueue.New(ladoqueue.Deps{Store: store}),
		LadoVerify: ladoverify.New(ladoverify.Deps{Store: store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}),
	})
	commitItem := func(at time.Time) controllers.LadoVerifyItemResponse {
		t.Helper()
		body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/executions/"+string(worker), "")
		if status != http.StatusOK {
			t.Fatalf("GET execution = %d %s", status, body)
		}
		got := decodeLadoJSON[controllers.LadoExecutionResponse](t, body)
		if got.Verification == nil || len(got.Verification.Items) < 3 || got.Verification.Items[2].Kind != "commit_messages" {
			t.Fatalf("verification = %+v, want a commit_messages item third", got.Verification)
		}
		if strings.Contains(string(body), `"observed"`) != (got.Verification.Items[2].Code == domain.LadoCodeRuleObserved) ||
			strings.Contains(string(body), `"blockLimit"`) != (got.Verification.Items[2].Code == domain.LadoCodeRuleBlockLimit) {
			t.Fatalf("execution JSON = %s, want observed and blockLimit only on their codes", body)
		}
		return got.Verification.Items[2]
	}
	store1 := func(item domain.LadoVerifyItem, at time.Time) {
		t.Helper()
		record := ladoVerifyRecord(t, worker, prURL, ladoVerifyHead, at)
		record.Items[2] = item
		if _, err := store.UpsertLadoVerification(ctx, record); err != nil {
			t.Fatalf("store the record: %v", err)
		}
	}
	commits := []domain.LadoVerifyCommit{{SHA: ladoVerifyHead, Subject: "feat: add the screen", Result: "fail"}}
	title := domain.LadoVerifyText{Text: "add the screen", Result: "fail"}

	store1(mustLadoItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyInfo, domain.LadoCodeRuleObserved, domain.LadoCommitMessagesDetails{
		Commits: commits, PRTitle: title, Observed: domain.LadoCodeCommitMessagesFailed,
	}), now.Add(-3*time.Minute))
	if item := commitItem(now); item.Outcome != "info" || item.Code != "rule_observed" || item.Details.Observed != "commit_messages_failed" || item.Details.BlockLimit != 0 {
		t.Fatalf("observed item = %+v, want info/rule_observed with the code it would have given", item)
	}

	store1(mustLadoItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyConfirm, domain.LadoCodeRuleBlockLimit, domain.LadoCommitMessagesDetails{
		Commits: commits, PRTitle: title, BlockLimit: domain.LadoRuleBlockLimit,
	}), now.Add(-2*time.Minute))
	if item := commitItem(now); item.Outcome != "confirm" || item.Code != "rule_block_limit" || item.Details.BlockLimit != domain.LadoRuleBlockLimit || item.Details.Observed != "" {
		t.Fatalf("block limit item = %+v, want confirm/rule_block_limit with the limit", item)
	}

	store1(mustLadoItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyFail, domain.LadoCodeCommitMessagesFailed, domain.LadoCommitMessagesDetails{
		Commits: commits, PRTitle: title,
	}), now.Add(-time.Minute))
	if item := commitItem(now); item.Code != "commit_messages_failed" || item.Details.Observed != "" || item.Details.BlockLimit != 0 {
		t.Fatalf("enforced item = %+v, want neither observed nor blockLimit", item)
	}
}
