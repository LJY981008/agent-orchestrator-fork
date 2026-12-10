package ladoworkspaceassets

import (
	"context"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

// Error codes of View.
const (
	CodeProjectNotFound   = "PROJECT_NOT_FOUND"
	CodeProjectLoadFailed = "PROJECT_LOAD_FAILED"
	CodeLoadFailed        = "LADO_WORKSPACE_ASSETS_LOAD_FAILED"
)

// Projects reads AO's project registry.
type Projects interface {
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
}

// Repos reads a workspace project's repo rows.
type Repos interface {
	ListWorkspaceRepos(ctx context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error)
}

// Deps wires a Service.
type Deps struct {
	Projects Projects
	Repos    Repos
}

// Service answers which folders a project's sessions get, for the settings
// API.
type Service struct {
	deps Deps
}

// New returns a Service.
func New(deps Deps) *Service {
	return &Service{deps: deps}
}

// View is the copy list of a project.
type View struct {
	// Applies is false for a project that is not a workspace; asset folders
	// are copied only into workspace sessions.
	Applies bool
	// Folders is never nil.
	Folders []Folder
}

// View returns the folders a new session of the project gets, by the same
// rule session start uses (Folders with the project's resolved
// workspaceAssets excludes and symlinks).
func (s *Service) View(ctx context.Context, projectID domain.ProjectID) (View, error) {
	project, ok, err := s.deps.Projects.GetProject(ctx, string(projectID))
	if err != nil {
		return View{}, apierr.InternalCause(CodeProjectLoadFailed, "Failed to load project", err)
	}
	if !ok || !project.ArchivedAt.IsZero() {
		return View{}, apierr.NotFound(CodeProjectNotFound, "Unknown project")
	}
	if project.Kind.WithDefault() != domain.ProjectKindWorkspace {
		return View{Folders: []Folder{}}, nil
	}
	repos, err := s.deps.Repos.ListWorkspaceRepos(ctx, project.ID)
	if err != nil {
		return View{}, apierr.InternalCause(CodeLoadFailed, "Failed to load the workspace repositories", err)
	}
	exclude, _ := project.Config.ResolvedWorkspaceAssets()
	folders, err := Folders(ctx, FolderInput{
		Root:     project.Path,
		Repos:    repos,
		Exclude:  exclude,
		Symlinks: project.Config.Symlinks,
	})
	if err != nil {
		return View{}, apierr.InternalCause(CodeLoadFailed, "Failed to read which folders the root repository ignores", err)
	}
	return View{Applies: true, Folders: folders}, nil
}
