package ladoskillproposal

// LADO fork: skill proposals of a workspace project (#239). A workspace's
// paths are relative to its root folder and start with the registered child
// folder they lie in (back/src/x.go), and each child is its own repository
// with its own skills and tracker. So the signals are grouped child by child:
// a task's affected paths and a knowledge note's sources name their child by
// that prefix, and the #237 rules (folder depth, shared folders, joining
// folders) apply inside each child, with the prefix taken off for the depth.
// A skill note names its repository itself (LadoSkillNote.Repo).
//
// A feature two children share is one proposal, not one in each: when the
// task sets of two children's create groups overlap by joinOverlap, the
// groups join under one base repository (the child with more merged tasks,
// then more folders, then the first name) and the others become
// OtherRepos. Only a child LADO read and whose origin a tracker can file in
// gets proposals; the root folder, a child without an origin and a child
// LADO could not read get none, and their signals are left out.

import (
	"cmp"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// repoSkills is what a run knows of a workspace project's repositories.
type repoSkills struct {
	// All are the workspace's registered child folders, sorted.
	All []string
	// Proposable are the children a skill may be proposed for, sorted:
	// read, and with an origin a tracker can file an issue in.
	Proposable []string
	// Skills are each repository's skills by their lower-case name, the root
	// folder's under domain.LadoSkillRepoRoot.
	Skills map[string]map[string]string
}

// newRepoSkills reads a workspace's skill list and child records.
func newRepoSkills(list domain.LadoSkillList, children []domain.WorkspaceRepoRecord) *repoSkills {
	r := &repoSkills{All: slices.Clone(list.Repos), Skills: map[string]map[string]string{}}
	slices.Sort(r.All)
	for _, ref := range list.Refs {
		if ref.Name == "" {
			continue
		}
		repo := ref.Repo
		if repo == "" {
			repo = domain.LadoSkillRepoRoot
		}
		if r.Skills[repo] == nil {
			r.Skills[repo] = map[string]string{}
		}
		r.Skills[repo][foldName(ref.Name)] = ref.Name
	}
	origins := map[string]string{}
	for _, c := range children {
		origins[c.RelativePath] = c.RepoOriginURL
	}
	for _, repo := range r.All {
		if repo == "" || repo == domain.LadoSkillRepoRoot || slices.Contains(list.Unread, repo) {
			continue
		}
		origin := origins[repo]
		if origin == "" {
			continue
		}
		if _, err := domain.LadoTrackerRepoFromOrigin(origin); err != nil {
			continue
		}
		r.Proposable = append(r.Proposable, repo)
	}
	return r
}

func (r *repoSkills) proposable(repo string) bool {
	return r != nil && slices.Contains(r.Proposable, repo)
}

// exists reports whether name is a skill of repo or of the root folder.
func (r *repoSkills) exists(repo, name string) bool {
	name = foldName(name)
	if _, ok := r.Skills[repo][name]; ok {
		return true
	}
	_, ok := r.Skills[domain.LadoSkillRepoRoot][name]
	return ok
}

// createNames are the names a new skill of repo cannot take: repo's skills
// and the root folder's.
func (r *repoSkills) createNames(repo string) map[string]string {
	out := map[string]string{}
	for name, canonical := range r.Skills[domain.LadoSkillRepoRoot] {
		out[name] = canonical
	}
	for name, canonical := range r.Skills[repo] {
		out[name] = canonical
	}
	return out
}

// repoOf is the child a workspace path lies in; "" for none.
func (r *repoSkills) repoOf(p string) string {
	repo, _, ok := domain.LadoPathRepo(p, r.All)
	if !ok {
		return ""
	}
	return repo
}

// foldersOf turns a plan's affected paths into the folders they change, as
// foldersOf does inside each proposable child, with the child's folder in
// front: back/src/x.go is the folder back/src when src is deep enough.
// Paths of the root folder and of other children are left out.
func (r *repoSkills) foldersOf(paths []string) []string {
	set := map[string]bool{}
	for _, p := range paths {
		p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
		for strings.HasPrefix(p, "./") {
			p = p[2:]
		}
		p = strings.TrimLeft(p, "/")
		repo, rest, ok := domain.LadoPathRepo(p, r.All)
		if !ok || !r.proposable(repo) {
			continue
		}
		if f := folderOf(rest); f != "" {
			set[repo+"/"+f] = true
		}
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

// repoNotes are the notes of the snapshot one repository's.
func repoNotes(notes []domain.LadoSkillNote, repo string) []domain.LadoSkillNote {
	var out []domain.LadoSkillNote
	for _, n := range notes {
		if n.Repo == repo {
			out = append(out, n)
		}
	}
	return out
}

// folderGroups forms the folder groups child by child, joins the ones of a
// feature two children share and attaches the knowledge notes relying on a
// file under a group's folders, each to its first group.
func (r *repoSkills) folderGroups(snap snapshot) []group {
	var all []group
	for _, repo := range r.Proposable {
		sub := snapshot{Notes: repoNotes(snap.Notes, repo)}
		for _, t := range snap.Tasks {
			var folders []string
			for _, f := range t.Folders {
				if r.repoOf(f) == repo {
					folders = append(folders, f)
				}
			}
			if len(folders) > 0 {
				sub.Tasks = append(sub.Tasks, mergedTask{ID: t.ID, Title: t.Title, Folders: folders})
			}
		}
		for _, g := range folderGroups(sub) {
			g.Repo = repo
			g.Target = domain.LadoSkillProposalRepoTarget(repo,
				domain.LadoSkillProposalTargetCreate+strings.TrimPrefix(g.Folders[0], repo+"/"))
			all = append(all, g)
		}
	}
	groups := joinRepos(all, snap.Tasks)
	for _, k := range snap.Knowledge {
		if i := slices.IndexFunc(groups, func(g group) bool { return reliesOn(k, g.Folders) }); i >= 0 {
			groups[i].Knowledge = append(groups[i].Knowledge, k)
		}
	}
	return groups
}

// joinRepos joins the create groups of different children whose task sets
// overlap by joinOverlap with the base group's: the group of most merged
// tasks, then most folders, then the first repository. The joined group is
// the base's, with the others' repositories as OtherRepos, their folders
// after its own, the tasks of all of them as tasks holds them, and only the
// base's candidate notes as notes, since one task takes one repository's
// notes; the others' candidate notes are Covered.
func joinRepos(groups []group, tasks []mergedTask) []group {
	ordered := slices.Clone(groups)
	slices.SortStableFunc(ordered, func(a, b group) int {
		return cmp.Or(cmp.Compare(len(b.Tasks), len(a.Tasks)), cmp.Compare(len(b.Folders), len(a.Folders)),
			cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Target, b.Target))
	})
	var clusters [][]group
	for _, g := range ordered {
		home := -1
		for i, c := range clusters {
			if slices.ContainsFunc(c, func(m group) bool { return m.Repo == g.Repo }) {
				continue
			}
			if overlap(taskSet(c[0]), taskSet(g)) >= joinOverlap {
				home = i
				break
			}
		}
		if home < 0 {
			clusters = append(clusters, []group{g})
			continue
		}
		clusters[home] = append(clusters[home], g)
	}
	out := make([]group, 0, len(clusters))
	for _, c := range clusters {
		base := c[0]
		if len(c) == 1 {
			out = append(out, base)
			continue
		}
		joined := group{Kind: groupFolder, Target: base.Target, Repo: base.Repo, Folders: slices.Clone(base.Folders), Notes: base.Notes}
		ids := taskSet(base)
		for _, m := range c[1:] {
			joined.OtherRepos = append(joined.OtherRepos, m.Repo)
			joined.Folders = append(joined.Folders, m.Folders...)
			joined.Covered = append(joined.Covered, m.Notes...)
			joined.Covered = append(joined.Covered, m.Covered...)
			for id := range taskSet(m) {
				ids[id] = true
			}
		}
		slices.Sort(joined.OtherRepos)
		for _, t := range tasks {
			if ids[t.ID] {
				joined.Tasks = append(joined.Tasks, t)
			}
		}
		out = append(out, joined)
	}
	return out
}

func taskSet(g group) map[domain.LadoTaskID]bool {
	out := make(map[domain.LadoTaskID]bool, len(g.Tasks))
	for _, t := range g.Tasks {
		out[t.ID] = true
	}
	return out
}

// nameGroups forms the name groups child by child: a name is new when
// neither the child nor the root folder has a skill of it.
func (r *repoSkills) nameGroups(snap snapshot, inFolder map[domain.LadoSkillNoteID]bool) []group {
	var out []group
	for _, repo := range r.Proposable {
		sub := snapshot{Notes: repoNotes(snap.Notes, repo), Skills: r.createNames(repo)}
		for _, g := range nameGroups(sub, inFolder) {
			g.Repo = repo
			g.Target = domain.LadoSkillProposalRepoTarget(repo, g.Target)
			out = append(out, g)
		}
	}
	return out
}

// updateGroups forms the update groups child by child, of the child's own
// skills.
func (r *repoSkills) updateGroups(snap snapshot) []group {
	var out []group
	for _, repo := range r.Proposable {
		sub := snapshot{Notes: repoNotes(snap.Notes, repo), Skills: r.Skills[repo]}
		for _, g := range updateGroups(sub) {
			g.Repo = repo
			g.Target = domain.LadoSkillProposalRepoTarget(repo, g.Target)
			out = append(out, g)
		}
	}
	return out
}

// sameRepos reports whether a proposal and a group share a repository: in a
// single repository project always.
func sameRepos(p domain.LadoSkillProposal, g group) bool {
	if p.Repo == g.Repo {
		return true
	}
	for _, repo := range append([]string{p.Repo}, p.OtherRepos...) {
		if repo == g.Repo || slices.Contains(g.OtherRepos, repo) {
			return true
		}
	}
	return false
}

// skillKey is how a new skill's name is told from others: the name alone in
// a single repository project, "<repo>/<name>" in a workspace.
func skillKey(repo, name string) string {
	return domain.LadoSkillDisplayName(repo, foldName(name))
}
