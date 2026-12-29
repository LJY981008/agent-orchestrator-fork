package sessionmanager

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	claudeagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoheavy"
)

const ladoGradleIdleOption = "-D" + ladoGradleIdleProperty + "=" + ladoGradleIdleTimeout

func ladoGradleRegistryFor(t *testing.T, dataDir, session string) string {
	t.Helper()
	registry, ok := ladoGradleRegistryOption(dataDir, session, runtime.GOOS)
	if !ok {
		t.Fatalf("registry option for %q refused", dataDir)
	}
	return registry
}

// An execution worker's GRADLE_OPTS keeps the project's value and gains
// workers.max, its own registry and the idle timeout while the CPU cap or
// low priority is on; with both off, or for a session that is not an
// execution worker, it gains no registry. A second pass adds nothing.
func TestLadoGradleDaemonJoinsTheWorkersOptions(t *testing.T) {
	ctx := context.Background()
	stubDaemonEnv(t, nil)
	claude := claudeagent.New()
	const entry = domain.LadoQueueEntryID("lado-queue-1")
	sessions := map[domain.SessionID]string{
		"worker":   domain.LadoClientRequestID(entry, 1),
		"designer": domain.LadoPlanWorkerClientRequestID("req-1", domain.LadoPlanRoleDesigner, 1),
		"plain":    "",
	}
	for _, tc := range []struct {
		name          string
		limit         int
		low           bool
		workerOptions string
	}{
		{"cap and priority", 2, true, " -Dorg.gradle.workers.max=2"},
		{"cap only", 2, false, " -Dorg.gradle.workers.max=2"},
		{"priority only", 0, true, ""},
		{"both off", 0, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := newFakeStore()
			st.projects["mer"] = domain.ProjectRecord{ID: "mer", Kind: domain.ProjectKindSingleRepo}
			for id, crid := range sessions {
				st.sessions[id] = domain.SessionRecord{ID: id, ProjectID: "mer", Kind: domain.KindWorker, ClientRequestID: crid}
			}
			dataDir := t.TempDir()
			m := New(Deps{Store: st, DataDir: dataDir, Agents: testAgentRegistry{domain.HarnessClaudeCode: claude, domain.HarnessCodex: fakeAgent{}}})
			m.SetLadoCPULimit((&cpuLimitSource{limit: tc.limit}).get)
			m.SetLadoLowPriority((&prioritySource{on: tc.low}).get)
			for id := range sessions {
				env := map[string]string{"PATH": "/bin", ladoGradleOptsEnv: "-Xmx2g"}
				if err := m.applyLadoSetupHome(ctx, claude, id, env); err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				want := "-Xmx2g"
				if id == "worker" {
					want += tc.workerOptions
					if tc.limit > 0 || tc.low {
						want += " " + ladoGradleRegistryFor(t, dataDir, string(id)) + " " + ladoGradleIdleOption
					}
				}
				if got := env[ladoGradleOptsEnv]; got != want {
					t.Fatalf("%s: GRADLE_OPTS = %q, want %q", id, got, want)
				}
				m.applyLadoGradleDaemonEnv(ctx, id, env)
				if got := env[ladoGradleOptsEnv]; got != want {
					t.Fatalf("%s: GRADLE_OPTS after a second pass = %q, want %q", id, got, want)
				}
			}
		})
	}
}

