// Package ladosetup is LADO's local setup service (docs/LJY-PRD/HARNESS.md
// §9). It lists the developer's Claude Code and Codex setup and the setup
// files of the registered projects, says for each entry whether LADO can
// adopt it and why not, and finds what runs those tools now.
//
// The service never looks up a home or a tool folder itself: the daemon
// passes every path in Deps, so tests run against temporary homes and never
// reach the developer's real ~/.claude, ~/.claude.json or ~/.codex.
package ladosetup

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"os"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
)

// Store keeps the setup LADO manages. *sqlite.Store implements it.
type Store interface {
	ListLiveLadoSetupItems(ctx context.Context) ([]domain.LadoSetupItemWithVersion, error)
	LadoSetupItem(ctx context.Context, id domain.LadoSetupItemID) (domain.LadoSetupItem, []domain.LadoSetupItemVersion, bool, error)
	AddLadoSetupItemVersion(ctx context.Context, itemID domain.LadoSetupItemID, baseVersion int, version domain.LadoSetupItemVersion, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error
	ListLadoSetupAdoptions(ctx context.Context) ([]domain.LadoSetupAdoption, error)
	LadoSetupAdoption(ctx context.Context, id domain.LadoSetupAdoptionID) (domain.LadoSetupAdoption, bool, error)
	ListLadoSetupItemsForAdoption(ctx context.Context, id domain.LadoSetupAdoptionID) ([]domain.LadoSetupItem, error)
	// An adoption is recorded pending with its proof before it removes an
	// original, and completed, partial or abandoned after.
	BeginLadoSetupAdoption(ctx context.Context, adoption domain.LadoSetupAdoption, proof *domain.LadoPresenceProof) error
	CompleteLadoSetupAdoption(ctx context.Context, adoption domain.LadoSetupAdoption, items []domain.LadoSetupItem, versions []domain.LadoSetupItemVersion, event domain.LadoAuditEvent) error
	AbandonLadoSetupAdoption(ctx context.Context, id domain.LadoSetupAdoptionID) error
	MarkLadoSetupAdoptionPartial(ctx context.Context, id domain.LadoSetupAdoptionID, message string) error
	MarkInterruptedLadoSetupAdoptions(ctx context.Context, message string) (int64, error)
	LadoPresenceProofUsed(ctx context.Context, nonce string) (bool, error)
	RestoreLadoSetupAdoption(ctx context.Context, id domain.LadoSetupAdoptionID, report json.RawMessage, at time.Time, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error
	AppendLadoAuditEvent(ctx context.Context, ev domain.LadoAuditEvent) (domain.LadoAuditEvent, error)
	ListLadoSetupGlobalBindings(ctx context.Context) ([]domain.LadoSetupBinding, error)
	ListLadoSetupBindings(ctx context.Context, scope domain.LadoRuleScope, scopeID string) ([]domain.LadoSetupBinding, error)
	LadoSetupVersionsForClientRequest(ctx context.Context, clientRequestID string) ([]domain.LadoSetupItemWithVersion, bool, error)
	LadoSetupPinnedAt(ctx context.Context, clientRequestID string) (time.Time, bool, error)
	ListLiveLadoConflictAcceptances(ctx context.Context) ([]domain.LadoConflictAcceptance, error)
	CreateLadoSetupItem(ctx context.Context, item domain.LadoSetupItem, version domain.LadoSetupItemVersion, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error
	DeleteLadoSetupItem(ctx context.Context, id domain.LadoSetupItemID, at time.Time, event domain.LadoAuditEvent) error
	CountLadoSetupItemPins(ctx context.Context, id domain.LadoSetupItemID) (int, error)
	SetLadoSetupBinding(ctx context.Context, b domain.LadoSetupBinding, inherit bool, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error
	AcceptLadoConflict(ctx context.Context, a domain.LadoConflictAcceptance, event domain.LadoAuditEvent) error
	RevokeLadoConflictAcceptance(ctx context.Context, id domain.LadoConflictAcceptanceID, at time.Time, event domain.LadoAuditEvent) error
	// LadoTask reads the task a binding or an acceptance names, and a
	// repository split's cleanup and revert tasks.
	LadoTask(ctx context.Context, id domain.LadoTaskID) (domain.LadoTask, bool, error)

	// Repository harness splits (issue #119, repo_split*.go).
	CreateLadoSetupRepoSplit(ctx context.Context, split domain.LadoSetupRepoSplit, entries []domain.LadoSetupRepoSplitEntry, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error
	LadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID) (domain.LadoSetupRepoSplit, []domain.LadoSetupRepoSplitEntry, bool, error)
	ListLadoSetupRepoSplits(ctx context.Context, projectID domain.ProjectID) ([]domain.LadoSetupRepoSplit, error)
	ListOpenLadoSetupRepoSplits(ctx context.Context) ([]domain.LadoSetupRepoSplit, error)
	SetLadoSetupRepoSplitTask(ctx context.Context, id domain.LadoSetupRepoSplitID, taskID domain.LadoTaskID, at time.Time) error
	SetLadoSetupRepoSplitRevertTask(ctx context.Context, id domain.LadoSetupRepoSplitID, taskID domain.LadoTaskID, at time.Time) error
	SetLadoSetupRepoSplitError(ctx context.Context, id domain.LadoSetupRepoSplitID, message string, at time.Time) error
	SetLadoSetupRepoSplitEntryConnector(ctx context.Context, id domain.LadoSetupRepoSplitID, position int, connectorID string) error
	SkipLadoSetupRepoSplitEntry(ctx context.Context, id domain.LadoSetupRepoSplitID, position int, reason domain.LadoSetupRepoSplitReason, event domain.LadoAuditEvent) error
	ActivateLadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, items []domain.LadoSetupItemWithVersion, entries []domain.LadoSetupRepoSplitEntry, event domain.LadoAuditEvent) error
	AbandonLadoSetupRepoSplit(ctx context.Context, id domain.LadoSetupRepoSplitID, reason domain.LadoSetupRepoSplitAbandonReason, at time.Time, event domain.LadoAuditEvent) error
	BeginLadoSetupRepoSplitRevert(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, event domain.LadoAuditEvent, proof *domain.LadoPresenceProof) error
	CancelLadoSetupRepoSplitRevert(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, event domain.LadoAuditEvent) error
	CompleteLadoSetupRepoSplitRevert(ctx context.Context, id domain.LadoSetupRepoSplitID, at time.Time, event domain.LadoAuditEvent) error
}

// SplitTasks creates the LADO tasks of repository harness splits (issue
// #119): the cleanup task whose PR removes the moved entries from the
// repository, and the revert task whose PR puts them back. The daemon
// adapts the LADO task service to it.
type SplitTasks interface {
	// SetupSplitReady checks that the project is in LADO mode with a
	// connected repository. It returns the API errors LADO_MODE_OFF and
	// LADO_REPOSITORY_NOT_CONNECTED, or nil.
	SetupSplitReady(ctx context.Context, project domain.ProjectID) error
	// CreateSetupSplitTask creates the task and requests its plan. A task
	// whose issue or link LADO could not confirm comes back with its id and
	// the error (LADO_ISSUE_CREATE_UNCONFIRMED, LADO_TASK_LINK_FAILED); any
	// other failure has no id.
	CreateSetupSplitTask(ctx context.Context, req SplitTaskRequest) (domain.LadoTaskID, error)
}

// SplitTaskKind is which task of a split SplitTasks creates.
type SplitTaskKind string

// Split task kinds.
const (
	SplitTaskCleanup SplitTaskKind = "cleanup"
	SplitTaskRevert  SplitTaskKind = "revert"
)

// SplitTaskRequest is what a split's task is about. It never holds the
// moved content: the issue names paths, keys and hashes only.
type SplitTaskRequest struct {
	Kind  SplitTaskKind
	Split domain.LadoSetupRepoSplit
	// Entries are the moved entries: all of them for a cleanup, the active
	// ones for a revert.
	Entries []SplitTaskEntry
}

// SplitTaskEntry is one entry a split task removes or puts back.
type SplitTaskEntry struct {
	Target            domain.LadoSetupRepoSplitTarget
	Tool              domain.LadoSetupTool
	Kind              domain.LadoSetupKind
	Name              string
	RepoPath          string
	Key               string
	OriginalSHA256    string
	InstructionTarget domain.LadoSetupInstructionTarget
	ConnectorKey      string
	// A revert entry that changed in LADO since the move has Changed set,
	// with the version it has now, the sha256 of its current content and the
	// local file (0600, on this computer) that holds that content. One that
	// did not change goes back as git show <base commit>:<RepoPath> has it.
	Version       int
	Changed       bool
	CurrentSHA256 string
	LocalPath     string
}

// ProjectInstructions reads and writes a project's instructions, the
// agentRules and orchestratorRules a split's moved instruction files become
// blocks of. The daemon adapts project.Service (SetInstructions) to it. A
// nil field of SetProjectRules keeps that field.
type ProjectInstructions interface {
	ProjectRules(ctx context.Context, project domain.ProjectID) (agentRules, orchestratorRules string, err error)
	SetProjectRules(ctx context.Context, project domain.ProjectID, agentRules, orchestratorRules *string) error
}

// ProjectConnectors checks, lists, creates and deletes AO connectors, which
// a split's moved .mcp.json servers become. *connectors.Service implements
// it: LadoValidate returns connectors.ErrLadoConnectorUnsupported and
// ErrLadoConnectorKeyTaken.
type ProjectConnectors interface {
	LadoValidate(ctx context.Context, in connectors.Input) (string, error)
	List(ctx context.Context) ([]connectors.Connector, error)
	Create(ctx context.Context, in connectors.Input) (connectors.Connector, error)
	Delete(ctx context.Context, ref string) error
}

// repoSplitPorts are the ports of repository harness splits.
type repoSplitPorts struct {
	tasks        SplitTasks
	instructions ProjectInstructions
	connectors   ProjectConnectors
}

func (p repoSplitPorts) ready() bool {
	return p.tasks != nil && p.instructions != nil && p.connectors != nil
}

// Policy finds what a setup change reaches: the LADO projects whose rules
// and setup it changes and the approved tasks it sends back to review. It
// also tells the rules' permission ceiling, which the app's list of
// conflicts compares a default permission mode with. *ladopolicy.Service
// implements it.
type Policy interface {
	ImpactOfSetupChange(ctx context.Context, change ladopolicy.SetupChange) (ladopolicy.Impact, error)
	Ceiling(ctx context.Context) (domain.PermissionMode, error)
}

// Blobs keeps the content of setup item versions. *ladoblob.Store
// implements it.
type Blobs interface {
	Put(data []byte) (string, error)
	Get(sum string, limit int64) ([]byte, error)
}

// Projects lists AO's registered projects and a workspace project's child
// repositories. *sqlite.Store implements it.
type Projects interface {
	ListProjects(ctx context.Context) ([]domain.ProjectRecord, error)
	ListWorkspaceRepos(ctx context.Context, projectID string) ([]domain.WorkspaceRepoRecord, error)
}

// Sessions lists AO's sessions and reads one. *sqlite.Store implements it.
type Sessions interface {
	ListAllSessions(ctx context.Context) ([]domain.SessionRecord, error)
	GetSession(ctx context.Context, id domain.SessionID) (domain.SessionRecord, bool, error)
}

// Deps wires a Service. Every path is the daemon's: an empty one lists
// nothing for that tool, as when the folder does not exist.
type Deps struct {
	// Store reads the managed items and the adoptions. Without it the
	// inventory has neither.
	Store Store
	Blobs Blobs
	// StateDir is AO's state dir. LADO keeps its managed folder, backups and
	// session config homes under <StateDir>/lado.
	StateDir string
	// ClaudeDir is the computer's own Claude folder ($CLAUDE_CONFIG_DIR or
	// ~/.claude), ClaudeJSON Claude's global config (~/.claude.json, or the
	// .claude.json inside $CLAUDE_CONFIG_DIR) and CodexHome the Codex folder
	// ($CODEX_HOME or ~/.codex).
	ClaudeDir  string
	ClaudeJSON string
	CodexHome  string
	// ClaudeDirFromEnv reports that ClaudeDir came from CLAUDE_CONFIG_DIR.
	ClaudeDirFromEnv bool
	// AOHooks are the hooks AO's agent adapters install, part of the AO
	// system layer (CurrentAOSystem) and of the hook conflict checks.
	AOHooks AOHooks
	// GOOS is the OS the daemon runs on, which decides whether adoption is
	// allowed (domain.LadoSetupDeliveryVerified); empty uses runtime.GOOS.
	GOOS string
	// Projects lists the projects whose main checkouts the inventory reads.
	// Without it no project is read.
	Projects Projects
	// Sessions lists AO's sessions, whose live Claude Code and Codex ones
	// hold adoption and restore back, and whose ended ones lose their config
	// homes. RunningTools and CleanupHomes refuse to answer without it, and
	// ReviewerSection reads the reviewer's worker from it.
	Sessions Sessions
	// KeepHomePaths names paths whose session config homes CleanupHomes
	// keeps even after their session ended: the Claude in Chrome native host
	// manifests and the scripts they point at (#185). CleanupHomes calls it
	// once per run; nil keeps nothing.
	KeepHomePaths func(ctx context.Context) []string
	// Processes lists the computer's processes; nil uses procmem.Snapshot.
	Processes func(ctx context.Context) ([]procmem.Process, error)
	// ReferenceLimits bound reading a project's repositories for
	// ReferenceList and SkillList (#239); zero values use 5 seconds for the
	// whole list and 4 repositories at a time.
	ReferenceLimits ReferenceLimits
	// DevIgnoreProcesses leaves the processes out of RunningTools, for labs
	// that run the daemon inside a Claude Code or Codex session. The daemon
	// sets it from AO_LADO_DEV_SETUP_IGNORE_PROCESSES=1.
	DevIgnoreProcesses bool
	// Clock stamps scans; nil uses time.Now.
	Clock func() time.Time
	// NewID returns a new unique id; nil uses uuid.NewString.
	NewID func() string
	Log   *slog.Logger
}

// Service lists the local setup and keeps the last list.
type Service struct {
	deps Deps
	// scanning admits one scan at a time, and writing one change of the
	// setup, such as an adoption. A caller that waits can give up with its
	// context.
	scanning chan struct{}
	writing  chan struct{}
	// ops change the original locations.
	ops fileOps
	// onStage and afterBackup let tests watch an adoption: onStage hears
	// each stage start, and afterBackup runs between writing the backup and
	// reading it back.
	onStage     func(stage string)
	afterBackup func(dir string)

	mu sync.Mutex
	// last is the last scan, nil before the first.
	last *Inventory
	// policy finds what a change reaches; nil until SetPolicy.
	policy Policy
	// split are the ports of repository harness splits; unset until
	// SetRepoSplitPorts.
	split repoSplitPorts
	// repoRefs keeps each repository's references for ReferenceList.
	repoRefs repoRefCache
	// listTracked lists the setup files git tracks in a folder:
	// trackedSetupFiles, which tests stand in for to make git hang.
	listTracked func(ctx context.Context, dir string, timeout time.Duration) ([]string, error)

	// homesMu guards homesPrepared, when each session's config home was last
	// prepared, which keeps CleanupHomes off a home a launch is using.
	homesMu       sync.Mutex
	homesPrepared map[domain.SessionID]time.Time
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.GOOS == "" {
		deps.GOOS = runtime.GOOS
	}
	if deps.Processes == nil {
		deps.Processes = snapshotProcesses
	}
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.NewID == nil {
		deps.NewID = uuid.NewString
	}
	if deps.Log == nil {
		deps.Log = slog.Default()
	}
	return &Service{
		deps:     deps,
		scanning: make(chan struct{}, 1),
		writing:  make(chan struct{}, 1),
		ops:      fileOps{removeAll: os.RemoveAll, rename: os.Rename},

		listTracked: trackedSetupFiles,
	}
}

// SetPolicy gives the service the rule policy that finds what a setup change
// reaches. The daemon sets it once both services exist, since the policy
// reads the setup through this service. Until then a change reaches
// nothing.
func (s *Service) SetPolicy(p Policy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policy = p
}

// SetRepoSplitPorts gives the service what repository harness splits (issue
// #119) need besides the store: the LADO task service that creates their
// tasks, the project instructions their instruction files go to, and the
// connectors their servers become. The daemon sets them once those services
// exist. Until then a split can be previewed and viewed, and approving one
// is refused with LADO_SETUP_SPLIT_UNAVAILABLE.
func (s *Service) SetRepoSplitPorts(tasks SplitTasks, instructions ProjectInstructions, conns ProjectConnectors) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.split = repoSplitPorts{tasks: tasks, instructions: instructions, connectors: conns}
}

func (s *Service) splitPorts() repoSplitPorts {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.split
}

// fileOps remove and replace originals. Tests stand in for them to fail the
// way a locked file does on Windows.
type fileOps struct {
	removeAll func(path string) error
	rename    func(oldpath, newpath string) error
}

// Inventory is one scan of the developer's setup (docs/LJY-PRD/HARNESS.md
// §9.1).
type Inventory struct {
	// Entries are the managed items, then what the Claude folder,
	// ~/.claude.json, the Codex folder and each project hold, each part in
	// name order.
	Entries []domain.LadoSetupEntry
	// Roots are the tool folders and files the scan read.
	Roots []Root
	// Projects are the projects the scan read.
	Projects []ProjectScan
	// Adoptions are the adoptions so far, oldest first.
	Adoptions []domain.LadoSetupAdoption
	// Drift is what changed outside LADO (plan §8): the managed copies that
	// no longer hold their item's latest version, then the new setup at the
	// original locations.
	Drift []domain.LadoSetupDrift
	// OS is the GOOS of the scan, and Verified tells for each tool whether
	// adoption is allowed on it.
	OS        string
	Verified  map[domain.LadoSetupTool]bool
	ScannedAt time.Time
}

// Root is a tool folder or file the inventory reads, as the daemon gave it.
type Root struct {
	Tool     domain.LadoSetupTool
	Location domain.LadoSetupLocation
	// Path is empty when the daemon gave none.
	Path  string
	Found bool
	// Error is why it could not be read; its entries are then missing.
	Error string
}

// ProjectScan is a project the inventory read.
type ProjectScan struct {
	ID   domain.ProjectID
	Name string
	Path string
	// Error is why the project could not be read; its entries are then
	// missing.
	Error string
}

// Inventory returns the last scan, scanning first when there is none.
func (s *Service) Inventory(ctx context.Context) (Inventory, error) {
	if inv, ok := s.cached(); ok {
		return inv, nil
	}
	if err := s.lockScan(ctx); err != nil {
		return Inventory{}, err
	}
	defer s.unlockScan()
	// Another caller may have scanned while this one waited.
	if inv, ok := s.cached(); ok {
		return inv, nil
	}
	return s.scanLocked(ctx)
}

// Scan reads the setup again and keeps the result for Inventory.
func (s *Service) Scan(ctx context.Context) (Inventory, error) {
	if err := s.lockScan(ctx); err != nil {
		return Inventory{}, err
	}
	defer s.unlockScan()
	return s.scanLocked(ctx)
}

func (s *Service) scanLocked(ctx context.Context) (Inventory, error) {
	inv, err := s.scan(ctx)
	if err != nil {
		return Inventory{}, err
	}
	s.mu.Lock()
	s.last = &inv
	s.mu.Unlock()
	return inv.clone(), nil
}

func (s *Service) cached() (Inventory, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		return Inventory{}, false
	}
	return s.last.clone(), true
}

func (s *Service) lockScan(ctx context.Context) error {
	select {
	case s.scanning <- struct{}{}:
		return nil
	case <-ctx.Done():
		return errors.Errorf("wait for the setup scan: %w", ctx.Err())
	}
}

func (s *Service) unlockScan() { <-s.scanning }

// clone copies the inventory's lists, so a caller cannot change the cached
// scan.
func (inv Inventory) clone() Inventory {
	inv.Entries = slices.Clone(inv.Entries)
	for i := range inv.Entries {
		inv.Entries[i].KeptInPlace = slices.Clone(inv.Entries[i].KeptInPlace)
	}
	inv.Roots = slices.Clone(inv.Roots)
	inv.Projects = slices.Clone(inv.Projects)
	inv.Adoptions = slices.Clone(inv.Adoptions)
	inv.Drift = slices.Clone(inv.Drift)
	inv.Verified = maps.Clone(inv.Verified)
	return inv
}
