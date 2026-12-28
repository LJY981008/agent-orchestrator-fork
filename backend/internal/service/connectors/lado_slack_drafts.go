package connectors

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/apierr"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Slack message drafts. A send tool call never reaches Slack from a session:
// the relay keeps it here, in memory only, and the only way to Slack is
// ApproveSlackDraft, after the developer's signed approval.

const (
	maxSlackDraftRunes = 4000
	slackDraftLife     = 30 * time.Minute
	maxPendingDrafts   = 5
	slackDraftKept     = 24 * time.Hour
	maxSlackDrafts     = 500
	maxDraftDetail     = 300
)

// slackSendTimeout bounds one approved send; tests shorten it.
var slackSendTimeout = 60 * time.Second

// DraftState is where a Slack draft is.
type DraftState string

// Draft states: pending → sending → sent | failed | unknown, or declined |
// expired. unknown means the call reached Slack but no answer came; it is
// never sent again.
const (
	DraftPending  DraftState = "pending"
	DraftSending  DraftState = "sending"
	DraftSent     DraftState = "sent"
	DraftFailed   DraftState = "failed"
	DraftUnknown  DraftState = "unknown"
	DraftDeclined DraftState = "declined"
	DraftExpired  DraftState = "expired"
)

// SlackDraft is a message a session asked to send. SHA256 binds an approval
// to the connector, tool, rebuilt arguments and identity.
type SlackDraft struct {
	ID            string
	SessionID     string
	ProjectID     string
	ConnectorID   string
	ConnectorName string
	Tool          string
	Identity      SlackIdentity
	Channel       SlackChannel
	Thread        string
	Text          string
	SHA256        string
	State         DraftState
	// Detail says why a send failed or is unknown, without the text.
	Detail     string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	FinishedAt time.Time
}

type slackDraft struct {
	SlackDraft
	args map[string]json.RawMessage
	url  string
}

// slackDrafts holds the drafts of the daemon's run.
type slackDrafts struct {
	mu    sync.Mutex
	byID  map[string]*slackDraft
	sends sync.WaitGroup
}

