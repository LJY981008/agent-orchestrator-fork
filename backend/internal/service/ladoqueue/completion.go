package ladoqueue

// The completion check of a parts run (#122, docs/LJY-PRD/TDD.md §5.4). When
// the settings judge parts (LadoCompletionSettings.Parts) and a part's worker
// reports done, LADO records the check of that done report before it stops
// the worker: the tip of the part's branch in each repository and what the
// worker's folder left uncommitted, read while the folder still exists. The
// judge loop (ladotask) judges it.
//
// An enforced part (domain.LadoCompletionEnforced, with Parts on) merges
// only once its gate passes, and only the tip the passing check recorded:
// until then its worker keeps running and the part waits as
// completion_check, or completion_escalated once its checks escalated. When
// the branch moved past the tip a passing check judged, LADO asks the
// worker once to report done again, and an ended worker fails the attempt. A
// part that is not enforced records its check and merges at once, as
// before. Lowering the mode, or turning Parts off, releases a held part.
// Every worker prompt of a judged role carries the conditions and what the
// judge reads (completionSection).

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
)

// CompletionStore keeps completion checks. *store.Store implements it; a
// Store without it runs no completion check and holds no part.
type CompletionStore interface {
	LadoCompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error)
	CreateLadoCompletionCheck(ctx context.Context, c domain.LadoCompletionCheck, audit ...domain.LadoAuditEvent) (domain.LadoCompletionCheck, bool, error)
	LadoCompletionChecksBySession(ctx context.Context, sessionID domain.SessionID) ([]domain.LadoCompletionCheck, error)
	LatestLadoDoneReport(ctx context.Context, sessionID domain.SessionID) (domain.LadoCompletionDone, bool, error)
	// GetSession reads the worker's folder (Metadata.WorkspacePath).
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
}

// DirtyReader lists the paths that keep a work tree from being clean, as
// ladoverify's WorktreeCheck reads them (ladoverify.ExecGit.DirtyPaths):
// changes and untracked files, each untracked file on its own.
type DirtyReader interface {
	DirtyPaths(ctx context.Context, dir string) ([]string, error)
}

// errNoCheck means a done part LADO cannot judge: the plan names no such
// part, or its branch is gone. No gate holds it; mergeDone settles it.
var errNoCheck = errors.New("the part gets no completion check")

// defaultDirty is the system git's reader.
var defaultDirty DirtyReader = ladoverify.ExecGit{}

// completionStore returns the store's completion checks, false without.
func (s *Service) completionStore() (CompletionStore, bool) {
	cs, ok := s.deps.Store.(CompletionStore)
	return cs, ok
}

// partEnforced reports whether the part execution exec is enforced now
// (domain.LadoCompletionEnforced, which asks that parts are judged).
func partEnforced(settings domain.LadoCompletionSettings, exec domain.LadoExecution, multi bool) bool {
	exec.Role = domain.LadoRolePart
	return domain.LadoCompletionEnforced(settings, exec, multi)
}

// partGate is what a done part's completion check lets the pass do.
type partGate struct {
	// hold keeps the worker running and the part waiting, for reason with
	// detail.
	hold           bool
	reason, detail string
	// failed is set when the worker's session ended while its check found
	// conditions missing: the attempt failed.
	failed string
	// heads are the tips the merge must find, those of the passing check;
	// nil when no gate holds the part.
	heads map[string]string
	// released says a gate that did not pass let the part through because
	// the run is no longer enforced.
	released bool
	check    domain.LadoCompletionCheckID
}

