package domain

// LADO fork: the mark that caps how much CPU a LADO execution worker and
// everything it runs may use (issue #257). The session manager puts it on the
// launch environment of an execution worker (IsLadoRunClientRequestID: single,
// part, merge, conflict resolution and integration) while the dispatch
// setting WorkerCPULimit resolves to a core count above 0
// (LadoDispatchSettings.CPULimitFor). The process that starts the agent, the
// Chat host or `ao agent-process supervise`, reads it, removes it from its own
// environment and caps itself before it starts the agent
// (backend/internal/ladopriority): on Linux a CPUQuota on the worker's
// systemd scope, on Windows a job object CPU rate. The agent and everything
// it runs inherit the cap, not the mark.

// LadoCPULimitEnv names the mark. Its value is the number of cores, a whole
// number from 1 to LadoMaxWorkerCPULimit; any other value is ignored.
const LadoCPULimitEnv = "AO_LADO_CPU_LIMIT"
