package runstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"mobius/internal/id"
	"mobius/internal/redact"
	"mobius/pkg/events"
	"mobius/pkg/llm"
)

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

var _ events.EventStore = (*Store)(nil)

func (s *Store) Append(ctx context.Context, event events.Event) error {
	return insertEvent(ctx, s.db, nil, event)
}

func (s *Store) GetEvents(ctx context.Context, threadID string) ([]events.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload_json, seq FROM events WHERE thread_id = ? ORDER BY seq`, threadID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []events.Event
	for rows.Next() {
		var payload string
		var seq int
		if err := rows.Scan(&payload, &seq); err != nil {
			return nil, err
		}
		var event events.Event
		if err := json.Unmarshal([]byte(payload), &event); err != nil {
			return nil, err
		}
		event.Seq = seq
		result = append(result, event)
	}
	return result, rows.Err()
}

func insertEvent(ctx context.Context, db executor, runID any, event events.Event) error {
	event = events.Redacted(event)
	if event.ID == "" {
		event.ID = id.NewEventID()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	usage, err := json.Marshal(event.Usage)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO events
		(thread_id, run_id, seq, step, type, payload_json, content_ref, tokens, usage_json, created_at)
		VALUES (?, ?, (SELECT COALESCE(MAX(seq), 0) + 1 FROM events WHERE thread_id = ?), ?, ?, ?, ?, ?, ?, ?)`,
		event.ThreadID, runID, event.ThreadID, event.Step, event.Type, string(payload),
		event.ContentRef, event.Tokens, string(usage), event.Timestamp.UTC().Format(time.RFC3339Nano))
	return err
}

func encodeMessages(messages []llm.Message) (string, error) {
	clean := make([]llm.Message, len(messages))
	for i, message := range messages {
		message.Content = redact.Redact(message.Content)
		message.ToolCalls = events.Redacted(events.Event{ToolCalls: message.ToolCalls}).ToolCalls
		clean[i] = message
	}
	encoded, err := json.Marshal(clean)
	return string(encoded), err
}
