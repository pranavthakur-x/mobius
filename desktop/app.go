package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"mobius/pkg/workbench"
)

// Version is overridden at build time via -ldflags "-X main.Version=vX.Y.Z".
var Version = "v0.2.1"

// App binds Mobius's native multi-agent workbench service to the Wails UI.
type App struct {
	ctx     context.Context
	booted  *workbench.Booted
	workDir string
}

// NewApp constructs the desktop App rooted at workDir.
func NewApp(workDir string) *App {
	return &App{workDir: workDir}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	booted, err := workbench.OpenForWorkDir(ctx, a.workDir, Version)
	if err != nil {
		runtime.LogErrorf(ctx, "failed to boot mobius workbench: %v", err)
		return
	}
	booted.Service.ExternalEmit = func(ev workbench.WorkbenchEvent) {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "workbench:event", ev)
		}
	}
	a.booted = booted
}

func (a *App) shutdown(_ context.Context) {
	if a.booted != nil {
		a.booted.Close()
	}
}

func (a *App) svc() (*workbench.Service, error) {
	if a.booted == nil || a.booted.Service == nil {
		return nil, fmt.Errorf("mobius workbench not initialized")
	}
	return a.booted.Service, nil
}

func (a *App) Snapshot() (workbench.Snapshot, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.Snapshot{}, err
	}
	return s.Snapshot(), nil
}

func (a *App) Timeline(chatID, viewRoleID string) (workbench.TimelineSnapshot, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.TimelineSnapshot{}, err
	}
	return s.Timeline(chatID, viewRoleID), nil
}

func (a *App) SendMessage(req workbench.SendMessageRequest) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.SendMessage(a.ctx, req)
}

func (a *App) CancelRun(chatID string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.CancelRun(chatID)
}

func (a *App) SteerTeam(req workbench.SteerTeamRequest) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.SteerTeam(a.ctx, req)
}

func (a *App) NewChat() (workbench.ChatItem, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.ChatItem{}, err
	}
	return s.NewChat(a.ctx)
}

func (a *App) NewChatInProject(projectDir string) (workbench.ChatItem, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.ChatItem{}, err
	}
	return s.NewChatInProject(a.ctx, projectDir)
}

func (a *App) AddProject(dir string) (workbench.ProjectFolder, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.ProjectFolder{}, err
	}
	return s.AddProject(dir)
}

func (a *App) RemoveProject(dir string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.RemoveProject(dir)
}

func (a *App) SwitchChat(chatID string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.SwitchChat(chatID)
}

func (a *App) DeleteChat(chatID string) (workbench.ChatItem, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.ChatItem{}, err
	}
	return s.DeleteChat(a.ctx, chatID)
}

func (a *App) SetWorkDir(dir string) (string, error) {
	s, err := a.svc()
	if err != nil {
		return "", err
	}
	return s.SetWorkDir(dir)
}

func (a *App) PickWorkDir() (string, error) {
	if a.ctx == nil {
		return "", fmt.Errorf("app not ready")
	}
	defaultDir := a.workDir
	if s, err := a.svc(); err == nil {
		if snap := s.Snapshot(); snap.WorkDir != "" {
			defaultDir = snap.WorkDir
		}
	}
	if defaultDir != "" {
		if parent := filepath.Dir(defaultDir); parent != "" && parent != defaultDir {
			if info, err := os.Stat(parent); err == nil && info.IsDir() {
				defaultDir = parent
			}
		}
	}
	if defaultDir == "" {
		defaultDir, _ = os.UserHomeDir()
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title:                "Add Project Folder",
		DefaultDirectory:     defaultDir,
		CanCreateDirectories: true,
	})
}

func (a *App) ReloadRoles(chatID string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.ReloadRoles(a.ctx, chatID)
}

func (a *App) SaveRole(in workbench.RoleInput) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.SaveRole(a.ctx, in)
}

func (a *App) DeleteRole(roleID string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeleteRole(a.ctx, roleID)
}

func (a *App) SaveTeam(in workbench.TeamInput) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.SaveTeam(a.ctx, in)
}

func (a *App) DeleteTeam(teamID string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeleteTeam(a.ctx, teamID)
}

func (a *App) GetCustomizations() (workbench.CustomizationsState, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.CustomizationsState{}, err
	}
	return s.GetCustomizations(), nil
}

func (a *App) SaveRule(in workbench.RuleInput) (workbench.CustomRule, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.CustomRule{}, err
	}
	return s.SaveRule(in)
}

func (a *App) DeleteRule(id string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeleteRule(id)
}

func (a *App) SavePrompt(in workbench.PromptInput) (workbench.SavedPrompt, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.SavedPrompt{}, err
	}
	return s.SavePrompt(in)
}

