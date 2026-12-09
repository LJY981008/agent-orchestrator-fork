package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproject"
	projectsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/project"
)

// ladoInstructionsMgr is a project manager holding one project's config. It
// counts Get calls and stores what the three instruction routes send.
type ladoInstructionsMgr struct {
	projectsvc.Manager
	config domain.ProjectConfig
	gets   int
}

func (m *ladoInstructionsMgr) project() projectsvc.Project {
	cfg := m.config
	return projectsvc.Project{ID: "mer", Name: "mer", Config: &cfg}
}

func (m *ladoInstructionsMgr) Get(context.Context, domain.ProjectID) (projectsvc.GetResult, error) {
	m.gets++
	p := m.project()
	return projectsvc.GetResult{Status: "ok", Project: &p}, nil
}

func (m *ladoInstructionsMgr) SetInstructions(_ context.Context, _ domain.ProjectID, in projectsvc.SetInstructionsInput) (projectsvc.Project, error) {
	if in.AgentRules != nil {
		m.config.AgentRules = *in.AgentRules
	}
	if in.OrchestratorRules != nil {
		m.config.OrchestratorRules = *in.OrchestratorRules
	}
	return m.project(), nil
}

func (m *ladoInstructionsMgr) SetConfig(_ context.Context, _ domain.ProjectID, in projectsvc.SetConfigInput) (projectsvc.Project, error) {
	m.config = in.Config
	return m.project(), nil
}

func (m *ladoInstructionsMgr) UpdateSettings(_ context.Context, _ domain.ProjectID, in projectsvc.UpdateSettingsInput) (projectsvc.Project, error) {
	m.config = in.Config
	return m.project(), nil
}

// ladoInstructionsStore keeps project mer's LADO mode.
type ladoInstructionsStore struct {
	ladoproject.Store
	ladoMode bool
}

func (s ladoInstructionsStore) LadoProjectSettings(_ context.Context, id domain.ProjectID) (domain.LadoProjectSettings, error) {
	return domain.LadoProjectSettings{ProjectID: id, LadoMode: s.ladoMode, MaxConcurrent: 1}, nil
}

type ladoInstructionsProjects struct{}

func (ladoInstructionsProjects) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	return domain.ProjectRecord{ID: id}, id == "mer", nil
}

func ladoInstructionsRouter(mgr *ladoInstructionsMgr, guard controllers.LadoInstructionsGuard) http.Handler {
	r := chi.NewRouter()
	(&controllers.ProjectsController{Mgr: mgr, LadoInstructions: guard}).Register(r)
	return r
}

func ladoGuard(ladoMode bool) controllers.LadoInstructionsGuard {
	return ladoproject.New(ladoproject.Deps{Store: ladoInstructionsStore{ladoMode: ladoMode}, Projects: ladoInstructionsProjects{}})
}

type ladoCaller int

const (
	ladoCallerUser ladoCaller = iota
	ladoCallerHeader
	ladoCallerToken
	ladoCallerSession
	ladoCallerDevice
)

