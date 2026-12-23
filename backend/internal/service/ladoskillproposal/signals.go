package ladoskillproposal

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

const (
	// sharedFolderTasks is the number of tasks in the window from which a
	// folder more than half of them changed counts as shared and is dropped.
	sharedFolderTasks = 8
	// joinOverlap is the least overlap (intersection over union) of a
	// folder's task set with a group's first folder's for the folder to
	// join the group.
	joinOverlap = 0.5
	// minFolderDepth is the least depth of a folder that may form a group.
	minFolderDepth = 2
	// minUpdateTasks is the least number of distinct tasks an update group's
	// notes come from.
	minUpdateTasks = 2
	// signalTitleMax bounds a signal's title, in runes.
	signalTitleMax = 120
)

// skippedRoots are the top folders whose changes never make a feature: the
// agents' own instructions and CI.
var skippedRoots = map[string]bool{".claude": true, ".agents": true, ".codex": true, ".github": true}

// mergedTask is one merged task of the window with the folders its approved
// plan changed.
type mergedTask struct {
	ID      domain.LadoTaskID
	Title   string
	Folders []string
}

// snapshot is what a run read of a project's signals.
type snapshot struct {
	// Tasks are the merged tasks, newest first.
	Tasks []mergedTask
	// Truncated reports that the window held more execution records than
	// LadoSkillProposalExecutionMax.
	Truncated bool
	// Notes are the open update and candidate notes of the window, newest
	// first, without the ones that hold a secret.
	Notes []domain.LadoSkillNote
	// Knowledge are the project's knowledge notes with their sources.
	Knowledge []ladoknowledge.SourceNote
	// Skills are the repository's skills by their lower-case name; nil in a
	// workspace.
	Skills map[string]string
	// Repos is set in a workspace project: then the tasks' folders start
	// with their child's folder and the groups are formed child by child
	// (repos.go).
	Repos *repoSkills
}

// groupKind tells how a group was formed.
type groupKind int

const (
	groupFolder groupKind = iota
	groupName
	groupUpdate
)

// group is a set of signals about one feature.
type group struct {
	Kind groupKind
	// Target is the proposal's TargetKey.
	Target string
	// Skill is the skill an update group fixes or the name a name group's
	// candidates proposed; empty for a folder group.
	Skill string
	// Folders are a folder group's folders, the first the strongest.
	Folders []string
	// Repo is the workspace child the proposal is filed in and OtherRepos
	// the other children a joined folder group's feature touches; both
	// empty in a single repository project.
	Repo       string
	OtherRepos []string
	Tasks      []mergedTask
	Knowledge  []ladoknowledge.SourceNote
	Notes      []domain.LadoSkillNote
	// Covered are the candidate notes of the other children's groups a
	// joined folder group took in. They are not its signals, since an
	// approval assigns one child's notes to its task, but they count as its
	// candidate reports and form no name group of their own.
	Covered []domain.LadoSkillNote
}

// proposalKind is the kind of the proposal the group makes.
func (g group) proposalKind() domain.LadoSkillProposalKind {
	if g.Kind == groupUpdate {
		return domain.LadoSkillProposalUpdate
	}
	return domain.LadoSkillProposalCreate
}

// signals lists every signal of the group: tasks, then knowledge notes, then
// skill notes.
func (g group) signals() []domain.LadoSkillSignal {
	out := make([]domain.LadoSkillSignal, 0, len(g.Tasks)+len(g.Knowledge)+len(g.Notes))
	for _, t := range g.Tasks {
		out = append(out, taskSignal(t))
	}
	for _, k := range g.Knowledge {
		out = append(out, knowledgeSignal(k))
	}
	for _, n := range g.Notes {
		out = append(out, noteSignal(n))
	}
	return out
}

func taskSignal(t mergedTask) domain.LadoSkillSignal {
	return domain.LadoSkillSignal{Kind: domain.LadoSkillSignalTask, Ref: string(t.ID), Title: clip(t.Title, signalTitleMax)}
}

