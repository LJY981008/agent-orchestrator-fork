package ladoskill

import (
	"context"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// SkillUse returns the skill use of every session of the plan approval the
// session's execution ran for, oldest first, so the integration session's
// view shows its parts too. A session whose steps name no skill and that
// reported no extra one is left out; a session that is not an execution and
// a project without a skill list have none. The reads are the stored ones;
// the skill list only finds a name's record and repository (resolveName),
// so a skill deleted after its read still shows it.
func (s *Service) SkillUse(ctx context.Context, session domain.SessionID) (domain.LadoSkillUseView, error) {
	view := domain.LadoSkillUseView{Sessions: []domain.LadoSkillUseSession{}}
	exec, ok, err := s.deps.Store.LadoExecution(ctx, session)
	if err != nil || !ok {
		return view, err
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, exec.TaskID)
	if err != nil || !ok {
		return view, err
	}
	list, known, err := s.deps.References.SkillList(ctx, task.ProjectID)
	if err != nil {
		// The stored reads are shown without it, found by the written name.
		s.deps.Log.Debug("LADO could not list the project's skills for the skill use view", "project", task.ProjectID, "err", err)
		list = domain.LadoSkillList{}
	} else if !known {
		return view, nil
	}
	siblings := []domain.LadoExecution{exec}
	if exec.QueueEntryID != "" {
		execs, err := s.deps.Store.LadoExecutionsForEntry(ctx, exec.QueueEntryID)
		if err != nil {
			return view, err
		}
		siblings = siblings[:0]
		for _, e := range execs {
			if e.PlanApprovalID == exec.PlanApprovalID {
				siblings = append(siblings, e)
			}
		}
	}
	for _, e := range siblings {
		use, ok, err := s.sessionUse(ctx, e, list)
		if err != nil {
			return domain.LadoSkillUseView{}, err
		}
		if ok {
			view.Sessions = append(view.Sessions, use)
		}
	}
	return view, nil
}

func (s *Service) sessionUse(ctx context.Context, exec domain.LadoExecution, list domain.LadoSkillList) (domain.LadoSkillUseSession, bool, error) {
	plan, err := s.plan(ctx, exec.PlanRevisionID)
	if err != nil {
		return domain.LadoSkillUseSession{}, false, errors.Errorf("read the plan of session %s: %w", exec.SessionID, err)
	}
	notes, err := s.deps.Store.LadoSkillNotesOfSession(ctx, exec.SessionID)
	if err != nil {
		return domain.LadoSkillUseSession{}, false, err
	}
	named, extra := sessionSkills(plan, exec, notes)
	if len(named)+len(extra) == 0 {
		return domain.LadoSkillUseSession{}, false, nil
	}
	reads, err := s.deps.Store.LadoSkillReads(ctx, exec.SessionID)
	if err != nil {
		return domain.LadoSkillUseSession{}, false, err
	}
	scans, err := s.deps.Store.LadoSkillScans(ctx, exec.SessionID)
	if err != nil {
		return domain.LadoSkillUseSession{}, false, err
	}
	byName := map[string]*domain.LadoSkillReadRecord{}
	for i := range reads {
		byName[reads[i].Skill] = &reads[i]
	}
	// find is the record of a name and the name's repository.
	find := func(name string) (*domain.LadoSkillReadRecord, string) {
		n := resolveName(name, list)
		record := byName[n.key]
		if record == nil {
			record = byName[name]
		}
		if record == nil {
			// Without the list a workspace's "<repository>/<name>" record
			// is still the name's when it is the only one.
			for i := range reads {
				if strings.HasSuffix(reads[i].Skill, "/"+name) {
					if record != nil {
						record = nil
						break
					}
					record = &reads[i]
				}
			}
		}
		repo := n.repo
		if list.Workspace && record != nil && record.SkillPath != "" && !record.ReadAt.IsZero() {
			repo = pathRepo(record.SkillPath, list.Repos)
		}
		return record, repo
	}
	use := domain.LadoSkillUseSession{
		SessionID: exec.SessionID,
		Role:      exec.Role,
		PartID:    exec.PartID,
		Skills:    make([]domain.LadoSkillUse, 0, len(named)),
		Extra:     make([]domain.LadoSkillUseExtra, 0, len(extra)),
	}
	for _, scan := range scans {
		if scan.ScannedAt.After(use.ScannedAt) {
			use.ScannedAt = scan.ScannedAt
		}
		if use.Problem == "" {
			use.Problem = scan.Problem
		}
	}
	for _, name := range named {
		record, repo := find(name)
		skill := domain.LadoSkillUse{Name: name, Repo: repo, State: domain.LadoSkillStateOf(record, scans)}
		if skill.State == domain.LadoSkillRead {
			skill.Path, skill.How, skill.ReadAt = record.SkillPath, record.How, record.ReadAt
		}
		use.Skills = append(use.Skills, skill)
	}
	for _, name := range extra {
		record, repo := find(name)
		use.Extra = append(use.Extra, domain.LadoSkillUseExtra{Name: name, Repo: repo, State: domain.LadoSkillStateOf(record, scans)})
	}
	return use, true, nil
}
