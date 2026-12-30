package store

// LADO fork: rule change proposals (issue #125, HAR-006,
// domain.LadoRuleProposal). The store keeps the settings, the proposals with
// their audit events, the runs and the rule hits, and reads the materials of a
// run: the PRs LADO verified, the first comment of each human review thread on
// them, their failed verifications, and the plan change notes.

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// ladoRuleCommentBatch is how many PR URLs one comment read binds, well under
// SQLite's limit on variables.
const ladoRuleCommentBatch = 500

// LadoRuleProposalSettings returns the settings, or
// domain.DefaultLadoRuleProposalSettings while none are stored. A field the
// stored JSON lacks takes its default.
func (s *Store) LadoRuleProposalSettings(ctx context.Context) (domain.LadoRuleProposalSettings, error) {
	raw, err := s.qr.GetLadoRuleProposalSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultLadoRuleProposalSettings(), nil
	}
	if err != nil {
		return domain.LadoRuleProposalSettings{}, errors.Errorf("read LADO rule proposal settings: %w", err)
	}
	var settings domain.LadoRuleProposalSettings
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return domain.LadoRuleProposalSettings{}, errors.Errorf("read LADO rule proposal settings: %w", err)
	}
	return settings, nil
}

// SetLadoRuleProposalSettings stores the settings at the given time and
// returns them as stored. Settings out of range are refused with
// domain.ErrLadoRuleProposalSettingsInvalid. A stored EnabledAt stays when
// settings has none, so the first time the runs were turned on is kept.
func (s *Store) SetLadoRuleProposalSettings(ctx context.Context, settings domain.LadoRuleProposalSettings, at time.Time) (domain.LadoRuleProposalSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.LadoRuleProposalSettings{}, err
	}
	if at.IsZero() {
		return domain.LadoRuleProposalSettings{}, errors.New("set LADO rule proposal settings: time is required")
	}
	var stored domain.LadoRuleProposalSettings
	err := s.ladoRuleProposalTx(ctx, "set LADO rule proposal settings", func(q *gen.Queries) error {
		if settings.EnabledAt == nil {
			raw, err := q.GetLadoRuleProposalSettings(ctx)
			switch {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return err
			default:
				var old domain.LadoRuleProposalSettings
				if err := json.Unmarshal([]byte(raw), &old); err == nil && old.EnabledAt != nil {
					settings.EnabledAt = old.EnabledAt
				}
			}
		}
		if settings.EnabledAt != nil {
			enabledAt := settings.EnabledAt.UTC()
			settings.EnabledAt = &enabledAt
		}
		data, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		if err := q.UpsertLadoRuleProposalSettings(ctx, gen.UpsertLadoRuleProposalSettingsParams{
			SettingsJson: string(data),
			UpdatedAt:    at.UTC(),
		}); err != nil {
			return err
		}
		stored = settings
		return nil
	})
	if err != nil {
		return domain.LadoRuleProposalSettings{}, err
	}
	return stored, nil
}

// InsertLadoRuleProposal stores a pending proposal with its audit event in
// one transaction and returns it as stored. An empty ID gets a new one, an
// empty enforcement prompt (none for an issue proposal), and a zero
// CreatedAt the event's time. The event is filled in: subject the proposal,
// action rule_proposal.created unless set, actor "lado" unless set, and a
// payload of the project, kind, key and run unless set. A proposal of the
// project that holds the same key (domain.LadoRuleProposal.HoldsKey) refuses
// it with domain.ErrLadoRuleProposalDuplicateKey; an invalid one with
// domain.ErrLadoRuleProposalInvalid.
func (s *Store) InsertLadoRuleProposal(ctx context.Context, p domain.LadoRuleProposal, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error) {
	params, audit, err := ladoRuleProposalInsert(p, audit)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	var stored domain.LadoRuleProposal
	err = s.ladoRuleProposalTx(ctx, "insert LADO rule proposal", func(q *gen.Queries) error {
		stored, err = insertLadoRuleProposalTx(ctx, q, params, audit)
		return err
	})
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	return stored, nil
}

