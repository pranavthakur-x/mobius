package workbench

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"mobius/internal/id"
	"mobius/pkg/orchestrator"
	"mobius/pkg/roles"
	"mobius/pkg/sensors"
)

type customizationsFile struct {
	Rules          []CustomRule                 `json:"rules"`
	Prompts        []SavedPrompt                `json:"prompts"`
	PromptsSeeded  bool                         `json:"prompts_seeded,omitempty"`
	SensorsByDir   map[string][]WorkspaceSensor `json:"sensors_by_dir,omitempty"`
	MaxSteps       int                          `json:"max_steps,omitempty"`
	TimeoutSeconds int                          `json:"timeout_seconds,omitempty"`
}

type roleYAML struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description,omitempty"`
	Department  string   `yaml:"department"`
	System      string   `yaml:"system"`
	Tools       []string `yaml:"tools"`
}

type deptYAML struct {
	ID          string   `yaml:"id"`
	Name        string   `yaml:"name"`
	Roles       []string `yaml:"roles"`
	DefaultLead string   `yaml:"default_lead"`
}

// StandardToolOptions returns all Mobius standard tools with category & descriptions.
func StandardToolOptions() []ToolOption {
	return []ToolOption{
		{ID: "view_file", Category: "read", Description: "Read files & inspect line ranges in the workspace"},
		{ID: "list_dir", Category: "read", Description: "Browse directories and project file structure"},
		{ID: "grep_search", Category: "read", Description: "Search code and text patterns across files"},
		{ID: "edit_file", Category: "write", Description: "Apply targeted surgical edits to existing files"},
		{ID: "write_file", Category: "write", Description: "Create new files or overwrite file contents"},
		{ID: "run_command", Category: "exec", Description: "Run shell commands, builds, linters, and tests"},
	}
}

func loadCustomizationsFile(path string) customizationsFile {
	out := customizationsFile{
		Rules:        []CustomRule{},
		Prompts:      []SavedPrompt{},
		SensorsByDir: map[string][]WorkspaceSensor{},
	}
	if strings.TrimSpace(path) != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &out)
		}
	}
	if out.Rules == nil {
		out.Rules = []CustomRule{}
	}
	if out.Prompts == nil {
		out.Prompts = []SavedPrompt{}
	}
	if out.SensorsByDir == nil {
		out.SensorsByDir = map[string][]WorkspaceSensor{}
	}
	if !out.PromptsSeeded && len(out.Prompts) == 0 {
		out.Prompts = DefaultStarterPrompts()
		out.PromptsSeeded = true
		if strings.TrimSpace(path) != "" {
			_ = saveCustomizationsFile(path, out)
		}
	}
	return out
}

func saveCustomizationsFile(path string, state customizationsFile) error {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, 0o600)
}

func atomicWriteFile(target string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(target), ".mobius-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func sanitizeID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	prevSep := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevSep = false
		case r == '_' || r == '-' || r == ' ':
			if b.Len() > 0 && !prevSep {
				b.WriteByte('_')
				prevSep = true
			}
		}
	}
	return strings.TrimRight(b.String(), "_-")
}

func (s *Service) resolveRolesDir() (string, error) {
	if s.roleStore != nil {
		if d := s.roleStore.Dir(); d != "" {
			return d, nil
		}
	}
	s.mu.RLock()
	base := s.bootWorkDir
	if base == "" {
		base = s.workDir
	}
	s.mu.RUnlock()
	if base == "" {
		return "", fmt.Errorf("workspace directory not set")
	}
	return filepath.Join(base, "roles"), nil
}

func readDeptYAML(path string) (deptYAML, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return deptYAML{}, err
	}
	var d deptYAML
	if err := yaml.Unmarshal(data, &d); err != nil {
		return deptYAML{}, err
	}
	return d, nil
}

func writeDeptYAML(path string, d deptYAML) error {
	data, err := yaml.Marshal(&d)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, 0o644)
}

func writeRoleYAML(path string, r roleYAML) error {
	data, err := yaml.Marshal(&r)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, data, 0o644)
}

