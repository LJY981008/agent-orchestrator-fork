package connectors

// LADO fork (#253): the human-only changes of a connector. Changing which
// sessions receive a connector or which Slack channels a project may use,
// and approving a Slack draft, need a presence proof the AO desktop app
// signs after the developer confirms; the proof and an audit event are
// recorded in one transaction before the change is saved or the draft sent.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"
	"github.com/aoagents/agent-orchestrator/backend/internal/service/ladopresence"
)

// Audit actions of the human-only connector changes.
const (
	AuditAccessChanged = "lado.connector.access_changed"
	AuditDraftApproved = "lado.slack.draft_approved"
)

const (
	maxAccessProjects      = 100
	maxChannelsPerProject  = 50
	maxAccessProjectBytes  = 128
	maxSlackChannelNameLen = 80
)

// LadoRecorder saves a human-approved connector change: the presence proof
// and the audit event, in one transaction. A used nonce returns
// domain.ErrLadoPresenceReplayed.
type LadoRecorder func(ctx context.Context, proof *domain.LadoPresenceProof, event domain.LadoAuditEvent) error

// Presence checks the request's presence proof for an action and subject.
type Presence func(action, subject string) (domain.LadoPresenceProof, error)

// SetLadoRecorder sets where human-approved changes are recorded. Without
// one they are refused.
func (s *Service) SetLadoRecorder(record LadoRecorder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ladoRecorder = record
}

func (s *Service) recorder() LadoRecorder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ladoRecorder
}

// LadoRedirectURLs are the callbacks a preregistered app registers, by http
// and by https, on the daemon's port now. The settings show them before the
// app info is saved.
func (s *Service) LadoRedirectURLs() (httpURL, httpsURL string) {
	base := s.base()
	return redirectURL(base, RedirectHTTP), redirectURL(base, RedirectHTTPS)
}

// LadoAccess is who may use a connector: the receiving sessions and, for a
// Slack connector, each project's channels, with the identity and the tools
// the relay blocks. SHA256 covers Receivers and Channels; a change names it
// as its base.
type LadoAccess struct {
	ConnectorID string
	Name        string
	Receivers   Receivers
	Slack       bool
	Identity    *SlackIdentity
	Channels    map[string][]SlackChannel
	Blocked     []BlockedTool
	SHA256      string
}

// AccessInput is a new access setting. BaseSHA256 is the SHA256 of the
// setting the developer saw; another one is refused.
type AccessInput struct {
	Receivers  Receivers
	Channels   map[string][]SlackChannel
	BaseSHA256 string
}

// LadoAccess returns a connector's access setting.
func (s *Service) LadoAccess(_ context.Context, ref string) (LadoAccess, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return LadoAccess{}, err
	}
	i := s.index(ref)
	if i < 0 {
		return LadoAccess{}, errNotFound()
	}
	return s.records[i].ladoAccess(s.view()), nil
}

func (r *record) ladoAccess(v ladoView) LadoAccess {
	out := LadoAccess{
		ConnectorID: r.ID, Name: r.Name, Receivers: r.ladoReceivers(),
		Slack:    r.Transport == TransportHTTP && v.slack != nil && v.slack(r.URL),
		Channels: map[string][]SlackChannel{},
	}
	if r.Lado != nil {
		if r.Lado.Identity != nil {
			identity := *r.Lado.Identity
			out.Identity = &identity
		}
		for project, channels := range r.Lado.Channels {
			out.Channels[project] = slices.Clone(channels)
		}
		out.Blocked = slices.Clone(r.Lado.Blocked)
	}
	out.SHA256 = accessHash(out.Receivers, out.Channels)
	return out
}

// accessHash is the sha256 of a canonical access setting.
func accessHash(receivers Receivers, channels map[string][]SlackChannel) string {
	if channels == nil {
		channels = map[string][]SlackChannel{}
	}
	raw, _ := json.Marshal(struct {
		Receivers Receivers                 `json:"receivers"`
		Channels  map[string][]SlackChannel `json:"channels"`
	}{receivers, channels})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// SetLadoAccess saves a connector's access setting after the developer's
// presence proof. Every change, narrowing too, needs one: one path cannot
// be mistaken for a narrowing that widens. Nothing changes when the proof,
// the record or the save fails.
func (s *Service) SetLadoAccess(ctx context.Context, ref string, in AccessInput, presence Presence) (LadoAccess, error) {
	receivers := in.Receivers
	if receivers != ReceiversAll && receivers != ReceiversOrchestrator {
		return LadoAccess{}, invalid("INVALID_CONNECTOR_RECEIVERS", "The receiving sessions must be orchestrator or all")
	}
	channels, err := cleanChannels(in.Channels)
	if err != nil {
		return LadoAccess{}, err
	}
	record := s.recorder()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return LadoAccess{}, err
	}
	i := s.index(ref)
	if i < 0 {
		return LadoAccess{}, errNotFound()
	}
	rec := s.records[i]
	current := rec.ladoAccess(s.view())
	if in.BaseSHA256 != current.SHA256 {
		return current, apierr.Conflict("LADO_CONNECTOR_ACCESS_CHANGED",
			"The connector's access changed since it was read. Open it again.", nil)
	}
	if len(channels) > 0 && !current.Slack {
		return current, invalid("INVALID_CONNECTOR_CHANNELS", "Only a Slack connector has channels")
	}
	next := accessHash(receivers, channels)
	if next == current.SHA256 {
		return current, nil
	}
	if presence == nil {
		return current, apierr.Forbidden("LADO_PRESENCE_REQUIRED", "Change a connector's access in the AO desktop app. It asks you to confirm.")
	}
	proof, err := presence(domain.LadoPresenceConnectorAccess, domain.LadoConnectorAccessSubject(rec.ID, next))
	if err != nil {
		return current, err
	}
	payload := map[string]any{
		"from":   accessAudit(current.Receivers, current.Channels),
		"to":     accessAudit(receivers, channels),
		"sha256": next, "proof": proof.Nonce, "dev": proof.Dev,
	}
	if err := s.recordHuman(ctx, record, &proof, AuditAccessChanged, rec.ID, payload); err != nil {
		return current, err
	}
	lado := rec.Lado.clone()
	if lado == nil {
		lado = &ladoRecord{}
	}
	lado.Receivers, lado.Channels = receivers, channels
	if len(channels) == 0 {
		lado.Channels = nil
	}
	if lado.empty() {
		lado = nil
	}
	updated := slices.Clone(s.records)
	updated[i].Lado = lado
	if err := s.save(updated); err != nil {
		return current, apierr.Internal("LADO_CONNECTOR_SAVE_FAILED", "Failed to save the connector's access")
	}
	return updated[i].ladoAccess(s.view()), nil
}

