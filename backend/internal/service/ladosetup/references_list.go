package ladosetup

// LADO fork: a project's references with the repositories they were read
// from (#239). A single repository project lists what ProjectReferences
// lists. A workspace project lists its root folder and every registered
// child repository, read at the same time within one time limit; a
// repository LADO could not read is named in Unread instead of being taken
// for one without references. ProjectReferences and PlanSkillRefs stay until
// their callers use ReferenceList and SkillList.

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// ReferenceLimits bound reading a project's repositories: Timeout the whole
// list, Parallel how many repositories are read at a time. Zero or less
// uses referenceListTimeout and referenceListParallel.
type ReferenceLimits struct {
	Timeout  time.Duration
	Parallel int
}

// The default ReferenceLimits.
const (
	referenceListTimeout  = 5 * time.Second
	referenceListParallel = 4
)

// How long a repository's references are kept: a read one for a minute, one
// LADO could not read for ten seconds, so it is tried again soon.
const (
	repoRefsReadTTL   = 60 * time.Second
	repoRefsUnreadTTL = 10 * time.Second
)

// rootEntriesMax is the most folder entries read from a workspace's root
// folder for the skills and agents git does not track.
const rootEntriesMax = 200

func (s *Service) referenceLimits() ReferenceLimits {
	limits := s.deps.ReferenceLimits
	if limits.Timeout <= 0 {
		limits.Timeout = referenceListTimeout
	}
	if limits.Parallel <= 0 {
		limits.Parallel = referenceListParallel
	}
	return limits
}

// ReferenceList lists the skills, agents and instruction files of the
// project's repositories, sorted by path. known is false for a project that
// is unknown, archived or a scratch, and without Projects. A single
// repository project lists what ProjectReferences lists, with Repo "", and a
// git call that fails is an error. A workspace project is known even when
// none of its repositories could be read: its paths are relative to the
// workspace's root and Unread names the repositories that could not be read.
// Each repository's result is kept for a minute, or ten seconds when it
// could not be read; an error is not kept.
func (s *Service) ReferenceList(ctx context.Context, projectID domain.ProjectID) (list domain.LadoReferenceList, known bool, err error) {
	project, ok, err := s.referenceProject(ctx, projectID)
	if err != nil || !ok {
		return domain.LadoReferenceList{}, false, err
	}
	if project.Kind.WithDefault() == domain.ProjectKindScratch {
		return domain.LadoReferenceList{}, false, nil
	}
	if project.Path == "" {
		return domain.LadoReferenceList{}, false, errors.New("the project has no folder")
	}
	limits := s.referenceLimits()
	ctx, cancel := context.WithTimeout(ctx, limits.Timeout)
	defer cancel()
	rulesFile := normalizeRepoPath(project.Config.AgentRulesFile)
	if project.Kind.WithDefault() != domain.ProjectKindWorkspace {
		read := repoRead{project: projectID, dir: project.Path, rulesFile: rulesFile}
		e, ok := s.repoRefs.get(read.key(), s.deps.Clock())
		if !ok {
			refs, err := s.singleRepoReferences(ctx, read, limits.Timeout)
			if err != nil {
				return domain.LadoReferenceList{}, false, err
			}
			e = repoRefEntry{refs: refs}
			s.repoRefs.put(read.key(), e, s.deps.Clock())
		}
		return domain.LadoReferenceList{Refs: slices.Clone(e.refs)}, true, nil
	}
	return s.workspaceReferences(ctx, project, rulesFile, limits)
}

// SkillList lists the skills of ReferenceList, both tools' copies. A known
// project without skills has an empty list, so every name a plan gives it is
// unknown unless a repository could not be read.
func (s *Service) SkillList(ctx context.Context, projectID domain.ProjectID) (list domain.LadoSkillList, known bool, err error) {
	refs, known, err := s.ReferenceList(ctx, projectID)
	if err != nil || !known {
		return domain.LadoSkillList{}, false, err
	}
	list = domain.LadoSkillList{Refs: []domain.LadoSkillRef{}, Workspace: refs.Workspace, Repos: refs.Repos, Unread: refs.Unread}
	for _, ref := range refs.Refs {
		if ref.Kind == domain.LadoSetupKindSkill {
			list.Refs = append(list.Refs, domain.LadoSkillRef{Name: ref.Name, Path: ref.Path, Repo: ref.Repo, Untracked: ref.Untracked})
		}
	}
	return list, true, nil
}

