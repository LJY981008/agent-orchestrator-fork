package sessionmanager

import (
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// A failed kill names the step it stopped at, and its error reads and matches
// as it did before the step was named.
func TestRequestKillNamesTheFailedStage(t *testing.T) {
	cause := errors.New("cause")
	live := func(st *fakeStore) { st.sessions["mer-1"] = mkLive("mer-1") }
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, m *Manager, st *fakeStore, rt *fakeRuntime)
		stage KillStage
		is    error
		text  string
	}{
		{"operation in progress", func(t *testing.T, m *Manager, st *fakeStore, _ *fakeRuntime) {
			live(st)
			m.killResumeWait = time.Millisecond
			if err := m.beginAgentResume(ctx, "mer-1"); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { m.endAgentResume("mer-1") })
		}, KillStageOperationGuard, ErrOperationInProgress, "kill mer-1: " + ErrOperationInProgress.Error()},
		{"interface transition", func(t *testing.T, m *Manager, st *fakeStore, _ *fakeRuntime) {
			live(st)
			m.store = &transitionStore{fakeStore: st, transitions: map[string]domain.SessionInterfaceTransition{
				"move-1": {ID: "move-1", SessionID: "mer-1", Phase: domain.SessionInterfaceTransitionTargetStarting},
			}}
		}, KillStageInterfaceTransition, ErrInterfaceTransitionInProgress, "kill mer-1: " + ErrInterfaceTransitionInProgress.Error()},
		{"provisioning", func(_ *testing.T, _ *Manager, st *fakeStore, _ *fakeRuntime) {
			live(st)
			st.getSessionErr = cause
		}, KillStageCancelProvisioning, cause, ""},
		{"native session", func(_ *testing.T, m *Manager, st *fakeStore, _ *fakeRuntime) {
			m.agents = singleAgent{agent: &nativeTerminatingAgent{wantID: "native-7", err: cause}}
			rec := mkLive("mer-1")
			rec.Metadata.AgentSessionID = "native-7"
			st.sessions["mer-1"] = rec
		}, KillStageNativeSession, cause, ""},
		{"runtime", func(_ *testing.T, _ *Manager, st *fakeStore, rt *fakeRuntime) {
			live(st)
			rt.destroyErr = cause
		}, KillStageRuntime, cause, ""},
		{"reviewer", func(_ *testing.T, m *Manager, st *fakeStore, _ *fakeRuntime) {
			live(st)
			m.SetReviewerTerminator(&fakeReviewerTerminator{err: cause})
		}, KillStageReviewer, cause, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, st, rt, _ := newManager()
			tc.setup(t, m, st, rt)

			result, err := m.RequestKill(ctx, "mer-1")
			if result != (KillResult{FailedStage: tc.stage}) {
				t.Fatalf("result = %+v, want only the stage %q", result, tc.stage)
			}
			if !errors.Is(err, tc.is) {
				t.Fatalf("err = %v, want it to match %v", err, tc.is)
			}
			if tc.text != "" && err.Error() != tc.text {
				t.Fatalf("err = %q, want %q", err, tc.text)
			}
			if st.sessions["mer-1"].IsTerminated {
				t.Fatal("a kill that failed before the end was recorded ended the session")
			}
		})
	}
}

// A kill that ends the session names no step, also when it keeps the worktree.
func TestRequestKillNamesNoStageWhenTheSessionEnds(t *testing.T) {
	for name, destroyErr := range map[string]error{"removed": nil, "preserved": ports.ErrWorkspaceDirty} {
		t.Run(name, func(t *testing.T) {
			m, st, _, ws := newManager()
			st.sessions["mer-1"] = mkLive("mer-1")
			ws.destroyErr = destroyErr

			result, err := m.RequestKill(ctx, "mer-1")
			if err != nil || result != (KillResult{Freed: destroyErr == nil}) {
				t.Fatalf("result = %+v, err = %v, want no failed stage", result, err)
			}
			if !st.sessions["mer-1"].IsTerminated {
				t.Fatal("the session is still live")
			}
		})
	}
}
