package workbench

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"mobius/internal/redact"
)

const (
	gitCmdTimeout   = 3 * time.Second
	maxDiffBytes    = 256 * 1024
	defaultLogLimit = 150
	maxGitLogLimit  = 500
)

var validGitHashRe = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

// GitInfo holds repository status and per-file diff statistics for the workspace.
type GitInfo struct {
	Branch   string
	Dirty    int
	DiffStat string
	Files    []GitFile
}

// resolveGitScope returns (absDir, gitRoot, relPrefixSlash, ok).
// If dir is a subdirectory inside a git repo, relPrefixSlash is e.g. "scripts/"
// so status/diff/log can be strictly scoped to dir.
func resolveGitScope(ctx context.Context, dir string) (string, string, string, bool) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", "", "", false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", "", "", false
	}
	if realDir, rerr := filepath.EvalSymlinks(absDir); rerr == nil {
		absDir = realDir
	}

	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = absDir
	out, err := cmd.Output()
	if err != nil {
		return absDir, "", "", false
	}
	gitRoot := strings.TrimSpace(string(out))
	if gitRoot == "" {
		return absDir, "", "", false
	}
	if realRoot, rerr := filepath.EvalSymlinks(gitRoot); rerr == nil {
		gitRoot = realRoot
	}

	relPrefix := ""
	if absDir != gitRoot {
		rel, rerr := filepath.Rel(gitRoot, absDir)
		if rerr == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			relPrefix = filepath.ToSlash(rel) + "/"
		}
	}
	return absDir, gitRoot, relPrefix, true
}

