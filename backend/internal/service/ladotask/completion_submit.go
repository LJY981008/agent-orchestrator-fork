package ladotask

// LADO fork: what comes into a completion check from outside the judge loop
// (issue #122): a judge's verdict, the developer's acceptance of a session's
// work, the completion settings and the developer's rating of a verdict.
//
// A verdict is taken only from the judging check's own judge session, read
// against the check's conditions and recorded whatever it says, and the
// judge's session stops then. An observe check only records it. An enforce
// check of a run that is no longer enforced records it and the release. An
// enforced incomplete verdict escalates to a human after
// domain.LadoCompletionSameReasonLimit verdicts of the same missing
// conditions or the settings' MaxChecks verdicts in the window, with the
// completion_escalated alert; otherwise the worker hears, from the daemon,
// what is missing and that it should fix it, commit and report done again.
//
// Accepting a session's work and changing the settings weaken the gate, so
// both need the desktop app's presence proof (completion.accept,
// completion.settings), used once. A rating feeds the observation stats
// only; it needs no proof, but a request an agent session makes is refused.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// Error codes of the completion routes.
const (
	CodeCompletionCheckNotFound    = "LADO_COMPLETION_CHECK_NOT_FOUND"
	CodeCompletionSubmitRefused    = "LADO_COMPLETION_SUBMIT_REFUSED"
	CodeCompletionVerdictInvalid   = "LADO_COMPLETION_VERDICT_INVALID"
	CodeCompletionAcceptRefused    = "LADO_COMPLETION_ACCEPT_REFUSED"
	CodeCompletionSettingsInvalid  = "LADO_COMPLETION_SETTINGS_INVALID"
	CodeCompletionRatingRefused    = "LADO_COMPLETION_RATING_REFUSED"
	CodeCompletionRatingInvalid    = "LADO_COMPLETION_RATING_INVALID"
	CodeCompletionPresenceRequired = "LADO_PRESENCE_REQUIRED"
	// CodeCompletionUnavailable: the store keeps no completion checks.
	CodeCompletionUnavailable = "LADO_COMPLETION_UNAVAILABLE"
	// CodeCompletionLoadFailed and CodeCompletionSaveFailed are the 500s of
	// a read or write that failed.
	CodeCompletionLoadFailed = "LADO_COMPLETION_LOAD_FAILED"
	CodeCompletionSaveFailed = "LADO_COMPLETION_SAVE_FAILED"
)

// PresenceCheck verifies the desktop app's proof for action on subject; the
// controller makes it from the request.
type PresenceCheck func(action, subject string) (domain.LadoPresenceProof, error)

// completionReady returns the completion store, or the error a route
// answers without one.
func (s *Service) completionReady() (CompletionStore, error) {
	store, ok := s.completionStore()
	if !ok {
		return nil, apierr.NotImplemented(CodeCompletionUnavailable, "LADO keeps no completion checks here")
	}
	return store, nil
}