// referenceProject finds a project that is registered and not archived.
func (s *Service) referenceProject(ctx context.Context, projectID domain.ProjectID) (domain.ProjectRecord, bool, error) {
	if s.deps.Projects == nil || projectID == "" {
		return domain.ProjectRecord{}, false, nil
	}
	records, err := s.deps.Projects.ListProjects(ctx)
	if err != nil {
		return domain.ProjectRecord{}, false, err
	}
	for _, p := range records {
		if domain.ProjectID(p.ID) == projectID {
			if !p.ArchivedAt.IsZero() {
				return domain.ProjectRecord{}, false, nil
			}
			return p, true, nil
		}
	}
	return domain.ProjectRecord{}, false, nil
}

// repoRead is one repository ReferenceList reads.
type repoRead struct {
	project domain.ProjectID
	// repo is the reference's Repo: "", domain.LadoSkillRepoRoot or the
	// child's folder.
	repo string
	// dir is the repository's folder on this computer.
	dir string
	// rulesFile is the project's agentRulesFile, left out of the root's
	// instruction files; "" for a child.
	rulesFile string
	// children are the workspace's child folders, whose files the root's
	// git may also list.
	children []string
	// needsInit marks a child that is no git repository yet.
	needsInit bool
}

func (r repoRead) key() repoRefKey {
	return repoRefKey{project: r.project, repo: r.repo, dir: r.dir, rulesFile: r.rulesFile, children: strings.Join(r.children, "\x00")}
}

// singleRepoReferences reads a single repository project: the files git
// tracks, as ProjectReferences lists them.
func (s *Service) singleRepoReferences(ctx context.Context, r repoRead, timeout time.Duration) ([]domain.LadoProjectReference, error) {
	tracked, err := s.listTracked(ctx, r.dir, timeout)
	if err != nil {
		return nil, err
	}
	return trackedReferences(r, tracked), nil
}

// trackedReferences turns the paths git tracks in r into references, with
// Repo and Path as the workspace's root sees them.
func trackedReferences(r repoRead, tracked []string) []domain.LadoProjectReference {
	var refs []domain.LadoProjectReference
	for _, rel := range tracked {
		if !plainRepoPath(rel) {
			continue
		}
		if r.repo == domain.LadoSkillRepoRoot {
			if _, _, inChild := domain.LadoPathRepo(rel, r.children); inChild {
				// The child's own read lists it.
				continue
			}
		}
		ref, ok := referenceKind(rel)
		if !ok {
			continue
		}
		if ref.Kind == domain.LadoSetupKindInstructions && r.rulesFile != "" && rel == r.rulesFile {
			// AO already puts the agent rules file's text into the
			// instructions.
			continue
		}
		refs = append(refs, r.reference(ref, rel))
	}
	return refs
}

// reference completes ref, found at rel inside r: its name and description,
// its repository and its path from the workspace's root.
func (r repoRead) reference(ref domain.LadoProjectReference, rel string) domain.LadoProjectReference {
	ref.Repo = r.repo
	if r.repo != "" && r.repo != domain.LadoSkillRepoRoot {
		ref.Path = r.repo + "/" + rel
	}
	if ref.Kind == domain.LadoSetupKindInstructions {
		ref.Name = ref.Path
		return ref
	}
	ref.Name, ref.Description = readReference(filepath.Join(r.dir, filepath.FromSlash(rel)), ref.Name)
	return ref
}

