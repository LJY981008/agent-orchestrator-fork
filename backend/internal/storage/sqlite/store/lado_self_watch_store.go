package store

// LADO fork: self-watch (issue #170, migrations_lado/0036). The settings of
// the one project that watches LADO itself, with the per-source read cursors,
// and the incidents: one row per fingerprint, counted, analysed once per
// cycle and linked to the issue LADO filed or to the open work it repeats.
//
// Every incident change reads the row and writes it back in one transaction
// under the write lock; a change whose starting state does not hold returns
// domain.ErrLadoSelfIncidentChanged, a missing row
// domain.ErrLadoSelfIncidentNotFound.

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// LadoSelfWatchSettings reads a project's self-watch settings with the read
// cursors. ok is false for a project that never saved any.
func (s *Store) LadoSelfWatchSettings(ctx context.Context, project domain.ProjectID) (domain.LadoSelfWatchSettings, bool, error) {
	row, err := s.qr.GetLadoSelfWatchSettings(ctx, string(project))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoSelfWatchSettings{}, false, nil
	}
	if err != nil {
		return domain.LadoSelfWatchSettings{}, false, errors.Errorf("read LADO self-watch settings: %w", err)
	}
	settings, err := ladoSelfWatchSettingsFromGen(row)
	if err != nil {
		return domain.LadoSelfWatchSettings{}, false, err
	}
	return settings, true, nil
}

// EnabledLadoSelfWatch reads the settings of the project with self-watch on.
// ok is false when no project has it on; the schema allows one at most.
func (s *Store) EnabledLadoSelfWatch(ctx context.Context) (domain.LadoSelfWatchSettings, bool, error) {
	row, err := s.qr.GetEnabledLadoSelfWatchSettings(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoSelfWatchSettings{}, false, nil
	}
	if err != nil {
		return domain.LadoSelfWatchSettings{}, false, errors.Errorf("read enabled LADO self-watch settings: %w", err)
	}
	settings, err := ladoSelfWatchSettingsFromGen(row)
	if err != nil {
		return domain.LadoSelfWatchSettings{}, false, err
	}
	return settings, true, nil
}

