package ladoproposal

import (
	"context"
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

// work is a run's steps, in a fixed order: read the signals and leave out
// those an earlier proposal cites; stop when no kind of them comes from two
// tasks (too_few_prs); for a scheduled run, stop when they are the signals
// of the project's last judged run (no_new_signals); then one draft call
// and one critique call per lens, and store each candidate all three held.
// It sets run's state and counts and returns the error of a failed run.
func (s *Service) work(ctx context.Context, run *domain.LadoRuleProposalRun) error {
	settings, err := s.deps.Store.LadoRuleProposalSettings(ctx)
	if err != nil {
		return errors.Errorf("read the rule proposal settings: %w", err)
	}
	now := s.now()
	materials, err := s.deps.Store.LadoRuleProposalMaterials(ctx, run.ProjectID, now.Add(-time.Duration(settings.WindowDays)*24*time.Hour))
	if err != nil {
		return errors.Errorf("read the rule proposal materials: %w", err)
	}
	proposals, err := s.deps.Store.ListLadoRuleProposals(ctx, domain.LadoRuleProposalFilter{ProjectID: run.ProjectID, All: true})
	if err != nil {
		return errors.Errorf("list the rule proposals: %w", err)
	}
	run.PRs = len(materials.PRs)

	// ① A signal is evidence of one proposal at most.
	work := withoutCited(collectSignals(materials), proposals)
	run.Signals = len(work)
	run.SignalsSHA256 = domain.LadoRuleSignalsSHA256(signalKeys(work))
	// ② Nothing could repeat: no agent call.
	if !domain.LadoRuleSignalsRepeat(work) {
		run.State, run.Reason = domain.LadoRuleRunNothingToDo, domain.LadoRuleRunReasonTooFewPRs
		return nil
	}
	// ③ A scheduled run does not judge the same signals twice.
	if run.Trigger == domain.LadoRuleRunSchedule {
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
	work, err = cutToSize(prioritized(work), settings.MaxInputKiB*1024)
	if err != nil {
		return err
	}
	if !domain.LadoRuleSignalsRepeat(work) {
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

	prompt, err := draftPrompt(pc, work, settings.MaxCandidates)
	if err != nil {
		return err
	}
	var draft draftOutput
	if err := call(prompt, &draft); err != nil {
		return err
	}
	run.Candidates = len(draft.Candidates)
	s.recordHits(ctx, draft.Hits, work, rules, now)

	candidates := screen(draft.Candidates, work, settings.MaxCandidates, takenKeys(proposals, rules), rules, run)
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
	for _, c := range candidates {
		if c.refuted {
			continue
		}
		if err := s.propose(ctx, run, c); err != nil {
			if !errors.Is(err, domain.ErrLadoRuleProposalDuplicateKey) {
				return err
			}
			run.Refuted = append(run.Refuted, domain.LadoRuleRefutedCandidate{
				Key: c.candidate.Key, Name: c.candidate.Name, Reason: domain.LadoRuleRefusedDuplicateKey,
			})
			continue
		}
		run.Proposed++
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
		if p.Kind == domain.LadoRuleProposalAdd && counts(p, rules) {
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

// takenKeys are the keys a new add proposal of the project may not take.
func takenKeys(proposals []domain.LadoRuleProposal, rules activeRules) map[string]bool {
	taken := map[string]bool{}
	for _, p := range proposals {
		if p.Kind == domain.LadoRuleProposalAdd && counts(p, rules) {
			taken[p.Key] = true
		}
	}
	return taken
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
	return critiqueCandidate{
		Key: c.candidate.Key, Name: c.candidate.Name, Category: c.candidate.Category,
		Instruction: c.candidate.Instruction, Rationale: c.candidate.Rationale,
		RelatedRules: c.candidate.RelatedRules, Evidence: evidence,
	}
}

// screen checks the drafts in order and keeps at most maxCandidates: each
// must pass ValidateLadoRuleCandidate against the work list, and take a key
// no earlier proposal holds and no earlier draft of the run took. A draft it
// drops goes to run.Refuted with its reason. The related rules keep only
// active rules.
func screen(drafts []domain.LadoRuleCandidate, work []domain.LadoRuleEvidence, maxCandidates int, taken map[string]bool, rules activeRules, run *domain.LadoRuleProposalRun) []*candidate {
	var out []*candidate
	refuse := func(c domain.LadoRuleCandidate, reason string) {
		run.Refuted = append(run.Refuted, domain.LadoRuleRefutedCandidate{
			Key:    domain.ClipLadoRuleText(c.Key, domain.LadoRuleProposalKeyMax),
			Name:   domain.ClipLadoRuleText(c.Name, domain.LadoRuleProposalNameMax),
			Reason: reason,
		})
	}
	for _, draft := range drafts {
		c, evidence, err := domain.ValidateLadoRuleCandidate(draft, work)
		if err != nil {
			reason := domain.LadoRuleCandidateRefusal(err)
			if reason == "" {
				reason = domain.LadoRuleRefusedInvalidText
			}
			refuse(c, reason)
			continue
		}
		if taken[c.Key] {
			refuse(c, domain.LadoRuleRefusedDuplicateKey)
			continue
		}
		if len(out) >= maxCandidates {
			refuse(c, domain.LadoRuleRefusedOverLimit)
			continue
		}
		taken[c.Key] = true
		related := []domain.LadoRuleID{}
		for _, id := range c.RelatedRules {
			if _, ok := rules[id]; ok {
				related = append(related, id)
			}
		}
		c.RelatedRules = related
		out = append(out, &candidate{candidate: c, evidence: evidence})
	}
	return out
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

// propose stores a candidate all three lenses held as a pending add
// proposal of the run's project, scoped to that project.
func (s *Service) propose(ctx context.Context, run *domain.LadoRuleProposalRun, c *candidate) error {
	now := s.now()
	_, err := s.deps.Store.InsertLadoRuleProposal(ctx, domain.LadoRuleProposal{
		ProjectID:    run.ProjectID,
		Kind:         domain.LadoRuleProposalAdd,
		State:        domain.LadoRuleProposalPending,
		Key:          c.candidate.Key,
		Scope:        domain.LadoScopeProject,
		ScopeID:      string(run.ProjectID),
		Name:         c.candidate.Name,
		Category:     c.candidate.Category,
		Instruction:  c.candidate.Instruction,
		Enforcement:  domain.LadoEnforcementPrompt,
		Evidence:     c.evidence,
		Critiques:    c.critiques,
		RelatedRules: c.candidate.RelatedRules,
		RunID:        run.ID,
		CreatedAt:    now,
	}, domain.LadoAuditEvent{At: now, Actor: actorLADO})
	if err != nil {
		return errors.Errorf("store the rule proposal %q: %w", c.candidate.Key, err)
	}
	return nil
}
