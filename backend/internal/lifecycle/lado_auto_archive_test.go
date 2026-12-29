package lifecycle

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Archive on merge turned on every live worker's TerminateOnPRMerge, LADO's
// too (#214). LADO closes its own workers and still needs them after a merge,
// so no way into the archive may take one, while a plain worker in the same
// state is archived.
func TestLadoSessionsAreNeverArchivedOnMerge(t *testing.T) {
	const day = 24 * time.Hour
	now := time.Now()
	merged := domain.PullRequest{URL: "pr1", Merged: true, StateChangedAt: now.Add(-time.Hour)}
	for name, tc := range map[string]struct {
		seed func(*domain.SessionRecord, *domain.PullRequest)
		act  func(*testing.T, *Manager, domain.SessionRecord)
	}{
		"the pull request merges": {act: func(t *testing.T, m *Manager, rec domain.SessionRecord) {
			if err := m.ApplyPRObservation(ctx, rec.ID, ports.PRObservation{Fetched: true, URL: "pr1", Merged: true}); err != nil {
				t.Fatal(err)
			}
		}},
		"the setting is turned on after the merge": {act: func(t *testing.T, m *Manager, rec domain.SessionRecord) {
			enabled := false
			m.SetArchiveOnMergeEnabled(func(context.Context) bool { return enabled })
			if err := m.ApplyPRObservation(ctx, rec.ID, ports.PRObservation{Fetched: true, URL: "pr1", Merged: true}); err != nil {
				t.Fatal(err)
			}
			enabled = true
			m.ArchiveMergedWorkers(ctx, []domain.SessionRecord{rec})
		}},
		"seven idle days after a last message": {
			seed: func(rec *domain.SessionRecord, pr *domain.PullRequest) {
				rec.Mode, rec.Harness = domain.SessionModeChat, domain.HarnessClaudeCode
				rec.Activity.LastActivityAt = now
				rec.Metadata.LatestUserPromptAt = now.Add(-7*day - time.Minute)
				pr.StateChangedAt = now.Add(-30 * day)
			},
			act: func(_ *testing.T, m *Manager, rec domain.SessionRecord) {
				m.ArchiveMergedWorkers(ctx, []domain.SessionRecord{rec})
			},
		},
		"the agent goes idle after the merge": {
			seed: func(rec *domain.SessionRecord, _ *domain.PullRequest) { rec.Activity.State = domain.ActivityActive },
			act: func(t *testing.T, m *Manager, rec domain.SessionRecord) {
				if err := m.ApplyActivitySignal(ctx, rec.ID, ports.ActivitySignal{Valid: true, State: domain.ActivityIdle, Event: "stop"}); err != nil {
					t.Fatal(err)
				}
				m.deferredWG.Wait()
			},
		},
	} {
		for kind, want := range map[string]int{"": 1, "lado:lado-queue-1/1": 0} {
			t.Run(name+"/"+map[bool]string{true: "plain", false: "LADO"}[kind == ""], func(t *testing.T) {
				m, st, _ := newManager()
				terminator := &fakeCompletionTerminator{}
				m.SetCompletionTerminator(terminator)
				rec, pr := exited("mer-1"), merged
				rec.Kind, rec.ClientRequestID, rec.TerminateOnPRMerge = domain.KindWorker, kind, true
				rec.Activity.State = domain.ActivityIdle
				if tc.seed != nil {
					tc.seed(&rec, &pr)
				}
				st.sessions[rec.ID], st.prs[rec.ID] = rec, []domain.PullRequest{pr}

				tc.act(t, m, rec)
				if terminator.calls != want || m.teardownAdmitted[rec.ID] != nil && want == 0 {
					t.Fatalf("archived %d times (admitted %v), want %d", terminator.calls, m.teardownAdmitted[rec.ID], want)
				}
			})
		}
	}
}
