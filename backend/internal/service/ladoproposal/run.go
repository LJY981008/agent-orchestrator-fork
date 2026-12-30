package ladoproposal

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// actorLADO is the actor of what a run writes.
	actorLADO = "lado"
	// finishTimeout bounds recording a run's end after its context ended.
	finishTimeout = 5 * time.Second
	// maxRunErrorLen bounds the error text a failed run keeps.
	maxRunErrorLen = 500
	// reasonNoVerdict is a critique's reason for a candidate it left out.
	reasonNoVerdict = "no verdict"
)

// errAgentUnsupported is a plan stage agent the background call cannot run.
var errAgentUnsupported = errors.New("the plan stage's agent cannot make a background call")

// RunOnce runs one project's proposal run now and returns it as it ended,
// waiting for a run that is running. The daily limit
// (CountLadoRuleProposalRunsSince against maxRunsPerDay) is the caller's to
// check. A run that ends failed returns with a nil
// error: its State and Error say why. The error is for a run that could
// not be stored.
func (s *Service) RunOnce(ctx context.Context, projectID domain.ProjectID, trigger domain.LadoRuleProposalRunTrigger) (domain.LadoRuleProposalRun, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	run, err := s.startRun(ctx, projectID, trigger)
	if err != nil {
		return domain.LadoRuleProposalRun{}, err
	}
	return s.executeRun(ctx, run)
}

// startRun stores a running run of the project. The caller holds runMu
// until executeRun of that run returns.
func (s *Service) startRun(ctx context.Context, projectID domain.ProjectID, trigger domain.LadoRuleProposalRunTrigger) (domain.LadoRuleProposalRun, error) {
	run, err := s.deps.Store.StartLadoRuleProposalRun(ctx, domain.LadoRuleProposalRun{
		ProjectID: projectID,
		Trigger:   trigger,
		State:     domain.LadoRuleRunRunning,
		StartedAt: s.now(),
	})
	if err != nil {
		return domain.LadoRuleProposalRun{}, errors.Errorf("start the rule proposal run of %s: %w", projectID, err)
	}
	return run, nil
}

// executeRun does a started run's work and stores how it ended: done,
// nothing_to_do, or failed with its error. A run whose context ended is
// interrupted. The end is stored even then.
func (s *Service) executeRun(ctx context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error) {
	run.Refuted = []domain.LadoRuleRefutedCandidate{}
	if err := s.work(ctx, &run); err != nil {
		run.State = domain.LadoRuleRunFailed
		run.Error = domain.ClipLadoRuleText(err.Error(), maxRunErrorLen)
		if run.Reason == "" && ctx.Err() != nil {
			run.Reason = domain.LadoRuleRunReasonInterrupted
		}
		s.deps.Log.Warn("lado rule proposal run failed", "run", run.ID, "project", run.ProjectID, "err", err)
	}
	finished := s.now()
	run.FinishedAt = &finished
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	stored, err := s.deps.Store.FinishLadoRuleProposalRun(saveCtx, run)
	if err != nil {
		return run, errors.Errorf("finish the rule proposal run %s: %w", run.ID, err)
	}
	return stored, nil
}

