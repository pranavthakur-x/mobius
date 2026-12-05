package workbench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"mobius/internal/redact"
)

const (
	terminalTimeout  = 30 * time.Second
	maxTerminalBytes = 128 * 1024
)

type limitedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() >= l.limit {
		l.truncated = true
		return len(p), nil
	}
	remain := l.limit - l.buf.Len()
	if len(p) > remain {
		l.buf.Write(p[:remain])
		l.truncated = true
		return len(p), nil
	}
	return l.buf.Write(p)
}

// RunWorkspaceCommand executes a shell command inside workDir with process-group isolation,
// bounded timeout/output, and secret redaction for the right-side Terminal pane.
func RunWorkspaceCommand(ctx context.Context, workDir, command string) (TerminalResult, error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return TerminalResult{}, fmt.Errorf("command cannot be empty")
	}
	workDir = strings.TrimSpace(workDir)
	if workDir == "" {
		return TerminalResult{}, fmt.Errorf("workspace directory not set")
	}

	runCtx, cancel := context.WithTimeout(ctx, terminalTimeout)
	defer cancel()

	cmd := exec.Command("sh", "-c", command)
	cmd.Dir = workDir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	out := &limitedBuffer{limit: maxTerminalBytes}
	cmd.Stdout = out
	cmd.Stderr = out

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return TerminalResult{}, fmt.Errorf("start command: %w", err)
	}

	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	var waitErr error
	select {
	case waitErr = <-done:
	case <-runCtx.Done():
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		<-done
		waitErr = runCtx.Err()
	}

	dur := time.Since(start)
	exitCode := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else if errors.Is(waitErr, context.DeadlineExceeded) {
			exitCode = 124
		} else {
			exitCode = 1
		}
	}

	text := out.buf.String()
	if out.truncated {
		text += "\n... [output truncated at 128 KB]\n"
	}
	if errors.Is(waitErr, context.DeadlineExceeded) {
		text += fmt.Sprintf("\n[timed out after %s]\n", terminalTimeout)
	}

	return TerminalResult{
		Command:    command,
		WorkDir:    workDir,
		Output:     redact.Redact(text),
		ExitCode:   exitCode,
		DurationMs: dur.Milliseconds(),
		Timestamp:  time.Now().UTC(),
	}, nil
}
