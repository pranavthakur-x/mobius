package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/agentctx"
	"mobius/pkg/llm"
)

func runObserver(run *runstore.Run) agent.RunObserver {
	base := run.Step
	return agent.RunObserver{
		BeforeTools: func(ctx context.Context, step int, calls []llm.ToolCall) error {
			events := make([]runstore.Event, 0, len(calls))
			for _, call := range calls {
				events = append(events, runstore.Event{Step: base + step, Kind: "tool_started", Text: describeCall(call)})
			}
			return run.Append(ctx, events)
		},
		AfterStep: func(ctx context.Context, step int, messages []llm.Message, tools []agent.ToolObservation, verification string) error {
			step += base
			var events []runstore.Event
			for _, tool := range tools {
				kind := "tool_finished"
				if tool.Error != "" {
					kind = "tool_failed"
				}
				events = append(events, runstore.Event{Step: step, Kind: kind, Text: describeCall(tool.Call) + "\n" + tool.Output})
				if tool.Error == "" && (tool.Call.Function.Name == "edit_file" || tool.Call.Function.Name == "write_file") {
					if path := callPath(tool.Call); path != "" {
						events = append(events, runstore.Event{Step: step, Kind: "file_changed", Text: path})
					}
				}
			}
			if verification != "" {
				events = append(events, runstore.Event{Step: step, Kind: "verification", Text: verification})
			}
			return run.Checkpoint(ctx, step, messages, events)
		},
	}
}

func callPath(call llm.ToolCall) string {
	var args struct {
		Path string `json:"path"`
	}
	if json.Unmarshal([]byte(call.Function.Arguments), &args) != nil {
		return ""
	}
	return args.Path
}

func describeCall(call llm.ToolCall) string {
	description := fmt.Sprintf("%s (%s)", call.Function.Name, call.ID)
	if path := callPath(call); path != "" {
		return description + " " + path
	}
	return description
}

func finishTrackedRun(run *runstore.Run, answer string, runErr error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	status, detail := "completed", answer
	if runErr != nil {
		status, detail = "failed", runErr.Error()
		uncertain, err := run.Uncertain(ctx)
		if err != nil || uncertain || errors.Is(runErr, context.Canceled) || errors.Is(runErr, context.DeadlineExceeded) {
			status = "interrupted"
		}
	}
	if err := run.Mark(ctx, status, detail); err != nil {
		return fmt.Errorf("save run status: %w", err)
	}
	return nil
}

// ContinueRun restores the saved role and conversation and asks the model for a new step.
func (w *Workspace) ContinueRun(ctx context.Context, workspace, id string) (string, error) {
	path, err := filepath.Abs(workspace)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	run, err := runstore.Resume(ctx, path, id)
	if err != nil {
		return "", err
	}
	defer run.Close()
	if run.Workspace != path {
		return "", fmt.Errorf("run belongs to workspace %q", run.Workspace)
	}
	worker, ok := w.manager.WorkerFor(run.TeamID, run.RoleID)
	if !ok {
		return "", fmt.Errorf("saved worker %s/%s is unavailable", run.TeamID, run.RoleID)
	}
	if worker.Session.Agent.GetModel() != run.Model {
		return "", fmt.Errorf("run requires model %q; the current model is %q", run.Model, worker.Session.Agent.GetModel())
	}
	if len(run.Messages) == 0 {
		return "", fmt.Errorf("run %s has no saved conversation", id)
	}
	if !w.manager.TryClaim(run.TeamID, run.RoleID) {
		return "", fmt.Errorf("saved worker is busy")
	}
	defer w.manager.Release(run.TeamID, run.RoleID)
	var restoreWorkspace func()
	if run.Isolation == runstore.IsolationWorktree {
		restoreWorkspace, err = worker.Session.Agent.BindWorkspace(run.ExecutionWorkspace)
		if err != nil {
			return "", fmt.Errorf("restore run worktree tools: %w", err)
		}
		defer restoreWorkspace()
	}
	uncertain, err := run.Uncertain(ctx)
	if err != nil {
		return "", err
	}
	note := "Continue the saved task from this checkpoint. Use the existing tool results and current workspace state."
	if run.Isolation == runstore.IsolationWorktree {
		note += " The saved isolated Git worktree is " + run.ExecutionWorkspace + ". Keep all file edits and shell commands inside it; use relative paths and do not change directories to the original repository."
	}
	if uncertain {
		note += " One or more tools started after the last checkpoint and their outcomes are unknown. Inspect the current workspace before editing. Do not repeat an edit or command whose effect may already be present."
	}
	if err := run.Mark(ctx, "running", note); err != nil {
		return "", err
	}
	conversation := agentctx.NewConversationContext("")
	conversation.SetMessages(run.Messages)
	answer, err := worker.Session.Agent.RunObserved(ctx, conversation, note, runObserver(run))
	return answer, errors.Join(err, finishTrackedRun(run, answer, err))
}