// work is a run's steps, in a fixed order: read the review and verify
// signals, and the developer's corrections when the run reads chats, and
// leave out those an earlier proposal cites; take the proposals to judge
// again; stop when nothing could repeat and nothing waits to be judged again
// (too_few_prs), or for a scheduled run when the signals are those of the
// project's last judged run and nothing waits (no_new_signals); then one
// draft call and one critique call per lens, store each candidate every
// lens held, settle the proposals judged again and notify the orchestrator
// of what the run stored. It sets run's state and counts and returns the
// error of a failed run.
func (s *Service) work(ctx context.Context, run *domain.LadoRuleProposalRun) error {
	settings, err := s.deps.Store.LadoRuleProposalSettings(ctx)
	if err != nil {
		return errors.Errorf("read the rule proposal settings: %w", err)
	}
	now := s.now()
	since := now.Add(-time.Duration(settings.WindowDays) * 24 * time.Hour)
	materials, err := s.deps.Store.LadoRuleProposalMaterials(ctx, run.ProjectID, since)
	if err != nil {
		return errors.Errorf("read the rule proposal materials: %w", err)
	}
	proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{ProjectID: run.ProjectID, All: true})
	if err != nil {
		return errors.Errorf("list the rule proposals: %w", err)
	}
	run.PRs = len(materials.PRs)

	// ① A signal is evidence of one proposal at most.
	review := withoutCited(collectSignals(materials), proposals)
	var corrections []domain.LadoRuleEvidence
	if s.readsChats(ctx, run, now) {
		messages, err := s.deps.Store.ListLadoRuleConversationMessages(ctx, run.ProjectID, since)
		if err != nil {
			return errors.Errorf("read the developer's messages: %w", err)
		}
		corrections = withoutCited(collectCorrections(messages), proposals)
		count := len(corrections)
		run.Corrections = &count
	}
	queue := rejudgeQueue(proposals)
	all := append(slices.Clone(review), corrections...)
	run.Signals = len(all)
	run.SignalsSHA256 = domain.LadoRuleSignalsSHA256(signalKeys(all))
	// ② Nothing could repeat and nothing waits: no agent call.
	if !domain.LadoRuleSignalsRepeat(all) && len(queue) == 0 {
		run.State, run.Reason = domain.LadoRuleRunNothingToDo, domain.LadoRuleRunReasonTooFewPRs
		return nil
	}
	// ③ A scheduled run does not judge the same signals twice.
	if run.Trigger == domain.LadoRuleRunSchedule && len(queue) == 0 {
		last, ok, err := s.deps.Store.LastJudgedLadoRuleProposalRun(ctx, run.ProjectID)
		if err != nil {
			return errors.Errorf("read the last judged rule proposal run: %w", err)
		}
		if ok && last.SignalsSHA256 == run.SignalsSHA256 {
			run.State, run.Reason = domain.LadoRuleRunNothingToDo, domain.LadoRuleRunReasonNoNewSignals
			return nil
		}
	}

	harness, config, err := s.deps.Agent.StageAgent(ctx, run.ProjectID, domain.LadoStagePlan)
	if err != nil {
		return errors.Errorf("read the plan stage's agent: %w", err)
	}
	if harness != domain.HarnessClaudeCode && harness != domain.HarnessCodex {
		run.Reason = domain.LadoRuleRunReasonAgentUnsupported
		return errors.Errorf("%w: %s", errAgentUnsupported, harness)
	}
	pc, rules, err := s.promptContext(ctx, run.ProjectID, proposals, materials)
	if err != nil {
		return err
	}
	budget := settings.MaxInputKiB * 1024
	judged, used := []domain.LadoRuleProposal(nil), 0
	if len(queue) > 0 {
		if judged, used, err = fitRejudge(queue, budget/2); err != nil {
			return err
		}
	}
	run.Rejudged = len(judged)
	work, skipped, err := allocate(prioritized(review), prioritizedCorrections(corrections, rules), budget-used)
	if err != nil {
		return err
	}
	run.SkippedSignals = skipped
	if !domain.LadoRuleSignalsRepeat(work) && len(judged) == 0 {
		run.State, run.Reason = domain.LadoRuleRunNothingToDo, domain.LadoRuleRunReasonTooFewPRs
		return nil
	}
	call := func(prompt string, out any) error {
		run.Calls++
		callCtx, cancel := context.WithTimeout(ctx, s.callTimeout)
		defer cancel()
		reply, err := s.deps.Runner.RunLadoBackgroundTask(callCtx, harness, config.Model, run.ProjectID, systemPrompt, prompt)
		if err != nil {
			return errors.Errorf("agent call %d: %w", run.Calls, err)
		}
		if err := parseReply(reply, out); err != nil {
			return errors.Errorf("agent call %d: %w", run.Calls, err)
		}
		return nil
	}

	prompt, err := draftPrompt(pc, work, judged, settings.MaxCandidates)
	if err != nil {
		return err
	}
	var draft draftOutput
	if err := call(prompt, &draft); err != nil {
		return err
	}
	run.Candidates = len(draft.Candidates)
	s.recordHits(ctx, draft.Hits, work, rules, now)

	byID := make(map[domain.LadoRuleProposalID]domain.LadoRuleProposal, len(judged))
	for _, p := range judged {
		byID[p.ID] = p
	}
	answered := map[domain.LadoRuleProposalID]bool{}
	for _, d := range draft.Dismissals {
		if _, ok := byID[d.Proposal]; ok {
			answered[d.Proposal] = true
		}
	}
	in := screenInput{
		work: work, judged: byID, maxCandidates: settings.MaxCandidates,
		taken: takenKeys(proposals, rules), rules: rules, failed: failedSignals(draft.Hits, rules),
		corrections: correctionTexts(work),
	}
	candidates := screen(draft.Candidates, in, answered, run)
	for _, lens := range domain.LadoRuleCritiqueLenses() {
		alive := make([]critiqueCandidate, 0, len(candidates))
		for _, c := range candidates {
			if !c.refuted {
				alive = append(alive, c.view())
			}
		}
		if len(alive) == 0 {
			break
		}
		prompt, err := critiquePrompt(pc, lens, alive)
		if err != nil {
			return err
		}
		var critique critiqueOutput
		if err := call(prompt, &critique); err != nil {
			return err
		}
		judge(candidates, lens, critique.Verdicts, run)
	}
	var names []string
	for _, c := range candidates {
		if c.refuted || c.candidate.Rejudges != "" {
			continue
		}
		if err := s.propose(ctx, run, c); err != nil {
			if !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
				s.notifyProposed(ctx, run, names, now)
				return err
			}
			run.Refuted = append(run.Refuted, domain.LadoRuleRefutedCandidate{
				Key: c.candidate.Key, Name: c.candidate.Name, Reason: domain.LadoRuleRefusedDuplicateKey,
			})
			continue
		}
		names = append(names, c.candidate.Name)
		run.Proposed++
	}
	replaced, err := s.settleRejudge(ctx, run, judged, candidates, answered)
	names = append(names, replaced...)
	s.notifyProposed(ctx, run, names, now)
	if err != nil {
		return err
	}
	run.State = domain.LadoRuleRunDone
	return nil
}

