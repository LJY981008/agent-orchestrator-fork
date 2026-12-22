package controllers_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// getLadoPlanWithSkills reads GET /plans/{id} for a view whose plan names
// skills the project has no skill of.
func getLadoPlanWithSkills(t *testing.T, unknown []string) (controllers.LadoPlanContentResponse, string) {
	t.Helper()
	rev := domain.LadoPlanRevision{ID: "lado-plan-1", TaskID: "lado-task-1", RequestID: "req-1", Number: 1, Source: "agent", SHA256: strings.Repeat("a", 64), CreatedAt: ladoTaskTime}
	plan := domain.LadoPlan{Steps: []string{"Add the route (스킬: verify, missing)"}}
	svc := &fakeLadoTaskService{
		task:     sampleLadoTask(),
		planView: ladotask.PlanView{Task: sampleLadoTask(), Revision: rev, Content: "---\n---\n", Plan: plan, UnknownSkills: unknown, Latest: true},
	}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoTasks: svc})
	body, status, _ := doRequest(t, srv, "GET", "/api/v1/lado/plans/lado-plan-1", "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	return decodeLadoJSON[controllers.LadoPlanResponse](t, body).Plan, string(body)
}

// The plan's unknown skill names reach plan.unknownSkills, and the field is
// left out when there are none.
func TestLadoAPI_PlanCarriesItsUnknownSkills(t *testing.T) {
	got, _ := getLadoPlanWithSkills(t, []string{"missing"})
	if !slices.Equal(got.UnknownSkills, []string{"missing"}) {
		t.Fatalf("unknownSkills = %q, want [missing]", got.UnknownSkills)
	}
	if len(got.Warnings) != 0 {
		t.Fatalf("warnings = %q, want the skill names kept apart", got.Warnings)
	}
	_, body := getLadoPlanWithSkills(t, nil)
	if strings.Contains(body, "unknownSkills") {
		t.Fatalf("a plan without unknown skills has the field: %s", body)
	}
}
