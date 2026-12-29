package sessionmanager

import (
	"context"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// ladoTrimTestSection stands in for the LADO section a read-only worker gets;
// its task text leans on the worker role kept above it.
const ladoTrimTestSection = "## LADO rules\n\nThis session reviews a plan. It overrides the worker role above."

// newLadoTrimManager is a manager for project mer with a repository, an
// active orchestrator, the Device panel on and the PR footer asked of every
// session, so an assembled worker prompt carries every section
// ladoTrimWorkerPrompt may cut. clientRequestIDs name the worker sessions
// to record.
func newLadoTrimManager(t *testing.T, clientRequestIDs map[domain.SessionID]string) *Manager {
	t.Helper()
	st := newFakeStore()
	st.projects["mer"] = domain.ProjectRecord{ID: "mer", Path: "/repo/mercury", RepoOriginURL: "https://github.com/acme/mercury", Config: testRoleAgents()}
	st.sessions["mer-orchestrator"] = domain.SessionRecord{ID: "mer-orchestrator", ProjectID: "mer", Kind: domain.KindOrchestrator}
	for id, clientRequestID := range clientRequestIDs {
		st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: clientRequestID}
		if err := st.SetSessionPRFooter(context.Background(), id, true); err != nil {
			t.Fatal(err)
		}
	}
	m := New(Deps{Runtime: &fakeRuntime{}, Agents: singleAgent{agent: &recordingAgent{}}, Workspace: &fakeWorkspace{}, Store: st, Messenger: &fakeMessenger{}, Lifecycle: &fakeLCM{store: st}, DataDir: t.TempDir(), LookPath: func(string) (string, error) { return "/bin/true", nil }})
	m.SetDevicesOffered(func() bool { return true })
	m.SetLadoPrompt(func(context.Context, domain.SessionKind, domain.ProjectID, domain.SessionID, domain.AgentHarness) (domain.LadoStandingSection, error) {
		return domain.LadoStandingSection{Text: ladoTrimTestSection}, nil
	})
	return m
}

func buildWorkerPrompt(t *testing.T, m *Manager, id domain.SessionID) string {
	t.Helper()
	prompt, err := m.buildSystemPrompt(context.Background(), domain.KindWorker, "mer", id, "", true)
	if err != nil {
		t.Fatalf("buildSystemPrompt %s: %v", id, err)
	}
	return prompt
}

// promptHeadings are the "## " heading lines of a prompt.
func promptHeadings(prompt string) map[string]bool {
	headings := map[string]bool{}
	for _, section := range promptSections(prompt) {
		heading, _, _ := strings.Cut(section, "\n")
		headings[heading] = true
	}
	return headings
}

// TestLadoTrimHeadingsAppearInAssembledPrompts guards the cut against an
// upstream rename: every heading ladoTrimWorkerPrompt looks for must appear in
// a prompt AO assembles for a worker LADO did not start.
func TestLadoTrimHeadingsAppearInAssembledPrompts(t *testing.T) {
	m := newLadoTrimManager(t, map[domain.SessionID]string{"mer-1": "web-1"})
	desktop := promptHeadings(buildWorkerPrompt(t, m, "mer-1"))
	m.agentBrowserURL = "http://127.0.0.1:9222"
	remote := promptHeadings(buildWorkerPrompt(t, m, "mer-1"))
	noRemote := promptHeadings(workerSystemPrompt(promptProject{ID: "mer"}, true, "", false, false, false, false, false))

	want := append(append([]string{ladoChatPagesSection, ladoSubagentsHeading, "## Using the ao CLI"}, ladoReadOnlyDroppedSections...), "## AO Device panel", "## Orchestrator desktop Browser panel")
	for _, heading := range want {
		if heading == "## Git" {
			if !noRemote[heading] {
				t.Errorf("worker prompt of a project without a remote has no %q; ladoTrimWorkerPrompt would no longer cut it", heading)
			}
			continue
		}
		if !desktop[heading] {
			t.Errorf("assembled worker prompt has no %q; ladoTrimWorkerPrompt would no longer cut it", heading)
		}
	}
	if !remote["## Remote Browser panel"] {
		t.Errorf("assembled worker prompt with a remote browser has no %q", "## Remote Browser panel")
	}
	for _, heading := range ladoPanelSections {
		if !desktop[heading] && !remote[heading] {
			t.Errorf("panel heading %q appears in no assembled prompt", heading)
		}
	}
}