// PutLadoSelfWatchSettings saves a project's settings. The read cursors stay
// as stored (a new row starts with none); settings.Cursors is ignored. Turning
// self-watch on while another project has it on returns
// domain.ErrLadoSelfWatchTaken. A zero UpdatedAt is saved as now.
func (s *Store) PutLadoSelfWatchSettings(ctx context.Context, settings domain.LadoSelfWatchSettings) error {
	if settings.ProjectID == "" {
		return errors.New("save LADO self-watch settings: project id is required")
	}
	sources := settings.Sources
	if sources == nil {
		sources = []domain.LadoSelfWatchSource{}
	}
	sourcesJSON, err := json.Marshal(sources)
	if err != nil {
		return errors.Errorf("encode LADO self-watch sources: %w", err)
	}
	terms := settings.RedactTerms
	if terms == nil {
		terms = []string{}
	}
	termsJSON, err := json.Marshal(terms)
	if err != nil {
		return errors.Errorf("encode LADO self-watch redact terms: %w", err)
	}
	updated := settings.UpdatedAt
	if updated.IsZero() {
		updated = time.Now()
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	err = s.inTx(ctx, "save LADO self-watch settings", func(q *gen.Queries) error {
		if settings.Enabled {
			on, err := q.GetEnabledLadoSelfWatchSettings(ctx)
			switch {
			case errors.Is(err, sql.ErrNoRows):
			case err != nil:
				return err
			case on.ProjectID != string(settings.ProjectID):
				return domain.ErrLadoSelfWatchTaken
			}
		}
		return q.UpsertLadoSelfWatchSettings(ctx, gen.UpsertLadoSelfWatchSettingsParams{
			ProjectID:              string(settings.ProjectID),
			Enabled:                ladoBool(settings.Enabled),
			SourcesJson:            string(sourcesJSON),
			Repository:             settings.Repository,
			ErrorMinCount:          int64(settings.ErrorMinCount),
			WarnMinCount:           int64(settings.WarnMinCount),
			DailyIssueCap:          int64(settings.DailyIssueCap),
			AutoPlan:               ladoBool(settings.AutoPlan),
			AutoPlanDailyCap:       int64(settings.AutoPlanDailyCap),
			AnalysisDailyCap:       int64(settings.AnalysisDailyCap),
			AnalysisTimeoutMinutes: int64(settings.AnalysisTimeoutMinutes),
			RedactTermsJson:        string(termsJSON),
			UpdatedAt:              updated.UTC(),
		})
	})
	if err != nil && isSQLiteUnique(err) {
		return domain.ErrLadoSelfWatchTaken
	}
	return err
}

// SetLadoSelfWatchCursor moves one source's read cursor of a project to at.
// The project must have saved settings.
func (s *Store) SetLadoSelfWatchCursor(ctx context.Context, project domain.ProjectID, source domain.LadoSelfWatchSource, at time.Time) error {
	if !source.Valid() {
		return errors.Errorf("set LADO self-watch cursor: unknown source %q", source)
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.inTx(ctx, "set LADO self-watch cursor", func(q *gen.Queries) error {
		row, err := q.GetLadoSelfWatchSettings(ctx, string(project))
		if errors.Is(err, sql.ErrNoRows) {
			return errors.Errorf("project %s has no self-watch settings", project)
		}
		if err != nil {
			return err
		}
		cursors, err := ladoSelfCursorsFromJSON(row.CursorsJson)
		if err != nil {
			return err
		}
		cursors[source] = at.UTC()
		data, err := ladoSelfCursorsJSON(cursors)
		if err != nil {
			return err
		}
		_, err = q.SetLadoSelfWatchCursors(ctx, gen.SetLadoSelfWatchCursorsParams{CursorsJson: data, ProjectID: string(project)})
		return err
	})
}

// AddLadoSelfOccurrences adds a batch of one fingerprint's occurrences to its
// incident, making a collecting incident for a new fingerprint. Count and
// CycleCount grow by Delta; the seen times widen to the batch's; the samples,
// sessions and tasks gain the batch's new ones, the stored ones first, up to
// their caps. The state does not change: an incident with an open issue only
// counts.
func (s *Store) AddLadoSelfOccurrences(ctx context.Context, d domain.LadoSelfOccurrenceDelta) (domain.LadoSelfIncident, error) {
	switch {
	case d.Project == "":
		return domain.LadoSelfIncident{}, errors.New("add LADO self-watch occurrences: project id is required")
	case d.Fingerprint == "":
		return domain.LadoSelfIncident{}, errors.New("add LADO self-watch occurrences: fingerprint is required")
	case !d.Source.Valid():
		return domain.LadoSelfIncident{}, errors.Errorf("add LADO self-watch occurrences: unknown source %q", d.Source)
	case !d.Level.Valid():
		return domain.LadoSelfIncident{}, errors.Errorf("add LADO self-watch occurrences: unknown level %q", d.Level)
	case d.Delta < 0:
		return domain.LadoSelfIncident{}, errors.Errorf("add LADO self-watch occurrences: negative delta %d", d.Delta)
	}
	first, last := d.FirstSeen, d.LastSeen
	if first.IsZero() {
		first = last
	}
	if last.IsZero() {
		last = first
	}
	if first.IsZero() {
		first, last = time.Now(), time.Now()
	}
	first, last = first.UTC(), last.UTC()
	now := time.Now().UTC()
	if err := s.writeMu.LockContext(ctx); err != nil {
		return domain.LadoSelfIncident{}, err
	}
	defer s.writeMu.Unlock()
	var out domain.LadoSelfIncident
	err := s.inTx(ctx, "add LADO self-watch occurrences", func(q *gen.Queries) error {
		row, err := q.GetLadoSelfIncidentByFingerprint(ctx, gen.GetLadoSelfIncidentByFingerprintParams{
			ProjectID: string(d.Project), Fingerprint: d.Fingerprint,
		})
		if errors.Is(err, sql.ErrNoRows) {
			samples := ladoSelfMerge(nil, d.Samples, domain.LadoSelfIncidentMaxSamples)
			sessions := ladoSelfMerge(nil, d.Sessions, domain.LadoSelfIncidentMaxSessions)
			tasks := ladoSelfMerge(nil, d.Tasks, domain.LadoSelfIncidentMaxTasks)
			samplesJSON, sessionsJSON, tasksJSON, err := ladoSelfListsJSON(samples, sessions, tasks)
			if err != nil {
				return err
			}
			id, err := q.InsertLadoSelfIncident(ctx, gen.InsertLadoSelfIncidentParams{
				ProjectID:      string(d.Project),
				Fingerprint:    d.Fingerprint,
				Source:         string(d.Source),
				Level:          string(d.Level),
				Kind:           d.Kind,
				Location:       d.Location,
				SamplesJson:    samplesJSON,
				Count:          int64(d.Delta),
				CycleCount:     int64(d.Delta),
				FirstSeenAt:    first,
				LastSeenAt:     last,
				CycleStartedAt: first,
				SessionsJson:   sessionsJSON,
				TasksJson:      tasksJSON,
				CreatedAt:      now,
				UpdatedAt:      now,
			})
			if err != nil {
				return err
			}
			row, err = q.GetLadoSelfIncident(ctx, id)
			if err != nil {
				return err
			}
			out, err = ladoSelfIncidentFromGen(row)
			return err
		}
		if err != nil {
			return err
		}
		inc, err := ladoSelfIncidentFromGen(row)
		if err != nil {
			return err
		}
		if inc.Kind == "" {
			inc.Kind = d.Kind
		}
		if inc.Location == "" {
			inc.Location = d.Location
		}
		inc.Count += d.Delta
		inc.CycleCount += d.Delta
		inc.FirstSeenAt = ladoEarlier(inc.FirstSeenAt, first)
		inc.LastSeenAt = ladoLater(inc.LastSeenAt, last)
		inc.Samples = ladoSelfMerge(inc.Samples, d.Samples, domain.LadoSelfIncidentMaxSamples)
		inc.AffectedSessions = ladoSelfMerge(inc.AffectedSessions, d.Sessions, domain.LadoSelfIncidentMaxSessions)
		inc.AffectedTasks = ladoSelfMerge(inc.AffectedTasks, d.Tasks, domain.LadoSelfIncidentMaxTasks)
		inc.UpdatedAt = now
		if err := ladoSelfWriteIncident(ctx, q, inc); err != nil {
			return err
		}
		out = inc
		return nil
	})
	if err != nil {
		return domain.LadoSelfIncident{}, err
	}
	return out, nil
}

// LadoSelfIncident reads one incident. ok is false when there is none.
func (s *Store) LadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID) (domain.LadoSelfIncident, bool, error) {
	row, err := s.qr.GetLadoSelfIncident(ctx, int64(id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.LadoSelfIncident{}, false, nil
	}
	if err != nil {
		return domain.LadoSelfIncident{}, false, errors.Errorf("read LADO self-watch incident: %w", err)
	}
	inc, err := ladoSelfIncidentFromGen(row)
	if err != nil {
		return domain.LadoSelfIncident{}, false, err
	}
	return inc, true, nil
}

// ListLadoSelfIncidents lists a project's incidents: every one that is not
// filed or linked, then the otherLimit filed or linked ones seen last. Each
// group runs from the one seen last.
func (s *Store) ListLadoSelfIncidents(ctx context.Context, project domain.ProjectID, otherLimit int) ([]domain.LadoSelfIncident, error) {
	active, err := s.qr.ListLadoSelfActiveIncidents(ctx, string(project))
	if err != nil {
		return nil, errors.Errorf("list LADO self-watch incidents: %w", err)
	}
	rows := active
	if otherLimit > 0 {
		settled, err := s.qr.ListLadoSelfSettledIncidents(ctx, gen.ListLadoSelfSettledIncidentsParams{
			ProjectID: string(project), RowLimit: int64(otherLimit),
		})
		if err != nil {
			return nil, errors.Errorf("list LADO self-watch incidents: %w", err)
		}
		rows = append(rows, settled...)
	}
	return ladoSelfIncidentsFromGen(rows)
}

// ListLadoSelfIncidentsByState lists a project's incidents in the given
// states, oldest first.
func (s *Store) ListLadoSelfIncidentsByState(ctx context.Context, project domain.ProjectID, states []domain.LadoSelfIncidentState) ([]domain.LadoSelfIncident, error) {
	if len(states) == 0 {
		return []domain.LadoSelfIncident{}, nil
	}
	names := make([]string, 0, len(states))
	for _, state := range states {
		names = append(names, string(state))
	}
	rows, err := s.qr.ListLadoSelfIncidentsByState(ctx, gen.ListLadoSelfIncidentsByStateParams{
		ProjectID: string(project), States: names,
	})
	if err != nil {
		return nil, errors.Errorf("list LADO self-watch incidents by state: %w", err)
	}
	return ladoSelfIncidentsFromGen(rows)
}

// QueueLadoSelfIncident queues a collecting or held incident for analysis and
// clears its hold.
func (s *Store) QueueLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, at time.Time) error {
	return s.changeLadoSelfIncident(ctx, id, "queue LADO self-watch incident", at, func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentCollecting && inc.State != domain.LadoSelfIncidentHeld {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentQueued
		inc.Held, inc.HeldAt = domain.LadoSelfHoldNone, time.Time{}
		return nil
	})
}

// HoldLadoSelfIncident holds a collecting, queued or analyzed incident for
// the given reason.
func (s *Store) HoldLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, held domain.LadoSelfHold, at time.Time) error {
	if held == domain.LadoSelfHoldNone || !held.Valid() {
		return errors.Errorf("hold LADO self-watch incident: unknown reason %q", held)
	}
	return s.changeLadoSelfIncident(ctx, id, "hold LADO self-watch incident", at, func(inc *domain.LadoSelfIncident) error {
		switch inc.State {
		case domain.LadoSelfIncidentCollecting, domain.LadoSelfIncidentQueued, domain.LadoSelfIncidentAnalyzed:
		default:
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentHeld
		inc.Held, inc.HeldAt = held, at.UTC()
		return nil
	})
}

// BeginLadoSelfAnalysis starts the next analysis attempt of a queued
// incident and returns its number. The attempt starts with no session, no
// duplicate candidates and no failure.
func (s *Store) BeginLadoSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, at time.Time) (int, error) {
	attempt := 0
	err := s.changeLadoSelfIncident(ctx, id, "begin LADO self-watch analysis", at, func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentQueued {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentAnalyzing
		inc.AnalysisAttempts++
		inc.AnalysisSessionID = ""
		inc.AnalysisStartedAt = at.UTC()
		inc.AnalysisFinishedAt = time.Time{}
		inc.DuplicateCandidates = nil
		inc.AnalysisFailure = ""
		attempt = inc.AnalysisAttempts
		return nil
	})
	if err != nil {
		return 0, err
	}
	return attempt, nil
}