// partCompletion records the check of a running part's newest done report,
// once, and returns what its gate lets the pass do. A read that failed is an
// error: the part stays as it is and the next pass tries again.
func (s *Service) partCompletion(ctx context.Context, r *partRun, i int) (partGate, error) {
	cs, ok := s.completionStore()
	if !ok {
		return partGate{}, nil
	}
	part := r.parts[i]
	settings, err := cs.LadoCompletionSettings(ctx)
	if err != nil {
		return partGate{}, errors.Errorf("read the completion settings: %w", err)
	}
	exec, known := r.execs[part.SessionID]
	if !known {
		exec = domain.LadoExecution{SessionID: part.SessionID, TaskID: r.task.ID, Role: domain.LadoRolePart, PartID: part.PartID}
	}
	checks, err := cs.LadoCompletionChecksBySession(ctx, part.SessionID)
	if err != nil {
		return partGate{}, err
	}
	done, found, err := cs.LatestLadoDoneReport(ctx, part.SessionID)
	if err != nil {
		return partGate{}, err
	}
	if found && domain.LadoCompletionJudgedRole(settings, domain.LadoRolePart) {
		check, created, err := s.recordPartCheck(ctx, cs, r, part, exec, settings, done, checks)
		if errors.Is(err, errNoCheck) {
			return partGate{}, nil
		}
		if err != nil {
			return partGate{}, err
		}
		if created {
			checks = append(checks, check)
		}
	}
	enforced := partEnforced(settings, exec, r.multi())
	tips := map[string]string{}
	headOK := func(heads map[string]string) bool {
		current, err := s.partTips(ctx, r, part)
		if err != nil || len(current) != len(heads) {
			return false
		}
		for repo, sha := range heads {
			if current[repo] != sha {
				return false
			}
		}
		tips = current
		return true
	}
	gate := domain.LadoCompletionGateOf(checks, done, enforced, headOK)
	switch {
	case !gate.Applies:
		return partGate{}, nil
	case gate.Outcome == domain.LadoCompletionGatePass:
		g := partGate{released: gate.Released, check: gate.Check.ID}
		if !gate.Accepted && !gate.Released {
			g.heads = tips
		}
		return g, nil
	}
	g := partGate{hold: true, reason: domain.LadoWaitingCompletionCheck, detail: string(gate.Check.ID)}
	if gate.Outcome == domain.LadoCompletionGateEscalated {
		g.reason = domain.LadoWaitingCompletionEscalated
	}
	ended := !known || exec.SessionTerminated
	switch {
	case ended && gate.Code == domain.LadoCodeCompletionIncomplete:
		g.failed = "the part's worker ended while its completion check found conditions missing"
	case ended && gate.Code == domain.LadoCodeCompletionStale:
		g.failed = "the part's worker ended after its branch moved past the tip its passing completion check judged"
	case gate.Code == domain.LadoCodeCompletionStale:
		// No new check comes without a new done report: ask the worker for
		// one at its current tip.
		s.nudgeStalePart(ctx, r, part, gate.Check)
	}
	return g, nil
}

// nudgeStalePart asks a held part's worker, once for each check, to report
// done again: its check passed, but its branch moved past the tip the check
// judged, and LADO merges only a judged tip. The new done report gets a new
// check of the current tip.
func (s *Service) nudgeStalePart(ctx context.Context, r *partRun, part domain.LadoTaskPart, check domain.LadoCompletionCheck) {
	if s.deps.Sender == nil || check.ID == "" {
		return
	}
	s.mu.Lock()
	sent := s.staleNudged[check.ID]
	s.mu.Unlock()
	if sent {
		return
	}
	message := fmt.Sprintf("LADO's completion check %s passed your done report, but your branch has moved since the tip it judged, "+
		"and LADO merges only a tip its completion check judged. Commit every change, then report done again with `ao report --done` "+
		"so LADO judges your branch's current tip.", check.ID)
	if err := s.deps.Sender.Send(ctx, part.SessionID, message); err != nil {
		s.deps.Log.Warn("LADO could not ask a part's worker to report done again after its branch moved", "task", r.task.ID, "part", part.PartID, "check", check.ID, "err", err)
		return
	}
	s.mu.Lock()
	if s.staleNudged == nil {
		s.staleNudged = map[domain.LadoCompletionCheckID]bool{}
	}
	s.staleNudged[check.ID] = true
	s.mu.Unlock()
	s.deps.Log.Info("LADO asked a part's worker to report done again: its branch moved past the judged tip", "task", r.task.ID, "part", part.PartID, "check", check.ID)
}

