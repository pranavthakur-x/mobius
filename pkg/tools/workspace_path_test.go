package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileToolsConfineWorkspacePaths(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	outsideFile := filepath.Join(outside, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("marker"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	registry := NewDefaultRegistry(dir)
	for _, name := range []string{"view_file", "list_dir", "grep_search", "edit_file", "write_file"} {
		t.Run(name, func(t *testing.T) {
			tool, err := registry.Get(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, path := range []string{"../outside", outsideFile, "linked/outside.txt"} {
				args, err := json.Marshal(map[string]string{
					"path": path, "pattern": "marker", "content": "changed",
					"target_content": "marker", "replacement_content": "changed",
				})
				if err != nil {
					t.Fatal(err)
				}
				result, err := tool.Execute(context.Background(), string(args))
				if err == nil || strings.Contains(result, "marker") {
					t.Fatalf("%s accepted %q: %q, %v", name, path, result, err)
				}
			}
		})
	}
	content, err := os.ReadFile(outsideFile)
	if err != nil || string(content) != "marker" {
		t.Fatalf("outside file changed: %q, %v", content, err)
	}
}

func TestWriteFileAcceptsCanonicalPathForSymlinkedWorkspace(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "workspace")
	if err := os.Symlink(dir, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writer, err := NewDefaultRegistry(alias).Get("write_file")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "canonical.txt"), filepath.Join(alias, "alias.txt")} {
		args, err := json.Marshal(map[string]string{"path": path, "content": "written"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Execute(context.Background(), string(args)); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.Base(path)))
		if err != nil || string(data) != "written" {
			t.Fatalf("workspace write = %q, err = %v", data, err)
		}
	}
}

func TestFileToolsBlockProtectedGitAndMobiusDirs(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{".git/config", ".mobius/mobius.db"} {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("secret-marker"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	registry := NewDefaultRegistry(dir)
	targets := []string{
		".git",
		".git/config",
		"sub/.git/hooks",
		".mobius",
		".mobius/mobius.db",
		filepath.Join(dir, ".git", "config"),
		filepath.Join(dir, ".mobius", "mobius.db"),
	}
	for _, name := range []string{"view_file", "list_dir", "grep_search", "edit_file", "write_file"} {
		t.Run(name, func(t *testing.T) {
			tool, err := registry.Get(name)
			if err != nil {
				t.Fatal(err)
			}
			for _, target := range targets {
				args, err := json.Marshal(map[string]string{
					"path": target, "pattern": "secret-marker", "content": "overwritten",
					"target_content": "secret-marker", "replacement_content": "overwritten",
				})
				if err != nil {
					t.Fatal(err)
				}
				result, err := tool.Execute(context.Background(), string(args))
				if strings.Contains(result, "secret-marker") {
					t.Fatalf("%s leaked protected path %q: %q", name, target, result)
				}
				if name == "grep_search" {
					if err == nil && !strings.Contains(result, "Search skipped") {
						t.Fatalf("%s did not reject or skip protected path %q: %q", name, target, result)
					}
					continue
				}
				if err == nil {
					t.Fatalf("%s accepted protected path %q: %q", name, target, result)
				}
			}
		})
	}
}
