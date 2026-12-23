package ladoskillproposal

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// Approve approves a pending proposal: it stores the approval first (a
// compare-and-swap, so a second approval is ErrLadoSkillProposalDecided),
// then has the task service file the issue, the proposal's skill notes
// assigned to its task under the upkeep lock, and requests the task's plan.
//
// When nothing was made (an open upkeep task, a tracker refusal) the
// proposal is pending again and the error returns. When the tracker did not
// confirm the issue the proposal keeps the task as unconfirmed and the loop
// requests the plan once the task has its issue; the error returns too. An
// approval a stopped daemon left interrupted is ErrLadoSkillProposalInterrupted
// unless retry is set: a retry links the task the notes were assigned to,
// or files the issue anew when no note was assigned.
func (s *Service) Approve(ctx context.Context, project domain.ProjectID, id domain.LadoSkillProposalID, retry bool) (domain.LadoSkillProposal, error) {
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	p, err := s.load(ctx, project, id)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	interrupted := p.State == domain.LadoSkillProposalApproved && p.FilingState == domain.LadoSkillProposalInterrupted
	switch {
	case interrupted && !retry:
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalInterrupted
	case !interrupted && p.State != domain.LadoSkillProposalPending:
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalDecided
	}
	if _, err := s.skillList(ctx, project); err != nil {
		return domain.LadoSkillProposal{}, err
	}
	notes, err := s.notesByID(ctx, project)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	if interrupted {
		return s.retry(ctx, p, notes)
	}
	if notesChanged(p, notes) {
		if err := s.close(ctx, p, domain.LadoSkillProposalPending, domain.LadoSkillProposalFilingNone); err != nil {
			return domain.LadoSkillProposal{}, err
		}
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalStale
	}
	ok, err := s.deps.Store.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID:         p.ID,
		From:       domain.LadoSkillProposalPending,
		FromFiling: domain.LadoSkillProposalFilingNone,
		To:         domain.LadoSkillProposalApproved,
		Filing:     domain.LadoSkillProposalFiling,
		Actor:      actorDeveloper,
		At:         s.now(),
	})
	if err != nil {
		return domain.LadoSkillProposal{}, errors.Errorf("approve the skill proposal %s: %w", p.ID, err)
	}
	if !ok {
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalDecided
	}
	return s.file(ctx, p, notes, false)
}

// retry goes on with an interrupted approval. The proposal moves from
// interrupted to filing first; then its notes tell what happened before the
// stop: all assigned to one task, that task is the issue and is linked; all
// open (or no note), nothing was made and the issue is filed; anything else
// closes the proposal as stale.
func (s *Service) retry(ctx context.Context, p domain.LadoSkillProposal, notes map[domain.LadoSkillNoteID]domain.LadoSkillNote) (domain.LadoSkillProposal, error) {
	ok, err := s.deps.Store.SetLadoSkillProposalFiling(ctx, p.ID, domain.LadoSkillProposalInterrupted, domain.LadoSkillProposalFiling, "", "")
	if err != nil {
		return domain.LadoSkillProposal{}, errors.Errorf("retry the skill proposal %s: %w", p.ID, err)
	}
	if !ok {
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalDecided
	}
	ids := proposalNotes(p)
	if len(ids) == 0 {
		return s.file(ctx, p, notes, true)
	}
	open, assigned := 0, 0
	var taskID domain.LadoTaskID
	oneTask := true
	for _, id := range ids {
		n, ok := notes[id]
		switch {
		case !ok:
		case n.State == domain.LadoSkillNoteOpen:
			open++
		case n.State == domain.LadoSkillNoteAssigned && n.AssignedTaskID != "":
			assigned++
			if taskID != "" && taskID != n.AssignedTaskID {
				oneTask = false
			}
			taskID = n.AssignedTaskID
		}
	}
	if open == len(ids) {
		return s.file(ctx, p, notes, true)
	}
	if assigned == len(ids) && oneTask {
		task, ok, err := s.deps.Store.LadoTask(ctx, taskID)
		if err != nil {
			return domain.LadoSkillProposal{}, errors.Errorf("read the task %s: %w", taskID, err)
		}
		if ok {
			saveCtx := context.WithoutCancel(ctx)
			if err := s.linkTask(saveCtx, p, task); err != nil {
				return domain.LadoSkillProposal{}, err
			}
			return s.reread(saveCtx, p.ID)
		}
	}
	if err := s.close(ctx, p, domain.LadoSkillProposalApproved, domain.LadoSkillProposalFiling); err != nil {
		return domain.LadoSkillProposal{}, err
	}
	return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalStale
}