func findYAMLFile(dir, idStr string) string {
	for _, ext := range []string{".yml", ".yaml"} {
		p := filepath.Join(dir, idStr+ext)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return filepath.Join(dir, idStr+".yml")
}

// GetCustomizations returns saved rules, prompts, active workspace sensors, guardrails, and selectable tools.
func (s *Service) GetCustomizations() CustomizationsState {
	workDir := s.activeWorkDir()
	s.mu.RLock()
	rules := append([]CustomRule(nil), s.custom.Rules...)
	prompts := append([]SavedPrompt(nil), s.custom.Prompts...)
	wsSensors, hasCustom := s.custom.SensorsByDir[workDir]
	wsSensorsCopy := append([]WorkspaceSensor(nil), wsSensors...)
	maxSteps := s.custom.MaxSteps
	timeoutSec := s.custom.TimeoutSeconds
	s.mu.RUnlock()

	if !hasCustom {
		wsSensorsCopy = detectGuideSensors(workDir)
	}
	if rules == nil {
		rules = []CustomRule{}
	}
	if prompts == nil {
		prompts = []SavedPrompt{}
	}
	if wsSensorsCopy == nil {
		wsSensorsCopy = []WorkspaceSensor{}
	}

	limits := loadAgentLimits(workDir)
	if maxSteps > 0 {
		limits.MaxSteps = maxSteps
	}
	if timeoutSec > 0 {
		limits.TimeoutSeconds = timeoutSec
	}

	return CustomizationsState{
		Rules:          rules,
		Prompts:        prompts,
		Sensors:        wsSensorsCopy,
		Limits:         limits,
		AvailableTools: StandardToolOptions(),
	}
}

func detectGuideSensors(workDir string) []WorkspaceSensor {
	if strings.TrimSpace(workDir) == "" {
		return []WorkspaceSensor{}
	}
	data, err := os.ReadFile(filepath.Join(workDir, "AGENTS.md"))
	if err != nil {
		return []WorkspaceSensor{}
	}
	b, t, l := sensors.ExtractAllCommands(string(data))
	var out []WorkspaceSensor
	if b != "" {
		out = append(out, WorkspaceSensor{ID: "guide_build", Name: "Build", Command: b, Enabled: true})
	}
	if t != "" {
		out = append(out, WorkspaceSensor{ID: "guide_test", Name: "Test", Command: t, Enabled: true})
	}
	if l != "" {
		out = append(out, WorkspaceSensor{ID: "guide_lint", Name: "Lint", Command: l, Enabled: true})
	}
	return out
}

// DetectWorkspaceSensors inspects the active workspace for native project files
// (AGENTS.md, go.mod, package.json, pyproject.toml, Cargo.toml, Makefile) and saves detected checks.
func (s *Service) DetectWorkspaceSensors() ([]WorkspaceSensor, error) {
	workDir := s.activeWorkDir()
	if strings.TrimSpace(workDir) == "" {
		return nil, fmt.Errorf("workspace directory not set")
	}

	var detected []WorkspaceSensor
	add := func(name, cmd string) {
		for _, cur := range detected {
			if cur.Command == cmd {
				return
			}
		}
		detected = append(detected, WorkspaceSensor{
			ID:      id.NewID("sns"),
			Name:    name,
			Command: cmd,
			Enabled: true,
		})
	}

	// 1. AGENTS.md if present in this workspace
	for _, g := range detectGuideSensors(workDir) {
		add(g.Name, g.Command)
	}

	// 2. Go project
	if _, err := os.Stat(filepath.Join(workDir, "go.mod")); err == nil && len(detected) == 0 {
		add("Build", "go build ./...")
		add("Test", "go test ./...")
		add("Vet", "go vet ./...")
	}

	// 3. Node / TypeScript project
	if pkgData, err := os.ReadFile(filepath.Join(workDir, "package.json")); err == nil {
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(pkgData, &pkg) == nil && len(pkg.Scripts) > 0 {
			if _, ok := pkg.Scripts["typecheck"]; ok {
				add("Typecheck", "npm run typecheck")
			}
			if _, ok := pkg.Scripts["build"]; ok {
				add("Build", "npm run build")
			}
			if _, ok := pkg.Scripts["test"]; ok {
				add("Test", "npm test")
			}
			if _, ok := pkg.Scripts["lint"]; ok {
				add("Lint", "npm run lint")
			}
		}
	}

	// 4. Rust project
	if _, err := os.Stat(filepath.Join(workDir, "Cargo.toml")); err == nil {
		add("Check", "cargo check")
		add("Test", "cargo test")
	}

	// 5. Python project
	_, hasPyProj := os.Stat(filepath.Join(workDir, "pyproject.toml"))
	_, hasReq := os.Stat(filepath.Join(workDir, "requirements.txt"))
	_, hasPytest := os.Stat(filepath.Join(workDir, "pytest.ini"))
	if hasPyProj == nil || hasReq == nil || hasPytest == nil {
		add("Test", "pytest -q")
	}

	if len(detected) == 0 {
		return []WorkspaceSensor{}, nil
	}

	s.mu.Lock()
	if s.custom.SensorsByDir == nil {
		s.custom.SensorsByDir = map[string][]WorkspaceSensor{}
	}
	s.custom.SensorsByDir[workDir] = detected
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()

	s.syncLiveWorkspaceSensors(workDir)
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return detected, nil
}

// SaveSensor creates or updates a verification sensor for the active workspace and attaches it live.
func (s *Service) SaveSensor(in SensorInput) (WorkspaceSensor, error) {
	name := strings.TrimSpace(in.Name)
	cmd := strings.TrimSpace(in.Command)
	if name == "" {
		return WorkspaceSensor{}, fmt.Errorf("check name is required")
	}
	if cmd == "" {
		return WorkspaceSensor{}, fmt.Errorf("command is required")
	}
	workDir := s.activeWorkDir()
	if workDir == "" {
		return WorkspaceSensor{}, fmt.Errorf("workspace directory not set")
	}

	s.mu.Lock()
	if s.custom.SensorsByDir == nil {
		s.custom.SensorsByDir = map[string][]WorkspaceSensor{}
	}
	list, existed := s.custom.SensorsByDir[workDir]
	if !existed {
		list = detectGuideSensors(workDir)
	}
	var saved WorkspaceSensor
	updated := false
	if strings.TrimSpace(in.ID) != "" {
		for i := range list {
			if list[i].ID == in.ID {
				list[i].Name = name
				list[i].Command = cmd
				list[i].Enabled = in.Enabled
				saved = list[i]
				updated = true
				break
			}
		}
	}
	if !updated {
		saved = WorkspaceSensor{
			ID:      id.NewID("sns"),
			Name:    name,
			Command: cmd,
			Enabled: in.Enabled,
		}
		list = append(list, saved)
	}
	s.custom.SensorsByDir[workDir] = list
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()

	s.syncLiveWorkspaceSensors(workDir)
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return saved, nil
}

// DeleteSensor removes a verification sensor from the active workspace and updates live worker agents.
func (s *Service) DeleteSensor(sensorID string) error {
	workDir := s.activeWorkDir()
	s.mu.Lock()
	if s.custom.SensorsByDir == nil {
		s.custom.SensorsByDir = map[string][]WorkspaceSensor{}
	}
	list, existed := s.custom.SensorsByDir[workDir]
	if !existed {
		list = detectGuideSensors(workDir)
	}
	next := make([]WorkspaceSensor, 0, len(list))
	for _, item := range list {
		if item.ID != sensorID {
			next = append(next, item)
		}
	}
	s.custom.SensorsByDir[workDir] = next
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()

	s.syncLiveWorkspaceSensors(workDir)
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// SaveGuardrails persists universal max-steps and turn-timeout guardrails across all workspaces.
func (s *Service) SaveGuardrails(maxSteps, timeoutSeconds int) (AgentLimits, error) {
	if maxSteps < 1 || maxSteps > 300 {
		return AgentLimits{}, fmt.Errorf("max steps must be between 1 and 300")
	}
	if timeoutSeconds < 10 || timeoutSeconds > 3600 {
		return AgentLimits{}, fmt.Errorf("timeout must be between 10 and 3600 seconds")
	}
	s.mu.Lock()
	s.custom.MaxSteps = maxSteps
	s.custom.TimeoutSeconds = timeoutSeconds
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return AgentLimits{MaxSteps: maxSteps, TimeoutSeconds: timeoutSeconds}, nil
}

func (s *Service) buildSensorsRegistryForDir(workDir string) *sensors.Registry {
	reg := sensors.NewRegistry()
	if strings.TrimSpace(workDir) == "" {
		return reg
	}
	s.mu.RLock()
	list, hasCustom := s.custom.SensorsByDir[workDir]
	copied := append([]WorkspaceSensor(nil), list...)
	s.mu.RUnlock()

	if !hasCustom {
		copied = detectGuideSensors(workDir)
	}
	for _, item := range copied {
		if !item.Enabled || strings.TrimSpace(item.Command) == "" {
			continue
		}
		_ = reg.Register(sensors.NewCommandSensor(item.Name, item.Command, workDir))
	}
	return reg
}

func (s *Service) syncLiveWorkspaceSensors(workDir string) {
	s.mu.RLock()
	app := s.app
	s.mu.RUnlock()
	if app == nil || app.Workspaces == nil {
		return
	}
	reg := s.buildSensorsRegistryForDir(workDir)
	app.Workspaces.Each(func(ws *orchestrator.Workspace) {
		for _, team := range ws.Manager().CatalogSnapshot().Teams {
			for _, r := range team.Roles {
				if w, ok := ws.Manager().WorkerFor(team.ID, r.ID); ok && w.Session != nil && w.Session.Agent != nil {
					w.Session.Agent.SetSensors(reg)
				}
			}
		}
	})
}

// SaveRule creates or updates a persistent rule in customizations.json.
func (s *Service) SaveRule(in RuleInput) (CustomRule, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" {
		return CustomRule{}, fmt.Errorf("rule title is required")
	}
	if content == "" {
		return CustomRule{}, fmt.Errorf("rule content is required")
	}
	scope := strings.TrimSpace(in.Scope)
	if scope != "global" && scope != "workspace" {
		scope = "workspace"
	}
	now := time.Now().UTC()

	s.mu.Lock()
	workDir := strings.TrimSpace(in.WorkDir)
	if scope == "workspace" && workDir == "" {
		workDir = s.workDir
	}
	if scope == "global" {
		workDir = ""
	}
	var saved CustomRule
	updated := false
	if strings.TrimSpace(in.ID) != "" {
		for i := range s.custom.Rules {
			if s.custom.Rules[i].ID == in.ID {
				s.custom.Rules[i].Title = title
				s.custom.Rules[i].Content = content
				s.custom.Rules[i].Scope = scope
				s.custom.Rules[i].WorkDir = workDir
				s.custom.Rules[i].Enabled = in.Enabled
				s.custom.Rules[i].UpdatedAt = now
				saved = s.custom.Rules[i]
				updated = true
				break
			}
		}
	}
	if !updated {
		saved = CustomRule{
			ID:        id.NewID("rule"),
			Title:     title,
			Content:   content,
			Scope:     scope,
			WorkDir:   workDir,
			Enabled:   in.Enabled,
			UpdatedAt: now,
		}
		s.custom.Rules = append([]CustomRule{saved}, s.custom.Rules...)
	}
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return saved, nil
}

// DeleteRule removes a persistent rule by ID.
func (s *Service) DeleteRule(ruleID string) error {
	s.mu.Lock()
	next := make([]CustomRule, 0, len(s.custom.Rules))
	for _, r := range s.custom.Rules {
		if r.ID != ruleID {
			next = append(next, r)
		}
	}
	s.custom.Rules = next
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// SavePrompt creates or updates a reusable prompt template in customizations.json.
func (s *Service) SavePrompt(in PromptInput) (SavedPrompt, error) {
	title := strings.TrimSpace(in.Title)
	content := strings.TrimSpace(in.Content)
	if title == "" {
		return SavedPrompt{}, fmt.Errorf("prompt title is required")
	}
	if content == "" {
		return SavedPrompt{}, fmt.Errorf("prompt text is required")
	}
	now := time.Now().UTC()

	s.mu.Lock()
	var saved SavedPrompt
	updated := false
	if strings.TrimSpace(in.ID) != "" {
		for i := range s.custom.Prompts {
			if s.custom.Prompts[i].ID == in.ID {
				s.custom.Prompts[i].Title = title
				s.custom.Prompts[i].Content = content
				s.custom.Prompts[i].RoleID = strings.TrimSpace(in.RoleID)
				s.custom.Prompts[i].UpdatedAt = now
				saved = s.custom.Prompts[i]
				updated = true
				break
			}
		}
	}
	if !updated {
		saved = SavedPrompt{
			ID:        id.NewID("prm"),
			Title:     title,
			Content:   content,
			RoleID:    strings.TrimSpace(in.RoleID),
			UpdatedAt: now,
		}
		s.custom.Prompts = append([]SavedPrompt{saved}, s.custom.Prompts...)
	}
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return saved, nil
}

// DeletePrompt removes a reusable prompt template by ID.
func (s *Service) DeletePrompt(promptID string) error {
	s.mu.Lock()
	next := make([]SavedPrompt, 0, len(s.custom.Prompts))
	for _, p := range s.custom.Prompts {
		if p.ID != promptID {
			next = append(next, p)
		}
	}
	s.custom.Prompts = next
	_ = saveCustomizationsFile(s.customPath, s.custom)
	s.mu.Unlock()
	s.emit(WorkbenchEvent{Type: "workspace_updated"})
	return nil
}

// SaveRole creates or updates a YAML role under roles/<id>.yml, updates department membership,
// and hot-reloads the live Mobius role store and orchestrator.
func (s *Service) SaveRole(ctx context.Context, in RoleInput) error {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return fmt.Errorf("role name is required")
	}
	roleID := sanitizeID(in.ID)
	if roleID == "" {
		roleID = sanitizeID(name)
	}
	if !roles.ValidID(roleID) {
		return fmt.Errorf("invalid role id %q (use lowercase letters, digits, _ or -)", roleID)
	}
	deptID := sanitizeID(in.Department)
	if deptID == "" {
		deptID = "engineering"
	}
	if !roles.ValidID(deptID) {
		return fmt.Errorf("invalid team id %q", deptID)
	}
	system := strings.TrimSpace(in.System)
	if system == "" {
		return fmt.Errorf("system prompt is required")
	}

	// Validate tools strictly against Mobius's standard allowlist.
	allowed := roles.StandardToolNames()
	cleanTools := make([]string, 0, len(in.Tools))
	seen := map[string]bool{}
	for _, t := range in.Tools {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		if !slices.Contains(allowed, t) {
			return fmt.Errorf("unknown tool %q", t)
		}
		seen[t] = true
		cleanTools = append(cleanTools, t)
	}
	if len(cleanTools) == 0 {
		return fmt.Errorf("select at least one tool for this role")
	}

	rolesDir, err := s.resolveRolesDir()
	if err != nil {
		return err
	}
	deptsDir := filepath.Join(rolesDir, "departments")
	if err := os.MkdirAll(deptsDir, 0o755); err != nil {
		return fmt.Errorf("prepare roles/departments dir: %w", err)
	}

	rolePath := findYAMLFile(rolesDir, roleID)
	if err := writeRoleYAML(rolePath, roleYAML{
		ID:          roleID,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		Department:  deptID,
		System:      system,
		Tools:       cleanTools,
	}); err != nil {
		return fmt.Errorf("write role yaml: %w", err)
	}

	// Sync department YAML so roleID is a member of deptID (and removed from any previous dept if moved).
	deptEntries, _ := os.ReadDir(deptsDir)
	targetDeptPath := findYAMLFile(deptsDir, deptID)
	targetExists := false
	for _, e := range deptEntries {
		if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yml") && !strings.HasSuffix(e.Name(), ".yaml")) {
			continue
		}
		p := filepath.Join(deptsDir, e.Name())
		d, derr := readDeptYAML(p)
		if derr != nil || d.ID == "" {
			continue
		}
		if d.ID == deptID {
			targetExists = true
			if !slices.Contains(d.Roles, roleID) {
				d.Roles = append(d.Roles, roleID)
				if d.DefaultLead == "" {
					d.DefaultLead = roleID
				}
				_ = writeDeptYAML(p, d)
			}
		} else if slices.Contains(d.Roles, roleID) {
			nextRoles := make([]string, 0, len(d.Roles))
			for _, r := range d.Roles {
				if r != roleID {
					nextRoles = append(nextRoles, r)
				}
			}
			if len(nextRoles) > 0 {
				d.Roles = nextRoles
				if d.DefaultLead == roleID {
					d.DefaultLead = nextRoles[0]
				}
				_ = writeDeptYAML(p, d)
			}
		}
	}
	if !targetExists {
		prettyDept := strings.ToUpper(deptID[:1]) + strings.ReplaceAll(deptID[1:], "_", " ")
		if err := writeDeptYAML(targetDeptPath, deptYAML{
			ID:          deptID,
			Name:        prettyDept,
			Roles:       []string{roleID},
			DefaultLead: roleID,
		}); err != nil {
			return fmt.Errorf("write department yaml: %w", err)
		}
	}

	return s.reloadRolesAfterMutation(ctx, deptID, !targetExists)
}

