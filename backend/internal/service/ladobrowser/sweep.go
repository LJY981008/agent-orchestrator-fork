package ladobrowser

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// DefaultGrace is how long a session folder stays after its last use even
// when its session reads as ended, as ladosetup's config homes do: a restore
// can run the browser before it marks the session live again.
const DefaultGrace = 10 * time.Minute

// closeAllTimeout bounds one close-all.
const closeAllTimeout = 30 * time.Second

// ErrAliveUnknown is what an Alive check returns where it cannot tell.
var ErrAliveUnknown = errors.New("this system cannot tell whether a process uses the LADO browser folder")

// Sessions lists AO's sessions.
type Sessions interface {
	ListAllSessions(ctx context.Context) ([]domain.SessionRecord, error)
}

// RunFunc runs node with args in dir with env, the whole environment.
type RunFunc func(ctx context.Context, dir string, env []string, args ...string) error

// AliveFunc reports whether a process still uses dir. An error means it
// cannot tell.
type AliveFunc func(ctx context.Context, dir string) (bool, error)

// Sweeper closes and removes the browser folders that ended sessions left.
type Sweeper struct {
	DataDir  string
	Sessions Sessions
	// Run runs close-all; nil skips it.
	Run RunFunc
	// Alive checks for processes left; nil uses DefaultAlive.
	Alive AliveFunc
	// Environ is the environment LaunchPlan starts from.
	Environ []string
	Clock   func() time.Time
	// Grace is DefaultGrace when zero.
	Grace time.Duration
	Log   *slog.Logger

	// mu serialises Sweep calls and guards unknown.
	mu sync.Mutex
	// unknown holds, by key, the last use of each folder that Alive could not
	// judge after its close-all, so later sweeps skip close-all and the
	// warning until the folder is used again.
	unknown map[string]time.Time
}

// SweepResult names the session folders (by key) one Sweep removed and kept.
type SweepResult struct {
	Removed []string
	Kept    []string
}

var sessionKeyPattern = regexp.MustCompile(`^[0-9a-f]{12}$`)

// Sweep looks at each folder under <DataDir>/lado/browser whose session ended
// or no longer exists and whose last use is older than Grace. It runs
// close-all there with the session's LaunchPlan environment and working
// folder, logging the result without trusting it (Playwright exits 0 even
// when it reached no browser), then removes the folder only when Alive says
// no process uses it: a folder still in use, or one Alive cannot judge,
// stays for the next sweep. A folder Alive cannot judge runs close-all and
// logs its warning once per use: later sweeps that find the same last use
// skip both, as Windows and macOS would otherwise start node and warn for
// every ended session's folder on every sweep. Folders of live sessions, folders within Grace,
// links and names that are not session keys stay untouched, and nothing
// outside <DataDir>/lado/browser is touched.
func (s *Sweeper) Sweep(ctx context.Context) (SweepResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res SweepResult
	root := domain.LadoBrowserRoot(s.DataDir)
	if root == "" {
		return res, nil
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return res, nil
	}
	if err != nil {
		return res, errors.Errorf("read the LADO browser folder: %w", err)
	}
	if s.Sessions == nil {
		return res, errors.New("the LADO browser sweeper cannot list AO's sessions")
	}
	records, err := s.Sessions.ListAllSessions(ctx)
	if err != nil {
		return res, errors.Errorf("list AO's sessions: %w", err)
	}
	live := map[string]bool{}
	for _, rec := range records {
		if !rec.IsTerminated {
			live[domain.LadoBrowserSessionKey(rec.ID)] = true
		}
	}
	now := s.now()
	grace := s.Grace
	if grace <= 0 {
		grace = DefaultGrace
	}
	var errs []error
	unknown := map[string]time.Time{}
	defer func() { s.unknown = unknown }()
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		key := e.Name()
		if !sessionKeyPattern.MatchString(key) || e.Type()&fs.ModeSymlink != 0 || !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, key)
		use := lastUse(dir)
		if live[key] || now.Sub(use) < grace {
			res.Kept = append(res.Kept, key)
			continue
		}
		seen, ok := s.unknown[key]
		settled := ok && seen.Equal(use)
		if !settled {
			s.closeAll(ctx, key, dir)
		}
		alive, err := s.alive(ctx, dir)
		if err != nil {
			if settled {
				s.log().Debug("LADO still keeps an ended session's browser folder it cannot judge", "key", key, "dir", dir, "err", err)
			} else {
				s.log().Warn("LADO keeps an ended session's browser folder: it cannot tell whether a browser still uses it", "key", key, "dir", dir, "err", err)
			}
			unknown[key] = use
			res.Kept = append(res.Kept, key)
			continue
		}
		if alive {
			s.log().Warn("LADO keeps an ended session's browser folder: a process still uses it", "key", key, "dir", dir)
			res.Kept = append(res.Kept, key)
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			errs = append(errs, errors.Errorf("remove the LADO browser folder %s: %w", dir, err))
			res.Kept = append(res.Kept, key)
			continue
		}
		s.log().Info("LADO removed an ended session's browser folder", "key", key, "dir", dir)
		res.Removed = append(res.Removed, key)
	}
	return res, errors.Join(errs...)
}

// closeAll runs close-all for the folder's session when the Playwright CLI is
// installed and the folder still fixes Playwright's workspace: without its
// .playwright folder, Playwright would look further up for one and could
// close browsers of another workspace.
func (s *Sweeper) closeAll(ctx context.Context, key, dir string) {
	if s.Run == nil {
		return
	}
	script := CLIScript(s.DataDir)
	if _, err := os.Stat(script); err != nil {
		return
	}
	if info, err := os.Lstat(filepath.Join(dir, workspaceMarker)); err != nil || !info.IsDir() {
		s.log().Info("LADO skips close-all for a browser folder without its .playwright folder", "key", key)
		return
	}
	if _, err := os.Lstat(filepath.Join(dir, workspaceMarker, configFile)); err == nil {
		s.log().Warn("LADO skips close-all for a browser folder holding a Playwright config file", "key", key)
		return
	}
	plan := planForDir(s.DataDir, dir, s.Environ)
	session := readSessionID(dir)
	runCtx, cancel := context.WithTimeout(ctx, closeAllTimeout)
	defer cancel()
	args := append(append([]string(nil), plan.NodeArgs...), "close-all")
	if err := s.Run(runCtx, plan.Cwd, plan.Env, args...); err != nil {
		s.log().Info("LADO close-all for an ended session's browser folder failed", "key", key, "session", session, "err", err)
		return
	}
	s.log().Info("LADO ran close-all for an ended session's browser folder", "key", key, "session", session)
}

func (s *Sweeper) alive(ctx context.Context, dir string) (bool, error) {
	if s.Alive != nil {
		return s.Alive(ctx, dir)
	}
	return DefaultAlive(ctx, dir)
}

func (s *Sweeper) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

func (s *Sweeper) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.New(slog.DiscardHandler)
}

// lastUse is when the wrapper last prepared dir: its session file's time, or
// the folder's own when that file is missing.
func lastUse(dir string) time.Time {
	if info, err := os.Lstat(filepath.Join(dir, sessionFile)); err == nil {
		return info.ModTime()
	}
	if info, err := os.Lstat(dir); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

// readSessionID is the session id the folder's session file holds.
func readSessionID(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, sessionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