// workspaceReferences reads a workspace's root folder and its registered
// children, limits.Parallel at a time, until ctx ends.
func (s *Service) workspaceReferences(ctx context.Context, project domain.ProjectRecord, rulesFile string, limits ReferenceLimits) (domain.LadoReferenceList, bool, error) {
	records, err := s.deps.Projects.ListWorkspaceRepos(ctx, project.ID)
	if err != nil {
		return domain.LadoReferenceList{}, false, err
	}
	projectID := domain.ProjectID(project.ID)
	list := domain.LadoReferenceList{Workspace: true, Repos: []string{}}
	var reads []repoRead
	for _, rec := range records {
		rel := strings.Trim(filepath.ToSlash(rec.RelativePath), "/")
		if !validChildFolder(rel) {
			s.deps.Log.Warn("lado references: a workspace child has no usable folder", "project", project.ID, "relative_path", rec.RelativePath)
			continue
		}
		if slices.Contains(list.Repos, rel) {
			continue
		}
		list.Repos = append(list.Repos, rel)
		reads = append(reads, repoRead{
			project: projectID, repo: rel, dir: rec.SourcePathUnder(project.Path),
			needsInit: rec.GitStatus.WithDefault() == domain.GitStatusNeedsInit,
		})
	}
	sort.Strings(list.Repos)
	reads = append(reads, repoRead{project: projectID, repo: domain.LadoSkillRepoRoot, dir: project.Path, rulesFile: rulesFile, children: list.Repos})

	results := make([]repoRefEntry, len(reads))
	slots := make(chan struct{}, limits.Parallel)
	var wg sync.WaitGroup
	for i, r := range reads {
		if e, ok := s.repoRefs.get(r.key(), s.deps.Clock()); ok {
			results[i] = e
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			held := false
			// A read takes a slot just before it calls git, so a root
			// folder without git and a child that needs git init never
			// wait for one.
			gitList := func(ctx context.Context, dir string, timeout time.Duration) ([]string, error) {
				select {
				case slots <- struct{}{}:
					held = true
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return s.listTracked(ctx, dir, timeout)
			}
			refs, err := s.readWorkspaceRepo(ctx, r, gitList, limits.Timeout)
			if held {
				<-slots
			}
			results[i] = s.keepRepoRefs(ctx, r, repoRefEntry{refs: refs, unread: err != nil}, err)
		}()
	}
	wg.Wait()
	for i, e := range results {
		if e.unread {
			list.Unread = append(list.Unread, reads[i].repo)
			continue
		}
		list.Refs = append(list.Refs, e.refs...)
	}
	sort.Slice(list.Refs, func(i, j int) bool { return list.Refs[i].Path < list.Refs[j].Path })
	sort.Strings(list.Unread)
	return list, true, nil
}

// keepRepoRefs keeps a repository's result and logs why it could not be
// read. A read the caller gave up on is not kept.
func (s *Service) keepRepoRefs(ctx context.Context, r repoRead, e repoRefEntry, err error) repoRefEntry {
	if err != nil {
		s.deps.Log.Warn("lado references: a workspace repository could not be read", "project", r.project, "repo", r.repo, "err", err)
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		s.repoRefs.put(r.key(), e, s.deps.Clock())
	}
	return e
}

// readWorkspaceRepo reads one repository of a workspace, calling git
// through listTracked. A child must be a
// git repository of its own: one that needs git init, has no .git or whose
// git fails is an error. The root folder follows the root rule: one without
// .git is read from its folders without git, all of it untracked; one with
// .git lists what git tracks and adds what only its folders have as
// untracked, and its git failing is an error.
func (s *Service) readWorkspaceRepo(ctx context.Context, r repoRead, listTracked func(context.Context, string, time.Duration) ([]string, error), timeout time.Duration) ([]domain.LadoProjectReference, error) {
	if r.needsInit {
		return nil, errors.New("the repository needs git init")
	}
	hasGit := false
	if _, err := os.Lstat(filepath.Join(r.dir, ".git")); err == nil {
		hasGit = true
	}
	if r.repo != domain.LadoSkillRepoRoot {
		if !hasGit {
			return nil, errors.New("the repository's folder has no .git")
		}
		tracked, err := listTracked(ctx, r.dir, timeout)
		if err != nil {
			return nil, err
		}
		return trackedReferences(r, tracked), nil
	}
	if info, err := os.Stat(r.dir); err != nil || !info.IsDir() {
		return nil, errors.New("the workspace's root folder is missing")
	}
	var refs []domain.LadoProjectReference
	tracked := map[string]bool{}
	if hasGit {
		files, err := listTracked(ctx, r.dir, timeout)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			tracked[f] = true
		}
		refs = trackedReferences(r, files)
	}
	for _, rel := range folderSetupFiles(r.dir) {
		if tracked[rel] || !plainRepoPath(rel) {
			continue
		}
		ref, ok := referenceKind(rel)
		if !ok {
			continue
		}
		ref = r.reference(ref, rel)
		ref.Untracked = true
		refs = append(refs, ref)
	}
	return refs, nil
}

