package runstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"

	"mobius/internal/id"
	"mobius/internal/redact"
)

// Orchestration is the durable coordinator record for one user request.
type Orchestration struct {
	ID, ChatID, Workspace, UserInput, DecisionJSON, Reply string
	WorkerRunID, WorkerResult, Status, Error              string
}

// MemoryTurn is a compact coordinator-history entry.
type MemoryTurn struct{ Role, Content string }

var orchestrationID = regexp.MustCompile(`^orch_[0-9]+_[0-9a-f]{12}$`)

// IsOrchestrationID reports whether value has the generated orchestration ID form.
func IsOrchestrationID(value string) bool { return orchestrationID.MatchString(value) }

// StartOrchestration records the coordinator's work before it asks a model to route it.
func (s *Store) StartOrchestration(ctx context.Context, chatID, workspace, input string) (string, error) {
	if chatID == "" {
		return "", fmt.Errorf("chat ID is required for orchestration history")
	}
	canonical, err := CanonicalWorkspace(workspace)
	if err != nil {
		return "", err
	}
	requestID := id.NewID("orch")
	err = s.withWrite(ctx, func(tx *sql.Tx) error {
		if err := ensureChat(ctx, tx, chatID, "", true); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO orchestrations (id, chat_id, workspace, user_input) VALUES (?, ?, ?, ?)`,
			requestID, chatID, canonical, redact.Redact(input))
		return err
	})
	if err != nil {
		return "", fmt.Errorf("save orchestration: %w", err)
	}
	return requestID, nil
}

// SaveDecision saves a redacted routing decision or completes a direct reply.
func (s *Store) SaveDecision(ctx context.Context, id, decisionJSON, reply, status string) error {
	decisionJSON = redactJSONStrings(decisionJSON)
	reply = redact.Redact(reply)
	result, err := s.db.ExecContext(ctx, `UPDATE orchestrations SET decision_json = ?, reply = ?,
		status = ?, error = '', updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND decision_json = '' AND worker_run_id IS NULL AND status <> 'replied'`,
		decisionJSON, reply, status, id)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed != 1 {
		return fmt.Errorf("orchestration %s already has a decision or is unavailable", id)
	}
	return err
}

func redactJSONStrings(raw string) string {
	if raw == "" {
		return ""
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return redact.Redact(raw)
	}
	redacted := redactValue(value)
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return redact.Redact(raw)
	}
	return string(encoded)
}

func redactValue(v any) any {
	switch x := v.(type) {
	case string:
		return redact.Redact(x)
	case []any:
		for i, elem := range x {
			x[i] = redactValue(elem)
		}
		return x
	case map[string]any:
		for k, elem := range x {
			x[k] = redactValue(elem)
		}
		return x
	default:
		return v
	}
}

// FinishRouting records an outcome that occurred before a worker run was linked.
func (s *Store) FinishRouting(ctx context.Context, id, status, reply, detail string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE orchestrations SET status = ?,
		reply = COALESCE(NULLIF(?, ''), reply), error = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ? AND worker_run_id IS NULL AND status <> 'replied'`, status, redact.Redact(reply), redact.Redact(detail), id)
	return err
}

// The worker checkpoint owns the final answer. Older command replies may be
// stored in worker_result, so keep that column as a read fallback.
const orchestrationReply = `COALESCE(NULLIF(o.reply, ''), CASE WHEN o.status = 'replied' THEN o.worker_result END, '')`
const workerOutcome = `CASE WHEN r.status = 'completed' THEN
	COALESCE(CASE WHEN json_extract(r.checkpoint_json, '$[#-1].role') = 'assistant'
		THEN json_extract(r.checkpoint_json, '$[#-1].content') END, o.worker_result)
	ELSE '' END`
const workerDetail = `CASE WHEN r.id IS NULL THEN o.error
	WHEN r.status IN ('failed', 'interrupted', 'discarded') THEN COALESCE((
		SELECT json_extract(e.payload_json, '$.content') FROM events e
		WHERE e.run_id = r.id AND e.type = r.status ORDER BY e.id DESC LIMIT 1
	), '')
	ELSE '' END`

// LookupOrchestration returns one coordinator record.
func (s *Store) LookupOrchestration(ctx context.Context, id string) (Orchestration, error) {
	return readOrchestration(ctx, s.db, id)
}

func readOrchestration(ctx context.Context, db *sql.DB, id string) (Orchestration, error) {
	var o Orchestration
	err := db.QueryRowContext(ctx, `SELECT o.id, o.chat_id, o.workspace, o.user_input, o.decision_json, `+orchestrationReply+`,
		COALESCE(o.worker_run_id, ''), `+workerOutcome+`, COALESCE(r.status, o.status), `+workerDetail+`
		FROM orchestrations o LEFT JOIN runs r ON r.id = o.worker_run_id WHERE o.id = ?`, id).
		Scan(&o.ID, &o.ChatID, &o.Workspace, &o.UserInput, &o.DecisionJSON, &o.Reply, &o.WorkerRunID, &o.WorkerResult, &o.Status, &o.Error)
	if err == sql.ErrNoRows {
		return o, fmt.Errorf("orchestration %s was not found", id)
	}
	return o, err
}

// OrchestratorMemory returns recent routing outcomes in chronological order.
func (s *Store) OrchestratorMemory(ctx context.Context, chatID string) ([]MemoryTurn, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT o.user_input, `+orchestrationReply+`, `+workerOutcome+`,
		COALESCE(r.status, ''), COALESCE(r.team_id || '/' || r.role_id, '')
		FROM (SELECT rowid AS position, * FROM orchestrations WHERE chat_id = ?
			AND NOT (status = 'replied' AND decision_json = '')
			AND lower(trim(user_input)) NOT IN ('/help', '/teams', '/reload-roles')
			ORDER BY created_at DESC, position DESC LIMIT 8) o
		LEFT JOIN runs r ON r.id = o.worker_run_id ORDER BY o.created_at, o.position`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var turns []MemoryTurn
	for rows.Next() {
		var input, reply, result, status, worker string
		if err := rows.Scan(&input, &reply, &result, &status, &worker); err != nil {
			return nil, err
		}
		turns = append(turns, MemoryTurn{Role: "user", Content: input})
		if reply != "" {
			turns = append(turns, MemoryTurn{Role: "orchestrator", Content: reply})
		}
		if result != "" {
			turns = append(turns, MemoryTurn{Role: worker, Content: result})
		} else if status == "interrupted" || status == "failed" {
			turns = append(turns, MemoryTurn{Role: worker, Content: "The previous worker run is " + status + "."})
		}
	}
	return turns, rows.Err()
}
