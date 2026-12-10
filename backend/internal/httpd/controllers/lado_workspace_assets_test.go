package controllers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
	aoprocess "github.com/aoagents/agent-orchestrator/backend/internal/process"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoworkspaceassets"
)

// fakeAssetProjects serves projects and workspace repo rows to a real
// ladoworkspaceassets.Service.
type fakeAssetProjects struct {
	projects map[string]domain.ProjectRecord
	repos    map[string][]domain.WorkspaceRepoRecord
}

func (f fakeAssetProjects) GetProject(_ context.Context, id string) (domain.ProjectRecord, bool, error) {
	p, ok := f.projects[id]
	return p, ok, nil
}

func (f fakeAssetProjects) ListWorkspaceRepos(_ context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error) {
	return f.repos[projectID], nil
}

func newWorkspaceAssetsServer(t *testing.T, store fakeAssetProjects) *httptest.Server {
	t.Helper()
	svc := ladoworkspaceassets.New(ladoworkspaceassets.Deps{Projects: store, Repos: store})
	return newLadoTestServer(t, httpd.APIDeps{LadoWorkspaceAssets: svc})
}

func workspaceAssetsPath(projectID string) string {
	return "/api/v1/lado/projects/" + projectID + "/workspace-assets"
}

func mkAssetDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func getWorkspaceAssets(t *testing.T, srv *httptest.Server, projectID string) (controllers.LadoWorkspaceAssetsResponse, string) {
	t.Helper()
	body, status, _ := doRequest(t, srv, http.MethodGet, workspaceAssetsPath(projectID), "")
	if status != http.StatusOK {
		t.Fatalf("status = %d, body %s", status, body)
	}
	return decodeLadoJSON[controllers.LadoWorkspaceAssetsResponse](t, body), string(body)
}

func TestLadoWorkspaceAssetsListsRegisteredFolders(t *testing.T) {
	root := t.TempDir()
	mkAssetDir(t, filepath.Join(root, "docs"))
	mkAssetDir(t, filepath.Join(root, ".venv"))
	srv := newWorkspaceAssetsServer(t, fakeAssetProjects{
		projects: map[string]domain.ProjectRecord{"ws": {ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace}},
		repos: map[string][]domain.WorkspaceRepoRecord{"ws": {
			{Name: "docs", RelativePath: "docs", GitStatus: domain.GitStatusNeedsInit},
			{Name: ".venv", RelativePath: ".venv", GitStatus: domain.GitStatusNeedsInit},
			{Name: "api", RelativePath: "api", GitStatus: domain.GitStatusReady},
		}},
	})

	got, _ := getWorkspaceAssets(t, srv, "ws")

	want := controllers.LadoWorkspaceAssetsResponse{ProjectID: "ws", Applies: true, Folders: []controllers.LadoWorkspaceAssetFolderResponse{
		{Path: ".venv", Source: "registered", Excluded: true},
		{Path: "docs", Source: "registered", Excluded: false},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("response = %+v, want %+v", got, want)
	}
}

func TestLadoWorkspaceAssetsListsFoldersTheRootIgnores(t *testing.T) {
	root := t.TempDir()
	if out, err := aoprocess.CommandContext(context.Background(), "git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("/api/\n/local-assets/\n/shared/\n/target/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"api/.git", "local-assets", "scratch", "shared", "target"} {
		mkAssetDir(t, filepath.Join(root, dir))
	}
	srv := newWorkspaceAssetsServer(t, fakeAssetProjects{
		projects: map[string]domain.ProjectRecord{"ws": {
			ID: "ws", Path: root, Kind: domain.ProjectKindWorkspace,
			Config: domain.ProjectConfig{Symlinks: []string{"shared"}},
		}},
		repos: map[string][]domain.WorkspaceRepoRecord{"ws": {
			{Name: "api", RelativePath: "api", GitStatus: domain.GitStatusReady},
		}},
	})

	got, _ := getWorkspaceAssets(t, srv, "ws")

	want := controllers.LadoWorkspaceAssetsResponse{ProjectID: "ws", Applies: true, Folders: []controllers.LadoWorkspaceAssetFolderResponse{
		{Path: "local-assets", Source: "ignored", Excluded: false},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("response = %+v, want %+v", got, want)
	}
}

func TestLadoWorkspaceAssetsNotAWorkspaceAnswersAnEmptyArray(t *testing.T) {
	srv := newWorkspaceAssetsServer(t, fakeAssetProjects{
		projects: map[string]domain.ProjectRecord{"single": {ID: "single", Path: t.TempDir(), Kind: domain.ProjectKindSingleRepo}},
	})

	got, body := getWorkspaceAssets(t, srv, "single")

	if got.Applies || got.ProjectID != "single" || len(got.Folders) != 0 {
		t.Fatalf("response = %+v, want applies false and no folders", got)
	}
	if !strings.Contains(body, `"folders":[]`) {
		t.Fatalf("body = %s, want folders as an empty array", body)
	}
}

func TestLadoWorkspaceAssetsUnknownProjectIsNotFound(t *testing.T) {
	srv := newWorkspaceAssetsServer(t, fakeAssetProjects{})

	body, status, _ := doRequest(t, srv, http.MethodGet, workspaceAssetsPath("missing"), "")

	if status != http.StatusNotFound {
		t.Fatalf("status = %d, body %s", status, body)
	}
	if apiErr := decodeLadoJSON[envelope.APIError](t, body); apiErr.Code != ladoworkspaceassets.CodeProjectNotFound {
		t.Fatalf("envelope = %s, want %s", body, ladoworkspaceassets.CodeProjectNotFound)
	}
}

func TestLadoWorkspaceAssetsWithoutAServiceAnswersNotImplemented(t *testing.T) {
	srv := newLadoTestServer(t, httpd.APIDeps{})
	if body, status, _ := doRequest(t, srv, http.MethodGet, workspaceAssetsPath("ws"), ""); status != http.StatusNotImplemented {
		t.Fatalf("status = %d, body %s, want 501", status, body)
	}
}
