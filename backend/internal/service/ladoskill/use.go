package ladoskill

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// SkillUse returns the skill use of every session of the plan approval the
// session's execution ran for, oldest first, so the integration session's
// view shows its parts too. A session whose steps name no skill and that
// reported no extra one is left out; a session that is not an execution and
// a workspace project have none. The reads are the stored ones: the skill
// list is not read again, so a skill deleted after its read still shows it.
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
	if _, known, err := s.deps.References.PlanSkillRefs(ctx, task.ProjectID); err != nil {
		// The list decides only whether the project is a workspace; the
		// stored reads are shown without it.
		s.deps.Log.Debug("LADO could not list the project's skills for the skill use view", "project", task.ProjectID, "err", err)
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
		use, ok, err := s.sessionUse(ctx, e)
		if err != nil {
			return domain.LadoSkillUseView{}, err
		}
		if ok {
			view.Sessions = append(view.Sessions, use)
		}
	}
	return view, nil
}

func (s *Service) sessionUse(ctx context.Context, exec domain.LadoExecution) (domain.LadoSkillUseSession, bool, error) {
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
		record := byName[name]
		skill := domain.LadoSkillUse{Name: name, State: domain.LadoSkillStateOf(record, scans)}
		if skill.State == domain.LadoSkillRead {
			skill.Path, skill.How, skill.ReadAt = record.SkillPath, record.How, record.ReadAt
		}
		use.Skills = append(use.Skills, skill)
	}
	for _, name := range extra {
		use.Extra = append(use.Extra, domain.LadoSkillUseExtra{Name: name, State: domain.LadoSkillStateOf(byName[name], scans)})
	}
	return use, true, nil
}