// recordPartCheck makes the check of a part's done report when it has none:
// the conditions of the part, the tip of its branch in each repository and
// the uncommitted paths of the worker's folder. A part the plan cannot judge
// (no such part, or a branch that is gone) gets no check, is logged and
// gives errNoCheck.
func (s *Service) recordPartCheck(ctx context.Context, cs CompletionStore, r *partRun, part domain.LadoTaskPart, exec domain.LadoExecution,
	settings domain.LadoCompletionSettings, done domain.LadoCompletionDone, checks []domain.LadoCompletionCheck) (domain.LadoCompletionCheck, bool, error) {
	for _, c := range checks {
		if c.ReportID == done.ReportID {
			return c, false, nil
		}
	}
	mode := domain.LadoCompletionCheckMode(settings, exec, r.multi())
	if mode == "" {
		return domain.LadoCompletionCheck{}, false, nil
	}
	in, err := s.input(ctx, r)
	if err != nil {
		return domain.LadoCompletionCheck{}, false, err
	}
	plan, _ := domain.ParseLadoPlan([]byte(in.PlanText), domain.LadoPlanExpectations{Task: r.task.ID, Issue: r.task.IssueRef})
	heads, err := s.partTips(ctx, r, part)
	if err != nil {
		return domain.LadoCompletionCheck{}, false, err
	}
	for repo, sha := range heads {
		if sha == "" {
			// mergeDone fails the attempt for the missing branch.
			s.deps.Log.Warn("LADO could not record a part's completion check: its branch is gone", "task", r.task.ID, "part", part.PartID, "repo", repo)
			return domain.LadoCompletionCheck{}, false, errNoCheck
		}
	}
	now := s.deps.Clock().UTC()
	check, err := domain.NewLadoCompletionCheck(domain.LadoCompletionCheckInput{
		ID:                 domain.LadoCompletionCheckID(domain.LadoCompletionCheckIDPrefix + s.deps.NewID()),
		TaskID:             r.task.ID,
		ExecutionSessionID: part.SessionID,
		ReportID:           done.ReportID,
		ReportedAt:         done.At,
		Mode:               mode,
		Role:               domain.LadoRolePart,
		PartID:             part.PartID,
		Plan:               plan,
		Heads:              heads,
		Dirty:              s.partDirty(ctx, cs, r, part),
		Now:                now,
	})
	if err != nil {
		s.deps.Log.Warn("LADO could not record a part's completion check", "task", r.task.ID, "part", part.PartID, "err", err)
		return domain.LadoCompletionCheck{}, false, errNoCheck
	}
	stored, created, err := cs.CreateLadoCompletionCheck(context.WithoutCancel(ctx), check, completionAudit(now, domain.LadoCompletionAuditCheckStarted, check.ID, map[string]any{
		"task": r.task.ID, "session": part.SessionID, "role": domain.LadoRolePart, "part": part.PartID, "mode": mode, "report": done.ReportID, "heads": heads,
	}))
	if err != nil {
		return domain.LadoCompletionCheck{}, false, errors.Errorf("record the completion check of part %s: %w", part.PartID, err)
	}
	if created {
		s.deps.Log.Info("LADO recorded a part's completion check", "task", r.task.ID, "part", part.PartID, "check", stored.ID, "mode", mode)
	}
	return stored, created, nil
}

