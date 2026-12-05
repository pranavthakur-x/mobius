package runstore

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	pendingMergeFile     = "pending-merge-conflict"
	maxPendingMergeBytes = 128
)

func getPendingMerge(root string) (string, error) {
	dir := filepath.Join(root, ".mobius")
	dirInfo, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !dirInfo.IsDir() {
		return "", fmt.Errorf("invalid storage directory %q", dir)
	}
	rootFS, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer rootFS.Close()
	info, err := rootFS.Lstat(pendingMergeFile)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("invalid pending merge marker %q", filepath.Join(dir, pendingMergeFile))
	}
	file, err := rootFS.Open(pendingMergeFile)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxPendingMergeBytes))
	if err != nil {
		return "", err
	}
	pending := strings.TrimSpace(string(data))
	if pending == "" {
		return "", nil
	}
	if !IsRunID(pending) {
		return "", fmt.Errorf("invalid pending merge marker %q", filepath.Join(dir, pendingMergeFile))
	}
	return pending, nil
}

func setPendingMerge(root, id string) error {
	if !IsRunID(id) {
		return fmt.Errorf("invalid run ID %q", id)
	}
	dir := filepath.Join(root, ".mobius")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := restrictPermissions(dir, 0o700, true); err != nil {
		return err
	}
	path := filepath.Join(dir, pendingMergeFile)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if os.IsExist(err) {
		pending, readErr := getPendingMerge(root)
		if readErr != nil {
			return readErr
		}
		if pending == id {
			return nil
		}
		return fmt.Errorf("merge conflict %s is already pending", pending)
	}
	if err != nil {
		return err
	}
	if _, err := file.WriteString(id + "\n"); err != nil {
		file.Close()
		_ = os.Remove(path)
		return err
	}
	return file.Close()
}

func clearPendingMerge(root, id string) error {
	path := filepath.Join(root, ".mobius", pendingMergeFile)
	pending, err := getPendingMerge(root)
	if err != nil || pending == "" {
		return err
	}
	if pending != id {
		return fmt.Errorf("pending merge conflict belongs to run %s", pending)
	}
	return os.Remove(path)
}
