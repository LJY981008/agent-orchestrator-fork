package acp

import (
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// acpInternalError is JSON-RPC's "Internal error" code. The ACP TypeScript SDK
// sends it, with the thrown message in data.details, for any plain Error an
// agent method throws.
const acpInternalError = -32603

// isLadoForkSessionMissing reports whether a session/delete failure means the
// provider has no transcript for id, so there is nothing left to delete.
//
// claude-agent-acp's deleteSession calls the Claude Agent SDK, which throws a
// plain Error ("Session <id> not found in any project directory", "... not
// found in project directory for <dir>" or "... not found (no projects
// directory)") when the transcript file is missing or empty. The ACP SDK turns
// that into -32603 with data.details instead of -32002, so isACPResourceNotFound
// does not see it. Only the exact id with that prefix counts; any other
// internal error stays a failure the caller retries.
func isLadoForkSessionMissing(err error, id string) bool {
	if err == nil || id == "" {
		return false
	}
	var requestErr *acpsdk.RequestError
	if !errors.As(err, &requestErr) || requestErr.Code != acpInternalError {
		return false
	}
	data, ok := requestErr.Data.(map[string]any)
	if !ok {
		return false
	}
	details, ok := data["details"].(string)
	return ok && strings.HasPrefix(details, "Session "+id+" not found")
}
