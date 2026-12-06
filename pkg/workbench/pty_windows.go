//go:build windows

package workbench

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxTerminalScrollback = 64 * 1024

type ptyInstance struct {
	meta    TerminalSession
	stdin   io.WriteCloser
	cmd     *exec.Cmd
	mu      sync.Mutex
	closed  bool
	buf     []byte
	exited  bool
	exitErr int
}

func (p *ptyInstance) appendScrollback(chunk []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.buf = append(p.buf, chunk...)
	if len(p.buf) > maxTerminalScrollback {
		p.buf = append([]byte(nil), p.buf[len(p.buf)-maxTerminalScrollback:]...)
	}
}

func (p *ptyInstance) scrollback() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return string(p.buf)
}

func (p *ptyInstance) snapshot() TerminalSession {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.meta
	m.Exited = p.exited
	m.ExitCode = p.exitErr
	return m
}

func (p *ptyInstance) kill() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	stdin := p.stdin
	cmd := p.cmd
	p.mu.Unlock()

	if stdin != nil {
		_ = stdin.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// TerminalManager manages interactive shell sessions on Windows using piped stdio.
type TerminalManager struct {
	mu      sync.RWMutex
	seq     atomic.Uint64
	counter atomic.Uint64
	terms   map[string]*ptyInstance
}

// NewTerminalManager creates an empty terminal manager.
func NewTerminalManager() *TerminalManager {
	return &TerminalManager{
		terms: make(map[string]*ptyInstance),
	}
}

func detectWindowsShell() string {
	if sh := strings.TrimSpace(os.Getenv("COMSPEC")); sh != "" {
		return sh
	}
	return "cmd.exe"
}

// Create spawns an interactive shell rooted at workDir.
func (m *TerminalManager) Create(
	workDir string,
	_, _ int,
	onOutput func(termID, data string),
	onExit func(termID string, exitCode int),
) (TerminalSession, error) {
	workDir = strings.TrimSpace(workDir)
	if workDir == "" {
		workDir = "."
	}

	shell := detectWindowsShell()
	shellName := filepath.Base(shell)
	num := m.counter.Add(1)
	termID := fmt.Sprintf("term_%d_%d", time.Now().UnixNano(), m.seq.Add(1))

	cmd := exec.Command(shell)
	cmd.Dir = workDir
	cmd.Env = os.Environ()

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return TerminalSession{}, fmt.Errorf("stdin pipe (%s): %w", shell, err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return TerminalSession{}, fmt.Errorf("stdout pipe (%s): %w", shell, err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return TerminalSession{}, fmt.Errorf("stderr pipe (%s): %w", shell, err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return TerminalSession{}, fmt.Errorf("start shell (%s): %w", shell, err)
	}

	inst := &ptyInstance{
		meta: TerminalSession{
			ID:        termID,
			Title:     fmt.Sprintf("%s %d", shellName, num),
			Shell:     shellName,
			WorkDir:   workDir,
			CreatedAt: time.Now().UTC(),
		},
		stdin: stdin,
		cmd:   cmd,
	}

	m.mu.Lock()
	m.terms[termID] = inst
	m.mu.Unlock()

	pump := func(r io.Reader) {
		buf := make([]byte, 4096)
		for {
			n, rerr := r.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				inst.appendScrollback(chunk)
				if onOutput != nil {
					onOutput(termID, string(chunk))
				}
			}
			if rerr != nil {
				break
			}
		}
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); pump(stdout) }()
	go func() { defer wg.Done(); pump(stderr) }()

	go func() {
		wg.Wait()
		werr := cmd.Wait()
		code := 0
		if werr != nil {
			if exitErr, ok := werr.(*exec.ExitError); ok {
				code = exitErr.ExitCode()
			} else {
				code = 1
			}
		}
		inst.mu.Lock()
		inst.exited = true
		inst.exitErr = code
		inst.mu.Unlock()
		if onExit != nil {
			onExit(termID, code)
		}
	}()

	return inst.snapshot(), nil
}

// Write sends input bytes to termID.
func (m *TerminalManager) Write(termID, data string) error {
	m.mu.RLock()
	inst, ok := m.terms[termID]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("terminal %q not found", termID)
	}
	inst.mu.Lock()
	stdin := inst.stdin
	closed := inst.closed
	inst.mu.Unlock()
	if closed || stdin == nil {
		return fmt.Errorf("terminal %q is closed", termID)
	}
	_, err := stdin.Write([]byte(data))
	return err
}

// Resize is a no-op for piped Windows shells.
func (m *TerminalManager) Resize(termID string, _, _ int) error {
	m.mu.RLock()
	_, ok := m.terms[termID]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("terminal %q not found", termID)
	}
	return nil
}

// Scrollback returns recent buffered output for termID.
func (m *TerminalManager) Scrollback(termID string) string {
	m.mu.RLock()
	inst, ok := m.terms[termID]
	m.mu.RUnlock()
	if !ok {
		return ""
	}
	return inst.scrollback()
}

// List returns all active terminal sessions sorted by creation time.
func (m *TerminalManager) List() []TerminalSession {
	m.mu.RLock()
	out := make([]TerminalSession, 0, len(m.terms))
	for _, inst := range m.terms {
		out = append(out, inst.snapshot())
	}
	m.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// Close terminates one terminal session and removes it.
func (m *TerminalManager) Close(termID string) error {
	m.mu.Lock()
	inst, ok := m.terms[termID]
	if ok {
		delete(m.terms, termID)
	}
	m.mu.Unlock()
	if !ok {
		return nil
	}
	inst.kill()
	return nil
}

// CloseAll terminates every open shell cleanly.
func (m *TerminalManager) CloseAll() {
	m.mu.Lock()
	all := make([]*ptyInstance, 0, len(m.terms))
	for id, inst := range m.terms {
		all = append(all, inst)
		delete(m.terms, id)
	}
	m.mu.Unlock()
	for _, inst := range all {
		inst.kill()
	}
}
