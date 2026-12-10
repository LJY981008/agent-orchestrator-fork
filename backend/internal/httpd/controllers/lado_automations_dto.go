package controllers

// LADO fork: DTOs of an automation's LADO settings (issue #135).

// LadoAutomationAllowanceBody is one extra command, URL prefix or tool a
// read-only automation session of a project in LADO mode may use.
type LadoAutomationAllowanceBody struct {
	Kind  string `json:"kind" enum:"command,http_get,tool" description:"command: a command word prefix; a Bash command whose words start with these words exactly runs with any further arguments, optionally piped into head, tail, wc or grep. http_get: an http or https URL prefix a curl -q GET may fetch under. tool: one Claude tool's exact name."`
	Value string `json:"value" description:"The prefix or tool name. A command has at most 256 characters and 16 words of [A-Za-z0-9._/:=@%+,-], and no shell, wrapper, git, gh, ao, curl or file-changing command first; a URL has at most 512 characters, no user info, query, fragment, dot segment or encoded dot or slash; a tool is [A-Za-z0-9_-]{1,128}, not Bash, a writing tool, Task, Agent or an mcp__ao__ tool."`
}

// LadoAutomationAccessResponse is an automation's LADO settings.
type LadoAutomationAccessResponse struct {
	AutomationID     string                        `json:"automationId"`
	Name             string                        `json:"name" description:"The automation's display name."`
	ProjectID        string                        `json:"projectId"`
	LadoMode         bool                          `json:"ladoMode" description:"Whether the automation's project is in LADO mode, the only place these settings take effect."`
	Access           string                        `json:"access" enum:"read_only,writes" description:"read_only, the default: in LADO mode the automation starts as a read-only Claude Code worker session. writes: the automation changes code, so LADO mode refuses to start it."`
	Allowances       []LadoAutomationAllowanceBody `json:"allowances" description:"The extra allowances of the automation's read-only sessions, always an array; empty by default."`
	AllowancesSha256 string                        `json:"allowancesSha256" description:"The sha256 of the allowances' canonical JSON; a change sends it back as allowancesBase."`
}

// UpdateLadoAutomationAccessRequest changes an automation's access. It needs
// no presence proof: writes only makes LADO mode refuse the automation.
type UpdateLadoAutomationAccessRequest struct {
	Access string `json:"access" enum:"read_only,writes" description:"Another value refuses with 400 LADO_AUTOMATION_ACCESS_INVALID."`
}

// UpdateLadoAutomationAllowancesRequest replaces an automation's extra
// allowances. It needs the desktop app's presence proof for
// automation.allowances on the automation id over these exact bytes.
type UpdateLadoAutomationAllowancesRequest struct {
	Allowances     []LadoAutomationAllowanceBody `json:"allowances" description:"The whole list, at most 20 items, none twice; values are trimmed. An invalid list refuses with 400 LADO_AUTOMATION_ALLOWANCES_INVALID and details.problems, each with its index (-1 for the list), field and reason."`
	AllowancesBase string                        `json:"allowancesBase" description:"The allowancesSha256 of the list the change was made against. Another list refuses with 409 LADO_AUTOMATION_ALLOWANCES_CHANGED and the current details.allowancesSha256."`
}