// SetLadoSelfAnalysisSession records the session of an analysing incident's
// attempt. Another attempt, or an incident no longer analysing, returns
// domain.ErrLadoSelfIncidentChanged.
func (s *Store) SetLadoSelfAnalysisSession(ctx context.Context, id domain.LadoSelfIncidentID, attempt int, session domain.SessionID) error {
	return s.changeLadoSelfIncident(ctx, id, "set LADO self-watch analysis session", time.Now(), func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentAnalyzing || inc.AnalysisAttempts != attempt {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.AnalysisSessionID = session
		return nil
	})
}

// SetLadoSelfDuplicateCandidates records the issue refs the prompt of an
// analysing incident's attempt listed: the only refs its report may name as
// duplicate_of. Another attempt, or an incident no longer analysing, returns
// domain.ErrLadoSelfIncidentChanged.
func (s *Store) SetLadoSelfDuplicateCandidates(ctx context.Context, id domain.LadoSelfIncidentID, attempt int, refs []domain.IssueID) error {
	return s.changeLadoSelfIncident(ctx, id, "set LADO self-watch duplicate candidates", time.Now(), func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentAnalyzing || inc.AnalysisAttempts != attempt {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.DuplicateCandidates = slices.Clone(refs)
		return nil
	})
}

// FinishLadoSelfAnalysis records the report of the analysing incident's
// session and moves it to analyzed. A report from another session, or for
// another incident, returns domain.ErrLadoSelfIncidentChanged.
func (s *Store) FinishLadoSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, session domain.SessionID, r domain.LadoSelfAnalysisReport, at time.Time) error {
	return s.changeLadoSelfIncident(ctx, id, "finish LADO self-watch analysis", at, func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentAnalyzing || session == "" || inc.AnalysisSessionID != session {
			return domain.ErrLadoSelfIncidentChanged
		}
		if r.Incident != 0 && r.Incident != id {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentAnalyzed
		inc.Analysis = r.Body
		inc.DuplicateOf = r.DuplicateOf
		inc.UpstreamCandidate = r.UpstreamCandidate
		inc.AnalysisFailure = ""
		inc.AnalysisFinishedAt = at.UTC()
		return nil
	})
}

