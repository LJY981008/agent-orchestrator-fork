package ladoskill

// The skill notes (plan step 14): a session's evidence file reports them,
// they wait for its PR, open once it merged, and an upkeep task the developer
// creates takes them.

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// maxUpkeepItems is how many distinct items one upkeep issue lists: its body
// is cut at 65,000 characters, so the rest stay open for the next one.
const maxUpkeepItems = 50

// RecordSkillReport stores the skills section of a session's evidence file
// as the session's waiting notes, in place of the ones an earlier file left
// waiting (ladoverify.SkillReports). A session that is not a LADO execution
// and a project without a skill list, such as a workspace, store nothing.
func (s *Service) RecordSkillReport(ctx context.Context, session domain.SessionID, report domain.LadoSkillReport) error {
	exec, ok, err := s.deps.Store.LadoExecution(ctx, session)
	if err != nil || !ok {
		return err
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, exec.TaskID)
	if err != nil || !ok {
		return err
	}
	if _, known, err := s.deps.References.PlanSkillRefs(ctx, task.ProjectID); err != nil {
		return errors.Errorf("list the skills of project %s: %w", task.ProjectID, err)
	} else if !known {
		return nil
	}
	report = domain.CleanLadoSkillReport(report)
	return s.deps.Store.ReplaceLadoSkillNotes(ctx, session, report.Notes(task.ProjectID, task.ID, session))
}

// settleNotes moves the notes their PRs and upkeep tasks decided, project by
// project: a waiting note opens once its session's PR merged and is dropped
// once that PR closed unmerged or its task was cancelled; an assigned note is
// done once its upkeep task merged and opens again once that task was
// cancelled or closed unmerged. A project that fails is logged.
func (s *Service) settleNotes(ctx context.Context) error {
	projects, err := s.deps.Store.ListProjects(ctx)
	if err != nil {
		return errors.Errorf("list projects for the LADO skill notes: %w", err)
	}
	for _, project := range projects {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.settleProjectNotes(ctx, domain.ProjectID(project.ID)); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			s.deps.Log.Warn("LADO could not settle a project's skill notes", "project", project.ID, "err", err)
		}
	}
	return nil
}

func (s *Service) settleProjectNotes(ctx context.Context, project domain.ProjectID) error {
	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return err
	}
	tasks := map[domain.LadoTaskID]*domain.LadoTask{}
	taskOf := func(id domain.LadoTaskID) (*domain.LadoTask, error) {
		if t, ok := tasks[id]; ok {
			return t, nil
		}
		t, ok, err := s.deps.Store.LadoTask(ctx, id)
		if err != nil {
			return nil, err
		}
		var found *domain.LadoTask
		if ok {
			found = &t
		}
		tasks[id] = found
		return found, nil
	}
	waiting := map[domain.SessionID][]domain.LadoSkillNote{}
	var sessions []domain.SessionID
	assigned := map[domain.LadoTaskID][]domain.LadoSkillNoteID{}
	var upkeeps []domain.LadoTaskID
	for _, note := range notes {
		switch note.State {
		case domain.LadoSkillNoteWaiting:
			if _, ok := waiting[note.SessionID]; !ok {
				sessions = append(sessions, note.SessionID)
			}
			waiting[note.SessionID] = append(waiting[note.SessionID], note)
		case domain.LadoSkillNoteAssigned:
			if _, ok := assigned[note.AssignedTaskID]; !ok {
				upkeeps = append(upkeeps, note.AssignedTaskID)
			}
			assigned[note.AssignedTaskID] = append(assigned[note.AssignedTaskID], note.ID)
		}
	}

	for _, session := range sessions {
		group := waiting[session]
		to, err := s.waitingOutcome(ctx, session, group[0].TaskID, taskOf)
		if err != nil {
			return err
		}
		if to == "" {
			continue
		}
		if _, err := s.deps.Store.MoveLadoSkillNotes(ctx, noteIDs(group), domain.LadoSkillNoteWaiting, to, ""); err != nil {
			return err
		}
	}
	for _, id := range upkeeps {
		task, err := taskOf(id)
		if err != nil {
			return err
		}
		var to domain.LadoSkillNoteState
		switch {
		case task == nil:
			to = domain.LadoSkillNoteOpen
		default:
			switch task.State() {
			case domain.LadoTaskCompleted:
				to = domain.LadoSkillNoteDone
			case domain.LadoTaskCancelled, domain.LadoTaskClosedUnmerged:
				to = domain.LadoSkillNoteOpen
			}
		}
		if to == "" {
			continue
		}
		if _, err := s.deps.Store.MoveLadoSkillNotes(ctx, assigned[id], domain.LadoSkillNoteAssigned, to, ""); err != nil {
			return err
		}
	}
	return nil
}

