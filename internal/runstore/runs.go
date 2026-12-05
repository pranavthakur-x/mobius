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
	"strings"
	"sync"

	"mobius/internal/id"
	"mobius/internal/redact"
	"mobius/pkg/events"
	"mobius/pkg/llm"
)

// Record identifies a worker run and its last committed step.
type Record struct {
	ID, ChatID, OrchestrationID, TeamID, RoleID, Workspace, ExecutionWorkspace string
	Request, Task, Model, Status, Isolation, IsolationNote                     string
	GitRoot, WorktreeRoot, BaseCommit, ThreadID                                string
	Step                                                                       int
	Merged                                                                     bool
	Messages                                                                   []llm.Message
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
	ownsDB        bool
	closeOnce     sync.Once
}

// Start saves the initial checkpoint before a worker starts.
func Start(ctx context.Context, record Record) (*Run, error) {
	return start(ctx, nil, record)
}

func (s *Store) Start(ctx context.Context, record Record) (*Run, error) {
	return start(ctx, s, record)
}

func start(ctx context.Context, store *Store, record Record) (*Run, error) {
	record.ID = id.NewID("run")
	record.Status = "running"
	workspace, err := CanonicalWorkspace(record.Workspace)
	if err != nil {
		return nil, err
	}
	record.Workspace = workspace
	if record.ThreadID == "" {
		record.ThreadID = record.ID
	}
	storagePath := workspace
	if store != nil {
		storagePath = store.workspace
	}
	run, err := openRunWithStore(ctx, store, storagePath, record.ID)
	if err != nil {
		return nil, err
	}
	layout, lock, err := prepareWorkspace(ctx, workspace, record.ID)
	if err != nil {
		run.Close()
		return nil, err
	}
	run.workspaceLock = lock
	record.ExecutionWorkspace, record.Isolation, record.IsolationNote = layout.ExecutionWorkspace, layout.Isolation, layout.IsolationNote
	record.GitRoot, record.WorktreeRoot, record.BaseCommit = layout.GitRoot, layout.WorktreeRoot, layout.BaseCommit
	if record.Isolation == IsolationWorktree && len(record.Messages) > 0 {
		var initial []llm.Message
		last := len(record.Messages) - 1
		for i, message := range record.Messages {
			if message.Role == llm.RoleSystem || i == last {
				initial = append(initial, message)
			}
		}
		record.Messages = initial
	}
	run.Record = record
	checkpoint, err := encodeMessages(record.Messages)
	if err == nil {
		err = run.write(ctx, nil, func(tx *sql.Tx) error {
			if err := insertRun(ctx, tx, record, checkpoint); err != nil {
				return err
			}
			return run.insertEvents(ctx, tx, []events.Event{{Type: "workspace", Content: record.IsolationNote + " · " + record.ExecutionWorkspace}})
		})
	}
	if err != nil {
		_ = removeWorktree(context.Background(), run.Record)
		run.Close()
		return nil, fmt.Errorf("save run: %w", err)
	}
	return run, nil
}

var runID = regexp.MustCompile(`^run_[0-9]+_[0-9a-f]{12}$`)

func openRun(ctx context.Context, workspace, id string) (*Run, error) {
	return openRunWithStore(ctx, nil, workspace, id)
}

func openRunWithStore(ctx context.Context, store *Store, workspace, id string) (*Run, error) {
	if !runID.MatchString(id) {
		return nil, fmt.Errorf("invalid run ID %q", id)
	}
	var db *sql.DB
	var err error
	if store == nil {
		var opened *Store
		opened, err = New(ctx, workspace)
		if err != nil {
			return nil, err
		}
		db, workspace = opened.db, opened.workspace
	} else {
		db = store.db
	}
	lock, err := acquireRunFileLock(filepath.Join(workspace, ".mobius", id+".lock"), true)
	if err != nil {
		if store == nil {
			_ = db.Close()
		}
		return nil, fmt.Errorf("cannot acquire run %s: %w", id, err)
	}
	return &Run{db: db, lock: lock, ownsDB: store == nil}, nil
}