// FailLadoSelfAnalysis ends the analysing incident's attempt with a failure
// code. Before the last attempt the incident goes back to queued; after it
// it is analyzed with the failure only, and LADO files the evidence.
func (s *Store) FailLadoSelfAnalysis(ctx context.Context, id domain.LadoSelfIncidentID, failure string, at time.Time) error {
	return s.changeLadoSelfIncident(ctx, id, "fail LADO self-watch analysis", at, func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentAnalyzing {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentAnalyzed
		if inc.AnalysisAttempts < domain.LadoSelfAnalysisMaxAttempts {
			inc.State = domain.LadoSelfIncidentQueued
		}
		inc.AnalysisFailure = failure
		inc.AnalysisFinishedAt = at.UTC()
		return nil
	})
}

// LinkLadoSelfIncidentIssue records the task and issue LADO made for an
// analyzed or held incident and moves it to filed; the issue ref may be empty
// while the task waits for its issue, and at counts as the day's filing. On a
// filed incident with no issue ref it fills the ref in (the task must be the
// same); a filled ref is never replaced.
func (s *Store) LinkLadoSelfIncidentIssue(ctx context.Context, id domain.LadoSelfIncidentID, task domain.LadoTaskID, issueRef domain.IssueID, at time.Time) error {
	return s.changeLadoSelfIncident(ctx, id, "link LADO self-watch incident issue", at, func(inc *domain.LadoSelfIncident) error {
		switch inc.State {
		case domain.LadoSelfIncidentAnalyzed, domain.LadoSelfIncidentHeld:
			inc.State = domain.LadoSelfIncidentFiled
			inc.TaskID = task
			inc.IssueRef = issueRef
			inc.LinkedTaskID = ""
			inc.IssueCreatedAt = at.UTC()
			inc.Held, inc.HeldAt = domain.LadoSelfHoldNone, time.Time{}
			return nil
		case domain.LadoSelfIncidentFiled:
			if task != "" && inc.TaskID != "" && task != inc.TaskID {
				return domain.ErrLadoSelfIncidentChanged
			}
			if inc.IssueRef != "" || issueRef == "" {
				if inc.IssueRef == issueRef {
					return errLadoSelfUnchanged
				}
				return domain.ErrLadoSelfIncidentChanged
			}
			inc.IssueRef = issueRef
			if inc.TaskID == "" {
				inc.TaskID = task
			}
			return nil
		default:
			return domain.ErrLadoSelfIncidentChanged
		}
	})
}