// folderSetupFiles lists the skills and agents a folder holds without git:
// .claude/skills/<name>/SKILL.md, .agents/skills/<name>/SKILL.md and
// .claude/agents/<name>.md, relative and with slashes. It follows no link
// and looks at most at rootEntriesMax folder entries.
func folderSetupFiles(dir string) []string {
	budget := rootEntriesMax
	var out []string
	for _, base := range []string{".claude/skills", ".agents/skills"} {
		for _, entry := range plainFolderEntries(dir, base, &budget) {
			if !entry.IsDir() {
				continue
			}
			rel := base + "/" + entry.Name() + "/SKILL.md"
			if plainFile(filepath.Join(dir, filepath.FromSlash(rel))) {
				out = append(out, rel)
			}
		}
	}
	for _, entry := range plainFolderEntries(dir, ".claude/agents", &budget) {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".md") {
			out = append(out, ".claude/agents/"+entry.Name())
		}
	}
	return out
}

// plainFolderEntries reads up to *budget entries of dir/rel when no folder
// on the way is a link, and takes what it read off *budget.
func plainFolderEntries(dir, rel string, budget *int) []fs.DirEntry {
	if *budget <= 0 {
		return nil
	}
	at := dir
	for _, segment := range strings.Split(rel, "/") {
		at = filepath.Join(at, segment)
		info, err := os.Lstat(at)
		if err != nil || !info.IsDir() {
			return nil
		}
	}
	f, err := os.Open(at)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	entries, _ := f.ReadDir(*budget)
	*budget -= len(entries)
	return entries
}

// plainFile reports a regular file that is not a link.
func plainFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

// validChildFolder accepts a child repository's folder relative to the
// workspace's root that stays inside it and is not the root.
func validChildFolder(rel string) bool {
	if rel == "" || !plainRepoPath(rel) || strings.ContainsRune(rel, '\\') {
		return false
	}
	for _, segment := range strings.Split(rel, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// repoRefCache keeps each repository's last read, with when it was read.
type repoRefCache struct {
	mu      sync.Mutex
	entries map[repoRefKey]repoRefEntry
}

// repoRefKey names a repository read: the project, the repository and
// everything the result depends on.
type repoRefKey struct {
	project   domain.ProjectID
	repo      string
	dir       string
	rulesFile string
	children  string
}

type repoRefEntry struct {
	refs   []domain.LadoProjectReference
	unread bool
	at     time.Time
}

func (e repoRefEntry) ttl() time.Duration {
	if e.unread {
		return repoRefsUnreadTTL
	}
	return repoRefsReadTTL
}

func (c *repoRefCache) get(key repoRefKey, now time.Time) (repoRefEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok || now.Before(e.at) || now.Sub(e.at) >= e.ttl() {
		return repoRefEntry{}, false
	}
	return e, true
}

func (c *repoRefCache) put(key repoRefKey, e repoRefEntry, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[repoRefKey]repoRefEntry{}
	}
	// Stale entries go, so the map stays as large as the repositories read
	// within a minute.
	for other, old := range c.entries {
		if now.Before(old.at) || now.Sub(old.at) >= old.ttl() {
			delete(c.entries, other)
		}
	}
	e.at = now
	c.entries[key] = e
}
