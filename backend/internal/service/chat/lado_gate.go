package chat

// LADO fork: the worker gate's hook points for messages that reach a session's
// conversation without passing through the session manager
// (docs/LJY-PRD/TDD.md §6.3), and for the approval of a LADO execution's turns
// (§6.4). Review conversations stay AO's, and side questions only come from
// people.

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// SetWorkGate installs LADO's worker gate. The daemon calls it before serving
// requests; a nil gate keeps upstream behavior.
func (s *Service) SetWorkGate(gate ports.WorkGate) {
	s.workGate = gate
}

// ladoReadOnly reports whether LADO keeps a session read-only: a plan worker
// (docs/LJY-PRD/TDD.md §5.1), whose Chat provider then runs in its read-only
// sandbox as a reviewer's does. The gate answers through an optional method,
// so the worker gate's port stays as it is.
func (s *Service) ladoReadOnly(ctx context.Context, id domain.SessionID) bool {
	gate, ok := s.workGate.(interface {
		ReadOnlySession(context.Context, domain.SessionID) bool
	})
	return ok && id != "" && gate.ReadOnlySession(ctx, id)
}

// ladoStartsReadOnly reports whether a Chat start runs read-only for LADO.
// It fails closed (#171): a launch environment the session manager marked
// as a read-only LADO session's (domain.LadoPlanWorkerEnv, on plan workers,
// critics, gardeners and read-only automations) starts read-only even when
// the gate cannot read the session, so a plan worker in the rules' ceiling,
// bypass-permissions included, never starts with its workspace writable.
func (s *Service) ladoStartsReadOnly(ctx context.Context, cfg StartConfig) bool {
	return ladoReadOnlyMarked(cfg.Env) || s.ladoReadOnly(ctx, cfg.SessionID)
}

// ladoReadOnlyMarked reads domain.LadoPlanWorkerEnv in a launch environment.
// The key compares without case, as Windows reads environment keys.
func ladoReadOnlyMarked(env map[string]string) bool {
	for key, value := range env {
		if strings.EqualFold(key, domain.LadoPlanWorkerEnv) && strings.TrimSpace(value) == "1" {
			return true
		}
	}
	return false
}

// authorizeLadoAnswer asks the gate about a person's answer to a session's
// approval or input request (#143): a LADO worker's must come from the
// desktop app. The gate answers through an optional method, as for
// ReadOnlySession, so the worker gate's port stays as it is.
func (s *Service) authorizeLadoAnswer(ctx context.Context, id domain.SessionID) error {
	gate, ok := s.workGate.(interface {
		AuthorizeAnswer(context.Context, domain.SessionID) error
	})
	if !ok {
		return nil
	}
	return gate.AuthorizeAnswer(ctx, id)
}

func (s *Service) authorizeLadoMessage(ctx context.Context, id domain.SessionID, msg ports.ChatUserMessage) error {
	if s.workGate == nil {
		return nil
	}
	return s.workGate.AuthorizeSend(ctx, id, ladoMessageOrigin(msg))
}

// ladoMessageOrigin reads who sent a message. A named sender session wins, as
// in the session manager: the conversation routes mark every request human and
// carry the CLI's sender separately.
func ladoMessageOrigin(msg ports.ChatUserMessage) ports.SendOrigin {
	if msg.SenderSessionID != "" {
		return ports.SendOriginSession
	}
	switch msg.Origin {
	case domain.MessageOriginHuman:
		return ports.SendOriginHuman
	case domain.MessageOriginDaemon:
		return ports.SendOriginDaemon
	default:
		return ports.SendOriginAutomation
	}
}

