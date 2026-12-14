// Package ladoautomation serves how an AO automation runs in a project in
// LADO mode (issue #135): its access (read_only or writes) and the extra
// commands, URL prefixes and tools its read-only sessions may use.
//
// The access needs no presence: writes only makes LADO mode refuse the
// automation, it opens nothing. The extra allowances widen what a session may
// do, so only the developer changes them, through the desktop app's
// confirmation (automation.allowances on the automation id,
// docs/LJY-PRD/adr/0002-human-presence-approval-channel.md); the proof is
// stored with the list in one transaction, against the list the app showed.
package ladoautomation

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// Error codes of the service.
const (
	CodeAutomationNotFound = "AUTOMATION_NOT_FOUND"
	// CodeReadFailed and CodeUpdateFailed are AO's automation codes for a
	// store that failed, which the error reporter already knows.
	CodeReadFailed         = "AUTOMATION_READ_FAILED"
	CodeUpdateFailed       = "AUTOMATION_UPDATE_FAILED"
	CodeAccessInvalid      = "LADO_AUTOMATION_ACCESS_INVALID"
	CodeAllowancesInvalid  = "LADO_AUTOMATION_ALLOWANCES_INVALID"
	CodeAllowancesChanged  = "LADO_AUTOMATION_ALLOWANCES_CHANGED"
	CodePresenceRequired   = "LADO_PRESENCE_REQUIRED"
	presenceRequiredReason = "Change an automation's extra allowances in the AO desktop app. It asks you to confirm, then sends the change itself."
)

// Store is what the service reads and writes (*store.Store).
type Store interface {
	// AO's automation definitions.
	GetAutomation(ctx context.Context, id domain.AutomationID) (domain.Automation, bool, error)
	LadoProjectSettings(ctx context.Context, project domain.ProjectID) (domain.LadoProjectSettings, error)
	// LadoAutomationAccess is read_only with no allowances for an
	// automation without a row.
	LadoAutomationAccess(ctx context.Context, id domain.AutomationID) (domain.LadoAutomationAccessRecord, error)
	SetLadoAutomationAccess(ctx context.Context, id domain.AutomationID, access domain.LadoAutomationAccess, proof *domain.LadoPresenceProof, audit domain.LadoAuditEvent) (bool, error)
	// SetLadoAutomationAllowances fails with
	// domain.ErrLadoAutomationAllowancesChanged when the stored list no
	// longer hashes to base, and domain.ErrLadoPresenceReplayed for a proof
	// used before.
	SetLadoAutomationAllowances(ctx context.Context, id domain.AutomationID, list []domain.LadoAutomationAllowance,
		baseSHA256 string, proof domain.LadoPresenceProof, audit domain.LadoAuditEvent, now time.Time) error
	LadoPresenceProofUsed(ctx context.Context, nonce string) (bool, error)
}

// Deps wires a Service.
type Deps struct {
	Store Store
	// Now is the clock; nil uses time.Now.
	Now func() time.Time
	// Log reports store failures; nil discards them.
	Log *slog.Logger
}

// Service reads and changes automations' LADO settings.
type Service struct {
	deps Deps
}

// New returns a Service.
func New(deps Deps) *Service {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.Log == nil {
		deps.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{deps: deps}
}

// View is an automation's LADO settings as the API shows them.
type View struct {
	AutomationID domain.AutomationID
	Name         string
	ProjectID    domain.ProjectID
	// LadoMode tells whether the automation's project is in LADO mode, the
	// only place the settings take effect.
	LadoMode bool
	Access   domain.LadoAutomationAccess
	// Allowances is never nil.
	Allowances []domain.LadoAutomationAllowance
	// AllowancesSHA256 is domain.LadoAutomationAllowancesSHA256 of
	// Allowances, the base a change sends back.
	AllowancesSHA256 string
}

// Access returns an automation's LADO settings.
func (s *Service) Access(ctx context.Context, id domain.AutomationID) (View, error) {
	automation, err := s.automation(ctx, id)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, automation)
}

