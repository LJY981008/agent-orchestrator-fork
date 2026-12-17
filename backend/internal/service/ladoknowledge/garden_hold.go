package ladoknowledge

// The outcome of a gardener run and the holds it leaves (issue #188,
// docs/LJY-PRD/adr/0015-knowledge-archive-and-gardener.md). A run that ends
// without resolving its trigger holds that trigger: GardenDue does not start
// a run for it again until the hold's cooldown ends, its measure gets worse
// (domain.LadoGardenWorse) or the condition is gone. The outcome is settled
// where the run ends, in the same garden.json write (requestGardenRunLocked,
// finishGardenRunLocked, failGardenRunLocked); GardenDue settles only a run
// whose end could not measure the notes, and drops the holds that ended.

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Audit actions of the holds.
const (
	AuditGardenHeld     = "knowledge.garden_held"
	AuditGardenReleased = "knowledge.garden_released"
)

// GardenFailureEmptyWorklist is the failure code of a run whose work list
// emptied between the request and the start (ladotask's
// GardenFailedEmptyWorklist): it ends as nothing_to_do.
const GardenFailureEmptyWorklist = "empty_worklist"

// Why a hold ended, in the knowledge.garden_released audit.
const (
	gardenReleaseResolved = "resolved"
	gardenReleaseGone     = "condition_gone"
	gardenReleaseExpired  = "cooldown_ended"
	gardenReleaseReplaced = "replaced"
)

// GardenMeasure is a project's notes as a trigger sees them, before and
// after a run.
type GardenMeasure struct {
	// Notes counts every note, as the note cap does.
	Notes int `json:"notes"`
	// Stale counts the notes needing checking outside
	// domain.LadoGardenRecheckGrace.
	Stale int `json:"stale"`
	// Compared says LADO compared the notes with the base branch; Stale is
	// zero otherwise.
	Compared bool `json:"compared"`
	// IndexDropped counts the notes the session index leaves out.
	IndexDropped int `json:"indexDropped"`
}

// value is the measure of trigger: what LadoGardenWorse compares.
func (m GardenMeasure) value(trigger string) int {
	switch trigger {
	case GardenTriggerNoteCount:
		return m.Notes
	case GardenTriggerStaleCount:
		return m.Stale
	case GardenTriggerIndexOverflow:
		return m.IndexDropped
	}
	return 0
}

// gardenConditionHolds reports whether trigger's condition holds in m under
// set: the notes reach NoteThreshold, the notes needing checking outside the
// grace reach StaleThreshold where LADO compares, or the session index
// leaves notes out while IndexOverflow is on.
func gardenConditionHolds(trigger string, set domain.LadoKnowledgeGardenSettings, m GardenMeasure) bool {
	switch trigger {
	case GardenTriggerNoteCount:
		return m.Notes >= set.NoteThreshold()
	case GardenTriggerStaleCount:
		return m.Compared && m.Stale >= set.StaleThreshold(m.Notes)
	case GardenTriggerIndexOverflow:
		return set.IndexOverflow && m.IndexDropped > 0
	}
	return false
}

// gardenConditionGone reports whether m shows trigger's condition gone.
// Where LADO did not compare, the notes needing checking are unknown, so
// stale_count is not gone.
func gardenConditionGone(trigger string, set domain.LadoKnowledgeGardenSettings, m GardenMeasure) bool {
	if trigger == GardenTriggerStaleCount && !m.Compared {
		return false
	}
	return !gardenConditionHolds(trigger, set, m)
}

// GardenHold is a trigger LADO does not start a run for until Until, unless
// its measure gets worse than Measure (domain.LadoGardenWorse) or its
// condition is gone.
type GardenHold struct {
	Trigger string `json:"trigger"`
	// RunID is the run that left the trigger unresolved.
	RunID string    `json:"runId"`
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Measure is the notes when the trigger was held.
	Measure GardenMeasure `json:"measure"`
	// Reason is the run's OutcomeReason.
	Reason string `json:"reason"`
}