// LinkLadoSelfIncidentDuplicate links an analyzed or held incident to the
// open work its report named as duplicate and moves it to linked. task is the
// open LADO task of that issue, or empty for an open issue with no card.
func (s *Store) LinkLadoSelfIncidentDuplicate(ctx context.Context, id domain.LadoSelfIncidentID, task domain.LadoTaskID, at time.Time) error {
	return s.changeLadoSelfIncident(ctx, id, "link LADO self-watch incident duplicate", at, func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentAnalyzed && inc.State != domain.LadoSelfIncidentHeld {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentLinked
		inc.LinkedTaskID = task
		inc.TaskID, inc.IssueRef = "", ""
		inc.Held, inc.HeldAt = domain.LadoSelfHoldNone, time.Time{}
		return nil
	})
}

// RestartLadoSelfIncident opens a new cycle for a filed or linked incident
// whose work ended: collecting again with a zero cycle count, no task, issue
// or analysis, and previousIssueRef recorded. The times of the last filing,
// analysis and plan request stay, so the day's counts do not drop; the next
// cycle's own overwrite them.
func (s *Store) RestartLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, previousIssueRef domain.IssueID, at time.Time) error {
	return s.changeLadoSelfIncident(ctx, id, "restart LADO self-watch incident", at, func(inc *domain.LadoSelfIncident) error {
		if inc.State != domain.LadoSelfIncidentFiled && inc.State != domain.LadoSelfIncidentLinked {
			return domain.ErrLadoSelfIncidentChanged
		}
		inc.State = domain.LadoSelfIncidentCollecting
		inc.CycleCount = 0
		inc.CycleStartedAt = at.UTC()
		inc.Held, inc.HeldAt = domain.LadoSelfHoldNone, time.Time{}
		inc.AnalysisAttempts = 0
		inc.AnalysisSessionID = ""
		inc.AnalysisFinishedAt = time.Time{}
		inc.DuplicateCandidates = nil
		inc.Analysis, inc.DuplicateOf, inc.UpstreamCandidate, inc.AnalysisFailure = "", "", false, ""
		inc.TaskID, inc.IssueRef, inc.LinkedTaskID = "", "", ""
		inc.PreviousIssueRef = previousIssueRef
		inc.AutoPlanHeld = ""
		return nil
	})
}

// SetLadoSelfAutoPlan records when LADO requested a plan for an incident's
// task, or why it did not (requestedAt zero).
func (s *Store) SetLadoSelfAutoPlan(ctx context.Context, id domain.LadoSelfIncidentID, requestedAt time.Time, held domain.LadoLogAutoPlanHold) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	n, err := s.qw.SetLadoSelfAutoPlan(ctx, gen.SetLadoSelfAutoPlanParams{
		AutoPlanRequestedAt: ladoNullTime(requestedAt),
		AutoPlanHeld:        string(held),
		UpdatedAt:           time.Now().UTC(),
		ID:                  int64(id),
	})
	if err != nil {
		return errors.Errorf("set LADO self-watch auto plan: %w", err)
	}
	if n == 0 {
		return domain.ErrLadoSelfIncidentNotFound
	}
	return nil
}

// SetLadoSelfIncidentIgnored puts a project's incident on or off the ignore
// list and returns it. An ignored incident is still counted but never queued.
// An incident of another project is not found.
func (s *Store) SetLadoSelfIncidentIgnored(ctx context.Context, project domain.ProjectID, id domain.LadoSelfIncidentID, ignored bool, at time.Time) (domain.LadoSelfIncident, error) {
	ignoredAt := time.Time{}
	if ignored {
		ignoredAt = at
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return domain.LadoSelfIncident{}, err
	}
	n, err := s.qw.SetLadoSelfIncidentIgnored(ctx, gen.SetLadoSelfIncidentIgnoredParams{
		Ignored: ladoBool(ignored), IgnoredAt: ladoNullTime(ignoredAt), UpdatedAt: at.UTC(),
		ID: int64(id), ProjectID: string(project),
	})
	s.writeMu.Unlock()
	if err != nil {
		return domain.LadoSelfIncident{}, errors.Errorf("set LADO self-watch incident ignored: %w", err)
	}
	if n == 0 {
		return domain.LadoSelfIncident{}, domain.ErrLadoSelfIncidentNotFound
	}
	inc, ok, err := s.LadoSelfIncident(ctx, id)
	if err != nil {
		return domain.LadoSelfIncident{}, err
	}
	if !ok {
		return domain.LadoSelfIncident{}, domain.ErrLadoSelfIncidentNotFound
	}
	return inc, nil
}

