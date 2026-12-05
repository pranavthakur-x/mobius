package runstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

const databaseName = "mobius.db"

const schema = `
CREATE TABLE IF NOT EXISTS chats (
	id TEXT PRIMARY KEY, name TEXT NOT NULL, sort_order INTEGER NOT NULL,
	is_active INTEGER NOT NULL DEFAULT 0, deleted_at TEXT,
	is_hidden INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE UNIQUE INDEX IF NOT EXISTS active_chat ON chats(is_active) WHERE is_active = 1;
CREATE TABLE IF NOT EXISTS chat_turns (
	chat_id TEXT NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL, role TEXT NOT NULL, speaker TEXT NOT NULL,
	text TEXT NOT NULL, created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	PRIMARY KEY (chat_id, seq)
);
CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY, chat_id TEXT REFERENCES chats(id), thread_id TEXT NOT NULL DEFAULT '',
	team_id TEXT NOT NULL, role_id TEXT NOT NULL, workspace TEXT NOT NULL,
	user_request TEXT NOT NULL, task TEXT NOT NULL, model TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'interrupted', 'discarded')),
	last_completed_step INTEGER NOT NULL DEFAULT 0, checkpoint_json TEXT,
	execution_workspace TEXT NOT NULL DEFAULT '', isolation TEXT NOT NULL DEFAULT 'shared',
	git_root TEXT NOT NULL DEFAULT '', worktree_root TEXT NOT NULL DEFAULT '',
	base_commit TEXT NOT NULL DEFAULT '', isolation_note TEXT NOT NULL DEFAULT '', merged_at TEXT,
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE TABLE IF NOT EXISTS orchestrations (
	id TEXT PRIMARY KEY, chat_id TEXT NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
	workspace TEXT NOT NULL, user_input TEXT NOT NULL, decision_json TEXT NOT NULL DEFAULT '', reply TEXT NOT NULL DEFAULT '',
	worker_run_id TEXT REFERENCES runs(id), worker_result TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'routing', error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);
CREATE INDEX IF NOT EXISTS orchestrations_by_chat ON orchestrations(chat_id, created_at DESC);
CREATE INDEX IF NOT EXISTS runs_by_chat ON runs(chat_id, updated_at DESC);
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY, thread_id TEXT NOT NULL, run_id TEXT REFERENCES runs(id) ON DELETE CASCADE,
	seq INTEGER NOT NULL, step INTEGER NOT NULL, type TEXT NOT NULL, payload_json TEXT NOT NULL,
	content_ref TEXT, tokens INTEGER, usage_json TEXT, created_at TEXT NOT NULL,
	UNIQUE(thread_id, seq)
);
CREATE INDEX IF NOT EXISTS events_by_run ON events(run_id, id);
`

// Store owns the database used by one CLI session.
type Store struct {
	db        *sql.DB
	workspace string
}

func New(ctx context.Context, workspace string) (*Store, error) {
	path, err := CanonicalWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	root := storageWorkspace(path)
	db, err := openDatabase(ctx, root)
	if err != nil && root == path && isReadOnly(err) && !existingDatabase(path) {
		fallback, fallbackErr := fallbackWorkspace(path)
		if fallbackErr != nil {
			return nil, errors.Join(err, fallbackErr)
		}
		root = fallback
		db, err = openDatabase(ctx, root)
	}
	if err != nil {
		return nil, err
	}
	pruneRunLocks(filepath.Join(root, ".mobius"))
	return &Store{db: db, workspace: root}, nil
}

// ArtifactDir is the directory used for tool outputs in this store.
func (s *Store) ArtifactDir() string { return filepath.Join(s.workspace, ".mobius", "artifacts") }

func storageWorkspace(workspace string) string {
	fallback, err := fallbackWorkspace(workspace)
	if err == nil && existingDatabase(fallback) {
		return fallback
	}
	return workspace
}

func existingDatabase(workspace string) bool {
	info, err := os.Lstat(filepath.Join(workspace, ".mobius", databaseName))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func fallbackWorkspace(workspace string) (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(workspace))
	return filepath.Join(config, "mobius", "workspaces", fmt.Sprintf("%x", hash[:])), nil
}

func isReadOnly(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.EROFS) ||
		(errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_READONLY)
}

func (s *Store) Close() error { return s.db.Close() }

func openDatabase(ctx context.Context, workspace string) (*sql.DB, error) {
	path, err := filepath.Abs(filepath.Join(workspace, ".mobius", databaseName))
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := restrictPermissions(dir, 0o700, true); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	switch {
	case err == nil:
		if err := f.Close(); err != nil {
			return nil, err
		}
	case !os.IsExist(err):
		return nil, err
	default:
		if err := restrictPermissions(path, 0o600, false); err != nil {
			return nil, err
		}
	}
	dsn := sqliteURI(path, "_busy_timeout=5000&_foreign_keys=on&_synchronous=FULL&_txlock=immediate")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := initialize(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initialize Mobius storage: %w", err)
	}
	return db, nil
}

func restrictPermissions(path string, perms os.FileMode, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return fmt.Errorf("invalid storage path %q", path)
	}
	if info.Mode().Perm()&^perms != 0 {
		return os.Chmod(path, info.Mode().Perm()&perms)
	}
	return nil
}

func sqliteURI(path, query string) string {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: query}
	return u.String()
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
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, schema); err != nil {
		return err
	}
	return tx.Commit()
}

func openReadOnly(workspace string) (*sql.DB, error) {
	root, err := CanonicalWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(storageWorkspace(root), ".mobius")
	dirInfo, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !dirInfo.IsDir() {
		return nil, fmt.Errorf("invalid storage directory %q", dir)
	}
	path := filepath.Join(dir, databaseName)
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("invalid storage path %q", path)
	}
	return sql.Open("sqlite", sqliteURI(path, "mode=ro&_busy_timeout=5000"))
}