// SetAccess stores an automation's access and returns its settings. The same
// access as stored changes nothing.
func (s *Service) SetAccess(ctx context.Context, id domain.AutomationID, access domain.LadoAutomationAccess) (View, error) {
	if err := access.Validate(); err != nil {
		return View{}, apierr.Invalid(CodeAccessInvalid, "The access must be read_only or writes.",
			map[string]any{"access": string(access)})
	}
	automation, err := s.automation(ctx, id)
	if err != nil {
		return View{}, err
	}
	// The route needs no presence, so whoever called it is the actor.
	audit := domain.LadoAuditEvent{At: s.deps.Now(), Actor: "api"}
	if _, err := s.deps.Store.SetLadoAutomationAccess(ctx, id, access, nil, audit); err != nil {
		s.deps.Log.Error("LADO could not save an automation's access", "automation", id, "err", err)
		return View{}, apierr.Internal(CodeUpdateFailed, "Failed to save the automation's access")
	}
	return s.view(ctx, automation)
}

// SetAllowances stores an automation's extra allowances and returns its
// settings. base is the sha256 of the list the change was made against. The
// values are trimmed and checked with domain.ValidateLadoAutomationAllowances
// (400 LADO_AUTOMATION_ALLOWANCES_INVALID with details.problems); a stale
// base is 409 LADO_AUTOMATION_ALLOWANCES_CHANGED with the current sha256 in
// details.allowancesSha256. The same list as stored needs no presence and
// changes nothing; any other change needs the desktop app's proof for
// automation.allowances on the automation id: none is 403
// LADO_PRESENCE_REQUIRED, one used before 403 LADO_PRESENCE_REPLAYED.
func (s *Service) SetAllowances(ctx context.Context, id domain.AutomationID, list []domain.LadoAutomationAllowance, base string,
	presence func(action, subject string) (domain.LadoPresenceProof, error),
) (View, error) {
	next := trimAllowances(list)
	if problems := domain.ValidateLadoAutomationAllowances(next); len(problems) > 0 {
		return View{}, apierr.Invalid(CodeAllowancesInvalid, "The automation's extra allowances are not valid.",
			map[string]any{"problems": problems})
	}
	automation, err := s.automation(ctx, id)
	if err != nil {
		return View{}, err
	}
	current, err := s.deps.Store.LadoAutomationAccess(ctx, id)
	if err != nil {
		s.deps.Log.Error("LADO could not read an automation's access", "automation", id, "err", err)
		return View{}, apierr.Internal(CodeReadFailed, "Failed to read the automation's LADO settings")
	}
	currentSHA := domain.LadoAutomationAllowancesSHA256(current.Allowances)
	if !strings.EqualFold(strings.TrimSpace(base), currentSHA) {
		return View{}, allowancesChanged(currentSHA)
	}
	nextSHA := domain.LadoAutomationAllowancesSHA256(next)
	if nextSHA == currentSHA {
		return s.view(ctx, automation)
	}

	proof, err := s.presence(ctx, presence, id)
	if err != nil {
		return View{}, err
	}
	now := s.deps.Now()
	audit := allowancesAudit(proof, current.Allowances, next, currentSHA, nextSHA, now)
	switch err := s.deps.Store.SetLadoAutomationAllowances(ctx, id, next, currentSHA, proof, audit, now); {
	case errors.Is(err, domain.ErrLadoAutomationAllowancesChanged):
		latest, readErr := s.deps.Store.LadoAutomationAccess(ctx, id)
		if readErr != nil {
			return View{}, allowancesChanged("")
		}
		return View{}, allowancesChanged(domain.LadoAutomationAllowancesSHA256(latest.Allowances))
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return View{}, ladopresence.Replayed()
	case err != nil:
		s.deps.Log.Error("LADO could not save an automation's allowances", "automation", id, "err", err)
		return View{}, apierr.Internal(CodeUpdateFailed, "Failed to save the automation's extra allowances")
	}
	return s.view(ctx, automation)
}

// automation reads AO's automation, 404 when there is none.
func (s *Service) automation(ctx context.Context, id domain.AutomationID) (domain.Automation, error) {
	automation, ok, err := s.deps.Store.GetAutomation(ctx, id)
	if err != nil {
		s.deps.Log.Error("LADO could not read an automation", "automation", id, "err", err)
		return domain.Automation{}, apierr.Internal(CodeReadFailed, "Failed to read automation")
	}
	if !ok {
		return domain.Automation{}, apierr.NotFound(CodeAutomationNotFound, "Unknown automation")
	}
	return automation, nil
}