// blocks reports whether the hold keeps GardenDue from trigger now, with
// the notes as m.
func (h GardenHold) blocks(now time.Time, m GardenMeasure) bool {
	return now.Before(h.Until) && !domain.LadoGardenWorse(h.Trigger, h.Measure.value(h.Trigger), m.value(h.Trigger))
}

// gardenHoldChange is a hold settling made or ended, for the audit after the
// lock.
type gardenHoldChange struct {
	held   bool
	hold   GardenHold
	reason string
}

func (s *Service) auditHolds(ctx context.Context, projectID domain.ProjectID, changes []gardenHoldChange) {
	for _, c := range changes {
		payload := map[string]any{
			"trigger": c.hold.Trigger, "runId": c.hold.RunID, "since": c.hold.Since, "until": c.hold.Until,
			"measure": c.hold.Measure, "reason": c.hold.Reason,
		}
		action := AuditGardenHeld
		if !c.held {
			action = AuditGardenReleased
			payload["releasedBecause"] = c.reason
		}
		s.audit(ctx, s.event(projectID, actorLADO, action, payload))
	}
}

// releaseHold drops trigger's hold, if any.
func (g *gardenFile) releaseHold(trigger, because string) []gardenHoldChange {
	h, ok := g.Holds[trigger]
	if !ok {
		return nil
	}
	delete(g.Holds, trigger)
	if len(g.Holds) == 0 {
		g.Holds = nil
	}
	return []gardenHoldChange{{hold: h, reason: because}}
}

// releaseGone drops the holds whose condition m shows gone, but trigger's.
func (g *gardenFile) releaseGone(set domain.LadoKnowledgeGardenSettings, m GardenMeasure, except string) []gardenHoldChange {
	var out []gardenHoldChange
	for _, t := range GardenTriggers {
		if t == except {
			continue
		}
		if h, ok := g.Holds[t]; ok && gardenConditionGone(t, set, m) {
			out = append(out, g.releaseHold(h.Trigger, gardenReleaseGone)...)
		}
	}
	return out
}

// settleLocked records the outcome of run, which has just ended, in g and
// holds or releases its trigger. after is the notes after the run, nil when
// LADO could not measure them; noSession is the reason of a run no session
// worked in (nothing_to_do, no_session), "" when one did. A manual run
// records its measures only. A run whose end LADO could not measure is left
// without an outcome for GardenDue to settle.
func (s *Service) settleLocked(g *gardenFile, run *GardenRun, after *GardenMeasure, noSession string) []gardenHoldChange {
	set := g.settings()
	if after != nil {
		m := *after
		run.After = &m
	}
	// The other triggers' holds go when the notes show their condition
	// gone: after the run, or for a run no session worked in, before it.
	var changes []gardenHoldChange
	if now := after; now != nil || (noSession != "" && run.Before != nil) {
		if now == nil {
			now = run.Before
		}
		changes = g.releaseGone(set, *now, run.Trigger)
	}
	if run.Trigger == GardenTriggerManual {
		return changes
	}
	var held GardenMeasure
	switch {
	case noSession != "":
		run.Outcome, run.OutcomeReason = domain.LadoGardenOutcomeUnresolved, noSession
		switch {
		case run.Before != nil:
			held = *run.Before
		case after != nil:
			held = *after
		}
	case after == nil, run.Trigger == GardenTriggerStaleCount && !after.Compared:
		return changes
	case !gardenConditionHolds(run.Trigger, set, *after):
		run.Outcome, run.OutcomeReason = domain.LadoGardenOutcomeResolved, ""
		return append(changes, g.releaseHold(run.Trigger, gardenReleaseResolved)...)
	default:
		run.Outcome, run.OutcomeReason = domain.LadoGardenOutcomeUnresolved, domain.LadoGardenReasonNotReduced
		if run.Before != nil && after.value(run.Trigger) < run.Before.value(run.Trigger) {
			run.OutcomeReason = domain.LadoGardenReasonStillOver
		}
		held = *after
	}
	changes = append(changes, g.releaseHold(run.Trigger, gardenReleaseReplaced)...)
	end := run.EndedAt
	if end.IsZero() {
		end = s.now().UTC()
	}
	hold := GardenHold{Trigger: run.Trigger, RunID: run.ID, Since: end, Until: end.Add(set.Cooldown()), Measure: held, Reason: run.OutcomeReason}
	if g.Holds == nil {
		g.Holds = map[string]GardenHold{}
	}
	g.Holds[run.Trigger] = hold
	return append(changes, gardenHoldChange{held: true, hold: hold})
}