// partTips reads the tip of the part's branch in each of the run's
// repositories, by its folder ("" in a run in one repository); a tip is ""
// when the branch is gone.
func (s *Service) partTips(ctx context.Context, r *partRun, part domain.LadoTaskPart) (map[string]string, error) {
	if !r.multi() {
		tip, err := s.deps.PartGit.BranchSHA(ctx, r.run.RepoDir, part.Branch)
		if err != nil {
			return nil, err
		}
		return map[string]string{"": tip}, nil
	}
	tips := make(map[string]string, len(r.repos))
	for _, repo := range r.repos {
		tip, err := s.deps.PartGit.BranchSHA(ctx, repo.Dir, part.Branch)
		if err != nil {
			return nil, err
		}
		tips[strings.Trim(repo.Relative, "/")] = tip
	}
	return tips, nil
}

// partDirty lists what the part's worker left uncommitted in its folder, as
// "<repo>/<path>" in a run in several repositories. A folder LADO cannot
// read is logged and lists nothing: the judge then reads the commits only.
func (s *Service) partDirty(ctx context.Context, cs CompletionStore, r *partRun, part domain.LadoTaskPart) []string {
	rec, ok, err := cs.GetSession(ctx, part.SessionID)
	if err != nil || !ok || rec.Metadata.WorkspacePath == "" {
		s.deps.Log.Warn("LADO could not find a part worker's folder for its completion check", "task", r.task.ID, "part", part.PartID, "err", err)
		return nil
	}
	reader := s.deps.Dirty
	if reader == nil {
		reader = defaultDirty
	}
	if !r.multi() {
		paths, err := reader.DirtyPaths(ctx, rec.Metadata.WorkspacePath)
		if err != nil {
			s.deps.Log.Warn("LADO could not read a part worker's folder for its completion check", "task", r.task.ID, "part", part.PartID, "err", err)
		}
		return paths
	}
	var dirty []string
	for _, repo := range r.repos {
		relative := strings.Trim(repo.Relative, "/")
		paths, err := reader.DirtyPaths(ctx, filepath.Join(rec.Metadata.WorkspacePath, filepath.FromSlash(relative)))
		if err != nil {
			s.deps.Log.Warn("LADO could not read a part worker's folder for its completion check", "task", r.task.ID, "part", part.PartID,
				"repo", relative, "err", err)
			continue
		}
		for _, p := range paths {
			dirty = append(dirty, relative+"/"+p)
		}
	}
	return dirty
}

// holdPart keeps a done part's worker running while its completion check
// has not passed, recording why the part waits when that changed.
func (s *Service) holdPart(ctx context.Context, r *partRun, i int, g partGate) error {
	part := &r.parts[i]
	if part.WaitingReason == g.reason && part.WaitingDetail == g.detail {
		return nil
	}
	next := *part
	next.WaitingReason, next.WaitingDetail = g.reason, g.detail
	if err := s.writePart(ctx, part, next); err != nil {
		return err
	}
	s.deps.Log.Info("LADO holds a done part until its completion check passes", "task", r.task.ID, "part", part.PartID, "reason", g.reason, "check", g.detail)
	return nil
}

// completionAudit is an audit event of LADO about a completion check.
func completionAudit(at time.Time, action string, check domain.LadoCompletionCheckID, payload map[string]any) domain.LadoAuditEvent {
	data, _ := json.Marshal(payload)
	return domain.LadoAuditEvent{
		At: at.UTC(), Actor: "lado", Action: action, SubjectKind: domain.LadoCompletionAuditSubjectKind, SubjectID: string(check), Payload: data,
	}
}

