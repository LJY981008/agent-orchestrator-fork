package domain

// LADO fork: the mark that starts a LADO worker at a lower CPU priority
// (issue #248). The session manager puts it on the launch environment of a
// session LADO started (IsLadoWorkerClientRequestID) while the dispatch
// setting LowerWorkerPriority is on, and the review engine on the reviewer of
// such a session. The process that starts the agent, the Chat host or
// `ao agent-process supervise`, reads it, removes it from its own environment
// and lowers its own priority before it starts the agent
// (backend/internal/ladopriority). The agent and everything it runs inherit
// the lower priority, not the mark.

// LadoLowPriorityEnv names the mark; LadoLowPriorityOn is its only value.
const (
	LadoLowPriorityEnv = "AO_LADO_LOW_PRIORITY"
	LadoLowPriorityOn  = "1"
)
