package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/pressly/goose/v3"
)

// ladoSkillTables are the tables 0043 adds.
var ladoSkillTables = []string{"lado_skill_notes", "lado_skill_reads", "lado_skill_scans"}

// ladoSkillProvider runs the LADO track's migrations on raw, from the
// migration files the store's database was made with.
func ladoSkillProvider(t *testing.T, raw *sql.DB) *goose.Provider {
	t.Helper()
	provider, err := goose.NewProvider(goose.DialectSQLite3, raw, os.DirFS("../migrations_lado"),
		goose.WithTableName("lado_goose_db_version"),
		goose.WithDisableGlobalRegistry(true),
	)
	if err != nil {
		t.Fatalf("prepare LADO migrations: %v", err)
	}
	return provider
}

// ladoTableSnapshot renders every row of every table except the given ones
// and the migration ledgers, in a stable order, to compare a database
// before and after a migration.
func ladoTableSnapshot(t *testing.T, raw *sql.DB, skip []string) string {
	t.Helper()
	var out strings.Builder
	for _, table := range ladoTableNames(t, raw, skip) {
		ladoTableRows(t, raw, table, &out)
	}
	return out.String()
}

// ladoTableNames lists the tables ladoTableSnapshot renders.
func ladoTableNames(t *testing.T, raw *sql.DB, skip []string) []string {
	t.Helper()
	rows, err := raw.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(skip, name) && !strings.HasSuffix(name, "goose_db_version") {
			tables = append(tables, name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
	return tables
}

// ladoTableRows renders every row of one table into out.
func ladoTableRows(t *testing.T, raw *sql.DB, table string, out *strings.Builder) {
	t.Helper()
	rows, err := raw.Query(`SELECT * FROM "` + table + `" ORDER BY 1`)
	if err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	columns, _ := rows.Columns()
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(out, "%s %v\n", table, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
}

// 0043 applies on a database at 0042 without changing a row of the tables
// before it, adds the three skill tables, and goes down and up again.
func TestLadoMigrateSkillUse(t *testing.T) {
	ctx := context.Background()
	_, raw := openLadoQueueStore(t)
	provider := ladoSkillProvider(t, raw)
	if _, err := provider.DownTo(ctx, 42); err != nil {
		t.Fatalf("down to 0042: %v", err)
	}
	for _, table := range ladoSkillTables {
		var n int
		if err := raw.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s at 0042: %d tables (%v), want none", table, n, err)
		}
	}
	// Rows of the tables before 0043, as a database at 0042 has them.
	for _, statement := range []string{
		`INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`,
		`INSERT INTO lado_routine_settings (project_id, disabled, extra_commands_json, updated_at) VALUES ('p', 1, '["npm run e2e"]', CURRENT_TIMESTAMP)`,
		`INSERT INTO lado_auto_approvals (project_id, session_id, category, command, created_at) VALUES ('p', 's', 'read', 'cat x', CURRENT_TIMESTAMP)`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	before := ladoTableSnapshot(t, raw, ladoSkillTables)
	if !strings.Contains(before, "npm run e2e") {
		t.Fatalf("the snapshot misses the rows written at 0042:\n%s", before)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up from 0042: %v", err)
	}
	var version int64
	if err := raw.QueryRow(`SELECT max(version_id) FROM lado_goose_db_version WHERE is_applied`).Scan(&version); err != nil || version < 43 {
		t.Fatalf("LADO version after up = %d (%v), want at least 43", version, err)
	}
	if after := ladoTableSnapshot(t, raw, ladoSkillTables); after != before {
		t.Fatalf("0043 changed existing rows:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	for _, table := range ladoSkillTables {
		var n int
		if err := raw.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s after up: %d rows (%v), want an empty table", table, n, err)
		}
	}
	// Down and up again.
	if _, err := provider.DownTo(ctx, 42); err != nil {
		t.Fatalf("down to 0042 again: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// The skill tables take only the values the domain has.
func TestLadoMigrateSkillUseChecks(t *testing.T) {
	ctx := context.Background()
	_, raw := openLadoQueueStore(t)
	good := []string{
		`INSERT INTO lado_skill_scans (session_id, source_path, scanned_at) VALUES ('s', '/t.jsonl', CURRENT_TIMESTAMP)`,
		`INSERT INTO lado_skill_reads (session_id, skill) VALUES ('s', 'verify')`,
		`INSERT INTO lado_skill_notes (project_id, task_id, session_id, kind, skill, created_at, updated_at)
			VALUES ('p', 't', 's', 'extra', 'verify', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
	}
	for _, statement := range good {
		if _, err := raw.ExecContext(ctx, statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	var state, how string
	var listed, ambiguous int
	var readAt sql.NullTime
	if err := raw.QueryRow(`SELECT state_json FROM lado_skill_scans`).Scan(&state); err != nil || state != "{}" {
		t.Fatalf("default state = %q (%v), want {}", state, err)
	}
	if err := raw.QueryRow(`SELECT listed, how, ambiguous, read_at FROM lado_skill_reads`).Scan(&listed, &how, &ambiguous, &readAt); err != nil ||
		listed != 0 || how != "" || ambiguous != 0 || readAt.Valid {
		t.Fatalf("default read = listed %d how %q ambiguous %d read %v (%v)", listed, how, ambiguous, readAt, err)
	}
	if err := raw.QueryRow(`SELECT state FROM lado_skill_notes`).Scan(&state); err != nil || state != "waiting" {
		t.Fatalf("default note state = %q (%v), want waiting", state, err)
	}
	for name, statement := range map[string]string{
		"a state that is not an object": `UPDATE lado_skill_scans SET state_json = '[]'`,
		"a state that is not JSON":      `UPDATE lado_skill_scans SET state_json = '{'`,
		"an empty source":               `INSERT INTO lado_skill_scans (session_id, source_path, scanned_at) VALUES ('s', '', CURRENT_TIMESTAMP)`,
		"a second scan of a file":       `INSERT INTO lado_skill_scans (session_id, source_path, scanned_at) VALUES ('s', '/t.jsonl', CURRENT_TIMESTAMP)`,
		"an unknown way":                `UPDATE lado_skill_reads SET how = 'grep'`,
		"listed 2":                      `UPDATE lado_skill_reads SET listed = 2`,
		"ambiguous NULL":                `UPDATE lado_skill_reads SET ambiguous = NULL`,
		"an empty skill":                `INSERT INTO lado_skill_reads (session_id, skill) VALUES ('s', '')`,
		"a second read of a skill":      `INSERT INTO lado_skill_reads (session_id, skill) VALUES ('s', 'verify')`,
		"an unknown kind":               `UPDATE lado_skill_notes SET kind = 'fix'`,
		"an unknown state":              `UPDATE lado_skill_notes SET state = 'closed'`,
		"a second same note": `INSERT INTO lado_skill_notes (project_id, task_id, session_id, kind, skill, created_at, updated_at)
			VALUES ('p', 't', 's', 'extra', 'verify', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
	} {
		if _, err := raw.ExecContext(ctx, statement); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