// activeRules are the rules that are not archived, by id.
type activeRules map[domain.LadoRuleID]domain.LadoRule

// userRule reports whether id is an active rule the developer made, which
// a hit and a retire proposal may name.
func (r activeRules) userRule(id domain.LadoRuleID) bool {
	rule, ok := r[id]
	return ok && !rule.Builtin && !rule.Protected
}

// promptContext reads what every prompt of the run shares: the active
// rules, the project's earlier proposals that still count (pending,
// rejected, and approved with their rule active), the latest plan change
// notes and the knowledge pitfalls.
func (s *Service) promptContext(ctx context.Context, projectID domain.ProjectID, proposals []domain.LadoRuleProposal, materials domain.LadoRuleMaterials) (promptContext, activeRules, error) {
	views, err := s.deps.Rules.List(ctx, false)
	if err != nil {
		return promptContext{}, nil, errors.Errorf("list the rules: %w", err)
	}
	pc := promptContext{Language: s.language(ctx), Rules: []promptRule{}, Proposals: []promptProposal{}}
	rules := activeRules{}
	for _, view := range views {
		if !view.Rule.ArchivedAt.IsZero() {
			continue
		}
		rules[view.Rule.ID] = view.Rule
		if len(pc.Rules) < maxPromptRules {
			pc.Rules = append(pc.Rules, newPromptRule(view.Rule))
		}
	}
	for _, p := range proposals {
		if holdsKey(p, rules) {
			pc.Proposals = append(pc.Proposals, newPromptProposal(p))
		}
	}
	notes := materials.PlanNotes
	if len(notes) > maxPromptNotes {
		notes = notes[len(notes)-maxPromptNotes:]
	}
	for _, n := range notes {
		pc.Notes = append(pc.Notes, domain.ClipLadoRuleText(n.Note, maxPromptNoteLen))
	}
	if s.deps.Pitfalls != nil {
		pitfalls, err := s.deps.Pitfalls(ctx, projectID)
		if err != nil {
			// Context only: a run goes on without it.
			s.deps.Log.Warn("lado rule proposal run: read the knowledge pitfalls", "project", projectID, "err", err)
		}
		for _, title := range pitfalls {
			if len(pc.Pitfalls) == maxPromptPitfalls {
				break
			}
			if title = domain.ClipLadoRuleText(title, maxPromptNoteLen); title != "" {
				pc.Pitfalls = append(pc.Pitfalls, title)
			}
		}
	}
	return pc, rules, nil
}

