package daemon

// LADO fork: LADO's daemon wiring (docs/LJY-PRD/TDD.md §1.1, §5.1 and §6).

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladochrome"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoconnect"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladogate"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladonotify"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopolicy"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoproject"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoqueue"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladorelay"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoskill"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladostage"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	projectsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/project"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/webhook"
)

// LADO's notices go to the user's webhook too (#140).
var _ ladonotify.Webhook = (*webhook.Dispatcher)(nil)

// ladoGateTarget is a component that delivers messages or starts sessions.
type ladoGateTarget interface {
	SetWorkGate(ports.WorkGate)
}

// ladoAutoClearTarget is the chat service: the orchestrator auto clear reads
// the project settings (#186). It is asserted, not required, so gate-only
// fakes keep working.
type ladoAutoClearTarget interface {
	SetOrchestratorAutoClearSettings(chatsvc.OrchestratorAutoClearSettings)
}

// The real chat service takes the reader; the store is one.
var (
	_ ladoAutoClearTarget                   = (*chatsvc.Service)(nil)
	_ chatsvc.OrchestratorAutoClearSettings = (*sqlite.Store)(nil)
)

// ladoSessionTarget is the session manager: it also builds orchestrators'
// standing instructions.
type ladoSessionTarget interface {
	ladoGateTarget
	SetLadoPrompt(sessionmanager.LadoPromptSection)
}

// wireLado installs one worker gate on the session manager and the chat
// service, and LADO's section of a session's standing instructions: an
// orchestrator's in a LADO project, the rules text of a worker LADO
// dispatched, and a plan worker's role, each with the project's knowledge
// when knowledge is set. It returns LADO's project settings service for the
// API. The daemon calls it right after the session manager is built, before
// automations, tracker intake or the API can spawn or send, and before
// sessions restore.
func wireLado(store *sqlite.Store, sessions ladoSessionTarget, chat ladoGateTarget, knowledge ladoKnowledgeIndex, log *slog.Logger) *ladoproject.Service {
	projects, _ := wireLadoGate(store, sessions, chat, knowledge, "", log)
	return projects
}

// wireLadoGate is wireLado that also returns the worker gate, so the daemon
// can install self-watch's analyses (issue #170) once it has built them.
// dataDir is the daemon's data folder, under which an execution worker's
// section finds the lado-browser skill (issue #189); wireLado passes none.
func wireLadoGate(store *sqlite.Store, sessions ladoSessionTarget, chat ladoGateTarget, knowledge ladoKnowledgeIndex, dataDir string, log *slog.Logger) (*ladoproject.Service, *ladogate.Gate) {
	gate := ladogate.New(store, store, store, store, store)
	gate.SetPlanWorkers(store)
	// A knowledge gardener (issue #113) starts only while its run in the
	// knowledge store starts that attempt; without the store none starts.
	if gardens, ok := knowledge.(ladogate.Gardens); ok {
		gate.SetGardens(gardens)
	}
	// A completion judge (issue #122) starts only while its check is judging
	// that attempt.
	gate.SetCompletions(store)
	// Issue #135: automations of a project in LADO mode start as read-only
	// workers, by their LADO access and the project's worker harness.
	gate.SetAutomations(store)
	gate.SetProjects(store)
	// Issue #164: a worker automation runs at the rules' permission ceiling.
	gate.SetCeilings(ladoRuleCeilings{store: store})
	// Issue #143: a person's message or answer to a LADO worker comes from
	// the desktop app; the gate audits what it refuses.
	gate.SetHumanInput(store)
	sessions.SetWorkGate(gate)
	chat.SetWorkGate(gate)
	if target, ok := chat.(ladoAutoClearTarget); ok {
		target.SetOrchestratorAutoClearSettings(store)
	}
	// Issue #189: an execution worker's section points at the lado-browser
	// skill under the data folder; without one the section stays out.
	sessions.SetLadoPrompt(ladotask.PromptSource{Settings: store, Sessions: store, Policies: store, Rules: store, Knowledge: knowledge, DBChanges: store, Log: log, Automations: gate,
		BrowserSkill: domain.LadoBrowserSkillPath(dataDir)}.Standing)
	// Issue #193: the launch environment follows the same project settings.
	wireLadoBrowserSettings(sessions, store)
	return ladoproject.New(ladoproject.Deps{Store: store, Projects: store}), gate
}

// ladoWork is LADO's services wireLadoWork builds.
type ladoWork struct {
	connections *ladoconnect.Service
	// clients are LADO's own repository clients.
	clients *ladoRepoClients
	tasks   *ladotask.Service
	rules   *ladopolicy.Service
	queue   *ladoqueue.Service
	setup   *ladosetup.Service
	verify  *ladoverify.Service
	chrome  *ladochrome.Service
	// watch is the worker watch (issue #42), whose loop the daemon starts
	// with startLadoWatch.
	watch ladoWatchServices
	// relay relays a developer's instruction from an orchestrator to a
	// running worker (issue #49).
	relay *ladorelay.Service
	// blobs is LADO's blob store, which the database change service keeps
	// its commands' redacted outputs in (issue #97).
	blobs *ladoblob.Store
	// skills is the skill read check and the skill notes (issue #236), which
	// the API serves.
	skills *ladoskill.Service
}