// CountLadoSelfIssuesSince counts a project's incidents LADO filed an issue
// for since a time. The count is per incident: a cycle that files again the
// same day moves the time and counts once.
func (s *Store) CountLadoSelfIssuesSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error) {
	n, err := s.qr.CountLadoSelfIssuesSince(ctx, gen.CountLadoSelfIssuesSinceParams{
		ProjectID: string(project), Since: ladoSelfSince(since),
	})
	if err != nil {
		return 0, errors.Errorf("count LADO self-watch issues: %w", err)
	}
	return int(n), nil
}

// CountLadoSelfAutoPlansSince counts a project's incidents LADO requested a
// plan for since a time, per incident like CountLadoSelfIssuesSince.
func (s *Store) CountLadoSelfAutoPlansSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error) {
	n, err := s.qr.CountLadoSelfAutoPlansSince(ctx, gen.CountLadoSelfAutoPlansSinceParams{
		ProjectID: string(project), Since: ladoSelfSince(since),
	})
	if err != nil {
		return 0, errors.Errorf("count LADO self-watch plans: %w", err)
	}
	return int(n), nil
}

// CountLadoSelfAnalysesSince counts a project's incidents whose analysis
// started since a time. The count is per incident: the second attempt of the
// same incident moves the time and counts once.
func (s *Store) CountLadoSelfAnalysesSince(ctx context.Context, project domain.ProjectID, since time.Time) (int, error) {
	n, err := s.qr.CountLadoSelfAnalysesSince(ctx, gen.CountLadoSelfAnalysesSinceParams{
		ProjectID: string(project), Since: ladoSelfSince(since),
	})
	if err != nil {
		return 0, errors.Errorf("count LADO self-watch analyses: %w", err)
	}
	return int(n), nil
}

// errLadoSelfUnchanged tells changeLadoSelfIncident the change is already
// there: nothing is written and the call succeeds.
var errLadoSelfUnchanged = errors.New("LADO self-watch incident unchanged")

// changeLadoSelfIncident reads an incident, lets change check its state and
// change it, and writes it back with UpdatedAt at, in one transaction.
func (s *Store) changeLadoSelfIncident(ctx context.Context, id domain.LadoSelfIncidentID, what string, at time.Time, change func(*domain.LadoSelfIncident) error) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	var guard error
	err := s.inTx(ctx, what, func(q *gen.Queries) error {
		row, err := q.GetLadoSelfIncident(ctx, int64(id))
		if errors.Is(err, sql.ErrNoRows) {
			guard = domain.ErrLadoSelfIncidentNotFound
			return guard
		}
		if err != nil {
			return err
		}
		inc, err := ladoSelfIncidentFromGen(row)
		if err != nil {
			return err
		}
		if err := change(&inc); err != nil {
			guard = err
			return err
		}
		inc.UpdatedAt = at.UTC()
		return ladoSelfWriteIncident(ctx, q, inc)
	})
	switch {
	case errors.Is(guard, errLadoSelfUnchanged):
		return nil
	case guard != nil:
		return guard
	}
	return err
}

func ladoSelfWriteIncident(ctx context.Context, q *gen.Queries, inc domain.LadoSelfIncident) error {
	params, err := ladoSelfIncidentUpdateParams(inc)
	if err != nil {
		return err
	}
	n, err := q.UpdateLadoSelfIncident(ctx, params)
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrLadoSelfIncidentNotFound
	}
	return nil
}

