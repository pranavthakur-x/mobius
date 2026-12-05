package runstore

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mobius/internal/testgit"
	"mobius/pkg/events"
	"mobius/pkg/llm"
	"mobius/pkg/session"
)

func TestChatsAndEventsReloadFromSQLite(t *testing.T) {
	ctx := context.Background()
	workspace := t.TempDir()
	store, err := New(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureChat(ctx, "chat", "New Chat"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendTurn(ctx, "chat", "New Chat", session.TranscriptTurn{Role: "user", Text: "review the config"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Append(ctx, events.Event{ThreadID: "chat", Type: events.EventUserMessage, Content: "sk-testsecret123456"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := New(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	chats, active, err := reopened.LoadChats(ctx)
	if err != nil || len(chats) != 1 || active != "chat" || chats[0].Name != "review the config" ||
		len(chats[0].Turns) != 1 || chats[0].Turns[0].Text != "review the config" {
		t.Fatalf("saved chats = %+v, active %q, error %v", chats, active, err)
	}
	log, err := reopened.GetEvents(ctx, "chat")
	if err != nil || len(log) != 1 || log[0].Content != "[REDACTED]" {
		t.Fatalf("saved events = %+v, error %v", log, err)
	}
	if err := reopened.DeleteChat(ctx, "chat"); err != nil {
		t.Fatal(err)
	}
	if chats, _, err := reopened.LoadChats(ctx); err != nil || len(chats) != 0 {
		t.Fatalf("chats after deletion = %+v, error %v", chats, err)
	}
}

func TestStartResumeAndMergeWorktree(t *testing.T) {
	ctx := context.Background()
	workspace := testgit.New(t)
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
	status := testgit.Run(t, workspace, "status", "--porcelain")
	if !strings.Contains(status, "M  main.go") || !strings.Contains(status, "A  new.txt") {
		t.Fatalf("merge did not stage changes:\n%s", status)
	}
	if _, err := os.Stat(run.WorktreeRoot); !os.IsNotExist(err) {
		t.Fatalf("merged worktree still exists or could not be checked: %v", err)
	}
}

func TestSharedWorkspaceLockSerializesRuns(t *testing.T) {
	ctx := context.Background()
	workspace := testgit.New(t)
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
	workspace := testgit.New(t)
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
	workspace := testgit.New(t)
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
	if err := os.WriteFile(filepath.Join(workspace, ".git", "info", "exclude"), []byte(".mobius/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	testgit.Snapshot(t, workspace, "base update")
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
	testgit.Run(t, workspace, "add", "main.go")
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

func TestInspectEmptyWorkspaceDoesNotCreateStorage(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := View(ctx, io.Discard, dir, ""); err != nil {
		t.Fatal(err)
	}
	if err := Diff(ctx, io.Discard, dir, "run_123_abcdef123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".mobius")); !os.IsNotExist(err) {
		t.Fatalf("inspection touched the workspace: %v", err)
	}
}

func TestDiscardWorktreeKeepsHistory(t *testing.T) {
	ctx := context.Background()
	dir := testgit.New(t)
	run, err := Start(ctx, Record{Workspace: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer run.Close()
	if err := Discard(ctx, dir, run.ID); err == nil {
		t.Fatal("discard acquired an active run")
	}
	run.Close()
	if err := Discard(ctx, dir, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(run.WorktreeRoot); !os.IsNotExist(err) {
		t.Fatalf("discarded worktree still exists: %v", err)
	}
	var view bytes.Buffer
	if err := View(ctx, &view, dir, run.ID); err != nil || !strings.Contains(view.String(), "discarded") {
		t.Fatalf("discarded run history %q, error %v", view.String(), err)
	}
}

func TestPendingMergeRejectsSymlinkWithoutLeakingContents(t *testing.T) {
	ctx := context.Background()
	workspace := testgit.New(t)
	outside := t.TempDir()
	secretPath := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secretPath, []byte("SUPER_SECRET_TOKEN_XYZ\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mobiusDir := filepath.Join(workspace, ".mobius")
	if err := os.MkdirAll(mobiusDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretPath, filepath.Join(mobiusDir, pendingMergeFile)); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	_, err := Start(ctx, Record{Workspace: workspace})
	if err == nil {
		t.Fatal("expected symlinked pending merge marker to fail")
	}
	if strings.Contains(err.Error(), "SUPER_SECRET_TOKEN_XYZ") {
		t.Fatalf("pending merge error leaked symlink target content: %v", err)
	}
}

func TestWorkspaceLockAndReadOnlyOpenRejectSymlinks(t *testing.T) {
	workspace, outside := t.TempDir(), t.TempDir()
	mobiusDir := filepath.Join(workspace, ".mobius")
	if err := os.MkdirAll(mobiusDir, 0o700); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outside, "target.txt")
	if err := os.WriteFile(outsideFile, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(mobiusDir, "workspace.lock")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if lock, err := acquireWorkspaceLock(workspace); err == nil {
		_ = lock.Close()
		t.Fatal("acquireWorkspaceLock followed a symlink")
	}

	if err := os.Symlink(outsideFile, filepath.Join(mobiusDir, databaseName)); err != nil {
		t.Fatal(err)
	}
	if db, err := openReadOnly(workspace); err == nil {
		_ = db.Close()
		t.Fatal("openReadOnly followed a symlink")
	}
}

func TestDiffStripsANSIAndMergeRejectsSymlinks(t *testing.T) {
	ctx := context.Background()
	workspace := testgit.New(t)
	outside := t.TempDir()
	outsideSecret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	run, err := Start(ctx, Record{Workspace: workspace, Messages: []llm.Message{{Role: llm.RoleUser, Content: "task"}}})
	if err != nil {
		t.Fatal(err)
	}
	worktree := run.ExecutionWorkspace
	if err := os.WriteFile(filepath.Join(worktree, "ansi.txt"), []byte("hello \x1b]52;c;cHdu\x07\x1b[31mworld\x1b[0m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(worktree, "leak.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := run.CloseAndMarkCompleted(ctx); err != nil {
		t.Fatal(err)
	}

	var diff bytes.Buffer
	if err := Diff(ctx, &diff, workspace, run.ID); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diff.String(), "\x1b") || strings.Contains(diff.String(), "\x07") {
		t.Fatalf("diff retained raw terminal escapes:\n%q", diff.String())
	}
	if !strings.Contains(diff.String(), "hello world") {
		t.Fatalf("diff lost sanitized content:\n%s", diff.String())
	}

	if err := Merge(ctx, workspace, run.ID); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("expected merge to reject symlink, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(workspace, "leak.txt")); !os.IsNotExist(err) {
		t.Fatalf("symlink was merged into main workspace: %v", err)
	}
}

func TestSaveDecisionRedactsSecretsAtStorageBoundary(t *testing.T) {
	ctx := context.Background()
	store, err := New(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	orchID, err := store.StartOrchestration(ctx, "chat", store.workspace, "hello")
	if err != nil {
		t.Fatal(err)
	}
	err = store.SaveDecision(ctx, orchID, `{"action":"reply","task":"use sk-testsecret123456"}`, "reply sk-testsecret123456", "replied")
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.LookupOrchestration(ctx, orchID)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.DecisionJSON, "sk-testsecret") || strings.Contains(got.Reply, "sk-testsecret") {
		t.Fatalf("SaveDecision persisted unredacted secret: %+v", got)
	}
}
