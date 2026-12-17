package domain

// LADO fork: part reviews (issue #106, docs/LJY-PRD/TDD.md §5.4). In a parts
// run whose plan requires review, a read-only part reviewer session reviews
// each part's change as soon as the part reports done, before LADO merges
// the part into the integration branch. The integration stage's AO review
// then becomes a boundary review: it looks at what joins the parts.

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

// The two stages of part reviews (#103's stage agents). LadoStages lists
// them once the stage model takes them.
const (
	// LadoStagePartReview is the read-only reviewer of one part's change.
	LadoStagePartReview LadoStage = "part_review"
	// LadoStageBoundaryReview is AO's review of the integration PR in a
	// parts run.
	LadoStageBoundaryReview LadoStage = "boundary_review"
)

// LadoPartReviewID names one part review row: one reviewer attempt of one
// round of one part, "lado-part-review-<uuid>".
type LadoPartReviewID string

// LadoPartReviewState is where one part review row is.
type LadoPartReviewState string

// Part review states.
const (
	// LadoPartReviewStarting: LADO asked AO to spawn the reviewer
	// (SpawnRequest, SpawnExpiresAt) and no session is linked yet.
	LadoPartReviewStarting LadoPartReviewState = "starting"
	// LadoPartReviewRunning: the reviewer session is linked.
	LadoPartReviewRunning LadoPartReviewState = "running"
	// LadoPartReviewApproved: the reviewer approved the range.
	LadoPartReviewApproved LadoPartReviewState = "approved"
	// LadoPartReviewChanges: the reviewer asked for changes; the findings go
	// to the part worker (FixRequestedAt).
	LadoPartReviewChanges LadoPartReviewState = "changes_requested"
	// LadoPartReviewHandedOff: the integration worker fixes the findings,
	// because the part worker ended or the rounds ran out.
	LadoPartReviewHandedOff LadoPartReviewState = "handed_off"
	// LadoPartReviewFailed: the reviewer used up its attempts.
	LadoPartReviewFailed LadoPartReviewState = "failed"
	// LadoPartReviewCancelled: the run ended or was cancelled, or a failed
	// attempt gave way to the next attempt.
	LadoPartReviewCancelled LadoPartReviewState = "cancelled"
)

// LadoPartReviewStates lists every part review state.
var LadoPartReviewStates = []LadoPartReviewState{
	LadoPartReviewStarting, LadoPartReviewRunning, LadoPartReviewApproved, LadoPartReviewChanges,
	LadoPartReviewHandedOff, LadoPartReviewFailed, LadoPartReviewCancelled,
}

// Valid reports whether s is a part review state.
func (s LadoPartReviewState) Valid() bool {
	for _, state := range LadoPartReviewStates {
		if s == state {
			return true
		}
	}
	return false
}

// Settled reports whether the part's review is over and the part may merge:
// approved, handed off to the integration worker, or failed.
func (s LadoPartReviewState) Settled() bool {
	return s == LadoPartReviewApproved || s == LadoPartReviewHandedOff || s == LadoPartReviewFailed
}

// Approved reports whether the reviewer approved the part.
func (s LadoPartReviewState) Approved() bool { return s == LadoPartReviewApproved }

// LadoPartReviewRange is one repository's range a part review reads:
// BaseSHA..HeadSHA. Repo is the repository folder of a multi-repository
// workspace, "" for a single repository.
type LadoPartReviewRange struct {
	Repo    string `json:"repo"`
	BaseSHA string `json:"baseSha"`
	HeadSHA string `json:"headSha"`
}

// LadoPartReview is one reviewer attempt of one round of one part's review.
// Round 1 reads the part's StartSHA..tip; round n reads the previous round's
// HeadSHA..tip. PartSessionID is the part worker that gets the findings.
type LadoPartReview struct {
	ID                LadoPartReviewID
	QueueEntryID      LadoQueueEntryID
	TaskID            LadoTaskID
	PartID            string
	Round             int
	Attempt           int
	State             LadoPartReviewState
	PartSessionID     SessionID
	Ranges            []LadoPartReviewRange
	ReviewerSessionID SessionID
	SpawnRequest      string
	SpawnExpiresAt    time.Time
	Harness           AgentHarness
	Model             string
	Effort            string
	Findings          string
	Error             string
	PartDoneAt        time.Time
	StartedAt         time.Time
	SubmittedAt       time.Time
	FixRequestedAt    time.Time
	UpdatedAt         time.Time
}

