package ladotask

// The recheck block (#121): a short block LADO hands a session again right
// after its context is summarized, so the constraints its first message set
// do not fade. Claude Code gets it through the SessionStart compact hook
// (domain.LadoStandingSection.Recheck, written to domain.LadoRecheckPath by
// the session manager); Codex, whose hooks have no compact event, gets the
// same block without its language line in the standing instructions, which
// compaction keeps, right before the response language section.
//
// The block is made only from pinned facts: the plan revision's blob and the
// rule snapshot of the run's queue entry, never the rules as they are now.
// It holds no time or random value, so the same inputs give the same bytes.
// The role texts are fixed constants here; no other file's text is parsed.

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// recheckHeading heads every recheck block.
	recheckHeading = "## LADO recheck after a context summary"
	// recheckMaxBytes bounds a whole block.
	recheckMaxBytes = 6 << 10
	// recheckStepRunes bounds one step line, recheckMaxSteps the step lines
	// and recheckMaxPaths the path lines of a block; the rest is left to
	// plan.md.
	recheckStepRunes = 120
	recheckMaxSteps  = 15
	recheckMaxPaths  = 40
)

// The fixed role texts of the blocks.
const (
	recheckLanguageLine = "Response language: write everything you say to the developer in %s."
	recheckRereadLine   = "Your context was summarized. Before you go on, read again %s, plan revision %d (%s) and the pinned plan at %s."
	recheckRereadNoFile = "Your context was summarized. Before you go on, read again %s and plan revision %d (%s), the approved plan in your first message."

	recheckSingleRole      = "You are the worker of this LADO run and do the whole approved plan."
	recheckPartRole        = "You are the worker of part `%s` of this LADO run and do only that part's steps."
	recheckIntegrationRole = "You are the integration worker of this LADO run: check the merged parts against each other and do the steps no part took."
	recheckMergeRole       = "You are the merge worker of part `%s` of this LADO run."
	recheckResolveRole     = "You are the resolve worker of this LADO run."

	recheckScopeOwn   = "Change no path outside the affected_paths below."
	recheckScopeMerge = "Make your own edits only inside the affected_paths below; leave the changes that come in by merging the base or the part branches as they are, and do not revert them."

	recheckStepsTitle     = "Your steps:"
	recheckLeftStepsTitle = "Steps no part took:"
	recheckNoLeftSteps    = "Steps no part took: none."
	recheckPathsTitle     = "affected_paths:"
	recheckProtectedTitle = "Protected paths: change them only where the approved plan names them:"
	recheckMorePlan       = "… %%d more; see %s."
	recheckMoreProtected  = "… %d more; see the protected paths rule in your standing instructions."
	recheckNoBasePush     = "Do not push to, reset or update the base branch; work only on your own branch."
	recheckNoMerge        = "Do not merge a pull request or ask anyone to merge one: the developer approves the integration in LADO."
	recheckNoOutsideWork  = "Do not take work outside the approved plan."
	recheckOrchRole       = "You are the developer's work assistant for this LADO project; code changes reach the repository only through LADO tasks."
	recheckOrchNoEdit     = "Do not edit, commit or push the repository's source, even when asked: offer to request a plan instead."
	recheckOrchNoSpawn    = "Do not run `ao spawn` or use `ao send` to message workers; reach a running worker only through `ao lado relay`."
	recheckOrchNoApprove  = "Do not start work from a plan the developer has not approved, or approve a plan yourself; to suggest an order, run `ao lado bundle propose` and the developer approves from the chat's card."
	recheckOrchFeatures   = "Before you suggest a change to the harness or to how work runs, read `" + domain.LadoFeaturesCommand + " --project <id> --json`."
	recheckPlanWorkerRole = "You are the plan %s for LADO plan request %s."
	recheckPlanReadOnly   = "You are read-only: do not edit or write files, commit, push, open pull requests, or start or message sessions."
	recheckDesignerSubmit = "The only thing you send is `ao lado plan submit --request %s` in the exact form your instructions show (and, before the final submit, a knowledge note in the form they show)."
	recheckCriticSubmit   = "The only thing you send is `ao lado plan critique submit --request %s` in the exact form your instructions show."
	recheckGardenerRole   = "You are LADO's knowledge gardener for project %s (run %s): you only tidy the project's knowledge notes."
	recheckGardenerNoWork = "Do not implement anything, change the repository, open pull requests or report to an orchestrator."
	recheckReviewerRole   = "You are LADO's read-only part reviewer for review %s: you review only the ranges your first message gives and fix nothing."
	recheckReviewerSubmit = "The only thing you send is one `ao lado part-review submit --request %s --verdict <approved|changes_requested>` in the exact form your instructions show."
	recheckJudgeRole      = "You are LADO's completion judge for check %s: you only judge whether the recorded head meets the check's conditions."
	recheckJudgeNoWork    = "Do not implement or fix anything, change the repository, open pull requests, run `ao report` or write knowledge notes."
	recheckJudgeEvidence  = "Read the work only through `git diff <base> <head>` and `git show <head>:<path>`, never your own folder; judge W1 from the uncommitted paths LADO recorded."
	recheckJudgeSubmit    = "The only thing you send is `ao lado completion submit --check %s` in the exact form your instructions show."
)

