package runstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
)

// View lists recent runs or prints one run timeline without modifying the database.
func View(ctx context.Context, out io.Writer, workspace, id string) error {
	workspace, err := canonicalWorkspace(workspace)
	if err != nil {
		return err
	}
	initialized, err := Open(ctx, workspace)
	if err != nil {
		return err
	}
	if err := initialized.Close(); err != nil {
		return err
	}
	path, err := filepath.Abs(filepath.Join(workspace, ".mobius", "runs.db"))
	if err != nil {
		return err
	}
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "mode=ro&_busy_timeout=5000"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return err
	}
	defer db.Close()
	if id == "" {
		return listRuns(ctx, db, out)
	}
	record, err := readRecord(ctx, db, id)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s  %s  %s/%s\nModel: %s\nWorkspace: %s\nExecution workspace: %s\nIsolation: %s (%s)\nRequest: %s\nTask: %s\nLast completed step: %d\n",
		record.ID, displayRunStatus(record), record.TeamID, record.RoleID, printable(record.Model),
		printable(record.Workspace), printable(record.ExecutionWorkspace), printable(record.Isolation),
		printable(record.IsolationNote), printable(record.Request), printable(record.Task), record.Step)
	if record.BaseCommit != "" {
		fmt.Fprintf(out, "Base commit: %s\n", record.BaseCommit)
	}
	rows, err := db.QueryContext(ctx, `SELECT step, kind, payload_json FROM run_events WHERE run_id = ? ORDER BY id`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var event Event
		var payload string
		if err := rows.Scan(&event.Step, &event.Kind, &payload); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(payload), &event.Text); err != nil {
			return err
		}
		kind := event.Kind
		if kind == "tool_started" && event.Step > record.Step {
			kind += " (outcome unconfirmed)"
		}
		fmt.Fprintf(out, "\nStep %d · %s\n%s\n", event.Step, printable(kind), printable(event.Text))
	}
	return rows.Err()
}

func listRuns(ctx context.Context, db *sql.DB, out io.Writer) error {
	rows, err := db.QueryContext(ctx, `SELECT id, status, role_id, user_request, merged_at FROM runs ORDER BY created_at DESC, rowid DESC LIMIT 25`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, status, role, request string
		var mergedAt sql.NullString
		if err := rows.Scan(&id, &status, &role, &request, &mergedAt); err != nil {
			return err
		}
		request, _, _ = strings.Cut(request, "\n")
		display := displayStatus(status)
		if mergedAt.Valid {
			display = "merged"
		}
		fmt.Fprintf(out, "%s  %s  %s  %s\n", id, display, printable(role), printable(request))
	}
	return rows.Err()
}

func displayStatus(status string) string {
	if status == "running" {
		return "running or interrupted"
	}
	return status
}

func displayRunStatus(record Record) string {
	if record.Merged {
		return "merged"
	}
	return displayStatus(record.Status)
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}
