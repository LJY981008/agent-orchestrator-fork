package ladoupstream

import (
	"context"
	"sort"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// CheckNow checks a project's upstream now, whatever its interval, and
// returns the setting with the check recorded. A project without an upstream
// is 400 LADO_UPSTREAM_SYNC_INVALID (field "remote"); a check that failed is
// recorded as such and is 503 LADO_UPSTREAM_SYNC_FAILED with the reason.
func (s *Service) CheckNow(ctx context.Context, projectID domain.ProjectID) (domain.LadoUpstreamSync, error) {
	project, err := s.project(ctx, projectID)
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	settings, err := s.load(ctx, projectID)
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	if !settings.Enabled() {
		return domain.LadoUpstreamSync{}, invalidField("remote", "Set an upstream remote first.")
	}
	if project.Kind == domain.ProjectKindWorkspace {
		return domain.LadoUpstreamSync{}, invalidField("project", "Only a project with one repository can have an upstream.")
	}
	check, err := s.check(ctx, project, settings)
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	stored, err := s.load(ctx, projectID)
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	if check.Outcome == domain.LadoUpstreamCheckError {
		return stored, apierr.Unavailable(CodeFailed, "The upstream check failed: "+check.Error)
	}
	return stored, nil
}

// check checks the upstream of a project with one repository, acts on what
// it found and records the check. It fails only when the check cannot be
// recorded; a check that failed is recorded with the outcome error.
func (s *Service) check(ctx context.Context, project domain.ProjectRecord, settings domain.LadoUpstreamSync) (domain.LadoUpstreamCheck, error) {
	found, err := s.compare(ctx, project, settings)
	check := domain.LadoUpstreamCheck{
		At: s.now(), UpstreamSHA: found.UpstreamSHA, BaseSHA: found.BaseSHA,
		NewCommits: found.NewCommits, OverlapFiles: len(found.OverlapFiles),
	}
	switch {
	case err != nil:
		check.Outcome, check.Error = domain.LadoUpstreamCheckError, redact(err.Error())
	case found.NewCommits == 0:
		check.Outcome = domain.LadoUpstreamUpToDate
	default:
		check.Outcome, check.Error = s.act(ctx, settings, found)
	}
	if check.Error != "" {
		s.deps.Log.Warn("LADO upstream check", "project", project.ID, "outcome", check.Outcome, "err", check.Error)
	}
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()
	if err := s.deps.Store.RecordLadoUpstreamCheck(saveCtx, settings.ProjectID, check); err != nil {
		s.deps.Log.Warn("LADO could not record an upstream check", "project", project.ID, "err", err)
		return check, apierr.Internal(CodeFailed, "Failed to record the upstream check")
	}
	return check, nil
}

// compare fetches the fork's default branch and the upstream branch and
// counts the upstream's commits after the merge-base, and the files both
// sides changed after it when there are new commits. What it found before
// failing stays in the result.
func (s *Service) compare(ctx context.Context, project domain.ProjectRecord, settings domain.LadoUpstreamSync) (domain.LadoUpstreamSyncIssue, error) {
	git, dir := s.deps.Git, project.Path
	found := domain.LadoUpstreamSyncIssue{Remote: settings.Remote, RemoteURL: settings.RemoteURL, Branch: settings.Branch}
	url, err := git.RemoteURL(ctx, dir, settings.Remote)
	if err != nil {
		return found, err
	}
	if !domain.LadoUpstreamSameURL(url, settings.RemoteURL) {
		return found, errors.Errorf("the URL of remote %s changed since the upstream was saved: save the upstream again", settings.Remote)
	}
	base, err := s.baseBranch(ctx, project)
	if err != nil {
		return found, err
	}
	found.BaseRef = baseRemote + "/" + base
	if err := git.Fetch(ctx, dir, baseRemote, base); err != nil {
		return found, err
	}
	if err := git.Fetch(ctx, dir, settings.Remote, settings.Branch); err != nil {
		return found, err
	}
	if found.BaseSHA, err = git.RevParse(ctx, dir, domain.LadoUpstreamRef(baseRemote, base)); err != nil {
		return found, err
	}
	if found.UpstreamSHA, err = git.RevParse(ctx, dir, settings.Ref()); err != nil {
		return found, err
	}
	if found.MergeBase, err = git.MergeBase(ctx, dir, found.BaseSHA, found.UpstreamSHA); err != nil {
		return found, err
	}
	if found.NewCommits, err = git.CountCommits(ctx, dir, found.MergeBase, found.UpstreamSHA); err != nil || found.NewCommits == 0 {
		return found, err
	}
	upstream, err := git.ChangedFiles(ctx, dir, found.MergeBase, found.UpstreamSHA)
	if err != nil {
		return found, err
	}
	fork, err := git.ChangedFiles(ctx, dir, found.MergeBase, found.BaseSHA)
	if err != nil {
		return found, err
	}
	found.OverlapFiles = intersect(upstream, fork)
	return found, nil
}

// baseBranch is the fork's default branch: what origin/HEAD points at, else
// the project's default branch, else main.
func (s *Service) baseBranch(ctx context.Context, project domain.ProjectRecord) (string, error) {
	head, err := s.deps.Git.RemoteHead(ctx, project.Path, baseRemote)
	if err != nil {
		return "", err
	}
	if head != "" {
		return head, nil
	}
	if b := project.Config.DefaultBranch; b != "" && b != domain.DefaultBranchAuto && domain.LadoUpstreamRefName(b) {
		return b, nil
	}
	return domain.LadoUpstreamDefaultBranch, nil
}

// act opens a sync issue and task over a threshold while no sync task is
// open, and tells the orchestrator otherwise, once per upstream commit. It
// returns the check's outcome and, when something failed, why.
func (s *Service) act(ctx context.Context, settings domain.LadoUpstreamSync, found domain.LadoUpstreamSyncIssue) (domain.LadoUpstreamCheckOutcome, string) {
	if !settings.OverThreshold(found.NewCommits, len(found.OverlapFiles)) {
		if err := s.notify(ctx, settings, found, ""); err != nil {
			return domain.LadoUpstreamCheckError, redact(err.Error())
		}
		return domain.LadoUpstreamNotified, ""
	}
	open, label, err := s.openTask(ctx, settings)
	if err != nil {
		return domain.LadoUpstreamCheckError, redact(err.Error())
	}
	if open {
		if err := s.notify(ctx, settings, found, label); err != nil {
			return domain.LadoUpstreamCheckError, redact(err.Error())
		}
		return domain.LadoUpstreamOpenTask, ""
	}
	task, err := s.deps.Tasks.CreateFromUpstreamSync(ctx, ladotask.UpstreamCreateInput{
		ProjectID: settings.ProjectID, Language: s.language(ctx), Issue: found,
	})
	if task.ID != "" {
		// Kept even with an error: the issue may exist, and the next check
		// must not create a second one.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
		defer cancel()
		if saveErr := s.deps.Store.SetLadoUpstreamSyncTask(saveCtx, settings.ProjectID, task.ID, task.IssueRef); saveErr != nil {
			s.deps.Log.Error("LADO created a sync task but could not keep it on the upstream setting", "project", settings.ProjectID, "task", task.ID, "err", saveErr)
			return domain.LadoUpstreamIssueCreated, redact("the sync task " + string(task.ID) + " was created but not kept: " + saveErr.Error())
		}
	}
	if err != nil {
		if task.ID == "" {
			return domain.LadoUpstreamCheckError, redact(err.Error())
		}
		return domain.LadoUpstreamIssueCreated, redact(err.Error())
	}
	return domain.LadoUpstreamIssueCreated, ""
}

// openTask reports whether the sync task a check created last is still open,
// with what names it for a notice: its issue, else its id. A task that is
// gone or done is not open. A pending task's issue LADO confirmed since is
// kept on the setting.
func (s *Service) openTask(ctx context.Context, settings domain.LadoUpstreamSync) (bool, string, error) {
	if settings.SyncTaskID == "" {
		return false, "", nil
	}
	task, ok, err := s.deps.Tasks.UpstreamSyncTask(ctx, settings.SyncTaskID)
	if err != nil {
		return false, "", errors.Errorf("read the sync task %s: %w", settings.SyncTaskID, err)
	}
	if !ok || domain.LadoUpstreamSyncTaskClosed(task.State()) {
		return false, "", nil
	}
	issue := settings.SyncIssueRef
	if task.IssueRef != "" && task.IssueRef != issue {
		issue = task.IssueRef
		if err := s.deps.Store.SetLadoUpstreamSyncTask(ctx, settings.ProjectID, task.ID, issue); err != nil {
			s.deps.Log.Warn("LADO could not keep the sync task's issue", "project", settings.ProjectID, "task", task.ID, "err", err)
		}
	}
	if issue != "" {
		return true, string(issue), nil
	}
	return true, string(settings.SyncTaskID), nil
}

// notify tells the project's orchestrator of the upstream's new commits,
// once per upstream commit.
func (s *Service) notify(ctx context.Context, settings domain.LadoUpstreamSync, found domain.LadoUpstreamSyncIssue, openTask string) error {
	now := s.now()
	_, err := s.deps.Notices.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{
		ProjectID: settings.ProjectID,
		Key:       NoticeKey(settings.ProjectID, found.UpstreamSHA),
		Text: domain.LadoNoticeUpstreamSyncIn(s.language(ctx), settings.Remote, settings.Branch,
			found.UpstreamSHA, found.NewCommits, len(found.OverlapFiles), openTask),
		OccurredAt: now,
		CreatedAt:  now,
	})
	if err != nil {
		return errors.Errorf("queue the upstream notice: %w", err)
	}
	return nil
}

// NoticeKey is the key of the notice of an upstream commit: one per project
// and commit.
func NoticeKey(project domain.ProjectID, upstreamSHA string) string {
	return "upstream_sync:" + string(project) + ":" + upstreamSHA
}

// intersect returns the paths in both sorted lists, sorted.
func intersect(a, b []string) []string {
	in := make(map[string]bool, len(b))
	for _, path := range b {
		in[path] = true
	}
	var out []string
	for _, path := range a {
		if in[path] {
			out = append(out, path)
		}
	}
	sort.Strings(out)
	return out
}
