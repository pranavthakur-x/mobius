package workbench

import (
	"context"
	"time"

	"mobius/internal/tui"
)

// ChatItem represents one persisted Mobius chat session.
type ChatItem struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Active     bool      `json:"active"`
	Running    bool      `json:"running"`
	ActiveRole string    `json:"active_role,omitempty"`
	Activity   string    `json:"activity,omitempty"`
	WorkDir    string    `json:"work_dir,omitempty"`
	UpdatedAt  time.Time `json:"updated_at,omitempty"`
}

// ProjectFolder represents one workspace folder grouping conversations in the sidebar.
type ProjectFolder struct {
	Path    string    `json:"path"`
	Name    string    `json:"name"`
	AddedAt time.Time `json:"added_at,omitempty"`
}

// AutomationRun records a single execution of a Mobius automation.
type AutomationRun struct {
	ID        string    `json:"id"`
	ChatID    string    `json:"chat_id"`
	StartedAt time.Time `json:"started_at"`
	Status    string    `json:"status"` // "dispatched" | "error"
	Error     string    `json:"error,omitempty"`
}

// Automation is a reusable scheduled or manual multi-agent workflow.
type Automation struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Prompt     string          `json:"prompt"`
	WorkDir    string          `json:"work_dir"`
	RoleID     string          `json:"role_id,omitempty"`
	Schedule   string          `json:"schedule"` // "manual" | "every_15m" | "hourly" | "daily"
	Enabled    bool            `json:"enabled"`
	CreatedAt  time.Time       `json:"created_at"`
	LastRunAt  time.Time       `json:"last_run_at,omitempty"`
	LastChatID string          `json:"last_chat_id,omitempty"`
	LastStatus string          `json:"last_status,omitempty"`
	Runs       []AutomationRun `json:"runs"`
}

// AutomationInput creates or updates an Automation.
type AutomationInput struct {
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Prompt   string `json:"prompt"`
	WorkDir  string `json:"work_dir,omitempty"`
	RoleID   string `json:"role_id,omitempty"`
	Schedule string `json:"schedule"`
	Enabled  bool   `json:"enabled"`
}

// TerminalResult holds the redacted result of a workspace command run in the side pane.
type TerminalResult struct {
	Command    string    `json:"command"`
	WorkDir    string    `json:"work_dir"`
	Output     string    `json:"output"`
	ExitCode   int       `json:"exit_code"`
	DurationMs int64     `json:"duration_ms"`
	Timestamp  time.Time `json:"timestamp"`
}

// TerminalSession describes one live interactive PTY shell session.
type TerminalSession struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Shell     string    `json:"shell"`
	WorkDir   string    `json:"work_dir"`
	CreatedAt time.Time `json:"created_at"`
	Exited    bool      `json:"exited"`
	ExitCode  int       `json:"exit_code"`
}

// DirEntry represents one file or subdirectory in a VS Code-style workspace tree.
type DirEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size,omitempty"`
}

// AgentLimits surfaces the active execution guardrails from config/agent.toml.
type AgentLimits struct {
	MaxSteps       int     `json:"max_steps"`
	MaxCost        float64 `json:"max_cost"`
	TimeoutSeconds int     `json:"timeout_seconds"`
}

// AddModelInput carries fields for adding a model under an existing provider group.
type AddModelInput struct {
	ProviderID      string `json:"provider_id"`
	Model           string `json:"model"`
	PromptPrice     string `json:"prompt_price,omitempty"`
	CompletionPrice string `json:"completion_price,omitempty"`
}

// RoleInfo represents one worker role inside a Mobius department/team.
type RoleInfo struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Department  string   `json:"department,omitempty"`
	Tools       []string `json:"tools"`
	ReadOnly    bool     `json:"read_only"`
	State       string   `json:"state"` // "idle" | "running" | "done" | "error"
	Activity    string   `json:"activity,omitempty"`
	System      string   `json:"system,omitempty"`
}

// TeamInfo groups worker roles for one Mobius department (e.g. Engineering, Product).
type TeamInfo struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	DefaultLead string     `json:"default_lead,omitempty"`
	Directives  []string   `json:"directives"`
	Roles       []RoleInfo `json:"roles"`
}

// ContextBreakdown mirrors Mobius's 4-segment context-window estimator + spend.
type ContextBreakdown struct {
	Capacity     int     `json:"capacity"`
	Used         int     `json:"used"`
	Remaining    int     `json:"remaining"`
	Percent      float64 `json:"percent"`
	WatermarkPct float64 `json:"watermark_pct"`
	System       int     `json:"system"`
	ToolDefs     int     `json:"tool_defs"`
	Rules        int     `json:"rules"`
	Conversation int     `json:"conversation"`
	CostUSD      float64 `json:"cost_usd"`
	CostINR      float64 `json:"cost_inr"`
	HasPrice     bool    `json:"has_price"`
}

