package ladoproject_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproject"
)

func TestLadoInstructionsRefusedInLadoMode(t *testing.T) {
	store := &fakeStore{}
	store.save(domain.LadoProjectSettings{ProjectID: "mer", LadoMode: true, MaxConcurrent: 1})
	err := newService(store).AuthorizeInstructionsChange(context.Background(), "mer")
	requireAPIError(t, err, apierr.KindForbidden, ladoproject.InstructionsRequireUserCode)
	if store.writes != 0 {
		t.Fatalf("writes = %d, want none", store.writes)
	}
}

func TestLadoInstructionsAllowedOutsideLadoMode(t *testing.T) {
	if err := newService(&fakeStore{}).AuthorizeInstructionsChange(context.Background(), "mer"); err != nil {
		t.Fatalf("AuthorizeInstructionsChange = %v, want nil with LADO mode off", err)
	}
	var nilService *ladoproject.Service
	if err := nilService.AuthorizeInstructionsChange(context.Background(), "mer"); err != nil {
		t.Fatalf("nil service = %v, want nil", err)
	}
}

func TestLadoInstructionsFailClosedOnReadError(t *testing.T) {
	err := newService(&fakeStore{readErr: errors.New("disk")}).AuthorizeInstructionsChange(context.Background(), "mer")
	requireAPIError(t, err, apierr.KindInternal, "LADO_SETTINGS_LOAD_FAILED")

	err = ladoproject.New(ladoproject.Deps{Store: &fakeStore{}, Projects: fakeProjects{err: errors.New("db")}}).
		AuthorizeInstructionsChange(context.Background(), "mer")
	requireAPIError(t, err, apierr.KindInternal, "PROJECT_LOAD_FAILED")
}
