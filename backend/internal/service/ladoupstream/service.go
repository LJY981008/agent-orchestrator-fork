// Package ladoupstream owns a LADO project's upstream sync (issue #136): the
// settings, and the periodic check that counts the upstream's new commits and
// the files both the upstream and the fork changed, then opens one sync issue
// and task over a threshold, or tells the orchestrator.
//
// The verification's use of the same settings, leaving upstream commits out
// of commit_messages, is service/ladoverify's.
package ladoupstream

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
)

// Error codes. The API reports a refused setting with details.field naming
// the value, such as "remote" or "intervalDays".
const (
	CodeInvalid  = "LADO_UPSTREAM_SYNC_INVALID"
	CodeNotFound = "LADO_UPSTREAM_SYNC_NOT_FOUND"
	CodeFailed   = "LADO_UPSTREAM_SYNC_FAILED"
)

const (
	// baseRemote is the remote of the fork itself, whose default branch a
	// check compares the upstream with.
	baseRemote = "origin"
	// actorAPI is the audit actor of settings the developer saved.
	actorAPI = "api"
	// auditSubjectKind is the audit subject: the project.
	auditSubjectKind = "project"
	// saveTimeout bounds writing a check's result after its context ended.
	saveTimeout = 10 * time.Second
)

// Store is what the service needs from the database. *sqlite.Store
// implements it.
type Store interface {
	LadoUpstreamSync(ctx context.Context, project domain.ProjectID) (domain.LadoUpstreamSync, error)
	ListCheckedLadoUpstreamSyncs(ctx context.Context) ([]domain.LadoUpstreamSync, error)
	SetLadoUpstreamSync(ctx context.Context, settings domain.LadoUpstreamSync, audit domain.LadoAuditEvent) (domain.LadoUpstreamSync, error)
	RecordLadoUpstreamCheck(ctx context.Context, project domain.ProjectID, check domain.LadoUpstreamCheck) error
	SetLadoUpstreamSyncTask(ctx context.Context, project domain.ProjectID, taskID domain.LadoTaskID, issueRef domain.IssueID) error

	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
	LadoProjectSettings(ctx context.Context, projectID domain.ProjectID) (domain.LadoProjectSettings, error)
}

// Tasks creates the sync task and reads it again. *ladotask.Service
// implements it.
type Tasks interface {
	CreateFromUpstreamSync(ctx context.Context, in ladotask.UpstreamCreateInput) (domain.LadoTask, error)
	// UpstreamSyncTask returns the task and whether it is still there; a
	// pending task, whose issue is not confirmed yet, is there.
	UpstreamSyncTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)
}

// Notices queues a notice for the project's orchestrator once per key.
// *sqlite.Store implements it.
type Notices interface {
	AddLadoOrchestratorNotice(ctx context.Context, n domain.LadoOrchestratorNotice) (bool, error)
}

// Language reads the developer's response language.
type Language interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// Deps wires a Service.
type Deps struct {
	Store   Store
	Tasks   Tasks
	Notices Notices
	// Language picks the language of a sync issue and a notice; nil is
	// Korean.
	Language Language
	// Git reads the project's repository; nil uses ExecGit.
	Git Git
	// Clock stamps checks; nil uses time.Now.
	Clock func() time.Time
	Log   *slog.Logger
}

// Service runs the upstream sync settings and checks.
type Service struct {
	deps Deps

	// The times a test makes short.
	firstRun   time.Duration
	every      time.Duration
	retryAfter time.Duration

	// settingsMu serializes saving the settings, so an unchanged setting is
	// told from the stored one. checkMu serializes the checks, so the loop
	// and the developer's check do not both create a sync task.
	settingsMu sync.Mutex
	checkMu    sync.Mutex

	kick  chan struct{}
	start sync.Once
	wg    sync.WaitGroup
}

// New returns a Service. Get, Put and CheckNow work without Start; the
// periodic check needs it.
func New(deps Deps) *Service {
	if deps.Git == nil {
		deps.Git = ExecGit{}
	}
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{
		deps:       deps,
		firstRun:   time.Minute,
		every:      30 * time.Minute,
		retryAfter: 6 * time.Hour,
		kick:       make(chan struct{}, 1),
	}
}

func (s *Service) now() time.Time { return s.deps.Clock().UTC() }

func (s *Service) language(ctx context.Context) domain.LadoResponseLanguage {
	if s.deps.Language == nil {
		return domain.LadoResponseLanguageKorean
	}
	return s.deps.Language.ResponseLanguage(ctx)
}

// Get returns a project's upstream sync setting with its last check; a
// project that never saved one has domain.DefaultLadoUpstreamSync.
func (s *Service) Get(ctx context.Context, projectID domain.ProjectID) (domain.LadoUpstreamSync, error) {
	if _, err := s.project(ctx, projectID); err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	return s.load(ctx, projectID)
}

