package agent

import (
	"context"
	"errors"
	"fmt"
	"mobius/pkg/agentctx"
	"mobius/pkg/events"
	"mobius/pkg/llm"
	"mobius/pkg/sensors"
	"net"
	"strings"
	"time"
)

var llmRetryBackoff = 1500 * time.Millisecond

// Run executes the multi-step ReAct loop for userInstruction against c,
// enforcing step, cost, and timeout limits and returning the final assistant reply.
func (a *Agent) Run(ctx context.Context, c *agentctx.ConversationContext, userInstruction string) (string, error) {
	return a.RunObserved(ctx, c, userInstruction, RunObserver{})
}

// RunObserver records tool starts and completed steps synchronously. An error
// from either callback stops the run before it can execute more tools.
type RunObserver struct {
	Append    func(context.Context, []events.Event) error
	AfterStep func(context.Context, int, []llm.Message, []events.Event) error
}

// RunObserved runs the agent loop with optional persistence callbacks.
func (a *Agent) RunObserved(ctx context.Context, c *agentctx.ConversationContext, userInstruction string, observer RunObserver) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, a.timeout)
	defer cancel()

	trimmedGoal := strings.TrimSpace(userInstruction)
	if trimmedGoal == "" {
		if !a.HasPendingNotes() {
			return "", nil
		}
	} else {
		c.AddUserMessage(userInstruction)
		event := events.Event{ThreadID: a.threadID, Type: events.EventUserMessage, Content: userInstruction}
		if observer.Append != nil {
			if err := observer.Append(ctx, []events.Event{event}); err != nil {
				return "", fmt.Errorf("save user message: %w", err)
			}
		} else if a.events != nil {
			_ = a.events.Append(ctx, event)
		}
		a.emitLine("[Goal] %s\n\n", userInstruction)
	}

	consecutiveSensorFailures := 0
	const maxSensorRetries = 3

	for step := 1; step <= a.maxSteps; step++ {
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("agent interrupted: %w", err)
		}

		for _, note := range a.drainNotes() {
			c.AddUserMessage(note)
		}
		var batch []events.Event
		record := func(event events.Event) {
			event.ThreadID, event.Step = a.threadID, step
			if observer.AfterStep != nil {
				batch = append(batch, event)
			} else if a.events != nil {
				_ = a.events.Append(ctx, event)
			}
		}
		complete := func() error {
			if observer.AfterStep == nil {
				return nil
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := observer.AfterStep(ctx, step, c.Messages(), batch); err != nil {
				return fmt.Errorf("save step %d: %w", step, err)
			}
			return nil
		}

		currentTokenCount := agentctx.EstimateConversationTokens(c.Messages())
		if a.compactor != nil && a.compactor.ShouldCompact(currentTokenCount) {
			a.emitLine("[Step %d/%d] Summarizing...\n", step, a.maxSteps)
			if err := a.compactor.Compact(ctx, c); err != nil {
				a.emitLine("[Compaction] skipped: %v\n", err)
			}
		}

		a.emitLine("[Step %d/%d] Thinking...\n", step, a.maxSteps)

		a.mu.RLock()
		model := a.model
		provider := a.provider
		sensorReg := a.sensorRegistry
		tracker := a.tracker
		streamHook := a.streamHook
		toolDefs := a.toolDefs
		a.mu.RUnlock()

		req := &llm.ChatRequest{
			Model:   model,
			Message: c.Messages(),
			Tools:   toolDefs,
		}

		var onStream llm.StreamCallback
		if streamHook != nil {
			onStream = llm.StreamCallback(streamHook)
		}
		resp, err := a.generateWithRetry(ctx, step, provider, req, onStream)
		if err != nil {
			return "", fmt.Errorf("step %d LLM call failed: %w", step, err)
		}

		if tracker != nil {
			tracker.Add(resp.Usage)
			// 2. Check if we exceeded max allowed cost
			if err := tracker.Check(); err != nil {
				return "", fmt.Errorf("step %d aborted by budget: %w", step, err)
			}
			// 3. Print live status
			a.emitLine("%s\n\n", tracker.Status())
		}

		c.AddAssistantMessage(resp.Content, resp.ToolCalls)
		if resp.Content != "" {
			a.emitLine("[Thought]\n%s\n\n", resp.Content)
		}

		record(events.Event{Type: events.EventAssistantMessage, Content: resp.Content, ToolCalls: resp.ToolCalls, Usage: &resp.Usage})

		if len(resp.ToolCalls) == 0 {
			// If verification checks are active and we had sensor failures, guard against premature completion
			if sensorReg != nil && sensorReg.Count() > 0 && consecutiveSensorFailures > 0 {
				a.emitLine("[Sensor] Validating before completion...\n")
				verdicts := sensorReg.RunAll(ctx)
				var stillFailing []sensors.Verdict
				for _, v := range verdicts {
					if !v.Passed {
						stillFailing = append(stillFailing, v)
					}
				}
				if len(stillFailing) > 0 {
					consecutiveSensorFailures++
					if consecutiveSensorFailures <= maxSensorRetries {
						sensorMsg := "[Verification Incomplete] You cannot conclude the task because verification checks are currently failing:\n\n" + formatSensorFailures(stillFailing)
						a.emitLine("%s\n\n", sensorMsg)
						c.AddUserMessage(sensorMsg)
						record(events.Event{Type: events.EventSensorResult, Content: sensorMsg})
						if err := complete(); err != nil {
							return "", err
						}
						continue
					}
				}
			}

			if notes := a.drainNotes(); len(notes) > 0 {
				for _, note := range notes {
					c.AddUserMessage(note)
				}
				if err := complete(); err != nil {
					return "", err
				}
				continue
			}
			if err := complete(); err != nil {
				return "", err
			}

			return resp.Content, nil
		}

		calls := resp.ToolCalls
		if limit := a.toolCallBudget(step); limit > 0 && len(calls) > limit {
			calls = calls[:limit]
		}
		starts := make([]events.Event, 0, len(calls))
		for _, call := range calls {
			starts = append(starts, events.Event{
				ThreadID: a.threadID, Step: step, Type: events.EventToolStarted,
				ToolCallID: call.ID, ToolName: call.Function.Name, ToolArgs: call.Function.Arguments,
			})
		}
		if observer.Append != nil {
			if err := observer.Append(ctx, starts); err != nil {
				return "", fmt.Errorf("save tool starts at step %d: %w", step, err)
			}
		} else {
			for _, event := range starts {
				record(event)
			}
		}
		fileModified := a.runToolCalls(ctx, c, step, resp.ToolCalls, record)

		// Self-healing sensor verification
		if fileModified && sensorReg != nil && sensorReg.Count() > 0 {
			a.emitLine("[Sensor] Running verification checks...\n")
			verdicts := sensorReg.RunAll(ctx)
			var failed []sensors.Verdict
			for _, v := range verdicts {
				if !v.Passed {
					failed = append(failed, v)
				}
			}

			if len(failed) > 0 {
				consecutiveSensorFailures++
				sensorMsg := formatSensorFailures(failed)
				a.emitLine("%s\n\n", sensorMsg)

				if consecutiveSensorFailures >= maxSensorRetries {
					sensorMsg += fmt.Sprintf("\n\n[Warning] Sensor check has failed %d consecutive times. Please carefully rethink your changes.", consecutiveSensorFailures)
				}

				c.AddUserMessage(sensorMsg)
				record(events.Event{Type: events.EventSensorResult, Content: sensorMsg})
			} else {
				consecutiveSensorFailures = 0
				verification := fmt.Sprintf("All %d verification checks passed.", len(verdicts))
				a.emitLine("[Sensor] %s\n\n", verification)
				record(events.Event{Type: events.EventSensorResult, Content: verification})
			}
		}
		if err := complete(); err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("agent reached maximum step budget (%d steps)", a.maxSteps)
}

