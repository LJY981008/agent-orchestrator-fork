package ladoskill

// The skill notes (plan step 14): a session's evidence file reports them,
// they wait for its PR, open once it merged, and an upkeep task the developer
// creates takes them.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// maxUpkeepItems is how many distinct items one upkeep issue lists: its body
// is cut at 65,000 characters, so the rest stay open for the next one.
const maxUpkeepItems = 50

// RecordSkillReport stores the skills section of a session's evidence file
// as the session's waiting notes, in place of the ones an earlier file left
// waiting (ladoverify.SkillReports). A session that is not a LADO execution
// and a project without a skill list store nothing. In a workspace each
// update and candidate is stored under its repository (reportRepo); a
// single-repository project's entries have none.
func (s *Service) RecordSkillReport(ctx context.Context, session domain.SessionID, report domain.LadoSkillReport) error {
	exec, ok, err := s.deps.Store.LadoExecution(ctx, session)
	if err != nil || !ok {
		return err
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, exec.TaskID)
	if err != nil || !ok {
		return err
	}
	list, known, err := s.deps.References.SkillList(ctx, task.ProjectID)
	if err != nil {
		return errors.Errorf("list the skills of project %s: %w", task.ProjectID, err)
	} else if !known {
		return nil
	}
	report = domain.CleanLadoSkillReport(report)
	s.placeReport(ctx, &report, exec, list)
	return s.deps.Store.ReplaceLadoSkillNotes(ctx, session, report.Notes(task.ProjectID, task.ID, session))
}

// placeReport sets the repository of the report's updates and candidates:
// none in a single-repository project, reportRepo's in a workspace. The
// session's own repository is read only when an entry needs it.
func (s *Service) placeReport(ctx context.Context, report *domain.LadoSkillReport, exec domain.LadoExecution, list domain.LadoSkillList) {
	if !list.Workspace {
		for i := range report.Updates {
			report.Updates[i].Repo = ""
		}
		for i := range report.Candidates {
			report.Candidates[i].Repo = ""
		}
		return
	}
	var (
		only   string
		loaded bool
	)
	// sessionRepo is the session's repository when it worked in only one;
	// a plan LADO cannot read leaves it "".
	sessionRepo := func() string {
		if !loaded {
			loaded = true
			plan, err := s.plan(ctx, exec.PlanRevisionID)
			if err != nil {
				s.deps.Log.Warn("LADO could not read a session's plan to place its skill notes", "session", exec.SessionID, "err", err)
				return ""
			}
			if repos := sessionRepos(plan, exec, list); len(repos) == 1 {
				only = repos[0]
			}
		}
		return only
	}
	for i := range report.Updates {
		u := &report.Updates[i]
		u.Repo, u.Skill = reportRepo(u.Repo, u.Skill, list, sessionRepo)
	}
	for i := range report.Candidates {
		c := &report.Candidates[i]
		c.Repo, c.Name = reportRepo(c.Repo, c.Name, list, sessionRepo)
	}
}

