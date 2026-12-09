package controllers_test

import (
	"net/http"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

const ladoIssueWriteChecks = "/api/v1/lado/issue-write-checks"

func TestLadoIssueWriteCheckBlocked(t *testing.T) {
	svc := &fakeLadoTaskService{decision: ladotask.IssueWriteDecision{
		Blocked: true, TaskID: "lado-task-1", Issue: "github:acme/demo#12", Revision: 3, Message: "use a plan request",
	}}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoTasks: svc})

	body, status, _ := doRequest(t, srv, "POST", ladoIssueWriteChecks, `{"sessionId":"mer-orchestrator-1","provider":"github","repo":"acme/demo","number":12,"action":"comment"}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	got := decodeLadoJSON[controllers.LadoIssueWriteCheckResponse](t, body)
	want := controllers.LadoIssueWriteCheckResponse{Blocked: true, TaskID: "lado-task-1", Issue: "github:acme/demo#12", Revision: 3, Message: "use a plan request"}
	if got != want {
		t.Fatalf("response = %+v, want %+v", got, want)
	}
	wantIn := ladotask.IssueWriteCheck{SessionID: "mer-orchestrator-1", Provider: domain.TrackerProviderGitHub, Repo: "acme/demo", Number: 12, Action: ladotask.IssueWriteComment}
	if svc.gotIssueWrite != wantIn {
		t.Fatalf("service got %+v, want %+v", svc.gotIssueWrite, wantIn)
	}
}

func TestLadoIssueWriteCheckAllowedOmitsTheTask(t *testing.T) {
	svc := &fakeLadoTaskService{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoTasks: svc})

	// The repository is optional: the hook may not know it.
	body, status, _ := doRequest(t, srv, "POST", ladoIssueWriteChecks, `{"sessionId":"mer-orchestrator-1","provider":"gitlab","number":7,"action":"edit"}`)
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if string(body) != `{"blocked":false}`+"\n" && string(body) != `{"blocked":false}` {
		t.Fatalf("body = %s, want only blocked:false", body)
	}
	if svc.gotIssueWrite.Repo != "" || svc.gotIssueWrite.Provider != domain.TrackerProviderGitLab || svc.gotIssueWrite.Action != ladotask.IssueWriteEdit {
		t.Fatalf("service got %+v", svc.gotIssueWrite)
	}
}

func TestLadoIssueWriteCheckRefusesBadInput(t *testing.T) {
	svc := &fakeLadoTaskService{}
	srv := newLadoTestServer(t, httpd.APIDeps{LadoTasks: svc})

	for _, bad := range []string{
		`{"provider":"github","number":12,"action":"comment"}`,
		`{"sessionId":"s","provider":"bitbucket","number":12,"action":"comment"}`,
		`{"sessionId":"s","provider":"github","number":0,"action":"comment"}`,
		`{"sessionId":"s","provider":"github","number":-3,"action":"comment"}`,
		`{"sessionId":"s","provider":"github","number":12,"action":"close"}`,
		`{"sessionId":"s","provider":"github","repo":"acme/demo#12","number":12,"action":"comment"}`,
	} {
		body, status, _ := doRequest(t, srv, "POST", ladoIssueWriteChecks, bad)
		if status != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, response %s", bad, status, body)
		}
		if apiErr := decodeLadoJSON[envelope.APIError](t, body); apiErr.Code != ladotask.LadoIssueWriteCheckInvalid {
			t.Fatalf("body %s: envelope = %s, want %s", bad, body, ladotask.LadoIssueWriteCheckInvalid)
		}
	}
	for _, bad := range []string{`not json`, `{"sessionId":"s","provider":"github","number":12,"action":"comment","extra":1}`} {
		if body, status, _ := doRequest(t, srv, "POST", ladoIssueWriteChecks, bad); status != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, response %s", bad, status, body)
		}
	}
	if svc.calls != 0 {
		t.Fatalf("%d invalid checks reached the service", svc.calls)
	}
}

func TestLadoIssueWriteCheckWithoutTasks(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	if body, status, _ := doRequest(t, srv, "POST", ladoIssueWriteChecks, `{"sessionId":"s","provider":"github","number":12,"action":"comment"}`); status != http.StatusNotImplemented {
		t.Fatalf("status = %d, body %s, want 501 without the task service", status, body)
	}
}
