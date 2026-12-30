package daemon

// LADO fork: LADO's local setup in the daemon (step 7 plan §9, §10 and §13).
// The service gets the computer's own tool folders as the daemon finds them,
// and its hooks go into the session manager, the Codex adapter and AO's
// reviewer launcher before anything spawns or restores, so every session AO
// launches gets the setup LADO manages and every reviewer its instructions.
// The first scan and the removal of ended sessions' config homes run in the
// background once the daemon starts.

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/claudecode"
	codexagent "github.com/aoagents/agent-orchestrator/backend/internal/adapters/agent/codex"
	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
	"github.com/aoagents/agent-orchestrator/backend/internal/procmem"
	reviewcore "github.com/aoagents/agent-orchestrator/backend/internal/review"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladochrome"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladolanguage"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladoverify"
	sessionmanager "github.com/aoagents/agent-orchestrator/backend/internal/session_manager"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/ladoblob"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// ladoSetupIgnoreProcessesEnv leaves the computer's Claude Code and Codex
// programs out of what holds an adoption or a restore back, for labs that run
// the daemon inside one of them.
const ladoSetupIgnoreProcessesEnv = "AO_LADO_DEV_SETUP_IGNORE_PROCESSES"

// ladoToolFolders are the computer's own Claude Code and Codex folders.
type ladoToolFolders struct {
	// claudeDir is the Claude folder and claudeJSON Claude's global config;
	// claudeFromEnv reports that claudeDir came from CLAUDE_CONFIG_DIR.
	claudeDir, claudeJSON string
	claudeFromEnv         bool
	codexHome             string
}

// deviceClaudeFolder finds the computer's own Claude folder and global
// config file as Claude Code does: $CLAUDE_CONFIG_DIR with the .claude.json
// inside it, else ~/.claude and ~/.claude.json. Both are empty without
// either.
func deviceClaudeFolder() (dir, configFile string, fromEnv bool) {
	if dir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); dir != "" {
		return dir, filepath.Join(dir, ".claude.json"), true
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".claude"), filepath.Join(home, ".claude.json"), false
	}
	return "", "", false
}

// ladoDeviceFolders are the computer's tool folders, with codexHome the
// Codex folder the daemon resolved.
func ladoDeviceFolders(codexHome string) ladoToolFolders {
	dir, configFile, fromEnv := deviceClaudeFolder()
	return ladoToolFolders{claudeDir: dir, claudeJSON: configFile, claudeFromEnv: fromEnv, codexHome: codexHome}
}

// ladoSetupSessions is the session manager: it launches Claude Code with a
// config home and Codex Chat sessions with their MCP servers, and builds the
// standing instructions.
type ladoSetupSessions interface {
	SetLadoSetupHome(ports.LadoSetupHome)
	SetLadoChatServers(sessionmanager.LadoChatServers)
	SetLadoPrompt(sessionmanager.LadoPromptSection)
}

// ladoCodexOverrides is the Codex adapter, whose launch and restore commands
// take LADO's -c options.
type ladoCodexOverrides interface {
	SetLadoOverrides(fn func(ctx context.Context, sessionID string) ([]string, error))
}

// ladoSetupDeps are the AO parts LADO's local setup uses. Without sessions or
// agents no hook goes in, as in tests of other parts.
type ladoSetupDeps struct {
	folders  ladoToolFolders
	sessions ladoSetupSessions
	// agents resolves the adapters that launch sessions; LADO's -c options
	// go on Codex's.
	agents ports.AgentResolver
	// processes lists the computer's processes; nil uses procmem.
	processes func(context.Context) ([]procmem.Process, error)
	// reviewers installs LADO's section of AO reviewers' system prompts;
	// nil uses review.SetLadoSystemSection.
	reviewers func(reviewcore.LadoSystemSection)
	// reviewerEnv installs the worker watch's values on AO reviewers
	// (issue #42); nil uses review.SetLadoReviewerEnv.
	reviewerEnv func(reviewcore.LadoReviewerEnv)
	// knowledge reads the project knowledge the standing instructions
	// carry (issue #24); nil leaves it out.
	knowledge ladoKnowledgeIndex
	// keepHomePaths names the paths whose ended sessions' config homes
	// cleanup keeps (#185); nil keeps none. Only the daemon passes
	// ladoNativeHostKeepPaths, so tests read no real browser manifests.
	keepHomePaths func(context.Context) []string
	// automations reads the access an automation session runs with (#164):
	// the LADO gate. Nil gives every automation session the read-only
	// section.
	automations ladotask.AutomationSessionAccess
}

