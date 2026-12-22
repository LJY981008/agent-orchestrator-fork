package ladoskill

// The read check (plan step 13). ScanSkillUse runs once a minute from the
// watch loop. Only the sessions whose plan steps name a skill, or that
// reported an extra one, are read, each from the offset its last scan
// stopped at; a session that never had a read record is not read once its
// task is over, so an upgrade does not read the transcripts of every old
// task.

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskillscan"
)

// The problems a scan shows, as the skill use block prints them.
const (
	problemNotFound    = "LADO did not find the transcript file."
	problemUnreadable  = "LADO could not read the transcript file."
	problemNoToolCalls = "LADO found no tool call in the transcript; its format may be one LADO does not read."
)

// ScanSkillUse reads on the transcripts of the live tasks' sessions for
// their skills, then moves the skill notes their PRs and the upkeep tasks
// decide (settleNotes). A task or a session that fails is logged and left for
// the next pass; the error is the context's or a failure to list the tasks.
func (s *Service) ScanSkillUse(ctx context.Context) error {
	tasks, err := s.deps.Store.ListLadoTasksToObserve(ctx)
	if err != nil {
		return errors.Errorf("scan LADO skill use: %w", err)
	}
	for _, task := range tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := s.scanTask(ctx, task.ID); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			s.deps.Log.Warn("LADO could not check a task's skill reads", "task", task.ID, "err", err)
		}
	}
	return s.settleNotes(ctx)
}

// scanTask reads the sessions of the task's newest queue entry.
func (s *Service) scanTask(ctx context.Context, id domain.LadoTaskID) error {
	s.mu.Lock()
	done := s.finished[id]
	s.mu.Unlock()
	if done {
		return nil
	}
	task, ok, err := s.deps.Store.LadoTask(ctx, id)
	if err != nil || !ok {
		return err
	}
	finished := taskFinished(task)
	if task.Queue.ID != "" {
		if err := s.scanEntry(ctx, task, finished); err != nil {
			return err
		}
	}
	if finished {
		s.mu.Lock()
		s.finished[id] = true
		s.mu.Unlock()
	}
	return nil
}

func (s *Service) scanEntry(ctx context.Context, task domain.LadoTask, finished bool) error {
	execs, err := s.deps.Store.LadoExecutionsForEntry(ctx, task.Queue.ID)
	if err != nil {
		return err
	}
	// The skill list is read only once a session needs it.
	var (
		refs    []domain.LadoSkillRef
		known   bool
		refsErr error
		loaded  bool
	)
	skillRefs := func() ([]domain.LadoSkillRef, bool, error) {
		if !loaded {
			refs, known, refsErr = s.deps.References.PlanSkillRefs(ctx, task.ProjectID)
			loaded = true
		}
		return refs, known, refsErr
	}
	for _, exec := range execs {
		if err := s.scanSession(ctx, exec, finished || exec.SessionTerminated, skillRefs); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			s.deps.Log.Warn("LADO could not check a session's skill reads", "task", task.ID, "session", exec.SessionID, "err", err)
		}
	}
	return nil
}