// SubmitCompletionVerdict takes a judge's verdict on a check: content is
// the verdict JSON the judge piped in, and sessionID the session that sent
// it, which must be the check's judge. It records the verdict, does what the
// check's mode says, stops the judge's session and returns the check as
// recorded. A verdict LADO cannot read is refused with
// LADO_COMPLETION_VERDICT_INVALID and the judge may send it again.
func (s *Service) SubmitCompletionVerdict(ctx context.Context, id domain.LadoCompletionCheckID, sessionID domain.SessionID, content string) (domain.LadoCompletionCheck, error) {
	store, err := s.completionReady()
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	s.completionMu.Lock()
	defer s.completionMu.Unlock()
	check, err := s.completionCheck(ctx, store, id)
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	if err := s.judgeOf(ctx, store, &check, sessionID); err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	verdict, err := domain.ParseLadoCompletionVerdict([]byte(content), check.Conditions)
	if err != nil {
		return domain.LadoCompletionCheck{}, apierr.Invalid(CodeCompletionVerdictInvalid, err.Error(), map[string]any{"checkId": string(check.ID)})
	}
	settings, err := store.LadoCompletionSettings(ctx)
	if err != nil {
		return domain.LadoCompletionCheck{}, s.completionInternal("read the completion settings", err, CodeCompletionLoadFailed)
	}
	outcome, err := s.completionOutcome(ctx, store, settings, check)
	if err != nil {
		return domain.LadoCompletionCheck{}, s.completionInternal("read a completion check's session", err, CodeCompletionLoadFailed)
	}
	now := s.deps.Clock().UTC()
	judged := check
	judged.Result, judged.Summary, judged.Missing, judged.JudgedAt = verdict.Result, verdict.Summary, verdict.Missing, now
	state, escalation := domain.LadoCompletionComplete, domain.LadoCompletionEscalation("")
	feedback := false
	if verdict.Result == domain.LadoCompletionResultIncomplete {
		state = domain.LadoCompletionIncomplete
		if outcome.enforced && !outcome.accepted && newestCheck(outcome.checks, check.ID) {
			escalation = domain.LadoCompletionEscalationOf(withCheck(outcome.checks, judged, state), settings.MaxChecks)
			if escalation != "" {
				state = domain.LadoCompletionEscalated
			} else {
				feedback = true
			}
		}
	}
	audit := []domain.LadoAuditEvent{completionEvent(now, "lado", domain.LadoCompletionAuditVerdict, check, map[string]any{
		"session": sessionID, "result": verdict.Result, "missing": judged.MissingIDs(), "state": state, "mode": check.Mode,
	})}
	if escalation != "" {
		audit = append(audit, completionEvent(now, "lado", domain.LadoCompletionAuditEscalated, check, map[string]any{"escalation": escalation}))
	}
	if outcome.released {
		audit = append(audit, completionEvent(now, "lado", domain.LadoCompletionAuditReleased, check, nil))
	}
	ok, err := store.RecordLadoCompletionVerdict(ctx, check.ID, verdict, state, escalation, now, audit...)
	if err != nil {
		return domain.LadoCompletionCheck{}, s.completionInternal("record a completion verdict", err, CodeCompletionSaveFailed)
	}
	if !ok {
		return domain.LadoCompletionCheck{}, completionRefused(check.ID, "the check is no longer judging")
	}
	s.stopSession(ctx, sessionID)
	s.forgetJudge(check.ID)
	s.deps.Log.Info("LADO took a completion verdict", "check", check.ID, "result", verdict.Result, "state", state)
	switch {
	case escalation != "":
		s.raiseCompletionAlert(ctx, store, judged, escalation, now)
	case feedback:
		s.sendCompletionFeedback(ctx, judged, now)
	}
	recorded, found, err := store.LadoCompletionCheck(ctx, check.ID)
	if err != nil || !found {
		return judged, nil
	}
	return recorded, nil
}

// judgeOf checks that sessionID is the judge of check's current attempt.
// A judge whose session LADO had not recorded yet, as after a lost spawn
// reply, is recorded now.
func (s *Service) judgeOf(ctx context.Context, store CompletionStore, check *domain.LadoCompletionCheck, sessionID domain.SessionID) error {
	switch {
	case sessionID == "":
		return completionRefused(check.ID, "the verdict names no session")
	case check.State != domain.LadoCompletionJudging:
		return completionRefused(check.ID, "the check is not waiting for a verdict")
	case check.JudgeSessionID == sessionID:
		return nil
	case check.JudgeSessionID != "" || s.deps.PlanSessions == nil:
		return completionRefused(check.ID, "only the check's judge submits its verdict")
	}
	reqID := domain.LadoJudgeClientRequestID(check.ID, check.Attempts)
	rec, found, err := s.deps.PlanSessions.SessionByClientRequest(ctx, reqID)
	if err != nil {
		return s.completionInternal("read a completion judge's session", err, CodeCompletionLoadFailed)
	}
	if !found || rec.ID != sessionID || !rec.ClientRequestCommitted || rec.ClientRequestHash != domain.LadoCompletionJudgeHash(reqID) {
		return completionRefused(check.ID, "only the check's judge submits its verdict")
	}
	if _, err := store.RecordLadoCompletionJudgeSession(ctx, check.ID, check.Attempts, sessionID); err != nil {
		return s.completionInternal("record a completion judge's session", err, CodeCompletionSaveFailed)
	}
	check.JudgeSessionID = sessionID
	return nil
}

func completionRefused(id domain.LadoCompletionCheckID, why string) error {
	return apierr.Conflict(CodeCompletionSubmitRefused, "LADO refused the verdict: "+why+".", map[string]any{"checkId": string(id)})
}