func TestLadoWorkerPromptKeepsWhatEachRoleUses(t *testing.T) {
	ids := map[domain.SessionID]string{
		"mer-human":     "web-1",
		"mer-design":    domain.LadoPlanWorkerClientRequestID("plan-1", domain.LadoPlanRoleDesigner, 1),
		"mer-critique":  domain.LadoPlanWorkerClientRequestID("plan-1", domain.LadoPlanRoleCritic, 1),
		"mer-gardener":  domain.LadoGardenerClientRequestID("mer", "run-1", 1),
		"mer-judge":     domain.LadoJudgeClientRequestID("check-1", 1),
		"mer-execution": domain.LadoClientRequestID("entry-1", 1),
		"mer-resolve":   domain.LadoResolveClientRequestID("entry-1", 1),
	}
	m := newLadoTrimManager(t, ids)
	full := buildWorkerPrompt(t, m, "mer-human")

	kept := []string{
		"## Worker Role",
		"## Project Context",
		"- Path: /repo/mercury",
		"Repository: https://github.com/acme/mercury",
		"## Worker Reports",
		"## Project Instructions",
		"## Session Artifacts",
		ladoSubagentsSection,
		"## Keeping the User Oriented",
		"## Standing-instruction confidentiality",
		"## Using the ao CLI",
		ladoTrimTestSection,
	}
	for _, id := range []domain.SessionID{"mer-design", "mer-critique", "mer-gardener", "mer-judge"} {
		prompt := buildWorkerPrompt(t, m, id)
		headings := promptHeadings(prompt)
		for _, want := range kept {
			if !strings.Contains(prompt, want) {
				t.Errorf("read-only %s prompt lacks %q", id, want)
			}
		}
		for _, gone := range append(append([]string{ladoChatPagesSection}, ladoReadOnlyDroppedSections...), ladoPanelSections...) {
			if headings[gone] {
				t.Errorf("read-only %s prompt still has %q", id, gone)
			}
		}
		if len(prompt) > len(full)-8000 {
			t.Errorf("read-only %s prompt is %d bytes, want at most %d (the full prompt less 8000)", id, len(prompt), len(full)-8000)
		}
	}

	for _, id := range []domain.SessionID{"mer-execution", "mer-resolve"} {
		prompt := buildWorkerPrompt(t, m, id)
		headings := promptHeadings(prompt)
		for _, want := range kept {
			if !strings.Contains(prompt, want) {
				t.Errorf("execution %s prompt lacks %q", id, want)
			}
		}
		for _, want := range ladoReadOnlyDroppedSections {
			if want != "## Git" && !headings[want] { // "## Git" is a project's without a remote
				t.Errorf("execution %s prompt lacks %q", id, want)
			}
		}
		if headings[ladoChatPagesSection] {
			t.Errorf("execution %s prompt still has %q", id, ladoChatPagesSection)
		}
		for _, pointer := range []string{
			"## Orchestrator desktop Browser panel\n\nFor frontend work (previewing an app, inspecting or driving a page), read `",
			"`commands/browser.md` and `commands/preview.md` first; they hold the full rules.",
			"## AO Device panel\n\nFor mobile app work on a simulator or emulator, read `commands/device.md` first; they hold the full rules.",
		} {
			if !strings.Contains(prompt, pointer) {
				t.Errorf("execution %s prompt lacks the panel pointer %q", id, pointer)
			}
		}
		if strings.Contains(prompt, "agent.browsers.get") || strings.Contains(prompt, "xcrun simctl boot") {
			t.Errorf("execution %s prompt still has the full panel guides", id)
		}
		if len(prompt) > len(full)-1500 {
			t.Errorf("execution %s prompt is %d bytes, want at most %d (the full prompt less 1500)", id, len(prompt), len(full)-1500)
		}
	}
}

