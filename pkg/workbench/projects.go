package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type projectState struct {
	Projects     []ProjectFolder   `json:"projects"`
	ChatProjects map[string]string `json:"chat_projects"` // chatID -> abs project path
}

func defaultConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".mobius"
	}
	return filepath.Join(home, ".config", "mobius")
}

func loadProjectState(path string) projectState {
	st := projectState{
		Projects:     []ProjectFolder{},
		ChatProjects: map[string]string{},
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return st
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return projectState{Projects: []ProjectFolder{}, ChatProjects: map[string]string{}}
	}
	if st.ChatProjects == nil {
		st.ChatProjects = map[string]string{}
	}
	// Prune projects whose folders no longer exist on disk.
	valid := make([]ProjectFolder, 0, len(st.Projects))
	seen := map[string]bool{}
	for _, p := range st.Projects {
		clean := filepath.Clean(strings.TrimSpace(p.Path))
		if clean == "" || seen[clean] {
			continue
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			seen[clean] = true
			if p.Name == "" {
				p.Name = filepath.Base(clean)
			}
			p.Path = clean
			valid = append(valid, p)
		}
	}
	st.Projects = valid
	return st
}

func saveProjectState(path string, st projectState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create project config dir: %w", err)
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode projects: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write projects: %w", err)
	}
	return os.Rename(tmp, path)
}

func ensureProjectInState(st *projectState, dir string) (ProjectFolder, bool) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ProjectFolder{}, false
	}
	if strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[2:])
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ProjectFolder{}, false
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return ProjectFolder{}, false
	}
	for i := range st.Projects {
		if st.Projects[i].Path == abs {
			return st.Projects[i], false
		}
	}
	pf := ProjectFolder{
		Path:    abs,
		Name:    filepath.Base(abs),
		AddedAt: time.Now().UTC(),
	}
	st.Projects = append([]ProjectFolder{pf}, st.Projects...)
	return pf, true
}
