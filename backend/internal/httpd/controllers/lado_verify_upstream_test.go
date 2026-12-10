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
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Issue #136: a record whose commit_messages left upstream commits out
// says so in the execution read, in its details (upstream, the merge commit)
// and in upstreamSync, and the task read's short verification carries
// upstreamSync for the app's default merge method. A record of another PR
// leaves all of it out of the JSON.
func TestLadoAPI_ExecutionCarriesUpstreamSync(t *testing.T) {
	ctx := context.Background()
	store := sqlitetest.MustOpen(t)
	now := time.Now().UTC().Truncate(time.Second)
	seed := seedLadoQueued(t, store, "mer", 1, now.Add(-time.Hour))
	worker := runLado(t, store, "mer", seed, now.Add(-30*time.Minute), domain.LadoExecution{})
	prURL := writeLadoHeadPR(t, store, worker, 7, ladoVerifyHead, now.Add(-time.Minute))
	srv := newLadoTestServer(t, httpd.APIDeps{
		LadoQueue:  ladoqueue.New(ladoqueue.Deps{Store: store}),
		LadoVerify: ladoverify.New(ladoverify.Deps{Store: store, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}),
		LadoTasks:  ladotask.New(ladotask.Deps{Store: store, Projects: store}),
	})
	read := func(path string) []byte {
		t.Helper()
		body, status, _ := doRequest(t, srv, "GET", path, "")
		if status != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, status, body)
		}
		return body
	}
	taskExecution := func() *controllers.LadoTaskExecutionResponse {
		t.Helper()
		tasks := decodeLadoJSON[controllers.LadoTaskListResponse](t, read("/api/v1/lado/tasks?projectId=mer")).Tasks
		if len(tasks) != 1 || tasks[0].Execution == nil || len(tasks[0].Execution.TrackedPRs) != 1 ||
			tasks[0].Execution.TrackedPRs[0].Verification == nil {
			t.Fatalf("tasks = %+v, want one with its PR's short verification", tasks)
		}
		return tasks[0].Execution
	}

	// A PR the upstream did not touch: nothing about it in the JSON.
	plain := ladoVerifyRecord(t, worker, prURL, ladoVerifyHead, now.Add(-5*time.Minute))
	if _, err := store.UpsertLadoVerification(ctx, plain); err != nil {
		t.Fatalf("store the plain record: %v", err)
	}
	body := read("/api/v1/lado/executions/" + string(worker))
	for _, key := range []string{`"upstream"`, `"upstreamSync"`, `"merge"`} {
		if strings.Contains(string(body), key) {
			t.Fatalf("execution of a plain PR has %s: %s", key, body)
		}
	}
	got := decodeLadoJSON[controllers.LadoExecutionResponse](t, body)
	if got.Verification == nil || got.Verification.UpstreamSync || got.Verification.Items[2].Details.Upstream != nil {
		t.Fatalf("verification = %+v, want no upstream sync", got.Verification)
	}
	if exec := taskExecution(); exec.TrackedPRs[0].Verification.UpstreamSync {
		t.Fatalf("task read's verification = %+v, want no upstream sync", exec.TrackedPRs[0].Verification)
	}

	// An upstream sync PR: the fork's commit and the merge commit that
	// merges the upstream are judged, three upstream commits left out.
	upstreamSHA := strings.Repeat("a", 40)
	mergeSHA := strings.Repeat("b", 40)
	synced := ladoVerifyRecord(t, worker, prURL, ladoVerifyHead, now.Add(-time.Minute))
	synced.Items[2] = mustLadoItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyPass, "", domain.LadoCommitMessagesDetails{
		Commits: []domain.LadoVerifyCommit{
			{SHA: ladoVerifyHead, Subject: "fix: 충돌 해결 뒤 훅 자리를 고친다", Result: "ok"},
			{SHA: mergeSHA, Subject: "chore: upstream 을 병합한다", Result: "ok", Merge: true},
		},
		PRTitle:  domain.LadoVerifyText{Text: "upstream 동기화", Result: "ok"},
		Upstream: &domain.LadoCommitUpstream{Sync: true, Ref: "refs/remotes/upstream/main", SHA: upstreamSHA, Excluded: 3},
	})
	if _, err := store.UpsertLadoVerification(ctx, synced); err != nil {
		t.Fatalf("store the sync record: %v", err)
	}
	got = decodeLadoJSON[controllers.LadoExecutionResponse](t, read("/api/v1/lado/executions/"+string(worker)))
	v := got.Verification
	if v == nil || !v.UpstreamSync || v.SHA256 != ladoRecordSHA(t, synced) {
		t.Fatalf("verification = %+v, want the sync record with upstreamSync", v)
	}
	d := v.Items[2].Details
	want := controllers.LadoVerifyCommitUpstreamResponse{Sync: true, Ref: "refs/remotes/upstream/main", SHA: upstreamSHA, Excluded: 3}
	if d.Upstream == nil || *d.Upstream != want {
		t.Fatalf("commit_messages upstream = %+v, want %+v", d.Upstream, want)
	}
	if len(d.Commits) != 2 || d.Commits[0].Merge || !d.Commits[1].Merge || d.Commits[1].SHA != mergeSHA {
		t.Fatalf("commits = %+v, want the merge commit marked alone", d.Commits)
	}
	if len(got.TrackedPRs) != 1 || got.TrackedPRs[0].Record == nil || !got.TrackedPRs[0].Record.UpstreamSync ||
		got.TrackedPRs[0].Verification == nil || !got.TrackedPRs[0].Verification.UpstreamSync {
		t.Fatalf("tracked PRs = %+v, want the record and the short verification to say upstream sync", got.TrackedPRs)
	}
	if exec := taskExecution(); !exec.TrackedPRs[0].Verification.UpstreamSync || exec.TrackedPRs[0].Verification.HeadSHA != ladoVerifyHead {
		t.Fatalf("task read's verification = %+v, want upstreamSync for the head", exec.TrackedPRs[0].Verification)
	}

	// The project has an upstream whose remote changed: no commit was left
	// out, which the details say, and the PR is no sync.
	changed := ladoVerifyRecord(t, worker, prURL, ladoVerifyHead, now)
	changed.Items[2] = mustLadoItem(t, domain.LadoVerifyCommitMessages, domain.LadoVerifyPass, "", domain.LadoCommitMessagesDetails{
		Commits:  []domain.LadoVerifyCommit{{SHA: ladoVerifyHead, Subject: "feat: 검증 화면 추가", Result: "ok"}},
		PRTitle:  domain.LadoVerifyText{Text: "검증 화면 추가", Result: "ok"},
		Upstream: &domain.LadoCommitUpstream{Ref: "refs/remotes/upstream/main", Error: domain.LadoUpstreamErrorRemoteChanged},
	})
	if _, err := store.UpsertLadoVerification(ctx, changed); err != nil {
		t.Fatalf("store the remote_changed record: %v", err)
	}
	got = decodeLadoJSON[controllers.LadoExecutionResponse](t, read("/api/v1/lado/executions/"+string(worker)))
	if v := got.Verification; v == nil || v.UpstreamSync || v.Items[2].Details.Upstream == nil ||
		v.Items[2].Details.Upstream.Sync || v.Items[2].Details.Upstream.Error != "remote_changed" {
		t.Fatalf("verification = %+v, want remote_changed without upstream sync", got.Verification)
	}
	if exec := taskExecution(); exec.TrackedPRs[0].Verification.UpstreamSync {
		t.Fatalf("task read's verification = %+v, want no upstream sync", exec.TrackedPRs[0].Verification)
	}
}