func (s *Service) view(ctx context.Context, automation domain.Automation) (View, error) {
	record, err := s.deps.Store.LadoAutomationAccess(ctx, automation.ID)
	if err != nil {
		s.deps.Log.Error("LADO could not read an automation's access", "automation", automation.ID, "err", err)
		return View{}, apierr.Internal(CodeReadFailed, "Failed to read the automation's LADO settings")
	}
	settings, err := s.deps.Store.LadoProjectSettings(ctx, automation.ProjectID)
	if err != nil {
		s.deps.Log.Error("LADO could not read a project's settings", "project", automation.ProjectID, "err", err)
		return View{}, apierr.Internal(CodeReadFailed, "Failed to read the project's LADO settings")
	}
	allowances := record.Allowances
	if allowances == nil {
		allowances = []domain.LadoAutomationAllowance{}
	}
	access := record.Access
	if access == "" {
		access = domain.LadoAutomationReadOnly
	}
	return View{
		AutomationID:     automation.ID,
		Name:             automation.DisplayName,
		ProjectID:        automation.ProjectID,
		LadoMode:         settings.LadoMode,
		Access:           access,
		Allowances:       allowances,
		AllowancesSHA256: domain.LadoAutomationAllowancesSHA256(allowances),
	}, nil
}

// presence asks for the desktop app's proof and refuses one used before, so
// a replayed proof changes nothing.
func (s *Service) presence(ctx context.Context, presence func(action, subject string) (domain.LadoPresenceProof, error), id domain.AutomationID) (domain.LadoPresenceProof, error) {
	if presence == nil {
		return domain.LadoPresenceProof{}, apierr.Forbidden(CodePresenceRequired, presenceRequiredReason)
	}
	proof, err := presence(domain.LadoPresenceAutomationAllowances, string(id))
	if err != nil {
		return domain.LadoPresenceProof{}, err
	}
	used, err := s.deps.Store.LadoPresenceProofUsed(ctx, proof.Nonce)
	switch {
	case err != nil:
		s.deps.Log.Error("LADO could not read a presence proof", "err", err)
		return domain.LadoPresenceProof{}, apierr.Internal(CodeUpdateFailed, "Failed to check the confirmation")
	case used:
		return domain.LadoPresenceProof{}, ladopresence.Replayed()
	}
	return proof, nil
}

func allowancesChanged(sha string) error {
	return apierr.Conflict(CodeAllowancesChanged,
		"The automation's extra allowances changed since you opened them. Review them, then change them again.",
		map[string]any{"allowancesSha256": sha})
}

// trimAllowances trims each value; the kind is taken as given. The result is
// never nil.
func trimAllowances(list []domain.LadoAutomationAllowance) []domain.LadoAutomationAllowance {
	out := make([]domain.LadoAutomationAllowance, len(list))
	for i, item := range list {
		out[i] = domain.LadoAutomationAllowance{Kind: item.Kind, Value: strings.TrimSpace(item.Value)}
	}
	return out
}

// allowancesAudit is the audit event of an allowances change: what was added
// and removed, the list's sha256 before and after, and the proof.
func allowancesAudit(proof domain.LadoPresenceProof, before, after []domain.LadoAutomationAllowance, previousSHA, nextSHA string, now time.Time) domain.LadoAuditEvent {
	actor := "human"
	if proof.Dev {
		actor = "human:dev-presence"
	}
	payload, _ := json.Marshal(map[string]any{
		"added":          difference(after, before),
		"removed":        difference(before, after),
		"previousSha256": previousSHA,
		"sha256":         nextSHA,
		"proof":          proof.Nonce,
		"dev":            proof.Dev,
	})
	return domain.LadoAuditEvent{At: now, Actor: actor, Action: domain.LadoAuditAutomationAllowancesChanged, Payload: payload}
}

// difference lists the items of a that b does not have, never nil.
func difference(a, b []domain.LadoAutomationAllowance) []domain.LadoAutomationAllowance {
	in := make(map[domain.LadoAutomationAllowance]bool, len(b))
	for _, item := range b {
		in[item] = true
	}
	out := []domain.LadoAutomationAllowance{}
	for _, item := range a {
		if !in[item] {
			out = append(out, item)
		}
	}
	return out
}
