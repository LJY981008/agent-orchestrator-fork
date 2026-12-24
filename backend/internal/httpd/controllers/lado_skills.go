package controllers

// LADO fork: whether LADO workers read the skills their plan named, and the
// skill notes they report ("스킬 갱신 필요", issue #236).
//
// The skill use of an execution covers every session of its plan approval,
// so the integration session's approval screen shows its parts' skills too.
// A project's open notes wait for the developer: one is dismissed, or all of
// them go into one upkeep task, a plain LADO task with no approved plan. Only
// one upkeep task is open at a time.
//
// The routes are a thin layer over LadoSkillService (service/ladoskill): it
// reads the store and the plans, and makes the upkeep task.

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apispec"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
)

// LadoSkillService serves the skill-use and skill-note routes.
//
// SkillUse lists the skill use of every session of the plan approval session
// runs under. SkillNotes lists a project's open update and candidate notes,
// how many still wait for their PR, and the open upkeep task. DismissSkillNote
// dismisses an open note of the project: domain.ErrLadoSkillNoteNotFound when
// the project has no such open note. CreateSkillUpkeep makes one upkeep task
// of the open notes of the project's repository repo ("" for a
// single-repository project) and assigns them to it:
// domain.ErrLadoSkillUpkeepOpen while one is open, domain.ErrLadoSkillNotesEmpty
// when there is no open note, ladoskill.ErrRepoRequired when a workspace's
// request names no repository. Any other error is a failure of the store; an
// *apierr.Error is written as it is.
type LadoSkillService interface {
	SkillUse(ctx context.Context, session domain.SessionID) (domain.LadoSkillUseView, error)
	SkillNotes(ctx context.Context, project domain.ProjectID) (domain.LadoSkillNotesView, error)
	DismissSkillNote(ctx context.Context, project domain.ProjectID, id domain.LadoSkillNoteID) error
	CreateSkillUpkeep(ctx context.Context, project domain.ProjectID, repo string) (domain.LadoSkillUpkeepResult, error)
}

// LadoSkillsController serves the skill-use and skill-note routes.
type LadoSkillsController struct {
	// Service reads the skill use and the notes; nil answers 501.
	Service LadoSkillService
	// Log records failures; nil discards them.
	Log *slog.Logger
}

// Error codes of the skill routes.
const (
	// CodeLadoSkillUpkeepOpen is 409: an upkeep task is already open.
	CodeLadoSkillUpkeepOpen = "LADO_SKILL_UPKEEP_OPEN"
	// CodeLadoSkillNotesEmpty is 409: the project has no open note.
	CodeLadoSkillNotesEmpty = "LADO_SKILL_NOTES_EMPTY"
	// CodeLadoSkillNoteNotFound is 404: the project has no such open note.
	CodeLadoSkillNoteNotFound = "LADO_SKILL_NOTE_NOT_FOUND"
	// CodeLadoSkillRepoRequired is 400: a workspace's upkeep request names no
	// repository (#239).
	CodeLadoSkillRepoRequired = "LADO_SKILL_REPO_REQUIRED"
)

// ladoSkillUpkeepMaxBody bounds the upkeep request's body, a folder name.
const ladoSkillUpkeepMaxBody = 4 << 10

const (
	ladoSkillUsePath     = "/api/v1/lado/executions/{sessionId}/skill-use"
	ladoSkillNotesPath   = "/api/v1/lado/projects/{projectId}/skill-notes"
	ladoSkillDismissPath = "/api/v1/lado/projects/{projectId}/skill-notes/{noteId}/dismiss"
	ladoSkillUpkeepPath  = "/api/v1/lado/projects/{projectId}/skill-notes/upkeep"
)

// Register mounts the routes.
func (c *LadoSkillsController) Register(r chi.Router) {
	r.Get("/lado/executions/{sessionId}/skill-use", c.skillUse)
	r.Get("/lado/projects/{projectId}/skill-notes", c.skillNotes)
	r.Post("/lado/projects/{projectId}/skill-notes/{noteId}/dismiss", c.dismissNote)
	r.Post("/lado/projects/{projectId}/skill-notes/upkeep", c.createUpkeep)
}

func (c *LadoSkillsController) skillUse(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, "GET", ladoSkillUsePath)
		return
	}
	session := ladoSessionID(r)
	view, err := c.Service.SkillUse(r.Context(), session)
	if err != nil {
		c.writeError(w, r, "read the skill use of an execution", "session", string(session), err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSkillUseResponse(view))
}

func (c *LadoSkillsController) skillNotes(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, "GET", ladoSkillNotesPath)
		return
	}
	project := ladoProjectID(r)
	view, err := c.Service.SkillNotes(r.Context(), project)
	if err != nil {
		c.writeError(w, r, "read a project's skill notes", "project", string(project), err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, ladoSkillNotesResponse(view))
}