// TimelineItem is one structured entry in an Orchestrator or Role timeline.
type TimelineItem struct {
	ID        string    `json:"id"`
	ChatID    string    `json:"chat_id"`
	RoleID    string    `json:"role_id,omitempty"` // empty = orchestrator/shared
	Speaker   string    `json:"speaker"`
	Kind      string    `json:"kind"` // "user" | "assistant" | "routing" | "tool" | "thought" | "sensor" | "error"
	Text      string    `json:"text"`
	ToolName  string    `json:"tool_name,omitempty"`
	ToolArgs  string    `json:"tool_args,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// TimelineSnapshot returns the visible conversation + scoped context breakdown
// for chatID and viewRoleID (empty string = Orchestrator / All).
type TimelineSnapshot struct {
	ChatID     string           `json:"chat_id"`
	ViewRoleID string           `json:"view_role_id"`
	Items      []TimelineItem   `json:"items"`
	Context    ContextBreakdown `json:"context"`
	Running    bool             `json:"running"`
}

// ArtifactItem summarizes one offloaded output file in .mobius/artifacts/.
type ArtifactItem struct {
	ID         string    `json:"id"`
	Ref        string    `json:"ref"`
	Filename   string    `json:"filename"`
	ThreadID   string    `json:"thread_id"`
	SizeBytes  int64     `json:"size_bytes"`
	ModifiedAt time.Time `json:"modified_at"`
	Preview    string    `json:"preview"`
}

// ModelInfo describes one selectable model under a provider group.
type ModelInfo struct {
	ID      string `json:"id"`
	URL     string `json:"url,omitempty"`
	Current bool   `json:"current"`
}

// ProviderInfo groups models under an API provider.
type ProviderInfo struct {
	ID     string      `json:"id"`
	Label  string      `json:"label"`
	Models []ModelInfo `json:"models"`
}

// SavedAPI represents one keyring-backed custom API connection.
type SavedAPI struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Current bool   `json:"current"`
}

// ConnectionInput carries form fields for Mobius's /connect endpoint dialog.
type ConnectionInput struct {
	Name            string `json:"name"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
	Model           string `json:"model"`
	PromptPrice     string `json:"prompt_price"`
	CompletionPrice string `json:"completion_price"`
}

// GitFile describes one modified, added, or deleted file in the working tree.
type GitFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"` // "M" | "A" | "D" | "R" | "?"
	Staged    bool   `json:"staged,omitempty"`
	Unstaged  bool   `json:"unstaged,omitempty"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// GitCommit describes one commit node in the workspace's git DAG history.
type GitCommit struct {
	Hash      string   `json:"hash"`
	ShortHash string   `json:"short_hash"`
	Parents   []string `json:"parents"`
	Author    string   `json:"author"`
	Date      string   `json:"date"`
	Subject   string   `json:"subject"`
	Refs      []string `json:"refs,omitempty"`
	IsHead    bool     `json:"is_head,omitempty"`
}

// GitCommitDetail holds full metadata, changed files, and unified diff for a commit.
type GitCommitDetail struct {
	Hash      string    `json:"hash"`
	ShortHash string    `json:"short_hash"`
	Author    string    `json:"author"`
	Date      string    `json:"date"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body,omitempty"`
	Refs      []string  `json:"refs,omitempty"`
	Files     []GitFile `json:"files"`
	Diff      string    `json:"diff"`
}

// SearchMatch represents a single line match from workspace-wide text or regex search.
type SearchMatch struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	MatchEnd int    `json:"match_end"`
	Text     string `json:"text"`
}

// ToolOption describes a standard Mobius tool selectable for a role's allowlist.
type ToolOption struct {
	ID          string `json:"id"`
	Category    string `json:"category"` // "read" | "write" | "exec"
	Description string `json:"description"`
}

// RoleInput carries form fields for creating or updating a drop-in YAML role.
type RoleInput struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Department  string   `json:"department"`
	System      string   `json:"system"`
	Tools       []string `json:"tools"`
}

// TeamInput carries form fields for creating or updating a department/team YAML.
type TeamInput struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Roles       []string `json:"roles"`
	DefaultLead string   `json:"default_lead"`
}

// CustomRule represents a persistent user-authored rule (global or workspace-scoped).
type CustomRule struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Scope     string    `json:"scope"` // "global" | "workspace"
	WorkDir   string    `json:"work_dir,omitempty"`
	Enabled   bool      `json:"enabled"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RuleInput carries form fields for creating or updating a CustomRule.
type RuleInput struct {
	ID      string `json:"id,omitempty"`
	Title   string `json:"title"`
	Content string `json:"content"`
	Scope   string `json:"scope"`
	WorkDir string `json:"work_dir,omitempty"`
	Enabled bool   `json:"enabled"`
}

// SavedPrompt represents a reusable user-authored prompt template.
type SavedPrompt struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	RoleID    string    `json:"role_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PromptInput carries form fields for creating or updating a SavedPrompt.
type PromptInput struct {
	ID      string `json:"id,omitempty"`
	Title   string `json:"title"`
	Content string `json:"content"`
	RoleID  string `json:"role_id,omitempty"`
}

