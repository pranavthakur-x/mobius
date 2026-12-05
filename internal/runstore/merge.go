package runstore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Diff writes a run's tracked and untracked changes relative to its starting commit.
func Diff(ctx context.Context, out io.Writer, workspace, id string) error {
	db, err := openReadOnly(workspace)
	if os.IsNotExist(err) {
		_, err := fmt.Fprintln(out, "No runs found.")
		return err
	}
	if err != nil {
		return err
	}
	defer db.Close()
	record, err := readRecord(ctx, db, id)
	if err != nil {
		return err
	}
	if err := validateRunWorkspace(ctx, record); err != nil {
		return err
	}
	if record.Merged {
		return fmt.Errorf("run %s has already been merged", id)
	}
	if record.Status == "discarded" {
		return fmt.Errorf("run %s was discarded", id)
	}
	if record.Isolation != IsolationWorktree {
		return fmt.Errorf("run %s used the shared workspace; Git worktree diff is unavailable", id)
	}
	sanitized := &printableWriter{out: out}
	wrote, err := writePatch(ctx, sanitized, record)
	if flushErr := sanitized.Flush(); err == nil {
		err = flushErr
	}
	if err != nil {
		return err
	}
	if !wrote {
		_, err = io.WriteString(out, "No changes recorded in this worktree.\n")
	}
	return err
}

type printableWriter struct {
	out io.Writer
	buf bytes.Buffer
}

func (w *printableWriter) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		idx := bytes.IndexByte(p, '\n')
		if idx < 0 {
			w.buf.Write(p)
			if w.buf.Len() >= 1<<20 {
				if err := w.Flush(); err != nil {
					return 0, err
				}
			}
			break
		}
		w.buf.Write(p[:idx+1])
		if err := w.Flush(); err != nil {
			return 0, err
		}
		p = p[idx+1:]
	}
	return total, nil
}

func (w *printableWriter) Flush() error {
	if w.buf.Len() == 0 {
		return nil
	}
	line := w.buf.String()
	w.buf.Reset()
	_, err := io.WriteString(w.out, printable(line))
	return err
}