func (c *LadoSkillsController) dismissNote(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, "POST", ladoSkillDismissPath)
		return
	}
	project := ladoProjectID(r)
	id, err := strconv.ParseInt(chi.URLParam(r, "noteId"), 10, 64)
	if err != nil || id <= 0 {
		writeLadoSkillNoteNotFound(w, r)
		return
	}
	if err := c.Service.DismissSkillNote(r.Context(), project, domain.LadoSkillNoteID(id)); err != nil {
		c.writeError(w, r, "dismiss a skill note", "project", string(project), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (c *LadoSkillsController) createUpkeep(w http.ResponseWriter, r *http.Request) {
	if c.Service == nil {
		apispec.NotImplemented(w, r, "POST", ladoSkillUpkeepPath)
		return
	}
	project := ladoProjectID(r)
	var body LadoSkillUpkeepRequest
	if !decodeOptionalLadoBody(w, r, ladoSkillUpkeepMaxBody, &body) {
		return
	}
	result, err := c.Service.CreateSkillUpkeep(r.Context(), project, strings.TrimSpace(body.Repo))
	if err != nil {
		c.writeError(w, r, "make a skill upkeep task", "project", string(project), err)
		return
	}
	envelope.WriteJSON(w, http.StatusOK, LadoSkillUpkeepResponse{TaskID: string(result.TaskID), Items: result.Items})
}

// writeError writes the service's error: the four named ones as their
// codes, anything else as LADO_SKILL_USE_FAILED (an *apierr.Error as it is).
func (c *LadoSkillsController) writeError(w http.ResponseWriter, r *http.Request, what, key, value string, err error) {
	switch {
	case errors.Is(err, domain.ErrLadoSkillNoteNotFound):
		writeLadoSkillNoteNotFound(w, r)
	case errors.Is(err, domain.ErrLadoSkillUpkeepOpen):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", CodeLadoSkillUpkeepOpen,
			"A skill upkeep task is already open; finish or cancel it first", nil)
	case errors.Is(err, ladoskill.ErrRepoRequired):
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", CodeLadoSkillRepoRequired,
			"Choose the workspace repository whose skill notes to fix", nil)
	case errors.Is(err, domain.ErrLadoSkillNotesEmpty):
		envelope.WriteAPIError(w, r, http.StatusConflict, "conflict", CodeLadoSkillNotesEmpty,
			"There is no open skill note to fix", nil)
	default:
		if c.Log != nil {
			c.Log.Warn("LADO skill route failed", "action", what, key, value, "error", err)
		}
		envelope.WriteErrorWithCode(w, r, err, "LADO_SKILL_USE_FAILED", "Skill use failed")
	}
}

// decodeOptionalLadoBody reads a JSON body of at most limit bytes into out;
// an empty body leaves out as it is.
func decodeOptionalLadoBody(w http.ResponseWriter, r *http.Request, limit int64, out any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := decodeJSONStrict(r, out); err != nil && !errors.Is(err, io.EOF) {
		envelope.WriteAPIError(w, r, http.StatusBadRequest, "bad_request", "INVALID_JSON", "Invalid JSON body", nil)
		return false
	}
	return true
}

func writeLadoSkillNoteNotFound(w http.ResponseWriter, r *http.Request) {
	envelope.WriteAPIError(w, r, http.StatusNotFound, "not_found", CodeLadoSkillNoteNotFound, "Unknown or closed skill note", nil)
}

func ladoSkillUseResponse(view domain.LadoSkillUseView) LadoSkillUseResponse {
	sessions := make([]LadoSkillUseSessionBody, 0, len(view.Sessions))
	for _, session := range view.Sessions {
		skills := make([]LadoSkillUseSkillBody, 0, len(session.Skills))
		for _, skill := range session.Skills {
			skills = append(skills, LadoSkillUseSkillBody{
				Name:   skill.Name,
				Repo:   skill.Repo,
				Path:   skill.Path,
				State:  string(skill.State),
				How:    skill.How,
				ReadAt: ladoSkillTime(skill.ReadAt),
			})
		}
		extra := make([]LadoSkillUseExtraBody, 0, len(session.Extra))
		for _, skill := range session.Extra {
			extra = append(extra, LadoSkillUseExtraBody{Name: skill.Name, Repo: skill.Repo, State: string(skill.State)})
		}
		sessions = append(sessions, LadoSkillUseSessionBody{
			SessionID: string(session.SessionID),
			Role:      session.Role,
			PartID:    session.PartID,
			ScannedAt: ladoSkillTime(session.ScannedAt),
			Problem:   session.Problem,
			Skills:    skills,
			Extra:     extra,
		})
	}
	return LadoSkillUseResponse{Sessions: sessions}
}

func ladoSkillNotesResponse(view domain.LadoSkillNotesView) LadoSkillNotesResponse {
	open := make([]LadoSkillNoteBody, 0, len(view.Open))
	for _, note := range view.Open {
		open = append(open, LadoSkillNoteBody{
			ID:        int64(note.ID),
			Kind:      string(note.Kind),
			Repo:      note.Repo,
			Skill:     note.Skill,
			Wrong:     note.Wrong,
			Right:     note.Right,
			TaskID:    string(note.TaskID),
			IssueRef:  note.IssueRef,
			CreatedAt: note.CreatedAt.UTC(),
		})
	}
	repos := make([]LadoSkillNoteRepoBody, 0, len(view.Repos))
	for _, repo := range view.Repos {
		repos = append(repos, LadoSkillNoteRepoBody{
			Repo:         repo.Repo,
			Open:         repo.Open,
			Waiting:      repo.Waiting,
			UpkeepTaskID: string(repo.UpkeepTaskID),
			Blocked:      repo.Blocked,
		})
	}
	return LadoSkillNotesResponse{
		Open: open, Waiting: view.Waiting, UpkeepTaskID: string(view.UpkeepTaskID),
		Repos: repos, Unread: view.Unread,
	}
}

// ladoSkillTime is t in UTC, or nil when it is zero.
func ladoSkillTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	utc := t.UTC()
	return &utc
}