// waitingOutcome is where a session's waiting notes go now, or "" while they
// wait. They open only when the session's own PR merged. They drop when
// that PR closed, when the task was cancelled or is gone, and when the task
// finished (taskFinished) without that PR merging: the session ended
// without a PR, or the issue closed the task. A task whose PR merged is
// finished too, so the notes of a session whose PR is not the merged one
// drop as well: what they report is of a change that did not land, and the
// session whose PR merged reported its own.
func (s *Service) waitingOutcome(ctx context.Context, session domain.SessionID, taskID domain.LadoTaskID,
	taskOf func(domain.LadoTaskID) (*domain.LadoTask, error),
) (domain.LadoSkillNoteState, error) {
	task, err := taskOf(taskID)
	if err != nil {
		return "", err
	}
	if task == nil || !task.CancelledAt.IsZero() {
		return domain.LadoSkillNoteDropped, nil
	}
	exec, ok, err := s.deps.Store.LadoExecution(ctx, session)
	if err != nil {
		return "", err
	}
	switch {
	case !ok:
		return domain.LadoSkillNoteDropped, nil
	case exec.PR.Merged:
		return domain.LadoSkillNoteOpen, nil
	case exec.PR.Closed:
		return domain.LadoSkillNoteDropped, nil
	case taskFinished(*task):
		return domain.LadoSkillNoteDropped, nil
	}
	return "", nil
}

func noteIDs(notes []domain.LadoSkillNote) []domain.LadoSkillNoteID {
	ids := make([]domain.LadoSkillNoteID, 0, len(notes))
	for _, n := range notes {
		ids = append(ids, n.ID)
	}
	return ids
}

// SkillNotes returns the project's skill upkeep card: its open notes, oldest
// first, with their tasks' issues, how many wait for their PR and the open
// upkeep task.
func (s *Service) SkillNotes(ctx context.Context, project domain.ProjectID) (domain.LadoSkillNotesView, error) {
	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return domain.LadoSkillNotesView{}, err
	}
	view := domain.LadoSkillNotesView{Open: []domain.LadoSkillOpenNote{}}
	issues := map[domain.LadoTaskID]string{}
	for _, note := range notes {
		switch note.State {
		case domain.LadoSkillNoteWaiting:
			view.Waiting++
		case domain.LadoSkillNoteAssigned:
			if view.UpkeepTaskID == "" {
				view.UpkeepTaskID = note.AssignedTaskID
			}
		case domain.LadoSkillNoteOpen:
			issue, err := s.issueOf(ctx, note.TaskID, issues)
			if err != nil {
				return domain.LadoSkillNotesView{}, err
			}
			view.Open = append(view.Open, domain.LadoSkillOpenNote{LadoSkillNote: note, IssueRef: issue})
		}
	}
	return view, nil
}

// issueOf is the issue ref of a task, kept in cache.
func (s *Service) issueOf(ctx context.Context, id domain.LadoTaskID, cache map[domain.LadoTaskID]string) (string, error) {
	if issue, ok := cache[id]; ok {
		return issue, nil
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, id)
	if err != nil {
		return "", err
	}
	issue := ""
	if ok {
		issue = string(task.IssueRef)
	}
	cache[id] = issue
	return issue, nil
}

