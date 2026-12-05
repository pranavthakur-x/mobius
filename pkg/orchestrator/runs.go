package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/agentctx"
	"mobius/pkg/events"
	"mobius/pkg/llm"
)

func runObserver(run *runstore.Run) agent.RunObserver {
	base := run.Step
	return agent.RunObserver{
		Append: func(ctx context.Context, batch []events.Event) error {
			for i := range batch {
				batch[i].Step += base
				batch[i].ThreadID = run.ThreadID
			}
			return run.AppendAgentEvents(ctx, batch)
		},
		AfterStep: func(ctx context.Context, step int, messages []llm.Message, batch []events.Event) error {
			for i := range batch {
				batch[i].Step += base
				batch[i].ThreadID = run.ThreadID
			}
			return run.Checkpoint(ctx, base+step, messages, batch)
		},
	}
}

func finishTrackedRun(run *runstore.Run, runErr error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	status, detail := "completed", "Worker finished."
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
	run, err := runstore.Resume(ctx, workspace, id)
	if err != nil {
		return "", err
	}
	return w.continueRun(ctx, run, false)
}

// ContinueStoredRun resumes a run through the CLI's shared database.
func (w *Workspace) ContinueStoredRun(ctx context.Context, store *runstore.Store, id string, allowModelChange bool) (string, error) {
	run, err := store.Resume(ctx, id)
	if err != nil {
		return "", err
	}
	return w.continueRun(ctx, run, allowModelChange)
}

// ContinueStoredOrchestration restores the coordinator decision and either
// resumes its saved worker checkpoint or dispatches the saved decision.
func (w *Workspace) ContinueStoredOrchestration(ctx context.Context, store *runstore.Store, record runstore.Orchestration) (string, error) {
	if store == nil {
		return "", fmt.Errorf("run store is required")
	}
	if record.WorkerRunID != "" {
		if record.Status == "completed" {
			return record.WorkerResult, nil
		}
		return w.ContinueStoredRun(ctx, store, record.WorkerRunID, false)
	}
	if record.Status == "replied" {
		return record.Reply, nil
	}
	if record.Status == "queued" {
		return "", fmt.Errorf("orchestration %s was already queued onto an active worker run and cannot be re-dispatched", record.ID)
	}
	tracked := &trackedRequest{
		Record: runstore.Record{ChatID: record.ChatID, OrchestrationID: record.ID, Workspace: record.Workspace, Request: record.UserInput},
		store:  store,
	}
	if record.DecisionJSON == "" {
		result, err := w.handle(ctx, record.UserInput, DispatchSync, tracked)
		return result.Reply, err
	}
	var decision Decision
	if err := json.Unmarshal([]byte(record.DecisionJSON), &decision); err != nil {
		return "", fmt.Errorf("read saved orchestration decision: %w", err)
	}
	if decision.Action == "reply" {
		if err := store.FinishRouting(ctx, record.ID, "replied", record.Reply, ""); err != nil {
			return "", err
		}
		return record.Reply, nil
	}
	if decision.Action != "delegate" {
		return "", fmt.Errorf("saved orchestration has unsupported action %q", decision.Action)
	}
	result, err := w.dispatchTask(ctx, decision.TeamID, decision.RoleID, decision.Task, record.Reply, DispatchSync, tracked)
	return result.Reply, err
}

func (w *Workspace) continueRun(ctx context.Context, run *runstore.Run, allowModelChange bool) (string, error) {
	claimed := false
	defer func() {
		run.Close()
		if claimed {
			w.manager.Release(run.TeamID, run.RoleID)
		}
	}()
	worker, ok := w.manager.WorkerFor(run.TeamID, run.RoleID)
	if !ok {
		return "", fmt.Errorf("saved worker %s/%s is unavailable", run.TeamID, run.RoleID)
	}
	if !allowModelChange && worker.Session.Agent.GetModel() != run.Model {
		return "", fmt.Errorf("run requires model %q; the current model is %q", run.Model, worker.Session.Agent.GetModel())
	}
	if len(run.Messages) == 0 {
		return "", fmt.Errorf("run %s has no saved conversation", run.ID)
	}
	if !w.manager.TryClaim(run.TeamID, run.RoleID) {
		return "", fmt.Errorf("saved worker is busy")
	}
	claimed = true
	if run.Isolation == runstore.IsolationWorktree {
		restoreWorkspace, err := worker.Session.Agent.BindWorkspace(run.ExecutionWorkspace)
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
	if err := run.MarkResumed(ctx, worker.Session.Agent.GetModel(), note); err != nil {
		return "", err
	}
	conversation := agentctx.NewConversationContext("")
	conversation.SetMessages(run.Messages)
	answer, err := worker.Session.Agent.RunObserved(ctx, conversation, note, runObserver(run))
	return answer, errors.Join(err, finishTrackedRun(run, err))
}
