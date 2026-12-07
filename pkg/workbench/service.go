package workbench

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"mobius/internal/budget"
	"mobius/internal/cli"
	"mobius/internal/id"
	"mobius/internal/redact"
	"mobius/internal/tui"
	"mobius/pkg/agent"
	"mobius/pkg/agentctx"
	"mobius/pkg/llm"
	"mobius/pkg/roles"
	"mobius/pkg/sensors"
	"mobius/pkg/session"
)

// Options configures a workbench Service.
type Options struct {
	WorkDir   string
	DataDir   string
	ConfigDir string
	Version   string
}

type roleLiveStatus struct {
	state    string
	activity string
}

type pendingDispatch struct {
	rt        Runtime
	wireInput string
}

// Service adapts Mobius's live multi-agent runtime for desktop (Wails) and web UIs.
type Service struct {
	roleStore   *roles.Store
	version     string
	bootWorkDir string
	reinitFn    func(workDir string) (Runtime, *cli.App, func())
	terminals   *TerminalManager

	mu              sync.RWMutex
	runtime         Runtime
	app             *cli.App
	extraClose      func()
	schedCancel     context.CancelFunc
	workDir         string
	dataDir         string
	projectsPath    string
	automationsPath string
	customPath      string
	projects        projectState
	automations     []Automation
	custom          customizationsFile
	activeChatID    string
	workerStates    map[string]map[string]roleLiveStatus     // chatID -> roleID -> status
	timelines       map[string][]TimelineItem                // chatID -> live structured items
	directives      map[string]map[string][]string           // chatID -> teamID -> directives
	activeRuns      map[string]map[string]context.CancelFunc // chatID -> runID -> cancel
	pendingMsgs     map[string][]pendingDispatch             // chatID -> FIFO messages paused while a role is working
	chatSubs        map[string]context.CancelFunc            // chatID -> refcounted runtime hook cancel

	subsMu      sync.RWMutex
	nextSubID   atomic.Uint64
	subscribers map[uint64]chan WorkbenchEvent

	// ExternalEmit is an optional callback (e.g. Wails runtime.EventsEmit) called for every event.
	ExternalEmit func(WorkbenchEvent)
}

// NewService constructs a Mobius workbench Service.
func NewService(rt Runtime, app *cli.App, roleStore *roles.Store, opts Options) *Service {
	workDir := strings.TrimSpace(opts.WorkDir)
	if workDir == "" && rt != nil {
		workDir = rt.WorkDir()
	}
	if workDir == "" {
		workDir = "."
	}
	if abs, err := filepath.Abs(workDir); err == nil {
		workDir = abs
	}
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		dataDir = filepath.Join(workDir, ".mobius")
	}
	version := strings.TrimSpace(opts.Version)
	if version == "" {
		version = "v0.2.1"
	}

	activeChat := ""
	if rt != nil {
		if c, err := rt.ActiveChat(); err == nil {
			activeChat = c.ID
		}
	}

	configDir := strings.TrimSpace(opts.ConfigDir)
	if configDir == "" {
		configDir = defaultConfigDir()
	}
	projectsPath := filepath.Join(configDir, "projects.json")
	automationsPath := filepath.Join(configDir, "automations.json")
	customPath := filepath.Join(configDir, "customizations.json")
	projState := loadProjectState(projectsPath)
	projDirty := false
	if _, added := ensureProjectInState(&projState, workDir); added {
		projDirty = true
	}
	// Backfill immutable project ownership for all existing chats loaded from bootWorkDir
	// so switching workspaces later can NEVER teleport them into another folder.
	if rt != nil {
		if projState.ChatProjects == nil {
			projState.ChatProjects = map[string]string{}
		}
		for _, c := range rt.ListChats() {
			if projState.ChatProjects[c.ID] == "" {
				projState.ChatProjects[c.ID] = workDir
				projDirty = true
			}
		}
	}
	if projDirty {
		_ = saveProjectState(projectsPath, projState)
	}
	autoList := loadAutomationsFile(automationsPath)
	customState := loadCustomizationsFile(customPath)

	schedCtx, schedCancel := context.WithCancel(context.Background())

	svc := &Service{
		runtime:         rt,
		app:             app,
		roleStore:       roleStore,
		bootWorkDir:     workDir,
		terminals:       NewTerminalManager(),
		workDir:         workDir,
		dataDir:         dataDir,
		projectsPath:    projectsPath,
		automationsPath: automationsPath,
		customPath:      customPath,
		projects:        projState,
		automations:     autoList,
		custom:          customState,
		schedCancel:     schedCancel,
		version:         version,
		activeChatID:    activeChat,
		workerStates:    make(map[string]map[string]roleLiveStatus),
		timelines:       make(map[string][]TimelineItem),
		directives:      make(map[string]map[string][]string),
		activeRuns:      make(map[string]map[string]context.CancelFunc),
		pendingMsgs:     make(map[string][]pendingDispatch),
		chatSubs:        make(map[string]context.CancelFunc),
		subscribers:     make(map[uint64]chan WorkbenchEvent),
	}
	if rt != nil {
		svc.pruneEmptyChats(context.Background(), rt, activeChat)
	}
	go svc.runAutomationScheduler(schedCtx)
	return svc
}

func (s *Service) getRuntime() Runtime {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runtime
}

// Subscribe registers a live WorkbenchEvent listener.
func (s *Service) Subscribe() (<-chan WorkbenchEvent, func()) {
	ch := make(chan WorkbenchEvent, 128)
	subID := s.nextSubID.Add(1)
	s.subsMu.Lock()
	s.subscribers[subID] = ch
	s.subsMu.Unlock()

	cancel := func() {
		s.subsMu.Lock()
		if existing, ok := s.subscribers[subID]; ok {
			delete(s.subscribers, subID)
			close(existing)
		}
		s.subsMu.Unlock()
	}
	return ch, cancel
}

func (s *Service) emit(ev WorkbenchEvent) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	s.subsMu.RLock()
	for _, ch := range s.subscribers {
		select {
		case ch <- ev:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
	s.subsMu.RUnlock()

	if s.ExternalEmit != nil {
		s.ExternalEmit(ev)
	}
}

// Close cancels all in-flight runs and cleans up subscriptions.
func (s *Service) Close() {
	s.mu.Lock()
	var cancels []context.CancelFunc
	for chatID, runs := range s.activeRuns {
		for _, fn := range runs {
			cancels = append(cancels, fn)
		}
		delete(s.activeRuns, chatID)
	}
	for chatID, unsub := range s.chatSubs {
		cancels = append(cancels, unsub)
		delete(s.chatSubs, chatID)
	}
	extraClose := s.extraClose
	s.extraClose = nil
	schedCancel := s.schedCancel
	s.schedCancel = nil
	s.mu.Unlock()

	if schedCancel != nil {
		schedCancel()
	}
	if s.terminals != nil {
		s.terminals.CloseAll()
	}
	for _, fn := range cancels {
		fn()
	}
	if extraClose != nil {
		extraClose()
	}
}

// Snapshot builds the complete Mobius workspace snapshot.
func (s *Service) Snapshot() Snapshot {
	s.mu.RLock()
	workDir := s.workDir
	activeChatID := s.activeChatID
	rt := s.runtime
	s.mu.RUnlock()

	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
		if c, err := rt.ActiveChat(); err == nil && c.ID != "" {
			activeChatID = c.ID
		}
	}

	chats := s.buildChats(rt, activeChatID, workDir)
	teams := s.buildTeams(rt, activeChatID)
	gitInfo := InspectGit(workDir)

	s.mu.RLock()
	projects := append([]ProjectFolder(nil), s.projects.Projects...)
	s.mu.RUnlock()

	activeModel := ""
	if rt != nil {
		activeModel = rt.CurrentModel(activeChatID)
	}

	ctxInfo := s.contextBreakdown(rt, activeChatID, "")

	limits := loadAgentLimits(workDir)
	s.mu.RLock()
	if s.custom.MaxSteps > 0 {
		limits.MaxSteps = s.custom.MaxSteps
	}
	if s.custom.TimeoutSeconds > 0 {
		limits.TimeoutSeconds = s.custom.TimeoutSeconds
	}
	wsCustomSensors, hasCustomSensors := s.custom.SensorsByDir[workDir]
	wsSensorsCopy := append([]WorkspaceSensor(nil), wsCustomSensors...)
	s.mu.RUnlock()

	var sensorLabels []string
	if hasCustomSensors {
		for _, item := range wsSensorsCopy {
			if item.Enabled {
				sensorLabels = append(sensorLabels, fmt.Sprintf("%s: %s", item.Name, item.Command))
			}
		}
	} else {
		sensorLabels = detectWorkspaceSensors(workDir)
	}

	return Snapshot{
		ActiveChatID: activeChatID,
		Chats:        chats,
		Projects:     projects,
		Teams:        teams,
		ActiveModel:  activeModel,
		WorkDir:      workDir,
		GitBranch:    gitInfo.Branch,
		GitDirty:     gitInfo.Dirty,
		GitFiles:     gitInfo.Files,
		RuntimeReady: rt != nil,
		Version:      s.version,
		Context:      ctxInfo,
		Limits:       limits,
		Sensors:      sensorLabels,
	}
}

