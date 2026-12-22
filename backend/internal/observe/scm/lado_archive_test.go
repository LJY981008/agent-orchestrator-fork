package scm

import (
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// A LADO session is never archived on merge, so its merged and closed pull
// requests leave the poll although its stored policy is on (#214).
func TestLadoSessionsPollOnlyOpenPRsWhateverTheirMergePolicy(t *testing.T) {
	prs := []domain.PullRequest{{Number: 1}, {Number: 2, Merged: true}, {Number: 3, Closed: true}}
	o := &Observer{}
	for name, tc := range map[string]struct {
		clientRequestID string
		want            int
	}{
		"plain worker": {"", 3},
		"LADO worker":  {"lado:lado-queue-1/1", 1},
	} {
		sess := domain.SessionRecord{ID: "s-1", ClientRequestID: tc.clientRequestID, TerminateOnPRMerge: true}
		if got := trackedPRsForSession(sess, prs); len(got) != tc.want {
			t.Errorf("%s: trackedPRsForSession = %+v, want %d", name, got, tc.want)
		}
		if got := o.sessionTrackedPRs(sess, prs); len(got) != tc.want {
			t.Errorf("%s: sessionTrackedPRs = %+v, want %d", name, got, tc.want)
		}
	}
}