// draftHash is the sha256 an approval signs.
func draftHash(connectorID, tool string, args map[string]json.RawMessage, identity SlackIdentity) string {
	raw, _ := json.Marshal(struct {
		ConnectorID string                     `json:"connectorId"`
		Tool        string                     `json:"tool"`
		Arguments   map[string]json.RawMessage `json:"arguments"`
		TeamID      string                     `json:"teamId"`
		UserID      string                     `json:"userId"`
	}{connectorID, tool, args, identity.TeamID, identity.UserID})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func newDraftID() string {
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	return "draft_" + hex.EncodeToString(raw)
}

// expireLocked marks pending drafts past their time as expired and forgets
// old finished ones. The caller holds d.mu.
func (s *Service) expireLocked() {
	now := s.now()
	if s.drafts.byID == nil {
		s.drafts.byID = map[string]*slackDraft{}
	}
	for id, draft := range s.drafts.byID {
		if draft.State == DraftPending && !now.Before(draft.ExpiresAt) {
			draft.State, draft.FinishedAt = DraftExpired, now
		}
		if draft.State != DraftPending && draft.State != DraftSending && now.Sub(draft.FinishedAt) > slackDraftKept {
			delete(s.drafts.byID, id)
		}
	}
}

// slackDraft keeps a checked send call as a pending draft and returns the
// tool result the session gets.
func (s *Service) slackDraft(sessionID, projectID string, rec *record, tool slackTool, checked slackArgs) (any, string) {
	if rec.Lado == nil || rec.Lado.Identity == nil {
		return nil, "the workspace and user of the Slack sign-in are not confirmed, so no draft is made. " +
			"Ask the user to open Settings, Connectors, and test " + rec.Name
	}
	identity := *rec.Lado.Identity
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	s.expireLocked()
	pending := 0
	for _, draft := range s.drafts.byID {
		if draft.SessionID == sessionID && draft.State == DraftPending {
			pending++
		}
	}
	if pending >= maxPendingDrafts {
		return nil, "this session already has 5 drafts waiting for the developer. Wait for the developer to approve or decline them"
	}
	if len(s.drafts.byID) >= maxSlackDrafts {
		return nil, "too many drafts are kept now. Try again later"
	}
	now := s.now()
	draft := &slackDraft{
		SlackDraft: SlackDraft{
			ID: newDraftID(), SessionID: sessionID, ProjectID: projectID,
			ConnectorID: rec.ID, ConnectorName: rec.Name, Tool: tool.Name, Identity: identity,
			Channel: checked.channel, Thread: checked.thread, Text: checked.text,
			SHA256:    draftHash(rec.ID, tool.Name, checked.args, identity),
			State:     DraftPending,
			CreatedAt: now, ExpiresAt: now.Add(slackDraftLife),
		},
		args: checked.args, url: rec.URL,
	}
	s.drafts.byID[draft.ID] = draft
	result := toolText("Draft " + draft.ID + " is waiting for the developer's approval in this chat. It has NOT been sent. " +
		"The developer approves or declines it; it expires in 30 minutes. Do not ask " + slackStatusTool + " again and again: " +
		"wait for the developer's next message.")
	result["structuredContent"] = map[string]string{"draftId": draft.ID, "state": string(DraftPending)}
	return result, ""
}

// slackDraftStatus answers the relay's status tool for a session's own
// drafts. Another session's draft is answered as missing.
func (s *Service) slackDraftStatus(sessionID string, args map[string]json.RawMessage) (any, string) {
	var id string
	for key, raw := range args {
		if key != slackStatusArg || json.Unmarshal(raw, &id) != nil {
			return nil, "the tool takes only " + slackStatusArg + ", a draft ID"
		}
	}
	if id == "" {
		return nil, "the tool needs " + slackStatusArg
	}
	s.drafts.mu.Lock()
	s.expireLocked()
	draft := s.drafts.byID[id]
	var state DraftState
	var detail string
	if draft != nil && draft.SessionID == sessionID {
		state, detail = draft.State, draft.Detail
	}
	s.drafts.mu.Unlock()
	if state == "" {
		return toolText("There is no draft " + quoted(id) + " in this session."), ""
	}
	text := "Draft " + id + ": " + string(state) + "."
	switch state {
	case DraftPending:
		text += " It has not been sent. Wait for the developer's next message."
	case DraftUnknown:
		text += " The send reached Slack but no answer came; it is not sent again. Ask the developer to check the channel."
	}
	if detail != "" {
		text += " " + detail
	}
	result := toolText(text)
	result["structuredContent"] = map[string]string{"draftId": id, "state": string(state)}
	return result, ""
}

// SlackDrafts returns a session's drafts, oldest first.
func (s *Service) SlackDrafts(sessionID string) []SlackDraft {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	s.expireLocked()
	var out []SlackDraft
	for _, draft := range s.drafts.byID {
		if draft.SessionID == sessionID {
			out = append(out, draft.SlackDraft)
		}
	}
	slices.SortFunc(out, func(a, b SlackDraft) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}

// SlackDraft returns one draft.
func (s *Service) SlackDraft(id string) (SlackDraft, error) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	s.expireLocked()
	draft := s.drafts.byID[id]
	if draft == nil {
		return SlackDraft{}, errDraftNotFound()
	}
	return draft.SlackDraft, nil
}

// DeclineSlackDraft declines a pending draft. Nothing is sent.
func (s *Service) DeclineSlackDraft(id string) (SlackDraft, error) {
	s.drafts.mu.Lock()
	defer s.drafts.mu.Unlock()
	s.expireLocked()
	draft := s.drafts.byID[id]
	switch {
	case draft == nil:
		return SlackDraft{}, errDraftNotFound()
	case draft.State != DraftPending:
		return draft.SlackDraft, errDraftNotPending(draft.State)
	}
	draft.State, draft.FinishedAt = DraftDeclined, s.now()
	return draft.SlackDraft, nil
}

// ApproveSlackDraft sends a pending draft once, with the arguments it was
// made with. sha256 is the hash the developer approved. record saves the
// presence proof and the audit event; it runs after every check and before
// the send, and when it fails the draft is pending again and nothing is
// sent. The send runs apart from ctx, bounded by slackSendTimeout; the
// returned draft is sending.
func (s *Service) ApproveSlackDraft(ctx context.Context, id, sha string, record func(context.Context, SlackDraft) error) (SlackDraft, error) {
	s.drafts.mu.Lock()
	s.expireLocked()
	draft := s.drafts.byID[id]
	if draft == nil {
		s.drafts.mu.Unlock()
		return SlackDraft{}, errDraftNotFound()
	}
	if current := draft.SlackDraft; current.State != DraftPending || sha != current.SHA256 {
		s.drafts.mu.Unlock()
		if current.State != DraftPending {
			return current, errDraftNotPending(current.State)
		}
		return current, apierr.Conflict("SLACK_DRAFT_CHANGED", "The approved content is not this draft's", nil)
	}
	draft.State = DraftSending
	snapshot := draft.SlackDraft
	args, target := draft.args, draft.url
	s.drafts.mu.Unlock()
	back := func(err error) (SlackDraft, error) {
		s.drafts.mu.Lock()
		if draft.State == DraftSending {
			draft.State = DraftPending
		}
		out := draft.SlackDraft
		s.drafts.mu.Unlock()
		return out, err
	}
	rec, problem := s.draftTarget(ctx, snapshot, target)
	if problem != "" {
		return back(apierr.Conflict("SLACK_DRAFT_REFUSED", problem, nil))
	}
	if err := record(ctx, snapshot); err != nil {
		return back(err)
	}
	s.drafts.sends.Add(1)
	go func() {
		defer s.drafts.sends.Done()
		sendCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), slackSendTimeout)
		defer cancel()
		state, detail := s.sendSlackDraft(sendCtx, rec, snapshot.Tool, args)
		s.drafts.mu.Lock()
		draft.State, draft.Detail, draft.FinishedAt = state, detail, s.now()
		s.drafts.mu.Unlock()
	}()
	return snapshot, nil
}

