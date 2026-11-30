package runstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"mobius/internal/id"
	"mobius/internal/redact"
	"mobius/pkg/llm"
)

// Record identifies a worker run and its last committed step.
type Record struct {
	ID, ChatID, TeamID, RoleID, Workspace, ExecutionWorkspace string
	Request, Task, Model, Status, Isolation, IsolationNote    string
	GitRoot, WorktreeRoot, BaseCommit                         string
	Step                                                      int
	Merged                                                    bool
	Messages                                                  []llm.Message
}

// Event describes one entry in a run timeline.
type Event struct {
	Step int
	Kind string
	Text string
}

// Run owns a database connection and an exclusive lock for an active run.
type Run struct {
	Record
	db            *sql.DB
	lock          *os.File
	workspaceLock *os.File
}

// Start saves the initial checkpoint before a worker starts.
func Start(ctx context.Context, record Record) (*Run, error) {
	record.ID = id.NewID("run")
	record.Status = "running"
	workspace, err := canonicalWorkspace(record.Workspace)
	if err != nil {
		return nil, err
	}
	record.Workspace = workspace
	run, err := openRun(ctx, workspace, record.ID)
	if err != nil {
		return nil, err
	}
	run.Record = record
	record, run.workspaceLock, err = prepareWorkspace(ctx, workspace, run.ID)
	if err != nil {
		run.Close()
		return nil, err
	}
	record.ID = run.ID
	record.ChatID = run.Record.ChatID
	record.TeamID = run.Record.TeamID
	record.RoleID = run.Record.RoleID
	record.Request = run.Record.Request
	record.Task = run.Record.Task
	record.Model = run.Record.Model
	record.Status = run.Record.Status
	record.Step = run.Record.Step
	record.Messages = run.Record.Messages
	run.Record = record
	checkpoint, err := encodeMessages(record.Messages)
	if err == nil {
		_, err = run.db.ExecContext(ctx, `INSERT INTO runs
			(id, chat_id, team_id, role_id, workspace, user_request, task, model, status, checkpoint_json,
			execution_workspace, isolation, git_root, worktree_root, base_commit, isolation_note)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, record.ID, record.ChatID, record.TeamID,
			record.RoleID, record.Workspace, redact.Redact(record.Request), redact.Redact(record.Task),
			record.Model, record.Status, checkpoint, record.ExecutionWorkspace, record.Isolation,
			record.GitRoot, record.WorktreeRoot, record.BaseCommit, redact.Redact(record.IsolationNote))
	}
	if err != nil {
		_ = removeWorktree(context.Background(), run.Record)
		run.Close()
		return nil, fmt.Errorf("save run: %w", err)
	}
	_ = run.Append(ctx, []Event{{Step: 0, Kind: "workspace", Text: record.IsolationNote + " · " + record.ExecutionWorkspace}})
	return run, nil
}

var runID = regexp.MustCompile(`^run_[0-9]+_[0-9a-f]{12}$`)

func openRun(ctx context.Context, workspace, id string) (*Run, error) {
	if !runID.MatchString(id) {
		return nil, fmt.Errorf("invalid run ID %q", id)
	}
	db, err := Open(ctx, workspace)
	if err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(workspace, ".mobius", id+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err == nil {
		if lockErr := lockRun(lock); lockErr != nil {
			_ = lock.Close()
			err = fmt.Errorf("cannot acquire run %s: %w", id, lockErr)
		}
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Run{db: db, lock: lock}, nil
}

func canonicalWorkspace(workspace string) (string, error) {
	path, err := filepath.Abs(workspace)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved, nil
	}
	return filepath.Clean(path), nil
}

// Resume acquires a run that was interrupted, including an abandoned running row.
func Resume(ctx context.Context, workspace, id string) (*Run, error) {
	workspace, err := canonicalWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	run, err := openRun(ctx, workspace, id)
	if err != nil {
		return nil, err
	}
	run.Record, err = readRecord(ctx, run.db, id)
	if err == nil && run.Status != "interrupted" && run.Status != "running" {
		err = fmt.Errorf("run %s is %s and cannot be continued", id, run.Status)
	}
	if err == nil && run.ExecutionWorkspace == "" {
		run.ExecutionWorkspace = run.Workspace
	}
	if err == nil && run.Isolation == IsolationShared {
		run.workspaceLock, err = acquireWorkspaceLock(sharedLockRoot(run.Record))
		if err != nil {
			err = fmt.Errorf("shared workspace is already in use: %w", err)
		} else if pending, pendingErr := getPendingMerge(sharedLockRoot(run.Record)); pendingErr != nil {
			err = pendingErr
		} else if pending != "" {
			err = fmt.Errorf("run %s has an unresolved merge conflict; resolve it and run mobius merge %s --continue", pending, pending)
		}
	}
	if err == nil && run.Isolation == IsolationWorktree {
		if pathErr := validateWorktreePaths(ctx, run.Record); pathErr != nil {
			err = pathErr
		} else if _, statErr := os.Stat(run.ExecutionWorkspace); statErr != nil {
			err = fmt.Errorf("saved worktree is unavailable at %q: %w", run.ExecutionWorkspace, statErr)
		}
	}
	if err != nil {
		run.Close()
		return nil, err
	}
	return run, nil
}

// Close releases the database connection and the active run lock.
func (r *Run) Close() {
	if r.workspaceLock != nil {
		_ = r.workspaceLock.Close()
	}
	_ = r.db.Close()
	_ = r.lock.Close()
}

// FallBackToSharedWorkspace switches a not-yet-executed isolated run to the
// original workspace when one of its tools cannot be rebound safely.
func (r *Run) FallBackToSharedWorkspace(ctx context.Context, reason string) error {
	if r.Isolation != IsolationWorktree {
		return nil
	}
	lock, err := acquireWorkspaceLock(sharedLockRoot(r.Record))
	if err != nil {
		return fmt.Errorf("shared workspace is already in use: %w", err)
	}
	oldRecord := r.Record
	if _, err := r.db.ExecContext(ctx, `UPDATE runs SET execution_workspace = ?, isolation = ?,
		worktree_root = '', base_commit = '', isolation_note = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		r.Workspace, IsolationShared, redact.Redact(reason), r.ID); err != nil {
		_ = lock.Close()
		return err
	}
	r.workspaceLock = lock
	r.Isolation = IsolationShared
	r.ExecutionWorkspace = r.Workspace
	r.WorktreeRoot = ""
	r.BaseCommit = ""
	r.IsolationNote = reason
	if err := removeWorktree(ctx, oldRecord); err != nil {
		return fmt.Errorf("remove unused run worktree: %w", err)
	}
	return r.Append(ctx, []Event{{Step: r.Step, Kind: "workspace_fallback", Text: reason}})
}

// Append commits events before work that may change the workspace.
func (r *Run) Append(ctx context.Context, events []Event) error {
	return r.write(ctx, events, nil)
}

// Checkpoint commits a step and its timeline entries together.
func (r *Run) Checkpoint(ctx context.Context, step int, messages []llm.Message, events []Event) error {
	checkpoint, err := encodeMessages(messages)
	if err != nil {
		return err
	}
	err = r.write(ctx, events, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runs SET last_completed_step = ?,
			checkpoint_json = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, step, checkpoint, r.ID)
		return err
	})
	if err == nil {
		r.Step = step
	}
	return err
}

