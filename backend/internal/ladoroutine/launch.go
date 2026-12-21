package ladoroutine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/sessionartifacts"
)

// launchVersion is the version of the AO_LADO_ROUTINE value.
const launchVersion = 1

// launchValue is the AO_LADO_ROUTINE value before encoding: compact JSON,
// then base64url without padding.
type launchValue struct {
	V           int      `json:"v"`
	Extra       []string `json:"extra"`
	ArtifactDir string   `json:"artifactDir"`
}

// EncodeLaunch is the AO_LADO_ROUTINE value of an execution worker: the
// project's settings and the worker's artifact folder. It is "" when the
// settings turn the auto-approval off, and then the variable is not set.
func EncodeLaunch(s domain.LadoRoutineSettings, artifactDir string) string {
	if s.Disabled {
		return ""
	}
	extra := s.Normalized().ExtraCommands
	if extra == nil {
		extra = []string{}
	}
	b, err := json.Marshal(launchValue{V: launchVersion, Extra: extra, ArtifactDir: artifactDir})
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Launch is what an execution worker was started with.
type Launch struct {
	Settings    domain.LadoRoutineSettings
	ArtifactDir string
}

// ForLaunch reads a session's launch environment. It returns false, so every
// request goes to the developer, unless the session is a LADO execution
// worker (AO_LADO_WORKER=1) with a valid AO_LADO_ROUTINE value.
func ForLaunch(env map[string]string) (Launch, bool) {
	if env[domain.LadoWorkerEnv] != "1" {
		return Launch{}, false
	}
	raw := env[domain.LadoRoutineEnv]
	if raw == "" {
		return Launch{}, false
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return Launch{}, false
	}
	var v launchValue
	if err := json.Unmarshal(b, &v); err != nil || v.V != launchVersion {
		return Launch{}, false
	}
	if v.ArtifactDir != "" && !filepath.IsAbs(v.ArtifactDir) {
		return Launch{}, false
	}
	s := domain.LadoRoutineSettings{ExtraCommands: v.Extra}
	if len(s.Validate()) > 0 {
		return Launch{}, false
	}
	return Launch{Settings: s.Normalized(), ArtifactDir: v.ArtifactDir}, true
}

// Decide decides a request of the worker l describes: its settings and
// artifact folder fill in.
func (l Launch) Decide(in Input) Decision {
	in.Settings = l.Settings
	in.ArtifactDir = l.ArtifactDir
	return Decide(in)
}

// ArtifactDir is a session's artifact folder under the daemon's data dir.
func ArtifactDir(dataDir string, id domain.SessionID) string {
	return sessionartifacts.Dir(dataDir, id)
}

// Sink stores auto-approval records.
type Sink interface {
	RecordLadoAutoApproval(ctx context.Context, a domain.LadoAutoApproval) error
}

var (
	sinkMu sync.RWMutex
	sink   Sink
)

// SetSink sets where Record stores; nil stops recording. The daemon sets it
// once at start.
func SetSink(s Sink) {
	sinkMu.Lock()
	defer sinkMu.Unlock()
	sink = s
}

// daemonPort is the port the AO daemon serves its API on; 0 means unknown.
var daemonPort atomic.Int64

// SetDaemonPort tells the rules which local port is the AO daemon's, so a
// worker's browser does not open the daemon's API without a question. The
// daemon sets it at start, next to SetSink, and again when its server bound
// another port than the configured one; while it is unknown every address
// asks.
func SetDaemonPort(port int) {
	daemonPort.Store(int64(port))
}

func currentDaemonPort() int {
	return int(daemonPort.Load())
}

// recordTimeout bounds one store write so a slow store never holds up the
// allowed request.
const recordTimeout = 5 * time.Second

// Record stores one auto-approval. A failure is logged and never blocks the
// request: the approval stands whether or not it was recorded.
func Record(ctx context.Context, a domain.LadoAutoApproval) {
	sinkMu.RLock()
	s := sink
	sinkMu.RUnlock()
	if s == nil {
		return
	}
	a.Command = domain.ClipLadoAutoApprovalCommand(a.Command)
	if a.CreatedAt.IsZero() {
		a.CreatedAt = time.Now().UTC()
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := s.RecordLadoAutoApproval(ctx, a); err != nil {
		slog.Default().Warn("lado routine: auto-approval record failed",
			"session", string(a.SessionID), "category", string(a.Category), "error", err)
	}
}

// shells are the shells whose "-c" wrapper UnwrapShell strips.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true}

// UnwrapShell strips the shell wrapper Codex puts around a command,
// `/bin/zsh -lc '<command>'` or `bash -c '<command>'`, and returns the
// command. It returns false when the command is not exactly one such
// wrapper; the caller then decides the command as it is, which asks.
func UnwrapShell(command string) (string, bool) {
	pieces, err := SplitCommand(command)
	if err != nil || len(pieces) != 1 {
		return "", false
	}
	p := pieces[0]
	if len(p.Env) > 0 || len(p.Redirects) > 0 || p.Stdin != nil || len(p.Words) != 3 {
		return "", false
	}
	sh, flag, script := p.Words[0], p.Words[1], p.Words[2]
	if sh.Expanded || sh.Quoted || !shells[filepath.Base(sh.Text)] {
		return "", false
	}
	if dir := filepath.Dir(sh.Text); sh.Text != filepath.Base(sh.Text) && dir != "/bin" && dir != "/usr/bin" {
		return "", false
	}
	if flag.Quoted || (flag.Text != "-c" && flag.Text != "-lc") {
		return "", false
	}
	if script.Expanded || script.HeredocSubst {
		return "", false
	}
	return script.Text, true
}
