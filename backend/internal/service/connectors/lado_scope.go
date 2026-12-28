// LADO fork (#253): which sessions receive a connector, a Slack app's
// sign-in information and the per-project Slack channels. Everything lives
// in one `lado` object of the connector record in mcp-connectors.json, so
// the upstream files only gain calls (docs/LJY-PRD/adr/0030-slack-connector.md).

package connectors

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Receivers names the sessions that get a connector.
type Receivers string

// RedirectMode is the address a Slack app sends the browser back to.
type RedirectMode string

// Receiving sessions and redirect modes. An empty Receivers is ReceiversAll,
// the behaviour of every connector saved before #253.
const (
	ReceiversAll          Receivers = "all"
	ReceiversOrchestrator Receivers = "orchestrator"

	RedirectHTTP  RedirectMode = "http"
	RedirectHTTPS RedirectMode = "https"
)

const (
	maxClientIDBytes     = 256
	maxClientSecretBytes = 512
	redirectHost         = "localhost"
)

// SlackIdentity is the workspace and user a Slack connector signed in as,
// read with auth.test.
type SlackIdentity struct {
	TeamID    string    `json:"teamId"`
	TeamName  string    `json:"teamName,omitempty"`
	UserID    string    `json:"userId"`
	UserName  string    `json:"userName,omitempty"`
	CheckedAt time.Time `json:"checkedAt,omitzero"`
}

// SlackChannel is one channel a project may read and send to. The name is
// what the developer typed; only the ID is compared.
type SlackChannel struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

// BlockedTool is a tool the server announced that the relay does not pass:
// its name and argument names as the server sent them, and why.
type BlockedTool struct {
	Name   string   `json:"name"`
	Args   []string `json:"args,omitempty"`
	Reason string   `json:"reason"`
}

// Reasons of a blocked tool.
const (
	BlockedNotInTable  = "not_in_table"
	BlockedMissingArgs = "missing_args"
)

// AppInput is a Slack (or other) app's preregistered client. ClientSecret
// is write-only: empty keeps the saved one of the same client id.
type AppInput struct {
	ClientID     string
	ClientSecret string
	ClearSecret  bool
	Redirect     RedirectMode
}

// LadoConnector is the LADO part of a connector without its secret.
type LadoConnector struct {
	// Receivers is the effective setting: ReceiversAll when none is saved.
	Receivers Receivers
	// Slack is true when the Slack relay policy applies to the connector.
	Slack          bool
	AppClientID    string
	AppSecretSaved bool
	Redirect       RedirectMode
	// RedirectURL is the address in effect now, from the daemon's port, and
	// RegisteredRedirectURL the one in effect when the app info was saved.
	RedirectURL           string
	RegisteredRedirectURL string
	Identity              *SlackIdentity
}

type ladoRecord struct {
	Receivers Receivers                 `json:"receivers,omitempty"`
	App       *ladoApp                  `json:"app,omitempty"`
	Identity  *SlackIdentity            `json:"identity,omitempty"`
	Channels  map[string][]SlackChannel `json:"channels,omitempty"`
	Blocked   []BlockedTool             `json:"blocked,omitempty"`
}

type ladoApp struct {
	ClientID     string       `json:"clientId"`
	ClientSecret string       `json:"clientSecret,omitempty"`
	Redirect     RedirectMode `json:"redirect,omitempty"`
	RedirectURL  string       `json:"redirectUrl,omitempty"`
}

func (l *ladoRecord) clone() *ladoRecord {
	if l == nil {
		return nil
	}
	out := *l
	if l.App != nil {
		app := *l.App
		out.App = &app
	}
	if l.Identity != nil {
		identity := *l.Identity
		out.Identity = &identity
	}
	if l.Channels != nil {
		out.Channels = make(map[string][]SlackChannel, len(l.Channels))
		for project, channels := range l.Channels {
			out.Channels[project] = slices.Clone(channels)
		}
	}
	out.Blocked = slices.Clone(l.Blocked)
	return &out
}