// wireLadoWork builds LADO's repository connections, the local setup it
// manages with its session hooks, its rules with the built-in ones seeded,
// issue-backed tasks with their plans, which plan workers write and whose
// notices reach the orchestrators, whose approvals fix the rules and the
// setup and queue the plans, the dispatcher that starts the queued plans'
// workers and stops the worker of a cancelled task, and the loop that
// verifies the workers' PRs, and the relay of the developer's instructions
// from an orchestrator to a running worker. The daemon calls it once AO's project service
// exists, after installLadoCredentials opened the token store and before
// sessions restore, and starts the dispatcher, then the verification loop,
// once workers may spawn. Without AO's session service the dispatcher only
// reads; it must not start.
func wireLadoWork(ctx context.Context, cfg config.Config, store *sqlite.Store, projects ladoProjectCloner, work ladoWorkDeps, log *slog.Logger) ladoWork {
	if ladoStoredTokens == nil {
		installLadoCredentials(cfg, log)
	}
	// The environment's config, not one with the stored tokens in it, so a
	// stored token is read on every call and a replaced one is used at once.
	clients := newLadoRepoClients(ladoGitLabBase(cfg))
	// A token saved or deleted here reaches AO's GitLab adapters without a
	// daemon restart (issue #19).
	var credentialsChanged func(context.Context)
	if hub := ladoGitLabHub; hub != nil {
		credentialsChanged = hub.Reload
	}
	connections := ladoconnect.New(ladoconnect.Deps{
		Credentials:        ladoStoredTokens,
		Clients:            clients,
		Projects:           store,
		Cloner:             ladoCloner{projects: projects},
		Log:                log,
		CredentialsChanged: credentialsChanged,
	})
	blobs := ladoblob.New(cfg.StateDir)
	setup := wireLadoSetup(cfg, store, blobs, work.setup, log)
	// The worker watch's hooks go in with the setup's, before anything
	// spawns; its account limits hold the new workers below.
	var sessionHooks any
	if work.setup.sessions != nil {
		sessionHooks = work.setup.sessions
	}
	watch := wireLadoWatch(cfg, store, ladoWatchHooks{sessions: sessionHooks, agents: work.setup.agents, reviewerEnv: work.setup.reviewerEnv}, work.accounts, work.handoff, work.sender, log)
	rules := ladopolicy.New(ladopolicy.Deps{Store: store, Projects: store, Blobs: blobs, AOBuild: cfg.Telemetry.AppVersion, Setup: setup, Log: log})
	setup.SetPolicy(rules)
	// A failed seed leaves the permission ceiling missing, which resolves to
	// a blocking problem the app shows, so the daemon still starts.
	if err := rules.EnsureBuiltins(ctx); err != nil {
		log.Error("LADO could not seed its built-in rules", "err", err)
	}
	deps := ladotask.Deps{Store: store, Projects: store, Clients: clients, IssueNotFound: ladoIssueNotFound, Log: log, Blobs: blobs, Policy: rules, DataDir: cfg.DataDir, AccountLimits: watch.watch}
	if work.preflight != nil {
		deps.Preflight = work.preflight
	}
	// The completion judge loop's notice to the orchestrators (issue #122)
	// follows the response language.
	deps.Language = ladoResponseLanguage(cfg, log)
	if work.sender != nil {
		deps.Orchestrators = ladoOrchestrators{sender: work.sender, store: store, dataDir: cfg.DataDir}
		notices := ladonotify.Deps{Store: store, Orchestrators: ladoNoticeOrchestrators{store: ladoLiveSessions(store), sender: work.sender}, Language: ladoResponseLanguage(cfg, log), Log: log}
		if work.webhook != nil {
			notices.Webhook = work.webhook
		}
		if work.features != nil {
			notices.Waiting = ladoFeatureWaiting{features: work.features, projects: store}
		}
		deps.Notices = ladonotify.New(notices)
	}
	if work.sessions != nil && work.sender != nil {
		deps.PlanSessions = ladoPlanSessions{sessions: work.sessions, sender: work.sender, store: store}
	}
	if work.artifacts != nil {
		deps.Artifacts = ladoArtifacts{capturer: work.artifacts, store: store}
	}
	// The knowledge gardener's loop (issue #113) runs in the plan loop and
	// starts its sessions through PlanSessions.
	if work.knowledge != nil {
		deps.Gardens = work.knowledge
	}
	// A plan's skill names are checked against the repository's skill list
	// (issue #236): the plan view and the critic name those it lacks.
	deps.References = setup
	tasks := ladotask.New(deps)
	// The skill read check (issue #236) reads the transcripts on the worker
	// watch's tick and creates its upkeep task through the task service.
	skills := wireLadoSkills(store, blobs, setup, tasks, ladoResponseLanguage(cfg, log), log)
	watch.watch.SetSkillUse(skills)
	queueDeps := ladoqueue.Deps{
		Store:    store,
		Tasks:    tasks,
		Policy:   rules,
		Sessions: work.sessions,
		Projects: store,
		Branches: work.branches,
		Memory:   work.memory,
		FreeDisk: ladoqueue.FreeDiskBytes,
		DataDir:  cfg.DataDir,
		Log:      log,
		// Issue #257: a run's deadline moves by the time its workers
		// waited for a heavy run's turn.
		HeavyRuns: ladoHeavyBoard(cfg),
		// The worker watch's account limits and the agent check hold new
		// workers without spending an attempt (issue #42).
		AccountLimits: watch.watch,
		Preflight:     work.preflight,
		// The notice of a predecessor that failed or a wait cycle (#141)
		// follows the response language.
		Language: ladoResponseLanguage(cfg, log),
	}
	// The integration worker hears which notes the run's workers made, to
	// merge them into the area's notes (issue #113).
	if work.knowledge != nil {
		queueDeps.Knowledge = work.knowledge
	}
	// A running resolve worker hears of a new conflict from the daemon
	// (issue #53); the remote branches it reads use the system git.
	queueDeps.Sender = ladoQueueSender(work.sender)
	queue := ladoqueue.New(queueDeps)
	if work.sessions != nil {
		tasks.SetKiller(queue)
	}
	tasks.SetPlanQueue(queue)
	verify := wireLadoVerify(store, blobs, clients, work, skills, log)
	chrome := wireLadoClaudeChrome(cfg, store, work.setup.sessions, log)
	relay := wireLadoRelay(store, blobs, work.sender, log)
	return ladoWork{connections: connections, clients: clients, tasks: tasks, rules: rules, queue: queue, setup: setup, verify: verify, chrome: chrome, watch: watch, relay: relay, blobs: blobs, skills: skills}
}