func knowledgeSignal(k ladoknowledge.SourceNote) domain.LadoSkillSignal {
	return domain.LadoSkillSignal{Kind: domain.LadoSkillSignalKnowledge, Ref: k.Slug, Title: clip(k.Title, signalTitleMax)}
}

func noteSignal(n domain.LadoSkillNote) domain.LadoSkillSignal {
	title := n.Skill
	if n.Wrong != "" {
		title += ": " + n.Wrong
	}
	return domain.LadoSkillSignal{Kind: domain.LadoSkillSignalNote, Ref: noteRef(n.ID), Title: clip(title, signalTitleMax)}
}

func noteRef(id domain.LadoSkillNoteID) string { return strconv.FormatInt(int64(id), 10) }

// collect reads the signals of a single repository project.
func (s *Service) collect(ctx context.Context, project domain.ProjectID, settings domain.LadoSkillProposalSettings, skills map[string]string) (snapshot, error) {
	return s.collectSet(ctx, project, settings, skillSet{Names: skills})
}

// collectSet reads the project's signals of the settings' window.
func (s *Service) collectSet(ctx context.Context, project domain.ProjectID, settings domain.LadoSkillProposalSettings, skills skillSet) (snapshot, error) {
	since := s.now().Add(-time.Duration(settings.WindowDays) * 24 * time.Hour)
	snap := snapshot{Skills: skills.Names, Repos: skills.Repos}
	tasks, truncated, err := s.mergedTasks(ctx, project, since, skills.Repos)
	if err != nil {
		return snapshot{}, err
	}
	snap.Tasks, snap.Truncated = tasks, truncated
	notes, err := s.deps.Store.LadoSkillNotes(ctx, project)
	if err != nil {
		return snapshot{}, errors.Errorf("read the skill notes of %s: %w", project, err)
	}
	snap.Notes = windowNotes(notes, since)
	knowledge, err := s.deps.Knowledge.SourceNotes(ctx, project)
	if err != nil {
		return snapshot{}, errors.Errorf("read the knowledge notes of %s: %w", project, err)
	}
	for _, k := range knowledge {
		if secret(k.Slug, k.Title) {
			continue
		}
		snap.Knowledge = append(snap.Knowledge, k)
	}
	return snap, nil
}

// mergedTasks reads the newest LadoSkillProposalExecutionMax execution
// records of the window and keeps, for each task not cancelled, its newest
// merged execution with the folders its plan changed. A task whose plan LADO
// cannot read is left out and logged. In a workspace the folders start
// with their child's folder.
func (s *Service) mergedTasks(ctx context.Context, project domain.ProjectID, since time.Time, repos *repoSkills) ([]mergedTask, bool, error) {
	execs, err := s.deps.Store.ListLadoMetricsExecutions(ctx, project, since, domain.LadoSkillProposalExecutionMax+1)
	if err != nil {
		return nil, false, errors.Errorf("read the task records of %s: %w", project, err)
	}
	truncated := len(execs) > domain.LadoSkillProposalExecutionMax
	if truncated {
		execs = execs[:domain.LadoSkillProposalExecutionMax]
	}
	sessions := make([]domain.SessionID, 0, len(execs))
	for _, e := range execs {
		sessions = append(sessions, e.SessionID)
	}
	prs, err := s.deps.Store.ListLadoMetricsPRs(ctx, sessions)
	if err != nil {
		return nil, false, errors.Errorf("read the pull requests of %s: %w", project, err)
	}
	merged := map[domain.SessionID]string{}
	for _, pr := range prs {
		if pr.State != domain.PRStateMerged && pr.SettledPRState != string(domain.PRStateMerged) {
			continue
		}
		if _, ok := merged[pr.SessionID]; !ok || merged[pr.SessionID] == "" {
			merged[pr.SessionID] = pr.Title
		}
	}
	seen := map[domain.LadoTaskID]bool{}
	plans := map[domain.LadoPlanRevisionID][]string{}
	var out []mergedTask
	for _, e := range execs {
		if e.TaskID == "" || seen[e.TaskID] || !e.TaskCancelledAt.IsZero() {
			continue
		}
		title, isMerged := merged[e.SessionID]
		if !isMerged && e.SettledPRState != string(domain.PRStateMerged) {
			continue
		}
		seen[e.TaskID] = true
		folders, ok := plans[e.RevisionID]
		if !ok {
			folders = s.planFolders(ctx, project, e, repos)
			plans[e.RevisionID] = folders
		}
		if len(folders) == 0 {
			continue
		}
		if secret(title) {
			title = ""
		}
		out = append(out, mergedTask{ID: e.TaskID, Title: title, Folders: folders})
	}
	return out, truncated, nil
}