// clampLadoTurnSettings lets the gate cap the approval of a session's next
// turns before the controller records them.
func (s *Service) clampLadoTurnSettings(ctx context.Context, id domain.SessionID, settings domain.ConversationSettings) (domain.ConversationSettings, error) {
	if s.workGate == nil {
		return settings, nil
	}
	turn, err := s.workGate.ClampTurnSettings(ctx, id, ports.ChatTurnSettings{
		Model: settings.Model, Effort: settings.ReasoningEffort, Approval: settings.ApprovalMode,
	})
	if err != nil {
		return domain.ConversationSettings{}, err
	}
	settings.Model, settings.ReasoningEffort, settings.ApprovalMode = turn.Model, turn.Effort, turn.Approval
	return settings, nil
}

// authorizeLadoConfigOption asks the gate about a config option that selects
// an approval mode, before the provider applies it.
func (s *Service) authorizeLadoConfigOption(ctx context.Context, id domain.SessionID, harness domain.AgentHarness, configID string, value ports.ChatConfigOptionValue) error {
	if s.workGate == nil {
		return nil
	}
	mode := ladoConfigMode(harness, configID, value)
	if mode == "" {
		return nil
	}
	return s.workGate.AuthorizeConfigMode(ctx, id, mode)
}

// ladoConfigMode is the approval mode a config option value selects, or ""
// when the option is no approval control. It reads the same mapping
// settingsFromConfigOptions applies to the provider's answer.
func ladoConfigMode(harness domain.AgentHarness, configID string, value ports.ChatConfigOptionValue) domain.PermissionMode {
	probe := []ports.ChatConfigOption{{ID: configID, Current: value, Choices: []ports.ChatConfigOptionChoice{{Value: value.Select}}}}
	for _, option := range permissionConfigOptions(harness, probe) {
		for _, choice := range option.Choices {
			if choice.PermissionMode != "" {
				return choice.PermissionMode
			}
		}
	}
	return ""
}

// authorizeLadoExecutionChange asks the gate before a Chat provider switch
// moves a session to another agent or model. A terminal session's switch asks
// in the session manager (provider_switch_tui.go).
func (s *Service) authorizeLadoExecutionChange(ctx context.Context, id domain.SessionID) error {
	if s.workGate == nil {
		return nil
	}
	return s.workGate.AuthorizeExecutionChange(ctx, id)
}

// authorizeLadoModelChange asks the gate before a turn-settings or
// config-option change moves a session to another model (#138). A LADO
// execution keeps the model it was approved with, so the gate refuses it with
// LADO_EXECUTION_FIXED, as it refuses a provider switch; other sessions
// change models as upstream. The values compare as they are: an empty model is
// the provider's default, which is another model than the approved one.
func (s *Service) authorizeLadoModelChange(ctx context.Context, id domain.SessionID, current, requested string) error {
	if s.workGate == nil || current == requested {
		return nil
	}
	return ladoModelRefusal(s.workGate.AuthorizeExecutionChange(ctx, id))
}

// ladoModelRefusalMessage is the message a refused model change carries in
// place of the gate's, which speaks of the agent and interface (#155).
const ladoModelRefusalMessage = "This session runs an approved LADO task: its model stays as LADO started it."

// ladoModelRefusal names a model change in the gate's LADO_EXECUTION_FIXED
// refusal (#155): the same code and kind, a message about the model, and the
// gate's details with change "model", so the app can say why the picker
// snapped back. Any other error, a read failure or another code, passes as
// it is.
func ladoModelRefusal(err error) error {
	var refusal *apierr.Error
	if err == nil || !errors.As(err, &refusal) || refusal.Code != "LADO_EXECUTION_FIXED" {
		return err
	}
	details := make(map[string]any, len(refusal.Details)+1)
	for key, value := range refusal.Details {
		details[key] = value
	}
	details["change"] = "model"
	return &apierr.Error{
		Kind: refusal.Kind, Code: refusal.Code, Message: ladoModelRefusalMessage,
		Details: details, Cause: err,
	}
}

