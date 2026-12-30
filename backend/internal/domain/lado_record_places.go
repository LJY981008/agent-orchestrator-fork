package domain

// LadoFeaturesCommand reads which LADO features are on in a project and what
// waits for the developer in each (#278).
const LadoFeaturesCommand = "ao lado features"

const ladoRecordPlaces = "Where things go: a feature's behaviour, intent and constraints in the project's skills; " +
	"what the developer told you to keep and facts of the environment or operations in LADO knowledge notes; " +
	"work to do in an issue. The project memo is AO's handoff note from /clear, not a place to record things."

// LadoRecordPlaces is what goes where, the same for every LADO role (#278):
// how a role records or reports something stays in its own section.
func LadoRecordPlaces() string {
	return ladoRecordPlaces
}

// LadoIssueWriteAlternative ends the notice of a refused write to a LADO
// task's issue.
func LadoIssueWriteAlternative() string {
	return "Put what you meant to write there where it belongs instead. " + ladoRecordPlaces
}
