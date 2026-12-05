package cli

import (
	"context"
	"strings"

	"mobius/internal/runstore"
	"mobius/pkg/llm"
	"mobius/pkg/orchestrator"
	"mobius/pkg/roles"
	"mobius/pkg/sensors"
	"mobius/pkg/session"
	"mobius/pkg/tools"
)

// Boot opens saved chats from the workspace database, or starts an empty chat.
func Boot(ctx context.Context, roleStore *roles.Store, base *tools.Registry, model orchestrator.ModelSpec, factory orchestrator.AgentFactory, store *runstore.Store, cfg *llm.Config, workDir string) (*App, error) {
	records, active, err := store.LoadChats(ctx)
	if err != nil {
		return nil, err
	}
	reg := orchestrator.NewWorkspaceRegistry()
	var manager *session.Manager
	for _, rec := range records {
		ws, sess, err := newChatWorkspace(ctx, roleStore, base, model, factory, rec.Name, workDir)
		if err != nil {
			return nil, err
		}
		sess.ID = rec.ID
		sess.MarkStarted(rec.Name)
		replayTurns(sess, rec.Turns)
		if err := ws.RestoreMemory(ctx, store, rec.ID); err != nil {
			ws.Close()
			reg.Each(func(w *orchestrator.Workspace) { w.Close() })
			return nil, err
		}
		if manager == nil {
			manager = session.NewManager(sess)
		} else {
			manager.AddSession(sess)
		}
		reg.Register(sess.ID, ws)
	}
	if manager == nil {
		ws, sess, err := newChatWorkspace(ctx, roleStore, base, model, factory, "New Chat", workDir)
		if err != nil {
			return nil, err
		}
		if err := store.EnsureChat(ctx, sess.ID, sess.Name()); err != nil {
			return nil, err
		}
		reg.Register(sess.ID, ws)
		manager = session.NewManager(sess)
	} else if active != "" {
		_, _ = manager.SwitchSession(active)
	}
	app := NewApp(manager, reg, roleStore, base, cfg, store)
	app.Chats = store
	app.runStore = store
	app.artifactDir = store.ArtifactDir()
	if strings.TrimSpace(workDir) == "" {
		workDir = "."
	}
	app.workDir = workDir
	return app, nil
}

func newChatWorkspace(ctx context.Context, roleStore *roles.Store, base *tools.Registry, model orchestrator.ModelSpec, factory orchestrator.AgentFactory, name, workDir string) (*orchestrator.Workspace, *session.Session, error) {
	ws, err := orchestrator.NewWorkspace(ctx, name, roleStore, base, model, factory)
	if err != nil {
		return nil, nil, err
	}
	sess := ws.OrchestratorSession()
	if strings.TrimSpace(workDir) == "" {
		workDir = "."
	}
	sess.Agent.SetSensors(sensors.LoadForDir(workDir))
	if name == "" {
		name = "New Chat"
	}
	sess.MarkStarted(name)
	return ws, sess, nil
}

func (a *App) persistNewChat(ctx context.Context, sess *session.Session) error {
	if a.Chats == nil {
		return nil
	}
	return a.Chats.EnsureChat(ctx, sess.ID, sess.Name())
}

func (a *App) persistActiveChat(ctx context.Context, id string) error {
	if a.Chats == nil {
		return nil
	}
	return a.Chats.SetActiveChat(ctx, id)
}

func replayTurns(sess *session.Session, turns []session.TranscriptTurn) {
	if sess == nil || sess.Context == nil {
		return
	}
	for _, turn := range turns {
		switch turn.Role {
		case "user":
			sess.Context.AddUserMessage(turn.Text)
		case "assistant":
			sess.Context.AddAssistantMessage(turn.Text, nil)
		}
	}
}

// RememberTurn appends one visible line and renames a generic chat from the first question.
func (a *App) RememberTurn(chatID, role, speaker, text string) {
	if a == nil || a.Sessions == nil || a.Chats == nil || chatID == "" {
		return
	}
	name := ""
	if sess, err := a.Sessions.Get(chatID); err == nil {
		name = sess.Name()
	}
	updated, err := a.Chats.AppendTurn(context.Background(), chatID, name, session.TranscriptTurn{
		Role: role, Speaker: speaker, Text: text,
	})
	if err != nil || updated == "" || updated == name {
		return
	}
	if sess, err := a.Sessions.Get(chatID); err == nil {
		sess.MarkStarted(updated)
	}
}
