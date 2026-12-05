package runstore

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"mobius/pkg/session"
)

func TestMigrateLegacyRollbackAndRepeat(t *testing.T) {
	ctx := context.Background()
	workspace := t.TempDir()
	dir := filepath.Join(workspace, ".mobius")
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("chats/index.json", `{"active":"old","order":["old"],"deleted":["deleted"]}`)
	write("chats/old.json", `{"name":"Old chat","turns":[{"role":"user","text":"old message"}]}`)
	write("chats/new.json", `{"name":"Outdated copy","turns":[{"role":"user","text":"outdated"}]}`)
	write("events/trace.jsonl", "invalid JSON")
	legacyDB, err := sql.Open("sqlite", sqliteURI(filepath.Join(dir, "runs.db"), ""))
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacyDB.Exec(`CREATE TABLE runs (id, chat_id, team_id, role_id, workspace, user_request, task,
		model, status, last_completed_step, checkpoint_json, created_at, updated_at);
		CREATE TABLE run_events (id INTEGER PRIMARY KEY, run_id, step, kind, payload_json, created_at);
		INSERT INTO runs VALUES ('run_1_abcdef123456', 'old', 'engineering', 'software_engineer', '.',
			'request', 'task', 'model', 'interrupted', 1, '[{"role":"user","content":"task"}]',
			'2025-01-01 00:00:00', '2025-01-02 00:00:00');
		INSERT INTO run_events (run_id, step, kind, payload_json, created_at)
		VALUES ('run_1_abcdef123456', 1, 'interrupted', '"old checkpoint"', '2025-01-02 00:00:00');`)
	closeErr := legacyDB.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("create legacy run fixture: %v, close: %v", err, closeErr)
	}

	store, err := New(ctx, workspace)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.EnsureChat(ctx, "new", "New Chat"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendTurn(ctx, "new", "New Chat", session.TranscriptTurn{Role: "user", Text: "current message"}); err != nil {
		t.Fatal(err)
	}
	if err := MigrateLegacy(ctx, io.Discard, workspace); err == nil || !strings.Contains(err.Error(), "trace.jsonl") {
		t.Fatalf("expected invalid JSON to abort the import, got %v", err)
	}
	if chats, _, err := store.LoadChats(ctx); err != nil || len(chats) != 1 || chats[0].ID != "new" {
		t.Fatalf("rollback left imported rows: %+v, %v", chats, err)
	}

	const trace = `{"id":"evt_1","thread_id":"trace","type":"user_message","content":"inspect sk-testsecret123456"}` + "\n"
	write("events/trace.jsonl", trace)
	write("events/deleted.jsonl", `{"id":"evt_del","thread_id":"deleted","type":"user_message","content":"should stay deleted"}`+"\n")
	for range 2 {
		if err := MigrateLegacy(ctx, io.Discard, workspace); err != nil {
			t.Fatal(err)
		}
	}
	chats, active, err := store.LoadChats(ctx)
	if err != nil || len(chats) != 3 || active != "new" || len(chats[0].Turns) != 1 || chats[0].Turns[0].Text != "current message" {
		t.Fatalf("migrated chats = %+v, active = %q, err = %v", chats, active, err)
	}
	events, err := store.GetEvents(ctx, "trace")
	if err != nil || len(events) != 1 || events[0].Content != "inspect [REDACTED]" {
		t.Fatalf("migrated events = %+v, err = %v", events, err)
	}
	if deletedEvents, err := store.GetEvents(ctx, "deleted"); err != nil || len(deletedEvents) != 0 {
		t.Fatalf("deleted chat events were resurrected: %+v, err = %v", deletedEvents, err)
	}
	run, err := store.Lookup(ctx, "run_1_abcdef123456")
	if err != nil || run.Status != "interrupted" || run.Step != 1 || len(run.Messages) != 1 {
		t.Fatalf("migrated run = %+v, err = %v", run, err)
	}
	var history bytes.Buffer
	if err := View(ctx, &history, workspace, run.ID); err != nil || !strings.Contains(history.String(), "old checkpoint") {
		t.Fatalf("migrated run history = %q, err = %v", history.String(), err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "events/trace.jsonl")); err != nil || string(data) != trace {
		t.Fatalf("source file changed during import: %v", err)
	}
}
