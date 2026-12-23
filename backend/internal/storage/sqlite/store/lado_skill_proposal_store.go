package store

// LADO fork: skill proposals (issue #237, migrations_lado/0044,
// domain/lado_skill_proposal.go). The store keeps each project's settings,
// the proposals and the runs. Every state change is a compare-and-swap: it
// moves a row only while it is still in the state the caller read, and
// reports false otherwise. An empty task id is written as NULL and NULL is
// read as an empty one; a task that DeletePendingLadoTask removed leaves its
// proposals with none (ON DELETE SET NULL).

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// LadoSkillProposalSettings returns a project's settings. ok is false for a
// project that never saved any; the settings are then
// domain.DefaultLadoSkillProposalSettings, which are off.
func (s *Store) LadoSkillProposalSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalSettings, bool, error) {
	row, err := s.qr.GetLadoSkillProposalSettings(ctx, string(project))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.DefaultLadoSkillProposalSettings(project), false, nil
	}
	if err != nil {
		return domain.LadoSkillProposalSettings{}, false, errors.Errorf("read LADO skill proposal settings: %w", err)
	}
	return domain.LadoSkillProposalSettings{
		ProjectID:     domain.ProjectID(row.ProjectID),
		Enabled:       row.Enabled != 0,
		WindowDays:    int(row.WindowDays),
		MinTasks:      int(row.MinTasks),
		MinReports:    int(row.MinReports),
		MinNotes:      int(row.MinNotes),
		MaxProposals:  int(row.MaxProposals),
		IntervalHours: int(row.IntervalHours),
		MaxRunsPerDay: int(row.MaxRunsPerDay),
		MaxInputKiB:   int(row.MaxInputKib),
		UpdatedAt:     row.UpdatedAt.UTC(),
	}, true, nil
}

// PutLadoSkillProposalSettings saves a project's settings. Settings out of
// range are refused with domain.ErrLadoSkillProposalSettings. A zero
// UpdatedAt is saved as now.
func (s *Store) PutLadoSkillProposalSettings(ctx context.Context, settings domain.LadoSkillProposalSettings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	updated := settings.UpdatedAt
	if updated.IsZero() {
		updated = time.Now()
	}
	return s.ladoSkillProposalTx(ctx, "save LADO skill proposal settings", func(q *gen.Queries) error {
		return q.UpsertLadoSkillProposalSettings(ctx, gen.UpsertLadoSkillProposalSettingsParams{
			ProjectID:     string(settings.ProjectID),
			Enabled:       ladoBool(settings.Enabled),
			WindowDays:    int64(settings.WindowDays),
			MinTasks:      int64(settings.MinTasks),
			MinReports:    int64(settings.MinReports),
			MinNotes:      int64(settings.MinNotes),
			MaxProposals:  int64(settings.MaxProposals),
			IntervalHours: int64(settings.IntervalHours),
			MaxRunsPerDay: int64(settings.MaxRunsPerDay),
			MaxInputKib:   int64(settings.MaxInputKiB),
			UpdatedAt:     updated.UTC(),
		})
	})
}

