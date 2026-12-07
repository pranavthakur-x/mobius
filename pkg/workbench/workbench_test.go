package workbench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"mobius/internal/tui"
	"mobius/pkg/roles"
)

type fakeRuntime struct {
	mu      sync.Mutex
	workDir string
	chats   []tui.ChatSnapshot
	active  string
	history map[string][]tui.HistoryTurn
	sendFn  func(tui.LiveEvent)
}

func newFakeRuntime(dir string) *fakeRuntime {
	return &fakeRuntime{
		workDir: dir,
		chats:   []tui.ChatSnapshot{{ID: "chat_1", Name: "New Chat"}},
		active:  "chat_1",
		history: make(map[string][]tui.HistoryTurn),
	}
}

func (f *fakeRuntime) ActiveChat() (tui.ChatSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.chats {
		if c.ID == f.active {
			return c, nil
		}
	}
	return f.chats[0], nil
}
func (f *fakeRuntime) ListChats() []tui.ChatSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tui.ChatSnapshot(nil), f.chats...)
}
func (f *fakeRuntime) NewChat(_ context.Context) (tui.ChatSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := tui.ChatSnapshot{ID: "chat_2", Name: "New Chat"}
	f.chats = append(f.chats, c)
	f.active = c.ID
	return c, nil
}
func (f *fakeRuntime) SwitchChat(chatID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active = chatID
	return nil
}
func (f *fakeRuntime) DeleteChat(_ context.Context, chatID string) (tui.ChatSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	next := make([]tui.ChatSnapshot, 0, len(f.chats))
	for _, c := range f.chats {
		if c.ID != chatID {
			next = append(next, c)
		}
	}
	f.chats = next
	if len(f.chats) > 0 {
		if f.active == chatID {
			f.active = f.chats[0].ID
		}
		return f.chats[0], nil
	}
	return tui.ChatSnapshot{ID: "chat_1", Name: "New Chat"}, nil
}
func (f *fakeRuntime) Catalog(_ string) []tui.TeamSnapshot {
	return []tui.TeamSnapshot{
		{
			ID:   "engineering",
			Name: "Engineering",
			Roles: []tui.RoleSnapshot{
				{ID: "software_engineer", Name: "Software Engineer"},
				{ID: "code_review", Name: "Code Review"},
			},
		},
	}
}
func (f *fakeRuntime) ReloadRoles(_ context.Context, _ string) error { return nil }
func (f *fakeRuntime) WorkDir() string                               { return f.workDir }
func (f *fakeRuntime) SetWorkDir(dir string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.workDir = dir
	return dir, nil
}
func (f *fakeRuntime) CurrentModel(_ string) string              { return "claude-sonnet-4" }
func (f *fakeRuntime) ListProviders() []tui.ProviderGroup        { return nil }
func (f *fakeRuntime) ProviderModels(_ string) []tui.ModelOption { return nil }
func (f *fakeRuntime) UseProviderModel(_, _, _ string) error     { return nil }
func (f *fakeRuntime) AddProviderModel(_, _, _, _, _ string) error {
	return nil
}
func (f *fakeRuntime) ListAPIs() []tui.SavedAPI { return nil }
func (f *fakeRuntime) UseAPI(_ string) error    { return nil }
func (f *fakeRuntime) SaveConnection(_ string, _ tui.ConnectionInput) error {
	return nil
}
func (f *fakeRuntime) ContextFor(_, _ string) tui.ContextSnapshot {
	return tui.ContextSnapshot{
		Breakdown: tui.ContextBreakdown{
			Capacity:     128000,
			Used:         14200,
			Remaining:    113800,
			System:       3000,
			ToolDefs:     2200,
			Rules:        1500,
			Conversation: 7500,
			CostUSD:      0.042,
			HasPrice:     true,
		},
	}
}
func (f *fakeRuntime) History(chatID string) []tui.HistoryTurn {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tui.HistoryTurn(nil), f.history[chatID]...)
}
func (f *fakeRuntime) Remember(chatID, role, speaker, text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.history[chatID] = append(f.history[chatID], tui.HistoryTurn{Role: role, Speaker: speaker, Text: text})
}
func (f *fakeRuntime) Subscribe(_ string, send func(tui.LiveEvent)) context.CancelFunc {
	f.mu.Lock()
	f.sendFn = send
	f.mu.Unlock()
	return func() {}
}
func (f *fakeRuntime) Dispatch(_ context.Context, chatID, _, runID string) (tui.DispatchHandle, error) {
	done := make(chan tui.DispatchDone, 1)
	go func() {
		f.mu.Lock()
		send := f.sendFn
		f.mu.Unlock()
		if send != nil {
			send(tui.AgentToolEvent{
				SourceRef: tui.SourceRef{ChatID: chatID, RoleID: "software_engineer", Name: "Software Engineer", Kind: tui.SourceWorker},
				Name:      "edit_file",
				Args:      "pkg/agent/loop.go",
				RunID:     runID,
			})
			send(tui.AgentSensorEvent{
				SourceRef: tui.SourceRef{ChatID: chatID, RoleID: "software_engineer", Name: "Software Engineer", Kind: tui.SourceWorker},
				Text:      "go test ./... passed",
			})
		}
		done <- tui.DispatchDone{Reply: "Fixed loop race and verified with go test -race."}
	}()
	return tui.DispatchHandle{
		ChatID: chatID,
		RunID:  runID,
		Kind:   "delegate",
		TeamID: "engineering",
		RoleID: "software_engineer",
		Trace:  []string{"delegated to Engineering · Software Engineer"},
		Done:   done,
	}, nil
}

