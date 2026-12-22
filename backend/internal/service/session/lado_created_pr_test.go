package session

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// What a read-only LADO session prints is another session's PR, so it is not
// attached; an execution worker's is, on whatever branch and in whichever of
// the workspace's repositories, and only once (#214, #71).
func TestClaimCreatedPRsFollowsLadoSessions(t *testing.T) {
	const url = "https://github.com/acme/api/pull/7"
	tests := []struct {
		name      string
		requestID string
		gate      func(context.Context, domain.SessionID) bool
		owned     bool
		want      bool
	}{
		{name: "an execution worker", requestID: "lado:entry-1/1", want: true},
		{name: "a session LADO did not start", want: true},
		{name: "an execution worker that already has it", requestID: "lado:entry-1/1", owned: true},
		{name: "a plan worker", requestID: domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1)},
		{name: "a session LADO's gate says is read-only", gate: func(_ context.Context, id domain.SessionID) bool { return id == "ws-1" }},
		{name: "a session LADO's gate says may write", requestID: "lado:entry-1/1", gate: func(context.Context, domain.SessionID) bool { return false }, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			st := &workspaceClaimStore{fakeStore: newFakeStore(), repos: []domain.WorkspaceRepoRecord{{RepoOriginURL: "https://github.com/acme/api"}}}
			st.projects["ws"] = domain.ProjectRecord{ID: "ws", Kind: domain.ProjectKindWorkspace}
			st.sessions["ws-1"] = domain.SessionRecord{
				ID: "ws-1", ProjectID: "ws", Kind: domain.KindWorker, ClientRequestID: tc.requestID,
				Metadata: domain.SessionMetadata{WorkspacePath: "/ws", Branch: "orchestrator/ws-1/root"},
			}
			if tc.owned {
				st.prs["ws-1"] = []domain.PullRequest{{URL: url, Number: 7, SessionID: "ws-1"}}
			}
			claimer := &fakePRClaimer{}
			svc := NewWithDeps(Deps{Store: st, SCM: &claimTargetSCM{}, PRClaimer: claimer})
			svc.runBackground = runInline
			svc.SetLadoReadOnlySessions(tc.gate)
			svc.ClaimCreatedPRs("ws-1", []string{url})
			if claimer.called != tc.want {
				t.Fatalf("claimed = %v, want %v", claimer.called, tc.want)
			}
		})
	}
}

// The LADO gate's refusal to move a session reaches the API with its own code.
func TestTransferErrorKeepsTheLadoRefusal(t *testing.T) {
	refused := apierr.Conflict("LADO_SESSION_NOT_MOVABLE", "stays here", nil)
	var got *apierr.Error
	if err := transferError(fmt.Errorf("transfer mer-1: %w", refused)); !errors.As(err, &got) || got.Code != refused.Code || got.Kind != apierr.KindConflict {
		t.Fatalf("transferError = %v, want %v", err, refused)
	}
}
