package runstore

import (
	"context"
	"fmt"
)

// Discard removes an inactive run's worktree while keeping its history.
func Discard(ctx context.Context, workspace, id string) error {
	path, err := CanonicalWorkspace(workspace)
	if err != nil {
		return err
	}
	run, err := openRun(ctx, path, id)
	if err != nil {
		return err
	}
	defer run.Close()
	run.Record, err = readRecord(ctx, run.db, id)
	if err != nil {
		return err
	}
	if run.Isolation != IsolationWorktree {
		return fmt.Errorf("run %s has no worktree to discard", id)
	}
	if err := validateRunWorkspace(ctx, run.Record); err != nil {
		return err
	}
	lock, err := acquireWorkspaceLock(run.GitRoot)
	if err != nil {
		return fmt.Errorf("workspace is busy: %w", err)
	}
	run.workspaceLock = lock
	pending, err := getPendingMerge(run.GitRoot)
	if err != nil {
		return err
	}
	if pending == id {
		status, err := workspaceStatus(ctx, run.GitRoot)
		if err != nil {
			return err
		}
		if status != "" {
			return fmt.Errorf("resolve the merge or restore a clean git workspace before discarding run %s", id)
		}
		if err := clearPendingMerge(run.GitRoot, id); err != nil {
			return err
		}
	}
	if !run.Merged && run.Status != "discarded" {
		if err := run.Mark(ctx, "discarded", "Worktree discarded by user."); err != nil {
			return err
		}
	}
	return removeWorktree(ctx, run.Record)
}