// RunPlanStore is what RunPlans reads: the run's revision as PlanDirResolver
// finds it, the revision's blob hash and the queue entry's protected paths.
type RunPlanStore interface {
	PlanDirStore
	LadoPlanRevision(ctx context.Context, id domain.LadoPlanRevisionID) (domain.LadoPlanRevision, bool, error)
	LadoEntryProtectedPaths(ctx context.Context, clientRequestID string) ([]string, error)
}

// RunPlans reads the pinned plan of a LADO run's session for its recheck
// block.
type RunPlans struct {
	Store   RunPlanStore
	Blobs   Blobs
	DataDir string
}

// RunPlan is the pinned plan of a LADO run's session.
type RunPlan struct {
	Run      domain.LadoRunRequest
	Revision domain.LadoPlanRevision
	Plan     domain.LadoPlan
	// PlanFile is the read-only plan.md of the revision, "" when it is not
	// a regular file.
	PlanFile string
	// ProtectedPaths are the globs of the entry's rule snapshot.
	// ProtectedPathsErr is why they could not be read; the block then
	// leaves the line out.
	ProtectedPaths    []string
	ProtectedPathsErr error
}

// RunPlan returns the pinned plan of rec when rec is a worker of a LADO run
// (a single, part, merge, resolve or integration worker) whose revision is
// found, and false otherwise.
func (r RunPlans) RunPlan(ctx context.Context, rec domain.SessionRecord) (RunPlan, bool, error) {
	if r.Store == nil || r.Blobs == nil {
		return RunPlan{}, false, nil
	}
	run, ok := domain.ParseLadoRunClientRequestID(rec.ClientRequestID)
	if !ok {
		return RunPlan{}, false, nil
	}
	revID, err := runRevision(ctx, r.Store, rec, run)
	if err != nil || revID == "" {
		return RunPlan{}, false, err
	}
	rev, found, err := r.Store.LadoPlanRevision(ctx, revID)
	if err != nil {
		return RunPlan{}, false, errors.Errorf("read plan revision %s: %w", revID, err)
	}
	if !found {
		return RunPlan{}, false, nil
	}
	content, err := r.Blobs.Get(rev.SHA256, domain.LadoPlanMaxBytes)
	if err != nil {
		return RunPlan{}, false, errors.Errorf("read the plan of revision %s: %w", revID, err)
	}
	plan, problems := domain.ParseLadoPlan(content, domain.LadoPlanExpectations{Task: rev.TaskID})
	if len(plan.Steps) == 0 && len(plan.AffectedPaths) == 0 && len(problems) > 0 {
		return RunPlan{}, false, errors.Errorf("the plan of revision %s does not parse: %s", revID, problems[0].Code)
	}
	out := RunPlan{Run: run, Revision: rev, Plan: plan}
	if dir := RunsDir(r.DataDir, revID); dir != "" {
		if path := filepath.Join(dir, PlanFileName); regularFile(path) {
			out.PlanFile = path
		}
	}
	out.ProtectedPaths, out.ProtectedPathsErr = r.Store.LadoEntryProtectedPaths(ctx, rec.ClientRequestID)
	return out, true, nil
}