func loadAgentLimits(workDir string) AgentLimits {
	cfgPath := filepath.Join(workDir, "config", "agent.toml")
	cfg, err := agent.LoadAgentConfig(cfgPath)
	if err != nil || cfg == nil {
		cfg = agent.DefaultAgentConfig()
	}
	return AgentLimits{
		MaxSteps:       cfg.MaxSteps,
		MaxCost:        cfg.MaxCost,
		TimeoutSeconds: cfg.TimeoutSeconds,
	}
}

func detectWorkspaceSensors(workDir string) []string {
	data, err := os.ReadFile(filepath.Join(workDir, "AGENTS.md"))
	if err != nil {
		return nil
	}
	buildCmd, testCmd, lintCmd := sensors.ExtractAllCommands(string(data))
	var out []string
	if buildCmd != "" {
		out = append(out, "Build: "+buildCmd)
	}
	if testCmd != "" {
		out = append(out, "Test: "+testCmd)
	}
	if lintCmd != "" {
		out = append(out, "Lint: "+lintCmd)
	}
	return out
}

func (s *Service) buildChats(rt Runtime, activeChatID, defaultWorkDir string) []ChatItem {
	if rt == nil {
		return []ChatItem{{ID: "preview", Name: "Orchestrator Preview", Active: true, WorkDir: defaultWorkDir}}
	}
	list := rt.ListChats()

	// Read persisted updated_at timestamps from SQLite chat storage when available.
	updatedMap := map[string]time.Time{}
	var chatStore session.ChatStore
	s.mu.RLock()
	if s.app != nil {
		chatStore = s.app.Chats
	}
	s.mu.RUnlock()
	if chatStore != nil {
		if recs, _, err := chatStore.LoadChats(context.Background()); err == nil {
			for _, r := range recs {
				if !r.UpdatedAt.IsZero() {
					updatedMap[r.ID] = r.UpdatedAt
				}
			}
		}
	}

	hasHistory := make(map[string]bool, len(list))
	for _, c := range list {
		if len(rt.History(c.ID)) > 0 {
			hasHistory[c.ID] = true
		}
	}

	out := make([]ChatItem, 0, len(list))
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, c := range list {
		running := len(s.activeRuns[c.ID]) > 0
		if !running && len(s.timelines[c.ID]) == 0 && !hasHistory[c.ID] {
			// Never expose unsent empty draft chats as saved conversations.
			continue
		}
		activeRole := ""
		activity := ""
		if states := s.workerStates[c.ID]; len(states) > 0 {
			for rid, st := range states {
				if st.state == "running" {
					activeRole = s.roleDisplayName(rid)
					activity = st.activity
					break
				}
			}
		}
		wd := s.projects.ChatProjects[c.ID]
		if wd == "" {
			// Always fall back to immutable bootWorkDir, NEVER mutable current workDir.
			wd = s.bootWorkDir
			if wd == "" {
				wd = defaultWorkDir
			}
		}
		out = append(out, ChatItem{
			ID:         c.ID,
			Name:       c.Name,
			Active:     c.ID == activeChatID,
			Running:    running,
			ActiveRole: activeRole,
			Activity:   activity,
			WorkDir:    wd,
			UpdatedAt:  updatedMap[c.ID],
		})
	}
	return out
}

func (s *Service) buildTeams(rt Runtime, chatID string) []TeamInfo {
	s.mu.RLock()
	liveStates := make(map[string]roleLiveStatus)
	for k, v := range s.workerStates[chatID] {
		liveStates[k] = v
	}
	teamDirs := make(map[string][]string)
	for k, v := range s.directives[chatID] {
		teamDirs[k] = append([]string(nil), v...)
	}
	s.mu.RUnlock()

	if rt != nil {
		raw := rt.Catalog(chatID)
		if len(raw) > 0 {
			out := make([]TeamInfo, 0, len(raw))
			seenTeams := make(map[string]bool, len(raw))
			for _, t := range raw {
				seenTeams[t.ID] = true
				ti := TeamInfo{
					ID:         t.ID,
					Name:       t.Name,
					Directives: teamDirs[t.ID],
					Roles:      make([]RoleInfo, 0, len(t.Roles)),
				}
				if ti.Directives == nil {
					ti.Directives = []string{}
				}
				if s.roleStore != nil {
					if dept, ok := s.roleStore.Department(t.ID); ok {
						ti.DefaultLead = dept.DefaultLead
						ti.Name = dept.Name
					}
				}
				seenRoles := make(map[string]bool, len(t.Roles))
				for _, r := range t.Roles {
					seenRoles[r.ID] = true
					ri := s.enrichRole(r.ID, r.Name, t.ID, liveStates[r.ID])
					ti.Roles = append(ti.Roles, ri)
				}
				// Include any newly added YAML roles in this department even before next turn.
				if s.roleStore != nil {
					if dept, ok := s.roleStore.Department(t.ID); ok {
						for _, rid := range dept.Roles {
							if seenRoles[rid] {
								continue
							}
							name := rid
							if r, ok := s.roleStore.Role(rid); ok {
								name = r.Name
							}
							ti.Roles = append(ti.Roles, s.enrichRole(rid, name, t.ID, liveStates[rid]))
						}
					}
				}
				out = append(out, ti)
			}
			// Include any newly created department YAMLs not yet instantiated in chatID.
			if s.roleStore != nil {
				for _, dept := range s.roleStore.Departments() {
					if seenTeams[dept.ID] {
						continue
					}
					ti := TeamInfo{
						ID:          dept.ID,
						Name:        dept.Name,
						DefaultLead: dept.DefaultLead,
						Directives:  teamDirs[dept.ID],
						Roles:       make([]RoleInfo, 0, len(dept.Roles)),
					}
					if ti.Directives == nil {
						ti.Directives = []string{}
					}
					for _, roleID := range dept.Roles {
						name := roleID
						if r, ok := s.roleStore.Role(roleID); ok {
							name = r.Name
						}
						ti.Roles = append(ti.Roles, s.enrichRole(roleID, name, dept.ID, liveStates[roleID]))
					}
					out = append(out, ti)
				}
			}
			return out
		}
	}

	// Fallback: load directly from roles/ YAML store when runtime has no API key yet.
	if s.roleStore != nil {
		depts := s.roleStore.Departments()
		out := make([]TeamInfo, 0, len(depts))
		for _, dept := range depts {
			ti := TeamInfo{
				ID:          dept.ID,
				Name:        dept.Name,
				DefaultLead: dept.DefaultLead,
				Directives:  teamDirs[dept.ID],
				Roles:       make([]RoleInfo, 0, len(dept.Roles)),
			}
			if ti.Directives == nil {
				ti.Directives = []string{}
			}
			for _, roleID := range dept.Roles {
				name := roleID
				if r, ok := s.roleStore.Role(roleID); ok {
					name = r.Name
				}
				ti.Roles = append(ti.Roles, s.enrichRole(roleID, name, dept.ID, liveStates[roleID]))
			}
			out = append(out, ti)
		}
		if len(out) > 0 {
			return out
		}
	}
	return []TeamInfo{}
}

func (s *Service) enrichRole(roleID, name, deptID string, live roleLiveStatus) RoleInfo {
	ri := RoleInfo{
		ID:         roleID,
		Name:       name,
		Department: deptID,
		Tools:      []string{},
		State:      live.state,
		Activity:   live.activity,
	}
	if ri.State == "" {
		ri.State = "idle"
	}
	if s.roleStore != nil {
		if r, ok := s.roleStore.Role(roleID); ok {
			ri.Description = r.Description
			ri.Tools = append([]string(nil), r.Tools...)
			ri.System = strings.TrimSpace(r.System)
			ri.ReadOnly = isReadOnlyTools(r.Tools)
		}
	}
	return ri
}

func isReadOnlyTools(tools []string) bool {
	for _, t := range tools {
		switch t {
		case "edit_file", "write_file", "run_command":
			return false
		}
	}
	return true
}