func ladoSelfIncidentUpdateParams(inc domain.LadoSelfIncident) (gen.UpdateLadoSelfIncidentParams, error) {
	samplesJSON, sessionsJSON, tasksJSON, err := ladoSelfListsJSON(inc.Samples, inc.AffectedSessions, inc.AffectedTasks)
	if err != nil {
		return gen.UpdateLadoSelfIncidentParams{}, err
	}
	candidatesJSON, err := ladoSelfJSONList(inc.DuplicateCandidates)
	if err != nil {
		return gen.UpdateLadoSelfIncidentParams{}, err
	}
	return gen.UpdateLadoSelfIncidentParams{
		Kind:                    inc.Kind,
		Location:                inc.Location,
		SamplesJson:             samplesJSON,
		Count:                   int64(inc.Count),
		CycleCount:              int64(inc.CycleCount),
		FirstSeenAt:             inc.FirstSeenAt.UTC(),
		LastSeenAt:              inc.LastSeenAt.UTC(),
		CycleStartedAt:          inc.CycleStartedAt.UTC(),
		SessionsJson:            sessionsJSON,
		TasksJson:               tasksJSON,
		State:                   string(inc.State),
		Held:                    string(inc.Held),
		HeldAt:                  ladoNullTime(inc.HeldAt),
		AnalysisAttempts:        int64(inc.AnalysisAttempts),
		AnalysisSessionID:       string(inc.AnalysisSessionID),
		AnalysisStartedAt:       ladoNullTime(inc.AnalysisStartedAt),
		AnalysisFinishedAt:      ladoNullTime(inc.AnalysisFinishedAt),
		DuplicateCandidatesJson: candidatesJSON,
		Analysis:                inc.Analysis,
		DuplicateOf:             string(inc.DuplicateOf),
		UpstreamCandidate:       ladoBool(inc.UpstreamCandidate),
		AnalysisFailure:         inc.AnalysisFailure,
		TaskID:                  ladoNullString(string(inc.TaskID)),
		IssueRef:                string(inc.IssueRef),
		PreviousIssueRef:        string(inc.PreviousIssueRef),
		LinkedTaskID:            ladoNullString(string(inc.LinkedTaskID)),
		IssueCreatedAt:          ladoNullTime(inc.IssueCreatedAt),
		AutoPlanRequestedAt:     ladoNullTime(inc.AutoPlanRequestedAt),
		AutoPlanHeld:            string(inc.AutoPlanHeld),
		Ignored:                 ladoBool(inc.Ignored),
		IgnoredAt:               ladoNullTime(inc.IgnoredAt),
		UpdatedAt:               inc.UpdatedAt.UTC(),
		ID:                      int64(inc.ID),
	}, nil
}

func ladoSelfIncidentsFromGen(rows []gen.LadoSelfIncident) ([]domain.LadoSelfIncident, error) {
	out := make([]domain.LadoSelfIncident, 0, len(rows))
	for _, row := range rows {
		inc, err := ladoSelfIncidentFromGen(row)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, nil
}

func ladoSelfIncidentFromGen(row gen.LadoSelfIncident) (domain.LadoSelfIncident, error) {
	var samples []string
	var sessions []domain.SessionID
	var tasks []domain.LadoTaskID
	var candidates []domain.IssueID
	for _, field := range []struct {
		name string
		data string
		into any
	}{
		{"samples", row.SamplesJson, &samples},
		{"sessions", row.SessionsJson, &sessions},
		{"tasks", row.TasksJson, &tasks},
		{"duplicate candidates", row.DuplicateCandidatesJson, &candidates},
	} {
		if err := json.Unmarshal([]byte(field.data), field.into); err != nil {
			return domain.LadoSelfIncident{}, errors.Errorf("decode LADO self-watch incident %d %s: %w", row.ID, field.name, err)
		}
	}
	return domain.LadoSelfIncident{
		ID:                  domain.LadoSelfIncidentID(row.ID),
		ProjectID:           domain.ProjectID(row.ProjectID),
		Fingerprint:         row.Fingerprint,
		Source:              domain.LadoSelfWatchSource(row.Source),
		Level:               domain.LadoSelfEventLevel(row.Level),
		Kind:                row.Kind,
		Location:            row.Location,
		Samples:             samples,
		Count:               int(row.Count),
		CycleCount:          int(row.CycleCount),
		FirstSeenAt:         row.FirstSeenAt.UTC(),
		LastSeenAt:          row.LastSeenAt.UTC(),
		CycleStartedAt:      row.CycleStartedAt.UTC(),
		AffectedSessions:    sessions,
		AffectedTasks:       tasks,
		State:               domain.LadoSelfIncidentState(row.State),
		Held:                domain.LadoSelfHold(row.Held),
		HeldAt:              ladoTimeFromNull(row.HeldAt),
		AnalysisAttempts:    int(row.AnalysisAttempts),
		AnalysisSessionID:   domain.SessionID(row.AnalysisSessionID),
		AnalysisStartedAt:   ladoTimeFromNull(row.AnalysisStartedAt),
		AnalysisFinishedAt:  ladoTimeFromNull(row.AnalysisFinishedAt),
		DuplicateCandidates: candidates,
		Analysis:            row.Analysis,
		DuplicateOf:         domain.IssueID(row.DuplicateOf),
		UpstreamCandidate:   row.UpstreamCandidate != 0,
		AnalysisFailure:     row.AnalysisFailure,
		TaskID:              domain.LadoTaskID(row.TaskID.String),
		IssueRef:            domain.IssueID(row.IssueRef),
		PreviousIssueRef:    domain.IssueID(row.PreviousIssueRef),
		LinkedTaskID:        domain.LadoTaskID(row.LinkedTaskID.String),
		IssueCreatedAt:      ladoTimeFromNull(row.IssueCreatedAt),
		AutoPlanRequestedAt: ladoTimeFromNull(row.AutoPlanRequestedAt),
		AutoPlanHeld:        domain.LadoLogAutoPlanHold(row.AutoPlanHeld),
		Ignored:             row.Ignored != 0,
		IgnoredAt:           ladoTimeFromNull(row.IgnoredAt),
		CreatedAt:           row.CreatedAt.UTC(),
		UpdatedAt:           row.UpdatedAt.UTC(),
	}, nil
}

func ladoSelfWatchSettingsFromGen(row gen.LadoSelfWatchSetting) (domain.LadoSelfWatchSettings, error) {
	sources := []domain.LadoSelfWatchSource{}
	if err := json.Unmarshal([]byte(row.SourcesJson), &sources); err != nil {
		return domain.LadoSelfWatchSettings{}, errors.Errorf("decode LADO self-watch sources: %w", err)
	}
	terms := []string{}
	if err := json.Unmarshal([]byte(row.RedactTermsJson), &terms); err != nil {
		return domain.LadoSelfWatchSettings{}, errors.Errorf("decode LADO self-watch redact terms: %w", err)
	}
	cursors, err := ladoSelfCursorsFromJSON(row.CursorsJson)
	if err != nil {
		return domain.LadoSelfWatchSettings{}, err
	}
	if sources == nil {
		sources = []domain.LadoSelfWatchSource{}
	}
	if terms == nil {
		terms = []string{}
	}
	return domain.LadoSelfWatchSettings{
		ProjectID:              domain.ProjectID(row.ProjectID),
		Enabled:                row.Enabled != 0,
		Sources:                sources,
		Repository:             row.Repository,
		ErrorMinCount:          int(row.ErrorMinCount),
		WarnMinCount:           int(row.WarnMinCount),
		DailyIssueCap:          int(row.DailyIssueCap),
		AutoPlan:               row.AutoPlan != 0,
		AutoPlanDailyCap:       int(row.AutoPlanDailyCap),
		AnalysisDailyCap:       int(row.AnalysisDailyCap),
		AnalysisTimeoutMinutes: int(row.AnalysisTimeoutMinutes),
		RedactTerms:            terms,
		Cursors:                cursors,
		UpdatedAt:              row.UpdatedAt.UTC(),
	}, nil
}

// ladoSelfCursorsFromJSON reads the cursors object: source to RFC 3339 time.
func ladoSelfCursorsFromJSON(data string) (map[domain.LadoSelfWatchSource]time.Time, error) {
	raw := map[string]time.Time{}
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil, errors.Errorf("decode LADO self-watch cursors: %w", err)
	}
	out := make(map[domain.LadoSelfWatchSource]time.Time, len(raw))
	for source, at := range raw {
		out[domain.LadoSelfWatchSource(source)] = at.UTC()
	}
	return out, nil
}