// DeleteRole removes a role YAML file and cleans up department membership, then reloads roles.
func (s *Service) DeleteRole(ctx context.Context, roleID string) error {
	roleID = strings.TrimSpace(roleID)
	if !roles.ValidID(roleID) {
		return fmt.Errorf("invalid role id %q", roleID)
	}
	rolesDir, err := s.resolveRolesDir()
	if err != nil {
		return err
	}
	deptsDir := filepath.Join(rolesDir, "departments")
	if entries, rerr := os.ReadDir(deptsDir); rerr == nil {
		for _, e := range entries {
			if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yml") && !strings.HasSuffix(e.Name(), ".yaml")) {
				continue
			}
			p := filepath.Join(deptsDir, e.Name())
			d, derr := readDeptYAML(p)
			if derr != nil || !slices.Contains(d.Roles, roleID) {
				continue
			}
			nextRoles := make([]string, 0, len(d.Roles))
			for _, r := range d.Roles {
				if r != roleID {
					nextRoles = append(nextRoles, r)
				}
			}
			if len(nextRoles) == 0 {
				_ = os.Remove(p)
			} else {
				d.Roles = nextRoles
				if d.DefaultLead == roleID {
					d.DefaultLead = nextRoles[0]
				}
				_ = writeDeptYAML(p, d)
			}
		}
	}
	for _, ext := range []string{".yml", ".yaml"} {
		_ = os.Remove(filepath.Join(rolesDir, roleID+ext))
	}
	return s.reloadRolesAfterMutation(ctx, "", false)
}