// planFolders reads the folders an execution's approved plan changed; nil,
// logged, when the plan cannot be read.
func (s *Service) planFolders(ctx context.Context, project domain.ProjectID, e domain.LadoMetricsExecution, repos *repoSkills) []string {
	if e.RevisionID == "" {
		s.deps.Log.Warn("lado skill proposal: task without a plan revision left out", "project", project, "task", e.TaskID)
		return nil
	}
	plan, err := s.deps.Plans.SkillPlan(ctx, e.RevisionID)
	if err != nil {
		s.deps.Log.Warn("lado skill proposal: task whose plan cannot be read left out", "project", project, "task", e.TaskID, "revision", e.RevisionID, "error", err)
		return nil
	}
	if repos != nil {
		return repos.foldersOf(plan.AffectedPaths)
	}
	return foldersOf(plan.AffectedPaths)
}

// windowNotes keeps the open update and candidate notes reported in the
// window, newest first, without the ones that hold a secret.
func windowNotes(notes []domain.LadoSkillNote, since time.Time) []domain.LadoSkillNote {
	var out []domain.LadoSkillNote
	for _, n := range notes {
		if n.State != domain.LadoSkillNoteOpen || n.CreatedAt.Before(since) {
			continue
		}
		if n.Kind != domain.LadoSkillNoteUpdate && n.Kind != domain.LadoSkillNoteCandidate {
			continue
		}
		if strings.TrimSpace(n.Skill) == "" || secret(n.Skill, n.Wrong, n.Right) {
			continue
		}
		out = append(out, n)
	}
	slices.SortStableFunc(out, func(a, b domain.LadoSkillNote) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
	})
	return out
}

// foldersOf turns a plan's affected paths into the folders they change,
// sorted and without repeats: a glob's fixed beginning (its folder when the
// beginning ends inside a name), a file's parent folder. Folders shallower
// than two levels and the ones under .claude, .agents, .codex and .github
// are left out.
func foldersOf(paths []string) []string {
	set := map[string]bool{}
	for _, p := range paths {
		if f := folderOf(p); f != "" {
			set[f] = true
		}
	}
	out := make([]string, 0, len(set))
	for f := range set {
		out = append(out, f)
	}
	slices.Sort(out)
	return out
}

func folderOf(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	p = strings.TrimLeft(p, "/")
	if p == "" {
		return ""
	}
	var dir string
	if i := strings.IndexAny(p, "*?[{"); i >= 0 {
		prefix := p[:i]
		if prefix == "" || strings.HasSuffix(prefix, "/") {
			dir = strings.TrimSuffix(prefix, "/")
		} else {
			dir = parentOf(prefix)
		}
	} else if strings.HasSuffix(p, "/") {
		dir = strings.TrimSuffix(p, "/")
	} else {
		dir = parentOf(p)
	}
	if dir == "" {
		return ""
	}
	dir = path.Clean(dir)
	if dir == "." || strings.HasPrefix(dir, "..") {
		return ""
	}
	parts := strings.Split(dir, "/")
	if len(parts) < minFolderDepth || skippedRoots[parts[0]] {
		return ""
	}
	return dir
}

func parentOf(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}

// under reports whether a repository path is the folder or inside it.
func under(file, folder string) bool {
	file = strings.TrimLeft(strings.TrimPrefix(strings.TrimSpace(file), "./"), "/")
	return file == folder || strings.HasPrefix(file, folder+"/")
}