// Mark updates the run status and commits the associated timeline entry.
func (r *Run) Mark(ctx context.Context, status, detail string) error {
	return r.write(ctx, []Event{{Step: r.Step, Kind: status, Text: detail}}, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runs SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, status, r.ID)
		return err
	})
}

func (r *Run) write(ctx context.Context, events []Event, update func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, event := range events {
		payload, err := json.Marshal(redact.Redact(event.Text))
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO run_events (run_id, step, kind, payload_json)
			VALUES (?, ?, ?, ?)`, r.ID, event.Step, event.Kind, string(payload)); err != nil {
			return err
		}
	}
	if update != nil {
		if err := update(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Uncertain reports whether a tool started after the last committed step.
func (r *Run) Uncertain(ctx context.Context) (bool, error) {
	var found bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM run_events
		WHERE run_id = ? AND step > ? AND kind = 'tool_started')`, r.ID, r.Step).Scan(&found)
	return found, err
}

func encodeMessages(messages []llm.Message) (string, error) {
	clean := make([]llm.Message, len(messages))
	for i, message := range messages {
		message.Content = redact.Redact(message.Content)
		message.ToolCalls = append([]llm.ToolCall(nil), message.ToolCalls...)
		for j := range message.ToolCalls {
			call := &message.ToolCalls[j]
			args := redact.Redact(call.Function.Arguments)
			if !json.Valid([]byte(args)) {
				args = "{}"
			}
			call.Function.Arguments = args
		}
		clean[i] = message
	}
	encoded, err := json.Marshal(clean)
	return string(encoded), err
}

func readRecord(ctx context.Context, db *sql.DB, id string) (Record, error) {
	var r Record
	var checkpoint sql.NullString
	var mergedAt sql.NullString
	err := db.QueryRowContext(ctx, `SELECT id, chat_id, team_id, role_id, workspace,
		user_request, task, model, status, last_completed_step, checkpoint_json, execution_workspace,
		isolation, git_root, worktree_root, base_commit, isolation_note, merged_at FROM runs WHERE id = ?`, id).
		Scan(&r.ID, &r.ChatID, &r.TeamID, &r.RoleID, &r.Workspace, &r.Request, &r.Task,
			&r.Model, &r.Status, &r.Step, &checkpoint, &r.ExecutionWorkspace, &r.Isolation,
			&r.GitRoot, &r.WorktreeRoot, &r.BaseCommit, &r.IsolationNote, &mergedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("run %s was not found", id)
	}
	if err == nil && checkpoint.Valid {
		err = json.Unmarshal([]byte(checkpoint.String), &r.Messages)
	}
	r.Merged = mergedAt.Valid
	return r, err
}