func (a *Agent) generateWithRetry(ctx context.Context, step int, provider llm.Provider, req *llm.ChatRequest, onStream llm.StreamCallback) (*llm.ChatResponse, error) {
	resp, err := llm.GenerateWithStream(ctx, provider, req, onStream)
	if err == nil || !isTransientLLMError(ctx, err) {
		return resp, err
	}
	a.emitLine("[Step %d/%d] Stream stalled (%v), retrying once...\n", step, a.maxSteps, err)
	if llmRetryBackoff > 0 {
		timer := time.NewTimer(llmRetryBackoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}
	return llm.GenerateWithStream(ctx, provider, req, onStream)
}

func isTransientLLMError(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	if errors.Is(err, llm.ErrStreamIdle) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	msg := err.Error()
	for _, code := range []string{"status 429", "status 502", "status 503", "status 504"} {
		if strings.Contains(msg, code) {
			return true
		}
	}
	return false
}

func formatSensorFailures(failed []sensors.Verdict) string {
	var sb strings.Builder
	sb.WriteString("[Automatic Sensor Check Failed]\n")
	for _, v := range failed {
		name := v.SensorName
		if name == "" {
			name = "verification"
		}
		fmt.Fprintf(&sb, "Sensor: %s\nOutput:\n%s\n", name, strings.TrimSpace(v.Output))
	}
	sb.WriteString("\nThe code did not compile or pass verification. Please inspect the compiler/test error above and fix the issue before proceeding.")
	return sb.String()
}