// authorizeLadoConfigModel asks the gate about a config option that picks a
// model, before the provider applies it. It reads the provider's catalog once:
// the option's current value is what the picker shows, which may name a model
// (or "default") while the controller's model is still empty, so it is the one
// value the pick is compared with. Picking the current value again passes.
// When the catalog cannot be read, an option named "model" still asks the gate,
// so an execution is refused rather than changed blind.
func (s *Service) authorizeLadoConfigModel(ctx context.Context, id domain.SessionID, configurer ports.ChatConfigOptionController, configID string, value ports.ChatConfigOptionValue) error {
	if s.workGate == nil {
		return nil
	}
	options, err := configurer.ListConfigOptions(ctx)
	if err != nil {
		if configID == "model" {
			return ladoModelRefusal(s.workGate.AuthorizeExecutionChange(ctx, id))
		}
		return nil
	}
	for _, option := range options {
		if option.ID != configID {
			continue
		}
		if option.ID != "model" && option.Category != "model" {
			return nil
		}
		return s.authorizeLadoModelChange(ctx, id, option.Current.Select, value.Select)
	}
	return nil
}

// ladoChatSwitchTarget gives a live Chat provider switch's target LADO's
// launch values for its own agent: upstream starts the target on a copy of
// the source's launch, and LADO's parts of it depend on the agent
// (session_manager lado_switch.go). The session manager that switches
// terminal providers answers; without it the copy stays as it is.
func (s *Service) ladoChatSwitchTarget(ctx context.Context, id domain.SessionID, cfg StartConfig) (StartConfig, error) {
	target, ok := s.terminalSwitcher.(interface {
		LadoChatSwitchTarget(context.Context, domain.SessionID, StartConfig) (StartConfig, error)
	})
	if !ok {
		return cfg, nil
	}
	return target.LadoChatSwitchTarget(ctx, id, cfg)
}

// ladoRelaySenderName is the label a relayed message is stored with: the
// sender's name `ao send` passes (upstream), else the label LADO's relay sets
// for a message AO delivers on its own behalf (#49). LADO's label never
// labels a message from a session, so a session cannot pass itself off as
// LADO; resolveSteerSender labels a known session from its own row.
func ladoRelaySenderName(options ports.MessageDeliveryOptions) string {
	if name := strings.TrimSpace(options.SenderName); name != "" {
		return name
	}
	if options.SenderSessionID == "" {
		return strings.TrimSpace(options.SenderDisplayName)
	}
	return ""
}

// authorizeLadoSameAgentSwitch asks the gate before a same-agent
// switch-and-continue (#11994) interrupts the turn: the model, the approval
// mode and each config option ask as SetTurnSettings and SetConfigOption ask.
// A switch to another agent asks in switchProviderAgentWithOptions.
func (s *Service) authorizeLadoSameAgentSwitch(ctx context.Context, record domain.SessionRecord, controller *Controller, req SwitchAndContinueRequest, next domain.ConversationSettings) error {
	if s.workGate == nil {
		return nil
	}
	if err := s.authorizeLadoModelChange(ctx, record.ID, controller.Settings().Model, next.Model); err != nil {
		return err
	}
	if req.PermissionMode != "" {
		if err := s.workGate.AuthorizeConfigMode(ctx, record.ID, req.PermissionMode); err != nil {
			return err
		}
	}
	configurer, _ := controller.conv.(ports.ChatConfigOptionController)
	for _, configID := range slices.Sorted(maps.Keys(req.ConfigOptions)) {
		value := req.ConfigOptions[configID]
		if err := s.authorizeLadoConfigOption(ctx, record.ID, record.Harness, configID, value); err != nil {
			return err
		}
		if configurer != nil {
			if err := s.authorizeLadoConfigModel(ctx, record.ID, configurer, configID, value); err != nil {
				return err
			}
		}
	}
	return nil
}

// authorizeLadoGoal asks the gate before a goal starts or resumes: the agent
// then works toward it on its own, so it is a message into the session, from
// the calling session when one asks.
func (s *Service) authorizeLadoGoal(ctx context.Context, id domain.SessionID) error {
	return s.authorizeLadoMessage(ctx, id, ports.ChatUserMessage{Origin: domain.MessageOriginHuman, SenderSessionID: caller.From(ctx)})
}