func (s *Service) roleIDByName(speaker string) string {
	clean := strings.TrimSpace(strings.ToLower(speaker))
	if clean == "" || clean == "you" || clean == "user" || clean == "orchestrator" || clean == "mobius" {
		return ""
	}
	if s.roleStore != nil {
		for _, r := range s.roleStore.Roles() {
			if strings.EqualFold(r.Name, clean) || strings.EqualFold(r.ID, clean) {
				return r.ID
			}
		}
	}
	if rt := s.getRuntime(); rt != nil {
		s.mu.RLock()
		chatID := s.activeChatID
		s.mu.RUnlock()
		for _, t := range rt.Catalog(chatID) {
			for _, r := range t.Roles {
				if strings.EqualFold(r.Name, clean) || strings.EqualFold(r.ID, clean) {
					return r.ID
				}
			}
		}
	}
	return ""
}

func (s *Service) convertHistoryTurns(chatID string, turns []tui.HistoryTurn) []TimelineItem {
	items := make([]TimelineItem, 0, len(turns))
	for i, h := range turns {
		kind := "assistant"
		switch strings.ToLower(strings.TrimSpace(h.Role)) {
		case "user":
			kind = "user"
		case "error":
			kind = "error"
		case "trace":
			kind = "routing"
		}
		roleID := ""
		if kind != "user" {
			roleID = s.roleIDByName(h.Speaker)
		}
		items = append(items, TimelineItem{
			ID:      fmt.Sprintf("hist_%s_%d", chatID, i),
			ChatID:  chatID,
			RoleID:  roleID,
			Speaker: h.Speaker,
			Kind:    kind,
			Text:    redact.Redact(h.Text),
		})
	}
	return items
}

// Timeline returns the conversation timeline and scoped context window for chatID + viewRoleID.
// viewRoleID == "" returns the Orchestrator / unified view; a role ID returns that worker's
// isolated context and tool events.
func (s *Service) Timeline(chatID, viewRoleID string) TimelineSnapshot {
	s.mu.RLock()
	if chatID == "" {
		chatID = s.activeChatID
	}
	rt := s.runtime
	app := s.app
	liveItems := append([]TimelineItem(nil), s.timelines[chatID]...)
	running := len(s.activeRuns[chatID]) > 0
	s.mu.RUnlock()

	var items []TimelineItem
	if viewRoleID == "" {
		if len(liveItems) == 0 && rt != nil && chatID != "" {
			items = s.convertHistoryTurns(chatID, rt.History(chatID))
		} else {
			items = liveItems
		}
	} else {
		// Isolated role view: read directly from worker session memory when available,
		// falling back to live/persisted items tagged for this role.
		if app != nil {
			if ws, ok := app.Workspaces.Get(chatID); ok {
				for _, t := range ws.Manager().CatalogSnapshot().Teams {
					if w, found := ws.Manager().WorkerFor(t.ID, viewRoleID); found && w.Session != nil && w.Session.Context != nil {
						toolNames := map[string]string{}
						for i, m := range w.Session.Context.Messages() {
							if m.Role == llm.RoleSystem {
								continue
							}
							for _, tc := range m.ToolCalls {
								toolNames[tc.ID] = tc.Function.Name
							}
							if m.Role == llm.RoleTool {
								tname := toolNames[m.ToolCallID]
								if tname == "" {
									tname = "tool"
								}
								items = append(items, TimelineItem{
									ID:       fmt.Sprintf("wmsg_%s_%d", viewRoleID, i),
									ChatID:   chatID,
									RoleID:   viewRoleID,
									Speaker:  w.Name,
									Kind:     "tool",
									ToolName: tname,
									Text:     redact.Redact(m.Content),
								})
								continue
							}
							kind := "assistant"
							speaker := w.Name
							if m.Role == llm.RoleUser {
								kind = "user"
								speaker = "orchestrator → " + w.Name
							}
							if strings.TrimSpace(m.Content) != "" {
								items = append(items, TimelineItem{
									ID:      fmt.Sprintf("wmsg_%s_%d", viewRoleID, i),
									ChatID:  chatID,
									RoleID:  viewRoleID,
									Speaker: speaker,
									Kind:    kind,
									Text:    redact.Redact(m.Content),
								})
							}
						}
					}
				}
			}
		}
		if len(items) == 0 {
			source := liveItems
			if len(source) == 0 && rt != nil && chatID != "" {
				source = s.convertHistoryTurns(chatID, rt.History(chatID))
			}
			for _, it := range source {
				if it.RoleID == viewRoleID {
					items = append(items, it)
				}
			}
		}
	}

	if items == nil {
		items = []TimelineItem{}
	}

	return TimelineSnapshot{
		ChatID:     chatID,
		ViewRoleID: viewRoleID,
		Items:      items,
		Context:    s.contextBreakdown(rt, chatID, viewRoleID),
		Running:    running,
	}
}

func (s *Service) contextBreakdown(rt Runtime, chatID, viewRoleID string) ContextBreakdown {
	if rt == nil {
		capTok := tui.TokenCapacity()
		return ContextBreakdown{
			Capacity:     capTok,
			Remaining:    capTok,
			WatermarkPct: agentctx.DefaultWatermarkRatio * 100.0,
		}
	}
	snap := rt.ContextFor(chatID, viewRoleID)
	bd := snap.Breakdown
	capTok := bd.Capacity
	if capTok <= 0 {
		capTok = tui.TokenCapacity()
	}
	pct := 0.0
	if capTok > 0 {
		pct = (float64(bd.Used) / float64(capTok)) * 100.0
	}
	return ContextBreakdown{
		Capacity:     capTok,
		Used:         bd.Used,
		Remaining:    bd.Remaining,
		Percent:      pct,
		WatermarkPct: agentctx.DefaultWatermarkRatio * 100.0,
		System:       bd.System,
		ToolDefs:     bd.ToolDefs,
		Rules:        bd.Rules,
		Conversation: bd.Conversation,
		CostUSD:      bd.CostUSD,
		CostINR:      bd.CostUSD * budget.USDToINRRate,
		HasPrice:     bd.HasPrice,
	}
}

