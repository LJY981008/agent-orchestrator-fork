package domain

// LadoMigrationRequest asks LADO to hold a number on one sequential track of
// one repository for a task (#128): one above Floor, the largest number the
// base the worker starts from has on the track, with Width digits. Repo is
// empty for a single-repository project, the child repository's folder in a
// workspace.
type LadoMigrationRequest struct {
	Repo  string
	Track string
	Floor int64
	Width int
}

// LadoAuditMigrationReserved is the audit action of a change to a task's
// reservations: new numbers held, and the reservations they replaced or the
// plan dropped.
const LadoAuditMigrationReserved = "migration.reserved"
