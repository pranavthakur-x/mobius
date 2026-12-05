package tools

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
)

// grepArgs defines the JSON arguments for the grep_search tool.
type grepArgs struct {
	Pattern         string `json:"pattern"`
	Path            string `json:"path"`
	CaseInsensitive bool   `json:"case_insensitive"`
}

// GrepTool searches for regex or text patterns across files in a directory tree.
type GrepTool struct {
	workingDir string
}

// NewGrepTool creates a new GrepTool bound to the specified working directory.
func NewGrepTool(workingDir string) *GrepTool {
	return &GrepTool{workingDir: workingDir}
}

func (g *GrepTool) SetWorkingDir(dir string) {
	if g != nil {
		g.workingDir = dir
	}
}

// Name returns the tool identifier "grep_search".
func (g *GrepTool) Name() string {
	return "grep_search"
}

// Description returns a helpful summary of the tool for the LLM.
func (g *GrepTool) Description() string {
	return "Searches for a text pattern or regex across source files. Skips .git, .mobius, .cursor, node_modules, and vendor. Pass a narrower source path when you know it; do not search .mobius or old tool dumps."
}

// Schema returns the JSON schema parameter specification for grep_search.
func (g *GrepTool) Schema() ToolSchema {
	return ToolSchema{
		Type: "object",
		Properties: map[string]Property{
			"pattern": {
				Type:        "string",
				Description: "The search term or regular expression pattern.",
			},
			"path": {
				Type:        "string",
				Description: "Optional relative source directory or file. Defaults to the workspace root. Do not pass .mobius or .git.",
			},
			"case_insensitive": {
				Type:        "boolean",
				Description: "Optional flag to perform case-insensitive search.",
			},
		},
		Required: []string{"pattern"},
	}
}

// Execute walks the directory tree matching lines against the pattern and returns line-numbered results.
func (g *GrepTool) Execute(ctx context.Context, jsonArgs string) (string, error) {
	var args grepArgs
	if err := json.Unmarshal([]byte(jsonArgs), &args); err != nil {
		return "", fmt.Errorf("invalid json arguments for grep_search: %w", err)
	}

	pattern := strings.TrimSpace(args.Pattern)
	if pattern == "" {
		return "", fmt.Errorf("search pattern cannot be empty")
	}

	searchPath := strings.TrimSpace(args.Path)
	if searchPath == "" {
		searchPath = "."
	}

	root, relative, err := openWorkspacePath(g.workingDir, searchPath)
	if err != nil {
		if errors.Is(err, errProtectedWorkspacePath) {
			if skipped, name := skippedSearchDir(searchPath); skipped {
				return fmt.Sprintf("Search skipped: %q is a telemetry/cache directory (%s). Search project source paths instead.", searchPath, name), nil
			}
		}
		return "", err
	}
	defer root.Close()
	targetDir := filepath.Join(root.Name(), relative)

	if skipped, name := skippedSearchDir(targetDir); skipped {
		return fmt.Sprintf("Search skipped: %q is a telemetry/cache directory (%s). Search project source paths instead.", searchPath, name), nil
	}

	if args.CaseInsensitive {
		pattern = "(?i)" + pattern
	}

	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid regex '%s': %w", pattern, err)
	}

	var results []string
	maxResults := 50

	relative = filepath.ToSlash(filepath.Clean(relative))
	if _, err := root.Stat(relative); err != nil {
		return "", fmt.Errorf("open search path: %w", err)
	}
	err = fs.WalkDir(root.FS(), relative, func(path string, d fs.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return nil
		}

		if d.IsDir() {
			if skipSearchDirNames[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}

		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".gif", ".ico", ".pdf", ".zip", ".tar", ".gz", ".exe", ".bin":
			return nil
		}

		if !d.Type().IsRegular() && d.Type() != fs.ModeSymlink {
			return nil
		}
		file, err := root.Open(filepath.FromSlash(path))
		if err != nil {
			return nil
		}
		defer file.Close()

		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}

		scanner := bufio.NewScanner(file)
		lineNum := 1
		for scanner.Scan() {
			line := scanner.Text()
			if re.MatchString(line) {
				results = append(results, fmt.Sprintf("%s:%d: %s", path, lineNum, strings.TrimSpace(line)))
				if len(results) >= maxResults {
					results = append(results, fmt.Sprintf("... [capped at %d matches]", maxResults))
					return filepath.SkipAll
				}
			}
			lineNum++
		}

		return nil
	})

	if err != nil && err != filepath.SkipAll {
		return "", fmt.Errorf("grep search failed: %w", err)
	}

	if len(results) == 0 {
		return fmt.Sprintf("No matches found for '%s' in '%s'", pattern, targetDir), nil
	}

	return strings.Join(results, "\n"), nil
}

// skipSearchDirNames are directories grep_search never walks. .mobius holds
// previous tool dumps; searching them makes every broad query look like a hit.
var skipSearchDirNames = map[string]bool{
	".git":         true,
	".mobius":      true,
	".cursor":      true,
	".agents":      true,
	".gemini":      true,
	"node_modules": true,
	"vendor":       true,
}

func skippedSearchDir(path string) (bool, string) {
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(path)), "/") {
		if skipSearchDirNames[part] {
			return true, part
		}
	}
	return false, ""
}