func isOrchestratorCommand(input string) bool {
	lower := strings.ToLower(strings.TrimSpace(input))
	if strings.HasPrefix(lower, "/") || strings.HasPrefix(lower, "*") {
		return true
	}
	for _, prefix := range []string{"steer ", "tell ", "create team ", "team "} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

func (s *Service) recordInlineDirective(rt Runtime, chatID, input string) {
	trimmed := strings.TrimSpace(input)
	lower := strings.ToLower(trimmed)
	var rest string
	switch {
	case strings.HasPrefix(lower, "steer "):
		rest = strings.TrimSpace(trimmed[len("steer "):])
	case strings.HasPrefix(lower, "tell "):
		rest = strings.TrimSpace(trimmed[len("tell "):])
	default:
		return
	}
	fields := strings.SplitN(rest, " ", 2)
	if len(fields) < 2 {
		return
	}
	teamQuery := strings.ToLower(strings.TrimSpace(fields[0]))
	directive := strings.TrimSpace(fields[1])
	if strings.HasPrefix(strings.ToLower(directive), "to ") {
		directive = strings.TrimSpace(directive[3:])
	}
	if directive == "" {
		return
	}
	teamID := ""
	if rt != nil {
		for _, t := range rt.Catalog(chatID) {
			if strings.EqualFold(t.ID, teamQuery) || strings.EqualFold(t.Name, teamQuery) {
				teamID = t.ID
				break
			}
		}
	}
	if teamID == "" {
		return
	}
	s.mu.Lock()
	if s.directives[chatID] == nil {
		s.directives[chatID] = make(map[string][]string)
	}
	s.directives[chatID][teamID] = append(s.directives[chatID][teamID], directive)
	s.mu.Unlock()
}

func isLiveSteerInput(input string) bool {
	lower := strings.ToLower(strings.TrimSpace(input))
	return strings.HasPrefix(lower, "steer ") || strings.HasPrefix(lower, "tell ")
}

// SendMessage dispatches user input to Mobius's orchestrator (or a directly targeted role).
// While a role is actively working in chatID, new messages are paused in a per-chat FIFO queue
// until the active run completes, whereas explicit `steer`/`tell` directives bypass the queue
// to guide the running worker without cancelling it.
func (s *Service) SendMessage(_ context.Context, req SendMessageRequest) error {
	input := strings.TrimSpace(req.Input)
	if input == "" {
		return fmt.Errorf("message cannot be empty")
	}

	s.mu.RLock()
	chatID := strings.TrimSpace(req.ChatID)
	if chatID == "" {
		chatID = s.activeChatID
	}
	rt := s.runtime
	s.mu.RUnlock()

	// Ensure timeline starts with persisted history before appending live turns.
	s.hydrateTimelineIfEmpty(rt, chatID)

	// If this is the very first message of an empty conversation, pin it permanently
	// to the currently active workspace folder.
	s.mu.Lock()
	if len(s.timelines[chatID]) == 0 {
		if s.projects.ChatProjects == nil {
			s.projects.ChatProjects = map[string]string{}
		}
		if s.projects.ChatProjects[chatID] == "" {
			s.projects.ChatProjects[chatID] = s.workDir
		}
		_ = saveProjectState(s.projectsPath, s.projects)
	}
	s.mu.Unlock()

	dispatchInput := input
	if target := strings.TrimSpace(req.TargetRoleID); target != "" && !isOrchestratorCommand(input) {
		roleName := s.roleDisplayName(target)
		dispatchInput = fmt.Sprintf("*%s %s", roleName, input)
	}
	wireInput := dispatchInput
	if !isOrchestratorCommand(input) {
		if rulesPrefix := s.enabledRulesContext(); rulesPrefix != "" {
			wireInput = rulesPrefix + dispatchInput
		}
	}

	s.recordInlineDirective(rt, chatID, dispatchInput)

	userItem := TimelineItem{
		ID:        id.NewID("msg"),
		ChatID:    chatID,
		RoleID:    req.TargetRoleID,
		Speaker:   "you",
		Kind:      "user",
		Text:      redact.Redact(dispatchInput),
		Timestamp: time.Now().UTC(),
	}
	s.appendTimelineItem(chatID, userItem)

	if rt == nil {
		errItem := TimelineItem{
			ID:        id.NewID("msg"),
			ChatID:    chatID,
			Speaker:   "mobius",
			Kind:      "error",
			Text:      "No LLM provider key is active yet. Open Settings → Models & APIs (or export ANTHROPIC_API_KEY / OPENAI_API_KEY / GEMINI_API_KEY) to run live agents.",
			Timestamp: time.Now().UTC(),
		}
		s.appendTimelineItem(chatID, errItem)
		return nil
	}

	s.mu.Lock()
	if !isLiveSteerInput(input) && len(s.activeRuns[chatID]) > 0 {
		s.pendingMsgs[chatID] = append(s.pendingMsgs[chatID], pendingDispatch{
			rt:        rt,
			wireInput: wireInput,
		})
		s.mu.Unlock()
		s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
		return nil
	}

	runID := id.NewID("run")
	runCtx, cancel := context.WithCancel(context.Background())

	if s.activeRuns[chatID] == nil {
		s.activeRuns[chatID] = make(map[string]context.CancelFunc)
	}
	s.activeRuns[chatID][runID] = cancel
	needSub := s.chatSubs[chatID] == nil
	s.mu.Unlock()

	if needSub {
		unsub := rt.Subscribe(chatID, func(ev tui.LiveEvent) {
			s.forwardLiveEvent(chatID, ev)
		})
		s.mu.Lock()
		if s.chatSubs[chatID] == nil {
			s.chatSubs[chatID] = unsub
		} else {
			unsub()
		}
		s.mu.Unlock()
	}

	// Notify UI immediately so Sidebar & Kanban reflect active execution without delay.
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})

	go s.executeDispatch(rt, runCtx, cancel, chatID, runID, wireInput)
	return nil
}

func (s *Service) finishRun(rt Runtime, chatID, runID string, cancel context.CancelFunc) {
	var (
		unsub       context.CancelFunc
		nextItem    *pendingDispatch
		nextRunID   string
		nextCtx     context.Context
		nextCancel  context.CancelFunc
		needNextSub bool
	)

	s.mu.Lock()
	if runs := s.activeRuns[chatID]; runs != nil {
		delete(runs, runID)
		if len(runs) == 0 {
			delete(s.activeRuns, chatID)
		}
	}
	if len(s.activeRuns[chatID]) == 0 {
		if queue := s.pendingMsgs[chatID]; len(queue) > 0 {
			item := queue[0]
			if len(queue) == 1 {
				delete(s.pendingMsgs, chatID)
			} else {
				s.pendingMsgs[chatID] = queue[1:]
			}
			nextItem = &item
			nextRunID = id.NewID("run")
			nextCtx, nextCancel = context.WithCancel(context.Background())
			s.activeRuns[chatID] = map[string]context.CancelFunc{nextRunID: nextCancel}
			needNextSub = s.chatSubs[chatID] == nil
		} else {
			unsub = s.chatSubs[chatID]
			delete(s.chatSubs, chatID)
		}
	}
	s.mu.Unlock()

	cancel()
	if unsub != nil {
		unsub()
	}

	bd := s.contextBreakdown(rt, chatID, "")
	s.emit(WorkbenchEvent{Type: "context_updated", ChatID: chatID, Context: &bd})
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})

	if nextItem != nil {
		if needNextSub {
			sub := nextItem.rt.Subscribe(chatID, func(ev tui.LiveEvent) {
				s.forwardLiveEvent(chatID, ev)
			})
			s.mu.Lock()
			if s.chatSubs[chatID] == nil {
				s.chatSubs[chatID] = sub
			} else {
				sub()
			}
			s.mu.Unlock()
		}
		go s.executeDispatch(nextItem.rt, nextCtx, nextCancel, chatID, nextRunID, nextItem.wireInput)
	}
}

func (s *Service) executeDispatch(rt Runtime, runCtx context.Context, cancel context.CancelFunc, chatID, runID, input string) {
	defer s.finishRun(rt, chatID, runID, cancel)

	rt.Remember(chatID, "user", "user", input)

	handle, err := rt.Dispatch(runCtx, chatID, input, runID)
	if err != nil {
		s.appendTimelineItem(chatID, TimelineItem{
			ID:        id.NewID("err"),
			ChatID:    chatID,
			Speaker:   "orchestrator",
			Kind:      "error",
			Text:      redact.Redact(err.Error()),
			Timestamp: time.Now().UTC(),
		})
		return
	}

	// Emit workspace_updated right after Dispatch returns so auto-named threads appear immediately.
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})

	if len(handle.Trace) > 0 {
		s.appendTimelineItem(chatID, TimelineItem{
			ID:        id.NewID("rte"),
			ChatID:    chatID,
			RoleID:    handle.RoleID,
			Speaker:   "orchestrator",
			Kind:      "routing",
			Text:      strings.Join(handle.Trace, " · "),
			Timestamp: time.Now().UTC(),
		})
	}

	if handle.RoleID != "" && handle.Done != nil {
		s.setWorkerState(chatID, handle.RoleID, "running", "Executing task")
	}

	// Suppress boilerplate "Delegated to ..." assistant message when an async worker is running;
	// keep immediate replies (direct answers, slash commands, queued follow-up confirmations).
	if handle.Reply != "" && handle.Done == nil {
		speaker := "orchestrator"
		if handle.RoleID != "" {
			speaker = s.roleDisplayName(handle.RoleID)
		}
		rt.Remember(chatID, "assistant", speaker, handle.Reply)
		s.appendTimelineItem(chatID, TimelineItem{
			ID:        id.NewID("msg"),
			ChatID:    chatID,
			RoleID:    handle.RoleID,
			Speaker:   speaker,
			Kind:      "assistant",
			Text:      redact.Redact(handle.Reply),
			Timestamp: time.Now().UTC(),
		})
	}

	if handle.Done == nil {
		return
	}

	select {
	case <-runCtx.Done():
		if handle.RoleID != "" {
			s.setWorkerState(chatID, handle.RoleID, "idle", "Cancelled")
		}
		s.appendTimelineItem(chatID, TimelineItem{
			ID:        id.NewID("err"),
			ChatID:    chatID,
			RoleID:    handle.RoleID,
			Speaker:   "mobius",
			Kind:      "error",
			Text:      "Run cancelled.",
			Timestamp: time.Now().UTC(),
		})
	case res := <-handle.Done:
		if res.Err != nil {
			if handle.RoleID != "" {
				s.setWorkerState(chatID, handle.RoleID, "error", "Error")
			}
			s.appendTimelineItem(chatID, TimelineItem{
				ID:        id.NewID("err"),
				ChatID:    chatID,
				RoleID:    handle.RoleID,
				Speaker:   s.roleDisplayName(handle.RoleID),
				Kind:      "error",
				Text:      redact.Redact(res.Err.Error()),
				Timestamp: time.Now().UTC(),
			})
			return
		}
		if handle.RoleID != "" {
			s.setWorkerState(chatID, handle.RoleID, "done", "Done")
		}
		if res.Reply != "" {
			speaker := s.roleDisplayName(handle.RoleID)
			cleanReply := redact.Redact(res.Reply)
			s.dropDuplicateTrailingThought(chatID, handle.RoleID, cleanReply)
			rt.Remember(chatID, "assistant", speaker, res.Reply)
			s.appendTimelineItem(chatID, TimelineItem{
				ID:        id.NewID("msg"),
				ChatID:    chatID,
				RoleID:    handle.RoleID,
				Speaker:   speaker,
				Kind:      "assistant",
				Text:      cleanReply,
				Timestamp: time.Now().UTC(),
			})
		}
	}
}