// SaveTeam creates or updates a department/team YAML under roles/departments/<id>.yml and reloads roles.
func (s *Service) SaveTeam(ctx context.Context, in TeamInput) error {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return fmt.Errorf("team name is required")
	}
	teamID := sanitizeID(in.ID)
	if teamID == "" {
		teamID = sanitizeID(name)
	}
	if !roles.ValidID(teamID) {
		return fmt.Errorf("invalid team id %q (use lowercase letters, digits, _ or -)", teamID)
	}

	cleanRoles := make([]string, 0, len(in.Roles))
	seen := map[string]bool{}
	for _, r := range in.Roles {
		r = strings.TrimSpace(r)
		if r == "" || seen[r] {
			continue
		}
		if !roles.ValidID(r) {
			return fmt.Errorf("invalid role id %q", r)
		}
		seen[r] = true
		cleanRoles = append(cleanRoles, r)
	}
	if len(cleanRoles) == 0 {
		return fmt.Errorf("select at least one role for this team")
	}

	lead := strings.TrimSpace(in.DefaultLead)
	if lead == "" || !slices.Contains(cleanRoles, lead) {
		lead = cleanRoles[0]
	}

	rolesDir, err := s.resolveRolesDir()
	if err != nil {
		return err
	}
	deptsDir := filepath.Join(rolesDir, "departments")
	if err := os.MkdirAll(deptsDir, 0o755); err != nil {
		return fmt.Errorf("prepare departments dir: %w", err)
	}

	// Keep each assigned role YAML's `department` field synchronized with teamID,
	// and remove moved roles from any other department YAMLs so roles.Load validates cleanly.
	for _, rid := range cleanRoles {
		rp := findYAMLFile(rolesDir, rid)
		data, rerr := os.ReadFile(rp)
		if rerr != nil {
			return fmt.Errorf("role %q not found on disk", rid)
		}
		var rf roleYAML
		if yerr := yaml.Unmarshal(data, &rf); yerr != nil {
			return fmt.Errorf("parse role %q: %w", rid, yerr)
		}
		if rf.Department != teamID {
			rf.Department = teamID
			if werr := writeRoleYAML(rp, rf); werr != nil {
				return fmt.Errorf("update role %q department: %w", rid, werr)
			}
		}
	}
	if entries, rerr := os.ReadDir(deptsDir); rerr == nil {
		for _, e := range entries {
			if e.IsDir() || (!strings.HasSuffix(e.Name(), ".yml") && !strings.HasSuffix(e.Name(), ".yaml")) {
				continue
			}
			p := filepath.Join(deptsDir, e.Name())
			d, derr := readDeptYAML(p)
			if derr != nil || d.ID == "" || d.ID == teamID {
				continue
			}
			changed := false
			nextRoles := make([]string, 0, len(d.Roles))
			for _, r := range d.Roles {
				if slices.Contains(cleanRoles, r) {
					changed = true
					continue
				}
				nextRoles = append(nextRoles, r)
			}
			if !changed {
				continue
			}
			if len(nextRoles) == 0 {
				_ = os.Remove(p)
			} else {
				d.Roles = nextRoles
				if !slices.Contains(nextRoles, d.DefaultLead) {
					d.DefaultLead = nextRoles[0]
				}
				_ = writeDeptYAML(p, d)
			}
		}
	}

	target := findYAMLFile(deptsDir, teamID)
	_, existed := os.Stat(target)
	if err := writeDeptYAML(target, deptYAML{
		ID:          teamID,
		Name:        name,
		Roles:       cleanRoles,
		DefaultLead: lead,
	}); err != nil {
		return fmt.Errorf("write team yaml: %w", err)
	}
	return s.reloadRolesAfterMutation(ctx, teamID, existed != nil)
}

