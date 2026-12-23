package ladoskillproposal

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

const (
	// actorLADO is the actor of what the service decides by itself.
	actorLADO = "lado"
	// actorDeveloper is the actor of a decision through the API.
	actorDeveloper = "api"
	// callTimeout bounds one agent call.
	callTimeout = 10 * time.Minute
	// finishTimeout bounds recording a run's end after its context ended.
	finishTimeout = 5 * time.Second
	// maxRunErrorLen bounds the error text a failed run keeps.
	maxRunErrorLen = 500
	// minCreateCites is the least number of signals a create proposal cites.
	minCreateCites = 2
	// noticeKeyPrefix starts the key of a run's notice.
	noticeKeyPrefix = "lado-skill-proposal-run:"
)

// skillName is the form of a new skill's name.
var skillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// errAgentUnsupported is a plan stage agent the background call cannot run.
var errAgentUnsupported = errors.New("the plan stage's agent cannot make a background call")

// startRun stores a running run of the project.
func (s *Service) startRun(ctx context.Context, project domain.ProjectID, trigger domain.LadoSkillProposalRunTrigger) (domain.LadoSkillProposalRun, error) {
	run := domain.LadoSkillProposalRun{
		ID:        domain.LadoSkillProposalRunID(s.deps.NewID()),
		ProjectID: project,
		Trigger:   trigger,
		State:     domain.LadoSkillProposalRunRunning,
		StartedAt: s.now(),
	}
	if err := s.deps.Store.CreateLadoSkillProposalRun(ctx, run); err != nil {
		return domain.LadoSkillProposalRun{}, errors.Errorf("start the skill proposal run of %s: %w", project, err)
	}
	return run, nil
}

// executeRun does a started run's work and stores how it ended: done,
// nothing_to_do, or failed with its reason. The end is stored even when the
// run's context ended.
func (s *Service) executeRun(ctx context.Context, run domain.LadoSkillProposalRun) (domain.LadoSkillProposalRun, error) {
	if err := s.work(ctx, &run); err != nil {
		run.State = domain.LadoSkillProposalRunFailed
		switch {
		case run.Reason != "":
		case ctx.Err() != nil:
			run.Reason = domain.LadoSkillProposalReasonInterrupted
		default:
			run.Reason = clip(err.Error(), maxRunErrorLen)
		}
		s.deps.Log.Warn("lado skill proposal run failed", "run", run.ID, "project", run.ProjectID, "err", err)
	}
	run.FinishedAt = s.now()
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
	defer cancel()
	if err := s.deps.Store.FinishLadoSkillProposalRun(saveCtx, run); err != nil {
		return run, errors.Errorf("finish the skill proposal run %s: %w", run.ID, err)
	}
	return run, nil
}

