package runstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mobius/internal/tui/markdown"
	"mobius/pkg/events"
	"os"
	"strings"
	"unicode"
)

// View lists recent runs or prints one run timeline without modifying the database.
func View(ctx context.Context, out io.Writer, workspace, id string) error {
	db, err := openReadOnly(workspace)
	if os.IsNotExist(err) {
		_, err := fmt.Fprintln(out, "No runs found.")
		return err
	}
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
		fmt.Fprintf(out, "Base commit: %s\n", printable(record.BaseCommit))
	}
	return viewEvents(ctx, out, db, record)
}

// ViewOrchestration prints a saved request and its linked worker outcome.
func ViewOrchestration(ctx context.Context, out io.Writer, workspace, id string) error {
	db, err := openReadOnly(workspace)
	if os.IsNotExist(err) {
		return fmt.Errorf("orchestration %s was not found", id)
	}
	if err != nil {
		return err
	}
	defer db.Close()
	var hasOrchestrations bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM sqlite_schema WHERE type = 'table' AND name = 'orchestrations')`).Scan(&hasOrchestrations)
	if err != nil {
		return err
	}
	if !hasOrchestrations {
		return fmt.Errorf("orchestration %s was not found", id)
	}
	o, err := readOrchestration(ctx, db, id)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Orchestration %s\nChat: %s\nStatus: %s\nRequest: %s\nDecision: %s\nReply: %s\nWorker run: %s\nOutcome: %s\nError: %s\n",
		o.ID, printable(o.ChatID), displayStatus(o.Status), printable(o.UserInput), printable(o.DecisionJSON),
		printable(o.Reply), printable(o.WorkerRunID), printable(o.WorkerResult), printable(o.Error))
	return err
}

func viewEvents(ctx context.Context, out io.Writer, db *sql.DB, record Record) error {
	rows, err := db.QueryContext(ctx, `SELECT payload_json FROM events WHERE run_id = ? ORDER BY id`, record.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var event events.Event
		var payload string
		if err := rows.Scan(&payload); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return err
		}
		kind, detail := string(event.Type), event.Content
		if event.ToolName != "" {
			detail = event.ToolName + " (" + event.ToolCallID + ")"
			for _, value := range []string{event.ToolArgs, event.ToolOutput, event.ToolError} {
				if value != "" {
					detail += "\n" + value
				}
			}
		}
		if event.Type == events.EventToolStarted && event.Step > record.Step {
			kind += " (outcome unconfirmed)"
		}
		if _, err := fmt.Fprintf(out, "\nStep %d · %s\n%s\n", event.Step, printable(kind), printable(detail)); err != nil {
			return err
		}
	}
	return rows.Err()
}

func listRuns(ctx context.Context, db *sql.DB, out io.Writer) error {
	rows, err := db.QueryContext(ctx, `SELECT id, status, role_id, user_request, merged_at
		FROM runs ORDER BY created_at DESC, rowid DESC LIMIT 25`)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		found = true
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
		if _, err := fmt.Fprintf(out, "%s  %s  %s  %s\n", printable(id), display, printable(role), printable(request)); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !found {
		_, err = fmt.Fprintln(out, "No runs found.")
	}
	return err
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
	}, markdown.StripANSI(s))
}