func (a *App) DeletePrompt(id string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeletePrompt(id)
}

func (a *App) SaveSensor(in workbench.SensorInput) (workbench.WorkspaceSensor, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.WorkspaceSensor{}, err
	}
	return s.SaveSensor(in)
}

func (a *App) DeleteSensor(id string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeleteSensor(id)
}

func (a *App) DetectWorkspaceSensors() ([]workbench.WorkspaceSensor, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.DetectWorkspaceSensors()
}

func (a *App) SaveGuardrails(maxSteps, timeoutSeconds int) (workbench.AgentLimits, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.AgentLimits{}, err
	}
	return s.SaveGuardrails(maxSteps, timeoutSeconds)
}

func (a *App) ReadArtifact(ref string) (string, error) {
	s, err := a.svc()
	if err != nil {
		return "", err
	}
	return s.ReadArtifact(ref)
}

func (a *App) GitDiff(file string) (string, error) {
	s, err := a.svc()
	if err != nil {
		return "", err
	}
	return s.GitDiff(file)
}

func (a *App) GitLog(limit int) ([]workbench.GitCommit, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.GitLog(limit)
}

func (a *App) GitCommitDetail(hash, file string) (workbench.GitCommitDetail, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.GitCommitDetail{}, err
	}
	return s.GitCommitDetail(hash, file)
}

func (a *App) GitStage(file string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.GitStage(file)
}

func (a *App) GitUnstage(file string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.GitUnstage(file)
}

func (a *App) GitDiscard(file string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.GitDiscard(file)
}

func (a *App) ListFiles(query string) ([]string, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.ListFiles(query), nil
}

func (a *App) ReadFile(relPath string) (string, error) {
	s, err := a.svc()
	if err != nil {
		return "", err
	}
	return s.ReadFile(relPath)
}

func (a *App) WriteFile(relPath, content string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.WriteFile(relPath, content)
}

func (a *App) SearchFiles(query string, caseSensitive, useRegex bool, limit int) ([]workbench.SearchMatch, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.SearchFiles(query, caseSensitive, useRegex, limit)
}

func (a *App) ListDir(relPath string) ([]workbench.DirEntry, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.ListDir(relPath)
}

func (a *App) CreateDir(relPath string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.CreateDir(relPath)
}

func (a *App) RenamePath(oldRel, newRel string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.RenamePath(oldRel, newRel)
}

func (a *App) DeletePath(relPath string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeletePath(relPath)
}

func (a *App) ListTerminals() ([]workbench.TerminalSession, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.ListTerminals(), nil
}

func (a *App) CreateTerminal(cols, rows int) (workbench.TerminalSession, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.TerminalSession{}, err
	}
	return s.CreateTerminal(cols, rows)
}

func (a *App) TerminalBuffer(termID string) (string, error) {
	s, err := a.svc()
	if err != nil {
		return "", err
	}
	return s.TerminalBuffer(termID), nil
}

func (a *App) WriteTerminal(termID, data string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.WriteTerminal(termID, data)
}

func (a *App) ResizeTerminal(termID string, cols, rows int) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.ResizeTerminal(termID, cols, rows)
}

func (a *App) CloseTerminal(termID string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.CloseTerminal(termID)
}

func (a *App) RunCommand(command string) (workbench.TerminalResult, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.TerminalResult{}, err
	}
	return s.RunCommand(a.ctx, command)
}

func (a *App) ListAutomations() ([]workbench.Automation, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.ListAutomations(), nil
}

func (a *App) SaveAutomation(in workbench.AutomationInput) (workbench.Automation, error) {
	s, err := a.svc()
	if err != nil {
		return workbench.Automation{}, err
	}
	return s.SaveAutomation(in)
}

func (a *App) DeleteAutomation(id string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.DeleteAutomation(id)
}

func (a *App) RunAutomation(id string) (string, error) {
	s, err := a.svc()
	if err != nil {
		return "", err
	}
	return s.RunAutomation(a.ctx, id)
}

func (a *App) ListProviders() ([]workbench.ProviderInfo, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.ListProviders(), nil
}

func (a *App) UseModel(providerID, model string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.UseModel(providerID, model)
}

func (a *App) AddProviderModel(in workbench.AddModelInput) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.AddProviderModel(in)
}

func (a *App) ListAPIs() ([]workbench.SavedAPI, error) {
	s, err := a.svc()
	if err != nil {
		return nil, err
	}
	return s.ListAPIs(), nil
}

func (a *App) UseAPI(id string) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.UseAPI(id)
}

func (a *App) SaveConnection(in workbench.ConnectionInput) error {
	s, err := a.svc()
	if err != nil {
		return err
	}
	return s.SaveConnection(in)
}
