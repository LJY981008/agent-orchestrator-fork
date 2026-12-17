package controllers

// LADO fork: DTOs of archiving, merging, confirming and the knowledge
// gardener (issue #113, docs/LJY-PRD/adr/0015-knowledge-archive-and-gardener.md).

import (
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoknowledge"
)

// ArchiveLadoKnowledgeNoteRequest archives a note for a session. The note
// leaves notes/, the index and the note count; its content stays in the
// folder's archive.
type ArchiveLadoKnowledgeNoteRequest struct {
	SessionID string `json:"sessionId"`
	// BaseRevision is the revision the session read.
	BaseRevision int `json:"baseRevision" minimum:"1"`
	// Reason says why, one paragraph of at most 500 characters.
	Reason string `json:"reason"`
	// SupersededBy names another note that replaces this one.
	SupersededBy string `json:"supersededBy,omitempty"`
}

// LadoKnowledgeRevisionRequest names a session and a note's revision: the
// one it read (confirm) or the one it was archived at (restore).
type LadoKnowledgeRevisionRequest struct {
	SessionID    string `json:"sessionId"`
	BaseRevision int    `json:"baseRevision" minimum:"1"`
}

// LadoKnowledgeRevisionRefBody is one note at the revision a session read.
type LadoKnowledgeRevisionRefBody struct {
	Slug     string `json:"slug"`
	Revision int    `json:"revision" minimum:"1"`
}

// MergeLadoKnowledgeNotesRequest writes one note and archives the notes it
// replaces, superseded by it, in one step for a session.
type MergeLadoKnowledgeNotesRequest struct {
	SessionID string `json:"sessionId"`
	// Into is the note written.
	Into string `json:"into"`
	// BaseRevision is Into's revision as the session read it; leave it out
	// when Into is a new note.
	BaseRevision *int `json:"baseRevision,omitempty" nullable:"false" minimum:"1"`
	// From are the notes archived, 1 to 20, each at the revision read.
	From []LadoKnowledgeRevisionRefBody `json:"from" minItems:"1" maxItems:"20"`
	// Content is Into's whole note, as for a write.
	Content string `json:"content"`
}

// SubmitLadoKnowledgeGardenReportRequest is the report a knowledge gardener
// session ends its run with.
type SubmitLadoKnowledgeGardenReportRequest struct {
	SessionID string `json:"sessionId"`
	// Content is the report YAML: summary and changes, at most 64 KiB.
	Content string `json:"content"`
}

// RestoreLadoKnowledgeArchiveRequest brings an archived note back for the
// owner in the app.
type RestoreLadoKnowledgeArchiveRequest struct {
	// Revision is the revision the note was archived at.
	Revision int `json:"revision" minimum:"1"`
}

// UpdateLadoKnowledgeGardenRequest replaces a project's gardener settings.
type UpdateLadoKnowledgeGardenRequest struct {
	Enabled          *bool `json:"enabled" nullable:"false"`
	NoteRatio        *int  `json:"noteRatio" nullable:"false" minimum:"50" maximum:"100"`
	StaleCount       *int  `json:"staleCount" nullable:"false" minimum:"1" maximum:"500"`
	IndexOverflow    *bool `json:"indexOverflow" nullable:"false"`
	MaxChanges       *int  `json:"maxChanges" nullable:"false" minimum:"10" maximum:"200"`
	MinIntervalHours *int  `json:"minIntervalHours" nullable:"false" minimum:"1" maximum:"168"`
	// StaleRatio and CooldownHours (#188) are optional: a request without
	// them keeps the stored values.
	StaleRatio    *int `json:"staleRatio,omitempty" nullable:"false" minimum:"5" maximum:"100"`
	CooldownHours *int `json:"cooldownHours,omitempty" nullable:"false" minimum:"24" maximum:"720"`
}

