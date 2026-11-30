package orchestrator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/llm"
	"mobius/pkg/roles"
	"mobius/pkg/tools"
)

type worktreeProvider struct {
	mu          sync.Mutex
	workerCalls int
}

func (p *worktreeProvider) Name() string { return "worktree-test" }

func (p *worktreeProvider) Generate(_ context.Context, request *llm.ChatRequest) (*llm.ChatResponse, error) {
	if len(request.Tools) == 0 {
		return &llm.ChatResponse{Content: `{"think":"delegate","action":"delegate","reply":"Working on it.","team_id":"engineering","role_id":"software_engineer","task":"Create a file."}`}, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.workerCalls++
	if p.workerCalls == 1 {
		return &llm.ChatResponse{ToolCalls: []llm.ToolCall{{
			ID:   "write-1",
			Type: "function",
			Function: llm.FunctionCall{
				Name:      "write_file",
				Arguments: `{"path":"created.txt","content":"from isolated run"}`,
			},
		}}}, nil
	}
	return &llm.ChatResponse{Content: "done"}, nil
}

func TestTrackedDispatchWritesToWorktreeUntilMerged(t *testing.T) {
	chdirModuleRoot(t)
	workspace := newCleanGitWorkspace(t)
	store, err := roles.Open(context.Background(), "roles")
	if err != nil {
		t.Fatal(err)
	}
	provider := &worktreeProvider{}
	base := tools.NewDefaultRegistry(workspace)
	model := ModelSpec{Name: "test-model", Provider: provider}
	factory := func(registry *tools.Registry, model ModelSpec) (*agent.Agent, error) {
		worker, err := agent.NewAgent(provider, registry, model.Name, 0, 0, nil)
		if err == nil {
			worker.SetLineHook(func(string) {})
		}
		return worker, err
	}
	ws, err := NewWorkspace(context.Background(), "tracked-worktree-test", store, base, model, factory)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()

	result, err := ws.HandleTracked(context.Background(), "*Software Engineer create a file", DispatchSync, "chat-test", workspace)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Reply, "mobius diff") {
		t.Fatalf("dispatch reply lacks isolated-run guidance: %q", result.Reply)
	}
	var runID string
	for _, field := range strings.Fields(result.Reply) {
		if strings.HasPrefix(field, "run_") {
			runID = field
			break
		}
	}
	if runID == "" {
		t.Fatalf("dispatch reply lacks run ID: %q", result.Reply)
	}
	if _, err := os.Stat(filepath.Join(workspace, "created.txt")); !os.IsNotExist(err) {
		t.Fatalf("worker wrote into original workspace before merge: %v", err)
	}
	var diff strings.Builder
	if err := runstore.Diff(context.Background(), &diff, workspace, runID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff.String(), "from isolated run") {
		t.Fatalf("isolated file absent from diff:\n%s", diff.String())
	}
	if err := runstore.Merge(context.Background(), workspace, runID); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(workspace, "created.txt"))
	if err != nil || string(content) != "from isolated run" {
		t.Fatalf("merged file content = %q, error %v", content, err)
	}
}

func newCleanGitWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	runGit(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".mobius/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", ".gitignore", "main.go")
	tree := runGit(t, dir, "write-tree")
	commitData := "tree " + tree + "\nauthor Test <test@example.invalid> 0 +0000\ncommitter Test <test@example.invalid> 0 +0000\n\ninitial\n"
	cmd := exec.Command("git", "-C", dir, "hash-object", "-w", "-t", "commit", "--stdin")
	cmd.Stdin = strings.NewReader(commitData)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("create base commit: %v\n%s", err, output)
	}
	runGit(t, dir, "update-ref", "refs/heads/main", strings.TrimSpace(string(output)))
	runGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}
