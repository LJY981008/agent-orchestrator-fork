package ladoknowledge

import (
	"context"
	"reflect"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func (e *env) sourceNotes(projectID domain.ProjectID) []SourceNote {
	e.t.Helper()
	notes, err := e.svc.SourceNotes(context.Background(), projectID)
	if err != nil {
		e.t.Fatalf("source notes: %v", err)
	}
	return notes
}

// The active notes in slug order with their sources; an archived note is
// left out and a note put in the folder by hand is read.
func TestSourceNotes(t *testing.T) {
	e := newEnv(t)
	if got := e.sourceNotes("app"); got == nil || len(got) != 0 {
		t.Fatalf("empty folder = %#v, want an empty list", got)
	}
	e.mustWrite("app-1", "queue-map", nil, note("큐 지도", "map", "a/b.go", "README.md"))
	e.mustWrite("app-1", "plain", nil, note("근거 없음", "convention"))
	e.mustWrite("app-1", "gone", nil, note("지울 노트", "map", "a/b.go"))
	e.mustArchive("app-1", "gone", 1, "더 쓰지 않는다")
	writeFile(t, e.svc.folder("app").notePath("by-hand"), string(note("손으로", "pitfall", "frontend/src/x.ts")))

	want := []SourceNote{
		{Slug: "by-hand", Title: "손으로", Sources: []string{"frontend/src/x.ts"}},
		{Slug: "plain", Title: "근거 없음", Sources: []string{}},
		{Slug: "queue-map", Title: "큐 지도", Sources: []string{"a/b.go", "README.md"}},
	}
	if got := e.sourceNotes("app"); !reflect.DeepEqual(got, want) {
		t.Fatalf("source notes = %#v\nwant %#v", got, want)
	}
	// Nothing is compared with the base branch.
	e.git.reset(false)
	e.sourceNotes("app")
	if n := e.git.count("ls-tree") + e.git.count("rev-parse"); n != 0 {
		t.Fatalf("the base branch was read: %v", e.git.calls)
	}
}

// A folder of another repository gives an empty list, and an unknown
// project is not found.
func TestSourceNotesForeignAndUnknown(t *testing.T) {
	e := newEnv(t)
	e.mustWrite("app-1", "n", nil, note("원래 저장소의 노트", "map", "a/b.go"))
	moved := e.newRepo("elsewhere", map[string]string{"z.go": "package z\n"})
	e.store.projects["app"] = domain.ProjectRecord{ID: "app", Path: moved}
	if got := e.sourceNotes("app"); got == nil || len(got) != 0 {
		t.Fatalf("foreign folder = %#v, want an empty list", got)
	}
	_, err := e.svc.SourceNotes(context.Background(), "missing")
	wantCode(t, err, CodeProjectNotFound)
}