// dropDuplicateTrailingThought removes an identical thought emitted right before the final reply.
func (s *Service) dropDuplicateTrailingThought(chatID, roleID, reply string) {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.timelines[chatID]
	if len(list) == 0 {
		return
	}
	last := list[len(list)-1]
	if last.Kind == "thought" && last.RoleID == roleID && strings.TrimSpace(last.Text) == trimmed {
		s.timelines[chatID] = list[:len(list)-1]
	}
}

func (s *Service) forwardLiveEvent(chatID string, ev tui.LiveEvent) {
	src := ev.Source()
	roleID := src.RoleID
	speaker := src.Name
	if speaker == "" {
		speaker = "orchestrator"
	}

	switch e := ev.(type) {
	case tui.AgentToolEvent:
		if roleID != "" {
			s.setWorkerState(chatID, roleID, "running", e.Name)
		}
		s.appendTimelineItem(chatID, TimelineItem{
			ID:        id.NewID("tool"),
			ChatID:    chatID,
			RoleID:    roleID,
			Speaker:   speaker,
			Kind:      "tool",
			ToolName:  e.Name,
			ToolArgs:  redact.Redact(e.Args),
			Text:      redact.Redact(e.Args),
			Timestamp: time.Now().UTC(),
		})
	case tui.AgentSensorEvent:
		s.appendTimelineItem(chatID, TimelineItem{
			ID:        id.NewID("sns"),
			ChatID:    chatID,
			RoleID:    roleID,
			Speaker:   speaker,
			Kind:      "sensor",
			Text:      redact.Redact(e.Text),
			Timestamp: time.Now().UTC(),
		})
	case tui.AgentStepEvent:
		if strings.TrimSpace(e.Text) != "" {
			s.appendTimelineItem(chatID, TimelineItem{
				ID:        id.NewID("stp"),
				ChatID:    chatID,
				RoleID:    roleID,
				Speaker:   speaker,
				Kind:      "routing",
				Text:      redact.Redact(e.Text),
				Timestamp: time.Now().UTC(),
			})
		}
	case tui.AgentThoughtEvent:
		if strings.TrimSpace(e.Text) != "" {
			s.appendTimelineItem(chatID, TimelineItem{
				ID:        id.NewID("thk"),
				ChatID:    chatID,
				RoleID:    roleID,
				Speaker:   speaker,
				Kind:      "thought",
				Text:      redact.Redact(e.Text),
				Timestamp: time.Now().UTC(),
			})
		}
	case tui.WorkerStateEvent:
		s.setWorkerState(chatID, roleID, e.State.String(), "")
	case tui.StreamDeltaEvent:
		if e.TextDelta != "" {
			s.emit(WorkbenchEvent{
				Type:   "stream_delta",
				ChatID: chatID,
				RoleID: roleID,
				Delta:  redact.Redact(e.TextDelta),
			})
		}
	case tui.BudgetEvent:
		rt := s.getRuntime()
		bd := s.contextBreakdown(rt, chatID, roleID)
		s.emit(WorkbenchEvent{
			Type:    "context_updated",
			ChatID:  chatID,
			RoleID:  roleID,
			Context: &bd,
		})
	}
}

func (s *Service) setWorkerState(chatID, roleID, state, activity string) {
	if roleID == "" {
		return
	}
	s.mu.Lock()
	if s.workerStates[chatID] == nil {
		s.workerStates[chatID] = make(map[string]roleLiveStatus)
	}
	cur := s.workerStates[chatID][roleID]
	cur.state = state
	if activity != "" {
		cur.activity = activity
	}
	s.workerStates[chatID][roleID] = cur
	s.mu.Unlock()

	s.emit(WorkbenchEvent{
		Type:     "worker_state",
		ChatID:   chatID,
		RoleID:   roleID,
		State:    state,
		Activity: cur.activity,
	})
}

func (s *Service) hydrateTimelineIfEmpty(rt Runtime, chatID string) {
	if rt == nil || chatID == "" {
		return
	}
	s.mu.RLock()
	hasLive := len(s.timelines[chatID]) > 0
	s.mu.RUnlock()
	if hasLive {
		return
	}
	converted := s.convertHistoryTurns(chatID, rt.History(chatID))
	if len(converted) == 0 {
		return
	}
	s.mu.Lock()
	if len(s.timelines[chatID]) == 0 {
		s.timelines[chatID] = converted
	}
	s.mu.Unlock()
}

func (s *Service) appendTimelineItem(chatID string, item TimelineItem) {
	s.mu.Lock()
	s.timelines[chatID] = append(s.timelines[chatID], item)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{
		Type:   "timeline_item",
		ChatID: chatID,
		RoleID: item.RoleID,
		Item:   &item,
	})
}

func (s *Service) roleDisplayName(roleID string) string {
	if roleID == "" {
		return "orchestrator"
	}
	if s.roleStore != nil {
		if r, ok := s.roleStore.Role(roleID); ok && r.Name != "" {
			return r.Name
		}
	}
	return roleID
}

// CancelRun stops all in-flight runs in chatID and clears queued dispatches.
func (s *Service) CancelRun(chatID string) error {
	s.mu.Lock()
	if chatID == "" {
		chatID = s.activeChatID
	}
	delete(s.pendingMsgs, chatID)
	runs := s.activeRuns[chatID]
	if len(runs) == 0 {
		s.mu.Unlock()
		return fmt.Errorf("no active run in chat %q", chatID)
	}
	cancels := make([]context.CancelFunc, 0, len(runs))
	for _, fn := range runs {
		cancels = append(cancels, fn)
	}
	s.mu.Unlock()

	for _, fn := range cancels {
		fn()
	}
	return nil
}

// SteerTeam records and dispatches a Mobius standing directive (`steer <team> <directive>`)
// directly to the orchestrator without cancelling running workers or polluting chat history.
func (s *Service) SteerTeam(ctx context.Context, req SteerTeamRequest) error {
	teamID := strings.TrimSpace(req.TeamID)
	directive := strings.TrimSpace(req.Directive)
	if teamID == "" || directive == "" {
		return fmt.Errorf("team_id and directive are required")
	}
	s.mu.Lock()
	chatID := strings.TrimSpace(req.ChatID)
	if chatID == "" {
		chatID = s.activeChatID
	}
	rt := s.runtime
	if s.directives[chatID] == nil {
		s.directives[chatID] = make(map[string][]string)
	}
	s.directives[chatID][teamID] = append(s.directives[chatID][teamID], directive)
	s.mu.Unlock()

	if rt != nil {
		if _, err := rt.Dispatch(ctx, chatID, fmt.Sprintf("steer %s %s", teamID, directive), id.NewID("steer")); err != nil {
			return err
		}
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
	return nil
}

// NewChat creates a fresh Mobius chat session in the active project folder.
func (s *Service) NewChat(ctx context.Context) (ChatItem, error) {
	s.mu.RLock()
	wd := s.workDir
	s.mu.RUnlock()
	return s.NewChatInProject(ctx, wd)
}

// NewChatInProject switches to projectDir (if provided) and activates a clean draft chat scoped to that folder.
// Empty drafts are reused rather than duplicated or saved until the user sends a message.
func (s *Service) NewChatInProject(ctx context.Context, projectDir string) (ChatItem, error) {
	if strings.TrimSpace(projectDir) != "" {
		resolved, err := s.setWorkDirInternal(projectDir, false)
		if err != nil {
			return ChatItem{}, err
		}
		projectDir = resolved
	}
	rt := s.getRuntime()
	if rt == nil {
		return ChatItem{}, fmt.Errorf("runtime not initialized (configure an API key first)")
	}

	s.mu.RLock()
	curID := s.activeChatID
	curRunning := len(s.activeRuns[curID]) > 0
	if projectDir == "" {
		projectDir = s.workDir
	}
	s.mu.RUnlock()

	// If the currently active chat is already an empty draft, reuse it cleanly instead of creating duplicates.
	if curID != "" && !curRunning && s.isChatEmpty(rt, curID) {
		s.mu.Lock()
		if s.projects.ChatProjects == nil {
			s.projects.ChatProjects = map[string]string{}
		}
		s.projects.ChatProjects[curID] = projectDir
		s.mu.Unlock()
		s.pruneEmptyChats(ctx, rt, curID)
		s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: curID})
		return ChatItem{ID: curID, Name: "New Chat", Active: true, WorkDir: projectDir, UpdatedAt: time.Now().UTC()}, nil
	}

	c, err := rt.NewChat(ctx)
	if err != nil {
		return ChatItem{}, err
	}
	s.mu.Lock()
	s.activeChatID = c.ID
	if s.projects.ChatProjects == nil {
		s.projects.ChatProjects = map[string]string{}
	}
	s.projects.ChatProjects[c.ID] = projectDir
	s.mu.Unlock()
	s.pruneEmptyChats(ctx, rt, c.ID)
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: c.ID})
	return ChatItem{ID: c.ID, Name: c.Name, Active: true, WorkDir: projectDir, UpdatedAt: time.Now().UTC()}, nil
}