// file has the task service file the proposal's issue: under the upkeep
// lock with its notes, or directly for a proposal without notes. The
// proposal is approved and filing. A retry that made nothing goes back to
// interrupted; a first approval goes back to pending.
func (s *Service) file(ctx context.Context, p domain.LadoSkillProposal, notes map[domain.LadoSkillNoteID]domain.LadoSkillNote, retrying bool) (domain.LadoSkillProposal, error) {
	in, err := s.input(ctx, p, notes)
	if err != nil {
		return domain.LadoSkillProposal{}, s.undo(context.WithoutCancel(ctx), p, retrying, err)
	}
	create := func(ctx context.Context) (domain.LadoTask, error) {
		return s.deps.Tasks.CreateFromSkillProposal(ctx, in)
	}
	var task domain.LadoTask
	if ids := proposalNotes(p); len(ids) > 0 {
		task, err = s.deps.Notes.CreateFromNotes(ctx, p.ProjectID, ids, create)
	} else {
		task, err = create(ctx)
	}
	// The issue may exist now: what follows is stored even when the request
	// ends.
	saveCtx := context.WithoutCancel(ctx)
	if task.ID == "" {
		if err == nil {
			err = errors.New("the task service made no task")
		}
		return domain.LadoSkillProposal{}, s.undo(saveCtx, p, retrying, err)
	}
	if linkErr := s.linkTask(saveCtx, p, task); linkErr != nil {
		return domain.LadoSkillProposal{}, errors.Join(err, linkErr)
	}
	stored, readErr := s.reread(saveCtx, p.ID)
	if readErr != nil {
		return domain.LadoSkillProposal{}, errors.Join(err, readErr)
	}
	return stored, err
}

// undo takes back an approval that made nothing and returns cause, or
// ErrLadoSkillProposalStale when the notes changed meanwhile and the
// proposal was closed.
func (s *Service) undo(ctx context.Context, p domain.LadoSkillProposal, retrying bool, cause error) error {
	if errors.Is(cause, ladoskill.ErrNotesChanged) {
		if err := s.close(ctx, p, domain.LadoSkillProposalApproved, domain.LadoSkillProposalFiling); err != nil {
			return errors.Join(cause, err)
		}
		return domain.ErrLadoSkillProposalStale
	}
	var err error
	if retrying {
		_, err = s.deps.Store.SetLadoSkillProposalFiling(ctx, p.ID, domain.LadoSkillProposalFiling, domain.LadoSkillProposalInterrupted, "", "")
	} else {
		_, err = s.deps.Store.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
			ID:         p.ID,
			From:       domain.LadoSkillProposalApproved,
			FromFiling: domain.LadoSkillProposalFiling,
			To:         domain.LadoSkillProposalPending,
			Filing:     domain.LadoSkillProposalFilingNone,
		})
	}
	if err != nil {
		return errors.Join(cause, errors.Errorf("take back the approval of %s: %w", p.ID, err))
	}
	return cause
}

