package tools

import (
	"fmt"
	"os"
	"path/filepath"
)

// openWorkspacePath keeps file tools inside their assigned workspace, including
// when a path goes through a symlink.
func openWorkspacePath(dir, path string) (*os.Root, string, error) {
	if dir == "" {
		dir = "."
	}
	if filepath.IsAbs(path) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, "", err
		}
		path, err = filepath.Rel(abs, path)
		if err != nil || !filepath.IsLocal(path) {
			return nil, "", fmt.Errorf("path is outside the workspace")
		}
	}
	if !filepath.IsLocal(path) {
		return nil, "", fmt.Errorf("path is outside the workspace")
	}
	root, err := os.OpenRoot(dir)
	return root, path, err
}
