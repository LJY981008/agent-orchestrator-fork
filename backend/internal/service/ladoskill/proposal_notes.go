package ladoskill

// LADO fork: the skill proposals' notes (#237). An approved skill proposal
// creates its task for the skill notes it was built from and assigns them to
// that task, like the upkeep task does, under the same project lock and the
// same "one upkeep task at a time" rule (ADR 0027), kept for each repository
// of a workspace (#239), so a proposal and the upkeep card never give the
// same note to two tasks.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ErrNotesChanged is CreateFromNotes's error when one of the notes is no
// longer open: assigned to a task, done, dismissed, dropped or gone; or when
// the notes are of more than one repository of a workspace (#239).
var ErrNotesChanged = errors.New("the LADO skill notes changed")

// CreateFromNotes creates a task for the project's notes ids with create and
// assigns them to it, under the project's lock. ids must not be empty. When
// one of ids is not an open note of the project, or they are of different
// repositories, it is ErrNotesChanged; while an upkeep task holds any note
// of the first note's repository it is domain.ErrLadoSkillUpkeepOpen,
// checked first. Neither calls create. When create returns a task with an error (the issue may exist while the task stays
// pending), the notes are still assigned to it, so retrying creates no second
// issue, and the task and the error are returned. A note that changed while
// create ran (the developer dismissed it) stays as it is: the task exists,
// so that is logged and the task returned without an error.
func (s *Service) CreateFromNotes(ctx context.Context, project domain.ProjectID, ids []domain.LadoSkillNoteID,
	create func(context.Context) (domain.LadoTask, error),
) (domain.LadoTask, error) {
	if len(ids) == 0 {
		return domain.LadoTask{}, errors.New("create a task for LADO skill notes: no notes")
	}
	lock := s.projectLock(project)
	lock.Lock()
	defer lock.Unlock()

	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return domain.LadoTask{}, err
	}
	// The request's repository is the first note's, in any state; an open
	// upkeep task of that repository refuses before the notes are checked.
	repoOf := map[domain.LadoSkillNoteID]string{}
	open := map[domain.LadoSkillNoteID]bool{}
	held := map[string]bool{}
	for _, note := range notes {
		repoOf[note.ID] = note.Repo
		switch note.State {
		case domain.LadoSkillNoteAssigned:
			held[note.Repo] = true
		case domain.LadoSkillNoteOpen:
			open[note.ID] = true
		}
	}
	repo := repoOf[ids[0]]
	if held[repo] {
		return domain.LadoTask{}, domain.ErrLadoSkillUpkeepOpen
	}
	want := make([]domain.LadoSkillNoteID, 0, len(ids))
	seen := map[domain.LadoSkillNoteID]bool{}
	for _, id := range ids {
		if !open[id] || repoOf[id] != repo {
			return domain.LadoTask{}, ErrNotesChanged
		}
		if !seen[id] {
			seen[id] = true
			want = append(want, id)
		}
	}

	task, createErr := create(ctx)
	if task.ID == "" {
		if createErr == nil {
			createErr = errors.New("create a task for LADO skill notes: no task came back")
		}
		return domain.LadoTask{}, createErr
	}
	// The move uses a context of its own so a request cancelled after the
	// issue was created still ties the notes to it.
	moved, err := s.deps.Store.MoveLadoSkillNotes(context.WithoutCancel(ctx), want, domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned, task.ID)
	if err != nil {
		return task, errors.Join(createErr, errors.Errorf("assign the skill notes to task %s: %w", task.ID, err))
	}
	if createErr != nil {
		return task, createErr
	}
	if moved != len(want) {
		s.deps.Log.Warn("LADO assigned fewer skill notes than asked to a task", "project", project, "task", task.ID,
			"asked", len(want), "assigned", moved)
	}
	return task, nil
}
