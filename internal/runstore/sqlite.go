package runstore

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

var schema = []string{
	`CREATE TABLE IF NOT EXISTS runs (
		id                  TEXT PRIMARY KEY NOT NULL,
		chat_id             TEXT NOT NULL,
		team_id             TEXT NOT NULL,
		role_id             TEXT NOT NULL,
		workspace           TEXT NOT NULL,
		user_request        TEXT NOT NULL,
		task                TEXT NOT NULL,
		model               TEXT NOT NULL,
		status              TEXT NOT NULL
		                    CHECK (status IN ('running', 'completed', 'failed', 'interrupted')),
		last_completed_step INTEGER NOT NULL DEFAULT 0,
		checkpoint_json     TEXT,
		created_at          TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at          TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE TABLE IF NOT EXISTS run_events (
		id           INTEGER PRIMARY KEY,
		run_id       TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
		step         INTEGER NOT NULL,
		kind         TEXT NOT NULL,
		payload_json TEXT NOT NULL,
		created_at   TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`,
	`CREATE INDEX IF NOT EXISTS runs_by_chat
		ON runs (chat_id, updated_at DESC)`,
	`CREATE INDEX IF NOT EXISTS events_by_run
		ON run_events (run_id, id)`,
}

var migrations = []struct {
	name string
	sql  string
}{
	{"execution_workspace", `ALTER TABLE runs ADD COLUMN execution_workspace TEXT NOT NULL DEFAULT ''`},
	{"isolation", `ALTER TABLE runs ADD COLUMN isolation TEXT NOT NULL DEFAULT 'shared'`},
	{"git_root", `ALTER TABLE runs ADD COLUMN git_root TEXT NOT NULL DEFAULT ''`},
	{"worktree_root", `ALTER TABLE runs ADD COLUMN worktree_root TEXT NOT NULL DEFAULT ''`},
	{"base_commit", `ALTER TABLE runs ADD COLUMN base_commit TEXT NOT NULL DEFAULT ''`},
	{"isolation_note", `ALTER TABLE runs ADD COLUMN isolation_note TEXT NOT NULL DEFAULT ''`},
	{"merged_at", `ALTER TABLE runs ADD COLUMN merged_at TEXT`},
}

// Open initializes the workspace's run database. The caller owns the returned DB.
func Open(ctx context.Context, workspace string) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(workspace, ".mobius", "runs.db"))
	if err != nil {
		return nil, fmt.Errorf("resolve run database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create run database directory: %w", err)
	}

	// Create new databases with owner-only permissions.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	switch {
	case err == nil:
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("close new run database file: %w", err)
		}
	case !os.IsExist(err):
		return nil, fmt.Errorf("create run database file: %w", err)
	}

	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	options := url.Values{
		"_busy_timeout": {"5000"},
		"_foreign_keys": {"on"},
		"_synchronous":  {"FULL"},
	}
	dsn.RawQuery = options.Encode()

	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, fmt.Errorf("open run database: %w", err)
	}
	db.SetMaxOpenConns(1)

	if err := initialize(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize run database: %w", err)
	}
	return db, nil
}

func initialize(ctx context.Context, db *sql.DB) error {
	var mode string
	if err := db.QueryRowContext(ctx, `PRAGMA journal_mode = WAL`).Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("expected WAL journal mode, got %q", mode)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, statement := range schema {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return migrate(ctx, db)
}

func migrate(ctx context.Context, db *sql.DB) error {
	columns := make(map[string]struct{})
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(runs)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, primaryKey int
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		columns[name] = struct{}{}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	addedExecutionWorkspace := false
	for _, migration := range migrations {
		if _, ok := columns[migration.name]; ok {
			continue
		}
		if _, err := db.ExecContext(ctx, migration.sql); err != nil {
			present, inspectErr := hasColumn(ctx, db, migration.name)
			if inspectErr != nil || !present {
				return fmt.Errorf("add runs.%s: %w", migration.name, err)
			}
		}
		if migration.name == "execution_workspace" {
			addedExecutionWorkspace = true
		}
	}
	if addedExecutionWorkspace {
		_, err = db.ExecContext(ctx, `UPDATE runs SET execution_workspace = workspace WHERE execution_workspace = ''`)
	}
	return err
}

func hasColumn(ctx context.Context, db *sql.DB, name string) (bool, error) {
	rows, err := db.QueryContext(ctx, `PRAGMA table_info(runs)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var column, columnType string
		var notNull, primaryKey int
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &column, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			return false, err
		}
		if column == name {
			return true, nil
		}
	}
	return false, rows.Err()
}
