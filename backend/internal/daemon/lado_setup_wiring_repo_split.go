package daemon

// LADO fork: wiring of repository harness splits (issue #119,
// docs/LJY-PRD/adr/0022-repository-harness-split.md). The setup service
// classifies, approves, activates and reverts a split; it reaches the three
// places a split moves entries to through ports the daemon fills here: the
// LADO task service for the cleanup and revert tasks, the project service
// for the project instructions a moved CLAUDE.md or AGENTS.md becomes a
// block of, and AO's connectors for the project connectors a moved .mcp.json
// server becomes. A loop drives the open splits once a minute: a completed
// cleanup task activates its split, a completed revert task ends it.

import (
	"context"
	"log/slog"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/connectors"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladosetup"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladotask"
	projectsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/project"
)

// ladoRepoSplitInterval is how often the loop drives open splits.
const ladoRepoSplitInterval = time.Minute

var (
	_ ladosetup.ProjectConnectors = (*connectors.Service)(nil)
	_ ladoSplitTaskService        = (*ladotask.Service)(nil)
)

// ladoSplitTaskService is the LADO task service's part a split uses.
type ladoSplitTaskService interface {
	SetupSplitRepositories(ctx context.Context, projectID domain.ProjectID) ([]ladotask.ProjectRepo, error)
	CreateFromSetupSplit(ctx context.Context, in ladotask.SetupSplitInput) (domain.LadoTask, error)
}

// ladoSplitTasks adapts the LADO task service to ladosetup.SplitTasks. It
// writes the issue in the developer's response language (#116), read at
// each task so a change of the setting reaches the next one.
type ladoSplitTasks struct {
	tasks    ladoSplitTaskService
	language ladoLanguageReader
}

func (a ladoSplitTasks) SetupSplitReady(ctx context.Context, project domain.ProjectID) error {
	_, err := a.tasks.SetupSplitRepositories(ctx, project)
	return err
}

// CreateSetupSplitTask returns the task id with the error when the task
// service created a task it could not confirm (LADO_ISSUE_CREATE_UNCONFIRMED,
// LADO_TASK_LINK_FAILED), so the split records the waiting task.
func (a ladoSplitTasks) CreateSetupSplitTask(ctx context.Context, req ladosetup.SplitTaskRequest) (domain.LadoTaskID, error) {
	task, err := a.tasks.CreateFromSetupSplit(ctx, ladotask.SetupSplitInput{Language: a.language.ResponseLanguage(ctx), Request: req})
	return task.ID, err
}

// ladoSplitProjectReader reads a project's stored record.
type ladoSplitProjectReader interface {
	GetProject(ctx context.Context, id string) (domain.ProjectRecord, bool, error)
}

// ladoSplitInstructionWriter writes a project's instructions as the
// Instructions page and the MCP tool do (upstream #9912).
type ladoSplitInstructionWriter interface {
	SetInstructions(ctx context.Context, id domain.ProjectID, in projectsvc.SetInstructionsInput) (projectsvc.Project, error)
}

// ladoSplitInstructions adapts the project's stored config and the project
// service to ladosetup.ProjectInstructions. It reads the stored record, not
// project.Service.Get, which also resolves the GitHub repository: a split's
// view reads the rules each time the app shows it.
type ladoSplitInstructions struct {
	projects ladoSplitProjectReader
	writer   ladoSplitInstructionWriter
}

// errLadoSplitProjectMissing is a split's project the store no longer has.
var errLadoSplitProjectMissing = errors.New("the split's project is not registered")

func (a ladoSplitInstructions) ProjectRules(ctx context.Context, project domain.ProjectID) (string, string, error) {
	rec, ok, err := a.projects.GetProject(ctx, string(project))
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "", errLadoSplitProjectMissing
	}
	return rec.Config.AgentRules, rec.Config.OrchestratorRules, nil
}

func (a ladoSplitInstructions) SetProjectRules(ctx context.Context, project domain.ProjectID, agentRules, orchestratorRules *string) error {
	if agentRules == nil && orchestratorRules == nil {
		return nil
	}
	_, err := a.writer.SetInstructions(ctx, project, projectsvc.SetInstructionsInput{AgentRules: agentRules, OrchestratorRules: orchestratorRules})
	return err
}

// ladoRepoSplitDriver drives open splits; *ladosetup.Service is one.
type ladoRepoSplitDriver interface {
	DriveRepoSplits(ctx context.Context) error
}

// startLadoRepoSplits gives the setup service the ports of repository
// harness splits and starts the loop that drives them: once at start, then
// every minute until ctx ends. The returned channel closes when the loop has
// stopped, which the daemon waits for before the store closes.
func startLadoRepoSplits(ctx context.Context, cfg config.Config, setup *ladosetup.Service, tasks ladoSplitTaskService, projects ladoSplitProjectReader, projectSvc ladoSplitInstructionWriter, connectorSvc *connectors.Service, log *slog.Logger) <-chan struct{} {
	setup.SetRepoSplitPorts(
		ladoSplitTasks{tasks: tasks, language: ladoResponseLanguage(cfg, log)},
		ladoSplitInstructions{projects: projects, writer: projectSvc},
		connectorSvc,
	)
	return runLadoRepoSplits(ctx, setup, ladoRepoSplitInterval, log)
}

// runLadoRepoSplits drives the splits once, then at each interval.
func runLadoRepoSplits(ctx context.Context, driver ladoRepoSplitDriver, interval time.Duration, log *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			if err := driver.DriveRepoSplits(ctx); err != nil && ctx.Err() == nil {
				log.Warn("LADO could not drive the repository harness splits; it tries again at the next round", "err", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return done
}