// ladoRuleProposalInsert checks a new proposal and returns its row and its
// filled-in audit event.
func ladoRuleProposalInsert(p domain.LadoRuleProposal, audit domain.LadoAuditEvent) (gen.InsertLadoRuleProposalParams, domain.LadoAuditEvent, error) {
	if p.ID == "" {
		p.ID = domain.LadoRuleProposalID("lado-rprop-" + uuid.NewString())
	}
	if p.State == "" {
		p.State = domain.LadoRuleProposalPending
	}
	if p.Enforcement == "" && p.Kind != domain.LadoRuleProposalIssue {
		p.Enforcement = domain.LadoEnforcementPrompt
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = audit.At
	}
	if p.CreatedAt.IsZero() {
		return gen.InsertLadoRuleProposalParams{}, audit, errors.New("insert LADO rule proposal: time is required")
	}
	p.CreatedAt = p.CreatedAt.UTC()
	if p.State != domain.LadoRuleProposalPending {
		return gen.InsertLadoRuleProposalParams{}, audit, errors.Errorf("%w: a new proposal is pending, not %s", domain.ErrLadoRuleProposalInvalid, p.State)
	}
	if err := p.Validate(); err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, err
	}
	evidence, err := ladoRuleJSON(p.Evidence)
	if err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, err
	}
	critiques, err := ladoRuleJSON(p.Critiques)
	if err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, err
	}
	related, err := ladoRuleJSON(p.RelatedRules)
	if err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, err
	}
	ruledOut, err := ladoRuleJSON(p.RuledOut)
	if err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, err
	}
	failureCase, err := json.Marshal(p.Case)
	if err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, errors.Errorf("encode LADO rule proposal case: %w", err)
	}
	check, err := json.Marshal(p.Check)
	if err != nil {
		return gen.InsertLadoRuleProposalParams{}, audit, errors.Errorf("encode LADO rule proposal check: %w", err)
	}
	audit = ladoRuleProposalAudit(audit, p.ID, domain.LadoAuditRuleProposalCreated, p.CreatedAt, map[string]any{
		"projectId": p.ProjectID, "kind": p.Kind, "key": p.Key, "runId": p.RunID,
	})
	return gen.InsertLadoRuleProposalParams{
		ID:            string(p.ID),
		ProjectID:     string(p.ProjectID),
		Kind:          string(p.Kind),
		State:         string(p.State),
		ProposalKey:   p.Key,
		Scope:         string(p.Scope),
		ScopeID:       p.ScopeID,
		Name:          p.Name,
		Category:      p.Category,
		Instruction:   p.Instruction,
		Enforcement:   string(p.Enforcement),
		TargetRuleID:  string(p.TargetRuleID),
		TargetVersion: int64(p.TargetVersion),
		EvidenceJson:  evidence,
		CritiquesJson: critiques,
		RelatedJson:   related,
		RunID:         string(p.RunID),
		CreatedAt:     p.CreatedAt,
		Role:          p.Role,
		CaseJson:      string(failureCase),
		Means:         string(p.Means),
		ChangeText:    p.Change,
		CheckJson:     string(check),
		RuledOutJson:  ruledOut,
	}, audit, nil
}

func insertLadoRuleProposalTx(ctx context.Context, q *gen.Queries, params gen.InsertLadoRuleProposalParams, audit domain.LadoAuditEvent) (domain.LadoRuleProposal, error) {
	if err := q.InsertLadoRuleProposal(ctx, params); err != nil {
		if isSQLiteUnique(err) {
			return domain.LadoRuleProposal{}, errors.Errorf("%w: project %q key %q", domain.ErrLadoRuleProposalDuplicateKey, params.ProjectID, params.ProposalKey)
		}
		return domain.LadoRuleProposal{}, err
	}
	row, err := q.GetLadoRuleProposal(ctx, params.ID)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	stored, err := ladoRuleProposalFromGen(row)
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	if _, err := appendLadoAuditEventTx(ctx, q, audit); err != nil {
		return domain.LadoRuleProposal{}, err
	}
	return stored, nil
}

// LadoRuleProposal returns one proposal, or domain.ErrLadoRuleProposalNotFound.
func (s *Store) LadoRuleProposal(ctx context.Context, id domain.LadoRuleProposalID) (domain.LadoRuleProposal, error) {
	row, err := s.qr.GetLadoRuleProposal(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoRuleProposal{}, errors.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, id)
	}
	if err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("read LADO rule proposal %s: %w", id, err)
	}
	return ladoRuleProposalFromGen(row)
}

// ListLadoRuleProposals returns the proposals the filter matches, newest
// first, at most domain.LadoRuleProposalListMax.
func (s *Store) ListLadoRuleProposals(ctx context.Context, filter domain.LadoRuleProposalFilter) ([]domain.LadoRuleProposal, error) {
	rows, err := s.qr.ListLadoRuleProposals(ctx, gen.ListLadoRuleProposalsParams{
		State:     string(filter.State),
		ProjectID: string(filter.ProjectID),
		RowLimit:  int64(ladoRuleProposalListLimit(filter)),
	})
	if err != nil {
		return nil, errors.Errorf("list LADO rule proposals: %w", err)
	}
	proposals := make([]domain.LadoRuleProposal, 0, len(rows))
	for _, row := range rows {
		p, err := ladoRuleProposalFromGen(row)
		if err != nil {
			return nil, err
		}
		proposals = append(proposals, p)
	}
	return proposals, nil
}