// settleNotes moves the notes their PRs and upkeep tasks decided, project by
// project: a waiting note opens once its session's PR merged, its
// repository's PR in a workspace (waitingOutcome), and is dropped once that
// PR closed unmerged or its task was cancelled; an assigned note is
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
	// The waiting notes are settled by session and repository.
	type waitKey struct {
		session domain.SessionID
		repo    string
	}
	waiting := map[waitKey][]domain.LadoSkillNote{}
	var groups []waitKey
	assigned := map[domain.LadoTaskID][]domain.LadoSkillNoteID{}
	var upkeeps []domain.LadoTaskID
	for _, note := range notes {
		switch note.State {
		case domain.LadoSkillNoteWaiting:
			key := waitKey{session: note.SessionID, repo: note.Repo}
			if _, ok := waiting[key]; !ok {
				groups = append(groups, key)
			}
			waiting[key] = append(waiting[key], note)
		case domain.LadoSkillNoteAssigned:
			if _, ok := assigned[note.AssignedTaskID]; !ok {
				upkeeps = append(upkeeps, note.AssignedTaskID)
			}
			assigned[note.AssignedTaskID] = append(assigned[note.AssignedTaskID], note.ID)
		}
	}

	for _, key := range groups {
		group := waiting[key]
		to, err := s.waitingOutcome(ctx, key.session, key.repo, group[0].TaskID, taskOf)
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
		if task == nil {
			to = domain.LadoSkillNoteOpen
		} else {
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

// waitingOutcome is where a session's waiting notes of repo go now, or ""
// while they wait. They open only when the session's own PR merged: in a
// workspace, of the notes' repository its tracked PR there (repoOutcome).
// They drop when that PR closed, when the task was cancelled or is gone, and
// when the task finished (taskFinished) without that PR merging: the
// session ended without a PR, or the issue closed the task. A task whose PR
// merged is finished too, so the notes of a session whose PR is not the
// merged one drop as well: what they report is of a change that did not
// land, and the session whose PR merged reported its own.
func (s *Service) waitingOutcome(ctx context.Context, session domain.SessionID, repo string, taskID domain.LadoTaskID,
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
	if !ok {
		return domain.LadoSkillNoteDropped, nil
	}
	if to := repoOutcome(exec, repo); to != "" {
		return to, nil
	}
	if taskFinished(*task) {
		return domain.LadoSkillNoteDropped, nil
	}
	return "", nil
}

// repoOutcome is what the session's PRs decide of its notes of repo, or ""
// while they decide nothing. A note with a repository follows that
// repository's tracked PRs: open once one merged, dropped once all closed
// unmerged. A note without one, or of a repository the session has no
// tracked PR in, follows all of them: open once all ended and one merged,
// dropped once all closed unmerged. A single-repository session's only PR
// is its tracked PR (domain.LadoExecution.TrackedPRs).
func repoOutcome(exec domain.LadoExecution, repo string) domain.LadoSkillNoteState {
	tracked := exec.TrackedPRs()
	if repo != "" {
		var own []domain.LadoExecutionTrackedPR
		for _, pr := range tracked {
			if strings.Trim(pr.Repo, "/") == repo {
				own = append(own, pr)
			}
		}
		if len(own) > 0 {
			merged, closed := prsEnded(own)
			switch {
			case merged:
				return domain.LadoSkillNoteOpen
			case closed:
				return domain.LadoSkillNoteDropped
			}
			return ""
		}
	}
	if len(tracked) == 0 {
		return ""
	}
	merged, closed := prsEnded(tracked)
	switch {
	case closed:
		return domain.LadoSkillNoteDropped
	case merged && allEnded(tracked):
		return domain.LadoSkillNoteOpen
	}
	return ""
}

// prsEnded reports whether one of prs merged, and whether all of them
// closed without merging.
func prsEnded(prs []domain.LadoExecutionTrackedPR) (merged, closed bool) {
	closed = len(prs) > 0
	for _, pr := range prs {
		merged = merged || pr.PR.Merged
		closed = closed && pr.PR.Closed && !pr.PR.Merged
	}
	return merged, closed
}

// allEnded reports whether every PR of prs merged or closed.
func allEnded(prs []domain.LadoExecutionTrackedPR) bool {
	for _, pr := range prs {
		if !pr.PR.Merged && !pr.PR.Closed {
			return false
		}
	}
	return true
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
// upkeep task. A workspace's card also has the notes by repository
// (noteRepos) and the repositories whose skills LADO could not read.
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
	rec, ok, err := s.project(ctx, project)
	if err != nil {
		return domain.LadoSkillNotesView{}, err
	}
	if !ok || rec.Kind != domain.ProjectKindWorkspace {
		return view, nil
	}
	list, known, err := s.deps.References.SkillList(ctx, project)
	if err != nil {
		// The card still shows the notes; a repository whose skills LADO
		// cannot list is not marked unread.
		s.deps.Log.Warn("LADO could not list a workspace's skills for the skill card", "project", project, "err", err)
	}
	if known {
		view.Unread = list.Unread
	}
	children, err := s.deps.Store.ListWorkspaceRepos(ctx, rec.ID)
	if err != nil {
		return domain.LadoSkillNotesView{}, errors.Errorf("list the repositories of workspace %s: %w", project, err)
	}
	view.Repos = noteRepos(notes, children, view.Unread)
	return view, nil
}

// noteRepos is the workspace's waiting, open and assigned notes by
// repository, in folder order with the notes of no repository last, and why
// a repository's notes cannot go to an upkeep task: the root folder, a
// folder the workspace does not register (or none), a child whose skills
// LADO could not read, or one without an origin LADO can file an issue in.
func noteRepos(notes []domain.LadoSkillNote, children []domain.WorkspaceRepoRecord, unread []string) []domain.LadoSkillNoteRepo {
	byRepo := map[string]*domain.LadoSkillNoteRepo{}
	var repos []string
	for _, note := range notes {
		r, ok := byRepo[note.Repo]
		if !ok {
			r = &domain.LadoSkillNoteRepo{Repo: note.Repo}
			byRepo[note.Repo] = r
			repos = append(repos, note.Repo)
		}
		switch note.State {
		case domain.LadoSkillNoteWaiting:
			r.Waiting++
		case domain.LadoSkillNoteOpen:
			r.Open++
		case domain.LadoSkillNoteAssigned:
			if r.UpkeepTaskID == "" {
				r.UpkeepTaskID = note.AssignedTaskID
			}
		}
	}
	slices.SortFunc(repos, func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == "":
			return 1
		case b == "":
			return -1
		}
		return strings.Compare(a, b)
	})
	out := make([]domain.LadoSkillNoteRepo, 0, len(repos))
	for _, repo := range repos {
		r := byRepo[repo]
		r.Blocked = repoBlocked(repo, children, unread)
		out = append(out, *r)
	}
	return out
}

