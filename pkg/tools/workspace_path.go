package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var errProtectedWorkspacePath = errors.New("path targets a protected workspace directory")

// openWorkspacePath keeps file tools inside their assigned workspace, including
// when a path goes through a symlink, and blocks access to internal .git and
// .mobius metadata directories.
func openWorkspacePath(dir, path string) (*os.Root, string, error) {
	if dir == "" {
		dir = "."
	}
	if filepath.IsAbs(path) {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, "", err
		}
		canonical, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, "", err
		}
		relative, err := filepath.Rel(abs, path)
		if err != nil || !filepath.IsLocal(relative) {
			relative, err = filepath.Rel(canonical, path)
		}
		if err != nil || !filepath.IsLocal(relative) {
			return nil, "", fmt.Errorf("path is outside the workspace")
		}
		dir, path = canonical, relative
	}
	if !filepath.IsLocal(path) {
		return nil, "", fmt.Errorf("path is outside the workspace")
	}
	if isProtectedWorkspacePath(path) {
		return nil, "", errProtectedWorkspacePath
	}
	root, err := os.OpenRoot(dir)
	return root, path, err
}

func isProtectedWorkspacePath(rel string) bool {
	cleaned := filepath.ToSlash(filepath.Clean(rel))
	for _, part := range strings.Split(cleaned, "/") {
		if part == ".git" || part == ".mobius" {
			return true
		}
	}
	return false
}