// LadoKnowledgeGardenSettingsResponse is how a project's gardener runs.
type LadoKnowledgeGardenSettingsResponse struct {
	// Enabled turns the gardener on.
	Enabled bool `json:"enabled"`
	// NoteRatio starts a run when the notes reach this percentage of the
	// 500 note cap.
	NoteRatio int `json:"noteRatio" minimum:"50" maximum:"100"`
	// StaleCount is the fewest notes needing checking that start a run.
	StaleCount int `json:"staleCount" minimum:"1" maximum:"500"`
	// StaleRatio starts a run when the notes needing checking, outside a
	// week after their last write or confirm, reach this percentage of the
	// notes (and StaleCount).
	StaleRatio int `json:"staleRatio" minimum:"5" maximum:"100"`
	// IndexOverflow starts a run when the index sessions get leaves notes
	// out.
	IndexOverflow bool `json:"indexOverflow"`
	// MaxChanges caps the notes one run changes.
	MaxChanges int `json:"maxChanges" minimum:"10" maximum:"200"`
	// MinIntervalHours keeps a project's runs apart.
	MinIntervalHours int `json:"minIntervalHours" minimum:"1" maximum:"168"`
	// CooldownHours holds a trigger a run left unresolved that long.
	CooldownHours int `json:"cooldownHours" minimum:"24" maximum:"720"`
}

// LadoKnowledgeArchivedResponse is one archived note.
type LadoKnowledgeArchivedResponse struct {
	Slug string `json:"slug"`
	// Title and Kind are the note's when it was archived.
	Title string `json:"title,omitempty"`
	Kind  string `json:"kind,omitempty"`
	// Revision is the revision it was archived at; a restore sends it.
	Revision   int       `json:"revision"`
	ArchivedAt time.Time `json:"archivedAt"`
	// ArchivedBy is the session that archived it, or api for the owner.
	ArchivedBy string `json:"archivedBy"`
	Reason     string `json:"reason"`
	// SupersededBy names the note that replaces it.
	SupersededBy string `json:"supersededBy,omitempty"`
}

// LadoKnowledgeMergeResponse is what a merge wrote and archived.
type LadoKnowledgeMergeResponse struct {
	Note     LadoKnowledgeNoteResponse       `json:"note"`
	Archived []LadoKnowledgeArchivedResponse `json:"archived"`
}

// LadoKnowledgeGardenCountsResponse counts a run's changes by action, as
// LADO recorded them.
type LadoKnowledgeGardenCountsResponse struct {
	Confirm int `json:"confirm"`
	Update  int `json:"update"`
	Merge   int `json:"merge"`
	Archive int `json:"archive"`
	Restore int `json:"restore"`
}

// LadoKnowledgeGardenRunResponse is one gardener run.
type LadoKnowledgeGardenRunResponse struct {
	ID      string `json:"id"`
	Trigger string `json:"trigger" enum:"note_count,stale_count,index_overflow,manual"`
	// State: requested waits for its session, running works, done
	// reported, failed ended without a report, nothing_to_do found no work
	// and started no session.
	State       string    `json:"state" enum:"requested,running,done,failed,nothing_to_do"`
	RequestedAt time.Time `json:"requestedAt"`
	// MaxChanges is the run's cap.
	MaxChanges int `json:"maxChanges"`
	// Attempts counts the session starts LADO tried.
	Attempts int `json:"attempts"`
	// WaitingReason says why the session has not started yet.
	WaitingReason string     `json:"waitingReason,omitempty"`
	SessionID     string     `json:"sessionId,omitempty"`
	StartedAt     *time.Time `json:"startedAt,omitempty" nullable:"false"`
	EndedAt       *time.Time `json:"endedAt,omitempty" nullable:"false"`
	FailureCode   string     `json:"failureCode,omitempty"`
	FailureDetail string     `json:"failureDetail,omitempty"`
	// Counts are the changes so far by action.
	Counts LadoKnowledgeGardenCountsResponse `json:"counts"`
	// HasReport says the run's report is kept.
	HasReport bool `json:"hasReport"`
	// Before are the notes when the run was requested, After when it ended;
	// a run LADO could not measure has none.
	Before *LadoKnowledgeGardenMeasureResponse `json:"before,omitempty" nullable:"false"`
	After  *LadoKnowledgeGardenMeasureResponse `json:"after,omitempty" nullable:"false"`
	// Outcome says whether the run resolved its trigger; a manual run and
	// one not settled yet have none.
	Outcome string `json:"outcome,omitempty" enum:"resolved,unresolved"`
	// OutcomeReason says why an unresolved run left its trigger:
	// nothing_to_do found no work, no_session ended without a session,
	// not_reduced did not lower the measure, still_over lowered it but not
	// below the threshold.
	OutcomeReason string `json:"outcomeReason,omitempty" enum:"nothing_to_do,no_session,not_reduced,still_over"`
}

