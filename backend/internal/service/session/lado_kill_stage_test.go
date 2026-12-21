package session

import (
	"context"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
)

// stageKiller fails a kill the way the session manager does.
type stageKiller struct {
	*fakeCommander
	err error
}

func (k stageKiller) RequestKill(context.Context, domain.SessionID) (sessionmanager.KillResult, error) {
	return sessionmanager.KillResult{FailedStage: sessionmanager.KillStageOperationGuard}, k.err
}

// Mapping the error to an API error drops the chain behind it, so the failed
// step has to reach LADO in the result.
func TestRequestKillKeepsTheFailedStageThroughTheAPIError(t *testing.T) {
	st := newFakeStore()
	st.sessions["mer-1"] = domain.SessionRecord{ID: "mer-1", ProjectID: "mer", Kind: domain.KindWorker}
	svc := NewWithDeps(Deps{
		Manager: stageKiller{&fakeCommander{}, errors.Errorf("kill mer-1: %w", sessionmanager.ErrOperationInProgress)},
		Store:   st,
	})

	result, err := svc.RequestKill(context.Background(), "mer-1")
	var api *apierr.Error
	if !errors.As(err, &api) || api.Code != "SESSION_OPERATION_IN_PROGRESS" {
		t.Fatalf("err = %v, want the API error", err)
	}
	if result.FailedStage != sessionmanager.KillStageOperationGuard {
		t.Fatalf("result = %+v, want the failed stage kept", result)
	}
}
