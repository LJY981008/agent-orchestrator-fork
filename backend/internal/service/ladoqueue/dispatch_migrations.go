package ladoqueue

// The migration numbers a dispatch holds for its task (#128,
// docs/LJY-PRD/TDD.md §5.3). Parallel tasks that each add a migration to the
// same sequential track would otherwise pick the same next number, and a
// track whose runner allows no gaps out of order (migrations_lado) breaks the
// daemon that applied the other one first. Just before the first worker
// starts, LADO reserves one number per sequential track the plan adds to,
// above what the worker's base has there and above the project's other open
// reservations, and the workers' prompts name it (lado_shared_files.go).

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// migrationRepo is a repository whose tracks a dispatch reads: its place and
// the commits its worker's base names, the remote-tracking ref the worker
// starts from and the local branch, either empty when git could not read it.
type migrationRepo struct {
	place       repoPlace
	dispatchSHA string
	localSHA    string
}

// reserveMigrations makes the task's open reservations match the plan's
// sequential tracks and returns them (Store.EnsureLadoMigrations). held are
// the reservations the task holds already (ladotask.RunInput.Migrations).
//
// A track counts when one of the plan's affected_paths lies in it or names
// it (domain.LadoPlanMigrationTracks) and its files say it is sequential;
// its floor is the largest number the local branch or the remote-tracking
// ref has there, which ever is ahead (a project's local main can stand still
// for long). issue is the repository that holds the task's issue, read at
// dispatch; in a workspace, children are every child repository, and each
// the plan's paths lie in is read the same way.
//
// A repository whose base LADO cannot read at all is left out with a log and
// keeps what it held, so it starts its worker as before #128. A git listing
// or the write that failed returns the error, and the dispatch tries again
// later. A plan that names no track and a task that holds nothing write
// nothing.
func (s *Service) reserveMigrations(ctx context.Context, entry domain.LadoQueueEntry, task domain.LadoTask, plan domain.LadoPlan,
	held []domain.LadoMigrationReservation, issue migrationRepo, children []repoPlace, now time.Time) ([]domain.LadoMigrationReservation, error) {
	repos := []migrationRepo{issue}
	if children != nil {
		repos = s.migrationChildren(ctx, entry, task, plan.AffectedPaths, issue, children)
	}
	var requests []domain.LadoMigrationRequest
	skipped := map[string]bool{}
	for _, repo := range repos {
		name := strings.Trim(repo.place.relative, "/")
		globs := repoGlobs(plan.AffectedPaths, name)
		prefixes := migrationPrefixes(globs)
		if len(prefixes) == 0 {
			continue
		}
		revs := compactRevs(repo.dispatchSHA, repo.localSHA)
		if len(revs) == 0 {
			s.deps.Log.Warn("LADO reserves no migration number in a repository whose base it cannot read; the worker starts without one",
				"entry", entry.ID, "task", task.ID, "repo", name)
			skipped[name] = true
			continue
		}
		var files []string
		for _, rev := range revs {
			for _, prefix := range prefixes {
				listed, err := s.deps.Git.ListFiles(ctx, repo.place.dir, rev, prefix)
				if err != nil {
					return nil, errors.Errorf("list the migration files of %s: %w", repoName(name), err)
				}
				files = append(files, listed...)
			}
		}
		requests = append(requests, trackRequests(name, globs, domain.LadoMigrationTracks(files))...)
	}
	// What a repository LADO could not read held stays: its number is
	// above a floor one below it.
	for _, r := range held {
		if skipped[r.Repo] && !slices.ContainsFunc(requests, func(req domain.LadoMigrationRequest) bool {
			return req.Repo == r.Repo && req.Track == r.Track
		}) {
			requests = append(requests, domain.LadoMigrationRequest{Repo: r.Repo, Track: r.Track, Floor: r.Number - 1, Width: r.Width})
		}
	}
	if len(requests) == 0 && len(held) == 0 {
		return nil, nil
	}
	reserved, err := s.deps.Store.EnsureLadoMigrations(ctx, task.ID, requests, now)
	if err != nil {
		return nil, errors.Errorf("reserve the migration numbers of task %s: %w", task.ID, err)
	}
	for _, r := range reserved {
		s.deps.Log.Info("LADO holds a migration number for a task", "entry", entry.ID, "task", task.ID,
			"repo", r.Repo, "track", r.Track, "number", r.Number)
	}
	return reserved, nil
}