// TransitionLadoRuleProposal moves a pending proposal to approved, rejected or
// stale with its audit event (rule_proposal.approved, .rejected or .stale) in
// one transaction, and returns it as stored. A proposal that is not pending
// any more is refused with domain.ErrLadoRuleProposalDecided, a missing one
// with domain.ErrLadoRuleProposalNotFound; nothing is written then.
func (s *Store) TransitionLadoRuleProposal(ctx context.Context, t domain.LadoRuleProposalTransition) (domain.LadoRuleProposal, error) {
	var action string
	switch t.To {
	case domain.LadoRuleProposalApproved:
		action = domain.LadoAuditRuleProposalApproved
	case domain.LadoRuleProposalRejected:
		action = domain.LadoAuditRuleProposalRejected
	case domain.LadoRuleProposalStale:
		action = domain.LadoAuditRuleProposalStale
	default:
		return domain.LadoRuleProposal{}, errors.Errorf("%w: cannot move a proposal to %q", domain.ErrLadoRuleProposalInvalid, t.To)
	}
	switch {
	case t.At.IsZero():
		return domain.LadoRuleProposal{}, errors.New("transition LADO rule proposal: time is required")
	case t.Actor == "":
		return domain.LadoRuleProposal{}, errors.New("transition LADO rule proposal: actor is required")
	case utf8.RuneCountInString(t.Reason) > domain.LadoRuleDecisionReasonMax:
		return domain.LadoRuleProposal{}, errors.Errorf("%w: the reason is longer than %d characters",
			domain.ErrLadoRuleProposalInvalid, domain.LadoRuleDecisionReasonMax)
	}
	audit := ladoRuleProposalAudit(domain.LadoAuditEvent{Actor: t.Actor, Payload: t.Payload}, t.ID, action, t.At,
		map[string]any{"state": t.To, "ruleId": t.RuleID, "reason": t.Reason})
	var stored domain.LadoRuleProposal
	err := s.ladoRuleProposalTx(ctx, "transition LADO rule proposal", func(q *gen.Queries) error {
		n, err := q.TransitionLadoRuleProposal(ctx, gen.TransitionLadoRuleProposalParams{
			State:          string(t.To),
			DecidedAt:      ladoNullTime(t.At),
			DecidedActor:   t.Actor,
			DecisionReason: t.Reason,
			RuleID:         string(t.RuleID),
			ID:             string(t.ID),
		})
		if err != nil {
			return err
		}
		row, err := q.GetLadoRuleProposal(ctx, string(t.ID))
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Errorf("%w: %s", domain.ErrLadoRuleProposalNotFound, t.ID)
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.Errorf("%w: %s is %s", domain.ErrLadoRuleProposalDecided, t.ID, row.State)
		}
		if stored, err = ladoRuleProposalFromGen(row); err != nil {
			return err
		}
		_, err = appendLadoAuditEventTx(ctx, q, audit)
		return err
	})
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	return stored, nil
}

// StartLadoRuleProposalRun stores a running run and returns it. An empty ID
// gets a new one and a zero StartedAt is refused.
func (s *Store) StartLadoRuleProposalRun(ctx context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error) {
	if run.ID == "" {
		run.ID = domain.LadoRuleProposalRunID("lado-rprun-" + uuid.NewString())
	}
	switch {
	case run.ProjectID == "":
		return domain.LadoRuleProposalRun{}, errors.New("start LADO rule proposal run: project is required")
	case run.StartedAt.IsZero():
		return domain.LadoRuleProposalRun{}, errors.New("start LADO rule proposal run: time is required")
	case run.Trigger != domain.LadoRuleRunSchedule && run.Trigger != domain.LadoRuleRunManual:
		return domain.LadoRuleProposalRun{}, errors.Errorf("start LADO rule proposal run: unknown trigger %q", run.Trigger)
	}
	var stored domain.LadoRuleProposalRun
	err := s.ladoRuleProposalTx(ctx, "start LADO rule proposal run", func(q *gen.Queries) error {
		if err := q.InsertLadoRuleProposalRun(ctx, gen.InsertLadoRuleProposalRunParams{
			ID:         string(run.ID),
			ProjectID:  string(run.ProjectID),
			RunTrigger: string(run.Trigger),
			StartedAt:  run.StartedAt.UTC(),
		}); err != nil {
			return err
		}
		row, err := q.GetLadoRuleProposalRun(ctx, string(run.ID))
		if err != nil {
			return err
		}
		stored, err = ladoRuleProposalRunFromGen(row)
		return err
	})
	if err != nil {
		return domain.LadoRuleProposalRun{}, err
	}
	return stored, nil
}

