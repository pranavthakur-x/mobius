package runstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	IsolationWorktree = "worktree"
	IsolationShared   = "shared"
)

func prepareWorkspace(ctx context.Context, workspace, id string) (Record, *os.File, error) {
	record := Record{
		Workspace:          workspace,
		ExecutionWorkspace: workspace,
		Isolation:          IsolationShared,
	}

	root, err := gitOutput(ctx, workspace, "rev-parse", "--show-toplevel")
	if err != nil {
		return sharedWorkspace(ctx, record, "not a Git repository")
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return sharedWorkspace(ctx, record, "could not resolve Git root")
	}
	record.GitRoot = root
	if pending, err := getPendingMerge(root); err != nil {
		return record, nil, fmt.Errorf("check pending merge conflict: %w", err)
	} else if pending != "" {
		return record, nil, fmt.Errorf("run %s has an unresolved merge conflict; resolve it and run mobius merge %s --continue", pending, pending)
	}

	status, err := gitOutput(ctx, root, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return sharedWorkspace(ctx, record, "could not inspect Git working tree")
	}
	if status != "" {
		return sharedWorkspace(ctx, record, "repository has uncommitted changes")
	}
	base, err := gitOutput(ctx, root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return sharedWorkspace(ctx, record, "repository has no committed starting point")
	}
	commonDir, err := gitOutput(ctx, root, "rev-parse", "--git-common-dir")
	if err != nil {
		return sharedWorkspace(ctx, record, "could not locate shared Git metadata")
	}
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(root, commonDir)
	}
	commonDir, err = filepath.Abs(commonDir)
	if err != nil {
		return sharedWorkspace(ctx, record, "could not resolve shared Git metadata")
	}

	rel, err := filepath.Rel(root, workspace)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return sharedWorkspace(ctx, record, "working directory is outside the Git root")
	}

	worktreeRoot := expectedWorktreeRoot(commonDir, root, id)
	if err := os.MkdirAll(filepath.Dir(worktreeRoot), 0o700); err != nil {
		return sharedWorkspace(ctx, record, "could not create worktree directory")
	}
	if _, err := os.Lstat(worktreeRoot); err == nil {
		return sharedWorkspace(ctx, record, "worktree destination already exists")
	} else if !os.IsNotExist(err) {
		return sharedWorkspace(ctx, record, "could not inspect worktree destination")
	}
	if _, err := gitOutput(ctx, root, "worktree", "add", "--detach", worktreeRoot, base); err != nil {
		return sharedWorkspace(ctx, record, "Git could not create an isolated worktree")
	}

	record.Isolation = IsolationWorktree
	record.WorktreeRoot = worktreeRoot
	record.BaseCommit = base
	record.ExecutionWorkspace = filepath.Join(worktreeRoot, rel)
	record.IsolationNote = "isolated Git worktree"
	return record, nil, nil
}

func expectedWorktreeRoot(commonDir, gitRoot, id string) string {
	pathHash := sha256.Sum256([]byte(gitRoot))
	return filepath.Join(commonDir, "mobius-worktrees", hex.EncodeToString(pathHash[:12]), id)
}

func validateWorktreePaths(ctx context.Context, record Record) error {
	if record.Isolation != IsolationWorktree {
		return nil
	}
	root, err := gitOutput(ctx, record.GitRoot, "rev-parse", "--show-toplevel")
	if err != nil {
		return fmt.Errorf("saved Git root is unavailable: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil || root != record.GitRoot {
		return fmt.Errorf("saved Git root no longer matches %q", record.GitRoot)
	}
	commonDir, err := gitOutput(ctx, root, "rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(root, commonDir)
	}
	commonDir, err = filepath.Abs(commonDir)
	if err != nil {
		return err
	}
	expected := expectedWorktreeRoot(commonDir, root, record.ID)
	if filepath.Clean(record.WorktreeRoot) != filepath.Clean(expected) {
		return fmt.Errorf("saved worktree path is outside Mobius worktree storage")
	}
	rel, err := filepath.Rel(root, record.Workspace)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("saved workspace is outside the Git root")
	}
	expectedExecution := filepath.Clean(filepath.Join(expected, rel))
	if filepath.Clean(record.ExecutionWorkspace) != expectedExecution {
		return fmt.Errorf("saved execution path does not match its worktree")
	}
	return nil
}

func sharedWorkspace(ctx context.Context, record Record, reason string) (Record, *os.File, error) {
	lockRoot := record.GitRoot
	if lockRoot == "" {
		lockRoot = record.Workspace
	}
	lock, err := acquireWorkspaceLock(lockRoot)
	if err != nil {
		return record, nil, fmt.Errorf("shared workspace is already in use: %w", err)
	}
	record.Isolation = IsolationShared
	record.ExecutionWorkspace = record.Workspace
	record.IsolationNote = reason
	return record, lock, nil
}

func acquireWorkspaceLock(root string) (*os.File, error) {
	lockPath := filepath.Join(root, ".mobius", "workspace.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockRun(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func removeWorktree(ctx context.Context, record Record) error {
	if record.Isolation != IsolationWorktree || record.GitRoot == "" || record.WorktreeRoot == "" {
		return nil
	}
	if _, err := os.Stat(record.WorktreeRoot); os.IsNotExist(err) {
		return nil
	}
	_, err := gitOutput(ctx, record.GitRoot, "worktree", "remove", "--force", record.WorktreeRoot)
	return err
}

func sharedLockRoot(record Record) string {
	if record.GitRoot != "" {
		return record.GitRoot
	}
	return record.Workspace
}
