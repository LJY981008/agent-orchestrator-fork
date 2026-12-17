package controllers_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// LADO fork (#191): the questions of a done report reach CreateInput.Questions
// in order and as written; the service's refusal is the response.
func TestReportsAPI_LadoQuestions(t *testing.T) {
	svc := &fakeReportService{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(httpd.NewRouterWithControl(config.Config{}, log, nil, httpd.APIDeps{Reports: svc}, httpd.ControlDeps{}))
	defer srv.Close()

	body, status, _ := doRequest(t, srv, "POST", "/api/v1/reports", `{"sessionId":"w-1","state":"done","note":"x","questions":["Keep port 3001?","  two\nlines "]}`)
	if status != http.StatusCreated || svc.input.State != domain.ReportDone {
		t.Fatalf("status=%d body=%s", status, body)
	}
	if want := []string{"Keep port 3001?", "  two\nlines "}; !reflect.DeepEqual(svc.input.Questions, want) {
		t.Fatalf("questions = %q, want %q", svc.input.Questions, want)
	}

	// A report without questions has none.
	if _, status, _ := doRequest(t, srv, "POST", "/api/v1/reports", `{"sessionId":"w-1","state":"done","note":"x"}`); status != http.StatusCreated || svc.input.Questions != nil {
		t.Fatalf("status=%d questions=%q", status, svc.input.Questions)
	}

	svc.err = apierr.Invalid(domain.LadoReportQuestionUnsupported, "not a LADO worker", nil)
	body, status, _ = doRequest(t, srv, "POST", "/api/v1/reports", `{"sessionId":"w-1","state":"done","note":"x","questions":["q"]}`)
	if status != http.StatusBadRequest || !reportContainsAll(string(body), domain.LadoReportQuestionUnsupported) {
		t.Fatalf("status=%d body=%s", status, body)
	}
}
