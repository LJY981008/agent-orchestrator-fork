package cli

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const ladoBundleAnswer = `{"id":"lado-bundle-1","projectId":"mer","orchestratorSessionId":"mer-orchestrator-1","state":"proposed",` +
	`"supersededCount":1,"after":[{"taskId":"lado-task-9","issue":"github:o/r#139"}],"items":[` +
	`{"position":0,"stage":1,"taskId":"lado-task-1","issue":"github:o/r#141","title":"묶음","revisionId":"rev-1","revisionNumber":2,` +
	`"sha256":"s","risk":"high","parts":0,"issueChanged":false,"current":true,"approvable":true},` +
	`{"position":1,"stage":2,"taskId":"lado-task-2","issue":"github:o/r#150","title":"뒤","revisionId":"rev-2","revisionNumber":1,` +
	`"sha256":"s","risk":"low","parts":0,"issueChanged":true,"current":true,"approvable":true}],"createdAt":"2026-12-15T09:00:00Z"}`

func TestLadoBundleProposeSendsTheStagesAsTheSession(t *testing.T) {
	t.Setenv("AO_SESSION_ID", "mer-orchestrator-1")
	cfg := setConfigEnv(t)
	srv, capture := ladoServer(t, http.StatusCreated, ladoBundleAnswer)
	writeRunFileFor(t, cfg, srv)
	out, errOut, err := executeCLI(t, Deps{In: strings.NewReader("1차가 끝나야 2차가 안전하다\n"), ProcessAlive: func(int) bool { return true }},
		"lado", "bundle", "propose", "--stage", "#141, #142", "--stage", "150", "--after", "#139", "--note-file", "-")
	if err != nil {
		t.Fatalf("propose: %v\nstderr=%s", err, errOut)
	}
	if capture.path != "/api/v1/lado/approval-bundles" {
		t.Fatalf("path = %q", capture.path)
	}
	var body createLadoBundleRequest
	if err := json.Unmarshal([]byte(capture.body), &body); err != nil {
		t.Fatalf("body %s: %v", capture.body, err)
	}
	want := createLadoBundleRequest{
		SessionID: "mer-orchestrator-1", Stages: [][]string{{"#141", "#142"}, {"150"}},
		After: []string{"#139"}, Note: "1차가 끝나야 2차가 안전하다",
	}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("body = %+v, want %+v", body, want)
	}
	for _, s := range []string{"lado-bundle-1", "nothing is approved", "replaces your 1 earlier",
		"stage 2  github:o/r#150", "the issue changed", "waits for github:o/r#139", "The developer approves it from the approval card in the chat"} {
		if !strings.Contains(out, s) {
			t.Fatalf("out = %q, lacks %q", out, s)
		}
	}
}

func TestLadoBundleProposeRefusesWhatItCannotSend(t *testing.T) {
	cfg := setConfigEnv(t)
	srv, capture := ladoServer(t, http.StatusCreated, ladoBundleAnswer)
	writeRunFileFor(t, cfg, srv)
	deps := Deps{In: strings.NewReader(""), ProcessAlive: func(int) bool { return true }}

	t.Setenv("AO_SESSION_ID", "")
	if _, _, err := executeCLI(t, deps, "lado", "bundle", "propose", "--stage", "#1"); err == nil || !strings.Contains(err.Error(), "AO_SESSION_ID") {
		t.Fatalf("without a session: %v", err)
	}
	t.Setenv("AO_SESSION_ID", "mer-orchestrator-1")
	for _, args := range [][]string{
		{"lado", "bundle", "propose"},
		{"lado", "bundle", "propose", "--stage", "#1", "--stage", " , "},
		{"lado", "bundle", "propose", "--stage", "#1", "--note", "a", "--note-file", "-"},
	} {
		if _, _, err := executeCLI(t, deps, args...); err == nil {
			t.Fatalf("%v: no error", args)
		}
	}
	if capture.hits != 0 {
		t.Fatalf("the daemon was called %d times", capture.hits)
	}
}