// DeleteTeam deletes a department/team YAML file and reloads roles.
func (s *Service) DeleteTeam(ctx context.Context, teamID string) error {
	teamID = strings.TrimSpace(teamID)
	if !roles.ValidID(teamID) {
		return fmt.Errorf("invalid team id %q", teamID)
	}
	rolesDir, err := s.resolveRolesDir()
	if err != nil {
		return err
	}
	deptsDir := filepath.Join(rolesDir, "departments")
	for _, ext := range []string{".yml", ".yaml"} {
		_ = os.Remove(filepath.Join(deptsDir, teamID+ext))
	}
	return s.reloadRolesAfterMutation(ctx, "", false)
}

func (s *Service) reloadRolesAfterMutation(ctx context.Context, newTeamID string, instantiateTeam bool) error {
	if s.roleStore != nil {
		if err := s.roleStore.Reload(ctx); err != nil {
			return fmt.Errorf("validate & reload roles: %w", err)
		}
	}
	s.mu.RLock()
	rt := s.runtime
	chatID := s.activeChatID
	s.mu.RUnlock()

	if rt != nil {
		_ = rt.ReloadRoles(ctx, chatID)
		if instantiateTeam && newTeamID != "" && chatID != "" {
			_, _ = rt.Dispatch(ctx, chatID, "create team "+newTeamID, id.NewID("team"))
		}
	}
	s.emit(WorkbenchEvent{Type: "workspace_updated", ChatID: chatID})
	return nil
}

// enabledRulesContext formats enabled workspace/global CustomRules to inject cleanly when sending a prompt.
func (s *Service) enabledRulesContext() string {
	s.mu.RLock()
	workDir := s.workDir
	var active []CustomRule
	for _, r := range s.custom.Rules {
		if !r.Enabled {
			continue
		}
		if r.Scope == "workspace" && r.WorkDir != "" && r.WorkDir != workDir {
			continue
		}
		active = append(active, r)
	}
	s.mu.RUnlock()
	if len(active) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<user_rules>\n")
	for _, r := range active {
		fmt.Fprintf(&b, "- %s: %s\n", r.Title, r.Content)
	}
	b.WriteString("</user_rules>\n\n")
	return b.String()
}