// newestCheck reports whether id is the session's newest check: a verdict on
// an older one, judged after the worker reported done again, sends nothing
// back and escalates nothing.
func newestCheck(checks []domain.LadoCompletionCheck, id domain.LadoCompletionCheckID) bool {
	var newest domain.LadoCompletionCheck
	for i, c := range checks {
		if i == 0 || c.CreatedAt.After(newest.CreatedAt) || (c.CreatedAt.Equal(newest.CreatedAt) && c.ID > newest.ID) {
			newest = c
		}
	}
	return newest.ID == id
}

// withCheck returns checks with the check judged in place of its stored
// self, in state.
func withCheck(checks []domain.LadoCompletionCheck, judged domain.LadoCompletionCheck, state domain.LadoCompletionState) []domain.LadoCompletionCheck {
	judged.State = state
	out := make([]domain.LadoCompletionCheck, 0, len(checks)+1)
	replaced := false
	for _, c := range checks {
		if c.ID == judged.ID {
			c, replaced = judged, true
		}
		out = append(out, c)
	}
	if !replaced {
		out = append(out, judged)
	}
	return out
}

// sendCompletionFeedback sends the worker what its enforced check found
// missing, as the daemon, and records it.
func (s *Service) sendCompletionFeedback(ctx context.Context, check domain.LadoCompletionCheck, now time.Time) {
	if s.deps.PlanSessions == nil {
		return
	}
	if err := s.deps.PlanSessions.Send(ctx, check.ExecutionSessionID, completionFeedback(check)); err != nil {
		s.deps.Log.Warn("LADO could not send a worker what its completion check found missing", "check", check.ID, "session", check.ExecutionSessionID, "err", err)
		return
	}
	event := completionEvent(now, "lado", domain.LadoCompletionAuditFeedbackSent, check, map[string]any{
		"session": check.ExecutionSessionID, "missing": check.MissingIDs(),
	})
	if _, err := s.deps.Store.AppendLadoAuditEvent(context.WithoutCancel(ctx), event); err != nil {
		s.deps.Log.Warn("LADO could not record a completion feedback", "check", check.ID, "err", err)
	}
}

// completionFeedback is the message an enforced incomplete verdict sends the
// worker: each missing condition with its text and why, and what to do.
func completionFeedback(check domain.LadoCompletionCheck) string {
	var b strings.Builder
	fmt.Fprintf(&b, "LADO's completion check %s judged your done report incomplete: a separate model read the head you reported done at and found these plan conditions not met.\n\n", check.ID)
	for _, m := range check.Missing {
		text := ""
		for _, c := range check.Conditions {
			if c.ID == m.ID {
				text = oneLine(c.Text)
			}
		}
		fmt.Fprintf(&b, "- %s: %s\n  Why: %s\n", m.ID, text, oneLine(m.Reason))
	}
	b.WriteString("\nFinish these conditions, commit every change, then report done again with `ao report --done`, naming in the note the evidence for each condition id. " +
		"LADO judges the new head again. If a condition cannot be met as written, say why in the done note.\n")
	return b.String()
}

// AcceptCompletionCheck accepts the work of an enforce check's session that
// did not pass: an escalated or incomplete enforce check becomes accepted,
// and the gate lets the session through from then on. It needs the desktop
// app's proof for completion.accept on the check id.
func (s *Service) AcceptCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID, presence PresenceCheck) (domain.LadoCompletionCheck, error) {
	store, err := s.completionReady()
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	check, err := s.completionCheck(ctx, store, id)
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	if check.Mode != domain.LadoCompletionEnforce || (check.State != domain.LadoCompletionEscalated && check.State != domain.LadoCompletionIncomplete) {
		return domain.LadoCompletionCheck{}, apierr.Conflict(CodeCompletionAcceptRefused,
			"Only an escalated or incomplete enforce check can be accepted.", map[string]any{"checkId": string(id), "state": string(check.State), "mode": string(check.Mode)})
	}
	proof, err := s.completionPresence(ctx, store, presence, domain.LadoPresenceCompletionAccept, string(id),
		"Accept a session's work in the AO desktop app. It asks you to confirm, then sends the acceptance itself.")
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	now := s.deps.Clock().UTC()
	event := completionEvent(now, presenceActor(proof), domain.LadoCompletionAuditAccepted, check, map[string]any{
		"from": check.State, "escalation": check.Escalation, "proof": proof.Nonce, "dev": proof.Dev,
	})
	ok, err := store.SetLadoCompletionCheckState(ctx, id, check.State, domain.LadoCompletionAccepted, check.Escalation, time.Time{}, event)
	if err != nil {
		return domain.LadoCompletionCheck{}, s.completionInternal("accept a completion check", err, CodeCompletionSaveFailed)
	}
	if !ok {
		return domain.LadoCompletionCheck{}, apierr.Conflict(CodeCompletionAcceptRefused, "The check changed meanwhile. Look at it again, then accept it.", map[string]any{"checkId": string(id)})
	}
	s.deps.Log.Info("LADO accepted a session's work over its completion check", "check", id, "session", check.ExecutionSessionID)
	return s.completionCheck(ctx, store, id)
}