// SwitchChat activates chatID, discards any abandoned empty draft chat, and aligns the workspace folder.
func (s *Service) SwitchChat(chatID string) error {
	rt := s.getRuntime()
	if rt == nil {
		return nil
	}
	s.mu.RLock()
	prevChatID := s.activeChatID
	s.mu.RUnlock()

	if err := rt.SwitchChat(chatID); err != nil {
		return err
	}
	s.mu.Lock()
	s.activeChatID = chatID
	chatDir := s.projects.ChatProjects[chatID]
	if chatDir == "" {
		chatDir = s.bootWorkDir
	}
	curDir := s.workDir
	s.mu.Unlock()

	// Discard any abandoned empty draft chat left behind when switching away.
	if prevChatID != "" && prevChatID != chatID {
		s.pruneEmptyChats(context.Background(), rt, chatID)
	}

	if chatDir != "" && chatDir != curDir {
		if info, err := os.Stat(chatDir); err == nil && info.IsDir() {
			_, _ = s.setWorkDirInternal(chatDir, false)
			return nil
		}
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
	return nil
}

// pruneEmptyChats deletes any abandoned 0-message, non-running chats other than keepChatID
// so empty "New Chat" drafts are never saved or accumulated in history.
func (s *Service) pruneEmptyChats(ctx context.Context, rt Runtime, keepChatID string) {
	if rt == nil {
		return
	}
	list := rt.ListChats()
	if len(list) <= 1 {
		return
	}
	var toDelete []string
	for _, c := range list {
		if c.ID == keepChatID {
			continue
		}
		s.mu.RLock()
		running := len(s.activeRuns[c.ID]) > 0
		s.mu.RUnlock()
		if running {
			continue
		}
		if s.isChatEmpty(rt, c.ID) {
			toDelete = append(toDelete, c.ID)
		}
	}
	if len(toDelete) == 0 {
		return
	}

	changed := false
	remaining := len(list)
	for _, cid := range toDelete {
		if remaining <= 1 {
			break
		}
		if _, err := rt.DeleteChat(ctx, cid); err == nil {
			remaining--
			s.mu.Lock()
			delete(s.timelines, cid)
			delete(s.workerStates, cid)
			delete(s.directives, cid)
			if _, ok := s.projects.ChatProjects[cid]; ok {
				delete(s.projects.ChatProjects, cid)
				changed = true
			}
			s.mu.Unlock()
		}
	}
	if keepChatID != "" {
		_ = rt.SwitchChat(keepChatID)
	}
	if changed {
		s.mu.Lock()
		_ = saveProjectState(s.projectsPath, s.projects)
		s.mu.Unlock()
	}
}

// DeleteChat deletes chatID and activates the next available chat.
func (s *Service) DeleteChat(ctx context.Context, chatID string) (ChatItem, error) {
	rt := s.getRuntime()
	if rt == nil {
		return ChatItem{}, fmt.Errorf("runtime not initialized")
	}
	_ = s.CancelRun(chatID)
	next, err := rt.DeleteChat(ctx, chatID)
	if err != nil {
		return ChatItem{}, err
	}
	s.mu.Lock()
	delete(s.timelines, chatID)
	delete(s.workerStates, chatID)
	delete(s.directives, chatID)
	delete(s.projects.ChatProjects, chatID)
	_ = saveProjectState(s.projectsPath, s.projects)
	s.activeChatID = next.ID
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: next.ID})
	return ChatItem{ID: next.ID, Name: next.Name, Active: true}, nil
}

// SetWorkDir switches Mobius's active working directory for tools, sensors, and git,
// registers it in Projects, and aligns the active conversation to that workspace.
func (s *Service) SetWorkDir(dir string) (string, error) {
	return s.setWorkDirInternal(dir, true)
}

func (s *Service) isChatEmpty(rt Runtime, chatID string) bool {
	if chatID == "" {
		return true
	}
	s.mu.RLock()
	hasLive := len(s.timelines[chatID]) > 0
	s.mu.RUnlock()
	if hasLive {
		return false
	}
	if rt != nil && len(rt.History(chatID)) > 0 {
		return false
	}
	return true
}

func (s *Service) setWorkDirInternal(dir string, alignChat bool) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("directory path is required")
	}
	if strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[2:])
		}
	}
	s.mu.RLock()
	rt := s.runtime
	app := s.app
	s.mu.RUnlock()

	var resolved string
	if rt != nil {
		var err error
		resolved, err = rt.SetWorkDir(dir)
		if err != nil {
			return "", err
		}
	} else {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("%s is not a directory", dir)
		}
		resolved = abs
	}

	// Re-attach post-edit verification sensors on worker agents for the new workspace.
	if app != nil && app.Workspaces != nil {
		s.syncLiveWorkspaceSensors(resolved)
	}

	s.mu.Lock()
	s.workDir = resolved
	s.dataDir = filepath.Join(resolved, ".mobius")
	projChanged := false
	if _, added := ensureProjectInState(&s.projects, resolved); added {
		projChanged = true
	}
	activeChatID := s.activeChatID
	activeOwner := s.projects.ChatProjects[activeChatID]
	if activeOwner == "" {
		activeOwner = s.bootWorkDir
	}
	if projChanged {
		_ = saveProjectState(s.projectsPath, s.projects)
	}
	s.mu.Unlock()

	if alignChat && rt != nil {
		if s.isChatEmpty(rt, activeChatID) {
			// Empty "New Chat" follows the newly selected workspace cleanly.
			s.mu.Lock()
			if s.projects.ChatProjects == nil {
				s.projects.ChatProjects = map[string]string{}
			}
			s.projects.ChatProjects[activeChatID] = resolved
			_ = saveProjectState(s.projectsPath, s.projects)
			s.mu.Unlock()
		} else if activeOwner != resolved {
			// Active chat belongs to a different project: activate newest chat in `resolved`,
			// or open a fresh empty chat scoped to `resolved`.
			list := rt.ListChats()
			targetChatID := ""
			s.mu.RLock()
			for i := len(list) - 1; i >= 0; i-- {
				owner := s.projects.ChatProjects[list[i].ID]
				if owner == "" {
					owner = s.bootWorkDir
				}
				if owner == resolved {
					targetChatID = list[i].ID
					break
				}
			}
			s.mu.RUnlock()

			if targetChatID != "" {
				if err := rt.SwitchChat(targetChatID); err == nil {
					s.mu.Lock()
					s.activeChatID = targetChatID
					s.mu.Unlock()
				}
			} else if created, err := rt.NewChat(context.Background()); err == nil {
				s.mu.Lock()
				s.activeChatID = created.ID
				if s.projects.ChatProjects == nil {
					s.projects.ChatProjects = map[string]string{}
				}
				s.projects.ChatProjects[created.ID] = resolved
				_ = saveProjectState(s.projectsPath, s.projects)
				s.mu.Unlock()
			}
		}
	}

	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return resolved, nil
}

// AddProject registers a workspace folder in the sidebar Projects tree without forcing a chat switch.
func (s *Service) AddProject(dir string) (ProjectFolder, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ProjectFolder{}, fmt.Errorf("directory path is required")
	}
	if strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[2:])
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ProjectFolder{}, err
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return ProjectFolder{}, fmt.Errorf("%s is not a directory", dir)
	}
	s.mu.Lock()
	pf, _ := ensureProjectInState(&s.projects, abs)
	_ = saveProjectState(s.projectsPath, s.projects)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return pf, nil
}