// InspectGit inspects branch, dirty count, and exact per-file status/line counts
// strictly scoped to dir (whether dir is a git repo root or a subdirectory inside one).
func InspectGit(dir string) GitInfo {
	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()

	absDir, gitRoot, relPrefix, ok := resolveGitScope(ctx, dir)
	if !ok {
		return GitInfo{}
	}

	args := []string{"status", "--porcelain=v1", "-uall", "--branch"}
	if relPrefix != "" {
		args = append(args, "--", ".")
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = absDir
	out, err := cmd.Output()
	if err != nil {
		return GitInfo{}
	}
	lines := strings.Split(strings.TrimRight(string(out), "\r\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "## ") {
		return GitInfo{}
	}
	branch := parseBranchHeader(strings.TrimPrefix(lines[0], "## "))

	// Collect exact numstat counts from gitRoot so paths match porcelain output.
	numstats := readNumstat(ctx, gitRoot)

	files := make([]GitFile, 0, len(lines)-1)
	for _, raw := range lines[1:] {
		if len(raw) < 4 {
			continue
		}
		xy := raw[:2]
		pathPart := strings.TrimSpace(raw[3:])
		// Handle rename "old -> new"
		if idx := strings.LastIndex(pathPart, " -> "); idx >= 0 {
			pathPart = strings.TrimSpace(pathPart[idx+4:])
		}
		pathPart = strings.Trim(pathPart, `"`)
		if pathPart == "" {
			continue
		}

		// When scoped to a subdirectory, keep only files inside that subdirectory
		// and present paths relative to absDir.
		displayPath := pathPart
		if relPrefix != "" {
			if !strings.HasPrefix(pathPart, relPrefix) {
				continue
			}
			displayPath = strings.TrimPrefix(pathPart, relPrefix)
			if displayPath == "" {
				continue
			}
		}

		status := classifyPorcelain(xy)
		staged := len(xy) >= 2 && xy[0] != ' ' && xy[0] != '?'
		unstaged := len(xy) >= 2 && xy[1] != ' '
		ns := numstats[pathPart]
		adds, dels := ns[0], ns[1]
		if status == "?" && adds == 0 {
			adds = countFileLines(filepath.Join(absDir, filepath.FromSlash(displayPath)))
		}
		files = append(files, GitFile{
			Path:      displayPath,
			Status:    status,
			Staged:    staged,
			Unstaged:  unstaged,
			Additions: adds,
			Deletions: dels,
		})
	}

	return GitInfo{
		Branch: branch,
		Dirty:  len(files),
		Files:  files,
	}
}

func readNumstat(ctx context.Context, gitRoot string) map[string][2]int {
	out := make(map[string][2]int)
	cmd := exec.CommandContext(ctx, "git", "diff", "HEAD", "--numstat")
	cmd.Dir = gitRoot
	raw, err := cmd.Output()
	if err != nil {
		fb := exec.CommandContext(ctx, "git", "diff", "--numstat")
		fb.Dir = gitRoot
		raw, err = fb.Output()
		if err != nil {
			return out
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) < 3 {
			continue
		}
		adds, _ := strconv.Atoi(fields[0])
		dels, _ := strconv.Atoi(fields[1])
		p := filepath.ToSlash(strings.TrimSpace(fields[2]))
		out[p] = [2]int{adds, dels}
	}
	return out
}

func classifyPorcelain(xy string) string {
	if xy == "??" {
		return "?"
	}
	for _, ch := range xy {
		switch ch {
		case 'A':
			return "A"
		case 'D':
			return "D"
		case 'R':
			return "R"
		case 'M':
			return "M"
		}
	}
	return "M"
}

func countFileLines(path string) int {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() > maxDiffBytes {
		return 0
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}

// ReadGitDiff returns a secret-redacted unified diff for a workspace-relative file
// (or the entire workspace if relPath is empty). Paths escaping dir are rejected.
func ReadGitDiff(dir, relPath string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", fmt.Errorf("workspace directory not set")
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve workspace: %w", err)
	}

	relPath = strings.TrimSpace(relPath)
	cleanRel := ""
	if relPath != "" {
		if filepath.IsAbs(relPath) {
			return "", fmt.Errorf("file path must be relative to workspace")
		}
		cleaned := filepath.Clean(relPath)
		if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("file path escapes workspace")
		}
		absTarget := filepath.Join(absRoot, cleaned)
		if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
			return "", fmt.Errorf("file path escapes workspace")
		}
		cleanRel = filepath.ToSlash(cleaned)
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()

	absDir, gitRoot, relPrefix, ok := resolveGitScope(ctx, absRoot)
	if !ok {
		return "", nil
	}

	gitTarget := ""
	if cleanRel != "" {
		gitTarget = relPrefix + cleanRel
	} else if relPrefix != "" {
		gitTarget = strings.TrimSuffix(relPrefix, "/")
	}

	args := []string{"diff", "--no-color", "HEAD"}
	if gitTarget != "" {
		args = append(args, "--", gitTarget)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = gitRoot
	out, err := cmd.Output()
	if err != nil {
		fbArgs := []string{"diff", "--no-color"}
		if gitTarget != "" {
			fbArgs = append(fbArgs, "--", gitTarget)
		}
		fb := exec.CommandContext(ctx, "git", fbArgs...)
		fb.Dir = gitRoot
		out, _ = fb.Output()
	}

	text := string(out)
	// If the file is untracked and git diff returned empty, render as an added-file preview.
	if strings.TrimSpace(text) == "" && cleanRel != "" {
		absTarget := filepath.Join(absDir, filepath.FromSlash(cleanRel))
		if info, statErr := os.Stat(absTarget); statErr == nil && !info.IsDir() && info.Size() <= maxDiffBytes {
			if raw, rerr := os.ReadFile(absTarget); rerr == nil {
				var b strings.Builder
				fmt.Fprintf(&b, "--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", cleanRel, strings.Count(string(raw), "\n")+1)
				for _, line := range strings.Split(string(raw), "\n") {
					b.WriteByte('+')
					b.WriteString(line)
					b.WriteByte('\n')
				}
				text = b.String()
			}
		}
	}

	if len(text) > maxDiffBytes {
		text = text[:maxDiffBytes] + "\n... [diff truncated at 256 KB]\n"
	}
	return redact.Redact(text), nil
}

func parseBranchHeader(header string) string {
	header = strings.TrimSpace(header)
	if header == "" {
		return ""
	}
	for _, prefix := range []string{"No commits yet on ", "Initial commit on "} {
		if strings.HasPrefix(header, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(header, prefix))
		}
	}
	if strings.HasPrefix(header, "HEAD ") || header == "HEAD" {
		return "HEAD"
	}
	if idx := strings.Index(header, "..."); idx >= 0 {
		return strings.TrimSpace(header[:idx])
	}
	if idx := strings.IndexByte(header, ' '); idx >= 0 {
		return strings.TrimSpace(header[:idx])
	}
	return header
}

// ListGitLog returns the workspace's git commit graph across all branches/tags in date order.
// When dir is a subdirectory of a git repo, history is scoped strictly to commits touching dir.
func ListGitLog(dir string, limit int) ([]GitCommit, error) {
	if limit <= 0 {
		limit = defaultLogLimit
	}
	if limit > maxGitLogLimit {
		limit = maxGitLogLimit
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()

	absDir, _, relPrefix, ok := resolveGitScope(ctx, dir)
	if !ok {
		return []GitCommit{}, nil
	}

	args := []string{
		"log",
		"--all",
		"--date-order",
		fmt.Sprintf("-n%d", limit),
		"--format=%H%x1f%h%x1f%P%x1f%an%x1f%aI%x1f%D%x1f%s%x1e",
	}
	if relPrefix != "" {
		args = append(args, "--", ".")
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = absDir
	out, err := cmd.Output()
	if err != nil {
		return []GitCommit{}, nil
	}

	rawRecords := strings.Split(string(out), "\x1e")
	commits := make([]GitCommit, 0, len(rawRecords))
	for _, rec := range rawRecords {
		rec = strings.TrimLeft(rec, "\r\n")
		if rec == "" {
			continue
		}
		parts := strings.Split(rec, "\x1f")
		if len(parts) < 7 {
			continue
		}
		hash := strings.TrimSpace(parts[0])
		if hash == "" {
			continue
		}
		var parents []string
		if pStr := strings.TrimSpace(parts[2]); pStr != "" {
			parents = strings.Fields(pStr)
		} else {
			parents = []string{}
		}

		refs, isHead := parseCommitRefs(parts[5])
		commits = append(commits, GitCommit{
			Hash:      hash,
			ShortHash: strings.TrimSpace(parts[1]),
			Parents:   parents,
			Author:    redact.Redact(strings.TrimSpace(parts[3])),
			Date:      strings.TrimSpace(parts[4]),
			Refs:      refs,
			IsHead:    isHead,
			Subject:   redact.Redact(strings.TrimSpace(parts[6])),
		})
	}
	return commits, nil
}

func parseCommitRefs(raw string) ([]string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	isHead := false
	var refs []string
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if item == "HEAD" {
			isHead = true
			refs = append(refs, "HEAD")
			continue
		}
		if strings.HasPrefix(item, "HEAD -> ") {
			isHead = true
			branch := strings.TrimSpace(strings.TrimPrefix(item, "HEAD -> "))
			if branch != "" {
				refs = append(refs, branch)
			}
			continue
		}
		refs = append(refs, item)
	}
	return refs, isHead
}

// ReadGitCommit returns full commit metadata, per-file diff stats, and a redacted unified diff
// (for the whole commit or one workspace-relative file).
func ReadGitCommit(dir, hash, relPath string) (GitCommitDetail, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return GitCommitDetail{}, fmt.Errorf("workspace directory not set")
	}
	hash = strings.TrimSpace(hash)
	if !validGitHashRe.MatchString(hash) {
		return GitCommitDetail{}, fmt.Errorf("invalid commit hash %q", hash)
	}

	cleanRel := ""
	if strings.TrimSpace(relPath) != "" {
		relPath = strings.TrimSpace(relPath)
		if filepath.IsAbs(relPath) {
			return GitCommitDetail{}, fmt.Errorf("file path must be relative to workspace")
		}
		cleaned := filepath.Clean(relPath)
		if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			return GitCommitDetail{}, fmt.Errorf("file path escapes workspace")
		}
		cleanRel = filepath.ToSlash(cleaned)
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()

	_, gitRoot, relPrefix, ok := resolveGitScope(ctx, dir)
	if !ok {
		return GitCommitDetail{}, fmt.Errorf("not a git repository")
	}

	// 1. Metadata + body
	metaCmd := exec.CommandContext(
		ctx,
		"git",
		"show",
		"-s",
		"--format=%H%x1f%h%x1f%an%x1f%aI%x1f%D%x1f%s%x1f%b",
		hash,
	)
	metaCmd.Dir = gitRoot
	metaOut, err := metaCmd.Output()
	if err != nil {
		return GitCommitDetail{}, fmt.Errorf("read commit %s: %w", hash, err)
	}
	parts := strings.Split(string(metaOut), "\x1f")
	if len(parts) < 7 {
		return GitCommitDetail{}, fmt.Errorf("malformed git commit metadata")
	}
	refs, _ := parseCommitRefs(parts[4])

	// 2. Changed files + numstat (scoped to relPrefix if in subdirectory)
	scopePath := ""
	if relPrefix != "" {
		scopePath = strings.TrimSuffix(relPrefix, "/")
	}

	statusMap := map[string]string{}
	stArgs := []string{"show", "--format=", "--name-status", hash}
	if scopePath != "" {
		stArgs = append(stArgs, "--", scopePath)
	}
	stCmd := exec.CommandContext(ctx, "git", stArgs...)
	stCmd.Dir = gitRoot
	if stOut, serr := stCmd.Output(); serr == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(stOut)), "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) < 2 {
				continue
			}
			code := strings.TrimSpace(fields[0])
			if len(code) > 1 {
				code = code[:1]
			}
			p := filepath.ToSlash(strings.TrimSpace(fields[len(fields)-1]))
			if p != "" {
				statusMap[p] = code
			}
		}
	}

	var files []GitFile
	nsArgs := []string{"show", "--format=", "--numstat", hash}
	if scopePath != "" {
		nsArgs = append(nsArgs, "--", scopePath)
	}
	nsCmd := exec.CommandContext(ctx, "git", nsArgs...)
	nsCmd.Dir = gitRoot
	if nsOut, nerr := nsCmd.Output(); nerr == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(nsOut)), "\n") {
			fields := strings.Split(line, "\t")
			if len(fields) < 3 {
				continue
			}
			adds, _ := strconv.Atoi(fields[0])
			dels, _ := strconv.Atoi(fields[1])
			p := filepath.ToSlash(strings.TrimSpace(fields[2]))
			st := statusMap[p]
			if st == "" {
				st = "M"
			}
			display := p
			if relPrefix != "" {
				if !strings.HasPrefix(p, relPrefix) {
					continue
				}
				display = strings.TrimPrefix(p, relPrefix)
			}
			files = append(files, GitFile{
				Path:      display,
				Status:    st,
				Additions: adds,
				Deletions: dels,
			})
		}
	}
	if files == nil {
		files = []GitFile{}
	}

	// 3. Unified diff (scoped to cleanRel or subdirectory)
	diffArgs := []string{"show", "--no-color", "--format=", hash}
	if cleanRel != "" {
		diffArgs = append(diffArgs, "--", relPrefix+cleanRel)
	} else if scopePath != "" {
		diffArgs = append(diffArgs, "--", scopePath)
	}
	diffCmd := exec.CommandContext(ctx, "git", diffArgs...)
	diffCmd.Dir = gitRoot
	diffOut, _ := diffCmd.Output()
	diffText := string(diffOut)
	if len(diffText) > maxDiffBytes {
		diffText = diffText[:maxDiffBytes] + "\n... [diff truncated at 256 KB]\n"
	}

	return GitCommitDetail{
		Hash:      strings.TrimSpace(parts[0]),
		ShortHash: strings.TrimSpace(parts[1]),
		Author:    redact.Redact(strings.TrimSpace(parts[2])),
		Date:      strings.TrimSpace(parts[3]),
		Refs:      refs,
		Subject:   redact.Redact(strings.TrimSpace(parts[5])),
		Body:      redact.Redact(strings.TrimSpace(parts[6])),
		Files:     files,
		Diff:      redact.Redact(diffText),
	}, nil
}