// SetCompletionSettings stores the completion settings and returns them as
// stored: ModeSince moves to now when the mode changes. Every change needs
// the desktop app's proof for completion.settings on the new settings
// (domain.LadoCompletionSettingsSubject); the same settings as stored change
// nothing and need none.
func (s *Service) SetCompletionSettings(ctx context.Context, next domain.LadoCompletionSettings, presence PresenceCheck) (domain.LadoCompletionSettings, error) {
	store, err := s.completionReady()
	if err != nil {
		return domain.LadoCompletionSettings{}, err
	}
	if err := next.Validate(); err != nil {
		return domain.LadoCompletionSettings{}, apierr.Invalid(CodeCompletionSettingsInvalid, err.Error(), map[string]any{
			"mode": string(next.Mode), "maxChecks": next.MaxChecks,
			"min": domain.LadoCompletionMaxChecksMin, "max": domain.LadoCompletionMaxChecksMax,
		})
	}
	current, err := store.LadoCompletionSettings(ctx)
	if err != nil {
		return domain.LadoCompletionSettings{}, s.completionInternal("read the completion settings", err, CodeCompletionLoadFailed)
	}
	if current.Mode == next.Mode && current.Parts == next.Parts && current.MaxChecks == next.MaxChecks {
		return current, nil
	}
	proof, err := s.completionPresence(ctx, store, presence, domain.LadoPresenceCompletionSettings, domain.LadoCompletionSettingsSubject(next),
		"Change the completion check settings in the AO desktop app. It asks you to confirm, then sends the change itself.")
	if err != nil {
		return domain.LadoCompletionSettings{}, err
	}
	now := s.deps.Clock().UTC()
	payload, _ := json.Marshal(map[string]any{
		"from":  map[string]any{"mode": current.Mode, "parts": current.Parts, "maxChecks": current.MaxChecks},
		"to":    map[string]any{"mode": next.Mode, "parts": next.Parts, "maxChecks": next.MaxChecks},
		"proof": proof.Nonce, "dev": proof.Dev,
	})
	stored, err := store.SetLadoCompletionSettings(ctx, next, now, domain.LadoAuditEvent{
		At: now, Actor: presenceActor(proof), Action: domain.LadoCompletionAuditSettingsChanged,
		SubjectKind: domain.LadoCompletionAuditSettingsSubject, SubjectID: "1", Payload: payload,
	})
	if err != nil {
		return domain.LadoCompletionSettings{}, s.completionInternal("save the completion settings", err, CodeCompletionSaveFailed)
	}
	s.deps.Log.Info("LADO changed the completion settings", "mode", stored.Mode, "parts", stored.Parts, "maxChecks", stored.MaxChecks)
	return stored, nil
}

// RateCompletionCheck records the developer's rating of a judged check, for
// the observation stats. A request an agent session or an agent token makes
// is refused: the rating is the developer's.
func (s *Service) RateCompletionCheck(ctx context.Context, id domain.LadoCompletionCheckID, rating domain.LadoCompletionRating) (domain.LadoCompletionCheck, error) {
	store, err := s.completionReady()
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	if agentRequest(ctx) {
		return domain.LadoCompletionCheck{}, apierr.Forbidden(CodeCompletionRatingRefused, "Rate a completion verdict in the AO app; an agent session cannot rate one.")
	}
	if !rating.Valid() {
		return domain.LadoCompletionCheck{}, apierr.Invalid(CodeCompletionRatingInvalid, "The rating is agree or disagree.", map[string]any{"rating": string(rating)})
	}
	check, err := s.completionCheck(ctx, store, id)
	if err != nil {
		return domain.LadoCompletionCheck{}, err
	}
	now := s.deps.Clock().UTC()
	ok, err := store.RateLadoCompletionCheck(ctx, id, rating, now, completionEvent(now, "human", domain.LadoCompletionAuditRated, check, map[string]any{
		"rating": rating, "result": check.Result,
	}))
	if err != nil {
		return domain.LadoCompletionCheck{}, s.completionInternal("rate a completion check", err, CodeCompletionSaveFailed)
	}
	if !ok {
		return domain.LadoCompletionCheck{}, apierr.Conflict(CodeCompletionRatingRefused, "Only a judged check can be rated.", map[string]any{"checkId": string(id)})
	}
	return s.completionCheck(ctx, store, id)
}