func ladoInstructionsDo(t *testing.T, h http.Handler, who ladoCaller, method, path, body string) (int, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	switch who {
	case ladoCallerHeader:
		req.Header.Set(caller.Header, "mer-7")
	case ladoCallerToken:
		req = req.WithContext(access.WithCaller(req.Context(), access.Caller{Kind: access.CallerToken}))
	case ladoCallerSession:
		req = req.WithContext(access.WithCaller(req.Context(), access.Caller{Kind: access.CallerSession}))
	case ladoCallerDevice:
		req = req.WithContext(access.WithCaller(req.Context(), access.Caller{Kind: access.CallerDevice}))
	case ladoCallerUser:
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.Bytes()
}

func TestLadoInstructionsAgentPatchRefusedInLadoMode(t *testing.T) {
	for name, who := range map[string]ladoCaller{"caller header": ladoCallerHeader, "agent token": ladoCallerToken, "session": ladoCallerSession} {
		t.Run(name, func(t *testing.T) {
			mgr := &ladoInstructionsMgr{config: domain.ProjectConfig{AgentRules: "old"}}
			h := ladoInstructionsRouter(mgr, ladoGuard(true))
			status, body := ladoInstructionsDo(t, h, who, http.MethodPatch, "/projects/mer/instructions", `{"agentRules":"new"}`)
			assertErrorCode(t, body, status, http.StatusForbidden, ladoproject.InstructionsRequireUserCode)
			if mgr.config.AgentRules != "old" {
				t.Fatalf("agentRules = %q, want old kept", mgr.config.AgentRules)
			}
		})
	}
}

func TestLadoInstructionsPeoplePatchAllowed(t *testing.T) {
	for name, who := range map[string]ladoCaller{"desktop": ladoCallerUser, "remote device": ladoCallerDevice} {
		t.Run(name, func(t *testing.T) {
			mgr := &ladoInstructionsMgr{config: domain.ProjectConfig{AgentRules: "old"}}
			h := ladoInstructionsRouter(mgr, ladoGuard(true))
			status, body := ladoInstructionsDo(t, h, who, http.MethodPatch, "/projects/mer/instructions", `{"agentRules":"new"}`)
			if status != http.StatusOK || mgr.config.AgentRules != "new" {
				t.Fatalf("status = %d, agentRules = %q, want 200 and new\nbody=%s", status, mgr.config.AgentRules, body)
			}
		})
	}
}

func TestLadoInstructionsAgentAllowedOutsideLadoModeOrWithoutGuard(t *testing.T) {
	for name, guard := range map[string]controllers.LadoInstructionsGuard{"LADO mode off": ladoGuard(false), "nil guard": nil} {
		t.Run(name, func(t *testing.T) {
			mgr := &ladoInstructionsMgr{config: domain.ProjectConfig{AgentRules: "old"}}
			h := ladoInstructionsRouter(mgr, guard)
			status, body := ladoInstructionsDo(t, h, ladoCallerHeader, http.MethodPatch, "/projects/mer/instructions", `{"agentRules":"new"}`)
			if status != http.StatusOK || mgr.config.AgentRules != "new" {
				t.Fatalf("status = %d, agentRules = %q, want 200 and new\nbody=%s", status, mgr.config.AgentRules, body)
			}
			status, body = ladoInstructionsDo(t, h, ladoCallerToken, http.MethodPut, "/projects/mer/config", `{"config":{"agentRules":"newer"}}`)
			if status != http.StatusOK || mgr.config.AgentRules != "newer" {
				t.Fatalf("PUT /config status = %d, agentRules = %q, want 200 and newer\nbody=%s", status, mgr.config.AgentRules, body)
			}
		})
	}
}

func TestLadoInstructionsAgentPutConfig(t *testing.T) {
	old := domain.ProjectConfig{AgentRules: "w", AgentRulesFile: "W.md", OrchestratorRules: "o", OrchestratorRulesFile: "O.md"}
	refused := map[string]string{
		"agentRules":            `{"config":{"agentRules":"x","agentRulesFile":"W.md","orchestratorRules":"o","orchestratorRulesFile":"O.md"}}`,
		"agentRulesFile":        `{"config":{"agentRules":"w","agentRulesFile":"X.md","orchestratorRules":"o","orchestratorRulesFile":"O.md"}}`,
		"orchestratorRules":     `{"config":{"agentRules":"w","agentRulesFile":"W.md","orchestratorRules":"x","orchestratorRulesFile":"O.md"}}`,
		"orchestratorRulesFile": `{"config":{"agentRules":"w","agentRulesFile":"W.md","orchestratorRules":"o","orchestratorRulesFile":"X.md"}}`,
		"cleared":               `{"config":{"defaultBranch":"main"}}`,
	}
	for name, body := range refused {
		t.Run(name, func(t *testing.T) {
			mgr := &ladoInstructionsMgr{config: old}
			h := ladoInstructionsRouter(mgr, ladoGuard(true))
			status, got := ladoInstructionsDo(t, h, ladoCallerHeader, http.MethodPut, "/projects/mer/config", body)
			assertErrorCode(t, got, status, http.StatusForbidden, ladoproject.InstructionsRequireUserCode)
			if !reflect.DeepEqual(mgr.config, old) {
				t.Fatalf("config = %+v, want %+v kept", mgr.config, old)
			}
			status, got = ladoInstructionsDo(t, h, ladoCallerToken, http.MethodPut, "/projects/mer", `{"displayName":"mer",`+strings.TrimPrefix(body, "{"))
			assertErrorCode(t, got, status, http.StatusForbidden, ladoproject.InstructionsRequireUserCode)
		})
	}

	t.Run("other fields only", func(t *testing.T) {
		mgr := &ladoInstructionsMgr{config: old}
		h := ladoInstructionsRouter(mgr, ladoGuard(true))
		status, body := ladoInstructionsDo(t, h, ladoCallerHeader, http.MethodPut, "/projects/mer/config",
			`{"config":{"defaultBranch":"develop","agentRules":"w","agentRulesFile":"W.md","orchestratorRules":"o","orchestratorRulesFile":"O.md"}}`)
		if status != http.StatusOK || mgr.config.DefaultBranch != "develop" {
			t.Fatalf("status = %d, defaultBranch = %q, want 200 and develop\nbody=%s", status, mgr.config.DefaultBranch, body)
		}
	})
}

func TestLadoInstructionsPeopleSaveReadsNothingMore(t *testing.T) {
	mgr := &ladoInstructionsMgr{config: domain.ProjectConfig{AgentRules: "old"}}
	h := ladoInstructionsRouter(mgr, ladoGuard(true))
	status, body := ladoInstructionsDo(t, h, ladoCallerUser, http.MethodPut, "/projects/mer", `{"displayName":"mer","config":{"agentRules":"new"}}`)
	if status != http.StatusOK || mgr.config.AgentRules != "new" {
		t.Fatalf("status = %d, agentRules = %q, want 200 and new\nbody=%s", status, mgr.config.AgentRules, body)
	}
	if mgr.gets != 0 {
		t.Fatalf("Mgr.Get calls = %d, want 0 for a person's save", mgr.gets)
	}
}