// CreateLadoSkillProposal stores a new pending proposal. It returns false,
// and stores nothing, when the project already has a pending proposal with
// the same TargetKey. The caller names the proposal (ID) and its time
// (CreatedAt); an empty State is pending, and any other state, a filing
// state, a task or a decision is refused: a proposal starts undecided.
func (s *Store) CreateLadoSkillProposal(ctx context.Context, p domain.LadoSkillProposal) (bool, error) {
	if p.State == "" {
		p.State = domain.LadoSkillProposalPending
	}
	switch {
	case p.ID == "":
		return false, errors.New("create LADO skill proposal: id is required")
	case p.ProjectID == "":
		return false, errors.New("create LADO skill proposal: project is required")
	case !p.Kind.Valid():
		return false, errors.Errorf("create LADO skill proposal: unknown kind %q", p.Kind)
	case p.TargetKey == "":
		return false, errors.New("create LADO skill proposal: target key is required")
	case p.Skill == "":
		return false, errors.New("create LADO skill proposal: skill is required")
	case p.CreatedAt.IsZero():
		return false, errors.New("create LADO skill proposal: time is required")
	case p.State != domain.LadoSkillProposalPending:
		return false, errors.Errorf("create LADO skill proposal: a new proposal is pending, not %s", p.State)
	case p.FilingState != domain.LadoSkillProposalFilingNone || p.TaskID != "" || p.IssueRef != "" ||
		!p.DecidedAt.IsZero() || p.DecidedBy != "" || p.RejectReason != "":
		return false, errors.New("create LADO skill proposal: a new proposal has no decision, filing or task")
	}
	outline, err := ladoSkillProposalJSON(p.Outline)
	if err != nil {
		return false, err
	}
	folders, err := ladoSkillProposalJSON(p.Folders)
	if err != nil {
		return false, err
	}
	otherRepos, err := ladoSkillProposalJSON(p.OtherRepos)
	if err != nil {
		return false, err
	}
	evidence, err := ladoSkillProposalJSON(p.Evidence)
	if err != nil {
		return false, err
	}
	signals, err := ladoSkillProposalJSON(p.Signals)
	if err != nil {
		return false, err
	}
	created := false
	err = s.ladoSkillProposalTx(ctx, "create LADO skill proposal", func(q *gen.Queries) error {
		n, err := q.CountPendingLadoSkillProposalTarget(ctx, gen.CountPendingLadoSkillProposalTargetParams{
			ProjectID: string(p.ProjectID),
			TargetKey: p.TargetKey,
		})
		if err != nil || n > 0 {
			return err
		}
		if err := q.InsertLadoSkillProposal(ctx, gen.InsertLadoSkillProposalParams{
			ID:           string(p.ID),
			ProjectID:    string(p.ProjectID),
			RunID:        string(p.RunID),
			Kind:         string(p.Kind),
			TargetKey:    p.TargetKey,
			Repo:         p.Repo,
			OtherRepos:   otherRepos,
			Skill:        p.Skill,
			Title:        p.Title,
			Feature:      p.Feature,
			Reason:       p.Reason,
			OutlineJson:  outline,
			FoldersJson:  folders,
			EvidenceJson: evidence,
			SignalsJson:  signals,
			CreatedAt:    p.CreatedAt.UTC(),
		}); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

// LadoSkillProposal returns one proposal; ok is false when there is none.
func (s *Store) LadoSkillProposal(ctx context.Context, id domain.LadoSkillProposalID) (domain.LadoSkillProposal, bool, error) {
	row, err := s.qr.GetLadoSkillProposal(ctx, string(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoSkillProposal{}, false, nil
	}
	if err != nil {
		return domain.LadoSkillProposal{}, false, errors.Errorf("read LADO skill proposal %s: %w", id, err)
	}
	p, err := ladoSkillProposalFromGen(row)
	if err != nil {
		return domain.LadoSkillProposal{}, false, err
	}
	return p, true, nil
}

// ListLadoSkillProposals returns every proposal of a project: the pending
// ones first, newest first, then the decided ones, the latest decided first.
// The view cuts the list.
func (s *Store) ListLadoSkillProposals(ctx context.Context, project domain.ProjectID) ([]domain.LadoSkillProposal, error) {
	rows, err := s.qr.ListLadoSkillProposals(ctx, string(project))
	if err != nil {
		return nil, errors.Errorf("list LADO skill proposals: %w", err)
	}
	return ladoSkillProposalsFromGen(rows)
}

// ListLadoSkillProposalsToFollow returns the approved proposals of every
// project whose task waits for its plan request: filed or unconfirmed, no
// plan requested yet, fewer than domain.LadoSkillProposalPlanAttemptsMax
// attempts. A proposal whose task was deleted is among them with an empty
// TaskID. Oldest first.
func (s *Store) ListLadoSkillProposalsToFollow(ctx context.Context) ([]domain.LadoSkillProposal, error) {
	rows, err := s.qr.ListLadoSkillProposalsToFollow(ctx, domain.LadoSkillProposalPlanAttemptsMax)
	if err != nil {
		return nil, errors.Errorf("list LADO skill proposals to follow: %w", err)
	}
	return ladoSkillProposalsFromGen(rows)
}

// DecideLadoSkillProposal moves a proposal from (From, FromFiling) to (To,
// Filing) and reports whether it moved: false when the proposal is in another
// state or filing state, or missing. A move to a decided state records At,
// Actor and Reason (the reject reason); a move back to pending, for an
// approval that failed before its task existed, clears them.
func (s *Store) DecideLadoSkillProposal(ctx context.Context, d domain.LadoSkillProposalDecision) (bool, error) {
	switch {
	case d.ID == "":
		return false, errors.New("decide LADO skill proposal: id is required")
	case !d.From.Valid() || !d.To.Valid():
		return false, errors.Errorf("decide LADO skill proposal: unknown state %q or %q", d.From, d.To)
	case !d.FromFiling.Valid() || !d.Filing.Valid():
		return false, errors.Errorf("decide LADO skill proposal: unknown filing state %q or %q", d.FromFiling, d.Filing)
	case d.To == domain.LadoSkillProposalPending && d.Filing != domain.LadoSkillProposalFilingNone:
		return false, errors.Errorf("decide LADO skill proposal: a pending proposal has no filing state, not %q", d.Filing)
	case utf8.RuneCountInString(d.Reason) > domain.LadoSkillProposalRejectReasonMax:
		return false, errors.Errorf("decide LADO skill proposal: the reason is longer than %d characters",
			domain.LadoSkillProposalRejectReasonMax)
	}
	params := gen.DecideLadoSkillProposalParams{
		State:       string(d.To),
		FilingState: string(d.Filing),
		ID:          string(d.ID),
		FromState:   string(d.From),
		FromFiling:  string(d.FromFiling),
	}
	if d.To != domain.LadoSkillProposalPending {
		switch {
		case d.At.IsZero():
			return false, errors.New("decide LADO skill proposal: time is required")
		case d.Actor == "":
			return false, errors.New("decide LADO skill proposal: actor is required")
		}
		params.DecidedAt = ladoNullTime(d.At)
		params.DecidedBy = d.Actor
		params.RejectReason = d.Reason
	}
	var moved int64
	err := s.ladoSkillProposalTx(ctx, "decide LADO skill proposal", func(q *gen.Queries) error {
		var err error
		moved, err = q.DecideLadoSkillProposal(ctx, params)
		return err
	})
	if err != nil {
		return false, err
	}
	return moved > 0, nil
}

// SetLadoSkillProposalFiling moves an approved proposal's filing state from
// from to to, with the task and issue ref as given (an empty task clears it,
// an empty ref clears it), and reports whether it moved: false when the
// proposal is not approved, is in another filing state, or is missing.
func (s *Store) SetLadoSkillProposalFiling(ctx context.Context, id domain.LadoSkillProposalID, from, to domain.LadoSkillProposalFilingState, task domain.LadoTaskID, issueRef string) (bool, error) {
	switch {
	case id == "":
		return false, errors.New("set LADO skill proposal filing: id is required")
	case !from.Valid() || !to.Valid():
		return false, errors.Errorf("set LADO skill proposal filing: unknown filing state %q or %q", from, to)
	case to == domain.LadoSkillProposalFilingNone:
		return false, errors.New("set LADO skill proposal filing: an approved proposal has a filing state")
	}
	var moved int64
	err := s.ladoSkillProposalTx(ctx, "set LADO skill proposal filing", func(q *gen.Queries) error {
		var err error
		moved, err = q.SetLadoSkillProposalFiling(ctx, gen.SetLadoSkillProposalFilingParams{
			FilingState: string(to),
			TaskID:      ladoNullString(string(task)),
			IssueRef:    issueRef,
			ID:          string(id),
			FromFiling:  string(from),
		})
		return err
	})
	if err != nil {
		return false, err
	}
	return moved > 0, nil
}

// SetLadoSkillProposalPlan records the plan requests of a proposal's task:
// when the plan was requested (zero while it was not), how many attempts
// LADO made, and the last attempt's error (empty when it worked). A missing
// proposal is domain.ErrLadoSkillProposalNotFound.
func (s *Store) SetLadoSkillProposalPlan(ctx context.Context, id domain.LadoSkillProposalID, requestedAt time.Time, attempts int, planError string) error {
	if attempts < 0 {
		return errors.Errorf("set LADO skill proposal plan: attempts %d is negative", attempts)
	}
	var moved int64
	err := s.ladoSkillProposalTx(ctx, "set LADO skill proposal plan", func(q *gen.Queries) error {
		var err error
		moved, err = q.SetLadoSkillProposalPlan(ctx, gen.SetLadoSkillProposalPlanParams{
			PlanRequestedAt: ladoNullTime(requestedAt),
			PlanAttempts:    int64(attempts),
			PlanError:       planError,
			ID:              string(id),
		})
		return err
	})
	if err != nil {
		return err
	}
	if moved == 0 {
		return errors.Errorf("%w: %s", domain.ErrLadoSkillProposalNotFound, id)
	}
	return nil
}

// InterruptLadoSkillProposalFilings moves every approval still filing, which
// the daemon stopped in the middle of, to interrupted, and returns how many
// moved. The daemon calls it once at start, before anything files.
func (s *Store) InterruptLadoSkillProposalFilings(ctx context.Context) (int, error) {
	var moved int64
	err := s.ladoSkillProposalTx(ctx, "interrupt LADO skill proposal filings", func(q *gen.Queries) error {
		var err error
		moved, err = q.InterruptLadoSkillProposalFilings(ctx)
		return err
	})
	if err != nil {
		return 0, err
	}
	return int(moved), nil
}

// CreateLadoSkillProposalRun stores a run. The caller names it (ID) and its
// StartedAt; an empty State is running. A running run has no FinishedAt and
// a finished one needs it.
func (s *Store) CreateLadoSkillProposalRun(ctx context.Context, run domain.LadoSkillProposalRun) error {
	if run.State == "" {
		run.State = domain.LadoSkillProposalRunRunning
	}
	if err := ladoSkillProposalRunCheck("create LADO skill proposal run", run); err != nil {
		return err
	}
	switch {
	case !run.Trigger.Valid():
		return errors.Errorf("create LADO skill proposal run: unknown trigger %q", run.Trigger)
	case run.StartedAt.IsZero():
		return errors.New("create LADO skill proposal run: time is required")
	case (run.State == domain.LadoSkillProposalRunRunning) != run.FinishedAt.IsZero():
		return errors.New("create LADO skill proposal run: only a finished run has a finish time")
	}
	return s.ladoSkillProposalTx(ctx, "create LADO skill proposal run", func(q *gen.Queries) error {
		return q.InsertLadoSkillProposalRun(ctx, gen.InsertLadoSkillProposalRunParams{
			ID:            string(run.ID),
			ProjectID:     string(run.ProjectID),
			RunTrigger:    string(run.Trigger),
			State:         string(run.State),
			Reason:        run.Reason,
			SignalsSha256: run.SignalsSHA256,
			Truncated:     ladoBool(run.Truncated),
			GroupsCount:   int64(run.Groups),
			Calls:         int64(run.Calls),
			Proposed:      int64(run.Proposed),
			StartedAt:     run.StartedAt.UTC(),
			FinishedAt:    ladoNullTime(run.FinishedAt),
		})
	})
}

// FinishLadoSkillProposalRun ends a running run with the state (done,
// nothing_to_do or failed), reason, hash, truncated flag, counts and
// FinishedAt of run. A run that is not running, or missing, is refused and
// left as it is.
func (s *Store) FinishLadoSkillProposalRun(ctx context.Context, run domain.LadoSkillProposalRun) error {
	if err := ladoSkillProposalRunCheck("finish LADO skill proposal run", run); err != nil {
		return err
	}
	switch {
	case run.State == domain.LadoSkillProposalRunRunning:
		return errors.New("finish LADO skill proposal run: cannot end in state running")
	case run.FinishedAt.IsZero():
		return errors.New("finish LADO skill proposal run: time is required")
	}
	return s.ladoSkillProposalTx(ctx, "finish LADO skill proposal run", func(q *gen.Queries) error {
		n, err := q.FinishLadoSkillProposalRun(ctx, gen.FinishLadoSkillProposalRunParams{
			State:         string(run.State),
			Reason:        run.Reason,
			SignalsSha256: run.SignalsSHA256,
			Truncated:     ladoBool(run.Truncated),
			GroupsCount:   int64(run.Groups),
			Calls:         int64(run.Calls),
			Proposed:      int64(run.Proposed),
			FinishedAt:    ladoNullTime(run.FinishedAt),
			ID:            string(run.ID),
		})
		if err != nil {
			return err
		}
		if n == 0 {
			return errors.Errorf("run %s is not running", run.ID)
		}
		return nil
	})
}

// FailInterruptedLadoSkillProposalRuns ends every run still running, which
// the daemon stopped in the middle of, as failed with reason interrupted at
// at, and returns how many it ended. The daemon calls it once at start.
func (s *Store) FailInterruptedLadoSkillProposalRuns(ctx context.Context, at time.Time) (int, error) {
	if at.IsZero() {
		return 0, errors.New("fail interrupted LADO skill proposal runs: time is required")
	}
	var n int64
	err := s.ladoSkillProposalTx(ctx, "fail interrupted LADO skill proposal runs", func(q *gen.Queries) error {
		var err error
		n, err = q.FailRunningLadoSkillProposalRuns(ctx, gen.FailRunningLadoSkillProposalRunsParams{
			Reason:     domain.LadoSkillProposalReasonInterrupted,
			FinishedAt: ladoNullTime(at),
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

// ListLadoSkillProposalRuns returns a project's runs, newest first, at most
// limit; a limit below 1 means domain.LadoSkillProposalViewRuns.
func (s *Store) ListLadoSkillProposalRuns(ctx context.Context, project domain.ProjectID, limit int) ([]domain.LadoSkillProposalRun, error) {
	if limit < 1 {
		limit = domain.LadoSkillProposalViewRuns
	}
	rows, err := s.qr.ListLadoSkillProposalRuns(ctx, gen.ListLadoSkillProposalRunsParams{
		ProjectID: string(project),
		RowLimit:  int64(limit),
	})
	if err != nil {
		return nil, errors.Errorf("list LADO skill proposal runs: %w", err)
	}
	runs := make([]domain.LadoSkillProposalRun, 0, len(rows))
	for _, row := range rows {
		runs = append(runs, ladoSkillProposalRunFromGen(row))
	}
	return runs, nil
}

// CountLadoSkillProposalRunsSince counts a project's runs started at or after
// since that called the agent, the ones maxRunsPerDay limits.
func (s *Store) CountLadoSkillProposalRunsSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error) {
	n, err := s.qr.CountLadoSkillProposalRunsSince(ctx, gen.CountLadoSkillProposalRunsSinceParams{
		ProjectID: string(project),
		Since:     since.UTC(),
	})
	if err != nil {
		return 0, errors.Errorf("count LADO skill proposal runs: %w", err)
	}
	return int(n), nil
}

// LastJudgedLadoSkillProposalRun returns the project's last run that called
// the agent and judged its signals (done or nothing_to_do); ok is false when
// it has none. A failed run judged nothing.
func (s *Store) LastJudgedLadoSkillProposalRun(ctx context.Context, project domain.ProjectID) (domain.LadoSkillProposalRun, bool, error) {
	row, err := s.qr.GetLastJudgedLadoSkillProposalRun(ctx, string(project))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoSkillProposalRun{}, false, nil
	}
	if err != nil {
		return domain.LadoSkillProposalRun{}, false, errors.Errorf("read last judged LADO skill proposal run: %w", err)
	}
	return ladoSkillProposalRunFromGen(row), true, nil
}

// ladoSkillProposalTx runs fn in one write transaction, waiting for writeMu
// no longer than ctx allows.
func (s *Store) ladoSkillProposalTx(ctx context.Context, what string, fn func(*gen.Queries) error) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, what, fn)
}

// ladoSkillProposalRunCheck refuses a run the table would refuse: no id or
// project, an unknown state, a hash that is not SHA-256 hex, or a negative
// count.
func ladoSkillProposalRunCheck(what string, run domain.LadoSkillProposalRun) error {
	switch {
	case run.ID == "":
		return errors.Errorf("%s: id is required", what)
	case run.ProjectID == "":
		return errors.Errorf("%s: project is required", what)
	case !run.State.Valid():
		return errors.Errorf("%s: unknown state %q", what, run.State)
	case run.SignalsSHA256 != "" && len(run.SignalsSHA256) != 64:
		return errors.Errorf("%s: the signal hash is not SHA-256 hex", what)
	case run.Groups < 0 || run.Calls < 0 || run.Proposed < 0:
		return errors.Errorf("%s: a count is negative", what)
	}
	return nil
}

// ladoSkillProposalJSON writes a list as a JSON array; nil is [].
func ladoSkillProposalJSON[T any](list []T) (string, error) {
	if len(list) == 0 {
		return "[]", nil
	}
	data, err := json.Marshal(list)
	if err != nil {
		return "", errors.Errorf("encode LADO skill proposal list: %w", err)
	}
	return string(data), nil
}

// ladoSkillProposalList reads a JSON array; an empty one is nil.
func ladoSkillProposalList[T any](raw, what, id string) ([]T, error) {
	var list []T
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, errors.Errorf("read LADO skill proposal %s %s: %w", id, what, err)
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list, nil
}

func ladoSkillProposalsFromGen(rows []gen.LadoSkillProposal) ([]domain.LadoSkillProposal, error) {
	proposals := make([]domain.LadoSkillProposal, 0, len(rows))
	for _, row := range rows {
		p, err := ladoSkillProposalFromGen(row)
		if err != nil {
			return nil, err
		}
		proposals = append(proposals, p)
	}
	return proposals, nil
}

func ladoSkillProposalFromGen(row gen.LadoSkillProposal) (domain.LadoSkillProposal, error) {
	outline, err := ladoSkillProposalList[string](row.OutlineJson, "outline", row.ID)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	folders, err := ladoSkillProposalList[string](row.FoldersJson, "folders", row.ID)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	otherRepos, err := ladoSkillProposalList[string](row.OtherRepos, "other repositories", row.ID)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	evidence, err := ladoSkillProposalList[domain.LadoSkillSignal](row.EvidenceJson, "evidence", row.ID)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	signals, err := ladoSkillProposalList[domain.LadoSkillSignal](row.SignalsJson, "signals", row.ID)
	if err != nil {
		return domain.LadoSkillProposal{}, err
	}
	return domain.LadoSkillProposal{
		ID:              domain.LadoSkillProposalID(row.ID),
		ProjectID:       domain.ProjectID(row.ProjectID),
		RunID:           domain.LadoSkillProposalRunID(row.RunID),
		Kind:            domain.LadoSkillProposalKind(row.Kind),
		State:           domain.LadoSkillProposalState(row.State),
		TargetKey:       row.TargetKey,
		Repo:            row.Repo,
		OtherRepos:      otherRepos,
		Skill:           row.Skill,
		Title:           row.Title,
		Feature:         row.Feature,
		Reason:          row.Reason,
		Outline:         outline,
		Folders:         folders,
		Evidence:        evidence,
		Signals:         signals,
		RejectReason:    row.RejectReason,
		FilingState:     domain.LadoSkillProposalFilingState(row.FilingState),
		TaskID:          domain.LadoTaskID(row.TaskID.String),
		IssueRef:        row.IssueRef,
		PlanRequestedAt: ladoTimeFromNull(row.PlanRequestedAt),
		PlanAttempts:    int(row.PlanAttempts),
		PlanError:       row.PlanError,
		CreatedAt:       row.CreatedAt.UTC(),
		DecidedAt:       ladoTimeFromNull(row.DecidedAt),
		DecidedBy:       row.DecidedBy,
	}, nil
}

func ladoSkillProposalRunFromGen(row gen.LadoSkillProposalRun) domain.LadoSkillProposalRun {
	return domain.LadoSkillProposalRun{
		ID:            domain.LadoSkillProposalRunID(row.ID),
		ProjectID:     domain.ProjectID(row.ProjectID),
		Trigger:       domain.LadoSkillProposalRunTrigger(row.RunTrigger),
		State:         domain.LadoSkillProposalRunState(row.State),
		Reason:        row.Reason,
		SignalsSHA256: row.SignalsSha256,
		Truncated:     row.Truncated != 0,
		Groups:        int(row.GroupsCount),
		Calls:         int(row.Calls),
		Proposed:      int(row.Proposed),
		StartedAt:     row.StartedAt.UTC(),
		FinishedAt:    ladoTimeFromNull(row.FinishedAt),
	}
}
