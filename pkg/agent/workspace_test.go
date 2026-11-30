package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"mobius/pkg/tools"
)

func TestBindWorkspaceRebindsAndRestoresAgentTools(t *testing.T) {
	original := t.TempDir()
	worktree := t.TempDir()
	registry := tools.NewDefaultRegistry(original)
	agent := &Agent{registry: registry}

	restore, err := agent.BindWorkspace(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if agent.registry == registry {
		t.Fatal("agent kept its shared registry while bound to a worktree")
	}
	write, err := agent.registry.Get("write_file")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := write.Execute(context.Background(), `{"path":"from-agent.txt","content":"worktree"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(worktree, "from-agent.txt")); err != nil {
		t.Fatalf("write did not reach worktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(original, "from-agent.txt")); !os.IsNotExist(err) {
		t.Fatalf("write changed original workspace: %v", err)
	}

	restore()
	if agent.registry != registry {
		t.Fatal("agent registry was not restored after the run")
	}
}