func (s *Service) scanSession(ctx context.Context, exec domain.LadoExecution, final bool,
	skillRefs func() ([]domain.LadoSkillRef, bool, error),
) error {
	plan, err := s.plan(ctx, exec.PlanRevisionID)
	if err != nil {
		return err
	}
	notes, err := s.deps.Store.LadoSkillNotesOfSession(ctx, exec.SessionID)
	if err != nil {
		return err
	}
	named, extra := sessionSkills(plan, exec, notes)
	names := append(append([]string(nil), named...), extra...)
	if len(names) == 0 {
		return nil
	}
	reads, err := s.deps.Store.LadoSkillReads(ctx, exec.SessionID)
	if err != nil {
		return err
	}
	if final && len(reads) == 0 {
		return nil // ended before LADO checked it, such as before an upgrade
	}
	refs, known, err := skillRefs()
	if err != nil {
		return err
	}
	if !known {
		return nil
	}

	recorded := map[string]bool{}
	for _, r := range reads {
		recorded[r.Skill] = true
	}
	scans, err := s.deps.Store.LadoSkillScans(ctx, exec.SessionID)
	if err != nil {
		return err
	}
	// A name the session has no record of yet, such as an extra skill it
	// just reported, is read for from the start of every file.
	restart := false
	for _, name := range names {
		if !recorded[name] {
			restart = len(scans) > 0
		}
	}
	prevBy := map[string]domain.LadoSkillScan{}
	for _, scan := range scans {
		prevBy[scan.SourcePath] = scan
	}

	targets := make([]ladoskillscan.Target, 0, len(names))
	base := make([]domain.LadoSkillReadRecord, 0, len(names))
	for _, name := range names {
		found := domain.LadoFindSkills(name, refs)
		paths := make([]string, 0, len(found))
		for _, ref := range found {
			paths = append(paths, ref.Path)
		}
		targets = append(targets, ladoskillscan.Target{Name: name, Paths: paths})
		base = append(base, domain.LadoSkillReadRecord{SessionID: exec.SessionID, Skill: name, Listed: len(found) > 0})
	}

	sources, err := s.deps.Store.ListLadoSessionTranscriptSources(ctx, exec.SessionID)
	if err != nil {
		return err
	}
	now := s.deps.Clock().UTC()
	saved := false
	for _, source := range sources {
		kind, ok := scanKind(source.Kind)
		if !ok {
			continue
		}
		prev, hadPrev := prevBy[source.Path]
		state := ladoskillscan.State{}
		if hadPrev && !restart {
			state = decodeState(prev.State)
		}
		hits, next, scanErr := ladoskillscan.Scan(ctx, source.Path, kind, targets, state)
		scan := domain.LadoSkillScan{SessionID: exec.SessionID, SourcePath: source.Path, ScannedAt: now}
		records := base
		switch {
		case errors.Is(scanErr, os.ErrNotExist):
			if hadPrev {
				continue // the reads it gave stay
			}
			scan.State, scan.Problem = json.RawMessage(`{}`), problemNotFound
		case scanErr != nil:
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			s.deps.Log.Warn("LADO could not read a transcript for skill reads", "session", exec.SessionID, "err", scanErr)
			scan.State, scan.Problem = encodeState(state), problemUnreadable
		default:
			scan.State = encodeState(next)
			if next.Offset > 0 && next.ToolCalls == 0 {
				scan.Problem = problemNoToolCalls
			}
			records = withHits(base, hits, now)
		}
		if err := s.deps.Store.SaveLadoSkillScan(ctx, scan, records); err != nil {
			return err
		}
		saved = true
	}
	if !saved {
		// No transcript yet: each named skill still gets its row.
		return s.deps.Store.SaveLadoSkillScan(ctx, domain.LadoSkillScan{SessionID: exec.SessionID}, base)
	}
	return nil
}

// withHits is the records with the pass's hits on them.
func withHits(base []domain.LadoSkillReadRecord, hits []ladoskillscan.Hit, now time.Time) []domain.LadoSkillReadRecord {
	out := append([]domain.LadoSkillReadRecord(nil), base...)
	for _, hit := range hits {
		for i := range out {
			if out[i].Skill != hit.Name {
				continue
			}
			if hit.Ambiguous {
				out[i].Ambiguous = true
				continue
			}
			at := hit.At
			if at.IsZero() {
				at = now
			}
			out[i].SkillPath, out[i].How, out[i].ReadAt = hit.Path, hit.How, at.UTC()
		}
	}
	return out
}

func scanKind(kind domain.UsageSourceKind) (ladoskillscan.Kind, bool) {
	switch kind {
	case domain.UsageSourceClaudeMain:
		return ladoskillscan.KindClaude, true
	case domain.UsageSourceCodexRollout:
		return ladoskillscan.KindCodex, true
	}
	return "", false
}

// decodeState reads a stored state; one LADO cannot read starts over.
func decodeState(raw json.RawMessage) ladoskillscan.State {
	var st ladoskillscan.State
	if len(raw) == 0 || json.Unmarshal(raw, &st) != nil {
		return ladoskillscan.State{}
	}
	return st
}

func encodeState(st ladoskillscan.State) json.RawMessage {
	raw, err := json.Marshal(st)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}