func ladoSelfCursorsJSON(cursors map[domain.LadoSelfWatchSource]time.Time) (string, error) {
	raw := make(map[string]time.Time, len(cursors))
	for source, at := range cursors {
		raw[string(source)] = at.UTC()
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return "", errors.Errorf("encode LADO self-watch cursors: %w", err)
	}
	return string(data), nil
}

func ladoSelfListsJSON(samples []string, sessions []domain.SessionID, tasks []domain.LadoTaskID) (string, string, string, error) {
	samplesJSON, err := ladoSelfJSONList(samples)
	if err != nil {
		return "", "", "", err
	}
	sessionsJSON, err := ladoSelfJSONList(sessions)
	if err != nil {
		return "", "", "", err
	}
	tasksJSON, err := ladoSelfJSONList(tasks)
	if err != nil {
		return "", "", "", err
	}
	return samplesJSON, sessionsJSON, tasksJSON, nil
}

// ladoSelfJSONList encodes a list as a JSON array, never null.
func ladoSelfJSONList[T any](items []T) (string, error) {
	if items == nil {
		items = []T{}
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", errors.Errorf("encode LADO self-watch list: %w", err)
	}
	return string(data), nil
}

// ladoSelfMerge keeps have and adds the values of add it does not hold yet,
// skipping empty ones, until the list holds limit values.
func ladoSelfMerge[T comparable](have, add []T, limit int) []T {
	var zero T
	out := make([]T, 0, min(limit, len(have)+len(add)))
	for _, list := range [][]T{have, add} {
		for _, v := range list {
			if len(out) >= limit {
				return out
			}
			if v == zero || slices.Contains(out, v) {
				continue
			}
			out = append(out, v)
		}
	}
	return out
}

func ladoSelfSince(since time.Time) sql.NullTime {
	return sql.NullTime{Time: since.UTC(), Valid: true}
}
