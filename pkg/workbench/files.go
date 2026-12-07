package workbench

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"mobius/internal/redact"
)

const (
	defaultFileListLimit = 40
	maxWalkEntries       = 6000
	maxReadFileBytes     = 256 * 1024
	maxWriteFileBytes    = 2 * 1024 * 1024
	maxSearchFileBytes   = 512 * 1024
	defaultSearchLimit   = 150
	maxSearchLimit       = 400
)

var skippedDirs = map[string]bool{
	".git":         true,
	".mobius":      true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"bin":          true,
	".cache":       true,
	"vendor":       true,
	".next":        true,
	"target":       true,
	"__pycache__":  true,
}

// ListWorkspaceFiles returns up to limit workspace-relative slash paths matching query
// (case-insensitive substring match on path/basename), strictly confined inside dir.
func ListWorkspaceFiles(dir, query string, limit int) []string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return []string{}
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return []string{}
	}
	if info, statErr := os.Stat(absRoot); statErr != nil || !info.IsDir() {
		return []string{}
	}
	if limit <= 0 || limit > 100 {
		limit = defaultFileListLimit
	}
	q := strings.ToLower(strings.TrimSpace(query))

	type scored struct {
		path  string
		score int
	}
	var matches []scored
	visited := 0

	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == absRoot {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if skippedDirs[name] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		visited++
		if visited > maxWalkEntries {
			return filepath.SkipAll
		}
		rel, rerr := filepath.Rel(absRoot, path)
		if rerr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if q == "" {
			matches = append(matches, scored{path: slash, score: 2})
			return nil
		}
		lowerPath := strings.ToLower(slash)
		lowerBase := strings.ToLower(name)
		switch {
		case strings.HasPrefix(lowerBase, q):
			matches = append(matches, scored{path: slash, score: 0})
		case strings.Contains(lowerBase, q):
			matches = append(matches, scored{path: slash, score: 1})
		case strings.Contains(lowerPath, q):
			matches = append(matches, scored{path: slash, score: 2})
		}
		return nil
	})

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score < matches[j].score
		}
		if len(matches[i].path) != len(matches[j].path) {
			return len(matches[i].path) < len(matches[j].path)
		}
		return matches[i].path < matches[j].path
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.path
	}
	return out
}

// ListWorkspaceDir returns the immediate directory entries (folders first, then files,
// alphabetically) inside dir/relPath, strictly path-confined to dir.
func ListWorkspaceDir(dir, relPath string) ([]DirEntry, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return []DirEntry{}, fmt.Errorf("workspace directory not set")
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace: %w", err)
	}

	cleanRel := strings.TrimSpace(relPath)
	targetAbs := absRoot
	if cleanRel != "" && cleanRel != "." {
		if filepath.IsAbs(cleanRel) {
			return nil, fmt.Errorf("directory path must be relative to workspace")
		}
		cleaned := filepath.Clean(cleanRel)
		if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("directory path escapes workspace")
		}
		targetAbs = filepath.Join(absRoot, cleaned)
		rel, rerr := filepath.Rel(absRoot, targetAbs)
		if rerr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return nil, fmt.Errorf("directory path escapes workspace")
		}
		cleanRel = filepath.ToSlash(cleaned)
	} else {
		cleanRel = ""
	}

	entries, err := os.ReadDir(targetAbs)
	if err != nil {
		return nil, fmt.Errorf("read dir: %w", err)
	}

	out := make([]DirEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		isDir := e.IsDir()
		if isDir && skippedDirs[name] {
			continue
		}
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		entryPath := name
		if cleanRel != "" {
			entryPath = cleanRel + "/" + name
		}
		var size int64
		if !isDir {
			if info, ierr := e.Info(); ierr == nil {
				size = info.Size()
			}
		}
		out = append(out, DirEntry{
			Name:  name,
			Path:  entryPath,
			IsDir: isDir,
			Size:  size,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ReadWorkspaceFile safely reads a workspace-relative file strictly confined inside dir.
func ReadWorkspaceFile(dir, relPath string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("workspace directory not set")
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", fmt.Errorf("file path is required")
	}
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("file path must be relative to workspace")
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}
	cleaned := filepath.Clean(relPath)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file path escapes workspace")
	}
	targetAbs := filepath.Join(absRoot, cleaned)
	rel, err := filepath.Rel(absRoot, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("file path escapes workspace")
	}
	// Resolve symlinks to prevent escaping dir via symlinked files.
	if realRoot, rerr := filepath.EvalSymlinks(absRoot); rerr == nil {
		if realTarget, terr := filepath.EvalSymlinks(targetAbs); terr == nil {
			rrel, relErr := filepath.Rel(realRoot, realTarget)
			if relErr != nil || strings.HasPrefix(rrel, "..") || filepath.IsAbs(rrel) {
				return "", fmt.Errorf("file path escapes workspace via symlink")
			}
		}
	}
	info, err := os.Stat(targetAbs)
	if err != nil {
		return "", fmt.Errorf("stat file: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%q is a directory", relPath)
	}
	f, err := os.Open(targetAbs)
	if err != nil {
		return "", fmt.Errorf("open file: %w", err)
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxReadFileBytes+1))
	if err != nil {
		return "", fmt.Errorf("read file: %w", err)
	}
	text := string(data[:min(len(data), maxReadFileBytes)])
	if len(data) > maxReadFileBytes {
		text += "\n... [file truncated at 256 KB]\n"
	}
	return redact.Redact(text), nil
}