// linkTask stores the task of a filing proposal: filed when the task has
// its issue, which also requests the plan, else unconfirmed.
func (s *Service) linkTask(ctx context.Context, p domain.LadoSkillProposal, task domain.LadoTask) error {
	to := domain.LadoSkillProposalUnconfirmed
	if task.IssueRef != "" {
		to = domain.LadoSkillProposalFiled
	}
	ok, err := s.deps.Store.SetLadoSkillProposalFiling(ctx, p.ID, domain.LadoSkillProposalFiling, to, task.ID, string(task.IssueRef))
	if err != nil {
		return errors.Errorf("store the task of the skill proposal %s: %w", p.ID, err)
	}
	if !ok || to != domain.LadoSkillProposalFiled {
		return nil
	}
	p.State, p.FilingState, p.TaskID, p.IssueRef = domain.LadoSkillProposalApproved, to, task.ID, string(task.IssueRef)
	s.requestPlan(ctx, p, task)
	return nil
}

// input is what the task service files for the proposal: its texts, its
// notes as they are now with the issue each came from, and its evidence.
func (s *Service) input(ctx context.Context, p domain.LadoSkillProposal, notes map[domain.LadoSkillNoteID]domain.LadoSkillNote) (ladotask.SkillProposalInput, error) {
	in := ladotask.SkillProposalInput{
		ProjectID: p.ProjectID,
		// A workspace proposal's issue goes to its repository's tracker.
		Folder:   p.Repo,
		Language: s.language(ctx),
		Kind:     string(p.Kind),
		Skill:    p.Skill,
		Title:    p.Title,
		Feature:  p.Feature,
		Reason:   p.Reason,
		Outline:  append([]string{}, p.Outline...),
	}
	issues := map[domain.LadoTaskID]string{}
	for _, id := range proposalNotes(p) {
		n, ok := notes[id]
		if !ok {
			continue
		}
		issue, cached := issues[n.TaskID]
		if !cached && n.TaskID != "" {
			t, found, err := s.deps.Store.LadoTask(ctx, n.TaskID)
			if err != nil {
				return ladotask.SkillProposalInput{}, errors.Errorf("read the task %s: %w", n.TaskID, err)
			}
			if found {
				issue = string(t.IssueRef)
			}
			issues[n.TaskID] = issue
		}
		in.Items = append(in.Items, ladotask.SkillUpkeepItem{
			Kind: string(n.Kind), Skill: n.Skill, Wrong: n.Wrong, Right: n.Right, SourceIssue: issue,
		})
	}
	for _, e := range p.Evidence {
		in.Evidence = append(in.Evidence, ladotask.SkillProposalEvidence{Kind: string(e.Kind), Ref: e.Ref, Title: e.Title})
	}
	return in, nil
}

// Reject closes a pending proposal, or an approval a stopped daemon left
// interrupted, with the developer's reason. Its signals then count as used
// for its target.
func (s *Service) Reject(ctx context.Context, project domain.ProjectID, id domain.LadoSkillProposalID, reason string) (domain.LadoSkillProposal, error) {
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	p, err := s.load(ctx, project, id)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	pending := p.State == domain.LadoSkillProposalPending
	interrupted := p.State == domain.LadoSkillProposalApproved && p.FilingState == domain.LadoSkillProposalInterrupted
	if !pending && !interrupted {
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalDecided
	}
	ok, err := s.deps.Store.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID:         p.ID,
		From:       p.State,
		FromFiling: p.FilingState,
		To:         domain.LadoSkillProposalRejected,
		Filing:     domain.LadoSkillProposalFilingNone,
		Actor:      actorDeveloper,
		Reason:     strings.TrimSpace(reason),
		At:         s.now(),
	})
	if err != nil {
		return domain.LadoSkillProposal{}, errors.Errorf("reject the skill proposal %s: %w", p.ID, err)
	}
	if !ok {
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalDecided
	}
	return s.reread(ctx, p.ID)
}