// LadoKnowledgeGardenMeasureResponse is a project's notes as the triggers
// see them.
type LadoKnowledgeGardenMeasureResponse struct {
	// Notes counts every note.
	Notes int `json:"notes"`
	// Stale counts the notes needing checking outside a week after their
	// last write or confirm; zero unless Compared.
	Stale int `json:"stale"`
	// Compared says LADO compared the notes with the base branch.
	Compared bool `json:"compared"`
	// IndexDropped counts the notes the session index leaves out.
	IndexDropped int `json:"indexDropped"`
}

// LadoKnowledgeGardenHoldResponse is a trigger LADO holds after a run left
// it unresolved: no run starts for it until Until, unless its measure gets
// worse or its condition goes.
type LadoKnowledgeGardenHoldResponse struct {
	Trigger string `json:"trigger" enum:"note_count,stale_count,index_overflow"`
	// RunID is the run that left the trigger unresolved.
	RunID string    `json:"runId"`
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Measure are the notes when the trigger was held.
	Measure LadoKnowledgeGardenMeasureResponse `json:"measure"`
	// Reason is the run's outcomeReason.
	Reason string `json:"reason" enum:"nothing_to_do,no_session,not_reduced,still_over"`
}

// LadoKnowledgeGardenReportNoteResponse is one note of a run's report: what
// LADO recorded the session did and, from its report, why.
type LadoKnowledgeGardenReportNoteResponse struct {
	Note   string `json:"note"`
	Action string `json:"action" enum:"confirm,update,merge,archive,restore,keep"`
	// Into is the note a merged note went into.
	Into string `json:"into,omitempty"`
	// Reason is the session's; empty when its report gave none.
	Reason string     `json:"reason,omitempty"`
	At     *time.Time `json:"at,omitempty" nullable:"false"`
}

// LadoKnowledgeGardenReportResponse is what one run changed and why.
type LadoKnowledgeGardenReportResponse struct {
	RunID     string                                  `json:"runId"`
	State     string                                  `json:"state" enum:"requested,running,done,failed,nothing_to_do"`
	SessionID string                                  `json:"sessionId,omitempty"`
	At        time.Time                               `json:"at"`
	Summary   string                                  `json:"summary,omitempty"`
	Notes     []LadoKnowledgeGardenReportNoteResponse `json:"notes"`
}

// LadoKnowledgeGardenResponse is a project's gardener.
type LadoKnowledgeGardenResponse struct {
	Settings LadoKnowledgeGardenSettingsResponse `json:"settings"`
	// Active is the run that has not ended.
	Active *LadoKnowledgeGardenRunResponse `json:"active,omitempty" nullable:"false"`
	// Runs are the last finished runs, latest first.
	Runs []LadoKnowledgeGardenRunResponse `json:"runs"`
	// LastReport is the latest run's report that has one.
	LastReport *LadoKnowledgeGardenReportResponse `json:"lastReport,omitempty" nullable:"false"`
	// Holds are the held triggers.
	Holds []LadoKnowledgeGardenHoldResponse `json:"holds"`
}

func ladoKnowledgeArchivedResponse(a domain.LadoKnowledgeArchived) LadoKnowledgeArchivedResponse {
	return LadoKnowledgeArchivedResponse{
		Slug: a.Slug, Title: a.Title, Kind: string(a.Kind), Revision: a.Revision,
		ArchivedAt: a.ArchivedAt, ArchivedBy: a.ArchivedBy, Reason: a.Reason, SupersededBy: a.SupersededBy,
	}
}

func ladoKnowledgeArchivedList(archived []domain.LadoKnowledgeArchived) []LadoKnowledgeArchivedResponse {
	out := make([]LadoKnowledgeArchivedResponse, 0, len(archived))
	for _, a := range archived {
		out = append(out, ladoKnowledgeArchivedResponse(a))
	}
	return out
}

func ladoKnowledgeMergeResponse(res ladoknowledge.MergeResult) LadoKnowledgeMergeResponse {
	return LadoKnowledgeMergeResponse{Note: ladoKnowledgeNoteResponse(res.Note), Archived: ladoKnowledgeArchivedList(res.Archived)}
}

