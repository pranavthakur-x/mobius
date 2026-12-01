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