// Merge applies a finished run's patch to the original worktree and stages it.
// It does not create a commit. Git conflicts remain in the user's worktree for review.
func Merge(ctx context.Context, workspace, id string) error {
	run, err := prepareMergeRun(ctx, workspace, id)
	if err != nil {
		return err
	}
	defer run.Close()
	if pending, err := getPendingMerge(run.GitRoot); err != nil {
		return err
	} else if pending != "" {
		return fmt.Errorf("run %s has an unresolved merge conflict; resolve it and run mobius runs merge %s --continue", pending, pending)
	}
	status, err := workspaceStatus(ctx, run.GitRoot)
	if err != nil {
		return err
	}
	if status != "" {
		return fmt.Errorf("original Git workspace has changes; commit, stash, or remove them before merging run %s", id)
	}
	if err := checkWorktreeSymlinks(ctx, run.Record); err != nil {
		return err
	}

	patchDir := filepath.Join(run.GitRoot, ".mobius")
	if err := os.MkdirAll(patchDir, 0o700); err != nil {
		return err
	}
	if err := restrictPermissions(patchDir, 0o700, true); err != nil {
		return err
	}
	file, err := os.CreateTemp(patchDir, "merge-*.patch")
	if err != nil {
		return err
	}
	patchPath := file.Name()
	defer os.Remove(patchPath)
	limit := &patchWriter{out: file, remaining: 256 << 20}
	changed, writeErr := writePatch(ctx, limit, run.Record)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if changed {
		cmd := exec.CommandContext(ctx, "git", "-C", run.GitRoot, "apply", "--3way", "--index", patchPath)
		output, applyErr := cmd.CombinedOutput()
		if applyErr != nil {
			detail := strings.TrimSpace(string(output))
			if detail == "" {
				detail = applyErr.Error()
			}
			kind := "merge_failed"
			unresolved, _ := gitOutput(ctx, run.GitRoot, "ls-files", "-u")
			statusAfter, _ := workspaceStatus(ctx, run.GitRoot)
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
			return fmt.Errorf("git could not apply run %s cleanly; review the original workspace for conflicts:\n%s", id, detail)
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
	run, err := prepareMergeRun(ctx, workspace, id)
	if err != nil {
		return err
	}
	defer run.Close()
	var conflict bool
	if err := run.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE run_id = ? AND type = 'merge_conflict')`, id).Scan(&conflict); err != nil {
		return err
	}
	if !conflict {
		return fmt.Errorf("run %s has no recorded merge conflict to continue", id)
	}

	if pending, err := getPendingMerge(run.GitRoot); err != nil {
		return err
	} else if pending != id {
		return fmt.Errorf("run %s is not the pending merge", id)
	}
	if unresolved, err := gitOutput(ctx, run.GitRoot, "ls-files", "-u"); err != nil {
		return err
	} else if unresolved != "" {
		return fmt.Errorf("unresolved Git conflicts remain; resolve and stage them before continuing")
	}
	status, err := workspaceStatus(ctx, run.GitRoot)
	if err != nil {
		return err
	}
	for _, line := range strings.Split(status, "\n") {
		if strings.HasPrefix(line, "??") {
			return fmt.Errorf("untracked files remain; stage or remove them before continuing")
		}
	}
	unstaged, err := hasUnstagedChanges(ctx, run.GitRoot)
	if err != nil {
		return err
	}
	if unstaged {
		return fmt.Errorf("unstaged changes remain; stage the resolved files before continuing")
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

func prepareMergeRun(ctx context.Context, workspace, id string) (*Run, error) {
	path, err := CanonicalWorkspace(workspace)
	if err != nil {
		return nil, err
	}
	run, err := openRun(ctx, path, id)
	if err != nil {
		return nil, err
	}
	if err := run.lockMergeTarget(ctx, id); err != nil {
		run.Close()
		return nil, err
	}
	return run, nil
}

func (r *Run) lockMergeTarget(ctx context.Context, id string) error {
	record, err := readRecord(ctx, r.db, id)
	if err != nil {
		return err
	}
	r.Record = record
	if r.Merged {
		return fmt.Errorf("run %s has already been merged", id)
	}
	switch r.Status {
	case "discarded", "running":
		return fmt.Errorf("run %s is %s and cannot be merged", id, r.Status)
	}
	if r.Isolation != IsolationWorktree {
		return fmt.Errorf("run %s used the shared workspace and has no isolated changes to merge", id)
	}
	if err := validateRunWorkspace(ctx, record); err != nil {
		return err
	}
	lock, err := acquireWorkspaceLock(r.GitRoot)
	if err != nil {
		return fmt.Errorf("workspace is busy: %w", err)
	}
	r.workspaceLock = lock
	return nil
}

func hasUnstagedChanges(ctx context.Context, root string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "diff", "--quiet", "--")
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

func validateRunWorkspace(ctx context.Context, record Record) error {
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
	writer := &patchWriter{out: out, remaining: -1}
	tracked := exec.CommandContext(ctx, "git", "-C", record.WorktreeRoot, "diff", "--no-ext-diff", "--no-textconv", "--binary", record.BaseCommit, "--")
	if err := streamDiff(tracked, writer, false); err != nil {
		return false, fmt.Errorf("collect tracked changes: %w", err)
	}

	list := exec.CommandContext(ctx, "git", "-C", record.WorktreeRoot, "ls-files", "--others", "--exclude-standard", "-z", "--", ".", ":(exclude,glob)**/.mobius/**")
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
		cmd := exec.CommandContext(ctx, "git", "diff", "--no-index", "--no-ext-diff", "--no-textconv", "--binary", "--", os.DevNull, rel)
		cmd.Dir = record.WorktreeRoot
		if err := streamDiff(cmd, writer, true); err != nil {
			return false, fmt.Errorf("collect untracked change %q: %w", rel, err)
		}
	}
	return writer.wrote, nil
}

type patchWriter struct {
	out       io.Writer
	remaining int64
	wrote     bool
}

func (w *patchWriter) Write(p []byte) (int, error) {
	if w.remaining >= 0 && int64(len(p)) > w.remaining {
		return 0, fmt.Errorf("merge patch exceeds 256 MiB")
	}
	n, err := w.out.Write(p)
	w.wrote = w.wrote || n > 0
	if w.remaining >= 0 {
		w.remaining -= int64(n)
	}
	return n, err
}

func streamDiff(cmd *exec.Cmd, out io.Writer, allowDifferences bool) error {
	// Copy outside exec.Cmd so write failures take precedence over Git's exit code.
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	_, copyErr := io.Copy(out, pipe)
	if copyErr != nil {
		_ = pipe.Close()
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if copyErr != nil {
		return copyErr
	}
	var exitErr *exec.ExitError
	if waitErr == nil || (allowDifferences && errors.As(waitErr, &exitErr) && exitErr.ExitCode() == 1) {
		return nil
	}
	return fmt.Errorf("%w: %s", waitErr, strings.TrimSpace(stderr.String()))
}

func checkWorktreeSymlinks(ctx context.Context, record Record) error {
	rawCmd := exec.CommandContext(ctx, "git", "-C", record.WorktreeRoot, "diff", "--raw", "--no-ext-diff", "--no-textconv", "-z", record.BaseCommit, "--")
	rawOut, err := rawCmd.Output()
	if err != nil {
		return fmt.Errorf("inspect tracked worktree modes: %w", err)
	}
	fields := bytes.Split(rawOut, []byte{0})
	for i := 0; i+1 < len(fields); i += 2 {
		meta := string(fields[i])
		path := string(fields[i+1])
		parts := strings.Fields(meta)
		if len(parts) >= 2 && parts[1] == "120000" {
			return fmt.Errorf("refusing to merge symlink %q from run worktree", path)
		}
		// Rename/copy entries include a second path after the source path.
		if len(parts) >= 5 && (strings.HasPrefix(parts[4], "R") || strings.HasPrefix(parts[4], "C")) {
			i++
		}
	}
	list := exec.CommandContext(ctx, "git", "-C", record.WorktreeRoot, "ls-files", "--others", "--exclude-standard", "-z", "--", ".", ":(exclude,glob)**/.mobius/**")
	untracked, err := list.Output()
	if err != nil {
		return fmt.Errorf("inspect untracked worktree files: %w", err)
	}
	for _, rawPath := range bytes.Split(untracked, []byte{0}) {
		if len(rawPath) == 0 {
			continue
		}
		rel := string(rawPath)
		info, err := os.Lstat(filepath.Join(record.WorktreeRoot, filepath.FromSlash(rel)))
		if err != nil {
			return fmt.Errorf("inspect untracked file %q: %w", rel, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to merge symlink %q from run worktree", rel)
		}
	}
	return nil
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