// completionHoldsDeadline reports whether an enforced part execution past
// its deadline waits for its completion check rather than for its worker:
// its newest check waits for or is in its judgement, or escalated to a
// human. The deadline then does not stop it.
func (s *Service) completionHoldsDeadline(ctx context.Context, exec domain.LadoExecution) bool {
	cs, ok := s.completionStore()
	if !ok || exec.Role != domain.LadoRolePart {
		return false
	}
	checks, err := cs.LadoCompletionChecksBySession(ctx, exec.SessionID)
	if err != nil || len(checks) == 0 {
		return false
	}
	newest := checks[len(checks)-1]
	for _, c := range checks {
		if c.CreatedAt.After(newest.CreatedAt) {
			newest = c
		}
	}
	if newest.Mode != domain.LadoCompletionEnforce {
		return false
	}
	switch newest.State {
	case domain.LadoCompletionWaiting, domain.LadoCompletionJudging, domain.LadoCompletionEscalated:
	default:
		return false
	}
	settings, err := cs.LadoCompletionSettings(ctx)
	if err != nil {
		return false
	}
	// An enforce check is never a multi-repository run's.
	return partEnforced(settings, exec, false)
}

// completionPrompt is the completion section of a worker of role (and part)
// that LADO judges under the settings now, "" for one it does not judge.
// multi says the run is in several repositories, whose checks LADO only
// observes. A worker starts now, so it is enforced when the mode is.
func (s *Service) completionPrompt(ctx context.Context, plan domain.LadoPlan, role, partID string, multi bool) string {
	cs, ok := s.completionStore()
	if !ok {
		return ""
	}
	settings, err := cs.LadoCompletionSettings(ctx)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the completion settings for a worker's prompt", "err", err)
		return ""
	}
	if !domain.LadoCompletionJudgedRole(settings, role) {
		return ""
	}
	conditions, err := domain.LadoCompletionConditions(plan, role, partID)
	if err != nil {
		return ""
	}
	return completionSection(conditions, role, settings.Mode == domain.LadoCompletionEnforce && !multi)
}

// completionConditionMaxRunes cuts a condition's text in the prompt; the
// plan above carries it whole.
const completionConditionMaxRunes = 400

// completionSection tells a worker that a separate model checks its done
// report against conditions: their ids and text, to commit everything
// before done, and to give evidence by id in the done note. enforce says
// the verdict comes back and holds the work: the part's merge, or the
// integration approval.
func completionSection(conditions []domain.LadoCompletionCondition, role string, enforce bool) string {
	if len(conditions) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n## Completion check\n\n")
	b.WriteString("When you report done, a separate model that did not do the work checks the commit you leave against these conditions:\n\n")
	for _, c := range conditions {
		text := oneLine(c.Text)
		if utf8.RuneCountInString(text) > completionConditionMaxRunes {
			text = string([]rune(text)[:completionConditionMaxRunes]) + "…"
		}
		fmt.Fprintf(&b, "- `%s`: %s\n", c.ID, text)
	}
	b.WriteString("\nBefore you run `ao report --done`, commit all of your work: when you report done, LADO records your head and every uncommitted or untracked file in your folder, and `" +
		domain.LadoCompletionCommitConditionID + "` fails on any. ")
	b.WriteString("The judge reads your commits and your done note, not your session, and it cannot run commands: " +
		"so in the done note give, for each condition id, the evidence that it is met, such as the files or commits that do it, " +
		"and for each test command what you ran and its result (for example `S1: svc/a.go adds the service; T1: ran, passed`).\n")
	switch {
	case !enforce:
		b.WriteString("LADO records the judge's verdict for the developer; it does not hold your work.\n")
	case role == domain.LadoRolePart:
		b.WriteString("If the judge finds conditions missing, LADO sends you their ids and why: fix them, commit, and report done again. " +
			"LADO merges your part only after a check passes, and only the commit that check read.\n")
	default:
		b.WriteString("If the judge finds conditions missing, LADO sends you their ids and why: fix them, commit, push, and report done again. " +
			"The developer cannot approve the integration until a check passes on a commit your pull request holds.\n")
	}
	return b.String()
}

// planOf reads the run input's approved plan, as the prompts do.
func planOf(in ladotask.RunInput) domain.LadoPlan {
	plan, _ := domain.ParseLadoPlan([]byte(in.PlanText), domain.LadoPlanExpectations{})
	return plan
}
