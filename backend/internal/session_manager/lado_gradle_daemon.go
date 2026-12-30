package sessionmanager

// LADO fork (issue #264): each execution worker gets its own Gradle daemon.
// A build reuses any idle daemon in the user's registry, and a daemon another
// process started runs outside the worker's CPU cap and priority. With the
// registry under <data>/lado/gradle/<session>, the worker's first build
// starts the daemon inside the worker, and later builds reuse that one. The
// short idle timeout keeps one daemon per worker from holding memory long;
// the daemon's LADO watch deletes the folder once the worker ends
// (daemon/lado_gradle_sweep.go).

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoheavy"
)

const (
	ladoGradleRegistryProperty = "org.gradle.daemon.registry.base"
	ladoGradleIdleProperty     = "org.gradle.daemon.idletimeout"
	// ladoGradleIdleTimeout is 15 minutes, in milliseconds.
	ladoGradleIdleTimeout = "900000"
	ladoJavaOptsEnv       = "JAVA_OPTS"
	ladoGradleUserHomeEnv = "GRADLE_USER_HOME"
	// ladoGradlePropertiesMax bounds one gradle.properties read.
	ladoGradlePropertiesMax = 256 << 10
	// ladoGradleProjectFolders bounds the folders below the project read.
	ladoGradleProjectFolders = 64
)

// ladoUserHomeDir finds the user's home for ~/.gradle. Tests replace it.
var ladoUserHomeDir = os.UserHomeDir

// applyLadoGradleDaemonEnv appends the worker's own registry and idle
// timeout to GRADLE_OPTS for a LADO execution worker whose start carries the
// CPU cap or the low-priority mark; without either the daemon gains nothing
// inside the worker. It runs after both marks are set. Each option is left
// out when GRADLE_OPTS, JAVA_OPTS or a gradle.properties already sets it,
// and both are left out when the registry path holds a character the Gradle
// start scripts might read wrongly. A second call adds nothing.
func (m *Manager) applyLadoGradleDaemonEnv(ctx context.Context, id domain.SessionID, env map[string]string) {
	if env == nil || m.dataDir == "" {
		return
	}
	_, capped := env[domain.LadoCPULimitEnv]
	if !capped && env[domain.LadoLowPriorityEnv] != domain.LadoLowPriorityOn {
		return
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil || !domain.IsLadoRunClientRequestID(rec.ClientRequestID) {
		return
	}
	registry, ok := ladoGradleRegistryOption(m.dataDir, string(id), runtime.GOOS)
	if !ok {
		return
	}
	opts := ladoInheritedEnv(env, ladoGradleOptsEnv, envKeysCaseInsensitive)
	set := ladoGradleSetProperties(opts+" "+ladoInheritedEnv(env, ladoJavaOptsEnv, envKeysCaseInsensitive),
		ladoGradlePropertiesFiles(env, m.ladoGradleProjectDir(ctx, rec)))
	var add []string
	if !set[ladoGradleRegistryProperty] {
		add = append(add, registry)
	}
	if !set[ladoGradleIdleProperty] {
		add = append(add, "-D"+ladoGradleIdleProperty+"="+ladoGradleIdleTimeout)
	}
	if len(add) == 0 {
		return
	}
	setProtectedEnv(env, ladoGradleOptsEnv, strings.TrimSpace(opts+" "+strings.Join(add, " ")), envKeysCaseInsensitive)
}

// ladoGradleRegistryOption is the registry option for session, written for
// goos: the whole option in double quotes, with / on Windows too, as both the
// POSIX start script and gradle.bat read it. It reports false for a path
// with a character outside letters, digits, . _ - / space : and ~.
func ladoGradleRegistryOption(dataDir, session, goos string) (string, bool) {
	dir := ladoheavy.GradleSessionDir(dataDir, session)
	if goos == "windows" {
		dir = strings.ReplaceAll(dir, `\`, "/")
	}
	for _, r := range dir {
		plain := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		if !plain && !strings.ContainsRune("._-/ :~", r) {
			return "", false
		}
	}
	return `"-D` + ladoGradleRegistryProperty + "=" + dir + `"`, true
}

// ladoGradleProjectDir is the folder the worker builds in: its workspace,
// or its project's registered folder before the workspace is recorded.
func (m *Manager) ladoGradleProjectDir(ctx context.Context, rec domain.SessionRecord) string {
	if rec.Metadata.WorkspacePath != "" {
		return rec.Metadata.WorkspacePath
	}
	if m.store == nil || rec.ProjectID == "" {
		return ""
	}
	project, ok, err := m.store.GetProject(ctx, string(rec.ProjectID))
	if err != nil || !ok {
		return ""
	}
	return project.Path
}

// ladoGradlePropertiesFiles are the gradle.properties files that may set the
// daemon's properties: the user's, the project's and those one folder below
// it, at most ladoGradleProjectFolders of them.
func ladoGradlePropertiesFiles(env map[string]string, projectDir string) []string {
	var files []string
	userHome := ladoInheritedEnv(env, ladoGradleUserHomeEnv, envKeysCaseInsensitive)
	if userHome == "" {
		if home, err := ladoUserHomeDir(); err == nil && home != "" {
			userHome = filepath.Join(home, ".gradle")
		}
	}
	if userHome != "" {
		files = append(files, filepath.Join(userHome, "gradle.properties"))
	}
	if projectDir == "" {
		return files
	}
	files = append(files, filepath.Join(projectDir, "gradle.properties"))
	entries, err := os.ReadDir(projectDir)
	if err != nil {
		return files
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	folders := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		folders++
		if folders > ladoGradleProjectFolders {
			break
		}
		files = append(files, filepath.Join(projectDir, entry.Name(), "gradle.properties"))
	}
	return files
}

// ladoGradleSetProperties reports which daemon properties opts (-D options)
// or the files set. A file it cannot read sets nothing.
func ladoGradleSetProperties(opts string, files []string) map[string]bool {
	set := map[string]bool{}
	for _, field := range strings.Fields(opts) {
		name, _, _ := strings.Cut(strings.TrimPrefix(strings.Trim(field, `"'`), "-D"), "=")
		if name == ladoGradleRegistryProperty || name == ladoGradleIdleProperty {
			set[name] = true
		}
	}
	for _, file := range files {
		for name := range ladoGradlePropertiesIn(file) {
			set[name] = true
		}
	}
	return set
}

// ladoGradlePropertiesIn reads the daemon properties a gradle.properties
// file sets. It reads only a regular file, at most ladoGradlePropertiesMax
// bytes.
func ladoGradlePropertiesIn(path string) map[string]bool {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(file, ladoGradlePropertiesMax))
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' || line[0] == '!' {
			continue
		}
		key := line
		if i := strings.IndexAny(line, "=: \t"); i >= 0 {
			key = line[:i]
		}
		if key == ladoGradleRegistryProperty || key == ladoGradleIdleProperty {
			set[key] = true
		}
	}
	return set
}
