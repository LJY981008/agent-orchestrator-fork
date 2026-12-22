package sessionmanager

import (
	"context"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// LADO fork (issue #187): a LADO worker's first context. buildSystemPrompt
// assembles AO's standing instructions as before; ladoTrimWorkerPrompt then
// takes out, by their "## " headings, the sections a LADO worker of that role
// never uses. The sections are cut after assembly, not in the upstream
// functions that write them, so an upstream sync keeps those functions as they
// are. A heading upstream renames is no longer cut; lado_worker_prompt_test.go
// checks every heading below still appears in an assembled prompt.

// ladoReadOnlyDroppedSections are the sections a read-only LADO worker (plan
// designer and critic, gardener, judge, part reviewer) does not get. It has no
// task to deliver as a PR, commits and pushes nothing, starts no container and
// messages no session; its LADO section states those limits itself. The Git
// section is "## Git" for a project without a remote.
var ladoReadOnlyDroppedSections = []string{
	"## Task Source",
	"## Git and PRs/MRs",
	"## Git",
	"## Orchestrator Agent Coordination",
	"## Native Review",
	"## Docker Containers",
	"## Publishing Scope",
	"## Orchestrator Attribution",
}

// ladoSubagentsHeading heads AO's advice to split work off into subagents. A
// LADO worker gets ladoSubagentsSection in its place: LADO refuses a subagent
// session in a LADO project (service/ladogate/subagent.go), and the plan's
// work, permissions and record belong to the worker's own session. The
// project's own agents are the exception ladotask's references section names.
const (
	ladoSubagentsHeading = "## Subagents"
	ladoSubagentsSection = ladoSubagentsHeading + `

Do the work yourself in this session. Do not use the agent runtime's built-in subagent or task-delegation tools, and do not start Orchestrator subagents (` + "`subagent_start`, `ao subagent start`" + `): a LADO project refuses them.`
)

// ladoPanelSections are the Browser and Device panel guides. An execution
// worker gets one line naming the guide files instead, since it needs them
// only for frontend or device work and the files hold the full text; a
// read-only worker does not get them.
var ladoPanelSections = []string{
	"## Orchestrator desktop Browser panel",
	"## Remote Browser panel",
	"## AO Device panel",
}

// ladoChatPagesSection asks the agent to render pages in chat. No LADO worker
// gets it: its output is a PR, a plan or a report, and nobody watches its chat
// for renders.
const ladoChatPagesSection = "## Showing pages in chat"

// ladoWorkerPromptRole is the context role whose prompt ladoTrimWorkerPrompt
// cuts: the role of a worker LADO started, and "" for any other session (an
// orchestrator, a person's or an automation's worker, or a session whose
// record cannot be read), whose prompt stays as AO assembled it.
func (m *Manager) ladoWorkerPromptRole(ctx context.Context, kind domain.SessionKind, sessionID domain.SessionID) domain.LadoWorkerContextRole {
	if kind != domain.KindWorker || sessionID == "" || m.store == nil {
		return ""
	}
	rec, err := m.getRecord(ctx, sessionID)
	if err != nil {
		return ""
	}
	role, _ := domain.LadoWorkerContextRoleOf(rec.ClientRequestID)
	return role
}

// ladoTrimWorkerPrompt cuts the sections role does not use from an assembled
// system prompt. A section runs from its "## " heading line to the line before
// the next "## " heading outside a code fence. With role "" the text comes
// back unchanged.
func ladoTrimWorkerPrompt(text string, role domain.LadoWorkerContextRole) string {
	if role != domain.LadoWorkerContextReadOnly && role != domain.LadoWorkerContextExecution {
		return text
	}
	body := strings.TrimRight(text, "\n")
	var out strings.Builder
	for _, chunk := range promptSections(body) {
		out.WriteString(ladoTrimSection(chunk, role))
	}
	return strings.TrimRight(out.String(), "\n") + text[len(body):]
}

// ladoTrimSection is what is left of one section for role: the section, one
// line in its place, or nothing.
func ladoTrimSection(chunk string, role domain.LadoWorkerContextRole) string {
	heading, _, _ := strings.Cut(chunk, "\n")
	heading = strings.TrimRight(heading, " \t\r")
	switch {
	case heading == ladoChatPagesSection:
		return ""
	case heading == ladoSubagentsHeading:
		return ladoSubagentsSection + chunk[len(strings.TrimRight(chunk, "\n")):]
	case role == domain.LadoWorkerContextReadOnly && (slices.Contains(ladoReadOnlyDroppedSections, heading) || slices.Contains(ladoPanelSections, heading)):
		return ""
	case role == domain.LadoWorkerContextExecution && slices.Contains(ladoPanelSections, heading):
		return ladoPanelPointer(heading, chunk)
	}
	return chunk
}

// ladoPanelPointer replaces a panel guide with one line naming the guide files
// it points at (relative names that the kept "## Using the ao CLI" section
// places). A guide that names no file stays whole rather than leaving a
// pointer to nothing.
func ladoPanelPointer(heading, chunk string) string {
	files := promptGuideFiles(chunk)
	if len(files) == 0 {
		return chunk
	}
	work := "frontend work (previewing an app, inspecting or driving a page)"
	if heading == "## AO Device panel" {
		work = "mobile app work on a simulator or emulator"
	}
	trailing := chunk[len(strings.TrimRight(chunk, "\n")):]
	return heading + "\n\nFor " + work + ", read " + strings.Join(files, " and ") + " first; they hold the full rules." + trailing
}

// promptGuideFiles lists, in order and once each, the `...md` file paths a
// section quotes.
func promptGuideFiles(chunk string) []string {
	var files []string
	parts := strings.Split(chunk, "`")
	for i := 1; i < len(parts); i += 2 {
		quoted := "`" + parts[i] + "`"
		if strings.HasSuffix(parts[i], ".md") && !strings.ContainsAny(parts[i], " *") && !slices.Contains(files, quoted) {
			files = append(files, quoted)
		}
	}
	return files
}

// promptSections splits text before each "## " heading line that is not
// inside a ``` code fence. The first piece is whatever comes before the first
// heading; joining the pieces gives text back.
func promptSections(text string) []string {
	var sections []string
	var current strings.Builder
	fenced := false
	for _, line := range strings.SplitAfter(text, "\n") {
		if strings.HasPrefix(line, "```") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(line, "## ") && current.Len() > 0 {
			sections = append(sections, current.String())
			current.Reset()
		}
		current.WriteString(line)
	}
	if current.Len() > 0 {
		sections = append(sections, current.String())
	}
	return sections
}
