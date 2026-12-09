package claudecode

import "github.com/aoagents/agent-orchestrator/backend/internal/ports"

// reviewerSubmitArgsPattern is the argument tail reviewerSubmitCommand accepts
// after `ao review submit --session <worker>`.
//
// LADO fork (#142): besides upstream's single-run form
// (ports.ReviewRunArgsPattern), it accepts `--reviews -`, the stdin JSON batch
// the GitLab merge request review prompt teaches (review/prompt.go
// gitLabReviewTexts). A GitLab review carries its inline comments in that
// batch, and the single-run form has no place for them. The batch keeps the
// same limits as the single-run form: the session is pinned to the reviewed
// worker, the JSON arrives only on stdin (a literal `-`, never a file path),
// and the transport is the same printf literal or quoted heredoc. The server
// also checks every batch entry's run belongs to that worker.
const reviewerSubmitArgsPattern = `(?:` + ports.ReviewRunArgsPattern + `|--reviews -)`