// RemoveProject removes a folder from the Projects tree (does not delete files on disk).
func (s *Service) RemoveProject(dir string) error {
	clean := filepath.Clean(strings.TrimSpace(dir))
	s.mu.Lock()
	filtered := make([]ProjectFolder, 0, len(s.projects.Projects))
	for _, p := range s.projects.Projects {
		if p.Path != clean {
			filtered = append(filtered, p)
		}
	}
	s.projects.Projects = filtered
	_ = saveProjectState(s.projectsPath, s.projects)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// ReadFile safely reads a workspace-relative file strictly confined to the active workDir.
func (s *Service) ReadFile(relPath string) (string, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return ReadWorkspaceFile(workDir, relPath)
}

// WriteFile safely saves a workspace-relative file inside the active workDir and emits a workspace update.
func (s *Service) WriteFile(relPath, content string) error {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	if err := WriteWorkspaceFile(workDir, relPath, content); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// SearchFiles runs a safe workspace-confined text or regex search across the active workDir.
func (s *Service) SearchFiles(query string, caseSensitive, useRegex bool, limit int) ([]SearchMatch, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return SearchWorkspaceFiles(workDir, query, caseSensitive, useRegex, limit)
}

func (s *Service) activeWorkDir() string {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			return wd
		}
	}
	return workDir
}

