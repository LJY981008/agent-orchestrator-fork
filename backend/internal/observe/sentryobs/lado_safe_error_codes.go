package sentryobs

// LADO fork: server-fault codes kept apart from safeErrorCodes so an upstream
// sync does not have to merge them into that list. They are fixed identifiers
// in the source, never built from a request, so naming them sends nothing
// about the user. Two groups live here:
//
//   - the codes LADO's own services define;
//   - upstream codes that are passed through a constant or a wrapper function,
//     which upstream's literal-only scan (TestServerFaultCodesAreSafeForSentry)
//     does not see.
//
// TestLadoServerFaultCodesAreSafeForSentry (lado_errorcodes_test.go) names
// any code of either group that is missing. When it names an upstream code
// during an upstream sync, add the code to the upstream group below, not to
// safeErrorCodes in sentryobs.go.
var ladoSafeErrorCodes = map[string]struct{}{
	"LADO_ALERTS_LOAD_FAILED":              {},
	"LADO_ALERT_SEEN_FAILED":               {},
	"LADO_AUTOMATION_CHECK_FAILED":         {},
	"LADO_BUNDLE_APPROVE_FAILED":           {},
	"LADO_BUNDLE_LOAD_FAILED":              {},
	"LADO_BUNDLE_SAVE_FAILED":              {},
	"LADO_CHAT_RETENTION_LOAD_FAILED":      {},
	"LADO_CHAT_RETENTION_SAVE_FAILED":      {},
	"LADO_CLAUDE_CHROME_SAVE_FAILED":       {},
	"LADO_COMPLETION_LOAD_FAILED":          {},
	"LADO_COMPLETION_SAVE_FAILED":          {},
	"LADO_COMPLETION_UNAVAILABLE":          {},
	"LADO_CONNECTOR_SAVE_FAILED":           {},
	"LADO_CREDENTIALS_LOAD_FAILED":         {},
	"LADO_CREDENTIAL_DELETE_FAILED":        {},
	"LADO_CREDENTIAL_STORE_FAILED":         {},
	"LADO_DB_CHANGE_APPLY_FAILED":          {},
	"LADO_DB_CHANGE_LOAD_FAILED":           {},
	"LADO_DB_CHANGE_SECRETS_FAILED":        {},
	"LADO_DB_CHANGE_UPDATE_FAILED":         {},
	"LADO_DISPATCH_SETTINGS_LOAD_FAILED":   {},
	"LADO_DISPATCH_SETTINGS_UPDATE_FAILED": {},
	"LADO_EXECUTION_LOAD_FAILED":           {},
	"LADO_KNOWLEDGE_FAILED":                {},
	"LADO_LOG_WATCH_FAILED":                {},
	"LADO_MERGE_GATE_FAILED":               {},
	"LADO_PARTS_LOAD_FAILED":               {},
	"LADO_PART_REVIEWS_LOAD_FAILED":        {},
	"LADO_PLANS_LOAD_FAILED":               {},
	"LADO_PLAN_APPROVE_FAILED":             {},
	"LADO_PLAN_REQUEST_SAVE_FAILED":        {},
	"LADO_PLAN_SUBMIT_FAILED":              {},
	"LADO_PROJECT_LOAD_FAILED":             {},
	"LADO_QUEUE_LOAD_FAILED":               {},
	"LADO_ROUTINE_READ_FAILED":             {},
	"LADO_ROUTINE_SAVE_FAILED":             {},
	"LADO_RULES_LOAD_FAILED":               {},
	"LADO_RULES_SAVE_FAILED":               {},
	"LADO_RULES_UNAVAILABLE":               {},
	"LADO_SELF_WATCH_FAILED":               {},
	"LADO_SETTINGS_LOAD_FAILED":            {},
	"LADO_SETTINGS_UPDATE_FAILED":          {},
	"LADO_SETUP_ADOPTION_FAILED":           {},
	"LADO_SETUP_CODEX_FAILED":              {},
	"LADO_SETUP_HOME_FAILED":               {},
	"LADO_SETUP_LOAD_FAILED":               {},
	"LADO_SETUP_RESTORE_FAILED":            {},
	"LADO_SETUP_SPLIT_UNAVAILABLE":         {},
	"LADO_SKILL_PROPOSAL_FAILED":           {},
	"LADO_SKILL_USE_FAILED":                {},
	"LADO_SNAPSHOT_SAVE_FAILED":            {},
	"LADO_SSH_KEY_SETUP_FAILED":            {},
	"LADO_STAGE_LOAD_FAILED":               {},
	"LADO_STAGE_UPDATE_FAILED":             {},
	"LADO_TASKS_LOAD_FAILED":               {},
	"LADO_TASK_CANCEL_FAILED":              {},
	"LADO_TASK_CREATE_FAILED":              {},
	"LADO_TASK_LINK_FAILED":                {},
	"LADO_TASK_LOAD_FAILED":                {},
	"LADO_TASK_UPDATE_FAILED":              {},
	"LADO_TIMINGS_LOAD_FAILED":             {},
	"LADO_UPSTREAM_SYNC_FAILED":            {},
	"LADO_USAGE_LOAD_FAILED":               {},
	"LADO_VERIFY_FAILED":                   {},
	"LADO_WATCH_SETTINGS_LOAD_FAILED":      {},
	"LADO_WATCH_SETTINGS_SAVE_FAILED":      {},
	"LADO_WORKSPACE_ASSETS_LOAD_FAILED":    {},

	// upstream codes the LADO scan finds through constants or wrappers
	"ORCHESTRATOR_IDENTITY_UPDATE_FAILED": {},
	"SESSION_READ_FAILED":                 {},
}
