package ladolaunch

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	cause := errors.New("store down")
	store := newFakeStore()
	store.err = cause
	_, _, err := New(Options{Store: store}).CompactWindow(context.Background(), "p")
	errorstest.RequireOriginStack(t, err, "service/ladolaunch")
	if !errors.Is(err, cause) {
		t.Fatalf("lost the store error: %v", err)
	}
}