// WriteWorkspaceFile atomically writes content to a workspace-relative file strictly confined inside dir.
// Rejects absolute paths, path traversal, symlink escapes, directories, and payloads over 2 MB.
func WriteWorkspaceFile(dir, relPath, content string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return fmt.Errorf("workspace directory not set")
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return fmt.Errorf("file path is required")
	}
	if filepath.IsAbs(relPath) {
		return fmt.Errorf("file path must be relative to workspace")
	}
	if len(content) > maxWriteFileBytes {
		return fmt.Errorf("file content exceeds maximum size (%d bytes)", maxWriteFileBytes)
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve workspace: %w", err)
	}
	cleaned := filepath.Clean(relPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return fmt.Errorf("file path escapes workspace")
	}
	if protected := protectedWorkspacePrefix(filepath.ToSlash(cleaned)); protected != "" {
		return fmt.Errorf("modifying %s internals is not allowed", protected)
	}
	targetAbs := filepath.Join(absRoot, cleaned)
	rel, err := filepath.Rel(absRoot, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("file path escapes workspace")
	}

	realRoot, rerr := filepath.EvalSymlinks(absRoot)
	if rerr != nil {
		return fmt.Errorf("resolve workspace symlinks: %w", rerr)
	}
	parentAbs := filepath.Dir(targetAbs)
	realParent, perr := filepath.EvalSymlinks(parentAbs)
	if perr != nil {
		return fmt.Errorf("parent directory does not exist: %w", perr)
	}
	parentRel, prelErr := filepath.Rel(realRoot, realParent)
	if prelErr != nil || strings.HasPrefix(parentRel, "..") || filepath.IsAbs(parentRel) {
		return fmt.Errorf("file path escapes workspace via symlink")
	}

	perm := fs.FileMode(0o644)
	if linfo, lerr := os.Lstat(targetAbs); lerr == nil {
		if linfo.Mode()&os.ModeSymlink != 0 {
			realTarget, terr := filepath.EvalSymlinks(targetAbs)
			if terr != nil {
				return fmt.Errorf("resolve symlink: %w", terr)
			}
			trel, trelErr := filepath.Rel(realRoot, realTarget)
			if trelErr != nil || strings.HasPrefix(trel, "..") || filepath.IsAbs(trel) {
				return fmt.Errorf("file path escapes workspace via symlink")
			}
			targetAbs = realTarget
		}
		if info, serr := os.Stat(targetAbs); serr == nil {
			if info.IsDir() {
				return fmt.Errorf("%q is a directory", relPath)
			}
			perm = info.Mode().Perm()
		}
	}

	tmp, err := os.CreateTemp(filepath.Dir(targetAbs), ".mobius-save-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, targetAbs); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	cleanup = false
	return nil
}

// SearchWorkspaceFiles searches text files inside dir (skipping binaries and ignored directories)
// and returns secret-redacted line matches with 1-based line numbers and 0-based column spans.
func SearchWorkspaceFiles(dir, query string, caseSensitive, useRegex bool, limit int) ([]SearchMatch, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return []SearchMatch{}, fmt.Errorf("workspace directory not set")
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return []SearchMatch{}, nil
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve workspace: %w", err)
	}
	if info, statErr := os.Stat(absRoot); statErr != nil || !info.IsDir() {
		return []SearchMatch{}, nil
	}

	var re *regexp.Regexp
	if useRegex {
		pat := query
		if !caseSensitive {
			pat = "(?i)" + pat
		}
		re, err = regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("invalid regex: %w", err)
		}
	}
	needle := query
	if !caseSensitive {
		needle = strings.ToLower(query)
	}

	matches := make([]SearchMatch, 0, 32)
	visited := 0

	_ = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == absRoot {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if skippedDirs[name] || strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		visited++
		if visited > maxWalkEntries || len(matches) >= limit {
			return filepath.SkipAll
		}
		info, ierr := d.Info()
		if ierr != nil || info.Size() == 0 || info.Size() > maxSearchFileBytes {
			return nil
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		// Skip binary files by checking for NUL byte in the first 4 KB.
		probeLen := min(len(data), 4096)
		if bytes.IndexByte(data[:probeLen], 0) >= 0 {
			return nil
		}

		rel, relErr := filepath.Rel(absRoot, path)
		if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
			return nil
		}
		slash := filepath.ToSlash(rel)

		scanner := bufio.NewScanner(bytes.NewReader(data))
		scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)
		lineNo := 0
		for scanner.Scan() {
			lineNo++
			line := scanner.Text()
			col, end := -1, -1
			if re != nil {
				loc := re.FindStringIndex(line)
				if loc != nil {
					col, end = loc[0], loc[1]
				}
			} else {
				hay := line
				if !caseSensitive {
					hay = strings.ToLower(line)
				}
				if idx := strings.Index(hay, needle); idx >= 0 {
					col, end = idx, idx+len(needle)
				}
			}
			if col < 0 {
				continue
			}

			// Cap displayed snippet length cleanly while preserving match offset when possible.
			snippet := line
			if len(snippet) > 260 {
				snippet = snippet[:260] + "…"
				if col >= 260 {
					col, end = 0, 0
				} else if end > 260 {
					end = 260
				}
			}
			redacted := redact.Redact(snippet)
			if redacted != snippet {
				col, end = 0, 0
			}

			matches = append(matches, SearchMatch{
				File:     slash,
				Line:     lineNo,
				Col:      col,
				MatchEnd: end,
				Text:     redacted,
			})
			if len(matches) >= limit {
				return filepath.SkipAll
			}
		}
		return nil
	})

	return matches, nil
}

