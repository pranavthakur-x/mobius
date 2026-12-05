package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mobius/internal/runstore"
	"mobius/internal/testgit"
	"mobius/pkg/agent"
	"mobius/pkg/events"
	"mobius/pkg/llm"
	"mobius/pkg/roles"
	"mobius/pkg/tools"
)

func TestWorkerFinalizationKeepsOnlyItsOwnSlotBusy(t *testing.T) {
	manager := newManager(nil, nil, ModelSpec{}, nil)
	if !manager.TryClaim("team", "first") {
		t.Fatal("could not claim worker")
	}
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		manager.FinishWorkerRun("team", "first", nil, func() {
			close(started)
			<-finish
		})
	}()
	t.Cleanup(func() {
		close(finish)
		<-done
	})
	<-started

	claims := make(chan [2]bool, 1)
	go func() {
		claims <- [2]bool{manager.TryClaim("team", "first"), manager.TryClaim("team", "second")}
	}()
	select {
	case got := <-claims:
		if got != [2]bool{false, true} {
			t.Fatalf("claims during finalization = %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("finalization blocked other worker claims")
	}
}

func TestLocalCommandsStayOutOfOrchestratorMemory(t *testing.T) {
	chdirModuleRoot(t)
	ctx := context.Background()
	dir := t.TempDir()
	store, err := runstore.New(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ws := worktreeTestWorkspace(t, dir, store, &worktreeProvider{})
	defer ws.Close()
	for _, input := range []string{"/help", "/teams"} {
		if result, err := ws.HandleStored(ctx, input, DispatchSync, "chat-test", dir, store); err != nil || result.Kind != KindCommand {
			t.Fatalf("%s result = %+v, err = %v", input, result, err)
		}
	}
	if turns := ws.recentSnapshot(); len(turns) != 0 {
		t.Fatalf("live routing memory contains commands: %+v", turns)
	}
	if turns, err := store.OrchestratorMemory(ctx, "chat-test"); err != nil || len(turns) != 0 {
		t.Fatalf("saved routing memory = %+v, err = %v", turns, err)
	}
}

type worktreeProvider struct {
	mu          sync.Mutex
	workerCalls int
	interrupt   bool
	resuming    bool
}

func (p *worktreeProvider) Name() string { return "worktree-test" }

func (p *worktreeProvider) Generate(_ context.Context, request *llm.ChatRequest) (*llm.ChatResponse, error) {
	if len(request.Tools) == 0 {
		return &llm.ChatResponse{Content: `{"think":"delegate","action":"delegate","reply":"Working on it.","team_id":"engineering","role_id":"software_engineer","task":"Create a file."}`}, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.resuming {
		for _, message := range request.Message {
			if message.Role == llm.RoleTool && strings.Contains(message.Content, "created.txt") {
				return &llm.ChatResponse{Content: "resumed from the saved tool result"}, nil
			}
		}
		return nil, fmt.Errorf("saved tool result missing from resumed conversation")
	}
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
	if p.interrupt {
		return nil, context.Canceled
	}
	return &llm.ChatResponse{Content: "done"}, nil
}

func TestTrackedDispatchWritesToWorktreeUntilMerged(t *testing.T) {
	chdirModuleRoot(t)
	workspace := testgit.New(t)
	db, err := runstore.New(context.Background(), workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ws := worktreeTestWorkspace(t, workspace, db, &worktreeProvider{})
	defer ws.Close()

	result, err := ws.HandleStored(context.Background(), "*Software Engineer create a file", DispatchSync, "chat-test", workspace, db)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Reply, "mobius runs diff") {
		t.Fatalf("dispatch reply lacks isolated-run guidance: %q", result.Reply)
	}
	runID := runIDFromReply(t, result.Reply)
	if _, err := os.Stat(filepath.Join(workspace, "created.txt")); !os.IsNotExist(err) {
		t.Fatalf("worker wrote into original workspace before merge: %v", err)
	}
	record, err := db.Lookup(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	log, err := db.GetEvents(context.Background(), record.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	count := map[events.EventType]int{}
	for _, event := range log {
		count[event.Type]++
	}
	if count[events.EventToolStarted] != 1 || count[events.EventToolResult] != 1 || count[events.EventFileChanged] != 1 {
		t.Fatalf("expected one event per tool result, start, and file change: %+v", count)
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

func TestTrackedWorkerResumesFromReopenedDatabase(t *testing.T) {
	chdirModuleRoot(t)
	ctx := context.Background()
	workspace := testgit.New(t)
	db, err := runstore.New(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ws := worktreeTestWorkspace(t, workspace, db, &worktreeProvider{interrupt: true})
	defer ws.Close()
	result, err := ws.HandleStored(ctx, "*Software Engineer create a file", DispatchSync, "chat-test", workspace, db)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected interruption, got %v", err)
	}
	runID := runIDFromReply(t, result.Reply)
	initial, err := db.Lookup(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Status != "interrupted" || initial.Step != 1 {
		t.Fatalf("interrupted run = %s, step %d", initial.Status, initial.Step)
	}
	_, orchestrationID, found := strings.Cut(result.Reply, "\nOrchestration: ")
	if !found || !runstore.IsOrchestrationID(orchestrationID) {
		t.Fatalf("dispatch reply lacks an orchestration ID: %q", result.Reply)
	}
	ws.Close()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := runstore.New(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	restarted := worktreeTestWorkspace(t, workspace, reopened, &worktreeProvider{resuming: true})
	defer restarted.Close()
	parent, err := reopened.LookupOrchestration(ctx, orchestrationID)
	if err != nil {
		t.Fatal(err)
	}
	if parent.WorkerRunID != runID || parent.Status != "interrupted" || parent.Error == "" {
		t.Fatalf("saved orchestration = %+v", parent)
	}
	answer, err := restarted.ContinueStoredOrchestration(ctx, reopened, parent)
	if err != nil || answer != "resumed from the saved tool result" {
		t.Fatalf("resume answer = %q, error = %v", answer, err)
	}
	final, err := reopened.Lookup(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != "completed" || final.Step != 2 || final.ExecutionWorkspace != initial.ExecutionWorkspace {
		t.Fatalf("resumed run = %s, step %d, workspace %s", final.Status, final.Step, final.ExecutionWorkspace)
	}
	if err := restarted.RestoreMemory(ctx, reopened, "chat-test"); err != nil {
		t.Fatal(err)
	}
	recent := restarted.recentSnapshot()
	want := recentTurn{Role: "engineering/software_engineer", Content: answer}
	if len(recent) == 0 || recent[len(recent)-1] != want {
		t.Fatalf("restored orchestration history = %+v, want the worker's answer", recent)
	}
}

func TestFinishWorkerRunReleasesSlotOnFinalizePanic(t *testing.T) {
	manager := newManager(nil, nil, ModelSpec{}, nil)
	if !manager.TryClaim("team", "worker") {
		t.Fatal("could not claim worker")
	}
	func() {
		defer func() { _ = recover() }()
		manager.FinishWorkerRun("team", "worker", nil, func() {
			panic("simulated finalize crash")
		})
	}()
	if !manager.TryClaim("team", "worker") {
		t.Fatal("slot remained permanently locked after finalize panic")
	}
}

func TestTryClaimOrPushNoteContextHonorsCancellation(t *testing.T) {
	manager := newManager(nil, nil, ModelSpec{}, nil)
	if !manager.TryClaim("team", "worker") {
		t.Fatal("could not claim worker")
	}
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		manager.FinishWorkerRun("team", "worker", nil, func() {
			close(started)
			<-finish
		})
	}()
	t.Cleanup(func() {
		close(finish)
		<-done
	})
	<-started

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	claimed, err := manager.TryClaimOrPushNoteContext(ctx, "team", "worker", nil, "note")
	if claimed || !errors.Is(err, context.Canceled) {
		t.Fatalf("claimed = %v, err = %v, want false and context.Canceled", claimed, err)
	}
}

func TestContinueStoredOrchestrationRejectsQueued(t *testing.T) {
	chdirModuleRoot(t)
	ctx := context.Background()
	dir := t.TempDir()
	store, err := runstore.New(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ws := worktreeTestWorkspace(t, dir, store, &worktreeProvider{})
	defer ws.Close()

	orchID, err := store.StartOrchestration(ctx, "chat-q", dir, "follow-up")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveDecision(ctx, orchID, `{"action":"delegate","team_id":"engineering","role_id":"software_engineer","task":"follow-up"}`, "Queued.", "decided"); err != nil {
		t.Fatal(err)
	}
	if err := store.FinishRouting(ctx, orchID, "queued", "Queued.", ""); err != nil {
		t.Fatal(err)
	}
	record, err := store.LookupOrchestration(ctx, orchID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ws.ContinueStoredOrchestration(ctx, store, record); err == nil || !strings.Contains(err.Error(), "already queued") {
		t.Fatalf("expected queued orchestration continue to fail, got %v", err)
	}
}

func worktreeTestWorkspace(t *testing.T, workspace string, db *runstore.Store, provider *worktreeProvider) *Workspace {
	t.Helper()
	store, err := roles.Open(context.Background(), "roles")
	if err != nil {
		t.Fatal(err)
	}
	base := tools.NewDefaultRegistry(workspace)
	model := ModelSpec{Name: "test-model", Provider: provider}
	factory := func(registry *tools.Registry, model ModelSpec) (*agent.Agent, error) {
		worker, err := agent.NewAgentWithArtifacts(provider, registry, model.Name, 0, 0, db, filepath.Join(workspace, ".mobius", "artifacts"))
		if err == nil {
			worker.SetLineHook(func(string) {})
		}
		return worker, err
	}
	ws, err := NewWorkspace(context.Background(), "tracked-worktree-test", store, base, model, factory)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func runIDFromReply(t *testing.T, reply string) string {
	t.Helper()
	for _, field := range strings.Fields(reply) {
		if runstore.IsRunID(field) {
			return field
		}
	}
	t.Fatalf("dispatch reply lacks run ID: %q", reply)
	return ""
}
