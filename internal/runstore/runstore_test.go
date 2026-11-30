package runstore

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"mobius/pkg/llm"
)

func TestOpenMigratesExistingRunDatabase(t *testing.T) {
	ctx := context.Background()
	workspace := t.TempDir()
	dir := filepath.Join(workspace, ".mobius")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, "runs.db")))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE runs (
		id TEXT PRIMARY KEY NOT NULL, chat_id TEXT NOT NULL, team_id TEXT NOT NULL,
		role_id TEXT NOT NULL, workspace TEXT NOT NULL, user_request TEXT NOT NULL,
		task TEXT NOT NULL, model TEXT NOT NULL, status TEXT NOT NULL,
		last_completed_step INTEGER NOT NULL DEFAULT 0, checkpoint_json TEXT,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP, updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE run_events (
		id INTEGER PRIMARY KEY, run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
		step INTEGER NOT NULL, kind TEXT NOT NULL, payload_json TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP)`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO runs (id, chat_id, team_id, role_id, workspace, user_request, task, model, status, checkpoint_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, "run_123_abcdef123456", "chat", "team", "role", workspace, "request", "task", "model", "interrupted", `[]`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := Open(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	record, err := readRecord(ctx, upgraded, "run_123_abcdef123456")
	if err != nil {
		t.Fatal(err)
	}
	if record.ExecutionWorkspace != workspace || record.Isolation != IsolationShared {
		t.Fatalf("migrated run = %+v", record)
	}
}

func TestStartResumeAndMergeWorktree(t *testing.T) {
	ctx := context.Background()
	workspace := newGitWorkspace(t)
	run, err := Start(ctx, Record{Workspace: workspace, ChatID: "chat", TeamID: "engineering", RoleID: "software_engineer", Request: "change files", Task: "change files", Model: "test-model", Messages: []llm.Message{{Role: llm.RoleUser, Content: "change files"}}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Isolation != IsolationWorktree {
		t.Fatalf("isolation = %q, note %q", run.Isolation, run.IsolationNote)
	}
	if run.ExecutionWorkspace == workspace || run.WorktreeRoot == "" {
		t.Fatalf("execution workspace was not isolated: %+v", run.Record)
	}
	worktree := run.ExecutionWorkspace
	if err := run.CloseAndMarkCompleted(ctx); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte("package main\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "new.txt"), []byte("new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var diff bytes.Buffer
	if err := Diff(ctx, &diff, workspace, run.ID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff.String(), "changed") || !strings.Contains(diff.String(), "new.txt") {
		t.Fatalf("diff omitted changes:\n%s", diff.String())
	}
	if err := Merge(ctx, workspace, run.ID); err != nil {
		t.Fatal(err)
	}
	main, err := os.ReadFile(filepath.Join(workspace, "main.go"))
	if err != nil || !strings.Contains(string(main), "changed") {
		t.Fatalf("merged file = %q, error %v", main, err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "new.txt")); err != nil {
		t.Fatalf("new file was not merged: %v", err)
	}
	status := gitTest(t, workspace, "status", "--porcelain")
	if !strings.Contains(status, "M  main.go") || !strings.Contains(status, "A  new.txt") {
		t.Fatalf("merge did not stage changes:\n%s", status)
	}
	if _, err := os.Stat(run.WorktreeRoot); !os.IsNotExist(err) {
		t.Fatalf("merged worktree still exists or could not be checked: %v", err)
	}
}

func TestSharedWorkspaceLockSerializesRuns(t *testing.T) {
	ctx := context.Background()
	workspace := newGitWorkspace(t)
	if err := os.WriteFile(filepath.Join(workspace, "local.txt"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := Start(ctx, Record{Workspace: workspace})
	if err != nil {
		t.Fatal(err)
	}
	if first.Isolation != IsolationShared {
		t.Fatalf("dirty repository isolation = %q", first.Isolation)
	}
	if _, err := Start(ctx, Record{Workspace: workspace}); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("second shared run error = %v, want workspace lock contention", err)
	}
	first.Close()
	resumed, err := Resume(ctx, workspace, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Isolation != IsolationShared || resumed.ExecutionWorkspace != canonical {
		t.Fatalf("resumed workspace = %+v", resumed.Record)
	}
	if _, err := Start(ctx, Record{Workspace: workspace}); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("run during shared resume error = %v, want lock contention", err)
	}
	resumed.Close()
}

func TestWorktreeResumeKeepsSavedPathAndLock(t *testing.T) {
	ctx := context.Background()
	workspace := newGitWorkspace(t)
	run, err := Start(ctx, Record{Workspace: workspace, Messages: []llm.Message{{Role: llm.RoleUser, Content: "task"}}})
	if err != nil {
		t.Fatal(err)
	}
	worktree := run.ExecutionWorkspace
	if _, err := Resume(ctx, workspace, run.ID); err == nil {
		t.Fatal("resume unexpectedly acquired an active run")
	}
	run.Close()
	resumed, err := Resume(ctx, workspace, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer resumed.Close()
	if resumed.ExecutionWorkspace != worktree {
		t.Fatalf("resumed in %q, want saved worktree %q", resumed.ExecutionWorkspace, worktree)
	}
	if len(resumed.Messages) != 1 || resumed.Messages[0].Content != "task" {
		t.Fatalf("saved messages were not restored: %+v", resumed.Messages)
	}
}

func TestMergeConflictBlocksRunsUntilResolutionContinues(t *testing.T) {
	ctx := context.Background()
	workspace := newGitWorkspace(t)
	run, err := Start(ctx, Record{Workspace: workspace, Messages: []llm.Message{{Role: llm.RoleUser, Content: "task"}}})
	if err != nil {
		t.Fatal(err)
	}
	worktree := run.ExecutionWorkspace
	if err := os.WriteFile(filepath.Join(worktree, "main.go"), []byte("package main\n// agent\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\n// base update\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitTestChange(t, workspace, "base update")
	if err := run.Mark(ctx, "completed", "done"); err != nil {
		t.Fatal(err)
	}
	run.Close()
	if err := Merge(ctx, workspace, run.ID); err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("merge error = %v, want conflict", err)
	}
	if _, err := Start(ctx, Record{Workspace: workspace}); err == nil || !strings.Contains(err.Error(), "unresolved merge conflict") {
		t.Fatalf("new run error = %v, want pending conflict block", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\n// resolved\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, workspace, "add", "main.go")
	if err := ContinueMerge(ctx, workspace, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(workspace, ".mobius", pendingMergeFile)); !os.IsNotExist(err) {
		t.Fatalf("pending conflict marker remains: %v", err)
	}
	if _, err := os.Stat(run.WorktreeRoot); !os.IsNotExist(err) {
		t.Fatalf("resolved worktree still exists: %v", err)
	}
}

func (r *Run) CloseAndMarkCompleted(ctx context.Context) error {
	if err := r.Mark(ctx, "completed", "done"); err != nil {
		r.Close()
		return err
	}
	r.Close()
	return nil
}

func newGitWorkspace(t *testing.T) string {
	t.Helper()
	workspace := t.TempDir()
	gitTest(t, workspace, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(workspace, ".gitignore"), []byte(".mobius/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "main.go"), []byte("package main\n// initial\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitTest(t, workspace, "add", ".gitignore", "main.go")
	tree := gitTest(t, workspace, "write-tree")
	commitData := "tree " + tree + "\nauthor Mobius Tests <mobius-test@example.invalid> 0 +0000\ncommitter Mobius Tests <mobius-test@example.invalid> 0 +0000\n\ninitial\n"
	commit := gitInputTest(t, workspace, commitData, "hash-object", "-w", "-t", "commit", "--stdin")
	gitTest(t, workspace, "update-ref", "refs/heads/main", commit)
	gitTest(t, workspace, "symbolic-ref", "HEAD", "refs/heads/main")
	return workspace
}

func commitTestChange(t *testing.T, workspace, message string) {
	t.Helper()
	gitTest(t, workspace, "add", "-A")
	tree := gitTest(t, workspace, "write-tree")
	parent := gitTest(t, workspace, "rev-parse", "HEAD")
	cmd := exec.Command("git", "-C", workspace, "-c", "user.name=Mobius Tests", "-c", "user.email=mobius-test@example.invalid", "commit-tree", tree, "-p", parent, "-m", message)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git commit-tree: %v\n%s", err, output)
	}
	gitTest(t, workspace, "update-ref", "refs/heads/main", strings.TrimSpace(string(output)))
}

func gitTest(t *testing.T, workspace string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", workspace}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

func gitInputTest(t *testing.T, workspace, input string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", workspace}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}
