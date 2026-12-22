package daemon

// LADO fork: wiring of the skill proposals (issue #237, a follow-up of #236,
// docs/LJY-PRD/adr/0028-skill-proposals.md). A periodic run per project
// groups the merged tasks by the folders their plans changed, the skill notes
// workers reported (#236) and the knowledge notes by the files they rely on,
// and asks the plan stage's agent, without tools, for skills to make or fix.
// Approving one files an issue through the task service and requests its
// plan; nothing happens in the repository before that.

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskillproposal"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ controllers.LadoSkillProposalService = (*ladoskillproposal.Service)(nil)
	_ ladoskillproposal.Store              = (*sqlite.Store)(nil)
	_ ladoskillproposal.Runner             = (*sessionmanager.Manager)(nil)
	_ ladoskillproposal.Agent              = (*ladotask.Service)(nil)
	_ ladoskillproposal.Plans              = ladoSkillPlans{}
	_ ladoskillproposal.Skills             = (*ladosetup.Service)(nil)
	_ ladoskillproposal.Knowledge          = (*ladoknowledge.Service)(nil)
	_ ladoskillproposal.Notes              = (*ladoskill.Service)(nil)
	_ ladoskillproposal.Tasks              = (*ladotask.Service)(nil)
)

// errLadoSkillProposalNoRunner means the session manager the daemon built
// cannot make a background call, so a run fails instead of calling nothing.
var errLadoSkillProposalNoRunner = errors.New("the session manager cannot make a background call")

// ladoSkillProposalRunnerMissing stands in for a session manager without
// background calls: every call fails.
type ladoSkillProposalRunnerMissing struct{}

func (ladoSkillProposalRunnerMissing) RunLadoBackgroundTask(context.Context, domain.AgentHarness, string, domain.ProjectID, string, string) (string, error) {
	return "", errLadoSkillProposalNoRunner
}

// ladoSkillProposalDeps are the services the skill proposals read and act
// through.
type ladoSkillProposalDeps struct {
	// sessions is the session manager the daemon built; a run's model call
	// goes through its background task.
	sessions any
	// tasks gives the plan stage's agent, files the issue and requests the
	// plan.
	tasks *ladotask.Service
	// setup lists the repository's skills.
	setup *ladosetup.Service
	// knowledge lists the knowledge notes with their sources.
	knowledge *ladoknowledge.Service
	// notes assigns a proposal's skill notes to its task under the upkeep
	// lock.
	notes *ladoskill.Service
	// blobs holds the pinned plans whose affected paths group the tasks.
	blobs *ladoblob.Store
	// language is the developer's response language.
	language ladoskillproposal.Language
}

// wireLadoSkillProposals builds the skill proposal service. The daemon
// starts its loop with Start once workers may spawn and calls Wait after the
// loop's context ended and before the store closes.
func wireLadoSkillProposals(store *sqlite.Store, deps ladoSkillProposalDeps, log *slog.Logger) *ladoskillproposal.Service {
	runner, ok := deps.sessions.(ladoskillproposal.Runner)
	if !ok {
		log.Warn("lado skill proposals: the session manager cannot make a background call; every run fails")
		runner = ladoSkillProposalRunnerMissing{}
	}
	return ladoskillproposal.New(ladoskillproposal.Deps{
		Store:     store,
		Runner:    runner,
		Agent:     deps.tasks,
		Plans:     ladoSkillPlans{store: store, blobs: deps.blobs},
		Skills:    deps.setup,
		Knowledge: deps.knowledge,
		Notes:     deps.notes,
		Tasks:     deps.tasks,
		Language:  deps.language,
		Log:       log,
	})
}
