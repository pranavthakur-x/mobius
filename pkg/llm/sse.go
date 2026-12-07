package llm

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

// errSSEStop signals readSSE to terminate cleanly without returning an error.
var errSSEStop = errors.New("sse stop")

// ErrStreamIdle indicates an SSE response stopped sending bytes past the idle timeout.
var ErrStreamIdle = errors.New("LLM stream stalled (idle timeout)")

// sseIdleTimeout is the maximum silence allowed between incoming SSE lines before
// aborting the stalled stream so the agent loop can retry cleanly.
var sseIdleTimeout = 60 * time.Second

// readSSE parses a Server-Sent Events stream using bufio.Reader (no 64KB line limit).
// Comments (lines starting with ':') are ignored; multi-line data fields are joined with '\n'.
// Any incoming line (including tool-call deltas, reasoning tokens, or keepalive comments)
// resets the idle watchdog; if the stream goes silent past sseIdleTimeout, r is closed to
// unblock the read and ErrStreamIdle is returned.
func readSSE(ctx context.Context, r io.Reader, handle func(event, data string) error) error {
	var timedOut atomic.Bool
	var resetCh chan struct{}
	if closer, ok := r.(io.Closer); ok && sseIdleTimeout > 0 {
		timeout := sseIdleTimeout
		resetCh = make(chan struct{}, 1)
		doneCh := make(chan struct{})
		defer close(doneCh)
		go func() {
			timer := time.NewTimer(timeout)
			defer timer.Stop()
			for {
				select {
				case <-doneCh:
					return
				case <-resetCh:
					if !timer.Stop() {
						select {
						case <-timer.C:
						default:
						}
					}
					timer.Reset(timeout)
				case <-ctx.Done():
					_ = closer.Close()
					return
				case <-timer.C:
					timedOut.Store(true)
					_ = closer.Close()
					return
				}
			}
		}()
	}

	br := bufio.NewReaderSize(r, 64*1024)
	var eventName string
	var dataLines []string

	dispatch := func() error {
		if len(dataLines) == 0 {
			eventName = ""
			return nil
		}
		ev := eventName
		data := strings.Join(dataLines, "\n")
		eventName = ""
		dataLines = dataLines[:0]
		return handle(ev, data)
	}

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, readErr := br.ReadString('\n')
		if len(line) > 0 && resetCh != nil {
			select {
			case resetCh <- struct{}{}:
			default:
			}
		}
		if readErr != nil && !errors.Is(readErr, io.EOF) {
			if timedOut.Load() {
				return ErrStreamIdle
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			return readErr
		}
		if line != "" {
			line = strings.TrimSuffix(line, "\n")
			line = strings.TrimSuffix(line, "\r")
			if line == "" {
				if err := dispatch(); err != nil {
					if errors.Is(err, errSSEStop) {
						return nil
					}
					return err
				}
			} else if !strings.HasPrefix(line, ":") {
				field, val, hasColon := strings.Cut(line, ":")
				if hasColon {
					val = strings.TrimPrefix(val, " ")
					switch field {
					case "event":
						eventName = val
					case "data":
						dataLines = append(dataLines, val)
					}
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			if err := dispatch(); err != nil && !errors.Is(err, errSSEStop) {
				return err
			}
			return nil
		}
	}
}