// CreateDir creates a directory inside the active workspace and emits a workspace update.
func (s *Service) CreateDir(relPath string) error {
	if err := CreateWorkspaceDir(s.activeWorkDir(), relPath); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// RenamePath renames a file or folder inside the active workspace and emits a workspace update.
func (s *Service) RenamePath(oldRel, newRel string) error {
	if err := RenameWorkspacePath(s.activeWorkDir(), oldRel, newRel); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// DeletePath deletes a file or folder inside the active workspace and emits a workspace update.
func (s *Service) DeletePath(relPath string) error {
	if err := DeleteWorkspacePath(s.activeWorkDir(), relPath); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// GitStage stages a workspace-relative file (or all files when relPath is empty).
func (s *Service) GitStage(relPath string) error {
	if err := StageGitFile(s.activeWorkDir(), relPath); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// GitUnstage unstages a workspace-relative file (or all staged files when relPath is empty).
func (s *Service) GitUnstage(relPath string) error {
	if err := UnstageGitFile(s.activeWorkDir(), relPath); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// GitDiscard discards unstaged changes on a workspace-relative file.
func (s *Service) GitDiscard(relPath string) error {
	if err := DiscardGitFile(s.activeWorkDir(), relPath); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// ListDir returns the VS Code-style sorted entries inside relPath (empty = workspace root).
func (s *Service) ListDir(relPath string) ([]DirEntry, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return ListWorkspaceDir(workDir, relPath)
}

// ListTerminals returns all live PTY terminal sessions.
func (s *Service) ListTerminals() []TerminalSession {
	return s.terminals.List()
}

// CreateTerminal spawns a new interactive PTY shell in the active workspace directory.
func (s *Service) CreateTerminal(cols, rows int) (TerminalSession, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return s.terminals.Create(
		workDir,
		cols,
		rows,
		func(termID, data string) {
			s.emit(WorkbenchEvent{
				Type:   "terminal_output",
				TermID: termID,
				Data:   data,
			})
		},
		func(termID string, exitCode int) {
			s.emit(WorkbenchEvent{
				Type:     "terminal_exit",
				TermID:   termID,
				ExitCode: exitCode,
			})
		},
	)
}

// WriteTerminal sends raw keystrokes/data to a live PTY terminal.
func (s *Service) WriteTerminal(termID, data string) error {
	return s.terminals.Write(termID, data)
}

// ResizeTerminal updates a PTY terminal's column and row dimensions.
func (s *Service) ResizeTerminal(termID string, cols, rows int) error {
	return s.terminals.Resize(termID, cols, rows)
}

// TerminalBuffer returns recent buffered output for restoring a terminal tab.
func (s *Service) TerminalBuffer(termID string) string {
	return s.terminals.Scrollback(termID)
}

// CloseTerminal terminates and removes a PTY terminal session.
func (s *Service) CloseTerminal(termID string) error {
	return s.terminals.Close(termID)
}

// RunCommand executes a shell command inside the active workspace for the right-side Terminal pane.
func (s *Service) RunCommand(ctx context.Context, command string) (TerminalResult, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	res, err := RunWorkspaceCommand(ctx, workDir, command)
	if err == nil {
		s.emit(WorkbenchEvent{Type: "workspace_updated"})
	}
	return res, err
}

// ListAutomations returns all configured Mobius automations and their run history.
func (s *Service) ListAutomations() []Automation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Automation, len(s.automations))
	for i, a := range s.automations {
		a.Runs = append([]AutomationRun(nil), a.Runs...)
		out[i] = a
	}
	return out
}

// SaveAutomation creates or updates a reusable automation.
func (s *Service) SaveAutomation(in AutomationInput) (Automation, error) {
	name := strings.TrimSpace(in.Name)
	prompt := strings.TrimSpace(in.Prompt)
	if name == "" || prompt == "" {
		return Automation{}, fmt.Errorf("name and prompt are required")
	}
	schedule := strings.ToLower(strings.TrimSpace(in.Schedule))
	if schedule == "" {
		schedule = "manual"
	}

	s.mu.Lock()
	workDir := strings.TrimSpace(in.WorkDir)
	if workDir == "" {
		workDir = s.workDir
	}
	var saved Automation
	updated := false
	if strings.TrimSpace(in.ID) != "" {
		for i := range s.automations {
			if s.automations[i].ID == in.ID {
				s.automations[i].Name = name
				s.automations[i].Prompt = prompt
				s.automations[i].WorkDir = workDir
				s.automations[i].RoleID = strings.TrimSpace(in.RoleID)
				s.automations[i].Schedule = schedule
				s.automations[i].Enabled = in.Enabled
				saved = s.automations[i]
				updated = true
				break
			}
		}
	}
	if !updated {
		saved = Automation{
			ID:        id.NewID("auto"),
			Name:      name,
			Prompt:    prompt,
			WorkDir:   workDir,
			RoleID:    strings.TrimSpace(in.RoleID),
			Schedule:  schedule,
			Enabled:   in.Enabled,
			CreatedAt: time.Now().UTC(),
			Runs:      []AutomationRun{},
		}
		s.automations = append([]Automation{saved}, s.automations...)
	}
	_ = saveAutomationsFile(s.automationsPath, s.automations)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return saved, nil
}

// DeleteAutomation removes an automation by ID.
func (s *Service) DeleteAutomation(autoID string) error {
	s.mu.Lock()
	next := make([]Automation, 0, len(s.automations))
	for _, a := range s.automations {
		if a.ID != autoID {
			next = append(next, a)
		}
	}
	s.automations = next
	_ = saveAutomationsFile(s.automationsPath, s.automations)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// RunAutomation executes an automation in its target project folder and returns the spawned chat ID.
func (s *Service) RunAutomation(ctx context.Context, autoID string) (string, error) {
	s.mu.RLock()
	var target *Automation
	for i := range s.automations {
		if s.automations[i].ID == autoID {
			cp := s.automations[i]
			target = &cp
			break
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return "", fmt.Errorf("automation %q not found", autoID)
	}

	now := time.Now().UTC()
	chat, err := s.NewChatInProject(ctx, target.WorkDir)
	if err != nil {
		s.recordAutomationRun(autoID, AutomationRun{
			ID:        id.NewID("arun"),
			StartedAt: now,
			Status:    "error",
			Error:     err.Error(),
		})
		return "", err
	}

	err = s.SendMessage(ctx, SendMessageRequest{
		ChatID:       chat.ID,
		Input:        target.Prompt,
		TargetRoleID: target.RoleID,
	})
	run := AutomationRun{
		ID:        id.NewID("arun"),
		ChatID:    chat.ID,
		StartedAt: now,
		Status:    "dispatched",
	}
	if err != nil {
		run.Status = "error"
		run.Error = err.Error()
	}
	s.recordAutomationRun(autoID, run)
	return chat.ID, err
}

func (s *Service) recordAutomationRun(autoID string, run AutomationRun) {
	s.mu.Lock()
	for i := range s.automations {
		if s.automations[i].ID == autoID {
			s.automations[i].LastRunAt = run.StartedAt
			s.automations[i].LastStatus = run.Status
			if run.ChatID != "" {
				s.automations[i].LastChatID = run.ChatID
			}
			s.automations[i].Runs = append([]AutomationRun{run}, s.automations[i].Runs...)
			if len(s.automations[i].Runs) > maxAutomationRunsKept {
				s.automations[i].Runs = s.automations[i].Runs[:maxAutomationRunsKept]
			}
			break
		}
	}
	_ = saveAutomationsFile(s.automationsPath, s.automations)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
}

func (s *Service) runAutomationScheduler(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if s.getRuntime() == nil {
				continue
			}
			s.mu.RLock()
			var due []string
			for _, a := range s.automations {
				if isAutomationDue(a, now.UTC()) {
					due = append(due, a.ID)
				}
			}
			s.mu.RUnlock()
			for _, autoID := range due {
				_, _ = s.RunAutomation(ctx, autoID)
			}
		}
	}
}

// ReloadRoles reloads drop-in YAML roles from roles/ into the active chat workspace.
func (s *Service) ReloadRoles(ctx context.Context, chatID string) error {
	s.mu.RLock()
	rt := s.runtime
	if chatID == "" {
		chatID = s.activeChatID
	}
	s.mu.RUnlock()
	if rt == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if err := rt.ReloadRoles(ctx, chatID); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
	return nil
}

// ListArtifacts returns metadata and previews for files in .mobius/artifacts/.
func (s *Service) ListArtifacts() ([]ArtifactItem, error) {
	s.mu.RLock()
	artDir := filepath.Join(s.dataDir, "artifacts")
	s.mu.RUnlock()
	return listArtifactsInDir(artDir)
}

// ReadArtifact safely reads one artifact file strictly confined to .mobius/artifacts/.
func (s *Service) ReadArtifact(ref string) (string, error) {
	s.mu.RLock()
	artDir := filepath.Join(s.dataDir, "artifacts")
	s.mu.RUnlock()
	return readArtifactInDir(artDir, ref)
}

// ListFiles returns path-confined workspace files matching query for @file mentions.
func (s *Service) ListFiles(query string) []string {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return ListWorkspaceFiles(workDir, query, defaultFileListLimit)
}

// ListProviders returns all configured LLM provider groups and their models.
func (s *Service) ListProviders() []ProviderInfo {
	rt := s.getRuntime()
	if rt == nil {
		return []ProviderInfo{}
	}
	groups := rt.ListProviders()
	out := make([]ProviderInfo, 0, len(groups))
	for _, g := range groups {
		pi := ProviderInfo{ID: g.ID, Label: g.Label}
		for _, m := range rt.ProviderModels(g.ID) {
			pi.Models = append(pi.Models, ModelInfo{ID: m.ID, URL: m.URL, Current: m.Current})
		}
		out = append(out, pi)
	}
	return out
}

// UseModel activates providerID/model on the active chat and workspace.
func (s *Service) UseModel(providerID, model string) error {
	s.mu.RLock()
	rt := s.runtime
	chatID := s.activeChatID
	s.mu.RUnlock()
	if rt == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if err := rt.UseProviderModel(chatID, providerID, model); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
	return nil
}

// AddProviderModel adds a custom model ID under providerID and activates it.
func (s *Service) AddProviderModel(in AddModelInput) error {
	s.mu.RLock()
	rt := s.runtime
	chatID := s.activeChatID
	s.mu.RUnlock()
	if rt == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if strings.TrimSpace(in.ProviderID) == "" || strings.TrimSpace(in.Model) == "" {
		return fmt.Errorf("provider_id and model are required")
	}
	if err := rt.AddProviderModel(chatID, strings.TrimSpace(in.ProviderID), strings.TrimSpace(in.Model), in.PromptPrice, in.CompletionPrice); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
	return nil
}

// ListAPIs returns saved custom endpoints stored via /connect.
func (s *Service) ListAPIs() []SavedAPI {
	rt := s.getRuntime()
	if rt == nil {
		return []SavedAPI{}
	}
	raw := rt.ListAPIs()
	out := make([]SavedAPI, 0, len(raw))
	for _, api := range raw {
		out = append(out, SavedAPI{ID: api.ID, Label: api.Label, Current: api.Current})
	}
	return out
}

// UseAPI activates a saved keyring-backed API connection.
func (s *Service) UseAPI(id string) error {
	rt := s.getRuntime()
	if rt == nil {
		return fmt.Errorf("runtime not initialized")
	}
	if err := rt.UseAPI(id); err != nil {
		return err
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// SaveConnection saves a custom API endpoint (storing the key in the OS keyring).
// If Mobius booted without an API key (`runtime == nil`), it persists the connection
// and hot-boots the live runtime immediately with zero restart.
func (s *Service) SaveConnection(in ConnectionInput) error {
	s.mu.RLock()
	rt := s.runtime
	chatID := s.activeChatID
	workDir := s.workDir
	s.mu.RUnlock()

	if rt != nil {
		if err := rt.SaveConnection(chatID, tui.ConnectionInput{
			Name:            in.Name,
			BaseURL:         in.BaseURL,
			APIKey:          in.APIKey,
			Model:           in.Model,
			PromptPrice:     in.PromptPrice,
			CompletionPrice: in.CompletionPrice,
		}); err != nil {
			return err
		}
		s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
		return nil
	}

	// Cold-start bootstrap: save connection directly and hot-boot runtime.
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return fmt.Errorf("name is required")
	}
	conn, err := llm.ParseConnection(in.BaseURL, in.APIKey, in.Model, in.PromptPrice, in.CompletionPrice)
	if err != nil {
		return err
	}
	conn.Name = name
	if err := llm.SaveConnection("", conn); err != nil {
		return err
	}

	if s.reinitFn != nil {
		nextRT, nextApp, closeFn := s.reinitFn(workDir)
		if nextRT != nil {
			activeChat := ""
			if c, cerr := nextRT.ActiveChat(); cerr == nil {
				activeChat = c.ID
			}
			s.mu.Lock()
			s.runtime = nextRT
			s.app = nextApp
			s.extraClose = closeFn
			if activeChat != "" {
				s.activeChatID = activeChat
			}
			s.mu.Unlock()
			s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: activeChat})
			return nil
		}
	}

	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

func listArtifactsInDir(artifactsDir string) ([]ArtifactItem, error) {
	entries, err := os.ReadDir(artifactsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []ArtifactItem{}, nil
		}
		return nil, fmt.Errorf("read artifacts dir: %w", err)
	}
	out := make([]ArtifactItem, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := entry.Name()
		full := filepath.Join(artifactsDir, name)
		preview := readPreview(full, 240)
		threadID := ""
		artID := strings.TrimSuffix(name, filepath.Ext(name))
		if idx := strings.LastIndex(artID, "_art_"); idx >= 0 {
			threadID = artID[:idx]
			artID = artID[idx+1:]
		}
		out = append(out, ArtifactItem{
			ID:         artID,
			Ref:        "artifact://" + name,
			Filename:   name,
			ThreadID:   threadID,
			SizeBytes:  info.Size(),
			ModifiedAt: info.ModTime().UTC(),
			Preview:    redact.Redact(preview),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ModifiedAt.After(out[j].ModifiedAt)
	})
	return out, nil
}

func readArtifactInDir(artifactsDir, ref string) (string, error) {
	name := strings.TrimSpace(strings.TrimPrefix(ref, "artifact://"))
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid artifact reference %q", ref)
	}
	baseAbs, err := filepath.Abs(artifactsDir)
	if err != nil {
		return "", fmt.Errorf("resolve artifacts dir: %w", err)
	}
	targetAbs, err := filepath.Abs(filepath.Join(baseAbs, name))
	if err != nil {
		return "", fmt.Errorf("resolve artifact path: %w", err)
	}
	rel, err := filepath.Rel(baseAbs, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("artifact path escapes artifacts directory")
	}
	data, err := os.ReadFile(targetAbs)
	if err != nil {
		return "", fmt.Errorf("read artifact %q: %w", name, err)
	}
	return redact.Redact(string(data)), nil
}

func readPreview(path string, maxBytes int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, maxBytes)
	n, _ := f.Read(buf)
	return strings.TrimSpace(string(buf[:n]))
}

// GitDiff returns a secret-redacted unified diff for a workspace-relative file.
func (s *Service) GitDiff(relPath string) (string, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return ReadGitDiff(workDir, relPath)
}

// GitLog returns the commit DAG for the active workspace directory.
func (s *Service) GitLog(limit int) ([]GitCommit, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return ListGitLog(workDir, limit)
}

// GitCommitDetail returns metadata, changed files, and unified diff for a commit in the active workspace.
func (s *Service) GitCommitDetail(hash, relPath string) (GitCommitDetail, error) {
	s.mu.RLock()
	workDir := s.workDir
	rt := s.runtime
	s.mu.RUnlock()
	if rt != nil {
		if wd := rt.WorkDir(); wd != "" {
			workDir = wd
		}
	}
	return ReadGitCommit(workDir, hash, relPath)
}