// agentRequest reports whether the request comes from an agent: a session's
// CLI or MCP server (the caller header) or an agent token.
func agentRequest(ctx context.Context) bool {
	if caller.From(ctx) != "" {
		return true
	}
	switch access.CallerFrom(ctx).Kind {
	case access.CallerSession, access.CallerToken:
		return true
	}
	return false
}

// CompletionChecks returns a task's checks in the order they started.
func (s *Service) CompletionChecks(ctx context.Context, taskID domain.LadoTaskID) ([]domain.LadoCompletionCheck, error) {
	store, err := s.completionReady()
	if err != nil {
		return nil, err
	}
	if _, found, err := s.deps.Store.LadoTask(ctx, taskID); err != nil {
		return nil, s.completionInternal("read a task", err, CodeCompletionLoadFailed)
	} else if !found {
		return nil, apierr.NotFound("LADO_TASK_NOT_FOUND", "Unknown task")
	}
	checks, err := store.LadoCompletionChecksByTask(ctx, taskID)
	if err != nil {
		return nil, s.completionInternal("list a task's completion checks", err, CodeCompletionLoadFailed)
	}
	return checks, nil
}

// CompletionSettings returns the completion settings.
func (s *Service) CompletionSettings(ctx context.Context) (domain.LadoCompletionSettings, error) {
	store, err := s.completionReady()
	if err != nil {
		return domain.LadoCompletionSettings{}, err
	}
	settings, err := store.LadoCompletionSettings(ctx)
	if err != nil {
		return domain.LadoCompletionSettings{}, s.completionInternal("read the completion settings", err, CodeCompletionLoadFailed)
	}
	return settings, nil
}

// completionCheck reads a check; 404 when there is none.
func (s *Service) completionCheck(ctx context.Context, store CompletionStore, id domain.LadoCompletionCheckID) (domain.LadoCompletionCheck, error) {
	if !id.Valid() {
		return domain.LadoCompletionCheck{}, apierr.NotFound(CodeCompletionCheckNotFound, "Unknown completion check")
	}
	check, found, err := store.LadoCompletionCheck(ctx, id)
	if err != nil {
		return domain.LadoCompletionCheck{}, s.completionInternal("read a completion check", err, CodeCompletionLoadFailed)
	}
	if !found {
		return domain.LadoCompletionCheck{}, apierr.NotFound(CodeCompletionCheckNotFound, "Unknown completion check")
	}
	return check, nil
}

// completionPresence asks for the desktop app's proof for action on subject
// and uses it once: none is 403 LADO_PRESENCE_REQUIRED, one used before 403
// LADO_PRESENCE_REPLAYED.
func (s *Service) completionPresence(ctx context.Context, store CompletionStore, presence PresenceCheck, action, subject, reason string) (domain.LadoPresenceProof, error) {
	if presence == nil {
		return domain.LadoPresenceProof{}, apierr.Forbidden(CodeCompletionPresenceRequired, reason)
	}
	proof, err := presence(action, subject)
	if err != nil {
		return domain.LadoPresenceProof{}, err
	}
	if proof.Action != action || proof.SubjectID != subject {
		return domain.LadoPresenceProof{}, apierr.Forbidden(CodeCompletionPresenceRequired, reason)
	}
	if proof.UsedAt.IsZero() {
		proof.UsedAt = s.deps.Clock().UTC()
	}
	switch err := store.UseLadoPresenceProof(ctx, proof); {
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return domain.LadoPresenceProof{}, ladopresence.Replayed()
	case err != nil:
		return domain.LadoPresenceProof{}, s.completionInternal("record a presence proof", err, CodeCompletionSaveFailed)
	}
	return proof, nil
}

// completionInternal logs err and returns the route's 500.
func (s *Service) completionInternal(what string, err error, code string) error {
	s.deps.Log.Error("LADO could not "+what, "err", err)
	return apierr.Internal(code, "Failed to "+what)
}