// counts reports whether an earlier proposal still holds its key: pending,
// rejected, or approved while the rule it made is active.
func counts(p domain.LadoRuleProposal, rules activeRules) bool {
	switch p.State {
	case domain.LadoRuleProposalPending, domain.LadoRuleProposalRejected:
		return true
	case domain.LadoRuleProposalApproved:
		_, ok := rules[p.RuleID]
		return p.RuleID != "" && ok
	}
	return false
}

// holdsKey reports whether an earlier add or issue proposal keeps its key
// from a new proposal: an add proposal that counts, or an issue proposal
// that holds its key.
func holdsKey(p domain.LadoRuleProposal, rules activeRules) bool {
	switch p.Kind {
	case domain.LadoRuleProposalAdd:
		return counts(p, rules)
	case domain.LadoRuleProposalIssue:
		return p.HoldsKey()
	}
	return false
}

// takenKeys are the keys a new proposal of the project may not take.
func takenKeys(proposals []domain.LadoRuleProposal, rules activeRules) map[string]bool {
	taken := map[string]bool{}
	for _, p := range proposals {
		if holdsKey(p, rules) {
			taken[p.Key] = true
		}
	}
	return taken
}

// failedSignals are the signals the draft named a violation of an active
// rule.
func failedSignals(hits []draftHit, rules activeRules) map[string]bool {
	failed := map[string]bool{}
	for _, hit := range hits {
		if _, ok := rules[hit.RuleID]; !ok {
			continue
		}
		for _, key := range hit.Signals {
			failed[strings.TrimSpace(key)] = true
		}
	}
	return failed
}

// recordHits counts a hit for each active user rule the draft says some
// signals of the work list are about. A failed write only loses the hits.
func (s *Service) recordHits(ctx context.Context, hits []draftHit, work []domain.LadoRuleEvidence, rules activeRules, at time.Time) {
	known := map[string]bool{}
	for _, e := range work {
		known[e.SignalKey] = true
	}
	var ids []domain.LadoRuleID
	for _, hit := range hits {
		if !rules.userRule(hit.RuleID) {
			continue
		}
		for _, key := range hit.Signals {
			if known[key] {
				ids = append(ids, hit.RuleID)
				break
			}
		}
	}
	if err := s.deps.Store.RecordLadoRuleProposalHits(ctx, ids, at); err != nil {
		s.deps.Log.Warn("lado rule proposal run: record the rule hits", "err", err)
	}
}

// candidate is a draft that passed the code's checks, with the evidence it
// cites and the critiques so far.
type candidate struct {
	candidate domain.LadoRuleCandidate
	evidence  []domain.LadoRuleEvidence
	critiques []domain.LadoRuleCritique
	refuted   bool
}

func (c *candidate) view() critiqueCandidate {
	evidence := make([]promptSignalView, len(c.evidence))
	for i, e := range c.evidence {
		evidence[i] = promptSignal(e)
	}
	d := c.candidate
	v := critiqueCandidate{
		Key: d.Key, Name: d.Name, Category: d.Category, Role: d.Role, Case: d.Case, Means: d.Means,
		Change: d.Change, RuledOut: d.RuledOut, Instruction: d.Instruction, Rationale: d.Rationale,
		RelatedRules: d.RelatedRules, Evidence: evidence,
	}
	if !d.Check.Empty() {
		check := d.Check
		v.Check = &check
	}
	return v
}