func (l *ladoRecord) empty() bool {
	return l == nil || l.Receivers == "" && l.App == nil && l.Identity == nil && len(l.Channels) == 0 && len(l.Blocked) == 0
}

// SetLadoSessionKind sets how the relay learns whether a session is an
// orchestrator. A connector for the orchestrator only is left out, and
// refused, when the answer is false or an error, or when no lookup is set.
func (s *Service) SetLadoSessionKind(orchestrator func(ctx context.Context, sessionID string) (bool, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ladoOrchestrator = orchestrator
}

func (s *Service) ladoIsOrchestrator(ctx context.Context, sessionID string) bool {
	s.mu.Lock()
	lookup := s.ladoOrchestrator
	s.mu.Unlock()
	if lookup == nil || sessionID == "" {
		return false
	}
	orchestrator, err := lookup(ctx, sessionID)
	return err == nil && orchestrator
}

func (r *record) ladoReceivers() Receivers {
	if r.Lado == nil || r.Lado.Receivers == "" {
		return ReceiversAll
	}
	return r.Lado.Receivers
}

// ladoReceives reports whether a session, an orchestrator or not, gets the
// connector.
func (r *record) ladoReceives(orchestrator bool) bool {
	return r.ladoReceivers() == ReceiversAll || orchestrator
}

// ladoAdmits reports whether a session may reach the connector. The session
// kind is read only for a connector of the orchestrator only.
func (s *Service) ladoAdmits(ctx context.Context, rec *record, sessionID string) bool {
	return rec.ladoReceivers() == ReceiversAll || s.ladoIsOrchestrator(ctx, sessionID)
}

// ladoView is what a public connector needs from the service.
type ladoView struct {
	base  string
	slack func(raw string) bool
}

func (s *Service) view() ladoView { return ladoView{base: s.base(), slack: s.slackHost} }

func (r *record) ladoPublic(v ladoView) LadoConnector {
	base := v.base
	out := LadoConnector{Receivers: r.ladoReceivers(), Slack: r.Transport == TransportHTTP && v.slack != nil && v.slack(r.URL)}
	if r.Lado == nil {
		return out
	}
	if app := r.Lado.App; app != nil {
		out.AppClientID, out.AppSecretSaved, out.Redirect = app.ClientID, app.ClientSecret != "", redirectMode(app.Redirect)
		out.RedirectURL, out.RegisteredRedirectURL = redirectURL(base, app.Redirect), app.RedirectURL
	}
	if r.Lado.Identity != nil {
		identity := *r.Lado.Identity
		out.Identity = &identity
	}
	return out
}

func redirectMode(mode RedirectMode) RedirectMode {
	if mode == "" {
		return RedirectHTTP
	}
	return mode
}

// redirectURL is a preregistered app's callback: localhost on the daemon's
// port, by http (the default) or https. An https address cannot load; the
// developer pastes it into the finish field.
func redirectURL(base string, mode RedirectMode) string {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return ""
	}
	host := redirectHost
	if port := parsed.Port(); port != "" {
		host += ":" + port
	}
	return string(redirectMode(mode)) + "://" + host + callbackPath
}

// redirectFor is the callback a sign-in of the record uses.
func (s *Service) redirectFor(rec *record) string {
	if rec.Lado != nil && rec.Lado.App != nil {
		return redirectURL(s.base(), rec.Lado.App.Redirect)
	}
	return s.CallbackURL()
}

func sameLadoApp(a, b record) bool {
	var left, right ladoApp
	if a.Lado != nil && a.Lado.App != nil {
		left = *a.Lado.App
	}
	if b.Lado != nil && b.Lado.App != nil {
		right = *b.Lado.App
	}
	return left.ClientID == right.ClientID && left.ClientSecret == right.ClientSecret && redirectMode(left.Redirect) == redirectMode(right.Redirect)
}