// An option the environment or a gradle.properties already sets is left
// out, the other one still goes in; a commented line sets nothing. The
// project's files are found through the workspace, or the project's folder
// before the workspace is recorded.
func TestLadoGradleDaemonLeavesWhatIsAlreadySet(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		env, daemon  map[string]string
		files        map[string]string
		fromProject  bool
		registry     bool
		idle         bool
		wantOptsBase string
	}{
		{name: "nothing set", registry: true, idle: true},
		{name: "GRADLE_OPTS sets the registry", env: map[string]string{ladoGradleOptsEnv: `"-Dorg.gradle.daemon.registry.base=/own dir"`}, idle: true, wantOptsBase: `"-Dorg.gradle.daemon.registry.base=/own dir"`},
		{name: "the daemon's GRADLE_OPTS sets the idle timeout", daemon: map[string]string{ladoGradleOptsEnv: "-Dorg.gradle.daemon.idletimeout=60000"}, registry: true, wantOptsBase: "-Dorg.gradle.daemon.idletimeout=60000"},
		{name: "JAVA_OPTS sets the registry", env: map[string]string{ladoJavaOptsEnv: "-Dorg.gradle.daemon.registry.base=/own"}, idle: true},
		{name: "the user's gradle.properties sets the idle timeout", files: map[string]string{"home/gradle.properties": "org.gradle.jvmargs=-Xmx1g\norg.gradle.daemon.idletimeout=60000\n"}, registry: true},
		{name: "the project's gradle.properties sets the registry", files: map[string]string{"repo/gradle.properties": "org.gradle.daemon.registry.base = /own\n"}, idle: true},
		{name: "a subproject's gradle.properties sets the idle timeout", files: map[string]string{"repo/app/gradle.properties": "org.gradle.daemon.idletimeout:60000\n"}, registry: true},
		{name: "the project's folder before the workspace", files: map[string]string{"repo/gradle.properties": "org.gradle.daemon.registry.base=/own\norg.gradle.daemon.idletimeout=60000\n"}, fromProject: true},
		{name: "commented lines", files: map[string]string{"repo/gradle.properties": "#org.gradle.daemon.registry.base=/own\n! org.gradle.daemon.idletimeout=1\n"}, registry: true, idle: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"home", "repo/app"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for name, body := range tc.files {
				if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			daemon := map[string]string{ladoGradleUserHomeEnv: filepath.Join(root, "home")}
			for key, value := range tc.daemon {
				daemon[key] = value
			}
			stubDaemonEnv(t, daemon)
			repo := filepath.Join(root, "repo")
			rec := domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
			if !tc.fromProject {
				rec.Metadata.WorkspacePath = repo
			}
			st := newFakeStore()
			st.projects["mer"] = domain.ProjectRecord{ID: "mer", Path: repo}
			st.sessions["s-1"] = rec
			dataDir := t.TempDir()
			m := New(Deps{Store: st, DataDir: dataDir})
			env := map[string]string{domain.LadoCPULimitEnv: "2"}
			for key, value := range tc.env {
				env[key] = value
			}
			m.applyLadoGradleDaemonEnv(ctx, "s-1", env)
			want := tc.wantOptsBase
			if tc.registry {
				want += " " + ladoGradleRegistryFor(t, dataDir, "s-1")
			}
			if tc.idle {
				want += " " + ladoGradleIdleOption
			}
			if want == "" {
				if got, ok := env[ladoGradleOptsEnv]; ok {
					t.Fatalf("GRADLE_OPTS = %q, want unset", got)
				}
				return
			}
			if got := env[ladoGradleOptsEnv]; got != strings.TrimSpace(want) {
				t.Fatalf("GRADLE_OPTS = %q, want %q", got, strings.TrimSpace(want))
			}
		})
	}
}

// The registry option is quoted whole and written with / on Windows; a data
// path with a character outside the allowed ones gets no option, and the
// worker then gets neither option.
func TestLadoGradleDaemonRegistryPath(t *testing.T) {
	plain := filepath.Join(string(filepath.Separator)+"data", "ao home")
	for _, tc := range []struct {
		name, dataDir, goos string
		want                string
	}{
		{"a plain path with a space", plain, runtime.GOOS, filepath.ToSlash(ladoheavy.GradleSessionDir(plain, "s-1"))},
		{"a Windows path", `C:\Users\x\.ao\data`, "windows", "C:/Users/x/.ao/data/lado/gradle/s-1"},
		{"a dollar sign", "/data/$HOME", "linux", ""},
		{"a single quote", "/data/it's", "linux", ""},
		{"a double quote", `/data/"ao"`, "linux", ""},
		{"a percent sign", "/data/%AO%", "linux", ""},
		{"a non-ASCII letter", "/data/데이터", "linux", ""},
		{"a backslash outside Windows", `/data/a\b`, "linux", ""},
	} {
		got, ok := ladoGradleRegistryOption(tc.dataDir, "s-1", tc.goos)
		if tc.want == "" {
			if ok {
				t.Fatalf("%s: option = %q, want none", tc.name, got)
			}
			continue
		}
		if want := `"-Dorg.gradle.daemon.registry.base=` + tc.want + `"`; !ok || got != want {
			t.Fatalf("%s: option = %q, %v, want %q", tc.name, got, ok, want)
		}
	}

	stubDaemonEnv(t, nil)
	st := newFakeStore()
	st.sessions["s-1"] = domain.SessionRecord{ID: "s-1", ProjectID: "mer", ClientRequestID: "lado:lado-queue-1/1"}
	m := New(Deps{Store: st, DataDir: filepath.Join(t.TempDir(), "$data")})
	env := map[string]string{domain.LadoCPULimitEnv: "2", ladoGradleOptsEnv: "-Xmx2g"}
	m.applyLadoGradleDaemonEnv(context.Background(), "s-1", env)
	if got := env[ladoGradleOptsEnv]; got != "-Xmx2g" {
		t.Fatalf("GRADLE_OPTS = %q, want the project's -Xmx2g only", got)
	}
}