// usedSignals are, by target, the signal keys of approved and rejected
// proposals: a later run does not count them again for the same target.
// Stale proposals leave their signals unused.
type usedSignals []domain.LadoSkillProposal

// holding are the proposals that hold their target: pending ones and
// approved ones whose task is still open.
type holding []domain.LadoSkillProposal

// sameTarget reports whether a proposal is about the group's target: the
// same skill for an update; for a create, a shared folder or the same name.
// In a workspace a skill is the same only in a shared repository, the
// proposal's or one of its OtherRepos; a folder starts with its child's
// folder, so a shared folder finds a joined proposal whatever its base.
func sameTarget(p domain.LadoSkillProposal, g group) bool {
	if p.Kind != g.proposalKind() {
		return false
	}
	switch g.Kind {
	case groupUpdate:
		return sameRepos(p, g) && strings.EqualFold(p.Skill, g.Skill)
	case groupName:
		return p.TargetKey == g.Target || (p.Skill != "" && sameRepos(p, g) && strings.EqualFold(p.Skill, g.Skill))
	}
	for _, f := range p.Folders {
		if slices.Contains(g.Folders, f) {
			return true
		}
	}
	return p.TargetKey == g.Target
}

// keys are the signal keys the proposals of the group's target used.
func (u usedSignals) keys(g group) map[string]bool {
	out := map[string]bool{}
	for _, p := range u {
		if (p.State != domain.LadoSkillProposalApproved && p.State != domain.LadoSkillProposalRejected) || !sameTarget(p, g) {
			continue
		}
		for _, sig := range p.Signals {
			out[sig.Key()] = true
		}
	}
	return out
}

// holds reports whether a proposal holds the group's target.
func (h holding) holds(g group) bool {
	for _, p := range h {
		if sameTarget(p, g) {
			return true
		}
	}
	return false
}

// without leaves out of the group the signals in used.
func (g group) without(used map[string]bool) group {
	if len(used) == 0 {
		return g
	}
	g.Tasks = slices.DeleteFunc(slices.Clone(g.Tasks), func(t mergedTask) bool { return used[taskSignal(t).Key()] })
	g.Knowledge = slices.DeleteFunc(slices.Clone(g.Knowledge), func(k ladoknowledge.SourceNote) bool { return used[knowledgeSignal(k).Key()] })
	g.Notes = slices.DeleteFunc(slices.Clone(g.Notes), func(n domain.LadoSkillNote) bool { return used[noteSignal(n).Key()] })
	g.Covered = slices.DeleteFunc(slices.Clone(g.Covered), func(n domain.LadoSkillNote) bool { return used[noteSignal(n).Key()] })
	return g
}

// capNotes keeps the group's newest LadoSkillProposalNotesPerGroup notes.
func (g group) capNotes() group {
	if len(g.Notes) > domain.LadoSkillProposalNotesPerGroup {
		g.Notes = g.Notes[:domain.LadoSkillProposalNotesPerGroup]
	}
	return g
}

// judge forms the project's groups, leaves out of each the signals proposals
// of its target already used, and returns the ones that reach the
// thresholds, strongest first.
func judge(snap snapshot, settings domain.LadoSkillProposalSettings, used usedSignals) []group {
	var out []group
	inFolder := map[domain.LadoSkillNoteID]bool{}
	for _, g := range snap.folderGroups() {
		keys := used.keys(g)
		g = g.without(keys).capNotes()
		reaches := folderReaches(g, settings)
		// The notes a joined group covers are not its signals, so a decided
		// proposal of its target does not record them: they stay covered
		// while it is decided, or they would propose the feature again in
		// another child.
		if reaches || len(keys) > 0 {
			for _, n := range g.Covered {
				inFolder[n.ID] = true
			}
		}
		if !reaches {
			continue
		}
		for _, n := range g.Notes {
			inFolder[n.ID] = true
		}
		out = append(out, g)
	}
	for _, g := range snap.nameGroups(inFolder) {
		g = g.without(used.keys(g)).capNotes()
		if distinctTasks(g.Notes) >= settings.MinReports {
			out = append(out, g)
		}
	}
	for _, g := range snap.updateGroups() {
		g = g.without(used.keys(g)).capNotes()
		if len(g.Notes) >= settings.MinReports && distinctTasks(g.Notes) >= minUpdateTasks {
			out = append(out, g)
		}
	}
	strongestFirst(out)
	return out
}

