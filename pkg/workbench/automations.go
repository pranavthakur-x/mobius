package workbench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxAutomationRunsKept = 15

func loadAutomationsFile(path string) []Automation {
	data, err := os.ReadFile(path)
	if err != nil {
		return []Automation{}
	}
	var list []Automation
	if err := json.Unmarshal(data, &list); err != nil {
		return []Automation{}
	}
	for i := range list {
		if list[i].Runs == nil {
			list[i].Runs = []AutomationRun{}
		}
	}
	return list
}

func saveAutomationsFile(path string, list []Automation) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create automations dir: %w", err)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("encode automations: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("write automations: %w", err)
	}
	return os.Rename(tmp, path)
}

func automationInterval(schedule string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(schedule)) {
	case "hourly":
		return time.Hour
	case "daily":
		return 24 * time.Hour
	case "every_15m":
		return 15 * time.Minute
	default:
		return 0
	}
}

func isAutomationDue(a Automation, now time.Time) bool {
	if !a.Enabled {
		return false
	}
	interval := automationInterval(a.Schedule)
	if interval <= 0 {
		return false
	}
	if a.LastRunAt.IsZero() {
		return now.Sub(a.CreatedAt) >= interval
	}
	return now.Sub(a.LastRunAt) >= interval
}
