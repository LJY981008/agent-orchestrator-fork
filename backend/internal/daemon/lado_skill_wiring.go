package daemon

// LADO fork: the skill read check and the skill notes (issue #236). The
// service reads LADO's store and pinned plans, the repository's skill list
// from the setup service, and creates the upkeep task through the task
// service; the verification loop hands it the evidence files' skills
// sections, the worker watch's tick reads the transcripts, and the API
// serves it (httpd.APIDeps.LadoSkills).

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladowatch"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

var (
	_ ladoskill.Store              = (*sqlite.Store)(nil)
	_ ladoskill.Upkeep             = (*ladotask.Service)(nil)
	_ ladoskill.References         = (*ladosetup.Service)(nil)
	_ ladotask.References          = (*ladosetup.Service)(nil)
	_ ladoverify.SkillReports      = (*ladoskill.Service)(nil)
	_ ladowatch.SkillUse           = (*ladoskill.Service)(nil)
	_ controllers.LadoSkillService = (*ladoskill.Service)(nil)
)

// wireLadoSkills builds the skill service. References is the setup service,
// which lists the repository's skills; upkeep is the task service.
func wireLadoSkills(store *sqlite.Store, blobs *ladoblob.Store, references ladoskill.References, upkeep ladoskill.Upkeep, language ladoskill.Language, log *slog.Logger) *ladoskill.Service {
	return ladoskill.New(ladoskill.Deps{
		Store:      store,
		Plans:      ladoSkillPlans{store: store, blobs: blobs},
		References: references,
		Upkeep:     upkeep,
		Language:   language,
		Log:        log,
	})
}

// ladoSkillPlans reads the plan an approval pinned, as ladoApprovedPlans
// does, but takes a plan without affected paths too: a run with no paths
// still has its steps and their skills.
type ladoSkillPlans struct {
	store ladoPlanRevisions
	blobs *ladoblob.Store
}

func (p ladoSkillPlans) SkillPlan(ctx context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlan, error) {
	rev, ok, err := p.store.LadoPlanRevision(ctx, id)
	if err != nil {
		return domain.LadoPlan{}, errors.Errorf("read plan revision %s: %w", id, err)
	}
	if !ok {
		return domain.LadoPlan{}, errors.Errorf("plan revision %s not found", id)
	}
	content, err := p.blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		return domain.LadoPlan{}, errors.Errorf("read the pinned plan of revision %s: %w", id, err)
	}
	plan, _ := domain.ParseLadoPlan(content, domain.LadoPlanExpectations{})
	return plan, nil
}
