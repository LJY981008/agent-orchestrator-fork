package daemon

// LADO fork (issue #257): an execution worker's CPU cap and its heavy runs'
// machine-wide turn. The daemon removes the three marks from its own
// environment, which every session's environment is merged over
// (processenv.Merge), gives the session manager the cap and each worker's
// plan test commands, and keeps the turn's policy file in step with the
// setting: at start and on every watch pass, so a removed file comes back
// and a changed setting reaches running workers at their next heavy run.
// The watch and the queue read the turn board (ladoheavy.Board) to keep
// waiting workers out of stalls and deadlines. Each wire fails quietly when
// it is missing, so lado_heavy_wiring_test.go checks them.

import (
	"context"
	"log/slog"
	"os"
	"runtime"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ladoheavy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoqueue"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladowatch"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoHeavyWaitKeep is how long the record of a session's waits for a turn
// stays after its last wait: longer than any run's deadline, which the queue
// moves by the time waited.
const ladoHeavyWaitKeep = 7 * 24 * time.Hour

// ladoHeavyNumCPU is the machine's processor count the automatic cap and turn
// count are sized by. Tests replace it.
var ladoHeavyNumCPU = runtime.NumCPU

// ladoHeavyMarks are the variables a LADO worker's launch or turn carries and
// the daemon itself must never hand on.
var ladoHeavyMarks = []string{domain.LadoHeavyEnv, domain.LadoHeavyTurnEnv, domain.LadoCPULimitEnv}

// ladoHeavySessions is the session manager's side of the cap and the turn.
type ladoHeavySessions interface {
	SetLadoCPULimit(sessionmanager.LadoCPULimitSource)
	SetLadoHeavy(sessionmanager.LadoHeavySource)
}

// ladoHeavySettings reads the dispatch settings that hold the cap and the
// turn count.
type ladoHeavySettings interface {
	LadoDispatchSettings(ctx context.Context) (domain.LadoDispatchSettings, error)
}

// ladoHeavyPlans finds the pinned plan of a LADO run's session.
type ladoHeavyPlans interface {
	RunPlan(ctx context.Context, rec domain.SessionRecord) (ladotask.RunPlan, bool, error)
}

// A signature that drifts fails the build rather than leaving every worker
// uncapped, or its heavy runs out of turn, at run time.
var (
	_ ladoHeavySessions   = (*sessionmanager.Manager)(nil)
	_ ladoHeavySettings   = (*sqlite.Store)(nil)
	_ ladoHeavyPlans      = ladotask.RunPlans{}
	_ ladowatch.HeavyRuns = ladoheavy.Board{}
	_ ladoqueue.HeavyRuns = ladoheavy.Board{}
)

// wireLadoHeavy removes the marks from the daemon's own environment and
// gives the session manager the cap and each worker's plan test commands.
// Call it before anything spawns or restores.
func wireLadoHeavy(cfg config.Config, sessions any, store *sqlite.Store, log *slog.Logger) {
	wireLadoHeavyTo(sessions, store, ladotask.RunPlans{Store: store, Blobs: ladoblob.New(cfg.StateDir), DataDir: cfg.DataDir}, log)
}

// wireLadoHeavyTo is wireLadoHeavy with the plan reader given, so a test can
// see what the session manager gets.
func wireLadoHeavyTo(sessions any, store ladoHeavySettings, plans ladoHeavyPlans, log *slog.Logger) {
	for _, name := range ladoHeavyMarks {
		if err := os.Unsetenv(name); err != nil {
			log.Warn("LADO could not remove a worker mark from the daemon's environment", "name", name, "err", err)
		}
	}
	manager, ok := sessions.(ladoHeavySessions)
	if !ok {
		log.Error("LADO cannot cap its workers' CPU or hold their heavy runs to a turn: the session manager takes neither")
		return
	}
	manager.SetLadoCPULimit(func(ctx context.Context) (int, error) {
		settings, err := store.LadoDispatchSettings(ctx)
		if err != nil {
			return 0, err
		}
		return settings.CPULimitFor(ladoHeavyNumCPU()), nil
	})
	manager.SetLadoHeavy(func(ctx context.Context, rec domain.SessionRecord) ([]string, error) {
		plan, ok, err := plans.RunPlan(ctx, rec)
		if err != nil || !ok {
			return nil, err
		}
		return plan.Plan.TestCommands, nil
	})
}

// ladoHeavyBoard is the turn board of the daemon's data folder, which the
// watch and the queue read.
func ladoHeavyBoard(cfg config.Config) ladoheavy.Board {
	return ladoheavy.Board{DataDir: cfg.DataDir}
}

// ladoHeavyPolicy keeps the turn's policy file in step with the setting and
// clears what dead runs left on the board.
type ladoHeavyPolicy struct {
	dataDir string
	store   ladoHeavySettings
	now     func() time.Time
	log     *slog.Logger
}

func newLadoHeavyPolicy(cfg config.Config, store ladoHeavySettings, log *slog.Logger) *ladoHeavyPolicy {
	return &ladoHeavyPolicy{dataDir: cfg.DataDir, store: store, now: time.Now, log: log}
}

// sync writes the policy file from the setting and prunes the board. A
// setting that cannot be read leaves the file as it is; a failure is logged
// and tried again on the next pass.
func (p *ladoHeavyPolicy) sync(ctx context.Context) {
	if p == nil {
		return
	}
	settings, err := p.store.LadoDispatchSettings(ctx)
	if err != nil {
		if ctx.Err() == nil {
			p.log.Warn("LADO could not read how many heavy runs may run at once; the turn keeps its last policy", "err", err)
		}
	} else if err := ladoheavy.WritePolicy(p.dataDir, ladoheavy.Policy{MaxRuns: settings.HeavyRunsFor(ladoHeavyNumCPU())}); err != nil {
		p.log.Warn("LADO could not write the heavy run policy; the turn keeps its last policy", "err", err)
	}
	if err := (ladoheavy.Board{DataDir: p.dataDir}).Prune(p.now().Add(-ladoHeavyWaitKeep)); err != nil {
		p.log.Warn("LADO could not clear what finished heavy runs left", "err", err)
	}
}