// WorkspaceSensor represents one post-edit verification command configured for a workspace.
type WorkspaceSensor struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Enabled bool   `json:"enabled"`
}

// SensorInput carries form fields for creating or updating a WorkspaceSensor.
type SensorInput struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Command string `json:"command"`
	Enabled bool   `json:"enabled"`
}

// CustomizationsState bundles persistent rules, prompts, workspace sensors, guardrails, and standard tools.
type CustomizationsState struct {
	Rules          []CustomRule      `json:"rules"`
	Prompts        []SavedPrompt     `json:"prompts"`
	Sensors        []WorkspaceSensor `json:"sensors"`
	Limits         AgentLimits       `json:"limits"`
	AvailableTools []ToolOption      `json:"available_tools"`
}

// Snapshot is the complete Mobius workbench state returned to the UI.
type Snapshot struct {
	ActiveChatID string           `json:"active_chat_id"`
	Chats        []ChatItem       `json:"chats"`
	Projects     []ProjectFolder  `json:"projects"`
	Teams        []TeamInfo       `json:"teams"`
	ActiveModel  string           `json:"active_model"`
	WorkDir      string           `json:"work_dir"`
	GitBranch    string           `json:"git_branch,omitempty"`
	GitDirty     int              `json:"git_dirty"`
	GitFiles     []GitFile        `json:"git_files,omitempty"`
	RuntimeReady bool             `json:"runtime_ready"`
	Version      string           `json:"version"`
	Context      ContextBreakdown `json:"context"`
	Limits       AgentLimits      `json:"limits"`
	Sensors      []string         `json:"sensors,omitempty"`
}

// SendMessageRequest submits a prompt to the active chat.
type SendMessageRequest struct {
	ChatID       string `json:"chat_id"`
	Input        string `json:"input"`
	TargetRoleID string `json:"target_role_id,omitempty"`
}

// SteerTeamRequest appends a standing directive to a team.
type SteerTeamRequest struct {
	ChatID    string `json:"chat_id"`
	TeamID    string `json:"team_id"`
	Directive string `json:"directive"`
}

// WorkbenchEvent is pushed over Wails runtime events and HTTP SSE.
type WorkbenchEvent struct {
	Type      string            `json:"type"` // "timeline_item" | "stream_delta" | "worker_state" | "context_updated" | "workspace_updated" | "terminal_output" | "terminal_exit"
	ChatID    string            `json:"chat_id,omitempty"`
	RoleID    string            `json:"role_id,omitempty"`
	TermID    string            `json:"term_id,omitempty"`
	Data      string            `json:"data,omitempty"`
	ExitCode  int               `json:"exit_code,omitempty"`
	Item      *TimelineItem     `json:"item,omitempty"`
	Delta     string            `json:"delta,omitempty"`
	State     string            `json:"state,omitempty"`
	Activity  string            `json:"activity,omitempty"`
	Context   *ContextBreakdown `json:"context,omitempty"`
	Timestamp time.Time         `json:"timestamp"`
}

// Runtime is the minimal interface backed by internal/cli.TUIBackend (and mocked in tests).
type Runtime interface {
	ActiveChat() (tui.ChatSnapshot, error)
	ListChats() []tui.ChatSnapshot
	NewChat(ctx context.Context) (tui.ChatSnapshot, error)
	SwitchChat(chatID string) error
	DeleteChat(ctx context.Context, chatID string) (tui.ChatSnapshot, error)
	Catalog(chatID string) []tui.TeamSnapshot
	ReloadRoles(ctx context.Context, chatID string) error
	WorkDir() string
	SetWorkDir(dir string) (string, error)
	CurrentModel(chatID string) string
	ListProviders() []tui.ProviderGroup
	ProviderModels(providerID string) []tui.ModelOption
	UseProviderModel(chatID, providerID, model string) error
	AddProviderModel(chatID, providerID, model, promptPrice, completionPrice string) error
	ListAPIs() []tui.SavedAPI
	UseAPI(id string) error
	SaveConnection(chatID string, in tui.ConnectionInput) error
	ContextFor(chatID, viewRoleID string) tui.ContextSnapshot
	History(chatID string) []tui.HistoryTurn
	Remember(chatID, role, speaker, text string)
	Dispatch(ctx context.Context, chatID, input, runID string) (tui.DispatchHandle, error)
	Subscribe(chatID string, send func(tui.LiveEvent)) context.CancelFunc
}
