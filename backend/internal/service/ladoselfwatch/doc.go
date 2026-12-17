// Package ladoselfwatch is LADO's self-watch (issue #170): it collects the
// problems AO and LADO themselves run into, keys them by fingerprint into
// incidents, and turns an incident that keeps coming back into an analysis,
// an issue in the self-watch repository, a LADO task and, within caps, a plan
// request. One project at most has it on; it is off by default.
//
// The package has two halves that do not call each other; the Kicker
// interface is the only link between them.
//
// The collect half (doc.go, tap*.go, collect*.go, probe*.go):
//
//   - Tap wraps the daemon's slog handlers. It passes every record on to the
//     handler inside only when that handler takes the record's level, so the
//     user's log level stays as it is, and, while self-watch is on, queues
//     the records at WARN or above and the 'http request' records with a 5xx
//     status as events, without ever blocking the logger. A logger or record
//     marked with SelfLogAttr is self-watch's own and never becomes an event,
//     so its warnings make no incident of their own.
//   - Collector reads the settings every 30 seconds (or when kicked) and turns
//     the Tap on and off. Every 60 seconds it probes the stored failure
//     sources from their cursors and watches the open PRs' checks for flakes
//     (a check that failed and then passed on the same commit). It gathers
//     the events by fingerprint and writes them every 10 seconds. An incident
//     that reaches its level's minimum count in a cycle is queued for
//     analysis, or held by the daily issue or analysis cap with one notice to
//     the orchestrator. A filed incident whose task was cancelled or whose
//     issue was closed starts a new cycle when it comes back.
//
// The file half (service*.go, api*.go, analysis*.go, file*.go, redact*.go)
// serves the settings and the view, hands queued incidents to the analysis
// sessions, takes their reports and files the issues.
//
// The package's files share one namespace. Unexported names carry the prefix
// of the file group that owns them: collect, tap and probe for the collect
// half; file, analysis, redact and svc for the file half.
package ladoselfwatch