// screenInput is what screen checks the drafts against: the work list, the
// proposals judged again by id, the keys earlier proposals hold, the active
// rules, the signals the draft named a violation of one, and the excerpts
// of the corrections in the work list.
type screenInput struct {
	work          []domain.LadoRuleEvidence
	judged        map[domain.LadoRuleProposalID]domain.LadoRuleProposal
	maxCandidates int
	taken         map[string]bool
	rules         activeRules
	failed        map[string]bool
	corrections   []string
}

// screen checks the drafts in order. Each must pass
// ValidateLadoRuleCandidate against the work list, or a draft judging a
// proposal again against that proposal's evidence, then ValidateLadoRuleCase;
// an instruction must not cite a signal of a rule already broken, no text
// may repeat a correction, and the key must be one no earlier proposal holds
// and no earlier draft of the run took, except the key of the proposal a
// draft judges again. At most maxCandidates new drafts stay; each proposal
// judged again takes its first draft, which answered records. A draft it
// drops goes to run.Refuted with its reason. The related rules keep only
// active rules.
func screen(drafts []domain.LadoRuleCandidate, in screenInput, answered map[domain.LadoRuleProposalID]bool, run *domain.LadoRuleProposalRun) []*candidate {
	var out []*candidate
	fresh := 0
	drafted := map[domain.LadoRuleProposalID]bool{}
	refuse := func(c domain.LadoRuleCandidate, reason string) {
		run.Refuted = append(run.Refuted, domain.LadoRuleRefutedCandidate{
			Key:    domain.ClipLadoRuleText(c.Key, domain.LadoRuleProposalKeyMax),
			Name:   domain.ClipLadoRuleText(c.Name, domain.LadoRuleProposalNameMax),
			Reason: reason,
		})
	}
	for _, draft := range drafts {
		work := in.work
		old, rejudging := in.judged[domain.LadoRuleProposalID(strings.TrimSpace(string(draft.Rejudges)))]
		draft.Rejudges = ""
		if rejudging {
			draft.Rejudges = old.ID
			if drafted[old.ID] {
				refuse(draft, domain.LadoRuleRefusedOverLimit)
				continue
			}
			drafted[old.ID], answered[old.ID] = true, true
			work = old.Evidence
		}
		c, evidence, err := domain.ValidateLadoRuleCandidate(draft, work)
		if err == nil {
			err = domain.ValidateLadoRuleCase(c)
		}
		if err != nil {
			reason := domain.LadoRuleCandidateRefusal(err)
			if reason == "" {
				reason = domain.LadoRuleRefusedInvalidText
			}
			refuse(c, reason)
			continue
		}
		if c.Means != domain.LadoRuleMeansInstruction {
			c.Instruction = ""
		}
		switch {
		case c.Means == domain.LadoRuleMeansInstruction && slices.ContainsFunc(c.Signals, func(key string) bool { return in.failed[key] }):
			refuse(c, domain.LadoRuleRefusedInstructionFailed)
			continue
		case quotesCorrection(c, append(slices.Clone(in.corrections), correctionTexts(evidence)...)):
			refuse(c, domain.LadoRuleRefusedQuotesCorrection)
			continue
		case in.taken[c.Key] && (!rejudging || c.Key != old.Key):
			refuse(c, domain.LadoRuleRefusedDuplicateKey)
			continue
		case !rejudging && fresh >= in.maxCandidates:
			refuse(c, domain.LadoRuleRefusedOverLimit)
			continue
		}
		in.taken[c.Key] = true
		if !rejudging {
			fresh++
		}
		related := []domain.LadoRuleID{}
		for _, id := range c.RelatedRules {
			if _, ok := in.rules[id]; ok {
				related = append(related, id)
			}
		}
		c.RelatedRules = related
		out = append(out, &candidate{candidate: c, evidence: evidence})
	}
	return out
}