// settleStale closes as stale the project's pending proposals one of whose
// skill notes is no longer open.
func (s *Service) settleStale(ctx context.Context, project domain.ProjectID) error {
	s.decideMu.Lock()
	defer s.decideMu.Unlock()
	proposals, err := s.deps.Store.ListLadoSkillProposals(ctx, project)
	if err != nil {
		return errors.Errorf("list the skill proposals of %s: %w", project, err)
	}
	var notes map[domain.LadoSkillNoteID]domain.LadoSkillNote
	for _, p := range proposals {
		if p.State != domain.LadoSkillProposalPending || len(proposalNotes(p)) == 0 {
			continue
		}
		if notes == nil {
			if notes, err = s.notesByID(ctx, project); err != nil {
				return err
			}
		}
		if notesChanged(p, notes) {
			if err := s.close(ctx, p, domain.LadoSkillProposalPending, domain.LadoSkillProposalFilingNone); err != nil {
				return err
			}
		}
	}
	return nil
}

// close moves a proposal to stale from the given state; a proposal that
// moved meanwhile stays as it is.
func (s *Service) close(ctx context.Context, p domain.LadoSkillProposal, from domain.LadoSkillProposalState, fromFiling domain.LadoSkillProposalFilingState) error {
	_, err := s.deps.Store.DecideLadoSkillProposal(ctx, domain.LadoSkillProposalDecision{
		ID:         p.ID,
		From:       from,
		FromFiling: fromFiling,
		To:         domain.LadoSkillProposalStale,
		Filing:     domain.LadoSkillProposalFilingNone,
		Actor:      actorLADO,
		At:         s.now(),
	})
	if err != nil {
		return errors.Errorf("close the skill proposal %s as stale: %w", p.ID, err)
	}
	return nil
}

// load reads a proposal of the project; another project's is not found.
func (s *Service) load(ctx context.Context, project domain.ProjectID, id domain.LadoSkillProposalID) (domain.LadoSkillProposal, error) {
	p, ok, err := s.deps.Store.LadoSkillProposal(ctx, id)
	if err != nil {
		return domain.LadoSkillProposal{}, errors.Errorf("read the skill proposal %s: %w", id, err)
	}
	if !ok || p.ProjectID != project {
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalNotFound
	}
	return p, nil
}

func (s *Service) reread(ctx context.Context, id domain.LadoSkillProposalID) (domain.LadoSkillProposal, error) {
	p, ok, err := s.deps.Store.LadoSkillProposal(ctx, id)
	if err != nil {
		return domain.LadoSkillProposal{}, errors.Errorf("read the skill proposal %s: %w", id, err)
	}
	if !ok {
		return domain.LadoSkillProposal{}, domain.ErrLadoSkillProposalNotFound
	}
	return p, nil
}

func (s *Service) notesByID(ctx context.Context, project domain.ProjectID) (map[domain.LadoSkillNoteID]domain.LadoSkillNote, error) {
	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return nil, errors.Errorf("read the skill notes of %s: %w", project, err)
	}
	out := make(map[domain.LadoSkillNoteID]domain.LadoSkillNote, len(notes))
	for _, n := range notes {
		out[n.ID] = n
	}
	return out, nil
}

// proposalNotes are the skill notes among the proposal's signals.
func proposalNotes(p domain.LadoSkillProposal) []domain.LadoSkillNoteID {
	var ids []domain.LadoSkillNoteID
	for _, sig := range p.Signals {
		if sig.Kind != domain.LadoSkillSignalNote {
			continue
		}
		id, err := strconv.ParseInt(sig.Ref, 10, 64)
		if err != nil {
			continue
		}
		ids = append(ids, domain.LadoSkillNoteID(id))
	}
	return ids
}

// notesChanged reports whether one of the proposal's notes is gone or no
// longer open.
func notesChanged(p domain.LadoSkillProposal, notes map[domain.LadoSkillNoteID]domain.LadoSkillNote) bool {
	for _, id := range proposalNotes(p) {
		if n, ok := notes[id]; !ok || n.State != domain.LadoSkillNoteOpen {
			return true
		}
	}
	return false
}

// planErrorText is a failed plan request's error as the proposal keeps it.
func planErrorText(err error) string { return clip(err.Error(), maxRunErrorLen) }

// zeroTime is the plan request time of a request that failed.
var zeroTime time.Time