// unsettled is the latest finished run a session worked in that has no
// outcome yet: its end could not measure the notes.
func (g *gardenFile) unsettled() *GardenRun {
	if len(g.Runs) == 0 {
		return nil
	}
	r := &g.Runs[0]
	if r.Trigger == GardenTriggerManual || r.Outcome != "" || r.SessionID == "" || r.State == GardenStateNothingToDo {
		return nil
	}
	return r
}

// needsTidy reports whether GardenDue has something to write with the notes as
// m: a run to settle, or a hold that ended.
func (g *gardenFile) needsTidy(set domain.LadoKnowledgeGardenSettings, m GardenMeasure, now time.Time) bool {
	if r := g.unsettled(); r != nil && !(r.Trigger == GardenTriggerStaleCount && !m.Compared) {
		return true
	}
	for _, h := range g.Holds {
		if !now.Before(h.Until) || gardenConditionGone(h.Trigger, set, m) {
			return true
		}
	}
	return false
}

// tidyGardenLocked settles the run whose end could not measure the notes
// and drops the holds that ended or whose condition is gone, with the notes
// as m. It writes nothing for a folder another repository owns, and only
// what is still to do in garden.json as it reads it now; it returns
// garden.json as it leaves it.
func (s *Service) tidyGardenLocked(f folder, cur Owner, m GardenMeasure) (*gardenFile, []gardenHoldChange, error) {
	if err := s.ownLocked(f, cur); err != nil {
		return nil, nil, err
	}
	g := s.readGarden(f)
	set := g.settings()
	now := s.now().UTC()
	if !g.needsTidy(set, m, now) {
		return g, nil, nil
	}
	var changes []gardenHoldChange
	if r := g.unsettled(); r != nil {
		changes = append(changes, s.settleLocked(g, r, &m, "")...)
	}
	for _, t := range GardenTriggers {
		h, ok := g.Holds[t]
		switch {
		case !ok:
		case !now.Before(h.Until):
			changes = append(changes, g.releaseHold(t, gardenReleaseExpired)...)
		case gardenConditionGone(t, set, m):
			changes = append(changes, g.releaseHold(t, gardenReleaseGone)...)
		}
	}
	if err := saveGarden(f, g); err != nil {
		return nil, nil, err
	}
	return g, changes, nil
}

// sortedHolds lists the holds in GardenTriggers order.
func (g *gardenFile) sortedHolds() []GardenHold {
	out := make([]GardenHold, 0, len(g.Holds))
	for _, t := range GardenTriggers {
		if h, ok := g.Holds[t]; ok {
			out = append(out, h)
		}
	}
	return out
}

// GardenHolds lists a project's held triggers, in GardenTriggers order. It
// reads garden.json only, so the loop asks it every minute.
func (s *Service) GardenHolds(ctx context.Context, projectID domain.ProjectID) ([]GardenHold, error) {
	if _, err := s.project(ctx, projectID); err != nil {
		return nil, err
	}
	f := s.folder(projectID)
	unlock := s.lock(projectID)
	g := s.readGarden(f)
	unlock()
	return g.sortedHolds(), nil
}

// measureAfter measures a project's notes when its run ends, nil when LADO
// cannot (a survey failure, a folder of another repository).
func (s *Service) measureAfter(ctx context.Context, p domain.ProjectRecord, runID string) *GardenMeasure {
	sv, err := s.survey(ctx, p)
	if err != nil || sv.foreign {
		s.log.Warn("LADO could not measure the knowledge after a gardener run; it settles the run later", "project", p.ID, "run", runID, "foreign", sv.foreign, "err", err)
		return nil
	}
	m := sv.measure()
	return &m
}
