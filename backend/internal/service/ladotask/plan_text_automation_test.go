package ladotask

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

type automationSectionSettings struct {
	lado map[domain.ProjectID]bool
	err  error
}

func (s automationSectionSettings) LadoProjectSettings(_ context.Context, id domain.ProjectID) (domain.LadoProjectSettings, error) {
	return domain.LadoProjectSettings{LadoMode: s.lado[id]}, s.err
}

type automationSectionSessions map[domain.SessionID]domain.SessionRecord

func (s automationSectionSessions) GetSession(_ context.Context, id domain.SessionID) (domain.SessionRecord, bool, error) {
	rec, ok := s[id]
	return rec, ok, nil
}

type automationSectionPolicies struct{}

func (automationSectionPolicies) LadoEntryPolicyByClientRequest(_ context.Context, id string) (domain.LadoEntryPolicy, bool, error) {
	if id == "lado:lado-queue-1/1" {
		return domain.LadoEntryPolicy{Prompt: "rules text"}, true, nil
	}
	return domain.LadoEntryPolicy{}, false, nil
}

// A read-only automation session of a project in LADO mode gets its own
// section instead of AO's worker role; an automation session of any other
// project, an orchestrator, a LADO worker and a plain worker do not.
func TestReadOnlyAutomationWorkerSection(t *testing.T) {
	ctx := context.Background()
	run := domain.AutomationRunID("run-1")
	empty := domain.AutomationRunID("")
	sessions := automationSectionSessions{
		"auto":         {ID: "auto", ProjectID: "lado", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode, AutomationRunID: &run},
		"auto-plain":   {ID: "auto-plain", ProjectID: "plain", Kind: domain.KindWorker, AutomationRunID: &run},
		"auto-orch":    {ID: "auto-orch", ProjectID: "lado", Kind: domain.KindOrchestrator, AutomationRunID: &run},
		"auto-empty":   {ID: "auto-empty", ProjectID: "lado", Kind: domain.KindWorker, AutomationRunID: &empty},
		"lado-worker":  {ID: "lado-worker", ProjectID: "lado", Kind: domain.KindWorker, ClientRequestID: "lado:lado-queue-1/1", AutomationRunID: &run},
		"plain-worker": {ID: "plain-worker", ProjectID: "lado", Kind: domain.KindWorker},
	}
	source := PromptSource{
		Settings: automationSectionSettings{lado: map[domain.ProjectID]bool{"lado": true}},
		Sessions: sessions,
		Policies: automationSectionPolicies{},
	}
	want := map[domain.SessionID]string{
		"auto":         readOnlyAutomationSection,
		"auto-plain":   "",
		"auto-orch":    "",
		"auto-empty":   "",
		"lado-worker":  "rules text",
		"plain-worker": "",
	}
	for id, text := range want {
		got, err := source.WorkerSection(ctx, id)
		if err != nil || got != text {
			t.Fatalf("WorkerSection(%s) = %q, %v; want %q", id, got, err, text)
		}
	}
	section, err := source.Section(ctx, domain.KindWorker, "lado", "auto", domain.HarnessClaudeCode)
	if err != nil || !strings.HasPrefix(section, readOnlyAutomationHeading) {
		t.Fatalf("Section = %q, %v", section, err)
	}

	// A settings read that fails is an error, never a writable session's
	// silence.
	failing := source
	failing.Settings = automationSectionSettings{err: errors.New("disk")}
	if _, err := failing.WorkerSection(ctx, "auto"); err == nil {
		t.Fatal("a failed settings read gave no error")
	}
}

// The section says the session is read-only, what it may run, where it
// writes and how it ends, in the forms the hook admits.
func TestReadOnlyAutomationSectionText(t *testing.T) {
	for _, want := range []string{
		"This overrides the worker role above",
		"do not change the repository, commit, push, open or update pull requests",
		"LADO task (issue, plan, approval)",
		"Read, Grep, Glob, LS and TodoWrite",
		"log, show, diff, status, ls-files, ls-tree",
		"gh issue view, gh pr view and gh pr diff",
		"head, tail, wc or grep",
		domain.LadoAutomationArtifactDirEnv,
		"Write, Edit or MultiEdit tool and an absolute path inside it",
		"`ao artifact add <path>`",
		"A refused call's message lists them",
		"`curl -q`",
		"Redirections such as 2>&1",
		"`ao report --done --note",
	} {
		if !strings.Contains(readOnlyAutomationSection, want) {
			t.Errorf("the section lacks %q:\n%s", want, readOnlyAutomationSection)
		}
	}
	if blocks := shellBlocks(readOnlyAutomationSection); len(blocks) != 0 {
		t.Fatalf("the section shows command blocks %q", blocks)
	}
}