// FinishLadoRuleProposalRun ends a running run with the state (done,
// nothing_to_do or failed), reason, counts, signal hash, refuted candidates,
// error and FinishedAt of run, and returns it as stored. A run that is not
// running is refused and left as it is.
func (s *Store) FinishLadoRuleProposalRun(ctx context.Context, run domain.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error) {
	switch {
	case run.State != domain.LadoRuleRunDone && run.State != domain.LadoRuleRunNothingToDo && run.State != domain.LadoRuleRunFailed:
		return domain.LadoRuleProposalRun{}, errors.Errorf("finish LADO rule proposal run: cannot end in state %q", run.State)
	case run.FinishedAt == nil || run.FinishedAt.IsZero():
		return domain.LadoRuleProposalRun{}, errors.New("finish LADO rule proposal run: time is required")
	}
	refuted, err := ladoRuleJSON(run.Refuted)
	if err != nil {
		return domain.LadoRuleProposalRun{}, err
	}
	var stored domain.LadoRuleProposalRun
	err = s.ladoRuleProposalTx(ctx, "finish LADO rule proposal run", func(q *gen.Queries) error {
		n, err := q.FinishLadoRuleProposalRun(ctx, gen.FinishLadoRuleProposalRunParams{
			State:          string(run.State),
			Reason:         run.Reason,
			Calls:          int64(run.Calls),
			Signals:        int64(run.Signals),
			SignalsSha256:  run.SignalsSHA256,
			Prs:            int64(run.PRs),
			Candidates:     int64(run.Candidates),
			Proposed:       int64(run.Proposed),
			RefutedJson:    refuted,
			SkippedSignals: int64(run.SkippedSignals),
			Corrections:    ladoRuleNullCount(run.Corrections),
			Rejudged:       int64(run.Rejudged),
			Error:          run.Error,
			FinishedAt:     ladoNullTime(*run.FinishedAt),
			ID:             string(run.ID),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.Errorf("run %s is not running", run.ID)
		}
		row, err := q.GetLadoRuleProposalRun(ctx, string(run.ID))
		if err != nil {
			return err
		}
		stored, err = ladoRuleProposalRunFromGen(row)
		return err
	})
	if err != nil {
		return domain.LadoRuleProposalRun{}, err
	}
	return stored, nil
}

// LadoRuleProposalRun returns one run, or sql.ErrNoRows wrapped.
func (s *Store) LadoRuleProposalRun(ctx context.Context, id domain.LadoRuleProposalRunID) (domain.LadoRuleProposalRun, error) {
	row, err := s.qr.GetLadoRuleProposalRun(ctx, string(id))
	if err != nil {
		return domain.LadoRuleProposalRun{}, errors.Errorf("read LADO rule proposal run %s: %w", id, err)
	}
	return ladoRuleProposalRunFromGen(row)
}

// ListLadoRuleProposalRuns returns a project's runs, or every run for an empty
// project, newest first, at most limit (0 or more than
// domain.LadoRuleProposalListMax means that many).
func (s *Store) ListLadoRuleProposalRuns(ctx context.Context, projectID domain.ProjectID, limit int) ([]domain.LadoRuleProposalRun, error) {
	rows, err := s.qr.ListLadoRuleProposalRuns(ctx, gen.ListLadoRuleProposalRunsParams{
		ProjectID: string(projectID),
		RowLimit:  int64(ladoRuleListLimit(limit)),
	})
	if err != nil {
		return nil, errors.Errorf("list LADO rule proposal runs: %w", err)
	}
	runs := make([]domain.LadoRuleProposalRun, 0, len(rows))
	for _, row := range rows {
		run, err := ladoRuleProposalRunFromGen(row)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

// LastJudgedLadoRuleProposalRun returns the project's last run that judged its
// signals: done or nothing_to_do with a signal hash. A failed or interrupted
// run is never it. ok is false when there is none.
func (s *Store) LastJudgedLadoRuleProposalRun(ctx context.Context, projectID domain.ProjectID) (domain.LadoRuleProposalRun, bool, error) {
	row, err := s.qr.GetLastJudgedLadoRuleProposalRun(ctx, string(projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoRuleProposalRun{}, false, nil
	}
	if err != nil {
		return domain.LadoRuleProposalRun{}, false, errors.Errorf("read last judged LADO rule proposal run: %w", err)
	}
	run, err := ladoRuleProposalRunFromGen(row)
	return run, err == nil, err
}

// RunningLadoRuleProposalRun returns the latest running run; ok is false when
// none runs.
func (s *Store) RunningLadoRuleProposalRun(ctx context.Context) (domain.LadoRuleProposalRun, bool, error) {
	row, err := s.qr.GetRunningLadoRuleProposalRun(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoRuleProposalRun{}, false, nil
	}
	if err != nil {
		return domain.LadoRuleProposalRun{}, false, errors.Errorf("read running LADO rule proposal run: %w", err)
	}
	run, err := ladoRuleProposalRunFromGen(row)
	return run, err == nil, err
}

// CountLadoRuleProposalRunsSince counts the runs of every project that started
// at since or later and called the agent at least once.
func (s *Store) CountLadoRuleProposalRunsSince(ctx context.Context, since time.Time) (int, error) {
	n, err := s.qr.CountLadoRuleProposalRunsSince(ctx, since.UTC())
	if err != nil {
		return 0, errors.Errorf("count LADO rule proposal runs: %w", err)
	}
	return int(n), nil
}

// FailInterruptedLadoRuleProposalRuns ends every running run as failed with
// the reason interrupted at the given time, and returns how many it ended. The
// daemon calls it at start, before any run of its own.
func (s *Store) FailInterruptedLadoRuleProposalRuns(ctx context.Context, at time.Time) (int64, error) {
	if at.IsZero() {
		return 0, errors.New("fail interrupted LADO rule proposal runs: time is required")
	}
	var n int64
	err := s.ladoRuleProposalTx(ctx, "fail interrupted LADO rule proposal runs", func(q *gen.Queries) error {
		var err error
		n, err = q.FailRunningLadoRuleProposalRuns(ctx, gen.FailRunningLadoRuleProposalRunsParams{
			Reason:     domain.LadoRuleRunReasonInterrupted,
			FinishedAt: ladoNullTime(at),
		})
		return err
	})
	return n, err
}

// RecordLadoRuleProposalHits counts one hit at the given time for each rule,
// once per rule, in one transaction, and keeps the later of the stored and the
// given time. A rule that does not exist is skipped.
func (s *Store) RecordLadoRuleProposalHits(ctx context.Context, rules []domain.LadoRuleID, at time.Time) error {
	if len(rules) == 0 {
		return nil
	}
	if at.IsZero() {
		return errors.New("record LADO rule hits: time is required")
	}
	ids := slices.Clone(rules)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	return s.ladoRuleProposalTx(ctx, "record LADO rule hits", func(q *gen.Queries) error {
		for _, id := range ids {
			if id == "" {
				continue
			}
			if _, err := q.UpsertLadoRuleProposalHit(ctx, gen.UpsertLadoRuleProposalHitParams{At: at.UTC(), RuleID: string(id)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// LadoRuleProposalHits returns the hits of every rule that has one.
func (s *Store) LadoRuleProposalHits(ctx context.Context) (map[domain.LadoRuleID]domain.LadoRuleHit, error) {
	rows, err := s.qr.ListLadoRuleProposalHits(ctx)
	if err != nil {
		return nil, errors.Errorf("read LADO rule hits: %w", err)
	}
	hits := make(map[domain.LadoRuleID]domain.LadoRuleHit, len(rows))
	for _, row := range rows {
		id := domain.LadoRuleID(row.RuleID)
		hits[id] = domain.LadoRuleHit{RuleID: id, LastHitAt: row.LastHitAt.UTC(), HitCount: int(row.HitCount)}
	}
	return hits, nil
}

// LadoRuleProposalMaterials reads what a run of the project works on. The PRs
// are those LADO verified for the project's tasks whose latest verification
// is at since or later (a zero since takes them all), each with the task of
// that latest verification. The comments are, for those PRs, the first
// comment of each review thread by (created_at, rowid), left out when a bot
// wrote it, and every human comment without a thread. The failures are the
// PRs' fail records, and the notes the project's non-empty plan change notes
// requested at since or later.
func (s *Store) LadoRuleProposalMaterials(ctx context.Context, projectID domain.ProjectID, since time.Time) (domain.LadoRuleMaterials, error) {
	materials := domain.LadoRuleMaterials{
		PRs:       []domain.LadoRuleMaterialPR{},
		Comments:  []domain.LadoRuleMaterialComment{},
		Failures:  []domain.LadoRuleMaterialFailure{},
		PlanNotes: []domain.LadoRuleMaterialNote{},
	}
	verified, err := s.qr.ListLadoRuleProposalVerifiedPRs(ctx, string(projectID))
	if err != nil {
		return materials, errors.Errorf("read LADO rule proposal PRs: %w", err)
	}
	latest := map[string]domain.LadoRuleMaterialPR{}
	for _, row := range verified {
		at := row.ComputedAt.UTC()
		if pr, ok := latest[row.PRURL]; ok && !at.After(pr.LastVerifiedAt) {
			continue
		}
		latest[row.PRURL] = domain.LadoRuleMaterialPR{PRURL: row.PRURL, TaskID: domain.LadoTaskID(row.TaskID),
			ProjectID: domain.ProjectID(row.ProjectID), LastVerifiedAt: at}
	}
	tasks := map[string]domain.LadoTaskID{}
	for url, pr := range latest {
		if !since.IsZero() && pr.LastVerifiedAt.Before(since) {
			continue
		}
		materials.PRs = append(materials.PRs, pr)
		tasks[url] = pr.TaskID
	}
	slices.SortFunc(materials.PRs, func(a, b domain.LadoRuleMaterialPR) int {
		return cmp.Or(a.LastVerifiedAt.Compare(b.LastVerifiedAt), cmp.Compare(a.PRURL, b.PRURL))
	})
	if len(materials.PRs) > 0 {
		if materials.Comments, err = s.ladoRuleThreadFirstComments(ctx, materials.PRs, tasks); err != nil {
			return materials, err
		}
		failures, err := s.qr.ListLadoRuleProposalFailures(ctx, string(projectID))
		if err != nil {
			return materials, errors.Errorf("read LADO rule proposal failures: %w", err)
		}
		for _, row := range failures {
			if _, ok := tasks[row.PRURL]; !ok {
				continue
			}
			materials.Failures = append(materials.Failures, domain.LadoRuleMaterialFailure{
				PRURL: row.PRURL, TaskID: domain.LadoTaskID(row.TaskID), HeadSHA: row.HeadSha,
				Content: json.RawMessage(row.ContentJson), ComputedAt: row.ComputedAt.UTC(),
			})
		}
	}
	notes, err := s.qr.ListLadoRuleProposalPlanNotes(ctx, string(projectID))
	if err != nil {
		return materials, errors.Errorf("read LADO rule proposal plan notes: %w", err)
	}
	for _, row := range notes {
		at := row.RequestedAt.UTC()
		if !since.IsZero() && at.Before(since) {
			continue
		}
		materials.PlanNotes = append(materials.PlanNotes, domain.LadoRuleMaterialNote{
			TaskID: domain.LadoTaskID(row.TaskID), Note: row.Note, RequestedAt: at,
		})
	}
	return materials, nil
}

// ladoRuleThreadFirstComments reads the comments of the PRs and keeps the
// first of each (PR, thread) by (created_at, rowid) unless a bot or AO's
// reviewer wrote it, and each such person's comment without a thread. A
// thread AO's reviewer started goes whole: the person's reply under it is
// not a first comment. The observer stores the provider's
// creation time where it has one and keeps a row's rowid on an upsert, so a
// tie, as in rows stored before it kept that time, goes to the row stored
// first. Comment ids are opaque and never compared.
func (s *Store) ladoRuleThreadFirstComments(ctx context.Context, prs []domain.LadoRuleMaterialPR, tasks map[string]domain.LadoTaskID) ([]domain.LadoRuleMaterialComment, error) {
	type thread struct{ pr, id string }
	order := make(map[string]int, len(prs))
	urls := make([]string, 0, len(prs))
	for i, pr := range prs {
		order[pr.PRURL] = i
		urls = append(urls, pr.PRURL)
	}
	first := map[thread]gen.ListLadoRuleProposalCommentsRow{}
	var loose []gen.ListLadoRuleProposalCommentsRow
	earlier := func(a, b gen.ListLadoRuleProposalCommentsRow) bool {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c < 0
		}
		return a.CommentRowid < b.CommentRowid
	}
	for start := 0; start < len(urls); start += ladoRuleCommentBatch {
		rows, err := s.qr.ListLadoRuleProposalComments(ctx, urls[start:min(start+ladoRuleCommentBatch, len(urls))])
		if err != nil {
			return nil, errors.Errorf("read LADO rule proposal comments: %w", err)
		}
		for _, row := range rows {
			if row.ThreadID == "" {
				if ladoRuleHumanComment(row) {
					loose = append(loose, row)
				}
				continue
			}
			key := thread{row.PRURL, row.ThreadID}
			if have, ok := first[key]; !ok || earlier(row, have) {
				first[key] = row
			}
		}
	}
	picked := loose
	for _, row := range first {
		if ladoRuleHumanComment(row) {
			picked = append(picked, row)
		}
	}
	slices.SortFunc(picked, func(a, b gen.ListLadoRuleProposalCommentsRow) int {
		if c := cmp.Compare(order[a.PRURL], order[b.PRURL]); c != 0 {
			return c
		}
		if earlier(a, b) {
			return -1
		}
		if earlier(b, a) {
			return 1
		}
		return 0
	})
	comments := make([]domain.LadoRuleMaterialComment, 0, len(picked))
	for _, row := range picked {
		comments = append(comments, domain.LadoRuleMaterialComment{
			PRURL: row.PRURL, TaskID: tasks[row.PRURL], CommentID: row.CommentID, ThreadID: row.ThreadID,
			Author: row.Author, File: row.File, Line: int(row.Line), Body: row.Body, URL: row.URL,
			Resolved: row.Resolved, CreatedAt: row.CreatedAt.UTC(),
		})
	}
	return comments, nil
}

// ladoRuleProposalTx runs fn in one write transaction, waiting for writeMu no
// longer than ctx allows.
func (s *Store) ladoRuleProposalTx(ctx context.Context, what string, fn func(*gen.Queries) error) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, what, fn)
}

// ladoRuleProposalAudit fills an audit event of a proposal: the subject, the
// action and time unless set, actor "lado" unless set, and the default
// payload unless one is set.
func ladoRuleProposalAudit(ev domain.LadoAuditEvent, id domain.LadoRuleProposalID, action string, at time.Time, payload map[string]any) domain.LadoAuditEvent {
	ev.SubjectKind = domain.LadoAuditSubjectRuleProposal
	ev.SubjectID = string(id)
	if ev.Action == "" {
		ev.Action = action
	}
	if ev.At.IsZero() {
		ev.At = at
	}
	if ev.Actor == "" {
		ev.Actor = "lado"
	}
	if len(ev.Payload) == 0 {
		// A map of strings and string kinds always encodes.
		data, _ := json.Marshal(payload)
		ev.Payload = data
	}
	return ev
}

// ladoRuleProposalListLimit is the filter's limit; All has none.
func ladoRuleProposalListLimit(filter domain.LadoRuleProposalFilter) int {
	if filter.All {
		// SQLite reads a negative LIMIT as none.
		return -1
	}
	return ladoRuleListLimit(filter.Limit)
}

// ladoRuleListLimit is limit within 1..LadoRuleProposalListMax; 0 is the most.
func ladoRuleListLimit(limit int) int {
	if limit <= 0 || limit > domain.LadoRuleProposalListMax {
		return domain.LadoRuleProposalListMax
	}
	return limit
}

// ladoRuleJSON encodes a list, nil as [].
func ladoRuleJSON[T any](list []T) (string, error) {
	if list == nil {
		list = []T{}
	}
	data, err := json.Marshal(list)
	if err != nil {
		return "", errors.Errorf("encode LADO rule proposal list: %w", err)
	}
	return string(data), nil
}

func ladoRuleJSONList[T any](raw, what string) ([]T, error) {
	list := []T{}
	if raw == "" {
		return list, nil
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, errors.Errorf("decode LADO rule proposal %s: %w", what, err)
	}
	if list == nil {
		list = []T{}
	}
	return list, nil
}

func ladoRuleProposalFromGen(row gen.LadoRuleProposal) (domain.LadoRuleProposal, error) {
	evidence, err := ladoRuleJSONList[domain.LadoRuleEvidence](row.EvidenceJson, "evidence")
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	critiques, err := ladoRuleJSONList[domain.LadoRuleCritique](row.CritiquesJson, "critiques")
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	related, err := ladoRuleJSONList[domain.LadoRuleID](row.RelatedJson, "related rules")
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	ruledOut, err := ladoRuleJSONList[domain.LadoRuleRuledOut](row.RuledOutJson, "ruled out means")
	if err != nil {
		return domain.LadoRuleProposal{}, err
	}
	var (
		failureCase domain.LadoRuleFailureCase
		check       domain.LadoRuleCheck
	)
	if err := ladoRuleJSONObject(row.CaseJson, &failureCase); err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("decode LADO rule proposal case: %w", err)
	}
	if err := ladoRuleJSONObject(row.CheckJson, &check); err != nil {
		return domain.LadoRuleProposal{}, errors.Errorf("decode LADO rule proposal check: %w", err)
	}
	p := domain.LadoRuleProposal{
		ID:              domain.LadoRuleProposalID(row.ID),
		ProjectID:       domain.ProjectID(row.ProjectID),
		Kind:            domain.LadoRuleProposalKind(row.Kind),
		State:           domain.LadoRuleProposalState(row.State),
		Key:             row.ProposalKey,
		Scope:           domain.LadoRuleScope(row.Scope),
		ScopeID:         row.ScopeID,
		Name:            row.Name,
		Category:        row.Category,
		Instruction:     row.Instruction,
		Enforcement:     domain.LadoEnforcement(row.Enforcement),
		TargetRuleID:    domain.LadoRuleID(row.TargetRuleID),
		TargetVersion:   int(row.TargetVersion),
		Evidence:        evidence,
		Critiques:       critiques,
		RelatedRules:    related,
		RunID:           domain.LadoRuleProposalRunID(row.RunID),
		CreatedAt:       row.CreatedAt.UTC(),
		DecidedActor:    row.DecidedActor,
		DecisionReason:  row.DecisionReason,
		RuleID:          domain.LadoRuleID(row.RuleID),
		Role:            row.Role,
		Case:            failureCase,
		Means:           domain.LadoRuleMeans(row.Means),
		Change:          row.ChangeText,
		Check:           check,
		RuledOut:        ruledOut,
		FilingState:     row.FilingState,
		TaskID:          domain.LadoTaskID(row.TaskID.String),
		IssueRef:        row.IssueRef,
		PlanAttempts:    int(row.PlanAttempts),
		PlanError:       row.PlanError,
		RejudgeAttempts: int(row.RejudgeAttempts),
	}
	p.DecidedAt = ladoRuleTimePtr(row.DecidedAt)
	p.PlanRequestedAt = ladoRuleTimePtr(row.PlanRequestedAt)
	p.ClosedAt = ladoRuleTimePtr(row.ClosedAt)
	return p, nil
}

func ladoRuleProposalRunFromGen(row gen.LadoRuleProposalRun) (domain.LadoRuleProposalRun, error) {
	refuted, err := ladoRuleJSONList[domain.LadoRuleRefutedCandidate](row.RefutedJson, "refuted candidates")
	if err != nil {
		return domain.LadoRuleProposalRun{}, err
	}
	run := domain.LadoRuleProposalRun{
		ID:             domain.LadoRuleProposalRunID(row.ID),
		ProjectID:      domain.ProjectID(row.ProjectID),
		Trigger:        domain.LadoRuleProposalRunTrigger(row.RunTrigger),
		State:          domain.LadoRuleProposalRunState(row.State),
		Reason:         row.Reason,
		Calls:          int(row.Calls),
		Signals:        int(row.Signals),
		SignalsSHA256:  row.SignalsSha256,
		PRs:            int(row.Prs),
		Candidates:     int(row.Candidates),
		Proposed:       int(row.Proposed),
		Refuted:        refuted,
		SkippedSignals: int(row.SkippedSignals),
		Rejudged:       int(row.Rejudged),
		Error:          row.Error,
		StartedAt:      row.StartedAt.UTC(),
	}
	if row.Corrections.Valid {
		n := int(row.Corrections.Int64)
		run.Corrections = &n
	}
	if row.FinishedAt.Valid {
		at := row.FinishedAt.Time.UTC()
		run.FinishedAt = &at
	}
	return run, nil
}

func ladoRuleJSONObject(raw string, v any) error {
	if raw == "" {
		return nil
	}
	return json.Unmarshal([]byte(raw), v)
}

func ladoRuleTimePtr(t sql.NullTime) *time.Time {
	if !t.Valid {
		return nil
	}
	at := t.Time.UTC()
	return &at
}

func ladoRuleNullCount(n *int) sql.NullInt64 {
	if n == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*n), Valid: true}
}

// ladoRuleHumanComment reports whether neither a bot nor AO's reviewer wrote
// the comment.
func ladoRuleHumanComment(row gen.ListLadoRuleProposalCommentsRow) bool {
	return row.IsBot == 0 && row.AoReview == 0
}

// latestLadoAuditEventForSQL reads a subject's latest audit entry. It is raw
// SQL, like listLadoAuditChainSQL, so the read adds no generated code.
const latestLadoAuditEventForSQL = `SELECT id, at, actor, action, subject_kind, subject_id, payload_json, prev_sha256
FROM lado_audit_events
WHERE subject_kind = ? AND subject_id = ?
ORDER BY id DESC
LIMIT 1`

// LatestLadoAuditEvent returns the latest audit event about the subject, and
// false when it has none (issue #125: the rule proposal a rule's last change
// came from, ladopolicy.Service.LastProposalID).
func (s *Store) LatestLadoAuditEvent(ctx context.Context, subjectKind, subjectID string) (domain.LadoAuditEvent, bool, error) {
	var row gen.LadoAuditEvent
	err := s.readDB.QueryRowContext(ctx, latestLadoAuditEventForSQL, subjectKind, subjectID).
		Scan(&row.ID, &row.At, &row.Actor, &row.Action, &row.SubjectKind, &row.SubjectID, &row.PayloadJson, &row.PrevSha256)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return domain.LadoAuditEvent{}, false, nil
	case err != nil:
		return domain.LadoAuditEvent{}, false, errors.Errorf("read the latest LADO audit event of %s %s: %w", subjectKind, subjectID, err)
	}
	return ladoAuditEventFromGen(row), true, nil
}