// draftTarget checks again, at approval, everything the draft relied on:
// the connector is on and at the same server, signed in as the same
// workspace and user, still received by the draft's session, and the
// channel still allowed for its project.
func (s *Service) draftTarget(ctx context.Context, draft SlackDraft, target string) (record, string) {
	s.mu.Lock()
	err := s.load()
	var rec record
	found := false
	if i := s.index(draft.ConnectorID); err == nil && i >= 0 {
		rec, found = s.records[i], true
	}
	s.mu.Unlock()
	switch {
	case !found:
		return rec, "the connector was removed"
	case !rec.Enabled:
		return rec, "the connector is turned off"
	case rec.URL != target || !s.slackHost(rec.URL):
		return rec, "the connector's server changed"
	case rec.Lado == nil || rec.Lado.Identity == nil ||
		rec.Lado.Identity.TeamID != draft.Identity.TeamID || rec.Lado.Identity.UserID != draft.Identity.UserID:
		return rec, "the connector is signed in as another workspace or user now"
	case !slices.ContainsFunc(rec.ladoChannelsFor(draft.ProjectID), func(c SlackChannel) bool { return c.ID == draft.Channel.ID }):
		return rec, "the channel is no longer allowed for the project"
	case !rec.appliesTo(draft.ProjectID) || !s.ladoAdmits(ctx, &rec, draft.SessionID):
		return rec, "the session that made the draft no longer receives the connector"
	case !s.now().Before(draft.ExpiresAt):
		return rec, "the draft expired"
	}
	return rec, ""
}

// sendSlackDraft makes the one tool call of an approved draft. A failure
// before the call or an answer from Slack is failed; a call that left with
// no answer is unknown.
func (s *Service) sendSlackDraft(ctx context.Context, rec record, tool string, args map[string]json.RawMessage) (DraftState, string) {
	base := s.http.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	var refused, called atomic.Bool
	transport := &mcp.StreamableClientTransport{
		Endpoint: rec.URL,
		HTTPClient: &http.Client{
			Transport:     &oneToolCall{base: &probeTransport{service: s, rec: &rec, base: base, refused: &refused}, called: &called},
			CheckRedirect: sameHostRedirect,
		},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "orchestrator", Version: "1"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		return DraftFailed, "Slack could not be reached; nothing was sent: " + draftDetail(safeError(err, rec.URL))
	}
	defer func() { _ = session.Close() }()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	var answered *jsonrpc.Error
	switch {
	case err == nil && !result.IsError:
		return DraftSent, ""
	case err == nil:
		return DraftFailed, "Slack refused the message: " + draftDetail(resultText(result))
	case errors.As(err, &answered) && answered.Code != codeTransportRejected:
		return DraftFailed, "Slack refused the message: " + draftDetail(answered.Message)
	case !called.Load():
		return DraftFailed, "the message was not sent: " + draftDetail(safeError(err, rec.URL))
	case refused.Load():
		return DraftFailed, "Slack refused the sign-in; nothing was sent"
	default:
		return DraftUnknown, "no answer came from Slack: " + draftDetail(safeError(err, rec.URL))
	}
}

// codeTransportRejected is the JSON-RPC code go-sdk gives an HTTP failure
// of its own transport (jsonrpc2.ErrRejected): a dropped connection or an
// error status, not an answer from Slack.
const codeTransportRejected = -32005

// oneToolCall lets at most one tools/call request through, whatever the
// client above it retries.
type oneToolCall struct {
	base   http.RoundTripper
	called *atomic.Bool
}

func (t *oneToolCall) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return t.base.RoundTrip(req)
	}
	raw, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	var message struct {
		Method string `json:"method"`
	}
	if json.Unmarshal(raw, &message) == nil && message.Method == "tools/call" && t.called.Swap(true) {
		return nil, errors.New("a second tool call is not sent")
	}
	req = req.Clone(req.Context())
	req.Body = io.NopCloser(bytes.NewReader(raw))
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(raw)), nil }
	req.ContentLength = int64(len(raw))
	return t.base.RoundTrip(req)
}

func resultText(result *mcp.CallToolResult) string {
	var parts []string
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			parts = append(parts, text.Text)
		}
	}
	return strings.Join(parts, " ")
}

func draftDetail(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > maxDraftDetail {
		text = string([]rune(text)[:maxDraftDetail]) + "…"
	}
	return text
}

func errDraftNotFound() error {
	return apierr.NotFound("SLACK_DRAFT_NOT_FOUND", "Unknown Slack draft")
}

func errDraftNotPending(state DraftState) error {
	return apierr.Conflict("SLACK_DRAFT_NOT_PENDING", "The draft is "+string(state)+", not waiting for approval", nil)
}
