package store_test

import (
	"context"
	"database/sql"
	"testing"
)

// The browser roles migration (#193) adds three switches to
// lado_project_settings, on by default: a row that names none of them, like
// every row from before the migration, has all three on, and the table takes
// only 0 and 1.
func TestLadoMigrateBrowserRoles(t *testing.T) {
	_, raw := openLadoQueueStore(t)
	ctx := context.Background()
	columns := []string{"browser_single", "browser_part", "browser_integration"}
	for _, column := range columns {
		var notNull int
		var byDefault sql.NullString
		if err := raw.QueryRowContext(ctx, `SELECT "notnull", dflt_value FROM pragma_table_info('lado_project_settings') WHERE name = ?`, column).Scan(&notNull, &byDefault); err != nil {
			t.Fatalf("read column %s: %v", column, err)
		}
		if notNull != 1 || byDefault.String != "1" {
			t.Errorf("column %s: not null = %d, default %q, want 1 and 1", column, notNull, byDefault.String)
		}
	}
	if _, err := raw.ExecContext(ctx, `INSERT INTO lado_project_settings (project_id, lado_mode, updated_at) VALUES ('p', 1, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("insert a row without the browser columns: %v", err)
	}
	for _, column := range columns {
		var on int
		if err := raw.QueryRowContext(ctx, `SELECT `+column+` FROM lado_project_settings WHERE project_id = 'p'`).Scan(&on); err != nil || on != 1 {
			t.Errorf("%s of a row that does not name it = %d (%v), want 1", column, on, err)
		}
		if _, err := raw.ExecContext(ctx, `UPDATE lado_project_settings SET `+column+` = 0`); err != nil {
			t.Errorf("%s = 0 was refused: %v", column, err)
		}
		for _, bad := range []string{"2", "-1", "NULL"} {
			if _, err := raw.ExecContext(ctx, `UPDATE lado_project_settings SET `+column+` = `+bad); err == nil {
				t.Errorf("%s = %s was accepted", column, bad)
			}
		}
	}
}