func validateWorkspaceRelGitPath(dir, relPath string) (string, string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", "", fmt.Errorf("workspace directory not set")
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return "", "", fmt.Errorf("resolve workspace: %w", err)
	}
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return absRoot, "", nil
	}
	if filepath.IsAbs(relPath) {
		return "", "", fmt.Errorf("file path must be relative to workspace")
	}
	cleaned := filepath.Clean(relPath)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("file path escapes workspace")
	}
	absTarget := filepath.Join(absRoot, cleaned)
	if absTarget != absRoot && !strings.HasPrefix(absTarget, absRoot+string(filepath.Separator)) {
		return "", "", fmt.Errorf("file path escapes workspace")
	}
	return absRoot, filepath.ToSlash(cleaned), nil
}

// StageGitFile stages a workspace-relative file (or all changes inside dir when relPath is empty).
func StageGitFile(dir, relPath string) error {
	absRoot, cleanRel, err := validateWorkspaceRelGitPath(dir, relPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()
	_, gitRoot, relPrefix, ok := resolveGitScope(ctx, absRoot)
	if !ok {
		return fmt.Errorf("not a git repository")
	}
	target := "."
	if cleanRel != "" {
		target = relPrefix + cleanRel
	} else if relPrefix != "" {
		target = strings.TrimSuffix(relPrefix, "/")
	}
	cmd := exec.CommandContext(ctx, "git", "add", "--", target)
	cmd.Dir = gitRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git add: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// UnstageGitFile unstages a workspace-relative file (or all staged changes inside dir when relPath is empty).
func UnstageGitFile(dir, relPath string) error {
	absRoot, cleanRel, err := validateWorkspaceRelGitPath(dir, relPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()
	_, gitRoot, relPrefix, ok := resolveGitScope(ctx, absRoot)
	if !ok {
		return fmt.Errorf("not a git repository")
	}
	target := "."
	if cleanRel != "" {
		target = relPrefix + cleanRel
	} else if relPrefix != "" {
		target = strings.TrimSuffix(relPrefix, "/")
	}
	cmd := exec.CommandContext(ctx, "git", "restore", "--staged", "--", target)
	cmd.Dir = gitRoot
	if _, err := cmd.CombinedOutput(); err != nil {
		fb := exec.CommandContext(ctx, "git", "reset", "HEAD", "--", target)
		fb.Dir = gitRoot
		if out, ferr := fb.CombinedOutput(); ferr != nil {
			return fmt.Errorf("git unstage: %s", strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// DiscardGitFile discards unstaged edits on a specific workspace-relative file (or deletes it if untracked).
func DiscardGitFile(dir, relPath string) error {
	if strings.TrimSpace(relPath) == "" {
		return fmt.Errorf("file path is required to discard changes")
	}
	absRoot, cleanRel, err := validateWorkspaceRelGitPath(dir, relPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()
	absDir, gitRoot, relPrefix, ok := resolveGitScope(ctx, absRoot)
	if !ok {
		return fmt.Errorf("not a git repository")
	}
	target := relPrefix + cleanRel

	// Check if file is tracked in HEAD/index.
	ls := exec.CommandContext(ctx, "git", "ls-files", "--error-unmatch", "--", target)
	ls.Dir = gitRoot
	if lsErr := ls.Run(); lsErr != nil {
		// Untracked file: delete safely within workspace.
		absFile := filepath.Join(absDir, filepath.FromSlash(cleanRel))
		if realRoot, rerr := filepath.EvalSymlinks(absDir); rerr == nil {
			if realFile, ferr := filepath.EvalSymlinks(absFile); ferr == nil {
				rrel, relErr := filepath.Rel(realRoot, realFile)
				if relErr != nil || strings.HasPrefix(rrel, "..") || filepath.IsAbs(rrel) {
					return fmt.Errorf("file escapes workspace via symlink")
				}
			}
		}
		if err := os.Remove(absFile); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove untracked file: %w", err)
		}
		return nil
	}

	cmd := exec.CommandContext(ctx, "git", "checkout", "--", target)
	cmd.Dir = gitRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git discard: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