func validReceivers(value Receivers) bool {
	return value == "" || value == ReceiversAll || value == ReceiversOrchestrator
}

// ladoCreate fills the lado part of a new record from the input.
func ladoCreate(rec *record, in Input, base string) error {
	if !validReceivers(in.Receivers) {
		return invalid("INVALID_CONNECTOR_RECEIVERS", "The receiving sessions must be orchestrator or all")
	}
	lado := &ladoRecord{Receivers: in.Receivers}
	if err := applyApp(lado, rec, in.App, base); err != nil {
		return err
	}
	rec.Lado = nil
	if !lado.empty() {
		rec.Lado = lado
	}
	return nil
}

// ladoUpdate carries the old record's lado part over to its replacement.
// The receiving sessions always stay; another server host clears the app
// info, identity, channels and blocked tools, which belonged to that host.
func ladoUpdate(rec *record, old record, in Input, v ladoView) error {
	base := v.base
	lado := old.Lado.clone()
	if lado == nil {
		lado = &ladoRecord{}
	}
	if old.Transport != rec.Transport || hostOf(old.URL) != hostOf(rec.URL) {
		lado = &ladoRecord{Receivers: lado.Receivers}
	}
	if err := applyApp(lado, rec, in.App, base); err != nil {
		return err
	}
	if lado.App != nil && (rec.Transport != TransportHTTP || rec.Auth != AuthOAuth) {
		lado.App = nil
	}
	if !(rec.Transport == TransportHTTP && v.slack(rec.URL)) {
		lado.Identity, lado.Channels, lado.Blocked = nil, nil, nil
	}
	rec.Lado = nil
	if !lado.empty() {
		rec.Lado = lado
	}
	return nil
}

func applyApp(lado *ladoRecord, rec *record, in *AppInput, base string) error {
	if in == nil {
		return nil
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID == "" {
		lado.App = nil
		return nil
	}
	if rec.Transport != TransportHTTP || rec.Auth != AuthOAuth {
		return invalid("INVALID_CONNECTOR_APP", "App information needs a server URL with automatic sign-in")
	}
	if len(clientID) > maxClientIDBytes || !printable(clientID) || strings.ContainsAny(clientID, " \t") {
		return invalid("INVALID_CONNECTOR_APP", "The app's client ID is not valid")
	}
	if len(in.ClientSecret) > maxClientSecretBytes || !printable(in.ClientSecret) || strings.ContainsAny(in.ClientSecret, " \t") {
		return invalid("INVALID_CONNECTOR_APP", "The app's client secret is not valid")
	}
	if in.Redirect != "" && in.Redirect != RedirectHTTP && in.Redirect != RedirectHTTPS {
		return invalid("INVALID_CONNECTOR_APP", "The redirect must be http or https")
	}
	secret := strings.TrimSpace(in.ClientSecret)
	if secret == "" && !in.ClearSecret && lado.App != nil && lado.App.ClientID == clientID {
		secret = lado.App.ClientSecret
	}
	lado.App = &ladoApp{
		ClientID: clientID, ClientSecret: secret, Redirect: redirectMode(in.Redirect),
		RedirectURL: redirectURL(base, in.Redirect),
	}
	return nil
}

func printable(value string) bool {
	return !strings.ContainsFunc(value, func(r rune) bool { return !unicode.IsPrint(r) })
}

func hostOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
}

// ladoChannelsFor returns the channel IDs a project may use.
func (r *record) ladoChannelsFor(projectID string) []SlackChannel {
	if r.Lado == nil {
		return nil
	}
	return r.Lado.Channels[projectID]
}

func cloneChannels(in map[string][]SlackChannel) map[string][]SlackChannel {
	if in == nil {
		return nil
	}
	out := maps.Clone(in)
	for project, channels := range out {
		out[project] = slices.Clone(channels)
	}
	return out
}
