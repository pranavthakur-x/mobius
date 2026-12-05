package session

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"
)

// TranscriptTurn is one saved line of a chat.
type TranscriptTurn struct {
	Role    string `json:"role"`
	Speaker string `json:"speaker,omitempty"`
	Text    string `json:"text"`
}

// ChatStore persists the CLI's chat metadata and visible transcript.
type ChatStore interface {
	LoadChats(context.Context) ([]ChatRecord, string, error)
	EnsureChat(ctx context.Context, id, name string) error
	SetActiveChat(ctx context.Context, id string) error
	DeleteChat(ctx context.Context, id string) error
	AppendTurn(ctx context.Context, id, name string, turn TranscriptTurn) (string, error)
	History(ctx context.Context, id string) ([]TranscriptTurn, error)
}

// ChatRecord is one chat stored on disk.
type ChatRecord struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	UpdatedAt time.Time        `json:"updated_at"`
	Turns     []TranscriptTurn `json:"turns"`
}

// IsGenericChatName reports whether a first user turn should rename a chat.
func IsGenericChatName(name string) bool {
	switch strings.TrimSpace(name) {
	case "", "default", "New Chat", "orchestrator":
		return true
	default:
		return false
	}
}

// TranscriptTitle derives a short title from a first user message.
func TranscriptTitle(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "New Chat"
	}
	if utf8.RuneCountInString(text) <= 42 {
		return text
	}
	runes := []rune(text)
	return string(runes[:42]) + "…"
}
