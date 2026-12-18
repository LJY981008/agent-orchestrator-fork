package controllers

// LADO fork: the routine list of LADO execution workers (issue #196). A
// project's settings turn automatic approval of routine commands off or on
// and list the commands the developer added (domain.LadoRoutineSettings); the
// auto-approval records list what LADO allowed without asking.
//
// A change is made against the sha256 of the settings it read (409 when they
// changed since). Only a change that widens what runs without a question,
// turning the list on or adding a command (LadoRoutineSettings.Widens), needs
// the desktop app's presence proof (project.routine_settings on
// "project=<id>;sha256=<new settings>"); turning it off or removing commands
// needs none, as an automation's access does (#135). A worker gets the new
// settings at its next start or resume.
//
// There is no service: the routes read and write the store directly, as the
// settings and the records are a project's rows and nothing else.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// LadoRoutineStore keeps the routine settings and the auto-approval records
// (*store.Store).
//
// GetLadoRoutineSettings returns the default (the list on, no extra
// commands) for a project that never changed them. PutLadoRoutineSettings
// stores next only while the stored settings still hash to expectedSHA256,
// else it returns domain.ErrLadoRoutineSettingsChanged. ListLadoAutoApprovals
// lists a project's records newest first, only sessionID's when it is not
// empty. UseLadoPresenceProof records a proof's nonce once
// (domain.ErrLadoPresenceReplayed the second time); AppendLadoAuditEvent
// writes the change's audit event.
type LadoRoutineStore interface {
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
	GetLadoRoutineSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoRoutineSettings, error)
	PutLadoRoutineSettings(ctx context.Context, projectID domain.ProjectID, next domain.LadoRoutineSettings, expectedSHA256 string) error
	ListLadoAutoApprovals(ctx context.Context, projectID domain.ProjectID, sessionID domain.SessionID, limit int) ([]domain.LadoAutoApproval, error)
	UseLadoPresenceProof(ctx context.Context, proof domain.LadoPresenceProof) error
	AppendLadoAuditEvent(ctx context.Context, ev domain.LadoAuditEvent) (domain.LadoAuditEvent, error)
}

// LadoRoutineController serves the routine settings and auto-approval routes.
type LadoRoutineController struct {
	// Store keeps the settings and records; nil answers 501.
	Store LadoRoutineStore
	// Presence checks the proof of a widening change; nil refuses it with
	// 403 LADO_PRESENCE_UNAVAILABLE.
	Presence LadoPresence
	// Now is the clock of the audit event; nil is time.Now.
	Now func() time.Time
	// Log records failures; nil discards them.
	Log *slog.Logger
}

// Error codes of the routine routes.
const (
	// CodeLadoRoutineSettingsInvalid is 400: the extra commands do not pass
	// domain.LadoRoutineSettings.Validate, or a field is missing.
	CodeLadoRoutineSettingsInvalid = "LADO_ROUTINE_SETTINGS_INVALID"
	// CodeLadoRoutineSettingsChanged is 409: the settings changed since the
	// base was read; details.sha256 is the current one.
	CodeLadoRoutineSettingsChanged = "LADO_ROUTINE_SETTINGS_CHANGED"
	// CodeLadoRoutineReadFailed is 500: the settings or records could not be
	// read.
	CodeLadoRoutineReadFailed = "LADO_ROUTINE_READ_FAILED"
	// CodeLadoRoutineSaveFailed is 500: the settings could not be saved.
	CodeLadoRoutineSaveFailed = "LADO_ROUTINE_SAVE_FAILED"
)

const (
	ladoRoutineSettingsPath = "/api/v1/lado/projects/{projectId}/routine"
	ladoAutoApprovalsPath   = "/api/v1/lado/projects/{projectId}/auto-approvals"
	// LadoAutoApprovalsDefaultLimit is how many records the list returns when
	// the request names no limit.
	LadoAutoApprovalsDefaultLimit = 100
	// LadoAutoApprovalsMaxLimit is the largest limit the list takes.
	LadoAutoApprovalsMaxLimit = 500
	// maxLadoRoutineBody fits 20 extra commands of 512 characters each,
	// escaped, with the base.
	maxLadoRoutineBody = 32 << 10
	// ladoRoutineAuditSubjectKind is the audit subject kind of a settings
	// change; the subject id is the project id.
	ladoRoutineAuditSubjectKind = "project"
)

