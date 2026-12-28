// LADO fork (#253): signing in to Slack's MCP server with a preregistered
// Slack app, Slack's token error shape and the auth.test identity.

package connectors

import (
	"context"
	"net/url"
	"strings"
)

// slackTestServer is empty in every normal build. The isolated verify build
// sets it with -ldflags -X to a fake Slack server's base URL (for example
// http://127.0.0.1:8765), so that server's host gets the Slack policy and
// its /api/auth.test answers identity. No environment variable, setting or
// API changes it.
var slackTestServer string

const slackDomain = "slack.com"

// ladoState is the LADO part of Service, embedded so service.go only gains
// one line.
type ladoState struct {
	ladoOrchestrator func(ctx context.Context, sessionID string) (bool, error)
	// slackDomain is the host (and parent of hosts) the Slack policy applies
	// to; slackAPI is the base of Slack's Web API (auth.test).
	slackDomain string
	slackAPI    string
}

func (s *Service) ladoInit() {
	s.slackDomain, s.slackAPI = slackDefaults(slackTestServer)
}

// slackDefaults returns the Slack domain and Web API base for a build.
func slackDefaults(testServer string) (domain, api string) {
	if testServer != "" {
		if parsed, err := url.Parse(testServer); err == nil && parsed.Hostname() != "" {
			return strings.ToLower(parsed.Hostname()), strings.TrimRight(testServer, "/") + "/api"
		}
	}
	return slackDomain, "https://" + slackDomain + "/api"
}

// slackHost reports whether a server URL is Slack's: its host is the Slack
// domain or below it, compared in lower case without a trailing dot.
func (s *Service) slackHost(raw string) bool {
	domain := s.slackDomain
	if domain == "" {
		return false
	}
	host := hostOf(raw)
	return host != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}