// Put saves a project's upstream sync settings: Remote, Branch,
// CheckEnabled, IntervalDays, CommitThreshold and OverlapThreshold of in.
// The other fields of in are ignored. Only a project with one repository may
// set a remote; the remote must exist in its repository with a URL other
// than the fork's own (origin), and that URL is kept, without credentials,
// for the verification to compare. Unchanged settings are not written. A
// refused value is 400 LADO_UPSTREAM_SYNC_INVALID with details.field.
func (s *Service) Put(ctx context.Context, projectID domain.ProjectID, in domain.LadoUpstreamSync) (domain.LadoUpstreamSync, error) {
	project, err := s.project(ctx, projectID)
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	current, err := s.load(ctx, projectID)
	if err != nil {
		return domain.LadoUpstreamSync{}, err
	}
	next := current
	next.Remote = in.Remote
	next.RemoteURL = ""
	next.Branch = in.Branch
	next.CheckEnabled = in.CheckEnabled
	next.IntervalDays = in.IntervalDays
	next.CommitThreshold = in.CommitThreshold
	next.OverlapThreshold = in.OverlapThreshold
	if err := domain.ValidateLadoUpstreamSync(next); err != nil {
		return domain.LadoUpstreamSync{}, invalid(err)
	}
	if next.Remote != "" {
		if project.Kind == domain.ProjectKindWorkspace {
			return domain.LadoUpstreamSync{}, invalidField("project", "Only a project with one repository can have an upstream.")
		}
		if next.RemoteURL, err = s.upstreamURL(ctx, project, next.Remote); err != nil {
			return domain.LadoUpstreamSync{}, err
		}
	}
	if sameSettings(current, next) {
		// Nothing to write; a project without a stored row keeps none.
		return current, nil
	}
	audit, err := s.audit(projectID, next)
	if err != nil {
		return domain.LadoUpstreamSync{}, apierr.Internal(CodeFailed, "Failed to save the upstream sync settings")
	}
	stored, err := s.deps.Store.SetLadoUpstreamSync(ctx, next, audit)
	if errors.Is(err, domain.ErrLadoUpstreamSyncInvalid) {
		return domain.LadoUpstreamSync{}, invalid(err)
	}
	if err != nil {
		s.deps.Log.Warn("LADO could not save the upstream sync settings", "project", projectID, "err", err)
		return domain.LadoUpstreamSync{}, apierr.Internal(CodeFailed, "Failed to save the upstream sync settings")
	}
	s.Kick()
	return stored, nil
}

// upstreamURL returns the URL of remote in the project's repository, without
// credentials, refusing a remote that is not there or names the fork itself.
func (s *Service) upstreamURL(ctx context.Context, project domain.ProjectRecord, remote string) (string, error) {
	raw, err := s.deps.Git.RemoteURL(ctx, project.Path, remote)
	if err != nil || domain.LadoUpstreamRemoteURL(raw) == "" {
		return "", invalidField("remote", "The project's repository has no remote named "+remote+".")
	}
	url := domain.LadoUpstreamRemoteURL(raw)
	base, err := s.deps.Git.RemoteURL(ctx, project.Path, baseRemote)
	if err != nil || base == "" {
		base = project.RepoOriginURL
	}
	if remote == baseRemote || domain.LadoUpstreamSameURL(url, base) {
		return "", invalidField("remote", "The upstream must be another repository than the project's own (origin).")
	}
	if len(url) > domain.LadoUpstreamMaxURLLength {
		return "", invalidField("remote", "The remote's URL is too long.")
	}
	return url, nil
}

// sameSettings reports whether two settings differ in nothing Put saves.
func sameSettings(a, b domain.LadoUpstreamSync) bool {
	return a.Remote == b.Remote && a.RemoteURL == b.RemoteURL && a.Branch == b.Branch &&
		a.CheckEnabled == b.CheckEnabled && a.IntervalDays == b.IntervalDays &&
		a.CommitThreshold == b.CommitThreshold && a.OverlapThreshold == b.OverlapThreshold
}

func (s *Service) audit(projectID domain.ProjectID, settings domain.LadoUpstreamSync) (domain.LadoAuditEvent, error) {
	payload, err := json.Marshal(map[string]any{
		"remote":           settings.Remote,
		"remoteUrl":        settings.RemoteURL,
		"branch":           settings.Branch,
		"checkEnabled":     settings.CheckEnabled,
		"intervalDays":     settings.IntervalDays,
		"commitThreshold":  settings.CommitThreshold,
		"overlapThreshold": settings.OverlapThreshold,
	})
	if err != nil {
		return domain.LadoAuditEvent{}, errors.Errorf("encode the audit event: %w", err)
	}
	return domain.LadoAuditEvent{
		At: s.now(), Actor: actorAPI, Action: domain.LadoAuditUpstreamSyncChanged,
		SubjectKind: auditSubjectKind, SubjectID: string(projectID), Payload: payload,
	}, nil
}

// project returns a project that is there and not archived.
func (s *Service) project(ctx context.Context, projectID domain.ProjectID) (domain.ProjectRecord, error) {
	project, ok, err := s.deps.Store.GetProject(ctx, string(projectID))
	if err != nil {
		return domain.ProjectRecord{}, apierr.Internal("PROJECT_LOAD_FAILED", "Failed to load project")
	}
	if !ok || !project.ArchivedAt.IsZero() {
		return domain.ProjectRecord{}, apierr.NotFound(CodeNotFound, "Unknown project")
	}
	return project, nil
}

func (s *Service) load(ctx context.Context, projectID domain.ProjectID) (domain.LadoUpstreamSync, error) {
	settings, err := s.deps.Store.LadoUpstreamSync(ctx, projectID)
	if err != nil {
		s.deps.Log.Warn("LADO could not read the upstream sync settings", "project", projectID, "err", err)
		return domain.LadoUpstreamSync{}, apierr.Internal(CodeFailed, "Failed to load the upstream sync settings")
	}
	return settings, nil
}

// invalid is the API error of a refused setting.
func invalid(err error) error {
	var refused *domain.LadoUpstreamSyncInvalidError
	if errors.As(err, &refused) {
		return invalidField(refused.Field, refused.Message)
	}
	return apierr.Invalid(CodeInvalid, err.Error(), nil)
}

func invalidField(field, message string) error {
	return apierr.Invalid(CodeInvalid, message, map[string]any{"field": field})
}
