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
		return record, nil, fmt.Errorf("run %s has an unresolved merge conflict; resolve it and run mobius runs merge %s --continue", pending, pending)
	}

	status, err := workspaceStatus(ctx, root)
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
	worktreeRoot, executionDir, err := resolveWorktreeLayout(ctx, root, workspace, id)
	if err != nil {
		return sharedWorkspace(ctx, record, "could not resolve Git worktree layout")
	}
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

	if info, err := os.Stat(executionDir); err != nil || !info.IsDir() {
		_, _ = gitOutput(ctx, root, "worktree", "remove", "--force", worktreeRoot)
		return sharedWorkspace(ctx, record, "working directory is missing from the starting commit")
	}
	record.Isolation = IsolationWorktree
	record.WorktreeRoot = worktreeRoot
	record.BaseCommit = base
	record.ExecutionWorkspace = executionDir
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
	expected, executionDir, err := resolveWorktreeLayout(ctx, root, record.Workspace, record.ID)
	if err != nil {
		return err
	}
	if filepath.Clean(record.WorktreeRoot) != expected {
		return fmt.Errorf("saved worktree path is outside Mobius worktree storage")
	}
	if filepath.Clean(record.ExecutionWorkspace) != executionDir {
		return fmt.Errorf("saved execution path does not match its worktree")
	}
	return nil
}

func resolveWorktreeLayout(ctx context.Context, gitRoot, workspace, id string) (string, string, error) {
	commonDir, err := gitOutput(ctx, gitRoot, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(gitRoot, commonDir)
	}
	rel, err := filepath.Rel(gitRoot, workspace)
	if err != nil || !filepath.IsLocal(rel) {
		return "", "", fmt.Errorf("workspace is outside the Git root")
	}
	root := expectedWorktreeRoot(commonDir, gitRoot, id)
	return root, filepath.Join(root, rel), nil
}

func sharedWorkspace(ctx context.Context, record Record, reason string) (Record, *os.File, error) {
	lock, err := acquireSharedWorkspaceLock(ctx, record)
	if err != nil {
		return record, nil, err
	}
	record.Isolation = IsolationShared
	record.ExecutionWorkspace = record.Workspace
	record.IsolationNote = reason
	return record, lock, nil
}

func acquireSharedWorkspaceLock(ctx context.Context, record Record) (*os.File, error) {
	root := sharedLockRoot(record)
	lock, err := acquireWorkspaceLock(root)
	if err != nil {
		return nil, fmt.Errorf("shared workspace is already in use: %w", err)
	}
	pending, err := getPendingMerge(root)
	if err == nil && pending != "" {
		err = fmt.Errorf("run %s has an unresolved merge conflict; resolve it and run mobius runs merge %s --continue", pending, pending)
	}
	if err == nil && record.GitRoot != "" {
		var unresolved string
		unresolved, err = gitOutput(ctx, record.GitRoot, "ls-files", "-u")
		if err == nil && unresolved != "" {
			err = fmt.Errorf("resolve unmerged Git files before starting a shared workspace run")
		}
	}
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	return lock, nil
}

func acquireWorkspaceLock(root string) (*os.File, error) {
	lockPath := filepath.Join(root, ".mobius", "workspace.lock")
	dir := filepath.Dir(lockPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := restrictPermissions(dir, 0o700, true); err != nil {
		return nil, err
	}
	file, err := openRunLock(lockPath, true)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = file.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("invalid workspace lock %q", lockPath)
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

// Ignore Mobius runtime files while retaining tracked .mobius changes.
func workspaceStatus(ctx context.Context, root string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	output, err := cmd.Output()
	status := string(output)
	if err != nil {
		return "", err
	}

	var lines []string
	parts := strings.Split(status, "\x00")
	for i := 0; i < len(parts); i++ {
		entry := parts[i]
		if len(entry) < 3 {
			continue
		}
		if strings.HasPrefix(entry, "?? ") {
			path := entry[3:]
			if strings.Contains("/"+path+"/", "/.mobius/") {
				continue
			}
		}
		lines = append(lines, entry)
		if strings.ContainsAny(entry[:2], "RC") {
			i++ // The next NUL entry is the original path of a rename or copy.
		}
	}
	return strings.Join(lines, "\n"), nil
}