// CanonicalWorkspace resolves a workspace to its absolute path.
func CanonicalWorkspace(workspace string) (string, error) {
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
	return resume(ctx, nil, workspace, id)
}

func (s *Store) Resume(ctx context.Context, id string) (*Run, error) {
	return resume(ctx, s, s.workspace, id)
}

func resume(ctx context.Context, store *Store, workspace, id string) (*Run, error) {
	workspace, err := CanonicalWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	run, err := openRunWithStore(ctx, store, workspace, id)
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
		if run.GitRoot == "" {
			if root, gitErr := gitOutput(ctx, run.Workspace, "rev-parse", "--show-toplevel"); gitErr == nil {
				run.GitRoot, _ = CanonicalWorkspace(root)
			}
		}
		run.workspaceLock, err = acquireSharedWorkspaceLock(ctx, run.Record)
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
	r.closeOnce.Do(func() {
		if r.workspaceLock != nil {
			_ = r.workspaceLock.Close()
		}
		if r.ownsDB {
			_ = r.db.Close()
		}
		// Contenders check that the locked file still matches the path.
		_ = os.Remove(r.lock.Name())
		_ = r.lock.Close()
	})
}

// FallBackToSharedWorkspace switches a not-yet-executed isolated run to the
// original workspace when one of its tools cannot be rebound safely.
func (r *Run) FallBackToSharedWorkspace(ctx context.Context, reason string) error {
	if r.Isolation != IsolationWorktree {
		return nil
	}
	lock, err := acquireSharedWorkspaceLock(ctx, r.Record)
	if err != nil {
		return err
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

// Append saves workflow events for the run.
func (r *Run) Append(ctx context.Context, timeline []Event) error {
	return r.write(ctx, timeline, nil)
}

// AppendAgentEvents saves tool starts before the worker executes them.
func (r *Run) AppendAgentEvents(ctx context.Context, batch []events.Event) error {
	return r.write(ctx, nil, func(tx *sql.Tx) error { return r.insertEvents(ctx, tx, batch) })
}

func (r *Run) insertEvents(ctx context.Context, tx *sql.Tx, batch []events.Event) error {
	for _, event := range batch {
		if event.ThreadID == "" {
			event.ThreadID = r.ThreadID
		}
		if err := insertEvent(ctx, tx, r.ID, event); err != nil {
			return err
		}
	}
	return nil
}

// Checkpoint commits a step and its timeline entries together.
func (r *Run) Checkpoint(ctx context.Context, step int, messages []llm.Message, batch []events.Event) error {
	checkpoint, err := encodeMessages(messages)
	if err != nil {
		return err
	}
	err = r.write(ctx, nil, func(tx *sql.Tx) error {
		if err := r.insertEvents(ctx, tx, batch); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE runs SET last_completed_step = ?,
			checkpoint_json = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, step, checkpoint, r.ID)
		return err
	})
	if err == nil {
		r.Step = step
	}
	return err
}

func (r *Run) Mark(ctx context.Context, status, detail string) error {
	return r.write(ctx, []Event{{Step: r.Step, Kind: status, Text: detail}}, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runs SET status = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, status, r.ID)
		return err
	})
}

// MarkResumed updates the model and records a resume in one transaction.
func (r *Run) MarkResumed(ctx context.Context, model, detail string) error {
	return r.write(ctx, []Event{{Step: r.Step, Kind: "running", Text: detail}}, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runs SET model = ?, status = 'running', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, model, r.ID)
		return err
	})
}

func (r *Run) write(ctx context.Context, timeline []Event, update func(*sql.Tx) error) error {
	return (&Store{db: r.db}).withWrite(ctx, func(tx *sql.Tx) error {
		for _, event := range timeline {
			if err := insertEvent(ctx, tx, r.ID, events.Event{
				ThreadID: r.ThreadID, Step: event.Step, Type: events.EventType(event.Kind), Content: event.Text,
			}); err != nil {
				return err
			}
		}
		if update != nil {
			return update(tx)
		}
		return nil
	})
}