// folderGroups, nameGroups and updateGroups form the snapshot's groups, in a
// workspace child by child.
func (snap snapshot) folderGroups() []group {
	if snap.Repos != nil {
		return snap.Repos.folderGroups(snap)
	}
	return folderGroups(snap)
}

func (snap snapshot) nameGroups(inFolder map[domain.LadoSkillNoteID]bool) []group {
	if snap.Repos != nil {
		return snap.Repos.nameGroups(snap, inFolder)
	}
	return nameGroups(snap, inFolder)
}

func (snap snapshot) updateGroups() []group {
	if snap.Repos != nil {
		return snap.Repos.updateGroups(snap)
	}
	return updateGroups(snap)
}

// folderReaches: enough merged tasks and a sign that there is knowledge to
// keep, enough knowledge notes or a candidate report, its own or one a
// joined group covers.
func folderReaches(g group, settings domain.LadoSkillProposalSettings) bool {
	return len(g.Tasks) >= settings.MinTasks && (len(g.Knowledge) >= settings.MinNotes || len(g.Notes)+len(g.Covered) >= 1)
}

// strongestFirst sorts groups by their number of signals, then target.
func strongestFirst(groups []group) {
	slices.SortStableFunc(groups, func(a, b group) int {
		return cmp.Or(cmp.Compare(len(b.signals()), len(a.signals())), cmp.Compare(a.Target, b.Target))
	})
}

func distinctTasks(notes []domain.LadoSkillNote) int {
	set := map[domain.LadoTaskID]bool{}
	for _, n := range notes {
		if n.TaskID != "" {
			set[n.TaskID] = true
		}
	}
	return len(set)
}

// folderGroups groups the merged tasks by the folders they changed and
// attaches to each group the knowledge notes relying on a file under its
// folders and the candidate notes its tasks reported.
func folderGroups(snap snapshot) []group {
	byFolder := map[string]map[domain.LadoTaskID]bool{}
	for _, t := range snap.Tasks {
		for _, f := range t.Folders {
			if byFolder[f] == nil {
				byFolder[f] = map[domain.LadoTaskID]bool{}
			}
			byFolder[f][t.ID] = true
		}
	}
	if len(snap.Tasks) >= sharedFolderTasks {
		for f, tasks := range byFolder {
			if len(tasks)*2 > len(snap.Tasks) {
				delete(byFolder, f)
			}
		}
	}
	folders := make([]string, 0, len(byFolder))
	for f := range byFolder {
		folders = append(folders, f)
	}
	slices.SortFunc(folders, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(byFolder[b]), len(byFolder[a])), cmp.Compare(a, b))
	})
	type building struct {
		folders []string
		tasks   map[domain.LadoTaskID]bool
	}
	var built []*building
	for _, f := range folders {
		var home *building
		for _, b := range built {
			if overlap(byFolder[b.folders[0]], byFolder[f]) >= joinOverlap {
				home = b
				break
			}
		}
		if home == nil {
			home = &building{tasks: map[domain.LadoTaskID]bool{}}
			built = append(built, home)
		}
		home.folders = append(home.folders, f)
		for id := range byFolder[f] {
			home.tasks[id] = true
		}
	}
	groups := make([]group, 0, len(built))
	for _, b := range built {
		g := group{Kind: groupFolder, Target: domain.LadoSkillProposalTargetCreate + b.folders[0], Folders: b.folders}
		for _, t := range snap.Tasks {
			if b.tasks[t.ID] {
				g.Tasks = append(g.Tasks, t)
			}
		}
		groups = append(groups, g)
	}
	for _, k := range snap.Knowledge {
		if i := slices.IndexFunc(groups, func(g group) bool { return reliesOn(k, g.Folders) }); i >= 0 {
			groups[i].Knowledge = append(groups[i].Knowledge, k)
		}
	}
	for _, n := range snap.Notes {
		if n.Kind != domain.LadoSkillNoteCandidate || n.TaskID == "" {
			continue
		}
		if i := slices.IndexFunc(groups, func(g group) bool {
			return slices.ContainsFunc(g.Tasks, func(t mergedTask) bool { return t.ID == n.TaskID })
		}); i >= 0 {
			groups[i].Notes = append(groups[i].Notes, n)
		}
	}
	return groups
}