// work is a run's steps, in a fixed order: read the signals and group them
// without the signals earlier proposals of the same target used; stop when
// no group reaches the thresholds (below_threshold) or every one has a
// target an open proposal holds (all_held); for a scheduled run, stop when
// the groups are the last judged run's (no_new_signals); then one draft
// call and, when a proposal passed the code's checks, one critique call;
// store what the critique kept and send one notice. It sets run's state and
// counts and returns the error of a failed run.
func (s *Service) work(ctx context.Context, run *domain.LadoSkillProposalRun) error {
	settings, err := s.settings(ctx, run.ProjectID)
	if err != nil {
		return err
	}
	skills, err := s.skillList(ctx, run.ProjectID)
	if err != nil {
		return err
	}
	snap, err := s.collectSet(ctx, run.ProjectID, settings, skills)
	if err != nil {
		return err
	}
	run.Truncated = snap.Truncated
	proposals, err := s.deps.Store.ListLadoSkillProposals(ctx, run.ProjectID)
	if err != nil {
		return errors.Errorf("list the skill proposals of %s: %w", run.ProjectID, err)
	}
	held, err := s.holding(ctx, proposals)
	if err != nil {
		return err
	}

	// ① The code groups the signals; no group above the thresholds is no call.
	groups := judge(snap, settings, usedSignals(proposals))
	run.Groups = len(groups)
	if len(groups) == 0 {
		run.State, run.Reason = domain.LadoSkillProposalRunNothingToDo, domain.LadoSkillProposalReasonBelowThreshold
		return nil
	}
	// ② A target with an open proposal waits for it.
	var free []group
	for _, g := range groups {
		if !held.holds(g) {
			free = append(free, g)
		}
	}
	if len(free) == 0 {
		run.State, run.Reason = domain.LadoSkillProposalRunNothingToDo, domain.LadoSkillProposalReasonAllHeld
		return nil
	}
	run.SignalsSHA256 = signalsHash(free)
	// ③ A scheduled run does not judge the same signals twice.
	if run.Trigger == domain.LadoSkillProposalRunSchedule {
		last, ok, err := s.deps.Store.LastJudgedLadoSkillProposalRun(ctx, run.ProjectID)
		if err != nil {
			return errors.Errorf("read the last judged skill proposal run of %s: %w", run.ProjectID, err)
		}
		if ok && last.SignalsSHA256 == run.SignalsSHA256 {
			run.State, run.Reason = domain.LadoSkillProposalRunNothingToDo, domain.LadoSkillProposalReasonNoNewSignals
			return nil
		}
	}

	harness, config, err := s.deps.Agent.StageAgent(ctx, run.ProjectID, domain.LadoStagePlan)
	if err != nil {
		return errors.Errorf("read the plan stage's agent: %w", err)
	}
	if harness != domain.HarnessClaudeCode && harness != domain.HarnessCodex {
		run.Reason = domain.LadoSkillProposalReasonAgentUnsupported
		return errors.Errorf("%w: %s", errAgentUnsupported, harness)
	}
	// ④ The strongest groups, at most twice maxProposals, within maxInputKiB.
	if len(free) > 2*settings.MaxProposals {
		free = free[:2*settings.MaxProposals]
	}
	sent := make([]sentGroup, len(free))
	for i, g := range free {
		sent[i] = sentGroup{ID: "g" + strconv.Itoa(i+1), group: g}
	}
	views, err := fitGroups(sent, settings.MaxInputKiB*1024)
	if err != nil {
		return err
	}
	sent = sent[:len(views)]
	taken := pendingNames(proposals)
	pc, err := s.promptContext(ctx, run.ProjectID, taken)
	if err != nil {
		return err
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
	prompt, err := draftPrompt(pc, views, settings.MaxProposals)
	if err != nil {
		return err
	}
	var draft draftOutput
	if err := call(prompt, &draft); err != nil {
		return err
	}
	candidates := screen(draft.Proposals, sent, skills, taken, settings.MaxProposals)
	if len(candidates) == 0 {
		run.State = domain.LadoSkillProposalRunDone
		return nil
	}
	prompt, err = critiquePrompt(pc, critiqueItems(candidates))
	if err != nil {
		return err
	}
	var critique critiqueOutput
	if err := call(prompt, &critique); err != nil {
		return err
	}
	keep := kept(critique.Verdicts)
	now := s.now()
	var titles []string
	for _, c := range candidates {
		if !keep[c.group.ID] {
			continue
		}
		p := c.proposal
		p.ID = domain.LadoSkillProposalID(s.deps.NewID())
		p.ProjectID, p.RunID, p.State, p.CreatedAt = run.ProjectID, run.ID, domain.LadoSkillProposalPending, now
		created, err := s.deps.Store.CreateLadoSkillProposal(ctx, p)
		if err != nil {
			return errors.Errorf("store a skill proposal of %s: %w", run.ProjectID, err)
		}
		if !created {
			// Another proposal of the target became pending meanwhile.
			continue
		}
		run.Proposed++
		titles = append(titles, p.Title)
	}
	run.State = domain.LadoSkillProposalRunDone
	if run.Proposed > 0 {
		s.notify(ctx, *run, titles, now)
	}
	return nil
}

// notify sends the run's one notice to the project's orchestrator. A failed
// notice is only logged: the card shows the proposals.
func (s *Service) notify(ctx context.Context, run domain.LadoSkillProposalRun, titles []string, at time.Time) {
	_, err := s.deps.Store.AddLadoOrchestratorNotice(ctx, domain.LadoOrchestratorNotice{
		ProjectID:  run.ProjectID,
		Key:        noticeKeyPrefix + string(run.ID),
		Text:       domain.LadoNoticeSkillProposedIn(s.language(ctx), run.Proposed, titles),
		OccurredAt: at,
	})
	if err != nil {
		s.deps.Log.Warn("lado skill proposal run: send the notice", "run", run.ID, "project", run.ProjectID, "err", err)
	}
}

// holding reads which proposals hold their target: pending ones, and
// approved ones whose filing did not finish or whose task is still open.
func (s *Service) holding(ctx context.Context, proposals []domain.LadoSkillProposal) (holding, error) {
	var out holding
	for _, p := range proposals {
		switch p.State {
		case domain.LadoSkillProposalPending:
			out = append(out, p)
		case domain.LadoSkillProposalApproved:
			if p.FilingState != domain.LadoSkillProposalFiled || p.TaskID == "" {
				if p.FilingState != domain.LadoSkillProposalFilingNone {
					out = append(out, p)
				}
				continue
			}
			open, err := s.taskOpen(ctx, p.TaskID)
			if err != nil {
				return nil, err
			}
			if open {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// taskOpen reports whether the task exists and is neither cancelled nor
// closed.
func (s *Service) taskOpen(ctx context.Context, id domain.LadoTaskID) (bool, error) {
	t, ok, err := s.deps.Store.LadoTask(ctx, id)
	if err != nil {
		return false, errors.Errorf("read the task %s: %w", id, err)
	}
	return ok && openTask(t), nil
}

func openTask(t domain.LadoTask) bool {
	return t.CancelledAt.IsZero() && t.Issue.State != domain.IssueDone && t.Issue.State != domain.IssueCancelled
}

// pendingNames are the names of new skills pending proposals hold, lower
// case, in a workspace with their repository in front (skillKey).
func pendingNames(proposals []domain.LadoSkillProposal) map[string]bool {
	out := map[string]bool{}
	for _, p := range proposals {
		if p.State == domain.LadoSkillProposalPending && p.Kind == domain.LadoSkillProposalCreate && p.Skill != "" {
			out[skillKey(p.Repo, p.Skill)] = true
		}
	}
	return out
}

// promptContext reads what both prompts share: the language, the project's
// skills with their descriptions (in a workspace named with their
// repository, domain.LadoSkillDisplayName) and the taken names.
func (s *Service) promptContext(ctx context.Context, project domain.ProjectID, taken map[string]bool) (promptContext, error) {
	list, _, err := s.deps.Skills.ReferenceList(ctx, project)
	if err != nil {
		return promptContext{}, errors.Errorf("list the project references of %s: %w", project, err)
	}
	pc := promptContext{Language: s.language(ctx), Workspace: list.Workspace, Skills: []promptSkill{}, Taken: []string{}}
	for _, ref := range list.Refs {
		if ref.Kind != domain.LadoSetupKindSkill || ref.Name == "" || len(pc.Skills) == maxPromptSkills {
			continue
		}
		name := ref.Name
		if list.Workspace {
			name = domain.LadoSkillDisplayName(cmp.Or(ref.Repo, domain.LadoSkillRepoRoot), ref.Name)
		}
		pc.Skills = append(pc.Skills, promptSkill{Name: name, Description: clip(ref.Description, maxPromptText)})
	}
	for name := range taken {
		pc.Taken = append(pc.Taken, name)
	}
	slices.Sort(pc.Taken)
	return pc, nil
}

// candidate is a drafted proposal that passed the code's checks.
type candidate struct {
	group    sentGroup
	proposal domain.LadoSkillProposal
}

// screen keeps the drafts the code accepts, at most maxProposals: a
// "propose" for a group it sent, one per group, with a valid name, texts in
// their bounds, cites from the group's signals and no secret.
func screen(drafts []draftProposal, sent []sentGroup, skills skillSet, taken map[string]bool, maxProposals int) []candidate {
	byID := map[string]sentGroup{}
	for _, g := range sent {
		byID[g.ID] = g
	}
	seen := map[string]bool{}
	names := map[string]bool{}
	var out []candidate
	for _, d := range drafts {
		if len(out) == maxProposals {
			break
		}
		g, ok := byID[strings.TrimSpace(d.Group)]
		if !ok || seen[g.ID] || strings.TrimSpace(d.Verdict) != verdictPropose {
			continue
		}
		p, ok := checkDraft(d, g, skills, taken, names)
		if !ok {
			continue
		}
		seen[g.ID] = true
		if p.Kind == domain.LadoSkillProposalCreate {
			names[skillKey(p.Repo, p.Skill)] = true
		}
		out = append(out, candidate{group: g, proposal: p})
	}
	return out
}

// checkDraft turns one draft into the proposal it makes, or false when the
// code refuses it. The proposal's repositories are the group's, whatever the
// draft says.
func checkDraft(d draftProposal, g sentGroup, skills skillSet, taken, names map[string]bool) (domain.LadoSkillProposal, bool) {
	p := domain.LadoSkillProposal{
		Kind:       g.proposalKind(),
		TargetKey:  g.Target,
		Repo:       g.Repo,
		OtherRepos: slices.Clone(g.OtherRepos),
		Title:      strings.TrimSpace(d.Title),
		Feature:    strings.TrimSpace(d.Feature),
		Reason:     strings.TrimSpace(d.Reason),
		Folders:    append([]string{}, g.Folders...),
		Signals:    g.signals(),
	}
	name := strings.TrimSpace(d.Skill)
	if p.Kind == domain.LadoSkillProposalUpdate {
		if !strings.EqualFold(name, g.Skill) {
			return domain.LadoSkillProposal{}, false
		}
		p.Skill = g.Skill
	} else {
		if !skillName.MatchString(name) {
			return domain.LadoSkillProposal{}, false
		}
		if key := skillKey(g.Repo, name); skills.exists(g.Repo, name) || taken[key] || names[key] {
			return domain.LadoSkillProposal{}, false
		}
		p.Skill = name
	}
	if p.Feature == "" {
		p.Feature = p.Skill
		if g.Kind == groupFolder && len(g.Folders) > 0 {
			p.Feature = g.Folders[0]
		}
	}
	if !filled(p.Title, domain.LadoSkillProposalTitleMax) || !filled(p.Feature, domain.LadoSkillProposalTitleMax) ||
		!filled(p.Reason, domain.LadoSkillProposalReasonMax) {
		return domain.LadoSkillProposal{}, false
	}
	if len(d.Outline) == 0 || len(d.Outline) > domain.LadoSkillProposalOutlineMax {
		return domain.LadoSkillProposal{}, false
	}
	for _, item := range d.Outline {
		item = strings.TrimSpace(item)
		if !filled(item, domain.LadoSkillProposalOutlineItemMax) {
			return domain.LadoSkillProposal{}, false
		}
		p.Outline = append(p.Outline, item)
	}
	evidence, ok := cites(d.Cites, p.Signals)
	if !ok {
		return domain.LadoSkillProposal{}, false
	}
	notes := 0
	for _, e := range evidence {
		if e.Kind == domain.LadoSkillSignalNote {
			notes++
		}
	}
	if (p.Kind == domain.LadoSkillProposalUpdate && notes < 1) || (p.Kind == domain.LadoSkillProposalCreate && len(evidence) < minCreateCites) {
		return domain.LadoSkillProposal{}, false
	}
	p.Evidence = evidence
	if secret(append([]string{p.Skill, p.Title, p.Feature, p.Reason}, p.Outline...)...) {
		return domain.LadoSkillProposal{}, false
	}
	return p, true
}

// cites returns the group's signals the keys name, without repeats; false
// when a key is not one of the group's.
func cites(keys []string, signals []domain.LadoSkillSignal) ([]domain.LadoSkillSignal, bool) {
	byKey := make(map[string]domain.LadoSkillSignal, len(signals))
	for _, sig := range signals {
		byKey[sig.Key()] = sig
	}
	seen := map[string]bool{}
	var out []domain.LadoSkillSignal
	for _, key := range keys {
		key = strings.TrimSpace(key)
		sig, ok := byKey[key]
		if !ok {
			return nil, false
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, sig)
	}
	return out, true
}

// filled reports whether text is not empty and at most most runes long.
func filled(text string, most int) bool {
	n := utf8.RuneCountInString(text)
	return n >= 1 && n <= most
}

// critiqueItems are the candidates as the critique prompt shows them, with
// the signals they cite.
func critiqueItems(candidates []candidate) []critiqueItem {
	items := make([]critiqueItem, 0, len(candidates))
	for _, c := range candidates {
		cited := map[string]bool{}
		for _, e := range c.proposal.Evidence {
			cited[e.Key()] = true
		}
		var signals []promptSignal
		for _, sig := range newPromptGroup(c.group).Signals {
			if cited[sig.Key] {
				signals = append(signals, sig)
			}
		}
		items = append(items, critiqueItem{
			Group: c.group.ID, Kind: string(c.proposal.Kind), Repo: c.proposal.Repo, OtherRepos: c.proposal.OtherRepos,
			Skill: c.proposal.Skill, Title: c.proposal.Title,
			Feature: c.proposal.Feature, Reason: c.proposal.Reason, Outline: c.proposal.Outline, Cited: nonNil(signals),
		})
	}
	return items
}

// kept are the groups the critique's first verdict for each keeps.
func kept(verdicts []critiqueVerdict) map[string]bool {
	out := map[string]bool{}
	seen := map[string]bool{}
	for _, v := range verdicts {
		id := strings.TrimSpace(v.Group)
		if seen[id] {
			continue
		}
		seen[id] = true
		out[id] = strings.TrimSpace(v.Verdict) == verdictKeep
	}
	return out
}