// LadoRoutineSettingsResponse is a project's routine settings.
type LadoRoutineSettingsResponse struct {
	ProjectID string `json:"projectId"`
	// Disabled turns automatic approval off for the project's workers.
	Disabled bool `json:"disabled"`
	// ExtraCommands are the command prefixes the developer added.
	ExtraCommands []string `json:"extraCommands"`
	// Sha256 is the hex sha256 of the settings, the base a change is made
	// against.
	Sha256 string `json:"sha256"`
	// MaxExtraCommands is how many commands the developer may add.
	MaxExtraCommands int `json:"maxExtraCommands"`
}

// UpdateLadoRoutineSettingsRequest replaces a project's routine settings. A
// change that turns the list on or adds a command needs the desktop app's
// presence proof for project.routine_settings on
// "project=<id>;sha256=<sha256 of the new settings>" over these exact bytes.
type UpdateLadoRoutineSettingsRequest struct {
	Disabled      *bool     `json:"disabled"`
	ExtraCommands *[]string `json:"extraCommands"`
	// BaseSha256 is the sha256 of the settings the change was made against.
	BaseSha256 string `json:"baseSha256"`
}

// LadoAutoApprovalsQuery filters the auto-approval records.
type LadoAutoApprovalsQuery struct {
	SessionID string `query:"sessionId,omitempty" description:"Only this session's records."`
	Limit     int    `query:"limit,omitempty" minimum:"1" maximum:"500" description:"At most this many, newest first; 100 when omitted."`
}

// LadoAutoApprovalBody is one request LADO allowed without asking.
type LadoAutoApprovalBody struct {
	ID        int64  `json:"id"`
	ProjectID string `json:"projectId"`
	SessionID string `json:"sessionId"`
	Harness   string `json:"harness"`
	// Category is the part of the routine list the request matched: ao_self,
	// read, build_test, artifact_write or extra.
	Category string `json:"category"`
	// Command is the command, or the tool and its path for a tool call, cut
	// to 2048 bytes.
	Command   string    `json:"command"`
	Cwd       string    `json:"cwd"`
	CreatedAt time.Time `json:"createdAt"`
}

// LadoAutoApprovalsResponse lists auto-approval records, newest first.
type LadoAutoApprovalsResponse struct {
	Items []LadoAutoApprovalBody `json:"items"`
}

// Register mounts the routes.
func (c *LadoRoutineController) Register(r chi.Router) {
	r.Get("/lado/projects/{projectId}/routine", c.getSettings)
	r.Put("/lado/projects/{projectId}/routine", c.putSettings)
	r.Get("/lado/projects/{projectId}/auto-approvals", c.listAutoApprovals)
}

func (c *LadoRoutineController) getSettings(w http.ResponseWriter, r *http.Request) {
	if c.Store == nil {
		apispec.NotImplemented(w, r, "GET", ladoRoutineSettingsPath)
		return
	}
	project := ladoProjectID(r)
	if err := c.knownProject(r.Context(), project); err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	settings, err := c.Store.GetLadoRoutineSettings(r.Context(), project)
	if err != nil {
		envelope.WriteError(w, r, c.readFailed("read a project's routine settings", project, err))
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoRoutineSettingsResponse(project, settings))
}