func TestWorkbenchDispatchAndContextBreakdown(t *testing.T) {
	dir := t.TempDir()
	rt := newFakeRuntime(dir)
	svc := NewService(rt, nil, nil, Options{WorkDir: dir, DataDir: filepath.Join(dir, ".mobius"), Version: "test"})
	defer svc.Close()

	evCh, unsub := svc.Subscribe()
	defer unsub()

	if err := svc.SendMessage(context.Background(), SendMessageRequest{
		ChatID: "chat_1",
		Input:  "Fix the race condition in loop.go",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	gotTool := false
	gotSensor := false
	gotReply := false
	deadline := time.After(3 * time.Second)
	for !gotTool || !gotSensor || !gotReply {
		select {
		case ev := <-evCh:
			if ev.Type == "timeline_item" && ev.Item != nil {
				switch ev.Item.Kind {
				case "tool":
					gotTool = true
				case "sensor":
					gotSensor = true
				case "assistant":
					gotReply = true
				}
			}
		case <-deadline:
			t.Fatalf("timed out waiting for events (tool=%v sensor=%v reply=%v)", gotTool, gotSensor, gotReply)
		}
	}

	tl := svc.Timeline("chat_1", "")
	if tl.Context.Used != 14200 || tl.Context.System != 3000 || tl.Context.ToolDefs != 2200 {
		t.Fatalf("unexpected context breakdown: %+v", tl.Context)
	}
	if tl.Context.WatermarkPct != 80 {
		t.Fatalf("expected 80%% watermark, got %v", tl.Context.WatermarkPct)
	}
}

func TestWorkbenchArtifactPathConfinement(t *testing.T) {
	dir := t.TempDir()
	artDir := filepath.Join(dir, ".mobius", "artifacts")
	if err := os.MkdirAll(artDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("nope"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artDir, "th_1_art_1.txt"), []byte("ok output"), 0600); err != nil {
		t.Fatal(err)
	}

	svc := NewService(nil, nil, nil, Options{WorkDir: dir, DataDir: filepath.Join(dir, ".mobius")})
	items, err := svc.ListArtifacts()
	if err != nil || len(items) != 1 {
		t.Fatalf("ListArtifacts got %d err=%v", len(items), err)
	}
	if got, err := svc.ReadArtifact(items[0].Ref); err != nil || got != "ok output" {
		t.Fatalf("ReadArtifact got %q err=%v", got, err)
	}
	if _, err := svc.ReadArtifact("../secret.txt"); err == nil {
		t.Fatal("expected traversal error")
	}
}

func TestReadGitDiffPathConfinement(t *testing.T) {
	dir := t.TempDir()
	for _, bad := range []string{"../etc/passwd", "../../secret", "/etc/passwd"} {
		if _, err := ReadGitDiff(dir, bad); err == nil {
			t.Fatalf("expected path confinement error for %q", bad)
		}
	}
}

func TestListWorkspaceFilesSkipsNoiseAndRanks(t *testing.T) {
	dir := t.TempDir()
	mustWrite := func(rel string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("pkg/agent/loop.go")
	mustWrite("pkg/workbench/service.go")
	mustWrite(".git/config")
	mustWrite("node_modules/react/index.js")
	mustWrite(".mobius/chats/index.json")

	files := ListWorkspaceFiles(dir, "loop", 20)
	if len(files) != 1 || files[0] != "pkg/agent/loop.go" {
		t.Fatalf("expected [pkg/agent/loop.go], got %v", files)
	}
	all := ListWorkspaceFiles(dir, "", 20)
	for _, f := range all {
		if f == ".git/config" || f == "node_modules/react/index.js" || f == ".mobius/chats/index.json" {
			t.Fatalf("skipped directory leaked into file list: %q", f)
		}
	}
}

type blockingRuntime struct {
	*fakeRuntime
	started  chan struct{}
	release  chan struct{}
	canceled chan struct{}
	steered  chan string
}

func (b *blockingRuntime) Dispatch(ctx context.Context, chatID, input, runID string) (tui.DispatchHandle, error) {
	if len(input) >= 6 && input[:6] == "steer " {
		b.steered <- input
		return tui.DispatchHandle{ChatID: chatID, RunID: runID, Kind: "command", Reply: "Recorded directive."}, nil
	}
	done := make(chan tui.DispatchDone, 1)
	go func() {
		select {
		case b.started <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			select {
			case b.canceled <- struct{}{}:
			default:
			}
			done <- tui.DispatchDone{Err: ctx.Err()}
		case <-b.release:
			done <- tui.DispatchDone{Reply: "Finished without cancellation"}
		}
	}()
	return tui.DispatchHandle{
		ChatID: chatID,
		RunID:  runID,
		Kind:   "delegate",
		TeamID: "engineering",
		RoleID: "software_engineer",
		Done:   done,
	}, nil
}

func TestInFlightSteerDoesNotCancelActiveRun(t *testing.T) {
	dir := t.TempDir()
	rt := &blockingRuntime{
		fakeRuntime: newFakeRuntime(dir),
		started:     make(chan struct{}, 1),
		release:     make(chan struct{}),
		canceled:    make(chan struct{}, 1),
		steered:     make(chan string, 1),
	}
	svc := NewService(rt, nil, nil, Options{WorkDir: dir, DataDir: filepath.Join(dir, ".mobius")})
	defer svc.Close()

	if err := svc.SendMessage(context.Background(), SendMessageRequest{
		ChatID: "chat_1",
		Input:  "Implement feature X",
	}); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	select {
	case <-rt.started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for worker to start")
	}

	if err := svc.SteerTeam(context.Background(), SteerTeamRequest{
		ChatID:    "chat_1",
		TeamID:    "engineering",
		Directive: "Always run go test -race",
	}); err != nil {
		t.Fatalf("SteerTeam: %v", err)
	}

	select {
	case got := <-rt.steered:
		if got != "steer engineering Always run go test -race" {
			t.Fatalf("unexpected steer input: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("steer directive was not dispatched")
	}

	select {
	case <-rt.canceled:
		t.Fatal("SteerTeam cancelled the in-flight worker run!")
	case <-time.After(80 * time.Millisecond):
	}

	close(rt.release)
	// Ensure timeline did not get polluted with a fake "you: steer ..." message.
	tl := svc.Timeline("chat_1", "")
	for _, it := range tl.Items {
		if it.Kind == "user" && it.Text == "steer engineering Always run go test -race" {
			t.Fatalf("SteerTeam polluted chat timeline: %+v", it)
		}
	}
}

type queuedOrderRuntime struct {
	*fakeRuntime
	dispatched chan string
	release1   chan struct{}
	firstDone  bool
}

func (q *queuedOrderRuntime) Dispatch(ctx context.Context, chatID, input, runID string) (tui.DispatchHandle, error) {
	q.dispatched <- input
	if strings.HasPrefix(input, "steer ") {
		return tui.DispatchHandle{ChatID: chatID, RunID: runID, Kind: "command", Reply: "Recorded directive."}, nil
	}
	if !q.firstDone {
		q.firstDone = true
		done := make(chan tui.DispatchDone, 1)
		go func() {
			select {
			case <-ctx.Done():
				done <- tui.DispatchDone{Err: ctx.Err()}
			case <-q.release1:
				done <- tui.DispatchDone{Reply: "first finished"}
			}
		}()
		return tui.DispatchHandle{
			ChatID: chatID,
			RunID:  runID,
			Kind:   "delegate",
			TeamID: "engineering",
			RoleID: "software_engineer",
			Done:   done,
		}, nil
	}
	return tui.DispatchHandle{
		ChatID: chatID,
		RunID:  runID,
		Kind:   "reply",
		Reply:  "second finished",
	}, nil
}

func TestSendMessageQueuesWhileWorkerActiveAndSteerBypassesQueue(t *testing.T) {
	dir := t.TempDir()
	rt := &queuedOrderRuntime{
		fakeRuntime: newFakeRuntime(dir),
		dispatched:  make(chan string, 4),
		release1:    make(chan struct{}),
	}
	svc := NewService(rt, nil, nil, Options{WorkDir: dir, DataDir: filepath.Join(dir, ".mobius")})
	defer svc.Close()

	// Message 1 starts software_engineer and stays running.
	if err := svc.SendMessage(context.Background(), SendMessageRequest{
		ChatID: "chat_1",
		Input:  "tell me about this project",
	}); err != nil {
		t.Fatalf("SendMessage 1: %v", err)
	}
	select {
	case got := <-rt.dispatched:
		if got != "tell me about this project" {
			t.Fatalf("unexpected first dispatch: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("first message was not dispatched")
	}

	// Message 2 arrives while software_engineer is working: orchestrator must stay paused (queued).
	if err := svc.SendMessage(context.Background(), SendMessageRequest{
		ChatID: "chat_1",
		Input:  "do a short review",
	}); err != nil {
		t.Fatalf("SendMessage 2: %v", err)
	}
	select {
	case got := <-rt.dispatched:
		t.Fatalf("message 2 should stay queued while worker is active, but dispatched %q", got)
	case <-time.After(80 * time.Millisecond):
	}

	// Explicit Steer bypasses the pause queue and injects straight into the working agent.
	if err := svc.SteerTeam(context.Background(), SteerTeamRequest{
		ChatID:    "chat_1",
		TeamID:    "engineering",
		Directive: "focus on pkg/orchestrator",
	}); err != nil {
		t.Fatalf("SteerTeam: %v", err)
	}
	select {
	case got := <-rt.dispatched:
		if got != "steer engineering focus on pkg/orchestrator" {
			t.Fatalf("unexpected steer dispatch: %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("steer directive did not bypass pause queue")
	}

	// Release Message 1; Message 2 must automatically dispatch next.
	close(rt.release1)
	select {
	case got := <-rt.dispatched:
		if got != "do a short review" {
			t.Fatalf("expected queued message 2 next, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued message 2 did not dispatch after worker finished")
	}
}

func TestHistoryHydrationPreservesRoleAndErrorKind(t *testing.T) {
	dir := t.TempDir()
	rt := newFakeRuntime(dir)
	rt.Remember("chat_1", "user", "user", "Audit loop.go")
	rt.Remember("chat_1", "assistant", "Code Review", "Found 1 race.")
	rt.Remember("chat_1", "error", "mobius", "Rate limited")

	svc := NewService(rt, nil, nil, Options{WorkDir: dir, DataDir: filepath.Join(dir, ".mobius")})
	defer svc.Close()

	tl := svc.Timeline("chat_1", "")
	if len(tl.Items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(tl.Items))
	}
	if tl.Items[1].RoleID != "code_review" {
		t.Fatalf("expected hydrated RoleID=code_review, got %q", tl.Items[1].RoleID)
	}
	if tl.Items[2].Kind != "error" {
		t.Fatalf("expected hydrated Kind=error, got %q", tl.Items[2].Kind)
	}
	scoped := svc.Timeline("chat_1", "code_review")
	if len(scoped.Items) != 1 || scoped.Items[0].Text != "Found 1 race." {
		t.Fatalf("expected role-scoped hydrated item, got %+v", scoped.Items)
	}
}

func TestProjectsAndAutomationsLifecycle(t *testing.T) {
	dir := t.TempDir()
	proj2 := t.TempDir()
	cfgDir := t.TempDir()
	rt := newFakeRuntime(dir)
	svc := NewService(rt, nil, nil, Options{
		WorkDir:   dir,
		DataDir:   filepath.Join(dir, ".mobius"),
		ConfigDir: cfgDir,
	})
	defer svc.Close()

	if _, err := svc.AddProject(proj2); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	snap := svc.Snapshot()
	if len(snap.Projects) < 2 {
		t.Fatalf("expected >=2 projects, got %+v", snap.Projects)
	}

	auto, err := svc.SaveAutomation(AutomationInput{
		Name:     "Race Audit",
		Prompt:   "Run race check",
		WorkDir:  proj2,
		RoleID:   "code_review",
		Schedule: "manual",
		Enabled:  true,
	})
	if err != nil {
		t.Fatalf("SaveAutomation: %v", err)
	}
	chatID, err := svc.RunAutomation(context.Background(), auto.ID)
	if err != nil || chatID == "" {
		t.Fatalf("RunAutomation chatID=%q err=%v", chatID, err)
	}
	list := svc.ListAutomations()
	if len(list) != 1 || len(list[0].Runs) != 1 || list[0].LastChatID != chatID {
		t.Fatalf("unexpected automation state: %+v", list)
	}
	if err := svc.DeleteAutomation(auto.ID); err != nil {
		t.Fatalf("DeleteAutomation: %v", err)
	}
	if len(svc.ListAutomations()) != 0 {
		t.Fatalf("expected automation deleted")
	}
}

func TestReadWorkspaceFileAndTerminal(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hello.txt"), []byte("hello mobius"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadWorkspaceFile(dir, "hello.txt")
	if err != nil || got != "hello mobius" {
		t.Fatalf("ReadWorkspaceFile got %q err=%v", got, err)
	}
	for _, bad := range []string{"../secret.txt", "/etc/passwd"} {
		if _, err := ReadWorkspaceFile(dir, bad); err == nil {
			t.Fatalf("expected confinement error for %q", bad)
		}
	}
	res, err := RunWorkspaceCommand(context.Background(), dir, "echo mobius-ok")
	if err != nil || res.ExitCode != 0 || res.Output != "mobius-ok\n" {
		t.Fatalf("RunWorkspaceCommand got %+v err=%v", res, err)
	}
}

func TestListWorkspaceDirHierarchyAndConfinement(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pkg", "agent"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "agent", "loop.go"), []byte("package agent"), 0600); err != nil {
		t.Fatal(err)
	}

	root, err := ListWorkspaceDir(dir, "")
	if err != nil {
		t.Fatalf("ListWorkspaceDir root: %v", err)
	}
	if len(root) != 2 || !root[0].IsDir || root[0].Name != "pkg" || root[1].Name != "README.md" {
		t.Fatalf("expected dirs-first [pkg, README.md], got %+v", root)
	}

	sub, err := ListWorkspaceDir(dir, "pkg/agent")
	if err != nil || len(sub) != 1 || sub[0].Path != "pkg/agent/loop.go" {
		t.Fatalf("unexpected sub entries: %+v err=%v", sub, err)
	}
	if _, err := ListWorkspaceDir(dir, "../etc"); err == nil {
		t.Fatal("expected traversal error for ../etc")
	}
}

func TestMultiPTYTerminalLifecycle(t *testing.T) {
	dir := t.TempDir()
	mgr := NewTerminalManager()
	defer mgr.CloseAll()

	var mu sync.Mutex
	outputs := map[string]string{}
	gotMarker := make(chan struct{}, 1)

	t1, err := mgr.Create(dir, 80, 24, func(id, data string) {
		mu.Lock()
		outputs[id] += data
		if strings.Contains(outputs[id], "MOBIUS_PTY_OK") {
			select {
			case gotMarker <- struct{}{}:
			default:
			}
		}
		mu.Unlock()
	}, nil)
	if err != nil {
		t.Fatalf("Create pty 1: %v", err)
	}
	t2, err := mgr.Create(dir, 80, 24, nil, nil)
	if err != nil {
		t.Fatalf("Create pty 2: %v", err)
	}
	if len(mgr.List()) != 2 {
		t.Fatalf("expected 2 live terminals, got %d", len(mgr.List()))
	}
	if err := mgr.Resize(t1.ID, 120, 40); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if err := mgr.Write(t1.ID, "echo MOBIUS_PTY_OK\n"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	select {
	case <-gotMarker:
	case <-time.After(3 * time.Second):
		mu.Lock()
		got := outputs[t1.ID]
		mu.Unlock()
		t.Fatalf("timed out waiting for PTY echo; output=%q", got)
	}
	if err := mgr.Close(t2.ID); err != nil {
		t.Fatalf("Close t2: %v", err)
	}
	if len(mgr.List()) != 1 {
		t.Fatalf("expected 1 terminal after close, got %d", len(mgr.List()))
	}
}

func TestPerWorkspaceGitDiffAndCommitGraph(t *testing.T) {
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
		}
	}

	repoA := t.TempDir()
	runGit(repoA, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repoA, "a.txt"), []byte("hello A\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(repoA, "add", "a.txt")
	runGit(repoA, "commit", "-m", "initial commit A")
	if err := os.WriteFile(filepath.Join(repoA, "a.txt"), []byte("hello A\nmodified A\n"), 0600); err != nil {
		t.Fatal(err)
	}

	repoB := t.TempDir()
	runGit(repoB, "init", "-b", "feature-b")
	if err := os.WriteFile(filepath.Join(repoB, "b.txt"), []byte("hello B\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(repoB, "add", "b.txt")
	runGit(repoB, "commit", "-m", "initial commit B")

	svc := NewService(newFakeRuntime(repoA), nil, nil, Options{
		WorkDir:   repoA,
		DataDir:   filepath.Join(repoA, ".mobius"),
		ConfigDir: t.TempDir(),
	})
	defer svc.Close()

	// Repo A snapshot + log + commit detail
	snapA := svc.Snapshot()
	if snapA.GitBranch != "main" || snapA.GitDirty != 1 {
		t.Fatalf("expected repoA branch=main dirty=1, got branch=%q dirty=%d", snapA.GitBranch, snapA.GitDirty)
	}
	logA, err := svc.GitLog(50)
	if err != nil || len(logA) != 1 || logA[0].Subject != "initial commit A" || !logA[0].IsHead {
		t.Fatalf("unexpected repoA git log: %+v err=%v", logA, err)
	}
	detailA, err := svc.GitCommitDetail(logA[0].Hash, "")
	if err != nil || len(detailA.Files) != 1 || detailA.Files[0].Path != "a.txt" || !strings.Contains(detailA.Diff, "+hello A") {
		t.Fatalf("unexpected repoA commit detail: %+v err=%v", detailA, err)
	}

	// Reject malicious commit hash inputs
	for _, bad := range []string{"--exec=id", "HEAD;rm -rf /", "../secret"} {
		if _, err := svc.GitCommitDetail(bad, ""); err == nil {
			t.Fatalf("expected error for invalid hash %q", bad)
		}
	}

	// Switch workspace to Repo B -> diff & commit graph must immediately reflect Repo B!
	if _, err := svc.SetWorkDir(repoB); err != nil {
		t.Fatalf("SetWorkDir(repoB): %v", err)
	}
	snapB := svc.Snapshot()
	if snapB.GitBranch != "feature-b" || snapB.GitDirty != 0 {
		t.Fatalf("expected repoB branch=feature-b dirty=0, got branch=%q dirty=%d", snapB.GitBranch, snapB.GitDirty)
	}
	logB, err := svc.GitLog(50)
	if err != nil || len(logB) != 1 || logB[0].Subject != "initial commit B" {
		t.Fatalf("unexpected repoB git log: %+v err=%v", logB, err)
	}

	// Subdirectory scoping: opening repoA/scripts must ONLY show changes & commits inside scripts/!
	scriptsDir := filepath.Join(repoA, "scripts")
	if err := os.MkdirAll(scriptsDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scriptsDir, "deploy.sh"), []byte("#!/bin/sh\necho ok\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetWorkDir(scriptsDir); err != nil {
		t.Fatalf("SetWorkDir(scriptsDir): %v", err)
	}
	snapSub := svc.Snapshot()
	if snapSub.GitDirty != 1 || len(snapSub.GitFiles) != 1 || snapSub.GitFiles[0].Path != "deploy.sh" {
		t.Fatalf("expected subdirectory git status to ONLY show deploy.sh (not parent a.txt), got %+v", snapSub.GitFiles)
	}
	subDiff, err := svc.GitDiff("deploy.sh")
	if err != nil || !strings.Contains(subDiff, "+echo ok") {
		t.Fatalf("expected subdirectory diff for deploy.sh, got %q err=%v", subDiff, err)
	}
}

func TestWorkspaceSwitchDoesNotTeleportChats(t *testing.T) {
	projA := t.TempDir()
	projB := t.TempDir()
	cfgDir := t.TempDir()

	rt := newFakeRuntime(projA)
	rt.chats = []tui.ChatSnapshot{
		{ID: "chat_legacy_1", Name: "Explain codebase"},
		{ID: "chat_legacy_2", Name: "Review changes"},
	}
	rt.active = "chat_legacy_1"
	rt.Remember("chat_legacy_1", "user", "user", "Explain codebase")

	svc := NewService(rt, nil, nil, Options{
		WorkDir:   projA,
		DataDir:   filepath.Join(projA, ".mobius"),
		ConfigDir: cfgDir,
	})
	defer svc.Close()

	// Switch workspace to projB — legacy chats MUST stay pinned to projA!
	if _, err := svc.SetWorkDir(projB); err != nil {
		t.Fatalf("SetWorkDir(projB): %v", err)
	}
	snap := svc.Snapshot()
	for _, c := range snap.Chats {
		if c.ID == "chat_legacy_1" || c.ID == "chat_legacy_2" {
			if c.WorkDir != projA {
				t.Fatalf("chat %s teleported from %s to %s!", c.ID, projA, c.WorkDir)
			}
		}
	}
	// Active chat should have switched to a new chat scoped to projB (not left on projA's chat!)
	if snap.ActiveChatID == "chat_legacy_1" {
		t.Fatalf("expected switching to projB to switch away from projA's non-empty chat")
	}
	for _, c := range snap.Chats {
		if c.ID == snap.ActiveChatID && c.WorkDir != projB {
			t.Fatalf("expected new active chat %s to belong to projB %s, got %s", c.ID, projB, c.WorkDir)
		}
	}
}

func TestWriteAndSearchWorkspaceFiles(t *testing.T) {
	ws := t.TempDir()
	outside := t.TempDir()

	if err := os.MkdirAll(filepath.Join(ws, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WriteWorkspaceFile(ws, "pkg/hello.go", "package pkg\n\nfunc HelloWorld() string {\n\treturn \"mobius-vscode\"\n}\n"); err != nil {
		t.Fatalf("WriteWorkspaceFile valid: %v", err)
	}
	got, err := ReadWorkspaceFile(ws, "pkg/hello.go")
	if err != nil || !strings.Contains(got, "mobius-vscode") {
		t.Fatalf("ReadWorkspaceFile mismatch: got=%q err=%v", got, err)
	}

	// Reject traversal & absolute paths.
	if err := WriteWorkspaceFile(ws, "../escape.txt", "nope"); err == nil {
		t.Fatal("expected error for .. traversal")
	}
	if err := WriteWorkspaceFile(ws, filepath.Join(outside, "abs.txt"), "nope"); err == nil {
		t.Fatal("expected error for absolute path")
	}
	// Reject symlink escape.
	outsideFile := filepath.Join(outside, "secret.txt")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o600)
	_ = os.Symlink(outsideFile, filepath.Join(ws, "link.txt"))
	if err := WriteWorkspaceFile(ws, "link.txt", "overwrite"); err == nil {
		t.Fatal("expected error for symlink escape")
	}

	// Search case-insensitive & regex.
	matches, err := SearchWorkspaceFiles(ws, "HELLOWORLD", false, false, 20)
	if err != nil || len(matches) != 1 || matches[0].File != "pkg/hello.go" || matches[0].Line != 3 {
		t.Fatalf("SearchWorkspaceFiles case-insensitive: matches=%+v err=%v", matches, err)
	}
	caseMiss, err := SearchWorkspaceFiles(ws, "HELLOWORLD", true, false, 20)
	if err != nil || len(caseMiss) != 0 {
		t.Fatalf("SearchWorkspaceFiles case-sensitive expected 0, got %+v err=%v", caseMiss, err)
	}
	reMatches, err := SearchWorkspaceFiles(ws, `func\s+Hello\w+\(\)`, true, true, 20)
	if err != nil || len(reMatches) != 1 {
		t.Fatalf("SearchWorkspaceFiles regex: matches=%+v err=%v", reMatches, err)
	}

	// CreateDir, RenamePath, DeletePath + .git protection.
	if err := CreateWorkspaceDir(ws, "pkg/sub"); err != nil {
		t.Fatalf("CreateWorkspaceDir: %v", err)
	}
	if err := RenameWorkspacePath(ws, "pkg/hello.go", "pkg/sub/hello.go"); err != nil {
		t.Fatalf("RenameWorkspacePath: %v", err)
	}
	if err := DeleteWorkspacePath(ws, ".git/config"); err == nil {
		t.Fatal("expected error modifying .git internals")
	}
	if err := DeleteWorkspacePath(ws, "pkg/sub"); err != nil {
		t.Fatalf("DeleteWorkspacePath: %v", err)
	}
}

func TestInteractiveGitStageUnstageDiscard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary unavailable")
	}
	repo := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Tester",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Tester",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init")
	_ = os.WriteFile(filepath.Join(repo, "app.go"), []byte("package main\nfunc a() {}\n"), 0o644)
	runGit("add", "app.go")
	runGit("commit", "-m", "initial")

	// Edit app.go -> Stage -> verify Staged=true -> Unstage -> Discard -> verify clean!
	_ = os.WriteFile(filepath.Join(repo, "app.go"), []byte("package main\nfunc modified() {}\n"), 0o644)
	if err := StageGitFile(repo, "app.go"); err != nil {
		t.Fatalf("StageGitFile: %v", err)
	}
	info := InspectGit(repo)
	if len(info.Files) != 1 || !info.Files[0].Staged {
		t.Fatalf("expected staged app.go, got %+v", info.Files)
	}
	if err := UnstageGitFile(repo, "app.go"); err != nil {
		t.Fatalf("UnstageGitFile: %v", err)
	}
	info = InspectGit(repo)
	if len(info.Files) != 1 || info.Files[0].Staged || !info.Files[0].Unstaged {
		t.Fatalf("expected unstaged app.go, got %+v", info.Files)
	}
	if err := DiscardGitFile(repo, "app.go"); err != nil {
		t.Fatalf("DiscardGitFile: %v", err)
	}
	info = InspectGit(repo)
	if info.Dirty != 0 {
		t.Fatalf("expected clean repo after discard, got %+v", info.Files)
	}
}

func TestEmptyNewChatNotSavedOrListed(t *testing.T) {
	ws := t.TempDir()
	cfgDir := t.TempDir()
	rt := newFakeRuntime(ws)
	rt.chats = []tui.ChatSnapshot{
		{ID: "chat_real", Name: "Real conversation"},
		{ID: "chat_abandoned", Name: "New Chat"},
	}
	rt.active = "chat_real"
	rt.Remember("chat_real", "user", "user", "Hello")

	svc := NewService(rt, nil, nil, Options{
		WorkDir:   ws,
		DataDir:   filepath.Join(ws, ".mobius"),
		ConfigDir: cfgDir,
	})
	defer svc.Close()

	// Startup should have pruned abandoned empty chats and Snapshot.Chats should only list real conversations.
	snap := svc.Snapshot()
	if len(snap.Chats) != 1 || snap.Chats[0].ID != "chat_real" {
		t.Fatalf("expected only chat_real in snapshot, got %+v", snap.Chats)
	}

	// Creating a new empty chat twice should reuse the single draft and NOT appear in Snapshot.Chats.
	draft1, err := svc.NewChat(context.Background())
	if err != nil {
		t.Fatalf("NewChat 1: %v", err)
	}
	draft2, err := svc.NewChat(context.Background())
	if err != nil {
		t.Fatalf("NewChat 2: %v", err)
	}
	if draft1.ID != draft2.ID {
		t.Fatalf("expected second empty NewChat to reuse draft %s, got %s", draft1.ID, draft2.ID)
	}
	snap = svc.Snapshot()
	if len(snap.Chats) != 1 || snap.Chats[0].ID != "chat_real" {
		t.Fatalf("expected empty draft not to appear in Snapshot.Chats, got %+v", snap.Chats)
	}

	// Switching away from the empty draft discards it from the runtime.
	if err := svc.SwitchChat("chat_real"); err != nil {
		t.Fatalf("SwitchChat(chat_real): %v", err)
	}
	for _, c := range rt.ListChats() {
		if c.ID == draft1.ID {
			t.Fatalf("expected abandoned empty draft %s to be deleted on switch", draft1.ID)
		}
	}
}

func TestCustomizationsRolesTeamsRulesPrompts(t *testing.T) {
	ws := t.TempDir()
	cfgDir := t.TempDir()
	rolesDir := filepath.Join(ws, "roles")
	_ = os.MkdirAll(filepath.Join(rolesDir, "departments"), 0o755)
	_ = os.WriteFile(filepath.Join(rolesDir, "dev.yml"), []byte("id: dev\nname: Developer\ndepartment: core\nsystem: You code.\ntools:\n  - view_file\n"), 0o644)
	_ = os.WriteFile(filepath.Join(rolesDir, "departments", "core.yml"), []byte("id: core\nname: Core\nroles:\n  - dev\ndefault_lead: dev\n"), 0o644)

	store, err := roles.Open(context.Background(), rolesDir)
	if err != nil {
		t.Fatalf("roles.Open: %v", err)
	}
	svc := NewService(nil, nil, store, Options{
		WorkDir:   ws,
		DataDir:   filepath.Join(ws, ".mobius"),
		ConfigDir: cfgDir,
	})
	defer svc.Close()

	// Create a new role with custom tools & system prompt.
	if err := svc.SaveRole(context.Background(), RoleInput{
		ID:          "sec_auditor",
		Name:        "Security Auditor",
		Description: "Finds security issues",
		Department:  "core",
		System:      "Audit code carefully.",
		Tools:       []string{"view_file", "grep_search"},
	}); err != nil {
		t.Fatalf("SaveRole: %v", err)
	}
	r, ok := store.Role("sec_auditor")
	if !ok || r.Name != "Security Auditor" || len(r.Tools) != 2 {
		t.Fatalf("expected sec_auditor loaded in store, got ok=%v role=%+v", ok, r)
	}

	// Reject unknown tool outside allowlist.
	if err := svc.SaveRole(context.Background(), RoleInput{
		ID:         "bad_role",
		Name:       "Bad",
		Department: "core",
		System:     "hi",
		Tools:      []string{"rm_rf_root"},
	}); err == nil {
		t.Fatal("expected error for unknown tool")
	}

	// Create a new team with both roles.
	if err := svc.SaveTeam(context.Background(), TeamInput{
		ID:          "security",
		Name:        "Security",
		Roles:       []string{"sec_auditor", "dev"},
		DefaultLead: "sec_auditor",
	}); err != nil {
		t.Fatalf("SaveTeam: %v", err)
	}
	dept, ok := store.Department("security")
	if !ok || dept.DefaultLead != "sec_auditor" || len(dept.Roles) != 2 {
		t.Fatalf("expected security team in store, got ok=%v dept=%+v", ok, dept)
	}

	// Save & delete custom rule + prompt.
	rule, err := svc.SaveRule(RuleInput{
		Title:   "Race check",
		Content: "Always run go test -race",
		Scope:   "workspace",
		Enabled: true,
	})
	if err != nil || rule.ID == "" {
		t.Fatalf("SaveRule: rule=%+v err=%v", rule, err)
	}
	if !strings.Contains(svc.enabledRulesContext(), "Always run go test -race") {
		t.Fatalf("expected enabled rule in enabledRulesContext()")
	}
	initialPromptCount := len(svc.GetCustomizations().Prompts)
	if initialPromptCount != len(DefaultStarterPrompts()) {
		t.Fatalf("expected %d seeded starter prompts, got %d", len(DefaultStarterPrompts()), initialPromptCount)
	}
	prm, err := svc.SavePrompt(PromptInput{
		Title:   "Deep Audit",
		Content: "Audit every file for races",
		RoleID:  "sec_auditor",
	})
	if err != nil || prm.ID == "" {
		t.Fatalf("SavePrompt: prm=%+v err=%v", prm, err)
	}
	st := svc.GetCustomizations()
	if len(st.Rules) != 1 || len(st.Prompts) != initialPromptCount+1 || len(st.AvailableTools) != 6 {
		t.Fatalf("unexpected GetCustomizations: %+v", st)
	}
	_ = svc.DeleteRule(rule.ID)
	_ = svc.DeletePrompt(prm.ID)
	if got := len(svc.GetCustomizations().Prompts); got != initialPromptCount {
		t.Fatalf("expected %d prompts after delete, got %d", initialPromptCount, got)
	}
	_ = svc.DeleteTeam(context.Background(), "security")
	_ = svc.DeleteRole(context.Background(), "sec_auditor")
	if _, ok := store.Role("sec_auditor"); ok {
		t.Fatal("expected sec_auditor deleted from store")
	}

	// Universal per-workspace sensors (e.g. a Node/TypeScript project) + editable guardrails.
	nodeWS := t.TempDir()
	_ = os.WriteFile(filepath.Join(nodeWS, "package.json"), []byte(`{"scripts":{"typecheck":"tsc --noEmit","test":"vitest run"}}`), 0o644)
	if _, err := svc.SetWorkDir(nodeWS); err != nil {
		t.Fatalf("SetWorkDir(nodeWS): %v", err)
	}
	detected, err := svc.DetectWorkspaceSensors()
	if err != nil || len(detected) < 2 {
		t.Fatalf("DetectWorkspaceSensors(nodeWS): detected=%+v err=%v", detected, err)
	}
	customSns, err := svc.SaveSensor(SensorInput{Name: "E2E", Command: "npx playwright test", Enabled: true})
	if err != nil || customSns.ID == "" {
		t.Fatalf("SaveSensor: %+v err=%v", customSns, err)
	}
	if err := svc.DeleteSensor(customSns.ID); err != nil {
		t.Fatalf("DeleteSensor: %v", err)
	}
	lim, err := svc.SaveGuardrails(80, 420)
	if err != nil || lim.MaxSteps != 80 || lim.TimeoutSeconds != 420 {
		t.Fatalf("SaveGuardrails: %+v err=%v", lim, err)
	}
}

func TestWorkspaceFileGuardsProtectGitAndMobius(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{".git", ".mobius"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, sub, "state"), []byte("ok"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	protected := []string{".git", ".git/config", ".mobius", ".mobius/mobius.db"}
	for _, p := range protected {
		if err := WriteWorkspaceFile(dir, p, "corrupt"); err == nil {
			t.Fatalf("WriteWorkspaceFile(%q) succeeded, expected rejection", p)
		}
		if err := DeleteWorkspacePath(dir, p); err == nil {
			t.Fatalf("DeleteWorkspacePath(%q) succeeded, expected rejection", p)
		}
		if err := RenameWorkspacePath(dir, p, "moved"); err == nil {
			t.Fatalf("RenameWorkspacePath(%q -> moved) succeeded, expected rejection", p)
		}
		if err := CreateWorkspaceDir(dir, p); err == nil {
			t.Fatalf("CreateWorkspaceDir(%q) succeeded, expected rejection", p)
		}
	}
}
