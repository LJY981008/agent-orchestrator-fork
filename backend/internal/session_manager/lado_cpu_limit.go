package sessionmanager

// LADO fork (issue #257): the mark that caps how much CPU a LADO execution
// worker may use, and the build tools' own parallelism settings to match.
// The chat host and `ao agent-process supervise` read domain.LadoCPULimitEnv,
// cap themselves before they start the agent (internal/ladopriority) and
// remove the mark, so the agent and the builds and tests it runs share the
// cap without the mark. The tool settings stay in the environment: a tool
// that sizes its pool by the processor count, not by the cgroup's quota,
// would otherwise start more workers than the cap lets run. Only the ones
// measured to work are set (docs/work-history/2026-12-28-lado-heavy-runs.md).

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const (
	// ladoGradleOptsEnv carries the Gradle client's JVM options. A
	// -Dorg.gradle.workers.max there bounds the build's workers and test
	// forks, also on a daemon that was already running.
	ladoGradleOptsEnv    = "GRADLE_OPTS"
	ladoGradleWorkersMax = "-Dorg.gradle.workers.max="
	// ladoGoMaxProcsEnv bounds the threads a Go build or test runs code on.
	ladoGoMaxProcsEnv = "GOMAXPROCS"
)

// ladoDaemonGetenv reads the daemon's own environment, which a launch
// inherits for every key its environment map does not set. Tests replace it.
var ladoDaemonGetenv = os.Getenv

// LadoCPULimitSource returns how many cores a LADO execution worker may use
// (domain.LadoDispatchSettings.CPULimitFor on this machine). 0 leaves the
// worker uncapped, and so does an error.
type LadoCPULimitSource func(ctx context.Context) (int, error)

// SetLadoCPULimit installs the source of the worker CPU cap. The daemon calls
// it before anything can spawn; nil starts every session uncapped.
func (m *Manager) SetLadoCPULimit(src LadoCPULimitSource) {
	m.ladoCPULimit = src
}

// applyLadoCPULimitEnv marks env when id is a LADO execution worker
// (domain.IsLadoRunClientRequestID: single, part, merge, conflict resolution
// and integration) and the cap resolves to a core count above 0, and bounds
// the build tools' parallelism to it. The mark is removed first, so a
// project's or the daemon's environment can never set it. Plan, review and
// check sessions are read-only and run no builds; they, an orchestrator, an
// automation and a person's session start without the mark or any tool
// setting. A record or cap that cannot be read leaves the worker uncapped;
// the start goes on.
func (m *Manager) applyLadoCPULimitEnv(ctx context.Context, id domain.SessionID, env map[string]string) {
	if env == nil {
		return
	}
	deleteProtectedEnv(env, domain.LadoCPULimitEnv, envKeysCaseInsensitive)
	if m.ladoCPULimit == nil {
		return
	}
	rec, err := m.getRecord(ctx, id)
	if err != nil {
		m.logger.Warn("LADO could not read a session to cap its CPU; it starts uncapped",
			"sessionID", id, "err", err)
		return
	}
	if !domain.IsLadoRunClientRequestID(rec.ClientRequestID) {
		return
	}
	limit, err := m.ladoCPULimit(ctx)
	if err != nil {
		m.logger.Warn("LADO could not read the worker CPU cap; the worker starts uncapped",
			"sessionID", id, "err", err)
		return
	}
	if limit <= 0 {
		return
	}
	limit = min(limit, domain.LadoMaxWorkerCPULimit)
	setProtectedEnv(env, domain.LadoCPULimitEnv, strconv.Itoa(limit), envKeysCaseInsensitive)
	applyLadoToolLimits(env, limit, envKeysCaseInsensitive)
}

// applyLadoToolLimits bounds the measured build tools to limit cores. A value
// the project or the daemon already gives is kept: GRADLE_OPTS gets the
// option appended, since Gradle takes the last one, and a smaller workers.max
// or GOMAXPROCS already there is left as it is. A GOMAXPROCS that is not a
// whole number is not touched.
func applyLadoToolLimits(env map[string]string, limit int, caseInsensitive bool) {
	want := strconv.Itoa(limit)
	opts := ladoInheritedEnv(env, ladoGradleOptsEnv, caseInsensitive)
	if n, ok := lastGradleWorkersMax(opts); !ok || n < 1 || n > limit {
		setProtectedEnv(env, ladoGradleOptsEnv, strings.TrimSpace(opts+" "+ladoGradleWorkersMax+want), caseInsensitive)
	}
	procs := strings.TrimSpace(ladoInheritedEnv(env, ladoGoMaxProcsEnv, caseInsensitive))
	if procs == "" {
		setProtectedEnv(env, ladoGoMaxProcsEnv, want, caseInsensitive)
	} else if n, err := strconv.Atoi(procs); err == nil && (n < 1 || n > limit) {
		setProtectedEnv(env, ladoGoMaxProcsEnv, want, caseInsensitive)
	}
}

// ladoInheritedEnv is the value key will have in the launched process: env's
// when it sets the key, else the daemon's.
func ladoInheritedEnv(env map[string]string, key string, caseInsensitive bool) string {
	if value, ok := env[key]; ok {
		return value
	}
	if caseInsensitive {
		for existing, value := range env {
			if strings.EqualFold(existing, key) {
				return value
			}
		}
	}
	return ladoDaemonGetenv(key)
}

// lastGradleWorkersMax returns the value of the last
// -Dorg.gradle.workers.max= in GRADLE_OPTS, the one Gradle uses.
func lastGradleWorkersMax(opts string) (int, bool) {
	found, value := false, 0
	for _, field := range strings.Fields(opts) {
		raw, ok := strings.CutPrefix(strings.Trim(field, `"'`), ladoGradleWorkersMax)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil {
			n = 0
		}
		found, value = true, n
	}
	return value, found
}
