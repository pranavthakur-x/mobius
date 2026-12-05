package runstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"mobius/pkg/events"
)

func migrateRuns(ctx context.Context, tx *sql.Tx, path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("invalid legacy runs database %q", path)
	}
	db, err := sql.Open("sqlite", sqliteURI(path, "mode=ro&_busy_timeout=5000"))
	if err != nil {
		return err
	}
	defer db.Close()
	columns, err := legacyWorktreeColumns(ctx, db)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, chat_id, team_id, role_id, workspace, user_request, task,
		model, status, last_completed_step, checkpoint_json, created_at, updated_at, `+columns+` FROM runs ORDER BY rowid`)
	if err != nil {
		return err
	}
	defer rows.Close()
	imported := make(map[string]bool)
	for rows.Next() {
		var run Record
		var checkpoint, merged sql.NullString
		var created, updated string
		if err := rows.Scan(&run.ID, &run.ChatID, &run.TeamID, &run.RoleID, &run.Workspace,
			&run.Request, &run.Task, &run.Model, &run.Status, &run.Step, &checkpoint, &created, &updated,
			&run.ExecutionWorkspace, &run.Isolation, &run.GitRoot, &run.WorktreeRoot, &run.BaseCommit,
			&run.IsolationNote, &merged); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM runs WHERE id = ?)`, run.ID).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if checkpoint.Valid {
			if err := json.Unmarshal([]byte(checkpoint.String), &run.Messages); err != nil {
				return fmt.Errorf("read legacy run %s checkpoint: %w", run.ID, err)
			}
		}
		run.ThreadID = run.ID
		if run.Isolation == IsolationShared {
			if canonical, err := CanonicalWorkspace(run.Workspace); err == nil {
				run.Workspace = canonical
			}
			run.ExecutionWorkspace = run.Workspace
		}
		encoded, err := encodeMessages(run.Messages)
		if err != nil {
			return err
		}
		if err := insertRun(ctx, tx, run, encoded); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE runs SET created_at = ?, updated_at = ?, merged_at = ? WHERE id = ?`,
			created, updated, merged, run.ID); err != nil {
			return err
		}
		imported[run.ID] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return migrateRunEvents(ctx, tx, db, imported)
}

func legacyWorktreeColumns(ctx context.Context, db *sql.DB) (string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('runs')`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	present := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", err
		}
		present[name] = true
	}
	columns := []string{"execution_workspace", "isolation", "git_root", "worktree_root", "base_commit", "isolation_note", "merged_at"}
	fallbacks := []string{"workspace", "'shared'", "''", "''", "''", "''", "NULL"}
	for i, name := range columns {
		if !present[name] {
			columns[i] = fallbacks[i]
		}
	}
	return strings.Join(columns, ", "), rows.Err()
}

func migrateRunEvents(ctx context.Context, tx *sql.Tx, db *sql.DB, imported map[string]bool) error {
	rows, err := db.QueryContext(ctx, `SELECT run_id, step, kind, payload_json, created_at FROM run_events ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var event events.Event
		var payload, stamp string
		if err := rows.Scan(&event.ThreadID, &event.Step, &event.Type, &payload, &stamp); err != nil {
			return err
		}
		if !imported[event.ThreadID] {
			continue
		}
		if err := json.Unmarshal([]byte(payload), &event.Content); err != nil {
			event.Content = payload
		}
		event.Timestamp, err = time.Parse(time.DateTime, stamp)
		if err != nil {
			event.Timestamp, _ = time.Parse(time.RFC3339Nano, stamp)
		}
		if err := insertEvent(ctx, tx, event.ThreadID, event); err != nil {
			return err
		}
	}
	return rows.Err()
}
