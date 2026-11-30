package runstore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const pendingMergeFile = "pending-merge-conflict"

func getPendingMerge(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, ".mobius", pendingMergeFile))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

func setPendingMerge(root, id string) error {
	dir := filepath.Join(root, ".mobius")
	if err := os.MkdirAll(dir, 0o700); err != nil {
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