// quotesCorrection reports whether a text the model wrote for the candidate
// repeats one of the corrections.
func quotesCorrection(c domain.LadoRuleCandidate, corrections []string) bool {
	if len(corrections) == 0 {
		return false
	}
	texts := []string{
		c.Name, c.Category, c.Instruction, c.Rationale, c.Case.Asked, c.Case.Did, c.Case.Right, c.Change,
		c.Check.Input, c.Check.Decides, c.Check.Blocks, c.Check.Allows,
	}
	for _, r := range c.RuledOut {
		texts = append(texts, r.Why)
	}
	return slices.ContainsFunc(texts, func(text string) bool { return domain.LadoRuleQuotesCorrection(text, corrections) })
}

// judge records one lens's verdicts on the candidates still standing. A
// candidate without a verdict, or with one other than hold, is refuted by
// the lens and goes to run.Refuted with its reason.
func judge(candidates []*candidate, lens domain.LadoRuleCritiqueLens, verdicts []critiqueVerdict, run *domain.LadoRuleProposalRun) {
	byKey := map[string]critiqueVerdict{}
	for _, v := range verdicts {
		key := domain.NormalizeLadoRuleProposalKey(v.Key)
		if _, ok := byKey[key]; !ok {
			byKey[key] = v
		}
	}
	for _, c := range candidates {
		if c.refuted {
			continue
		}
		v, ok := byKey[c.candidate.Key]
		critique := domain.LadoRuleCritique{Lens: lens, Verdict: domain.LadoRuleVerdictRefute, Reason: reasonNoVerdict}
		if ok {
			if v.Verdict == domain.LadoRuleVerdictHold {
				critique.Verdict = domain.LadoRuleVerdictHold
			}
			critique.Reason = domain.ClipLadoRuleText(v.Reason, domain.LadoRuleCritiqueReasonMax)
		}
		c.critiques = append(c.critiques, critique)
		if critique.Verdict != domain.LadoRuleVerdictHold {
			c.refuted = true
			run.Refuted = append(run.Refuted, domain.LadoRuleRefutedCandidate{
				Key: c.candidate.Key, Name: c.candidate.Name, Lens: lens, Reason: critique.Reason,
			})
		}
	}
}

// propose stores a new candidate every lens held as a pending proposal of
// the run's project, scoped to that project.
func (s *Service) propose(ctx context.Context, run *domain.LadoRuleProposalRun, c *candidate) error {
	p := s.newProposal(run, c)
	if _, err := s.deps.Store.InsertLadoRuleProposal(ctx, p, domain.LadoAuditEvent{At: p.CreatedAt, Actor: actorLADO}); err != nil {
		return errors.Errorf("store the rule proposal %q: %w", c.candidate.Key, err)
	}
	return nil
}

// newProposal is the pending proposal a candidate becomes: an add proposal
// for an instruction for workers, an issue proposal for any other case.
func (s *Service) newProposal(run *domain.LadoRuleProposalRun, c *candidate) domain.LadoRuleProposal {
	d := c.candidate
	kind := domain.LadoRuleCaseKind(d)
	enforcement := domain.LadoEnforcementPrompt
	if kind == domain.LadoRuleProposalIssue {
		enforcement = ""
	}
	return domain.LadoRuleProposal{
		ProjectID:    run.ProjectID,
		Kind:         kind,
		State:        domain.LadoRuleProposalPending,
		Key:          d.Key,
		Scope:        domain.LadoScopeProject,
		ScopeID:      string(run.ProjectID),
		Name:         d.Name,
		Category:     d.Category,
		Instruction:  d.Instruction,
		Enforcement:  enforcement,
		Role:         d.Role,
		Case:         d.Case,
		Means:        d.Means,
		Change:       d.Change,
		Check:        d.Check,
		RuledOut:     d.RuledOut,
		Evidence:     c.evidence,
		Critiques:    c.critiques,
		RelatedRules: d.RelatedRules,
		RunID:        run.ID,
		CreatedAt:    s.now(),
	}
}