// repoBlocked is why a workspace repository's notes cannot go to an upkeep
// task (domain.LadoSkillNoteRepoRoot, ...), or "" when they can.
func repoBlocked(repo string, children []domain.WorkspaceRepoRecord, unread []string) string {
	switch repo {
	case "":
		return domain.LadoSkillNoteRepoUnknown
	case domain.LadoSkillRepoRoot:
		return domain.LadoSkillNoteRepoRoot
	}
	i := slices.IndexFunc(children, func(c domain.WorkspaceRepoRecord) bool { return c.RelativePath == repo })
	switch {
	case i < 0:
		return domain.LadoSkillNoteRepoUnknown
	case slices.Contains(unread, repo):
		return domain.LadoSkillNoteRepoUnread
	}
	if _, err := domain.LadoTrackerRepoFromOrigin(children[i].RepoOriginURL); children[i].RepoOriginURL == "" || err != nil {
		return domain.LadoSkillNoteRepoNoOrigin
	}
	return ""
}

// project is the project's record; ok is false when it is not registered.
func (s *Service) project(ctx context.Context, project domain.ProjectID) (domain.ProjectRecord, bool, error) {
	records, err := s.deps.Store.ListProjects(ctx)
	if err != nil {
		return domain.ProjectRecord{}, false, errors.Errorf("list projects: %w", err)
	}
	for _, rec := range records {
		if domain.ProjectID(rec.ID) == project {
			return rec, true, nil
		}
	}
	return domain.ProjectRecord{}, false, nil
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

// ErrRepoRequired is CreateSkillUpkeep's error for a workspace project when
// the request names no repository: each repository's notes go to an issue
// of its own (#239).
var ErrRepoRequired = errors.New("a LADO workspace's skill upkeep needs a repository")

// notInProject is CreateSkillUpkeep's error for a repository the project
// does not register, the code ladotask answers one with.
func notInProject(repo string) error {
	return apierr.Invalid("LADO_REPOSITORY_NOT_IN_PROJECT",
		fmt.Sprintf("%s is not one of this workspace's repositories.", repo), map[string]any{"repository": repo})
}

// CreateSkillUpkeep creates one upkeep task for the open notes of the
// project's repository repo and assigns them to it, under the project's
// lock. repo is "" for a single-repository project; a workspace needs one of
// its registered child folders, matched exactly (ErrRepoRequired without
// one). A folder the workspace does not register, the root "." among them,
// and a repository given to a project that is not a workspace are
// LADO_REPOSITORY_NOT_IN_PROJECT, as ladotask answers one it does not
// register, before any note is read (#242). The issue goes to that child's
// repository (ladotask.SkillUpkeepInput.Folder). It is
// ErrLadoSkillUpkeepOpen while an upkeep task holds notes of that
// repository and ErrLadoSkillNotesEmpty when none of them is open. The issue
// lists each kind, skill and statement once and at most maxUpkeepItems of
// them; the notes past those stay open. When the task comes back pending
// with an error (the issue may exist), the notes are still assigned to it,
// so a second press creates no second issue, and the error is returned.
func (s *Service) CreateSkillUpkeep(ctx context.Context, project domain.ProjectID, repo string) (domain.LadoSkillUpkeepResult, error) {
	if s.deps.Upkeep == nil {
		return domain.LadoSkillUpkeepResult{}, errors.New("create the LADO skill upkeep task: no task service")
	}
	rec, ok, err := s.project(ctx, project)
	if err != nil {
		return domain.LadoSkillUpkeepResult{}, err
	}
	workspace := ok && rec.Kind == domain.ProjectKindWorkspace
	switch {
	case workspace && repo == "":
		return domain.LadoSkillUpkeepResult{}, ErrRepoRequired
	case !workspace && repo != "":
		return domain.LadoSkillUpkeepResult{}, notInProject(repo)
	}
	if workspace {
		children, err := s.deps.Store.ListWorkspaceRepos(ctx, rec.ID)
		if err != nil {
			return domain.LadoSkillUpkeepResult{}, errors.Errorf("list the repositories of workspace %s: %w", project, err)
		}
		if !slices.ContainsFunc(children, func(c domain.WorkspaceRepoRecord) bool { return c.RelativePath == repo }) {
			return domain.LadoSkillUpkeepResult{}, notInProject(repo)
		}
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
		if note.Repo != repo {
			continue
		}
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
	task, createErr := s.deps.Upkeep.CreateFromSkillUpkeep(ctx, ladotask.SkillUpkeepInput{ProjectID: project, Language: lang, Items: items, Folder: repo})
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
