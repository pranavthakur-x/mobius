//go:build unix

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
	"syscall"
	"time"

	"github.com/creack/pty"
)

const maxTerminalScrollback = 64 * 1024

type ptyInstance struct {
	meta    TerminalSession
	ptmx    *os.File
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
	ptmx := p.ptmx
	cmd := p.cmd
	p.mu.Unlock()

	if ptmx != nil {
		_ = ptmx.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}

// TerminalManager manages multiple concurrent real PTY shell sessions.
type TerminalManager struct {
	mu      sync.RWMutex
	seq     atomic.Uint64
	counter atomic.Uint64
	terms   map[string]*ptyInstance
}

// NewTerminalManager creates an empty PTY manager.
func NewTerminalManager() *TerminalManager {
	return &TerminalManager{
		terms: make(map[string]*ptyInstance),
	}
}

func detectShell() string {
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
	}
	for _, cand := range []string{"/bin/bash", "/usr/bin/bash", "/bin/zsh", "/bin/sh"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

// Create spawns a new interactive PTY shell rooted at workDir.
func (m *TerminalManager) Create(
	workDir string,
	cols, rows int,
	onOutput func(termID, data string),
	onExit func(termID string, exitCode int),
) (TerminalSession, error) {
	workDir = strings.TrimSpace(workDir)
	if workDir == "" {
		workDir = "."
	}
	if cols < 10 {
		cols = 80
	}
	if rows < 4 {
		rows = 24
	}

	shell := detectShell()
	shellName := filepath.Base(shell)
	num := m.counter.Add(1)
	termID := fmt.Sprintf("term_%d_%d", time.Now().UnixNano(), m.seq.Add(1))

	cmd := exec.Command(shell)
	cmd.Dir = workDir
	env := append([]string(nil), os.Environ()...)
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	cmd.Env = env

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
	if err != nil {
		return TerminalSession{}, fmt.Errorf("start pty (%s): %w", shell, err)
	}

	inst := &ptyInstance{
		meta: TerminalSession{
			ID:        termID,
			Title:     fmt.Sprintf("%s %d", shellName, num),
			Shell:     shellName,
			WorkDir:   workDir,
			CreatedAt: time.Now().UTC(),
		},
		ptmx: ptmx,
		cmd:  cmd,
	}

	m.mu.Lock()
	m.terms[termID] = inst
	m.mu.Unlock()

	// Pump PTY stdout/stderr live to subscribers + bounded scrollback buffer.
	go func() {
		buf := make([]byte, 4096)
		for {
			n, rerr := ptmx.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				inst.appendScrollback(chunk)
				if onOutput != nil {
					onOutput(termID, string(chunk))
				}
			}
			if rerr != nil {
				if rerr != io.EOF {
					_ = rerr
				}
				break
			}
		}
	}()

	// Wait for shell process exit and emit terminal_exit cleanly.
	go func() {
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

// Write sends raw terminal input bytes (keystrokes, control sequences) to termID.
func (m *TerminalManager) Write(termID, data string) error {
	m.mu.RLock()
	inst, ok := m.terms[termID]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("terminal %q not found", termID)
	}
	inst.mu.Lock()
	ptmx := inst.ptmx
	closed := inst.closed
	inst.mu.Unlock()
	if closed || ptmx == nil {
		return fmt.Errorf("terminal %q is closed", termID)
	}
	_, err := ptmx.Write([]byte(data))
	return err
}

// Resize updates the PTY window size (cols x rows).
func (m *TerminalManager) Resize(termID string, cols, rows int) error {
	if cols < 2 || rows < 2 {
		return nil
	}
	m.mu.RLock()
	inst, ok := m.terms[termID]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("terminal %q not found", termID)
	}
	inst.mu.Lock()
	ptmx := inst.ptmx
	closed := inst.closed
	inst.mu.Unlock()
	if closed || ptmx == nil {
		return nil
	}
	return pty.Setsize(ptmx, &pty.Winsize{
		Cols: uint16(cols),
		Rows: uint16(rows),
	})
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

// CloseAll terminates every open PTY shell cleanly.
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