// migrationChildren returns the workspace's child repositories the plan's
// paths lie in, with the commits their worker's base names: the issue's
// repository as the dispatch read it, every other one read here. A child
// whose base does not resolve is read with no commit, which leaves it out.
func (s *Service) migrationChildren(ctx context.Context, entry domain.LadoQueueEntry, task domain.LadoTask, paths []string,
	issue migrationRepo, children []repoPlace) []migrationRepo {
	var repos []migrationRepo
	for _, child := range children {
		if len(migrationPrefixes(repoGlobs(paths, child.relative))) == 0 {
			continue
		}
		if strings.Trim(child.relative, "/") == strings.Trim(issue.place.relative, "/") {
			repos = append(repos, issue)
			continue
		}
		repo := migrationRepo{place: child}
		base, err := s.resolveBase(ctx, child)
		if err != nil {
			s.deps.Log.Warn("LADO could not tell which branch a queued task's repository starts from", "entry", entry.ID, "task", task.ID,
				"repo", child.relative, "problem", problem(err, "the base branch could not be resolved"))
			repos = append(repos, repo)
			continue
		}
		repo.dispatchSHA, _ = s.baseMove(ctx, entry, child.dir, base, domain.LadoPlanRevision{BaseRef: "refs/heads/" + base.Branch})
		repo.localSHA = s.localBase(ctx, entry, child.dir, base)
		repos = append(repos, repo)
	}
	return repos
}

// trackRequests asks for one number on each sequential track of tracks that
// globs, the plan's paths relative to the repository, add to.
func trackRequests(repo string, globs []string, tracks []domain.LadoMigrationTrack) []domain.LadoMigrationRequest {
	byFolder := map[string]domain.LadoMigrationTrack{}
	var folders []string
	for _, track := range tracks {
		if track.Kind != domain.LadoMigrationSequential {
			continue
		}
		byFolder[track.Folder] = track
		folders = append(folders, track.Folder)
	}
	named := domain.LadoPlanMigrationTracks(globs, folders)
	requests := make([]domain.LadoMigrationRequest, 0, len(named))
	for _, folder := range named {
		track := byFolder[folder]
		requests = append(requests, domain.LadoMigrationRequest{Repo: repo, Track: folder, Floor: track.Max, Width: track.Width})
	}
	return requests
}

// repoGlobs returns the plan's paths that lie in the repository at relative,
// relative to it: every path for a single repository (relative ""), and for a
// workspace child those whose leading segments are its folder (without
// case, as plan paths compare), with the folder cut off.
func repoGlobs(paths []string, relative string) []string {
	relative = strings.Trim(relative, "/")
	if relative == "" {
		return paths
	}
	folder := strings.Split(relative, "/")
	var globs []string
	for _, path := range paths {
		segments := strings.Split(strings.Trim(path, "/"), "/")
		if len(segments) <= len(folder) {
			continue
		}
		inside := true
		for i, segment := range folder {
			if !strings.EqualFold(segment, segments[i]) {
				inside = false
				break
			}
		}
		if inside {
			globs = append(globs, strings.Join(segments[len(folder):], "/"))
		}
	}
	return globs
}

// migrationPrefixes returns the folders under which a track the globs may
// name lies, each once: a glob's fixed leading segments up to the first that
// starts with "migrations". A track is a "migrations…" folder the glob's
// fixed part lies in, so every file of it is under that folder; a glob
// without one names no track.
func migrationPrefixes(globs []string) []string {
	var prefixes []string
	for _, glob := range globs {
		var fixed []string
		for _, segment := range strings.Split(strings.Trim(glob, "/"), "/") {
			if strings.ContainsAny(segment, "*?[") {
				break
			}
			fixed = append(fixed, segment)
			if strings.HasPrefix(strings.ToLower(segment), "migrations") {
				prefix := strings.Join(fixed, "/")
				if !slices.Contains(prefixes, prefix) {
					prefixes = append(prefixes, prefix)
				}
				break
			}
		}
	}
	return prefixes
}

// compactRevs returns the commits that are not empty, each once.
func compactRevs(revs ...string) []string {
	var out []string
	for _, rev := range revs {
		if rev != "" && !slices.Contains(out, rev) {
			out = append(out, rev)
		}
	}
	return out
}

// repoName names a repository in an error: its folder, or "the repository".
func repoName(relative string) string {
	if relative = strings.Trim(relative, "/"); relative != "" {
		return relative + "/"
	}
	return "the repository"
}
