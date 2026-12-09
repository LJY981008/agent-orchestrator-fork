package ladoretention

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors/errorstest"
)

func TestErrorCarriesOriginStack(t *testing.T) {
	_, err := (&Service{}).audit("lado", "chat_retention.test", make(chan int))
	errorstest.RequireOriginStack(t, err, "service/ladoretention")
	errorstest.RequireStackless(t, errLimited)
	errorstest.RequireStackless(t, errNoFreeDisk)
	var unsupported *json.UnsupportedTypeError
	if !errors.As(err, &unsupported) {
		t.Fatalf("lost the encoding cause: %v", err)
	}
}