// ladoNativeHostKeepPaths reads the browsers' Claude in Chrome native host
// manifests each time cleanup runs and names them and their targets, so the
// config home Claude Code pointed the manifest into stays after its session
// ends (#185). It only reads the manifests.
func ladoNativeHostKeepPaths(cfg config.Config) func(context.Context) []string {
	homes := ladosetup.HomesRoot(cfg.StateDir)
	return func(context.Context) []string {
		return ladochrome.ReferencedPaths(ladochrome.ReadNativeHosts(ladochrome.DefaultNativeHostLocations(), homes))
	}
}

// ladoAOHooks are the hooks AO's Claude Code and Codex adapters install.
func ladoAOHooks() ladosetup.AOHooks {
	return ladosetup.AOHooks{
		ClaudeEvents:        claudecode.ManagedHookEvents(),
		ClaudeCommandPrefix: claudecode.HookCommandPrefix(),
		CodexEvents:         codexagent.ManagedHookEvents(),
	}
}

// wireLadoSetup builds LADO's local setup service over the daemon's folders
// and installs its hooks: Claude Code config homes and the MCP servers of
// Codex Chat sessions on the session manager, -c options on the Codex
// adapter, the Codex instructions and the project's skills and agents (#29)
// in the LADO section of standing instructions, which replaces the one
// wireLado installed, and the adopted instructions in AO reviewers' system
// prompts.
func wireLadoSetup(cfg config.Config, store *sqlite.Store, blobs *ladoblob.Store, deps ladoSetupDeps, log *slog.Logger) *ladosetup.Service {
	ignore := os.Getenv(ladoSetupIgnoreProcessesEnv) == "1"
	if ignore {
		log.Warn("LADO dev setup: running Claude Code and Codex programs do not hold adoption or restore back", "env", ladoSetupIgnoreProcessesEnv)
	}
	setup := ladosetup.New(ladosetup.Deps{
		Store:              store,
		Blobs:              blobs,
		StateDir:           cfg.StateDir,
		ClaudeDir:          deps.folders.claudeDir,
		ClaudeJSON:         deps.folders.claudeJSON,
		ClaudeDirFromEnv:   deps.folders.claudeFromEnv,
		CodexHome:          deps.folders.codexHome,
		AOHooks:            ladoAOHooks(),
		Projects:           store,
		Sessions:           store,
		Processes:          deps.processes,
		KeepHomePaths:      deps.keepHomePaths,
		DevIgnoreProcesses: ignore,
		Log:                log,
	})
	if deps.sessions != nil {
		deps.sessions.SetLadoSetupHome(setup)
		deps.sessions.SetLadoChatServers(func(ctx context.Context, rec domain.SessionRecord) ([]ports.ChatMCPServerConfig, error) {
			return setup.CodexChatServers(ctx, rec.ID, rec.ClientRequestID, rec.ProjectID)
		})
		// This replaces wireLado's source, so it keeps the plan worker roles'
		// rules. The setup also lists the project's skills and agents (#29),
		// and every orchestrator and worker gets the response language (#116)
		// and the recheck block after a context summary (#121), made from the
		// pinned plan blob and the entry's rule snapshot.
		language := ladoResponseLanguage(cfg, log)
		deps.sessions.SetLadoPrompt(ladotask.PromptSource{
			Settings: store, Sessions: store, Policies: store, Rules: store, Setup: setup, Knowledge: deps.knowledge, References: setup, DBChanges: store,
			Language: language, Log: log,
			Plans: ladotask.RunPlans{Store: store, Blobs: blobs, DataDir: cfg.DataDir},
			// Issue #239: a part reviewer's skills are those of the
			// repositories its review reads.
			PartReviews: store,
			// Issue #242: a run worker whose plan names no repository and
			// whose paths lie in no child gets the issue's repository's.
			Workspaces: store,
			// Issue #189: the skill startLadoBrowser writes at start.
			BrowserSkill: domain.LadoBrowserSkillPath(cfg.DataDir),
			Automations:  deps.automations,
		}.Standing)
		reviewers := deps.reviewers
		if reviewers == nil {
			reviewers = reviewcore.SetLadoSystemSection
		}
		// The boundary review's section (#106) reads only the store, so it
		// does not wait for the verification loop.
		boundary := func(ctx context.Context, worker domain.SessionID) (string, error) {
			return ladoverify.BoundaryReviewerSection(ctx, store, worker)
		}
		reviewers(ladoReviewerSection(setup.ReviewerSection, boundary, language, log))
	}
	if deps.agents != nil {
		installLadoCodexOverrides(deps.agents, store, setup, log)
	}
	return setup
}

