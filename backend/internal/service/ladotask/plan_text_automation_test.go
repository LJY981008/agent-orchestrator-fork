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

// automationAccesses answers AutomationSessionAccess from a map.
type automationAccesses struct {
	access map[domain.SessionID]domain.LadoAutomationAccess
	err    error
}

func (a automationAccesses) AutomationSessionAccess(_ context.Context, rec domain.SessionRecord) (domain.LadoAutomationAccess, bool, error) {
	if a.err != nil {
		return "", false, a.err
	}
	access, ok := a.access[rec.ID]
	return access, ok, nil
}

// Issue #164: with the gate's reads, a worker automation session gets the
// worker automation's section, a read-only one the read-only section, and a
// session the gate does not count no automation section.
func TestWorkerAutomationWorkerSection(t *testing.T) {
	ctx := context.Background()
	run := domain.AutomationRunID("run-1")
	sessions := automationSectionSessions{
		"auto-w":     {ID: "auto-w", ProjectID: "lado", Kind: domain.KindWorker, AutomationRunID: &run},
		"auto-ro":    {ID: "auto-ro", ProjectID: "lado", Kind: domain.KindWorker, AutomationRunID: &run},
		"auto-plain": {ID: "auto-plain", ProjectID: "plain", Kind: domain.KindWorker, AutomationRunID: &run},
	}
	source := PromptSource{
		Settings: automationSectionSettings{lado: map[domain.ProjectID]bool{"lado": true}},
		Sessions: sessions,
		Policies: automationSectionPolicies{},
		Automations: automationAccesses{access: map[domain.SessionID]domain.LadoAutomationAccess{
			"auto-w": domain.LadoAutomationWorker, "auto-ro": domain.LadoAutomationReadOnly,
		}},
	}
	for id, want := range map[domain.SessionID]string{
		"auto-w": workerAutomationSection, "auto-ro": readOnlyAutomationSection, "auto-plain": "",
	} {
		if got, err := source.WorkerSection(ctx, id); err != nil || got != want {
			t.Fatalf("WorkerSection(%s) = %q, %v; want %q", id, got, err, want)
		}
	}
	failing := source
	failing.Automations = automationAccesses{err: errors.New("disk")}
	if _, err := failing.WorkerSection(ctx, "auto-w"); err == nil {
		t.Fatal("a failed access read gave no error")
	}
}

// The worker automation's section overrides the PR lifecycle, keeps the
// database to queries, names what the hook refuses and how the session ends;
// both sections say a report ends the session.
func TestWorkerAutomationSectionText(t *testing.T) {
	for _, want := range []string{
		workerAutomationHeading,
		"This overrides the worker role above, including its pull request, push and CI lifecycle and its advice to message the orchestrator",
		"do not push, open, update, claim or merge pull requests",
		"do not start or message other sessions",
		"LADO task (issue, plan, approval)",
		"Query databases only",
		"production database change flow (#97)",
		"Do not change files outside this session's working folder and its artifact folder",
		"`ao artifact add <path>`",
		"git push, gh pr create and merge",
		"`ao report --done --note",
		"`ao report --stuck --note",
		"Your report ends this session",
	} {
		if !strings.Contains(workerAutomationSection, want) {
			t.Errorf("the worker section lacks %q", want)
		}
	}
	if !strings.Contains(readOnlyAutomationSection, "Your report ends this session") {
		t.Error("the read-only section does not say a report ends the session")
	}
	if blocks := shellBlocks(workerAutomationSection); len(blocks) != 0 {
		t.Fatalf("the worker section shows command blocks %q", blocks)
	}
}
