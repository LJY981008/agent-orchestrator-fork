package ladoworkspaceassets

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
)

type fakeProjects map[string]domain.ProjectRecord

func (f fakeProjects) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	if id == "broken" {
		return domain.ProjectRecord{}, false, errors.New("db down")
	}
	p, ok := f[id]
	return p, ok, nil
}

type fakeRepos map[string][]domain.WorkspaceRepoRecord

func (f fakeRepos) ListWorkspaceRepos(_ context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error) {
	return f[projectID], nil
}

func requireAPIError(t *testing.T, err error, kind apierr.Kind, code string) {
	t.Helper()
	var apiErr *apierr.Error
	if !errors.As(err, &apiErr) || apiErr.Kind != kind || apiErr.Code != code {
		t.Fatalf("err = %v, want %v %s", err, kind, code)
	}
}

func TestViewWorkspaceUsesSessionRule(t *testing.T) {
	root := gitRoot(t, "/notes/\n/.venv/\n/shared/\n", "notes", ".venv", "shared", "scratch")
	svc := New(Deps{
		Projects: fakeProjects{"ws": {
			ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace,
			Config: domain.ProjectConfig{Symlinks: []string{"shared"}},
		}},
		Repos: fakeRepos{},
	})

	view, err := svc.View(context.Background(), "ws")
	if err != nil {
		t.Fatalf("View: %v", err)
	}

	if !view.Applies {
		t.Fatal("Applies = false, want true")
	}
	requirePaths(t, view.Folders, ".venv", "notes")
	if !view.Folders[0].Excluded || view.Folders[1].Excluded || view.Folders[1].Source != SourceIgnored {
		t.Fatalf("folders = %+v, want .venv excluded by the default list and notes ignored", view.Folders)
	}
}

func TestViewRegisteredWorkspace(t *testing.T) {
	root := gitRoot(t, "", "docs")
	svc := New(Deps{
		Projects: fakeProjects{"ws": {ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		Repos: fakeRepos{"ws": {
			{Name: "docs", RelativePath: "docs", GitStatus: domain.GitStatusNeedsInit},
		}},
	})

	view, err := svc.View(context.Background(), "ws")
	if err != nil {
		t.Fatalf("View: %v", err)
	}

	requirePaths(t, view.Folders, "docs")
	if view.Folders[0].Source != SourceRegistered {
		t.Fatalf("source = %q, want registered", view.Folders[0].Source)
	}
}

func TestViewNonWorkspaceDoesNotApply(t *testing.T) {
	svc := New(Deps{
		Projects: fakeProjects{"single": {ID: "single", Path: t.TempDir(), Kind: domain.ProjectKindSingleRepo}},
		Repos:    fakeRepos{},
	})

	view, err := svc.View(context.Background(), "single")
	if err != nil {
		t.Fatalf("View: %v", err)
	}

	if view.Applies || view.Folders == nil || len(view.Folders) != 0 {
		t.Fatalf("view = %#v, want Applies=false and an empty list", view)
	}
}

func TestViewUnknownProject(t *testing.T) {
	svc := New(Deps{
		Projects: fakeProjects{"old": {ID: "old", Kind: domain.ProjectKindWorkspace, ArchivedAt: time.Now()}},
		Repos:    fakeRepos{},
	})

	for _, id := range []domain.ProjectID{"missing", "old"} {
		_, err := svc.View(context.Background(), id)
		requireAPIError(t, err, apierr.KindNotFound, CodeProjectNotFound)
	}
	_, err := svc.View(context.Background(), "broken")
	requireAPIError(t, err, apierr.KindInternal, CodeProjectLoadFailed)
}

func TestViewGitFailure(t *testing.T) {
	root := t.TempDir()
	mkdir(t, root+"/notes")
	svc := New(Deps{
		Projects: fakeProjects{"ws": {ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		Repos:    fakeRepos{},
	})

	_, err := svc.View(context.Background(), "ws")

	requireAPIError(t, err, apierr.KindInternal, CodeLoadFailed)
}
