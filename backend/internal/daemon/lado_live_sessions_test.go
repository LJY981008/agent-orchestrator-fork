package daemon

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// ladoLiveSeed creates a session in a real store, terminated when ended is
// true, and returns its id.
func ladoLiveSeed(t *testing.T, store *sqlite.Store, project domain.ProjectID, kind domain.SessionKind, created time.Time, ended bool) domain.SessionID {
	t.Helper()
	ctx := context.Background()
	rec, err := store.CreateSession(ctx, domain.SessionRecord{
		ProjectID: project,
		Kind:      kind,
		Harness:   domain.HarnessClaudeCode,
		CreatedAt: created,
		Activity:  domain.Activity{State: domain.ActivityIdle},
		Metadata:  domain.SessionMetadata{Prompt: "start " + string(project), LatestUserPrompt: "last " + string(project)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if ended {
		rec.IsTerminated = true
		if err := store.UpdateSession(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	return rec.ID
}

func ladoLiveIDs(recs []domain.SessionRecord) []string {
	ids := make([]string, 0, len(recs))
	for _, rec := range recs {
		ids = append(ids, string(rec.ID))
	}
	sort.Strings(ids)
	return ids
}

func ladoSortedIDs(ids ...domain.SessionID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, string(id))
	}
	sort.Strings(out)
	return out
}

// The live adapter's two list reads return live sessions only, the
// per-project read only that project's, and the notice lookup that takes it
// picks the live orchestrator even when a terminated one is newer.
func TestLadoLiveSessionsListOnlyLiveSessions(t *testing.T) {
	store := sqlitetest.MustOpen(t)
	ctx := context.Background()
	for _, p := range []domain.ProjectID{"alpha", "beta"} {
		if err := store.UpsertProject(ctx, domain.ProjectRecord{ID: string(p), Path: "/repo/" + string(p), RegisteredAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	alphaOrch := ladoLiveSeed(t, store, "alpha", domain.KindOrchestrator, base, false)
	alphaWorker := ladoLiveSeed(t, store, "alpha", domain.KindWorker, base.Add(time.Minute), false)
	alphaEndedOrch := ladoLiveSeed(t, store, "alpha", domain.KindOrchestrator, base.Add(time.Hour), true)
	ladoLiveSeed(t, store, "alpha", domain.KindWorker, base.Add(2*time.Hour), true)
	betaWorker := ladoLiveSeed(t, store, "beta", domain.KindWorker, base, false)
	ladoLiveSeed(t, store, "beta", domain.KindOrchestrator, base.Add(time.Hour), true)

	live := ladoLiveSessions(store)
	all, err := live.ListAllSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ladoLiveIDs(all), ladoSortedIDs(alphaOrch, alphaWorker, betaWorker); !equalStrings(got, want) {
		t.Fatalf("ListAllSessions = %v, want %v", got, want)
	}
	for _, rec := range all {
		if rec.IsTerminated {
			t.Fatalf("ListAllSessions returned terminated %s", rec.ID)
		}
		if rec.Metadata.Prompt == "" || rec.Metadata.PromptsOmitted {
			t.Fatalf("live %s lost its prompt: %+v", rec.ID, rec.Metadata)
		}
	}
	alpha, err := live.ListSessions(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ladoLiveIDs(alpha), ladoSortedIDs(alphaOrch, alphaWorker); !equalStrings(got, want) {
		t.Fatalf("ListSessions(alpha) = %v, want %v", got, want)
	}
	beta, err := live.ListSessions(ctx, "beta")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ladoLiveIDs(beta), ladoSortedIDs(betaWorker); !equalStrings(got, want) {
		t.Fatalf("ListSessions(beta) = %v, want %v", got, want)
	}
	none, err := live.ListSessions(ctx, "gamma")
	if err != nil || len(none) != 0 {
		t.Fatalf("ListSessions(gamma) = %v, %v", none, err)
	}

	// The full store still lists the terminated rows, so the narrowing is the
	// adapter's.
	full, err := store.ListSessions(ctx, "alpha")
	if err != nil || len(full) != 4 {
		t.Fatalf("store ListSessions(alpha) = %d rows, %v", len(full), err)
	}

	notices := ladoNoticeOrchestrators{store: live}
	id, _, ok, err := notices.Orchestrator(ctx, "alpha")
	if err != nil || !ok || id != alphaOrch {
		t.Fatalf("Orchestrator(alpha) = %s, %v, %v; want %s (not terminated %s)", id, ok, err, alphaOrch, alphaEndedOrch)
	}
	if id, _, ok, err := notices.Orchestrator(ctx, "beta"); err != nil || ok {
		t.Fatalf("Orchestrator(beta) = %s, %v, %v; want none", id, ok, err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ladoLiveSite is one place that must hand the periodic loop the live
// adapter as its session reader.
type ladoLiveSite struct {
	file string
	// pkg and fn name a call pkg.fn(...) whose argument arg is the reader.
	pkg, fn string
	arg     int
	// lit names a composite literal whose field key is the reader instead.
	lit, key string
}

// The six periodic session readers take the live adapter. Reverting any of
// them to the full store, or a site no longer being found (an upstream
// rename), fails this test.
func TestLadoLiveSessionsWiring(t *testing.T) {
	sites := []ladoLiveSite{
		{file: "lifecycle_wiring.go", pkg: "reaper", fn: "New", arg: 1},
		{file: "lifecycle_wiring.go", pkg: "activityobserver", fn: "New", arg: 0},
		{file: "lifecycle_wiring.go", pkg: "activityobserver", fn: "NewNativeSessionObserver", arg: 0},
		{file: "lifecycle_wiring.go", pkg: "artifactsobserver", fn: "New", arg: 0},
		{file: "daemon.go", pkg: "autoreview", fn: "New", arg: 0},
		{file: "lado_wiring.go", lit: "ladoNoticeOrchestrators", key: "store"},
	}
	files := map[string]*ast.File{}
	for _, site := range sites {
		if files[site.file] != nil {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), site.file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files[site.file] = file
	}
	for _, site := range sites {
		file := files[site.file]
		adapters := ladoLiveAdapterVars(file)
		found := 0
		ast.Inspect(file, func(node ast.Node) bool {
			var reader ast.Expr
			switch n := node.(type) {
			case *ast.CallExpr:
				if site.lit != "" || !ladoIsSelector(n.Fun, site.pkg, site.fn) {
					return true
				}
				if len(n.Args) <= site.arg {
					t.Errorf("%s: %s.%s has %d args, want the reader at %d", site.file, site.pkg, site.fn, len(n.Args), site.arg)
					return true
				}
				reader = n.Args[site.arg]
			case *ast.CompositeLit:
				name, ok := n.Type.(*ast.Ident)
				if site.lit == "" || !ok || name.Name != site.lit {
					return true
				}
				for _, elt := range n.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if key, isIdent := kv.Key.(*ast.Ident); ok && isIdent && key.Name == site.key {
						reader = kv.Value
					}
				}
				if reader == nil {
					t.Errorf("%s: %s{} has no %s field", site.file, site.lit, site.key)
					return true
				}
			default:
				return true
			}
			found++
			if !ladoIsLiveAdapter(reader, adapters) {
				t.Errorf("%s: %s does not take ladoLiveSessions(...) as its session reader", site.file, ladoSiteName(site))
			}
			return true
		})
		if found == 0 {
			t.Errorf("%s: %s not found; re-check the live session wiring", site.file, ladoSiteName(site))
		}
	}
}

func ladoSiteName(site ladoLiveSite) string {
	if site.lit != "" {
		return site.lit + "{" + site.key + ": ...}"
	}
	return site.pkg + "." + site.fn
}

func ladoIsSelector(expr ast.Expr, pkg, fn string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != fn {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == pkg
}

func ladoIsAdapterCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	name, ok := call.Fun.(*ast.Ident)
	return ok && name.Name == "ladoLiveSessions"
}

// ladoLiveAdapterVars names the variables a file assigns from a
// ladoLiveSessions(...) call.
func ladoLiveAdapterVars(file *ast.File) map[string]bool {
	vars := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != len(assign.Rhs) {
			return true
		}
		for i, rhs := range assign.Rhs {
			if name, ok := assign.Lhs[i].(*ast.Ident); ok && ladoIsAdapterCall(rhs) {
				vars[name.Name] = true
			}
		}
		return true
	})
	return vars
}

func ladoIsLiveAdapter(expr ast.Expr, vars map[string]bool) bool {
	if ladoIsAdapterCall(expr) {
		return true
	}
	name, ok := expr.(*ast.Ident)
	return ok && vars[name.Name]
}