func (c *LadoRoutineController) putSettings(w http.ResponseWriter, r *http.Request) {
	if c.Store == nil {
		apispec.NotImplemented(w, r, "PUT", ladoRoutineSettingsPath)
		return
	}
	// A widening change needs a presence proof over these exact bytes.
	body, ok := readLadoPresenceBody(w, r, maxLadoRoutineBody)
	if !ok {
		return
	}
	var req UpdateLadoRoutineSettingsRequest
	if !decodeLadoBytes(w, r, body, &req) {
		return
	}
	if req.Disabled == nil || req.ExtraCommands == nil {
		envelope.WriteError(w, r, apierr.Invalid(CodeLadoRoutineSettingsInvalid,
			"Send the whole settings: disabled and extraCommands.", nil))
		return
	}
	ctx := r.Context()
	project := ladoProjectID(r)
	if err := c.knownProject(ctx, project); err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	next := domain.LadoRoutineSettings{Disabled: *req.Disabled, ExtraCommands: trimLadoRoutineCommands(*req.ExtraCommands)}
	if problems := next.Validate(); len(problems) > 0 {
		envelope.WriteError(w, r, apierr.Invalid(CodeLadoRoutineSettingsInvalid,
			"The routine settings' extra commands are not valid.", map[string]any{"problems": problems}))
		return
	}
	current, err := c.Store.GetLadoRoutineSettings(ctx, project)
	if err != nil {
		envelope.WriteError(w, r, c.readFailed("read a project's routine settings", project, err))
		return
	}
	currentSHA := current.SHA256()
	if !strings.EqualFold(strings.TrimSpace(req.BaseSha256), currentSHA) {
		envelope.WriteError(w, r, ladoRoutineSettingsChanged(currentSHA))
		return
	}
	nextSHA := next.SHA256()
	if nextSHA == currentSHA {
		envelope.WriteJSON(w, http.StatusOK, ladoRoutineSettingsResponse(project, current))
		return
	}

	var proof *domain.LadoPresenceProof
	if next.Widens(current) {
		used, err := c.usePresence(r, body, project, next)
		if err != nil {
			envelope.WriteError(w, r, err)
			return
		}
		proof = &used
	}
	switch err := c.Store.PutLadoRoutineSettings(ctx, project, next, currentSHA); {
	case errors.Is(err, domain.ErrLadoRoutineSettingsChanged):
		latest, readErr := c.Store.GetLadoRoutineSettings(ctx, project)
		if readErr != nil {
			envelope.WriteError(w, r, ladoRoutineSettingsChanged(""))
			return
		}
		envelope.WriteError(w, r, ladoRoutineSettingsChanged(latest.SHA256()))
		return
	case err != nil:
		c.log().Error("LADO could not save a project's routine settings", "project", project, "err", err)
		envelope.WriteError(w, r, apierr.Internal(CodeLadoRoutineSaveFailed, "Failed to save the project's routine settings"))
		return
	}
	c.audit(ctx, project, current, next, currentSHA, nextSHA, proof)
	envelope.WriteJSON(w, http.StatusOK, ladoRoutineSettingsResponse(project, next))
}

func (c *LadoRoutineController) listAutoApprovals(w http.ResponseWriter, r *http.Request) {
	if c.Store == nil {
		apispec.NotImplemented(w, r, "GET", ladoAutoApprovalsPath)
		return
	}
	limit := LadoAutoApprovalsDefaultLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > LadoAutoApprovalsMaxLimit {
			envelope.WriteError(w, r, apierr.Invalid("INVALID_LIMIT", "limit must be between 1 and 500", map[string]any{"limit": raw}))
			return
		}
		limit = parsed
	}
	project := ladoProjectID(r)
	if err := c.knownProject(r.Context(), project); err != nil {
		envelope.WriteError(w, r, err)
		return
	}
	sessionID := domain.SessionID(strings.TrimSpace(r.URL.Query().Get("sessionId")))
	records, err := c.Store.ListLadoAutoApprovals(r.Context(), project, sessionID, limit)
	if err != nil {
		envelope.WriteError(w, r, c.readFailed("read a project's auto-approval records", project, err))
		return
	}
	items := make([]LadoAutoApprovalBody, len(records))
	for i, record := range records {
		items[i] = LadoAutoApprovalBody{
			ID: record.ID, ProjectID: string(record.ProjectID), SessionID: string(record.SessionID),
			Harness: string(record.Harness), Category: string(record.Category),
			Command: record.Command, Cwd: record.Cwd, CreatedAt: record.CreatedAt.UTC(),
		}
	}
	envelope.WriteJSON(w, http.StatusOK, LadoAutoApprovalsResponse{Items: items})
}

// knownProject answers 404 PROJECT_NOT_FOUND for a project AO does not know.
func (c *LadoRoutineController) knownProject(ctx context.Context, project domain.ProjectID) error {
	_, ok, err := c.Store.GetProject(ctx, string(project))
	if err != nil {
		return c.readFailed("read a project", project, err)
	}
	if !ok {
		return apierr.NotFound("PROJECT_NOT_FOUND", "Unknown project")
	}
	return nil
}