// recheckList is a titled list of a block that may be cut to fit: items left
// out are counted and named in one line. fitRecheck cuts the lists of the
// lowest keep first.
type recheckList struct {
	title   string
	items   []string
	omitted int
	more    string // the line for omitted items, with %d
	keep    int
}

// The keep ranks of a run worker's lists: the affected paths are cut first,
// as plan.md holds them all, and the protected paths last.
const (
	recheckKeepPaths = iota
	recheckKeepSteps
	recheckKeepProtected
)

// recheckItem is one line of a block's body, or a list.
type recheckItem struct {
	line string
	list *recheckList
}

// renderRecheck renders a block: the heading, the language line when it is
// not "", then the body. It is "" when both are empty.
func renderRecheck(language string, body []recheckItem) string {
	if language == "" && len(body) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(recheckHeading + "\n\n")
	if language != "" {
		b.WriteString("- " + language + "\n")
	}
	for _, item := range body {
		if item.list == nil {
			b.WriteString("- " + item.line + "\n")
			continue
		}
		b.WriteString("- " + item.list.title + "\n")
		for _, line := range item.list.items {
			b.WriteString("  - " + line + "\n")
		}
		if item.list.omitted > 0 {
			b.WriteString("  - " + fmt.Sprintf(item.list.more, item.list.omitted) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// fitRecheck cuts the block's lists, each from its end and the lists of the
// lowest keep first, until the block with its language line is at most
// recheckMaxBytes. A block whose fixed lines alone are larger is an error.
func fitRecheck(language string, body []recheckItem) error {
	for len(renderRecheck(language, body)) > recheckMaxBytes {
		var cut *recheckList
		for _, item := range body {
			if list := item.list; list != nil && len(list.items) > 0 && (cut == nil || list.keep < cut.keep) {
				cut = list
			}
		}
		if cut == nil {
			return errors.Errorf("the recheck block is over %d bytes without its lists", recheckMaxBytes)
		}
		cut.items = cut.items[:len(cut.items)-1]
		cut.omitted++
	}
	return nil
}

// newRecheckList is a list of items, the first limit of them kept.
func newRecheckList(title string, items []string, limit int, more string, keep int) *recheckList {
	list := &recheckList{title: title, more: more, keep: keep}
	for i, item := range items {
		if i == limit {
			list.omitted = len(items) - limit
			break
		}
		list.items = append(list.items, item)
	}
	return list
}

// recheckStep is step n (1-based) of steps as one line of at most
// recheckStepRunes runes.
func recheckStep(steps []string, n int) string {
	text := ""
	if n >= 1 && n <= len(steps) {
		text = strings.Join(strings.Fields(steps[n-1]), " ")
	}
	line := "Step " + strconv.Itoa(n) + ": " + text
	if runes := []rune(line); len(runes) > recheckStepRunes {
		line = string(runes[:recheckStepRunes-1]) + "…"
	}
	return line
}

// executionRecheck is the body of a LADO run worker's block.
func executionRecheck(rp RunPlan) ([]recheckItem, error) {
	plan := rp.Plan
	moreRef := "plan.md"
	if rp.PlanFile == "" {
		moreRef = "the approved plan"
	}
	more := fmt.Sprintf(recheckMorePlan, moreRef)
	issue := "the task's issue"
	if plan.Issue != "" {
		issue = "issue " + plan.Issue
	}
	var body []recheckItem
	if rp.PlanFile != "" {
		body = append(body, recheckItem{line: fmt.Sprintf(recheckRereadLine, issue, rp.Revision.Number, rp.Revision.ID, filepath.ToSlash(rp.PlanFile))})
	} else {
		body = append(body, recheckItem{line: fmt.Sprintf(recheckRereadNoFile, issue, rp.Revision.Number, rp.Revision.ID)})
	}

	var role, scope string
	var steps []int
	stepsTitle := recheckStepsTitle
	paths := plan.AffectedPaths
	run := rp.Run
	switch {
	case run.Role == domain.LadoRoleSingle:
		role, scope = recheckSingleRole, recheckScopeOwn
		for i := range plan.Steps {
			steps = append(steps, i+1)
		}
	case run.Role == domain.LadoRolePart, run.Role == domain.LadoRoleMerge && !run.Resolve():
		part, ok := planPart(plan, run.Part)
		if !ok {
			return nil, errors.Errorf("part %q is not in plan revision %s", run.Part, rp.Revision.ID)
		}
		steps, paths = part.Steps, part.AffectedPaths
		if run.Role == domain.LadoRolePart {
			role, scope = fmt.Sprintf(recheckPartRole, part.ID), recheckScopeOwn
		} else {
			role, scope = fmt.Sprintf(recheckMergeRole, part.ID), recheckScopeMerge
		}
	case run.Resolve():
		role, scope = recheckResolveRole, recheckScopeMerge
	case run.Role == domain.LadoRoleIntegration:
		role, scope = recheckIntegrationRole, recheckScopeOwn
		stepsTitle = recheckLeftStepsTitle
		steps = stepsOutsideParts(plan)
	default:
		return nil, errors.Errorf("unknown LADO run role %q", run.Role)
	}
	body = append(body, recheckItem{line: role + " " + scope})
	switch {
	case len(steps) > 0:
		lines := make([]string, len(steps))
		for i, n := range steps {
			lines[i] = recheckStep(plan.Steps, n)
		}
		body = append(body, recheckItem{list: newRecheckList(stepsTitle, lines, recheckMaxSteps, more, recheckKeepSteps)})
	case run.Role == domain.LadoRoleIntegration:
		body = append(body, recheckItem{line: recheckNoLeftSteps})
	}
	body = append(body, recheckItem{list: newRecheckList(recheckPathsTitle, quotePaths(paths), recheckMaxPaths, more, recheckKeepPaths)})
	if len(rp.ProtectedPaths) > 0 {
		body = append(body, recheckItem{list: newRecheckList(recheckProtectedTitle, quotePaths(rp.ProtectedPaths), recheckMaxPaths, recheckMoreProtected, recheckKeepProtected)})
	}
	body = append(body,
		recheckItem{line: recheckNoBasePush},
		recheckItem{line: recheckNoMerge},
		recheckItem{line: recheckNoOutsideWork},
	)
	return body, nil
}

// planPart is the plan's part with id.
func planPart(plan domain.LadoPlan, id string) (domain.LadoPlanPart, bool) {
	for _, part := range plan.Parts {
		if part.ID == id {
			return part, true
		}
	}
	return domain.LadoPlanPart{}, false
}

// stepsOutsideParts are the 1-based numbers of the plan's steps no part
// takes, in order.
func stepsOutsideParts(plan domain.LadoPlan) []int {
	taken := make(map[int]bool)
	for _, part := range plan.Parts {
		for _, n := range part.Steps {
			taken[n] = true
		}
	}
	var out []int
	for i := range plan.Steps {
		if !taken[i+1] {
			out = append(out, i+1)
		}
	}
	return out
}

// quotePaths writes each glob as inline code.
func quotePaths(paths []string) []string {
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = "`" + path + "`"
	}
	return out
}

// orchestratorRecheck is the body of a LADO mode orchestrator's block: the
// role and the short form of orchestratorSection's "What you do not do."
func orchestratorRecheck() []recheckItem {
	return []recheckItem{
		{line: recheckOrchRole},
		{line: recheckOrchNoEdit},
		{line: recheckOrchNoSpawn},
		{line: recheckOrchNoApprove},
		{line: recheckOrchFeatures},
	}
}

// planWorkerRecheck is the body of a plan worker's block.
func planWorkerRecheck(req domain.LadoPlanRequestID, role domain.LadoPlanRole) []recheckItem {
	submit := fmt.Sprintf(recheckDesignerSubmit, req)
	name := "designer"
	if role == domain.LadoPlanRoleCritic {
		submit, name = fmt.Sprintf(recheckCriticSubmit, req), "critic"
	}
	return []recheckItem{
		{line: fmt.Sprintf(recheckPlanWorkerRole, name, req)},
		{line: recheckPlanReadOnly},
		{line: submit},
	}
}

// partReviewerRecheck is the body of a part reviewer's block (#106).
func partReviewerRecheck(id domain.LadoPartReviewID) []recheckItem {
	return []recheckItem{
		{line: fmt.Sprintf(recheckReviewerRole, id)},
		{line: recheckPlanReadOnly},
		{line: fmt.Sprintf(recheckReviewerSubmit, id)},
	}
}

// gardenerRecheck is the body of a knowledge gardener's block.
func gardenerRecheck(project domain.ProjectID, run string) []recheckItem {
	return []recheckItem{
		{line: fmt.Sprintf(recheckGardenerRole, project, run)},
		{line: recheckGardenerNoWork},
	}
}

// judgeRecheck is the body of a completion judge's block (#122).
func judgeRecheck(check domain.LadoCompletionCheckID) []recheckItem {
	return []recheckItem{
		{line: fmt.Sprintf(recheckJudgeRole, check)},
		{line: recheckJudgeNoWork},
		{line: recheckJudgeEvidence},
		{line: fmt.Sprintf(recheckJudgeSubmit, check)},
	}
}

// recheckBody is the role body of a session's block, nil for a session that
// gets the language line only. orchestrator is the session's
// OrchestratorSection, which is "" outside LADO mode.
func (p PromptSource) recheckBody(ctx context.Context, kind domain.SessionKind, rec domain.SessionRecord, orchestrator string) ([]recheckItem, error) {
	switch kind {
	case domain.KindOrchestrator:
		if orchestrator == "" {
			return nil, nil
		}
		return orchestratorRecheck(), nil
	case domain.KindWorker:
	default:
		return nil, nil
	}
	if req, role, _, ok := domain.ParseLadoPlanWorkerClientRequestID(rec.ClientRequestID); ok {
		return planWorkerRecheck(req, role), nil
	}
	if project, run, _, ok := domain.ParseLadoGardenerClientRequestID(rec.ClientRequestID); ok {
		return gardenerRecheck(project, run), nil
	}
	if project, incident, _, ok := domain.ParseLadoSelfAnalystClientRequestID(rec.ClientRequestID); ok { // LADO fork (#170)
		return selfAnalystRecheck(project, incident), nil
	}
	if id, ok := domain.ParseLadoPartReviewerClientRequestID(rec.ClientRequestID); ok {
		return partReviewerRecheck(id), nil
	}
	if check, _, ok := domain.ParseLadoJudgeClientRequestID(rec.ClientRequestID); ok {
		return judgeRecheck(check), nil
	}
	rp, found, err := p.Plans.RunPlan(ctx, rec)
	if err != nil || !found {
		return nil, err
	}
	if rp.ProtectedPathsErr != nil {
		p.logger().Warn("LADO left the protected paths out of a session's recheck block", "session", rec.ID, "err", rp.ProtectedPathsErr)
		rp.ProtectedPaths = nil
	}
	return executionRecheck(rp)
}

// logger is the source's log, or slog.Default without one.
func (p PromptSource) logger() *slog.Logger {
	if p.Log != nil {
		return p.Log
	}
	return slog.Default()
}

// recheck returns a session's recheck block and the block Codex gets in its
// standing instructions (the same block without its language line, "" for
// any other harness or when nothing is left). lang is the response language
// and hasLang whether the source reads one. Without Plans there are neither.
// An error is logged and gives neither, so the session still starts.
func (p PromptSource) recheck(ctx context.Context, kind domain.SessionKind, sessionID domain.SessionID, harness domain.AgentHarness, orchestrator string, lang domain.LadoResponseLanguage, hasLang bool) (string, string) {
	if p.Plans == nil {
		return "", ""
	}
	warn := func(err error) (string, string) {
		p.logger().Warn("LADO left the recheck block out of a session", "session", sessionID, "err", err)
		return "", ""
	}
	rec, _, err := p.Sessions.GetSession(ctx, sessionID)
	if err != nil {
		return warn(errors.Errorf("read session %s: %w", sessionID, err))
	}
	if rec.ID == "" {
		rec.ID = sessionID
	}
	body, err := p.recheckBody(ctx, kind, rec, orchestrator)
	if err != nil {
		return warn(err)
	}
	language := ""
	if hasLang {
		language = fmt.Sprintf(recheckLanguageLine, lang.Name())
	}
	if err := fitRecheck(language, body); err != nil {
		return warn(err)
	}
	block := renderRecheck(language, body)
	codex := ""
	if harness == domain.HarnessCodex || (harness == "" && rec.Harness == domain.HarnessCodex) {
		codex = renderRecheck("", body)
	}
	return block, codex
}
