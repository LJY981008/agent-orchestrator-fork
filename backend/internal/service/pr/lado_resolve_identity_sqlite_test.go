package pr_test

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	prsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/pr"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoSQLiteSCM answers the provider thread listing by URL and records the
// resolves it is asked for.
type ladoSQLiteSCM struct {
	reviews  map[string]ports.SCMReviewObservation
	resolved []ports.SCMReviewResolveRequest
}

func (f *ladoSQLiteSCM) FetchPullRequests(context.Context, []ports.SCMPRRef) ([]ports.SCMObservation, error) {
	return nil, nil
}

func (f *ladoSQLiteSCM) FetchReviewThreads(_ context.Context, ref ports.SCMPRRef) (ports.SCMReviewObservation, error) {
	return f.reviews[ref.URL], nil
}

func (f *ladoSQLiteSCM) ResolveReviewThread(_ context.Context, request ports.SCMReviewResolveRequest) error {
	f.resolved = append(f.resolved, request)
	return nil
}

type ladoSQLiteThreadWriter struct {
	marked []string
}

func (f *ladoSQLiteThreadWriter) MarkPRReviewThreadResolved(_ context.Context, prURL, threadID string) error {
	f.marked = append(f.marked, prURL+"#"+threadID)
	return nil
}

// TestLadoResolveCommentsWithTheSQLiteStore is #175's acceptance test on the
// daemon's real store: two sessions each own an open #42 in another
// repository, and the session that calls closes its own PR's thread.
func TestLadoResolveCommentsWithTheSQLiteStore(t *testing.T) {
	ctx := context.Background()
	s := sqlitetest.MustOpen(t)
	now := time.Now().UTC().Truncate(time.Second)
	if err := s.UpsertProject(ctx, domain.ProjectRecord{ID: "mer", Path: "/tmp/mer", RegisteredAt: now}); err != nil {
		t.Fatal(err)
	}
	newSession := func() domain.SessionID {
		t.Helper()
		r, err := s.CreateSession(ctx, domain.SessionRecord{
			ProjectID: "mer", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
			Activity:  domain.Activity{State: domain.ActivityActive, LastActivityAt: now},
			Metadata:  domain.SessionMetadata{Branch: "feat/x", WorkspacePath: "/ws"},
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	first, second := newSession(), newSession()

	github := domain.PullRequest{URL: "https://github.com/acme/widgets/pull/42", SessionID: first, Number: 42, Provider: "github", Host: "github.com", Repo: "acme/widgets", UpdatedAt: now, StateChangedAt: now}
	// The other session's MR is newer, so GetPRByNumber alone would pick it.
	gitlab := domain.PullRequest{URL: "https://gitlab.example.com/group/app/-/merge_requests/42", SessionID: second, Number: 42, Provider: "gitlab", Host: "gitlab.example.com", Repo: "group/app", UpdatedAt: now.Add(time.Minute), StateChangedAt: now}
	for _, seed := range []struct {
		pr     domain.PullRequest
		thread string
	}{{github, "PRRT_gh"}, {gitlab, "disc-gl"}} {
		threads := []domain.PullRequestReviewThread{{ThreadID: seed.thread, Path: "a.go", Line: 1, UpdatedAt: now}}
		comments := []domain.PullRequestComment{{ThreadID: seed.thread, ID: seed.thread + "-c", Author: "amy", File: "a.go", Line: 1, Body: "nit", CreatedAt: now}}
		if err := s.WriteSCMObservation(ctx, seed.pr, nil, nil, threads, comments, ports.ReviewWriteReplace); err != nil {
			t.Fatalf("write %s: %v", seed.pr.URL, err)
		}
	}

	scm := &ladoSQLiteSCM{reviews: map[string]ports.SCMReviewObservation{
		github.URL: {Threads: []ports.SCMReviewThreadObservation{{ID: "PRRT_gh"}}},
		gitlab.URL: {Threads: []ports.SCMReviewThreadObservation{{ID: "disc-gl"}}},
	}}
	writer := &ladoSQLiteThreadWriter{}
	svc := prsvc.NewActionService(prsvc.ActionDeps{Store: s, Reader: scm, Resolver: scm, ThreadWriter: writer})

	result, err := svc.ResolveComments(caller.With(ctx, string(first)), "42", []string{"PRRT_gh"})
	if err != nil || result.Resolved != 1 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if len(scm.resolved) != 1 || scm.resolved[0].PR.URL != github.URL || scm.resolved[0].ThreadID != "PRRT_gh" {
		t.Fatalf("resolved = %+v, want PRRT_gh on %s", scm.resolved, github.URL)
	}
	if len(writer.marked) != 1 || writer.marked[0] != github.URL+"#PRRT_gh" {
		t.Fatalf("marked = %v", writer.marked)
	}
}