// accessAudit is an access setting for the audit log: channel IDs only.
func accessAudit(receivers Receivers, channels map[string][]SlackChannel) map[string]any {
	ids := map[string][]string{}
	for project, list := range channels {
		for _, channel := range list {
			ids[project] = append(ids[project], channel.ID)
		}
	}
	return map[string]any{"receivers": receivers, "channels": ids}
}

// recordHuman records a human-approved change with its proof.
func (s *Service) recordHuman(ctx context.Context, record LadoRecorder, proof *domain.LadoPresenceProof, action, connectorID string, payload map[string]any) error {
	if record == nil {
		return apierr.Internal("LADO_CONNECTOR_SAVE_FAILED", "Failed to record the connector change")
	}
	actor := "human"
	if proof.Dev {
		actor = "human:dev-presence"
	}
	encoded, _ := json.Marshal(payload)
	err := record(ctx, proof, domain.LadoAuditEvent{
		At: s.now().UTC(), Actor: actor, Action: action,
		SubjectKind: "connector", SubjectID: connectorID, Payload: encoded,
	})
	switch {
	case errors.Is(err, domain.ErrLadoPresenceReplayed):
		return ladopresence.Replayed()
	case err != nil:
		return apierr.Internal("LADO_CONNECTOR_SAVE_FAILED", "Failed to record the connector change")
	}
	return nil
}

// cleanChannels checks and orders a new channel setting: Slack channel IDs
// (C or G), no duplicates, short printable names, projects with no channel
// left out.
func cleanChannels(in map[string][]SlackChannel) (map[string][]SlackChannel, error) {
	bad := func(message string) error { return invalid("INVALID_CONNECTOR_CHANNELS", message) }
	if len(in) > maxAccessProjects {
		return nil, bad("Too many projects")
	}
	out := map[string][]SlackChannel{}
	for _, project := range slices.Sorted(maps.Keys(in)) {
		list := in[project]
		if project == "" || len(project) > maxAccessProjectBytes || !printable(project) || strings.ContainsAny(project, " \t") {
			return nil, bad("A project ID is not valid")
		}
		if len(list) > maxChannelsPerProject {
			return nil, bad("Too many channels for project " + project)
		}
		seen := map[string]bool{}
		var cleaned []SlackChannel
		for _, channel := range list {
			id := strings.TrimSpace(channel.ID)
			if !ValidSlackChannelID(id) {
				return nil, bad("A Slack channel ID starts with C or G, like C0123456789")
			}
			if seen[id] {
				return nil, bad("The channel " + id + " is listed twice for project " + project)
			}
			seen[id] = true
			name := strings.TrimPrefix(strings.TrimSpace(channel.Name), "#")
			if utf8.RuneCountInString(name) > maxSlackChannelNameLen || !printable(name) {
				return nil, bad("The name of channel " + id + " is not valid")
			}
			cleaned = append(cleaned, SlackChannel{ID: id, Name: name})
		}
		if len(cleaned) == 0 {
			continue
		}
		slices.SortFunc(cleaned, func(a, b SlackChannel) int { return strings.Compare(a.ID, b.ID) })
		out[project] = cleaned
	}
	return out, nil
}

// ApproveSlackDraftAsHuman approves a draft with the developer's presence
// proof over "<draftId>:<sha256>". The proof and an audit event without the
// text are recorded before the one send; a missing, reused or other proof
// sends nothing and leaves the draft pending.
func (s *Service) ApproveSlackDraftAsHuman(ctx context.Context, id, sha string, presence Presence) (SlackDraft, error) {
	record := s.recorder()
	return s.ApproveSlackDraft(ctx, id, sha, func(ctx context.Context, draft SlackDraft) error {
		if presence == nil {
			return apierr.Forbidden("LADO_PRESENCE_REQUIRED", "Approve a Slack message in the AO desktop app. It asks you to confirm.")
		}
		proof, err := presence(domain.LadoPresenceSlackSend, domain.LadoSlackSendSubject(draft.ID, draft.SHA256))
		if err != nil {
			return err
		}
		return s.recordHuman(ctx, record, &proof, AuditDraftApproved, draft.ConnectorID, map[string]any{
			"draftId": draft.ID, "sessionId": draft.SessionID, "channel": draft.Channel.ID, "thread": draft.Thread,
			"sha256": draft.SHA256, "chars": utf8.RuneCountInString(draft.Text), "proof": proof.Nonce, "dev": proof.Dev,
		})
	})
}