// Uncertain reports whether a tool started after the last committed step.
func (r *Run) Uncertain(ctx context.Context) (bool, error) {
	var found bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events
		WHERE run_id = ? AND step > ? AND type = 'tool_started')`, r.ID, r.Step).Scan(&found)
	return found, err
}

func insertRun(ctx context.Context, tx *sql.Tx, r Record, checkpoint any) error {
	if err := ensureChat(ctx, tx, r.ChatID, "", true); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO runs (
		id, chat_id, thread_id, team_id, role_id, workspace, user_request, task, model, status,
		last_completed_step, checkpoint_json, execution_workspace, isolation, git_root, worktree_root,
		base_commit, isolation_note
	) VALUES (?, NULLIF(?, ''), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ChatID, r.ThreadID, r.TeamID, r.RoleID, r.Workspace, redact.Redact(r.Request), redact.Redact(r.Task),
		r.Model, r.Status, r.Step, checkpoint, r.ExecutionWorkspace, r.Isolation,
		r.GitRoot, r.WorktreeRoot, r.BaseCommit, redact.Redact(r.IsolationNote))
	if err != nil {
		return err
	}
	if r.OrchestrationID != "" {
		result, err := tx.ExecContext(ctx, `UPDATE orchestrations SET worker_run_id = ?, status = 'delegated',
			updated_at = CURRENT_TIMESTAMP WHERE id = ? AND chat_id = ? AND worker_run_id IS NULL`, r.ID, r.OrchestrationID, r.ChatID)
		if err != nil {
			return err
		}
		if changed, err := result.RowsAffected(); err != nil || changed != 1 {
			if err != nil {
				return err
			}
			return fmt.Errorf("orchestration %s is unavailable or already has a worker run", r.OrchestrationID)
		}
	}
	return nil
}

func readRecord(ctx context.Context, db *sql.DB, id string) (Record, error) {
	var r Record
	var checkpoint sql.NullString
	err := db.QueryRowContext(ctx, `SELECT id, COALESCE(chat_id, ''), team_id, role_id, workspace, user_request,
		task, model, status, last_completed_step, checkpoint_json, execution_workspace, isolation, git_root,
		worktree_root, base_commit, isolation_note, merged_at IS NOT NULL, thread_id FROM runs WHERE id = ?`, id).
		Scan(&r.ID, &r.ChatID, &r.TeamID, &r.RoleID, &r.Workspace, &r.Request, &r.Task, &r.Model,
			&r.Status, &r.Step, &checkpoint, &r.ExecutionWorkspace, &r.Isolation, &r.GitRoot,
			&r.WorktreeRoot, &r.BaseCommit, &r.IsolationNote, &r.Merged, &r.ThreadID)
	if errors.Is(err, sql.ErrNoRows) {
		return r, fmt.Errorf("run %s was not found", id)
	}
	if err == nil && checkpoint.Valid {
		err = json.Unmarshal([]byte(checkpoint.String), &r.Messages)
	}
	return r, err
}

// Lookup returns the saved workspace and model for a run.
func (s *Store) Lookup(ctx context.Context, id string) (Record, error) {
	return readRecord(ctx, s.db, id)
}

// IsRunID reports whether a value has the form of a generated run ID.
func IsRunID(value string) bool { return runID.MatchString(value) }

// Recheck the path after acquiring the lock. A racing opener may hold a
// descriptor for an old lock file already removed by its previous owner.
func acquireRunFileLock(path string, create bool) (*os.File, error) {
	for {
		file, err := openRunLock(path, create)
		if err != nil {
			return nil, err
		}
		if err := lockRun(file); err != nil {
			_ = file.Close()
			return nil, err
		}
		held, heldErr := file.Stat()
		current, err := os.Lstat(path)
		if heldErr == nil && err == nil && os.SameFile(held, current) {
			return file, nil
		}
		_ = file.Close()
		if heldErr != nil {
			return nil, heldErr
		}
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
}

func pruneRunLocks(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".lock")
		if !ok || !IsRunID(id) || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		lock, err := acquireRunFileLock(path, false)
		if err == nil {
			_ = os.Remove(path)
			_ = lock.Close()
		}
	}
}