func ladoKnowledgeGardenSettingsResponse(s domain.LadoKnowledgeGardenSettings) LadoKnowledgeGardenSettingsResponse {
	return LadoKnowledgeGardenSettingsResponse{
		Enabled: s.Enabled, NoteRatio: s.NoteRatio, StaleCount: s.StaleCount, StaleRatio: s.StaleRatio,
		IndexOverflow: s.IndexOverflow, MaxChanges: s.MaxChanges, MinIntervalHours: s.MinIntervalHours,
		CooldownHours: s.CooldownHours,
	}
}

func ladoKnowledgeGardenMeasureResponse(m ladoknowledge.GardenMeasure) LadoKnowledgeGardenMeasureResponse {
	return LadoKnowledgeGardenMeasureResponse{Notes: m.Notes, Stale: m.Stale, Compared: m.Compared, IndexDropped: m.IndexDropped}
}

func optionalGardenMeasure(m *ladoknowledge.GardenMeasure) *LadoKnowledgeGardenMeasureResponse {
	if m == nil {
		return nil
	}
	out := ladoKnowledgeGardenMeasureResponse(*m)
	return &out
}

// ladoKnowledgeGardenCounts counts a run's changes: a finished run keeps
// Counts, an active one its Changes.
func ladoKnowledgeGardenCounts(r ladoknowledge.GardenRun) LadoKnowledgeGardenCountsResponse {
	counts := r.Counts
	if len(counts) == 0 && len(r.Changes) > 0 {
		counts = make(map[domain.LadoKnowledgeGardenAction]int, len(r.Changes))
		for _, c := range r.Changes {
			counts[c.Action]++
		}
	}
	return LadoKnowledgeGardenCountsResponse{
		Confirm: counts[domain.LadoGardenConfirm], Update: counts[domain.LadoGardenUpdate], Merge: counts[domain.LadoGardenMerge],
		Archive: counts[domain.LadoGardenArchive], Restore: counts[domain.LadoGardenRestore],
	}
}

func ladoKnowledgeGardenRunResponse(r ladoknowledge.GardenRun) LadoKnowledgeGardenRunResponse {
	return LadoKnowledgeGardenRunResponse{
		ID: r.ID, Trigger: r.Trigger, State: r.State, RequestedAt: r.RequestedAt, MaxChanges: r.MaxChanges,
		Attempts: r.Attempts, WaitingReason: r.WaitingReason, SessionID: r.SessionID,
		StartedAt: optionalTime(r.StartedAt), EndedAt: optionalTime(r.EndedAt),
		FailureCode: r.FailureCode, FailureDetail: r.FailureDetail,
		Counts: ladoKnowledgeGardenCounts(r), HasReport: r.HasReport,
		Before: optionalGardenMeasure(r.Before), After: optionalGardenMeasure(r.After),
		Outcome: r.Outcome, OutcomeReason: r.OutcomeReason,
	}
}

func ladoKnowledgeGardenResponse(v ladoknowledge.GardenView) LadoKnowledgeGardenResponse {
	resp := LadoKnowledgeGardenResponse{
		Settings: ladoKnowledgeGardenSettingsResponse(v.Settings),
		Runs:     make([]LadoKnowledgeGardenRunResponse, 0, len(v.Runs)),
		Holds:    make([]LadoKnowledgeGardenHoldResponse, 0, len(v.Holds)),
	}
	for _, h := range v.Holds {
		resp.Holds = append(resp.Holds, LadoKnowledgeGardenHoldResponse{
			Trigger: h.Trigger, RunID: h.RunID, Since: h.Since, Until: h.Until,
			Measure: ladoKnowledgeGardenMeasureResponse(h.Measure), Reason: h.Reason,
		})
	}
	if v.Active != nil {
		active := ladoKnowledgeGardenRunResponse(*v.Active)
		resp.Active = &active
	}
	for _, r := range v.Runs {
		resp.Runs = append(resp.Runs, ladoKnowledgeGardenRunResponse(r))
	}
	if rep := v.LastReport; rep != nil {
		last := LadoKnowledgeGardenReportResponse{
			RunID: rep.RunID, State: rep.State, SessionID: rep.SessionID, At: rep.At, Summary: rep.Summary,
			Notes: make([]LadoKnowledgeGardenReportNoteResponse, 0, len(rep.Notes)),
		}
		for _, n := range rep.Notes {
			last.Notes = append(last.Notes, LadoKnowledgeGardenReportNoteResponse{
				Note: n.Note, Action: string(n.Action), Into: n.Into, Reason: n.Reason, At: optionalTime(n.At),
			})
		}
		resp.LastReport = &last
	}
	return resp
}
