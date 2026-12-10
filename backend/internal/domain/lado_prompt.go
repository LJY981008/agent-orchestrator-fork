package domain

// LadoStandingSection is LADO's part of a session's standing instructions
// (docs/LJY-PRD/TDD.md §5.1). Text is appended to the session's prompt.
// ReplacesOrchestratorRole means Text defines the orchestrator's role in
// place of AO's default orchestrator role and its delegation rules: the
// session manager then leaves AO's role out instead of sending both.
// Recheck is the short block LADO hands a Claude Code session again right
// after a context summary (#121): the session manager writes it to
// LadoRecheckPath and the SessionStart compact hook sends it. Empty means
// no block, and the session manager removes a block written before.
type LadoStandingSection struct {
	Text                     string
	ReplacesOrchestratorRole bool
	Recheck                  string
}