// ladoLanguageReader reads the language sessions answer the developer in.
type ladoLanguageReader interface {
	ResponseLanguage(ctx context.Context) domain.LadoResponseLanguage
}

// ladoResponseLanguage reads the developer's response language (#116) from
// the desktop's state folder, the parent of running.json, where the app keeps
// lado/desktop.json and ui-settings.json. Without a run file it reads no file
// and answers the default, Korean. The session instructions and the four
// services that make orchestrator notices share it.
func ladoResponseLanguage(cfg config.Config, log *slog.Logger) ladolanguage.File {
	dir := ""
	if cfg.RunFilePath != "" {
		dir = filepath.Dir(cfg.RunFilePath)
	}
	return ladolanguage.File{StateDir: dir, Log: log}
}

// ladoReviewerSection is the setup's reviewer section, then the boundary
// review's section of a parts run's integration worker (#106), then the
// response language section (#116). A reviewer gets the language section
// even when the setup or the boundary has no section for it, or cannot
// build one: such an error is logged at Warn and leaves that section out,
// so a reviewer never starts without the language rule.
func ladoReviewerSection(section reviewcore.LadoSystemSection, boundary func(ctx context.Context, worker domain.SessionID) (string, error),
	language ladoLanguageReader, log *slog.Logger,
) reviewcore.LadoSystemSection {
	return func(ctx context.Context, worker domain.SessionID, harness domain.AgentHarness) (string, error) {
		var parts []string
		text, err := section(ctx, worker, harness)
		if err != nil {
			log.Warn("LADO could not add the developer's instructions to a reviewer's system prompt; the reviewer starts without them",
				"worker", worker, "harness", harness, "err", err)
		} else if text = strings.TrimSpace(text); text != "" {
			parts = append(parts, text)
		}
		if boundary != nil {
			text, err := boundary(ctx, worker)
			if err != nil {
				log.Warn("LADO could not add the boundary review's section to a reviewer's system prompt; the reviewer starts without it",
					"worker", worker, "harness", harness, "err", err)
			} else if text = strings.TrimSpace(text); text != "" {
				parts = append(parts, text)
			}
		}
		parts = append(parts, ladotask.ResponseLanguageSection(language.ResponseLanguage(ctx)))
		return strings.Join(parts, "\n\n"), nil
	}
}

// installLadoCodexOverrides puts LADO's -c options on the Codex adapter that
// launches sessions. A session the store does not have, such as a
// reviewer's, gets none.
func installLadoCodexOverrides(agents ports.AgentResolver, sessions ladoSessionReader, setup *ladosetup.Service, log *slog.Logger) {
	agent, ok := agents.Agent(domain.HarnessCodex)
	if !ok {
		return
	}
	codex, ok := agent.(ladoCodexOverrides)
	if !ok {
		log.Error("LADO cannot give Codex sessions the setup it manages: the Codex adapter takes no launch options")
		return
	}
	codex.SetLadoOverrides(func(ctx context.Context, sessionID string) ([]string, error) {
		rec, ok, err := sessions.GetSession(ctx, domain.SessionID(sessionID))
		if err != nil || !ok {
			return nil, err
		}
		return setup.CodexOverrides(ctx, rec.ID, rec.ClientRequestID, rec.ProjectID)
	})
}

// startLadoSetup marks partial the adoptions a stopped daemon left pending,
// scans the local setup once, then removes the config homes of ended
// sessions, in the background, so the daemon starts without waiting. A
// failure is logged. The channel closes when all are done.
func startLadoSetup(ctx context.Context, setup *ladosetup.Service, log *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := setup.RecoverAdoptions(ctx); err != nil {
			log.Warn("LADO could not mark the adoptions a stopped daemon left unfinished", "err", err)
		}
		if _, err := setup.Scan(ctx); err != nil {
			log.Warn("LADO could not scan the local setup", "err", err)
		}
		if err := setup.CleanupHomes(ctx); err != nil {
			log.Warn("LADO could not remove the config homes of ended sessions", "err", err)
		}
	}()
	return done
}
