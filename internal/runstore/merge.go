package runstore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Diff writes a run's tracked and untracked changes relative to its starting commit.
func Diff(ctx context.Context, out io.Writer, workspace, id string) error {
	record, db, err := loadReadOnly(ctx, workspace, id)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := validateRunWorkspace(ctx, record, workspace); err != nil {
		return err
	}
	if record.Merged {
		return fmt.Errorf("run %s has already been merged", id)
	}
	if record.Isolation != IsolationWorktree {
		return fmt.Errorf("run %s used the shared workspace; Git worktree diff is unavailable", id)
	}
	wrote, err := writePatch(ctx, out, record)
	if err != nil {
		return err
	}
	if !wrote {
		_, err = io.WriteString(out, "No changes recorded in this worktree.\n")
	}
	return err
}

// Merge applies a finished run's patch to the original worktree and stages it.
// It does not create a commit. Git conflicts remain in the user's worktree for review.
func Merge(ctx context.Context, workspace, id string) error {
	path, err := canonicalWorkspace(workspace)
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
	if err := validateRunWorkspace(ctx, run.Record, path); err != nil {
		return err
	}
	if run.Merged {
		return fmt.Errorf("run %s has already been merged", id)
	}
	if run.Status == "running" {
		return fmt.Errorf("run %s is still running; finish or continue it before merging", id)
	}
	if run.Isolation != IsolationWorktree {
		return fmt.Errorf("run %s used the shared workspace and has no isolated changes to merge", id)
	}
	lock, err := acquireWorkspaceLock(sharedLockRoot(run.Record))
	if err != nil {
		return fmt.Errorf("workspace is busy: %w", err)
	}
	run.workspaceLock = lock
	if pending, err := getPendingMerge(run.GitRoot); err != nil {
		return err
	} else if pending != "" {
		return fmt.Errorf("run %s has an unresolved merge conflict; resolve it and run mobius merge %s --continue", pending, pending)
	}
	if _, err := gitOutput(ctx, run.GitRoot, "rev-parse", "--show-toplevel"); err != nil {
		return fmt.Errorf("original Git workspace is unavailable: %w", err)
	}
	status, err := gitOutput(ctx, run.GitRoot, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return err
	}
	if status != "" {
		return fmt.Errorf("original Git workspace has changes; commit, stash, or remove them before merging run %s", id)
	}

	var patch bytes.Buffer
	changed, err := writePatch(ctx, &patch, run.Record)
	if err != nil {
		return err
	}
	if changed {
		file, err := os.CreateTemp("", "mobius-merge-*.patch")
		if err != nil {
			return err
		}
		patchPath := file.Name()
		defer os.Remove(patchPath)
		if err := file.Chmod(0o600); err != nil {
			file.Close()
			return err
		}
		if _, err := file.Write(patch.Bytes()); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}

		cmd := exec.CommandContext(ctx, "git", "-C", run.GitRoot, "apply", "--3way", "--index", patchPath)
		output, applyErr := cmd.CombinedOutput()
		if applyErr != nil {
			detail := strings.TrimSpace(string(output))
			if detail == "" {
				detail = applyErr.Error()
			}
			kind := "merge_failed"
			unresolved, _ := gitOutput(ctx, run.GitRoot, "ls-files", "-u")
			statusAfter, _ := gitOutput(ctx, run.GitRoot, "status", "--porcelain=v1", "--untracked-files=all")
			if unresolved != "" || statusAfter != "" {
				kind = "merge_conflict"
				if markerErr := setPendingMerge(run.GitRoot, id); markerErr != nil {
					detail += "\nCould not create conflict marker: " + markerErr.Error()
				}
			}
			_ = run.Append(ctx, []Event{{Step: run.Step, Kind: kind, Text: detail}})
			if kind == "merge_failed" {
				return fmt.Errorf("could not apply run %s; the original workspace was left unchanged:\n%s", id, detail)
			}
			return fmt.Errorf("Git could not apply run %s cleanly; review the original workspace for conflicts:\n%s", id, detail)
		}
	}
	if err := run.markMerged(ctx, "Changes applied and staged in the original Git workspace."); err != nil {
		return fmt.Errorf("changes were applied, but run history could not be updated: %w", err)
	}
	if err := removeWorktree(ctx, run.Record); err != nil {
		return fmt.Errorf("run was merged, but its worktree could not be removed: %w", err)
	}
	return nil
}

