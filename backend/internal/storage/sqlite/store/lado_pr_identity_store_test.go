package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// TestLadoListActivePRsByNumber lists only the open PRs with the number, one
// per repository, newest observation first (issue #175).
func TestLadoListActivePRsByNumber(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	seedProject(t, s, "mer")
	r, err := s.CreateSession(ctx, sampleRecord("mer"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	prs := []domain.PullRequest{
		{URL: "https://github.com/acme/widgets/pull/42", SessionID: r.ID, Number: 42, Provider: "github", Host: "github.com", Repo: "acme/widgets", UpdatedAt: now, StateChangedAt: now},
		{URL: "https://gitlab.example.com/group/app/-/merge_requests/42", SessionID: r.ID, Number: 42, Provider: "gitlab", Host: "gitlab.example.com", Repo: "group/app", UpdatedAt: now.Add(time.Minute), StateChangedAt: now},
		{URL: "https://github.com/acme/merged/pull/42", SessionID: r.ID, Number: 42, Merged: true, UpdatedAt: now.Add(2 * time.Minute), StateChangedAt: now},
		{URL: "https://github.com/acme/widgets/pull/43", SessionID: r.ID, Number: 43, UpdatedAt: now, StateChangedAt: now},
	}
	for _, pr := range prs {
		if err := s.WriteSCMObservation(ctx, pr, nil, nil, nil, nil, ports.ReviewWritePreserve); err != nil {
			t.Fatalf("write %s: %v", pr.URL, err)
		}
	}

	got, err := s.ListActivePRsByNumber(ctx, 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d PRs, want 2: %+v", len(got), got)
	}
	if got[0].URL != prs[1].URL || got[1].URL != prs[0].URL {
		t.Fatalf("order = %q, %q; want newest first", got[0].URL, got[1].URL)
	}
	if got[0].SessionID != r.ID || got[0].Repo != "group/app" || got[0].Host != "gitlab.example.com" {
		t.Fatalf("row fields = %+v", got[0])
	}

	if none, err := s.ListActivePRsByNumber(ctx, 0); err != nil || none != nil {
		t.Fatalf("number 0 = %v, %v; want nil, nil", none, err)
	}
}
