package runstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"mobius/internal/redact"
	"mobius/pkg/session"
)

func (s *Store) LoadChats(ctx context.Context) ([]session.ChatRecord, string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.name, c.updated_at, c.is_active, t.role, t.speaker, t.text
		FROM chats c LEFT JOIN chat_turns t ON t.chat_id = c.id
		WHERE c.deleted_at IS NULL AND c.is_hidden = 0 ORDER BY c.sort_order, t.seq`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var chats []session.ChatRecord
	var active string
	for rows.Next() {
		var id, name, stamp string
		var selected bool
		var role, speaker, text sql.NullString
		if err := rows.Scan(&id, &name, &stamp, &selected, &role, &speaker, &text); err != nil {
			return nil, "", err
		}
		if selected {
			active = id
		}
		if len(chats) == 0 || chats[len(chats)-1].ID != id {
			updated, err := time.Parse(time.RFC3339Nano, stamp)
			if err != nil {
				updated, _ = time.Parse(time.DateTime, stamp)
			}
			chats = append(chats, session.ChatRecord{ID: id, Name: name, UpdatedAt: updated})
		}
		if role.Valid {
			last := &chats[len(chats)-1]
			last.Turns = append(last.Turns, session.TranscriptTurn{Role: role.String, Speaker: speaker.String, Text: text.String})
		}
	}
	return chats, active, rows.Err()
}

func ensureChat(ctx context.Context, db executor, id, name string, hidden bool) error {
	if id == "" {
		return nil
	}
	_, err := db.ExecContext(ctx, `INSERT INTO chats (id, name, sort_order, is_hidden)
		VALUES (?, ?, (SELECT COALESCE(MAX(sort_order), 0) + 1 FROM chats), ?)
		ON CONFLICT(id) DO NOTHING`, id, redact.Redact(name), hidden)
	return err
}

func setActive(ctx context.Context, tx *sql.Tx, id string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE chats SET is_active = 0 WHERE is_active = 1`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE chats SET is_active = 1 WHERE id = ? AND deleted_at IS NULL AND is_hidden = 0`, id)
	return err
}

func (s *Store) withWrite(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) EnsureChat(ctx context.Context, id, name string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if err := ensureChat(ctx, tx, id, name, false); err != nil {
			return err
		}
		return setActive(ctx, tx, id)
	})
}

func (s *Store) SetActiveChat(ctx context.Context, id string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error { return setActive(ctx, tx, id) })
}

func (s *Store) DeleteChat(ctx context.Context, id string) error {
	return s.withWrite(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE chats SET deleted_at = CURRENT_TIMESTAMP, is_active = 0 WHERE id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM chat_turns WHERE chat_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM events WHERE thread_id = ? AND run_id IS NULL`, id)
		return err
	})
}

func insertTurn(ctx context.Context, db executor, id string, seq int, turn session.TranscriptTurn) error {
	_, err := db.ExecContext(ctx, `INSERT INTO chat_turns (chat_id, seq, role, speaker, text)
		VALUES (?, ?, ?, ?, ?)`, id, seq, turn.Role, redact.Redact(turn.Speaker), redact.Redact(turn.Text))
	return err
}

func (s *Store) AppendTurn(ctx context.Context, id, name string, turn session.TranscriptTurn) (string, error) {
	turn.Text = redact.Redact(strings.TrimSpace(turn.Text))
	if turn.Text == "" || id == "" {
		return name, nil
	}
	err := s.withWrite(ctx, func(tx *sql.Tx) error {
		if err := ensureChat(ctx, tx, id, name, false); err != nil {
			return err
		}
		var seq int
		err := tx.QueryRowContext(ctx, `SELECT name,
			(SELECT COALESCE(MAX(seq), 0) + 1 FROM chat_turns WHERE chat_id = chats.id)
			FROM chats WHERE id = ? AND deleted_at IS NULL`, id).Scan(&name, &seq)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if session.IsGenericChatName(name) && turn.Role == "user" {
			name = session.TranscriptTitle(turn.Text)
		}
		if err := insertTurn(ctx, tx, id, seq, turn); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE chats SET name = ?, updated_at = ? WHERE id = ?`, name, time.Now().UTC().Format(time.RFC3339Nano), id)
		return err
	})
	return name, err
}

func (s *Store) History(ctx context.Context, id string) ([]session.TranscriptTurn, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT role, speaker, text FROM chat_turns WHERE chat_id = ? ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var turns []session.TranscriptTurn
	for rows.Next() {
		var turn session.TranscriptTurn
		if err := rows.Scan(&turn.Role, &turn.Speaker, &turn.Text); err != nil {
			return nil, err
		}
		turns = append(turns, turn)
	}
	return turns, rows.Err()
}
