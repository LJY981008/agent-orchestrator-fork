package sessionmanager

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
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
		{"subagents", func(_ *testing.T, _ *Manager, st *fakeStore, rt *fakeRuntime) {
			live(st)
			child := mkLive("mer-2")
			child.Kind, child.ParentSessionID = domain.KindSubagent, "mer-1"
			st.sessions["mer-2"] = child
			rt.destroyErr = cause
		}, KillStageEndSubagents, cause, ""},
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
			if err != nil || result != (KillResult{Freed: destroyErr == nil, terminated: true}) {
				t.Fatalf("result = %+v, err = %v, want no failed stage", result, err)
			}
			if !st.sessions["mer-1"].IsTerminated {
				t.Fatal("the session is still live")
			}
		})
	}
}

// Every return of kill that can carry an error goes through killFailed. An
// upstream sync that adds a failed return compiles without it, and LADO then
// logs a failed close without its step.
func TestKillNamesAStageInEveryFailedReturn(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "manager.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "kill" {
			continue
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if _, ok := node.(*ast.FuncLit); ok {
				return false
			}
			ret, ok := node.(*ast.ReturnStmt)
			if !ok {
				return true
			}
			if len(ret.Results) == 2 {
				if last, ok := ret.Results[1].(*ast.Ident); !ok || last.Name != "nil" {
					t.Errorf("kill returns an error without a stage at byte %d", ret.Pos())
				}
				return true
			}
			if call, ok := ret.Results[0].(*ast.CallExpr); ok {
				if name, ok := call.Fun.(*ast.Ident); ok && name.Name == "killFailed" {
					named++
				}
			}
			return true
		})
	}
	if named == 0 {
		t.Fatal("kill has no killFailed return: the function moved or was renamed")
	}
}
