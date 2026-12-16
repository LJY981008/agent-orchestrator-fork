package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladometrics"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// LADO fork (#126): the metrics service wireLadoReviewMetrics builds reads
// the daemon's store; without a verification service a merged PR reads
// unknown instead of calling a typed nil, and the HTTP route reaches the
// wired service.

// seedLadoMetricsMergedPR gives project proj one task whose execution
// started at started and whose PR merged with a merge commit.
func seedLadoMetricsMergedPR(t *testing.T, dir string, store *sqlite.Store, started time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: "proj", Path: filepath.Join(dir, "proj"), RegisteredAt: started}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	session, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "proj", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, IsTerminated: true,
		CreatedAt: started, UpdatedAt: started,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	// LADO's own rows go in through a connection without foreign keys, as
	// the ladometrics tests seed them.
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	for _, stmt := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO lado_tasks (id, project_id, issue_repo, issue_ref, created_at, updated_at) VALUES ('task-a', 'proj', 'acme/app', 'github:acme/app#7', ?, ?)`,
			[]any{started, started}},
		{`INSERT INTO lado_plan_approvals (id, revision_id, task_id, sha256, proof_nonce, approved_at) VALUES ('approval-a', 'rev-a', 'task-a', ?, 'nonce-a', ?)`,
			[]any{strings.Repeat("0", 64), started}},
		{`INSERT INTO lado_queue_entries (id, task_id, project_id, plan_approval_id, policy_snapshot_id, enqueued_at) VALUES ('entry-a', 'task-a', 'proj', 'approval-a', 'policy', ?)`,
			[]any{started}},
		{`INSERT INTO lado_executions (session_id, task_id, queue_entry_id, plan_revision_id, plan_approval_id, policy_snapshot_id, attempt,
				started_at, base_branch, base_remote, settled_at, settled_pr_url, settled_pr_state, role, part_id)
			VALUES (?, 'task-a', 'entry-a', 'rev-a', 'approval-a', 'policy', 1, ?, 'main', 'origin', ?, 'https://github.com/acme/app/pull/3', 'merged', '', '')`,
			[]any{string(session.ID), started, started.Add(time.Hour)}},
	} {
		if _, err := raw.Exec(stmt.query, stmt.args...); err != nil {
			t.Fatalf("%s: %v", strings.Fields(stmt.query)[2], err)
		}
	}
	pr := domain.PullRequest{
		URL: "https://github.com/acme/app/pull/3", SessionID: session.ID, Number: 3, Merged: true,
		HeadSHA: strings.Repeat("2", 40), SourceBranch: "lado/a", TargetBranch: "main", Title: "feat(x): change",
		MergeCommitSHA: strings.Repeat("m", 40), Provider: "github", Repo: "acme/app",
		MergedAtProvider: started.Add(time.Hour), UpdatedAt: started.Add(time.Hour),
	}
	if err := store.WriteSCMObservation(ctx, pr, nil, nil, nil, nil, ports.ReviewWriteMerge); err != nil {
		t.Fatalf("write the PR: %v", err)
	}
}

func TestLadoReviewMetricsWiringWithoutVerify(t *testing.T) {
	dir := t.TempDir()
	store := sqlitetest.MustOpenAt(t, dir)
	seedLadoMetricsMergedPR(t, dir, store, time.Now().UTC().Add(-48*time.Hour).Truncate(time.Second))
	log := slog.New(slog.DiscardHandler)

	metrics := wireLadoReviewMetrics(store, nil, log)
	got, err := metrics.ProjectMetrics(context.Background(), "proj", 30)
	if err != nil {
		t.Fatalf("ProjectMetrics: %v", err)
	}
	if got.Merged.Total != 1 || got.Merged.Unknown != 1 || len(got.Merged.Items) != 1 {
		t.Fatalf("merged = %+v, want the one merged PR unknown", got.Merged)
	}
	if item := got.Merged.Items[0]; item.Kind != ladometrics.MergedUnknown || item.Reason != ladometrics.ReasonNoCommitReader {
		t.Fatalf("item = %+v, want unknown for no commit reader", item)
	}

	api := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{LadoReviewMetrics: metrics}, httpd.ControlDeps{}))
	defer api.Close()
	resp, err := http.Get(api.URL + "/api/v1/lado/projects/proj/review-metrics?days=30")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET = %d %s", resp.StatusCode, body)
	}
	var out controllers.LadoReviewMetricsResponse
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	if out.ProjectID != "proj" || out.Days != 30 || out.Merged.Total != 1 || out.Merged.Unknown != 1 ||
		len(out.Merged.Items) != 1 || out.Merged.Items[0].Reason != "no_commit_reader" || out.BeforeIntegration.Executions != 1 {
		t.Fatalf("response = %s", body)
	}

	missing, err := http.Get(api.URL + "/api/v1/lado/projects/nope/review-metrics")
	if err != nil {
		t.Fatalf("GET unknown project: %v", err)
	}
	_ = missing.Body.Close()
	if missing.StatusCode != http.StatusNotFound {
		t.Fatalf("GET unknown project = %d, want 404", missing.StatusCode)
	}
}
