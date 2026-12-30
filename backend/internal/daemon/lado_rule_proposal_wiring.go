package daemon

// LADO fork: wiring of the rule change proposals (issue #125, HAR-006,
// docs/LJY-PRD/adr/0020-rule-change-proposals.md): a periodic run that turns
// review comments and verification failures repeating across tasks into
// proposals the developer approves into rules.

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladolanguage"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproposal"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoRuleProposalService = (*ladoproposal.Service)(nil)
	_ ladoproposal.Store                  = (*sqlite.Store)(nil)
	_ ladoproposal.Rules                  = (*ladopolicy.Service)(nil)
	_ ladoproposal.Runner                 = (*sessionmanager.Manager)(nil)
	_ ladoproposal.StageAgents            = (*ladotask.Service)(nil)
	_ ladoproposal.Tasks                  = (*ladotask.Service)(nil)
	_ ladoproposal.Notices                = (*sqlite.Store)(nil)
)

// errLadoRuleProposalNoRunner means the session manager the daemon built
// cannot make a background call, so a run fails instead of calling nothing.
var errLadoRuleProposalNoRunner = errors.New("the session manager cannot make a background call")

// ladoRuleProposalRunnerMissing stands in for a session manager without
// background calls: every call fails.
type ladoRuleProposalRunnerMissing struct{}

func (ladoRuleProposalRunnerMissing) RunLadoBackgroundTask(context.Context, domain.AgentHarness, string, domain.ProjectID, string, string) (string, error) {
	return "", errLadoRuleProposalNoRunner
}

// ladoPitfallTitles returns the titles of a project's knowledge pitfalls, the
// context a draft reads; a project whose folder belongs to another repository
// has none.
func ladoPitfallTitles(knowledge ladoKnowledgeIndex) func(context.Context, domain.ProjectID) ([]string, error) {
	if knowledge == nil {
		return nil
	}
	return func(ctx context.Context, projectID domain.ProjectID) ([]string, error) {
		index, err := knowledge.Index(ctx, projectID)
		if err != nil {
			return nil, err
		}
		var titles []string
		for _, note := range index.Notes {
			if note.Kind == domain.LadoKnowledgePitfall && note.Title != "" {
				titles = append(titles, note.Title)
			}
		}
		return titles, nil
	}
}

// wireLadoRuleProposals builds the rule proposal service. sessions is the
// session manager the daemon built; tasks also files an approved issue
// proposal's issue when it is a task service. The daemon starts the loop
// with Start once workers may spawn and calls Wait after the loop's context
// ended and before the store closes.
func wireLadoRuleProposals(store *sqlite.Store, rules *ladopolicy.Service, sessions any, tasks ladoproposal.StageAgents, knowledge ladoKnowledgeIndex, language ladolanguage.File, log *slog.Logger) *ladoproposal.Service {
	runner, ok := sessions.(ladoproposal.Runner)
	if !ok {
		log.Warn("lado rule proposals: the session manager cannot make a background call; every run fails")
		runner = ladoRuleProposalRunnerMissing{}
	}
	deps := ladoproposal.Deps{
		Store:    store,
		Rules:    rules,
		Runner:   runner,
		Agent:    tasks,
		Projects: store.ListLadoModeProjectIDs,
		Pitfalls: ladoPitfallTitles(knowledge),
		Language: language.ResponseLanguage,
		Notices:  store,
		Log:      log,
	}
	if filer, ok := tasks.(*ladotask.Service); ok && filer != nil {
		deps.Tasks = filer
	}
	return ladoproposal.New(deps)
}