// usePresence checks the proof of a widening change and records its nonce.
func (c *LadoRoutineController) usePresence(r *http.Request, body []byte, project domain.ProjectID, next domain.LadoRoutineSettings) (domain.LadoPresenceProof, error) {
	if c.Presence == nil {
		return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_UNAVAILABLE",
			"Turning automatic approval on or adding a command needs the AO desktop app.")
	}
	action, subject := domain.LadoPresenceRoutineSettings, domain.LadoRoutineSettingsSubject(project, next)
	proof, err := c.Presence.Verify(r.Header.Get(ladopresence.Header), r.Method, r.URL.EscapedPath(), body, action, subject)
	if err != nil {
		return domain.LadoPresenceProof{}, err
	}
	if proof.Action != action || proof.SubjectID != subject {
		return domain.LadoPresenceProof{}, apierr.Forbidden("LADO_PRESENCE_REQUIRED",
			"Turn automatic approval on or add a command in the AO desktop app. It asks you to confirm, then sends the change itself.")
	}
	if proof.UsedAt.IsZero() {
		proof.UsedAt = c.now()
	}
	switch err := c.Store.UseLadoPresenceProof(r.Context(), proof); {
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return domain.LadoPresenceProof{}, ladopresence.Replayed()
	case err != nil:
		c.log().Error("LADO could not record a presence proof", "project", project, "err", err)
		return domain.LadoPresenceProof{}, apierr.Internal(CodeLadoRoutineSaveFailed, "Failed to save the project's routine settings")
	}
	return proof, nil
}

// audit writes the change's audit event. The change is already stored, so a
// failure is logged and the change still answers 200.
func (c *LadoRoutineController) audit(ctx context.Context, project domain.ProjectID, from, to domain.LadoRoutineSettings,
	fromSHA, toSHA string, proof *domain.LadoPresenceProof,
) {
	actor := "human"
	fields := map[string]any{
		"from":   from.Normalized(),
		"to":     to.Normalized(),
		"base":   fromSHA,
		"sha256": toSHA,
		"widens": proof != nil,
	}
	if proof != nil {
		fields["proof"] = proof.Nonce
		fields["dev"] = proof.Dev
		if proof.Dev {
			actor = "human:dev-presence"
		}
	}
	// Only settings, strings and bools: Marshal cannot fail.
	payload, _ := json.Marshal(fields)
	if _, err := c.Store.AppendLadoAuditEvent(ctx, domain.LadoAuditEvent{
		At: c.now(), Actor: actor, Action: domain.LadoAuditRoutineSettingsChanged,
		SubjectKind: ladoRoutineAuditSubjectKind, SubjectID: string(project), Payload: payload,
	}); err != nil {
		c.log().Error("LADO could not audit a routine settings change", "project", project, "err", err)
	}
}

func (c *LadoRoutineController) readFailed(what string, project domain.ProjectID, err error) error {
	c.log().Error("LADO could not "+what, "project", project, "err", err)
	return apierr.Internal(CodeLadoRoutineReadFailed, "Failed to "+what)
}

func (c *LadoRoutineController) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}

func (c *LadoRoutineController) log() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.New(slog.DiscardHandler)
}

func ladoRoutineSettingsChanged(currentSHA string) error {
	return apierr.Conflict(CodeLadoRoutineSettingsChanged,
		"The project's routine settings changed since they were read. Read them again and redo the change.",
		map[string]any{"sha256": currentSHA})
}

// trimLadoRoutineCommands trims each command; Validate refuses an empty one.
func trimLadoRoutineCommands(commands []string) []string {
	out := make([]string, len(commands))
	for i, command := range commands {
		out[i] = strings.TrimSpace(command)
	}
	return out
}

func ladoRoutineSettingsResponse(project domain.ProjectID, settings domain.LadoRoutineSettings) LadoRoutineSettingsResponse {
	settings = settings.Normalized()
	return LadoRoutineSettingsResponse{
		ProjectID:        string(project),
		Disabled:         settings.Disabled,
		ExtraCommands:    settings.ExtraCommands,
		Sha256:           settings.SHA256(),
		MaxExtraCommands: domain.LadoRoutineMaxExtraCommands,
	}
}