// ContinueMerge records a user's staged conflict resolution after Merge reported
// a conflict. It does not create a commit or alter staged files.
func ContinueMerge(ctx context.Context, workspace, id string) error {
	path, err := canonicalWorkspace(workspace)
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
	if err := validateRunWorkspace(ctx, run.Record, path); err != nil {
		return err
	}
	if run.Merged {
		return fmt.Errorf("run %s has already been merged", id)
	}
	if run.Status == "running" {
		return fmt.Errorf("run %s is still running", id)
	}
	if run.Isolation != IsolationWorktree {
		return fmt.Errorf("run %s has no isolated changes to merge", id)
	}
	var conflict bool
	if err := run.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM run_events WHERE run_id = ? AND kind = 'merge_conflict')`, id).Scan(&conflict); err != nil {
		return err
	}
	if !conflict {
		return fmt.Errorf("run %s has no recorded merge conflict to continue", id)
	}
	lock, err := acquireWorkspaceLock(sharedLockRoot(run.Record))
	if err != nil {
		return fmt.Errorf("workspace is busy: %w", err)
	}
	run.workspaceLock = lock
	if pending, err := getPendingMerge(run.GitRoot); err != nil {
		return err
	} else if pending != "" && pending != id {
		return fmt.Errorf("pending merge conflict belongs to run %s", pending)
	}
	if unresolved, err := gitOutput(ctx, run.GitRoot, "ls-files", "-u"); err != nil {
		return err
	} else if unresolved != "" {
		return fmt.Errorf("unresolved Git conflicts remain; resolve and stage them before continuing")
	}
	status, err := gitOutput(ctx, run.GitRoot, "status", "--porcelain=v1", "--untracked-files=all")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "??") {
			return fmt.Errorf("untracked files remain; stage or remove them before continuing")
		}
	}
	unstaged, err := hasGitDiff(ctx, run.GitRoot, false)
	if err != nil {
		return err
	}
	if unstaged {
		return fmt.Errorf("unstaged changes remain; stage the resolved files before continuing")
	}
	staged, err := hasGitDiff(ctx, run.GitRoot, true)
	if err != nil {
		return err
	}
	if !staged {
		return fmt.Errorf("no staged conflict resolution found")
	}
	if err := run.markMerged(ctx, "User-resolved merge conflict staged in the original Git workspace."); err != nil {
		return err
	}
	if err := clearPendingMerge(run.GitRoot, id); err != nil {
		return fmt.Errorf("run was marked merged, but its conflict marker could not be removed: %w", err)
	}
	if err := removeWorktree(ctx, run.Record); err != nil {
		return fmt.Errorf("run was marked merged, but its worktree could not be removed: %w", err)
	}
	return nil
}

func hasGitDiff(ctx context.Context, root string, cached bool) (bool, error) {
	args := []string{"-C", root, "diff", "--quiet"}
	if cached {
		args = append(args, "--cached")
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	err := cmd.Run()
	if err == nil {
		return false, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return true, nil
	}
	return false, err
}

func loadReadOnly(ctx context.Context, workspace, id string) (Record, *sql.DB, error) {
	path, err := canonicalWorkspace(workspace)
	if err != nil {
		return Record{}, nil, err
	}
	initialized, err := Open(ctx, path)
	if err != nil {
		return Record{}, nil, err
	}
	if err := initialized.Close(); err != nil {
		return Record{}, nil, err
	}
	dbPath := filepath.Join(path, ".mobius", "runs.db")
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(dbPath), RawQuery: "mode=ro&_busy_timeout=5000"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return Record{}, nil, err
	}
	record, err := readRecord(ctx, db, id)
	if err != nil {
		_ = db.Close()
		return Record{}, nil, err
	}
	return record, db, nil
}

func validateRunWorkspace(ctx context.Context, record Record, workspace string) error {
	path, err := canonicalWorkspace(workspace)
	if err != nil {
		return err
	}
	if record.Workspace != path {
		return fmt.Errorf("run belongs to workspace %q", record.Workspace)
	}
	if record.Isolation != IsolationWorktree {
		return nil
	}
	if record.WorktreeRoot == "" || record.BaseCommit == "" {
		return fmt.Errorf("run %s has incomplete Git worktree metadata", record.ID)
	}
	return validateWorktreePaths(ctx, record)
}

func writePatch(ctx context.Context, out io.Writer, record Record) (bool, error) {
	if record.Isolation != IsolationWorktree || record.WorktreeRoot == "" {
		return false, fmt.Errorf("run has no isolated Git worktree")
	}
	if _, err := os.Stat(record.WorktreeRoot); err != nil {
		return false, fmt.Errorf("run worktree is unavailable: %w", err)
	}
	tracked := exec.CommandContext(ctx, "git", "-C", record.WorktreeRoot, "diff", "--binary", record.BaseCommit, "--")
	var trackedOutput bytes.Buffer
	tracked.Stdout = &trackedOutput
	tracked.Stderr = &trackedOutput
	if err := tracked.Run(); err != nil {
		return false, fmt.Errorf("collect tracked changes: %w: %s", err, strings.TrimSpace(trackedOutput.String()))
	}
	wrote := trackedOutput.Len() > 0
	if _, err := io.Copy(out, &trackedOutput); err != nil {
		return false, err
	}

	list := exec.CommandContext(ctx, "git", "-C", record.WorktreeRoot, "ls-files", "--others", "--exclude-standard", "-z")
	untracked, err := list.Output()
	if err != nil {
		return false, fmt.Errorf("list untracked changes: %w", err)
	}
	for _, rawPath := range bytes.Split(untracked, []byte{0}) {
		if len(rawPath) == 0 {
			continue
		}
		rel := string(rawPath)
		if strings.HasPrefix(rel, "-") {
			rel = "./" + rel
		}
		cmd := exec.CommandContext(ctx, "git", "diff", "--no-index", "--binary", "--", "/dev/null", rel)
		cmd.Dir = record.WorktreeRoot
		var output bytes.Buffer
		cmd.Stdout = &output
		cmd.Stderr = &output
		err := cmd.Run()
		var exitErr *exec.ExitError
		if err != nil && (!errors.As(err, &exitErr) || exitErr.ExitCode() != 1) {
			return false, fmt.Errorf("collect untracked change %q: %w: %s", rel, err, strings.TrimSpace(output.String()))
		}
		if output.Len() > 0 {
			wrote = true
			if _, err := io.Copy(out, &output); err != nil {
				return false, err
			}
		}
	}
	return wrote, nil
}

func (r *Run) markMerged(ctx context.Context, detail string) error {
	err := r.write(ctx, []Event{{Step: r.Step, Kind: "merged", Text: detail}}, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE runs SET merged_at = CURRENT_TIMESTAMP,
			updated_at = CURRENT_TIMESTAMP WHERE id = ?`, r.ID)
		return err
	})
	if err != nil {
		return err
	}
	r.Merged = true
	return nil
}
