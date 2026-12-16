package ladosetup

// The developer's instructions for AO's reviewer (step 8 plan decision s).
// AO launches its reviewer on a setup of its own, so none of the setup LADO
// delivers to sessions reaches it, and adoption took the instructions out of
// the tool's folder. LADO gives the reviewer the adopted instructions of its
// tool as a section of its system prompt, so it reviews by the conventions
// the worker follows. Settings, hooks, skills, agents, commands and MCP
// servers never reach a reviewer, so its read-only tool policy holds.

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// reviewerInstructionsHeading heads LADO's section of a reviewer's system
// prompt, as it heads the Codex instructions of a session's standing
// instructions.
const reviewerInstructionsHeading = "## User instructions (managed by LADO)"

// reviewerMovedRulesHeading heads the subsection of the instruction blocks a
// repository harness split moved into the worker project's agentRules
// (issue #119). AO gives a worker its project's agentRules but not its
// reviewer, which read the moved files in the repository before.
const reviewerMovedRulesHeading = "### Project working rules (moved from the repository)"

// reviewerInstructionsLead says what the section is for.
const reviewerInstructionsLead = "The developer's own instructions, which LADO manages and the worker follows. " +
	"Review the change by their conventions as well; they do not change your review task or what you may do."

// ReviewerSection returns LADO's section of the system prompt of the reviewer
// on harness that reviews the worker session: the instructions LADO manages
// for the reviewer's tool under reviewerInstructionsHeading, one subsection
// per file. For Claude Code these are the on top-level Markdown files,
// CLAUDE.md first; for Codex the first of AGENTS.override.md and AGENTS.md
// with text, as Codex picks it. A reviewer on the worker's own tool reads the
// versions the worker gets: those its LADO execution's rule snapshot pinned,
// so an edit after the approval never reaches the review. A reviewer on
// another tool reads the current versions that are on for the worker's
// project, since a snapshot pins only the worker's tool. After the files, for
// a reviewer on either tool, comes the subsection of the blocks a repository
// harness split moved into the worker project's agentRules, as the project
// holds them now, whether or not LADO manages any item (issue #119). It is ""
// for a reviewer on any other tool, for a worker the store does not have, and
// when there is neither a file with text (as before an adoption) nor a
// moved block.
func (s *Service) ReviewerSection(ctx context.Context, worker domain.SessionID, harness domain.AgentHarness) (string, error) {
	tool := domain.LadoSetupTool(harness)
	if s.deps.Store == nil || (tool != domain.LadoSetupToolClaudeCode && tool != domain.LadoSetupToolCodex) {
		return "", nil
	}
	if s.deps.Sessions == nil {
		return "", errors.New("LADO setup has no session reader")
	}
	rec, found, err := s.deps.Sessions.GetSession(ctx, worker)
	if err != nil {
		return "", errors.Errorf("read the worker session %s: %w", worker, err)
	}
	if !found {
		return "", nil
	}
	request := ""
	if domain.LadoSetupTool(rec.Harness) == tool {
		request = rec.ClientRequestID
	}
	parts, err := s.reviewerFiles(ctx, tool, rec.ProjectID, request)
	if err != nil {
		return "", err
	}
	moved, err := s.movedAgentRules(ctx, rec.ProjectID)
	if err != nil {
		return "", err
	}
	if moved != "" {
		parts = append(parts, reviewerMovedRulesHeading+"\n\n"+moved)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return reviewerInstructionsHeading + "\n\n" + reviewerInstructionsLead + "\n\n" + strings.Join(parts, "\n\n"), nil
}

// reviewerFiles returns a subsection per instruction file with text that LADO
// manages for the reviewer's tool and the worker gets (ReviewerSection).
func (s *Service) reviewerFiles(ctx context.Context, tool domain.LadoSetupTool, project domain.ProjectID, request string) ([]string, error) {
	items, _, err := s.sessionItems(ctx, tool, project, request)
	if err != nil {
		return nil, err
	}
	files := slices.DeleteFunc(items, func(iv domain.LadoSetupItemWithVersion) bool {
		return iv.Item.Kind != domain.LadoSetupKindInstructions
	})
	if len(files) == 0 {
		return nil, nil
	}
	if s.deps.Blobs == nil {
		return nil, errors.New("LADO setup has no blob store")
	}
	slices.SortFunc(files, func(a, b domain.LadoSetupItemWithVersion) int {
		return cmp.Or(cmp.Compare(instructionRank(tool, a.Item.Name), instructionRank(tool, b.Item.Name)), strings.Compare(a.Item.Name, b.Item.Name))
	})
	var parts []string
	for _, iv := range files {
		data, err := s.deps.Blobs.Get(iv.Version.SHA256, maxBlobBytes)
		if err != nil {
			return nil, errors.Errorf("read %s from its blob: %w", iv.Item.Name, err)
		}
		text := strings.TrimSpace(string(data))
		if text == "" {
			continue
		}
		parts = append(parts, "### "+iv.Item.Name+"\n\n"+text)
		if tool == domain.LadoSetupToolCodex {
			// Codex reads the first file with text only.
			break
		}
	}
	return parts, nil
}

// movedAgentRules returns the repository split blocks in the agentRules of
// a project, markers included and in their order, one blank line apart. It
// is "" without a project, a project reader, the project or a block.
func (s *Service) movedAgentRules(ctx context.Context, project domain.ProjectID) (string, error) {
	if project == "" || s.deps.Projects == nil {
		return "", nil
	}
	projects, err := s.deps.Projects.ListProjects(ctx)
	if err != nil {
		return "", errors.Errorf("list the projects: %w", err)
	}
	i := slices.IndexFunc(projects, func(p domain.ProjectRecord) bool { return domain.ProjectID(p.ID) == project })
	if i < 0 {
		return "", nil
	}
	rules := projects[i].Config.AgentRules
	var blocks []string
	for _, b := range domain.LadoRepoSplitInstructionBlocks(rules) {
		blocks = append(blocks, rules[b.Start:b.End])
	}
	return strings.Join(blocks, "\n\n"), nil
}

// instructionRank orders a tool's instruction files: Claude Code's CLAUDE.md
// before the other top-level files, and Codex's in codexInstructionOrder.
func instructionRank(tool domain.LadoSetupTool, name string) int {
	if tool == domain.LadoSetupToolCodex {
		if i := slices.Index(codexInstructionOrder, name); i >= 0 {
			return i
		}
		return len(codexInstructionOrder)
	}
	if name == "CLAUDE.md" {
		return 0
	}
	return 1
}