// LadoPartReviewVerdict is what a part reviewer submits.
type LadoPartReviewVerdict string

// Part review verdicts.
const (
	LadoPartReviewVerdictApproved         LadoPartReviewVerdict = "approved"
	LadoPartReviewVerdictChangesRequested LadoPartReviewVerdict = "changes_requested"
)

// Valid reports whether v is one of the two verdicts.
func (v LadoPartReviewVerdict) Valid() bool {
	return v == LadoPartReviewVerdictApproved || v == LadoPartReviewVerdictChangesRequested
}

// LadoPartReviewGrant is what the worker gate needs to grant a part
// reviewer's spawn: whether a starting row asks for it, the project of its
// task and the hash it must carry.
type LadoPartReviewGrant struct {
	Active    bool
	ProjectID ProjectID
	Hash      string
}

// LadoPartReviewSummary is one part's last review in the details of the
// review verification item.
type LadoPartReviewSummary struct {
	Part   string `json:"part"`
	Round  int    `json:"round"`
	State  string `json:"state"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// ladoPartReviewClientRequestPrefix starts the client request id of every
// part reviewer session. ParseLadoRunClientRequestID reads none of them.
const ladoPartReviewClientRequestPrefix = "lado:part-review/"

// ladoPartReviewIDPattern is a part review id inside a client request id,
// the characters the reviewer hook's submit command takes.
var ladoPartReviewIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// LadoPartReviewerClientRequestID is the client request id of a part
// reviewer session: "lado:part-review/<review id>". Each attempt is its own
// row, so each spawn has its own id.
func LadoPartReviewerClientRequestID(id LadoPartReviewID) string {
	return ladoPartReviewClientRequestPrefix + string(id)
}

// ParseLadoPartReviewerClientRequestID reads back an id
// LadoPartReviewerClientRequestID made. It accepts only that exact form.
func ParseLadoPartReviewerClientRequestID(s string) (LadoPartReviewID, bool) {
	rest, ok := strings.CutPrefix(s, ladoPartReviewClientRequestPrefix)
	if !ok || !ladoPartReviewIDPattern.MatchString(rest) {
		return "", false
	}
	return LadoPartReviewID(rest), true
}

// IsLadoPartReviewerClientRequestID reports whether s names a part reviewer
// session.
func IsLadoPartReviewerClientRequestID(s string) bool {
	_, ok := ParseLadoPartReviewerClientRequestID(s)
	return ok
}

// hasLadoPartReviewPrefix reports whether s is under the part reviewer
// prefix, a valid id or not.
func hasLadoPartReviewPrefix(s string) bool {
	return strings.HasPrefix(s, ladoPartReviewClientRequestPrefix)
}

// LadoPartReviewerHash is the client request hash of a part reviewer spawn:
// the hex sha256 of its client request id under a label of its own, so no
// plan worker's or gardener's hash is a part reviewer's.
func LadoPartReviewerHash(clientRequestID string) string {
	sum := sha256.Sum256([]byte("lado-part-reviewer\n" + clientRequestID))
	return hex.EncodeToString(sum[:])
}

// LadoPartReviewerEnv marks a part reviewer's launch environment, beside
// LadoPlanWorkerEnv: AO's hook command then answers its tool calls with the
// part reviewer's decision, which allows the submit command.
const LadoPartReviewerEnv = "AO_LADO_PART_REVIEWER"

// LadoPartReviewMaxAttempts is how many reviewer sessions one round may
// start before the round fails.
const LadoPartReviewMaxAttempts = 2

// LadoPartReviewTimeout is how long one reviewer attempt may run.
const LadoPartReviewTimeout = 30 * time.Minute

// LadoPartReviewFindingsMaxBytes caps the findings a reviewer submits.
const LadoPartReviewFindingsMaxBytes = 64 << 10
