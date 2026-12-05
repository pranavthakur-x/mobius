package runstore

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mobius/internal/redact"
	"mobius/pkg/events"
	"mobius/pkg/session"
)

// MigrateLegacy imports the old workspace files once, leaving the sources intact.
func MigrateLegacy(ctx context.Context, out io.Writer, workspace string) error {
	root, err := CanonicalWorkspace(workspace)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, ".mobius")
	found := false
	for _, name := range []string{"chats", "events", "runs.db"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			found = true
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	if !found {
		_, err := fmt.Fprintln(out, "No legacy Mobius storage found.")
		return err
	}

	store, err := New(ctx, root)
	if err != nil {
		return err
	}
	defer store.Close()
	var imported bool
	err = store.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
			return err
		}
		const key = "legacy_storage_imported"
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM meta WHERE key = ? AND value = '1')`, key).Scan(&imported); err != nil || imported {
			return err
		}
		active, err := migrateChats(ctx, tx, filepath.Join(dir, "chats"))
		if err != nil {
			return err
		}
		if err := migrateRuns(ctx, tx, filepath.Join(dir, "runs.db")); err != nil {
			return err
		}
		if err := migrateEvents(ctx, tx, filepath.Join(dir, "events")); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE chats SET is_active = 1 WHERE id = (
			SELECT id FROM chats WHERE deleted_at IS NULL AND is_hidden = 0
			ORDER BY (id = ?) DESC, updated_at DESC, sort_order DESC LIMIT 1
		) AND NOT EXISTS (SELECT 1 FROM chats WHERE is_active = 1)`, active)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO meta (key, value) VALUES (?, '1')
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key)
		return err
	})
	if err != nil {
		return fmt.Errorf("import legacy Mobius storage: %w", err)
	}
	if imported {
		_, err = fmt.Fprintln(out, "Legacy Mobius storage was already imported.")
	} else {
		_, err = fmt.Fprintln(out, "Legacy Mobius storage imported. The original files were kept.")
	}
	return err
}

func migrateChats(ctx context.Context, tx *sql.Tx, dir string) (string, error) {
	var index struct {
		Active  string
		Order   []string
		Deleted []string
	}
	indexPath := filepath.Join(dir, "index.json")
	if info, err := os.Lstat(indexPath); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("invalid legacy chat index %q", indexPath)
		}
		data, err := os.ReadFile(indexPath)
		if err != nil {
			return "", err
		}
		if err := json.Unmarshal(data, &index); err != nil {
			return "", fmt.Errorf("read legacy chat index: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	for _, id := range index.Deleted {
		if id == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chats (id, name, sort_order, deleted_at)
			VALUES (?, '', (SELECT COALESCE(MAX(sort_order), 0) + 1 FROM chats), CURRENT_TIMESTAMP)
			ON CONFLICT(id) DO NOTHING`, id); err != nil {
			return "", err
		}
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	files := make(map[string]string)
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if entry.Type().IsRegular() && ok && entry.Name() != "index.json" {
			files[id] = entry.Name()
			index.Order = append(index.Order, id)
		}
	}
	for _, id := range index.Order {
		name, ok := files[id]
		if !ok {
			continue
		}
		delete(files, id)
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		var chat session.ChatRecord
		if err := json.Unmarshal(data, &chat); err != nil {
			return "", fmt.Errorf("read legacy chat %s: %w", name, err)
		}
		chat.ID = id
		if err := migrateChat(ctx, tx, chat); err != nil {
			return "", err
		}
	}
	return index.Active, nil
}

func migrateChat(ctx context.Context, tx *sql.Tx, chat session.ChatRecord) error {
	if err := ensureChat(ctx, tx, chat.ID, "", true); err != nil {
		return err
	}
	stamp := ""
	if !chat.UpdatedAt.IsZero() {
		stamp = chat.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	result, err := tx.ExecContext(ctx, `UPDATE chats SET is_hidden = 0, name = ?,
		created_at = COALESCE(NULLIF(?, ''), created_at), updated_at = COALESCE(NULLIF(?, ''), updated_at)
		WHERE id = ? AND is_hidden = 1 AND deleted_at IS NULL`, redact.Redact(chat.Name), stamp, stamp, chat.ID)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil || changed == 0 {
		return err
	}
	for i, turn := range chat.Turns {
		if err := insertTurn(ctx, tx, chat.ID, i+1, turn); err != nil {
			return err
		}
	}
	return nil
}

func migrateEvents(ctx context.Context, tx *sql.Tx, dir string) error {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		if err := migrateEventFile(ctx, tx, filepath.Join(dir, entry.Name())); err != nil {
			return fmt.Errorf("read legacy events %s: %w", entry.Name(), err)
		}
	}
	return nil
}

func migrateEventFile(ctx context.Context, tx *sql.Tx, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	chats := make(map[string]*session.ChatRecord)
	deletedThreads := make(map[string]bool)
	seenEventIDs := make(map[string]map[string]struct{})
	var order []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var event events.Event
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return err
		}
		if event.ThreadID == "" {
			event.ThreadID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
		}
		deleted, checked := deletedThreads[event.ThreadID]
		if !checked {
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM chats WHERE id = ? AND deleted_at IS NOT NULL)`, event.ThreadID).Scan(&deleted); err != nil {
				return err
			}
			deletedThreads[event.ThreadID] = deleted
		}
		if deleted {
			continue
		}
		seen, loaded := seenEventIDs[event.ThreadID]
		if !loaded {
			seen, err = loadThreadEventIDs(ctx, tx, event.ThreadID)
			if err != nil {
				return err
			}
			seenEventIDs[event.ThreadID] = seen
		}
		exists := false
		if event.ID != "" {
			_, exists = seen[event.ID]
		}
		if !exists {
			if err := insertEvent(ctx, tx, nil, event); err != nil {
				return err
			}
			if event.ID != "" {
				seen[event.ID] = struct{}{}
			}
		}
		chat, ok := chats[event.ThreadID]
		if !ok {
			chat = &session.ChatRecord{ID: event.ThreadID}
			chats[chat.ID] = chat
			order = append(order, chat.ID)
		}
		if event.Timestamp.After(chat.UpdatedAt) {
			chat.UpdatedAt = event.Timestamp
		}
		if text := strings.TrimSpace(event.Content); text != "" {
			switch event.Type {
			case events.EventUserMessage:
				if chat.Name == "" {
					chat.Name = session.TranscriptTitle(redact.Redact(text))
				}
				chat.Turns = append(chat.Turns, session.TranscriptTurn{Role: "user", Speaker: "user", Text: text})
			case events.EventAssistantMessage:
				chat.Turns = append(chat.Turns, session.TranscriptTurn{Role: "assistant", Speaker: "assistant", Text: text})
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	for _, id := range order {
		if chat := chats[id]; chat.Name != "" {
			if err := migrateChat(ctx, tx, *chat); err != nil {
				return err
			}
		}
	}
	return nil
}

func loadThreadEventIDs(ctx context.Context, tx *sql.Tx, threadID string) (map[string]struct{}, error) {
	rows, err := tx.QueryContext(ctx, `SELECT COALESCE(json_extract(payload_json, '$.id'), '') FROM events WHERE thread_id = ?`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[string]struct{})
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id != "" {
			ids[id] = struct{}{}
		}
	}
	return ids, rows.Err()
}
