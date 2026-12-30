package daemon

// LADO fork: wiring of the feature status (issue #278). The service reads the
// store, the knowledge garden's settings and the Ask list; it writes nothing.

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladofeatures"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladonotify"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ ladofeatures.Store              = (*sqlite.Store)(nil)
	_ ladofeatures.Garden             = (*ladoknowledge.Service)(nil)
	_ controllers.LadoFeaturesService = (*ladofeatures.Service)(nil)
	_ ladonotify.Waiting              = ladoFeatureWaiting{}
)

// wireLadoFeatures builds the feature status. A nil knowledge or asks makes
// only that feature unknown.
func wireLadoFeatures(store *sqlite.Store, knowledge *ladoknowledge.Service, asks *ladoask.Service, log *slog.Logger) *ladofeatures.Service {
	deps := ladofeatures.Deps{Store: store, Log: log}
	if knowledge != nil {
		deps.Garden = knowledge
	}
	if asks != nil {
		deps.Asks = ladoFeatureAsks{asks: asks}
	}
	return ladofeatures.New(deps)
}

// ladoFeatureAsks counts the Ask list's questions that wait for the
// developer's answer, blocking or not.
type ladoFeatureAsks struct {
	asks *ladoask.Service
}

func (a ladoFeatureAsks) OpenAsks(ctx context.Context, projectID domain.ProjectID) (int, error) {
	v, err := a.asks.List(ctx, projectID)
	if err != nil {
		return 0, err
	}
	return len(v.Open) + len(v.Gone) + len(v.NonBlocking), nil
}

// ladoFeatureProjects lists the projects in LADO mode.
type ladoFeatureProjects interface {
	ListLadoModeProjectIDs(ctx context.Context) ([]domain.ProjectID, error)
}

// ladoFeatureWaiting reads the waiting and material notices' facts from the
// feature status: the projects in LADO mode, their proposals waiting for
// approval, a global retirement proposal counted in every project, and the
// material of each feature that is off.
type ladoFeatureWaiting struct {
	features *ladofeatures.Service
	projects ladoFeatureProjects
}

func (w ladoFeatureWaiting) Projects(ctx context.Context) ([]domain.ProjectID, error) {
	return w.projects.ListLadoModeProjectIDs(ctx)
}

func (w ladoFeatureWaiting) WaitingFacts(ctx context.Context, projectID domain.ProjectID) (ladonotify.WaitingFacts, error) {
	status, err := w.features.Features(ctx, projectID)
	if err != nil {
		return ladonotify.WaitingFacts{}, err
	}
	facts := ladonotify.WaitingFacts{Material: map[string]int{}}
	for _, f := range status.Features {
		switch f.ID {
		case "rule_proposals":
			facts.RuleProposals, facts.RetireProposals = f.Waiting-f.Retire, f.Retire
		case "skill_proposals":
			facts.SkillProposals = f.Waiting
		}
		if f.State == ladofeatures.StateOff && f.Material > 0 {
			facts.Material[f.ID] = f.Material
		}
	}
	return facts, nil
}