func reliesOn(k ladoknowledge.SourceNote, folders []string) bool {
	for _, src := range k.Sources {
		for _, f := range folders {
			if under(src, f) {
				return true
			}
		}
	}
	return false
}

// overlap is the size of the intersection over the size of the union.
func overlap(a, b map[domain.LadoTaskID]bool) float64 {
	inter := 0
	for id := range a {
		if b[id] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// nameGroups groups the candidate notes outside the folder groups that reach
// the thresholds by the name they propose, leaving out names that are
// already skills.
func nameGroups(snap snapshot, inFolder map[domain.LadoSkillNoteID]bool) []group {
	byName := map[string]*group{}
	var names []string
	for _, n := range snap.Notes {
		if n.Kind != domain.LadoSkillNoteCandidate || inFolder[n.ID] {
			continue
		}
		name := foldName(n.Skill)
		if _, ok := snap.Skills[name]; ok {
			continue
		}
		g := byName[name]
		if g == nil {
			g = &group{Kind: groupName, Target: domain.LadoSkillProposalTargetCreateName + name, Skill: name}
			byName[name] = g
			names = append(names, name)
		}
		g.Notes = append(g.Notes, n)
	}
	slices.Sort(names)
	out := make([]group, 0, len(names))
	for _, name := range names {
		out = append(out, *byName[name])
	}
	return out
}

// updateGroups groups the update notes by the skill they fix, leaving out
// skills the repository does not have.
func updateGroups(snap snapshot) []group {
	bySkill := map[string]*group{}
	var names []string
	for _, n := range snap.Notes {
		if n.Kind != domain.LadoSkillNoteUpdate {
			continue
		}
		canonical, ok := snap.Skills[foldName(n.Skill)]
		if !ok {
			continue
		}
		g := bySkill[canonical]
		if g == nil {
			g = &group{Kind: groupUpdate, Target: domain.LadoSkillProposalTargetUpdate + canonical, Skill: canonical}
			bySkill[canonical] = g
			names = append(names, canonical)
		}
		g.Notes = append(g.Notes, n)
	}
	slices.Sort(names)
	out := make([]group, 0, len(names))
	for _, name := range names {
		out = append(out, *bySkill[name])
	}
	return out
}

// signalsHash is the hash of the groups a run judged: their targets and
// signal keys, in an order that does not depend on how they were read.
func signalsHash(groups []group) string {
	lines := make([]string, 0, len(groups))
	for _, g := range groups {
		signals := g.signals()
		keys := make([]string, 0, len(signals))
		for _, sig := range signals {
			keys = append(keys, sig.Key())
		}
		slices.Sort(keys)
		lines = append(lines, g.Target+"\t"+strings.Join(keys, ","))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

func foldName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// secret reports whether any of the texts holds a secret's form.
func secret(texts ...string) bool {
	for _, t := range texts {
		if t != "" && domain.LadoKnowledgeSecret([]byte(t)) != "" {
			return true
		}
	}
	return false
}

// clip cuts a text to max runes on one line.
func clip(text string, maxRunes int) string {
	text = strings.Join(strings.Fields(text), " ")
	r := []rune(text)
	if len(r) <= maxRunes {
		return text
	}
	return string(r[:maxRunes-1]) + "…"
}
