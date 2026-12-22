package ladosetup

// LADO fork: the skills a plan may name (#236). LADO checks a plan's
// "(스킬: <name>)" marks against them and warns about a name the project has
// no skill of. The plan view, the plan critic and the skill-use check ask
// often, so a list is kept for a while instead of calling git each time.

import (
	"context"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// planSkillRefsTTL is how long a project's skill list is kept.
const planSkillRefsTTL = 60 * time.Second

// planSkillRefCache keeps each project's last skill list, with when it was
// read. Errors are never kept.
type planSkillRefCache struct {
	mu      sync.Mutex
	entries map[domain.ProjectID]planSkillRefEntry
}

type planSkillRefEntry struct {
	refs  []domain.LadoSkillRef
	known bool
	at    time.Time
}

func (c *planSkillRefCache) get(id domain.ProjectID, now time.Time) (planSkillRefEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[id]
	if !ok || now.Before(e.at) || now.Sub(e.at) >= planSkillRefsTTL {
		return planSkillRefEntry{}, false
	}
	return e, true
}

func (c *planSkillRefCache) put(id domain.ProjectID, e planSkillRefEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[domain.ProjectID]planSkillRefEntry{}
	}
	// Entries of other projects that went stale go, so the map stays as
	// large as the projects asked about within a minute.
	for other, old := range c.entries {
		if e.at.Sub(old.at) >= planSkillRefsTTL {
			delete(c.entries, other)
		}
	}
	c.entries[id] = e
}

// PlanSkillRefs lists the skills the project's repository tracks, both
// tools' copies, sorted by path. known is false for a project LADO lists no
// references of: unknown, archived, a scratch or a workspace project. A
// project without skills is known with an empty list, so every name a plan
// gives it is unknown. A result is kept for a minute per project; an error is
// not kept. The git call takes at most referencesGitTimeout, and less when
// ctx ends sooner.
func (s *Service) PlanSkillRefs(ctx context.Context, projectID domain.ProjectID) (refs []domain.LadoSkillRef, known bool, err error) {
	if e, ok := s.skillRefs.get(projectID, s.deps.Clock()); ok {
		return copySkillRefs(e.refs), e.known, nil
	}
	all, known, err := s.projectReferences(ctx, projectID)
	if err != nil {
		return nil, false, err
	}
	refs = []domain.LadoSkillRef{}
	for _, ref := range all {
		if ref.Kind == domain.LadoSetupKindSkill {
			refs = append(refs, domain.LadoSkillRef{Name: ref.Name, Path: ref.Path})
		}
	}
	if !known {
		refs = nil
	}
	s.skillRefs.put(projectID, planSkillRefEntry{refs: refs, known: known, at: s.deps.Clock()})
	return copySkillRefs(refs), known, nil
}

// copySkillRefs copies a kept list, so a caller cannot change it; nil stays
// nil and an empty list stays empty.
func copySkillRefs(refs []domain.LadoSkillRef) []domain.LadoSkillRef {
	if refs == nil {
		return nil
	}
	return append([]domain.LadoSkillRef{}, refs...)
}