func protectedWorkspacePrefix(slash string) string {
	switch {
	case slash == ".git" || strings.HasPrefix(slash, ".git/"):
		return ".git"
	case slash == ".mobius" || strings.HasPrefix(slash, ".mobius/"):
		return ".mobius"
	default:
		return ""
	}
}

func resolveSafeWorkspacePath(dir, relPath string) (string, string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", "", fmt.Errorf("workspace directory not set")
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return "", "", fmt.Errorf("path is required")
	}
	if filepath.IsAbs(relPath) {
		return "", "", fmt.Errorf("path must be relative to workspace")
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace: %w", err)
	}
	cleaned := filepath.Clean(relPath)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("path escapes workspace")
	}
	if protected := protectedWorkspacePrefix(filepath.ToSlash(cleaned)); protected != "" {
		return "", "", fmt.Errorf("modifying %s internals is not allowed", protected)
	}
	targetAbs := filepath.Join(absRoot, cleaned)
	rel, err := filepath.Rel(absRoot, targetAbs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("path escapes workspace")
	}
	realRoot, rerr := filepath.EvalSymlinks(absRoot)
	if rerr != nil {
		return "", "", fmt.Errorf("resolve workspace symlinks: %w", rerr)
	}
	return realRoot, filepath.Join(realRoot, cleaned), nil
}

// CreateWorkspaceDir creates a directory (including missing parents) strictly inside dir.
func CreateWorkspaceDir(dir, relPath string) error {
	realRoot, targetAbs, err := resolveSafeWorkspacePath(dir, relPath)
	if err != nil {
		return err
	}
	if rel, rerr := filepath.Rel(realRoot, targetAbs); rerr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("path escapes workspace")
	}
	if err := os.MkdirAll(targetAbs, 0o755); err != nil {
		return fmt.Errorf("create directory: %w", err)
	}
	return nil
}

// RenameWorkspacePath renames or moves a file/folder strictly within dir.
func RenameWorkspacePath(dir, oldRel, newRel string) error {
	realRoot, oldAbs, err := resolveSafeWorkspacePath(dir, oldRel)
	if err != nil {
		return err
	}
	_, newAbs, err := resolveSafeWorkspacePath(dir, newRel)
	if err != nil {
		return err
	}
	if realOld, serr := filepath.EvalSymlinks(oldAbs); serr == nil {
		if rrel, rerr := filepath.Rel(realRoot, realOld); rerr != nil || strings.HasPrefix(rrel, "..") || filepath.IsAbs(rrel) {
			return fmt.Errorf("source path escapes workspace via symlink")
		}
	}
	if err := os.MkdirAll(filepath.Dir(newAbs), 0o755); err != nil {
		return fmt.Errorf("prepare destination dir: %w", err)
	}
	if err := os.Rename(oldAbs, newAbs); err != nil {
		return fmt.Errorf("rename path: %w", err)
	}
	return nil
}

// DeleteWorkspacePath removes a file or empty/non-empty directory strictly inside dir (never .git or root).
func DeleteWorkspacePath(dir, relPath string) error {
	realRoot, targetAbs, err := resolveSafeWorkspacePath(dir, relPath)
	if err != nil {
		return err
	}
	if targetAbs == realRoot {
		return fmt.Errorf("cannot delete workspace root")
	}
	if linfo, lerr := os.Lstat(targetAbs); lerr == nil && linfo.Mode()&os.ModeSymlink != 0 {
		// Remove symlink itself without traversing outside workspace.
		return os.Remove(targetAbs)
	}
	if realTarget, serr := filepath.EvalSymlinks(targetAbs); serr == nil {
		if rrel, rerr := filepath.Rel(realRoot, realTarget); rerr != nil || strings.HasPrefix(rrel, "..") || filepath.IsAbs(rrel) {
			return fmt.Errorf("path escapes workspace via symlink")
		}
	}
	if err := os.RemoveAll(targetAbs); err != nil {
		return fmt.Errorf("delete path: %w", err)
	}
	return nil
}