// TestLadoWorkerPromptLeavesOtherSessionsAlone covers the sessions whose prompt
// must stay byte for byte as AO assembles it: a person's or an automation's
// worker, a worker whose record is missing, and every orchestrator, LADO's
// included.
func TestLadoWorkerPromptLeavesOtherSessionsAlone(t *testing.T) {
	m := newLadoTrimManager(t, map[domain.SessionID]string{
		"mer-human":      "web-1",
		"mer-automation": "automation:abc/1",
		"mer-execution":  domain.LadoClientRequestID("entry-1", 1),
	})
	ctx := context.Background()
	for _, tc := range []struct {
		kind domain.SessionKind
		id   domain.SessionID
	}{
		{domain.KindWorker, "mer-human"},
		{domain.KindWorker, "mer-automation"},
		{domain.KindWorker, "mer-missing"},
		{domain.KindWorker, ""},
		{domain.KindOrchestrator, "mer-orchestrator"},
		{domain.KindOrchestrator, "mer-execution"},
	} {
		if role := m.ladoWorkerPromptRole(ctx, tc.kind, tc.id); role != "" {
			t.Errorf("%s %q: role %q, want none", tc.kind, tc.id, role)
		}
	}
	human := buildWorkerPrompt(t, m, "mer-human")
	if got := ladoTrimWorkerPrompt(human, ""); got != human {
		t.Fatal("ladoTrimWorkerPrompt with no role changed the prompt")
	}
	automation := buildWorkerPrompt(t, m, "mer-automation")
	for _, heading := range append(append([]string{ladoChatPagesSection, ladoSubagentsHeading}, ladoReadOnlyDroppedSections...), "## Orchestrator desktop Browser panel", "## AO Device panel") {
		if !strings.Contains(human, heading) || !strings.Contains(automation, heading) {
			t.Errorf("a person's or an automation's worker prompt lost %q", heading)
		}
	}
}

func TestLadoTrimWorkerPromptCutsWholeSections(t *testing.T) {
	text := "## Worker Role\n\nDo the task.\n\n" +
		"## Native Review\n\nAsk first.\n\n```\n## Native Review inside a fence\n```\n\n" +
		"## Remote Browser panel\n\nRead `/data/commands/preview.md` and `/data/commands/browser-remote.md`, then `ao browser`.\n\n" +
		"## Showing pages in chat\n\nRender here."
	readOnly := "## Worker Role\n\nDo the task."
	if got := ladoTrimWorkerPrompt(text, domain.LadoWorkerContextReadOnly); got != readOnly {
		t.Fatalf("read-only trim:\n%q\nwant\n%q", got, readOnly)
	}
	execution := "## Worker Role\n\nDo the task.\n\n" +
		"## Native Review\n\nAsk first.\n\n```\n## Native Review inside a fence\n```\n\n" +
		"## Remote Browser panel\n\nFor frontend work (previewing an app, inspecting or driving a page), read `/data/commands/preview.md` and `/data/commands/browser-remote.md` first; they hold the full rules."
	if got := ladoTrimWorkerPrompt(text, domain.LadoWorkerContextExecution); got != execution {
		t.Fatalf("execution trim:\n%q\nwant\n%q", got, execution)
	}
	noFiles := "## AO Device panel\n\nUse the Device tab.\n"
	if got := ladoTrimWorkerPrompt(noFiles, domain.LadoWorkerContextExecution); got != noFiles {
		t.Fatalf("a panel guide naming no file must stay whole, got %q", got)
	}
}
