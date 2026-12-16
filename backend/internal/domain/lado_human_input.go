package domain

// LADO fork (#143): a person's input to a LADO worker must come from the AO
// desktop app (docs/LJY-PRD/TDD.md §6.3).

// LadoHumanInputRequiresApp is the error code of a refused message or answer
// to a LADO worker that the desktop app did not sign.
const LadoHumanInputRequiresApp = "LADO_HUMAN_INPUT_REQUIRES_APP"

// LadoHumanInputAuditRefused is the audit action of such a refusal.
const LadoHumanInputAuditRefused = "worker.human_input_refused"

// The kinds of a person's input to a worker.
const (
	// LadoHumanInputMessage is a message into the worker's conversation.
	LadoHumanInputMessage = "message"
	// LadoHumanInputAnswer is an answer to the worker's approval or input
	// request.
	LadoHumanInputAnswer = "answer"
)
