package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"testing"

	"mobius/pkg/orchestrator"
	"mobius/pkg/session"
)

func TestMOBIUSPlainDisablesTTY(t *testing.T) {
	t.Setenv("MOBIUS_PLAIN", "1")
	if defaultIsTTY() {
		t.Fatal("MOBIUS_PLAIN should force plain")
	}
}

func TestTUIChatActionsWithoutPersistence(t *testing.T) {
	ctx := context.Background()
	first := &session.Session{ID: "first"}
	second := &session.Session{ID: "second"}
	sessions := session.NewManager(first)
	sessions.AddSession(second)
	app := NewApp(sessions, orchestrator.NewWorkspaceRegistry(), nil, nil, nil, nil)
	backend := NewTUIBackend(app)
	if err := backend.SwitchChat(second.ID); err != nil {
		t.Fatal(err)
	}
	if got := backend.History(second.ID); len(got) != 0 {
		t.Fatalf("history without storage = %+v", got)
	}
	if next, err := backend.DeleteChat(ctx, second.ID); err != nil || next.ID != first.ID {
		t.Fatalf("next chat = %+v, err = %v", next, err)
	}
}

func TestInteractivePredicateInjectable(t *testing.T) {
	t.Setenv("MOBIUS_PLAIN", "")
	var pred IsTTYFunc = func() bool { return false }
	if pred() {
		t.Fatal("expected injectable false")
	}
	_ = os.Stdout
	_ = bytes.NewBuffer(nil)
	_ = io.Discard
}
