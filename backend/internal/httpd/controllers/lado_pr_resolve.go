package controllers

// LADO fork, #175: when resolve-comments cannot tell which repository's PR a
// number means, the 422 names the overlapping repositories so a worker knows
// why its command failed and what to pass instead.

import (
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	prsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/pr"
)

// ladoPRPreconditions returns the message and details of an
// ErrPRPreconditions answer: the ambiguous number's own message and its
// repositories for a LadoAmbiguousPRNumberError, the given ones otherwise.
func ladoPRPreconditions(err error, message string, details map[string]any) (string, map[string]any) {
	ambiguous := (*prsvc.LadoAmbiguousPRNumberError)(nil)
	if !errors.As(err, &ambiguous) {
		return message, details
	}
	if details == nil {
		details = map[string]any{}
	}
	details["repositories"] = append([]string(nil), ambiguous.Repositories...)
	return ambiguous.Error(), details
}