// DismissSkillNote closes one of the project's open notes without fixing it.
// A note that is not open, or not the project's, is ErrLadoSkillNoteNotFound.
func (s *Service) DismissSkillNote(ctx context.Context, project domain.ProjectID, id domain.LadoSkillNoteID) error {
	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return err
	}
	for _, note := range notes {
		if note.ID != id || note.State != domain.LadoSkillNoteOpen {
			continue
		}
		moved, err := s.deps.Store.MoveLadoSkillNotes(ctx, []domain.LadoSkillNoteID{id}, domain.LadoSkillNoteOpen, domain.LadoSkillNoteDismissed, "")
		if err != nil {
			return err
		}
		if moved == 0 {
			break
		}
		return nil
	}
	return domain.ErrLadoSkillNoteNotFound
}

// CreateSkillUpkeep creates one upkeep task for the project's open notes and
// assigns them to it, under the project's lock: ErrLadoSkillUpkeepOpen while
// an upkeep task holds notes, ErrLadoSkillNotesEmpty when none is open. The
// issue lists each kind, skill and statement once and at most
// maxUpkeepItems of them; the notes past those stay open. When the task
// comes back pending with an error (the issue may exist), the notes are
// still assigned to it, so a second press creates no second issue, and the
// error is returned.
func (s *Service) CreateSkillUpkeep(ctx context.Context, project domain.ProjectID) (domain.LadoSkillUpkeepResult, error) {
	if s.deps.Upkeep == nil {
		return domain.LadoSkillUpkeepResult{}, errors.New("create the LADO skill upkeep task: no task service")
	}
	lock := s.projectLock(project)
	lock.Lock()
	defer lock.Unlock()

	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return domain.LadoSkillUpkeepResult{}, err
	}
	var open []domain.LadoSkillNote
	for _, note := range notes {
		switch note.State {
		case domain.LadoSkillNoteAssigned:
			return domain.LadoSkillUpkeepResult{}, domain.ErrLadoSkillUpkeepOpen
		case domain.LadoSkillNoteOpen:
			open = append(open, note)
		}
	}
	if len(open) == 0 {
		return domain.LadoSkillUpkeepResult{}, domain.ErrLadoSkillNotesEmpty
	}

	issues := map[domain.LadoTaskID]string{}
	keys := map[string]bool{}
	var (
		ids   []domain.LadoSkillNoteID
		items []ladotask.SkillUpkeepItem
	)
	for _, note := range open {
		key := string(note.Kind) + "\x00" + note.Skill + "\x00" + note.Wrong
		if !keys[key] && len(keys) >= maxUpkeepItems {
			continue
		}
		keys[key] = true
		issue, err := s.issueOf(ctx, note.TaskID, issues)
		if err != nil {
			return domain.LadoSkillUpkeepResult{}, err
		}
		ids = append(ids, note.ID)
		items = append(items, ladotask.SkillUpkeepItem{
			Kind: string(note.Kind), Skill: note.Skill, Wrong: note.Wrong, Right: note.Right, SourceIssue: issue,
		})
	}

	var lang domain.LadoResponseLanguage
	if s.deps.Language != nil {
		lang = s.deps.Language.ResponseLanguage(ctx)
	}
	task, createErr := s.deps.Upkeep.CreateFromSkillUpkeep(ctx, ladotask.SkillUpkeepInput{ProjectID: project, Language: lang, Items: items})
	if task.ID == "" {
		if createErr == nil {
			createErr = errors.New("create the LADO skill upkeep task: no task came back")
		}
		return domain.LadoSkillUpkeepResult{}, createErr
	}
	// The move uses a context of its own so a request cancelled after the
	// issue was created still ties the notes to it.
	moved, err := s.deps.Store.MoveLadoSkillNotes(context.WithoutCancel(ctx), ids, domain.LadoSkillNoteOpen, domain.LadoSkillNoteAssigned, task.ID)
	if err != nil {
		return domain.LadoSkillUpkeepResult{}, errors.Join(createErr, errors.Errorf("assign the skill notes to upkeep task %s: %w", task.ID, err))
	}
	if createErr != nil {
		return domain.LadoSkillUpkeepResult{}, createErr
	}
	return domain.LadoSkillUpkeepResult{TaskID: task.ID, Items: moved}, nil
}