// ladoQueueSender is how the dispatcher tells a running resolve worker about
// a new conflict: through the session manager as the daemon, as the
// verification loop tells a worker what failed. Without the session manager
// the dispatcher tells nobody.
func ladoQueueSender(sender ladoMessageSender) ladoqueue.Sender {
	if sender == nil {
		return nil
	}
	return ladoVerifySender{sender: sender}
}

// ladoProjectCloner is AO's clone flow, with LADO's clones into a workspace.
type ladoProjectCloner interface {
	Clone(ctx context.Context, in projectsvc.CloneInput) (projectsvc.Project, error)
	CloneIntoNewWorkspace(ctx context.Context, parent, name string, in projectsvc.LadoWorkspaceCloneInput) (projectsvc.Project, error)
	CloneIntoWorkspace(ctx context.Context, id domain.ProjectID, in projectsvc.LadoWorkspaceCloneInput) (projectsvc.Project, error)
}

// ladoCloner clones through AO's clone flow, which registers the project or
// the workspace's new repository.
type ladoCloner struct {
	projects ladoProjectCloner
}

func (c ladoCloner) Clone(ctx context.Context, in ladoconnect.CloneRequest) (domain.ProjectID, error) {
	var (
		project projectsvc.Project
		err     error
	)
	workspaceClone := projectsvc.LadoWorkspaceCloneInput{RemoteURL: in.RemoteURL, GitConfig: in.GitConfig}
	switch in.Placement {
	case ladoconnect.PlaceNewWorkspace:
		project, err = c.projects.CloneIntoNewWorkspace(ctx, in.DestinationParent, in.WorkspaceName, workspaceClone)
	case ladoconnect.PlaceWorkspace:
		project, err = c.projects.CloneIntoWorkspace(ctx, in.WorkspaceID, workspaceClone)
	default:
		project, err = c.projects.Clone(ctx, projectsvc.CloneInput{
			RemoteURL:         in.RemoteURL,
			DestinationParent: in.DestinationParent,
			GitConfig:         in.GitConfig,
		})
	}
	if err != nil {
		return "", err
	}
	return project.ID, nil
}

// wireLadoStageAgents builds the service of the model and effort each LADO
// stage's workers run with (issue #103). It checks a value against the
// agent service's model catalogs, as a chat spawn does. The plan worker
// (ladotask) and the policy (ladopolicy) read the same rows from the store
// themselves, at every spawn and resolution.
func wireLadoStageAgents(store *sqlite.Store, catalog ladostage.Catalog) *ladostage.Service {
	return ladostage.New(ladostage.Deps{Store: store, Projects: store, Catalog: catalog})
}
