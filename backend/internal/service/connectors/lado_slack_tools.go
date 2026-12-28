// LADO fork (#253): the Slack names the relay knows, as data only. The
// policy code never names a Slack tool, argument or scope; when the real
// server's names differ, this file (and the table in
// docs/LJY-PRD/adr/0030-slack-connector.md) is the one place to fix.

package connectors

// slackScopes are the only user scopes a Slack sign-in requests. Searching,
// DMs, files, canvases and reactions are left out, so a hole in the relay
// still cannot reach them with the token.
//
// 확인됨: all three are in scopes_supported of mcp.slack.com's metadata.
// 미확인: whether the read tools work without mpim:history and im:history.
var slackScopes = []string{"channels:history", "groups:history", "chat:write"}
