// Package testgit builds disposable repositories for integration tests.
package testgit

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func New(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	Run(t, dir, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n// initial\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	Snapshot(t, dir, "initial")
	return dir
}

// Snapshot records a fixture using Git plumbing inside the disposable repository.
func Snapshot(t *testing.T, dir, message string) {
	t.Helper()
	Run(t, dir, "add", "-A")
	tree := Run(t, dir, "write-tree")
	parents, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "HEAD").Output()
	if err != nil {
		parents = nil
	}
	headers := "tree " + tree + "\n"
	if parent := strings.TrimSpace(string(parents)); parent != "" {
		headers += "parent " + parent + "\n"
	}
	const identity = "Mobius Tests <mobius-test@example.invalid> 0 +0000\n"
	content := headers + "author " + identity + "committer " + identity + "\n" + message + "\n"
	cmd := exec.Command("git", "-C", dir, "hash-object", "-w", "-t", "commit", "--stdin")
	cmd.Stdin = strings.NewReader(content)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("write Git fixture: %v\n%s", err, output)
	}
	Run(t, dir, "update-ref", "refs/heads/main", strings.TrimSpace(string(output)))
}

func Run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimRight(string(output), "\n")
}
