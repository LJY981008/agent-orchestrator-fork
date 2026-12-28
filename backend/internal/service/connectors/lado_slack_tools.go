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

// slackRole is what a table tool does.
type slackRole int

const (
	// slackRead reads a channel or a thread; its result gets the external
	// text notice.
	slackRead slackRole = iota + 1
	// slackSend sends a message; a call becomes a draft the developer
	// approves.
	slackSend
)

// slackArg is the JSON type an extra argument must have.
type slackArg string

// Types of extra arguments.
const (
	slackString slackArg = "string"
	slackNumber slackArg = "number"
)

// slackTool is one Slack tool the relay passes. The channel, thread and
// text arguments are named here so the policy finds them; Extra are the
// other arguments the tool may get and their types. A tool reaches a
// session only when the server lists it with every named argument.
type slackTool struct {
	Role    slackRole
	Name    string
	Channel string
	// Thread is the thread timestamp argument; ThreadRequired makes it a
	// thread read.
	Thread         string
	ThreadRequired bool
	// Text is the message argument of a send.
	Text  string
	Extra map[string]slackArg
	// Confirmed is true once the developer checked the name and arguments
	// against the real server's tools/list.
	Confirmed bool
}

// slackTools is the tool table. 미확인: the names and arguments are the plan's
// candidates; see the ADR table.
var slackTools = []slackTool{
	{
		Role: slackRead, Name: "slack_read_channel", Channel: "channel_id",
		Extra: map[string]slackArg{"limit": slackNumber, "cursor": slackString, "oldest": slackString, "latest": slackString},
	},
	{
		Role: slackRead, Name: "slack_read_thread", Channel: "channel_id", Thread: "message_ts", ThreadRequired: true,
		Extra: map[string]slackArg{"limit": slackNumber, "cursor": slackString, "oldest": slackString, "latest": slackString},
	},
	{
		Role: slackSend, Name: "slack_send_message", Channel: "channel_id", Text: "message", Thread: "thread_ts",
	},
}
