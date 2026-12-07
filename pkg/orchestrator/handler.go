package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"mobius/internal/redact"
	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/llm"
)

// Handle routes user input through commands, mentions, or orchestrator decide.
func (w *Workspace) Handle(ctx context.Context, input string, mode DispatchMode) (DispatchResult, error) {
	return w.handle(ctx, input, mode, nil)
}

// HandleTracked handles a chat turn and persists any dispatched worker run.
func (w *Workspace) HandleTracked(ctx context.Context, input string, mode DispatchMode, chatID, workspace string) (DispatchResult, error) {
	return w.HandleStored(ctx, input, mode, chatID, workspace, nil)
}

// HandleStored persists delegated runs in the supplied workspace store.
func (w *Workspace) HandleStored(ctx context.Context, input string, mode DispatchMode, chatID, workspace string, store *runstore.Store) (DispatchResult, error) {
	request := &trackedRequest{Record: runstore.Record{ChatID: chatID, Workspace: workspace, Request: input}, store: store}
	return w.handle(ctx, input, mode, request)
}

type trackedRequest struct {
	runstore.Record
	store *runstore.Store
}

func (w *Workspace) handle(ctx context.Context, input string, mode DispatchMode, record *trackedRequest) (DispatchResult, error) {
	pc := parseInput(input, w.manager)
	if record != nil && record.store != nil && record.ChatID != "" && record.OrchestrationID == "" && strings.TrimSpace(input) != "" {
		switch pc.kind {
		case cmdNone, cmdMention, cmdTeamLead:
			id, err := record.store.StartOrchestration(ctx, record.ChatID, record.Workspace, input)
			if err != nil {
				return DispatchResult{}, err
			}
			record.OrchestrationID = id
		}
	}
	res, err := w.route(ctx, input, pc, mode, record)
	if record != nil && record.OrchestrationID != "" {
		var saveErr error
		switch {
		case err != nil && res.Kind != KindDelegate && ctx.Err() == nil:
			saveErr = record.store.FinishRouting(ctx, record.OrchestrationID, "failed", "", err.Error())
		case err == nil && res.Kind == KindCommand: // A resumed record from an older build may be a command.
			saveErr = record.store.FinishRouting(ctx, record.OrchestrationID, "replied", res.Reply, "")
		}
		if saveErr != nil {
			err = errors.Join(err, fmt.Errorf("save orchestration outcome: %w", saveErr))
		}
	}
	if err == nil && res.Kind != KindCommand {
		w.rememberTurn(input, res.Reply)
	}
	return res, err
}

func (w *Workspace) rememberTurn(user, assistant string) {
	if strings.TrimSpace(user) != "" {
		if w.orchestrator != nil && w.orchestrator.Context != nil {
			w.orchestrator.Context.AddUserMessage(user)
		}
		w.recordRecent("user", user)
	}
	if strings.TrimSpace(assistant) != "" {
		if w.orchestrator != nil && w.orchestrator.Context != nil {
			w.orchestrator.Context.AddAssistantMessage(assistant, nil)
		}
		w.recordRecent("orchestrator", assistant)
	}
}

func (w *Workspace) route(ctx context.Context, input string, pc parsedCommand, mode DispatchMode, record *trackedRequest) (DispatchResult, error) {
	switch pc.kind {
	case cmdHelp:
		return DispatchResult{Kind: KindCommand, Reply: HelpText()}, nil
	case cmdTeams:
		return DispatchResult{Kind: KindCommand, Reply: w.manager.FormatTeamsList()}, nil
	case cmdReloadRoles:
		if err := w.manager.ReloadRoles(ctx); err != nil {
			return DispatchResult{}, err
		}
		return DispatchResult{Kind: KindCommand, Reply: "Roles reloaded."}, nil
	case cmdCreateTeam:
		if err := w.manager.CreateTeam(pc.deptID); err != nil {
			return DispatchResult{}, err
		}
		return DispatchResult{Kind: KindCommand, Reply: fmt.Sprintf("Created team %q.", pc.deptID)}, nil
	case cmdTell, cmdSteer:
		if _, err := w.manager.AddDirective(pc.teamID, pc.directive); err != nil {
			return DispatchResult{}, err
		}
		return DispatchResult{Kind: KindCommand, Reply: fmt.Sprintf("Recorded directive for team %q.", pc.teamID)}, nil
	case cmdMention:
		teamID, ok := w.manager.TeamForRole(pc.roleID)
		if !ok {
			return DispatchResult{}, fmt.Errorf("role %q is not on any team", pc.roleID)
		}
		if err := saveDecision(ctx, record, Decision{Action: "delegate", TeamID: teamID, RoleID: pc.roleID, Task: pc.task}); err != nil {
			return DispatchResult{}, err
		}
		return w.dispatchTask(ctx, teamID, pc.roleID, pc.task, "", mode, record)
	case cmdTeamLead:
		team, ok := w.manager.Team(pc.teamID)
		if !ok {
			return DispatchResult{}, fmt.Errorf("unknown team %q", pc.teamID)
		}
		if err := saveDecision(ctx, record, Decision{Action: "delegate", TeamID: team.ID, RoleID: team.DefaultLead, Task: pc.task}); err != nil {
			return DispatchResult{}, err
		}
		return w.dispatchTask(ctx, team.ID, team.DefaultLead, pc.task, "", mode, record)
	default:
		if strings.TrimSpace(input) == "" {
			return DispatchResult{}, fmt.Errorf("empty input")
		}
		workDir := ""
		if record != nil {
			workDir = record.Workspace
		}
		dec, err := w.DecideWithWorkspace(ctx, input, workDir)
		if err != nil {
			return DispatchResult{}, err
		}
		if err := saveDecision(ctx, record, dec); err != nil {
			return DispatchResult{}, err
		}
		switch dec.Action {
		case "reply":
			return DispatchResult{Kind: KindReply, Reply: dec.Reply}, nil
		case "delegate":
			reply := dec.Reply
			if reply == "" {
				reply = DelegateAck(dec.TeamID, dec.RoleID)
			}
			return w.dispatchTask(ctx, dec.TeamID, dec.RoleID, dec.Task, reply, mode, record)
		default:
			return DispatchResult{}, fmt.Errorf("unsupported action %q", dec.Action)
		}
	}
}

func saveDecision(ctx context.Context, record *trackedRequest, decision Decision) error {
	if record == nil || record.OrchestrationID == "" {
		return nil
	}
	reply := redact.Redact(decision.Reply)
	decision.Think, decision.Reply = "", ""
	decision.Task = redact.Redact(decision.Task)
	status := "decided"
	if decision.Action == "reply" {
		status = "replied"
	}
	raw, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	return record.store.SaveDecision(ctx, record.OrchestrationID, string(raw), reply, status)
}

func (w *Workspace) dispatchTask(ctx context.Context, teamID, roleID, task, ack string, mode DispatchMode, record *trackedRequest) (DispatchResult, error) {
	if err := w.manager.ValidateTarget(teamID, roleID); err != nil {
		return DispatchResult{}, err
	}
	worker, ok := w.manager.WorkerFor(teamID, roleID)
	if !ok {
		return DispatchResult{}, fmt.Errorf("worker not found")
	}

	queued := w.manager.TaskUserContent(teamID, task)
	claimed, err := w.manager.TryClaimWithTaskOrPushNoteContext(ctx, teamID, roleID, task, worker.Session.Agent, queued)
	if err != nil {
		return DispatchResult{}, err
	}
	if !claimed {
		reply := ack
		if reply == "" || reply == DelegateAck(teamID, roleID) {
			reply = fmt.Sprintf("Queued follow-up for %s.", worker.Name)
		}
		if record != nil && record.OrchestrationID != "" {
			if err := record.store.FinishRouting(ctx, record.OrchestrationID, "queued", reply, ""); err != nil {
				return DispatchResult{}, fmt.Errorf("save queued orchestration: %w", err)
			}
		}
		return DispatchResult{
			Kind:   KindDelegate,
			Reply:  reply,
			TeamID: teamID,
			RoleID: roleID,
		}, nil
	}

	conversation := worker.Session.Context
	var tracked *runstore.Run
	if record != nil {
		record.TeamID, record.RoleID, record.Task = teamID, roleID, queued
		record.Model = worker.Session.Agent.GetModel()
		record.Messages = append(conversation.Messages(), llm.Message{Role: llm.RoleUser, Content: queued})
		start := runstore.Start
		if record.store != nil {
			start = record.store.Start
		}
		var err error
		tracked, err = start(ctx, record.Record)
		if err != nil {
			w.manager.Release(teamID, roleID)
			return DispatchResult{}, err
		}
	}
	var restoreWorkspace func()
	if tracked != nil && tracked.Isolation == runstore.IsolationWorktree {
		restore, bindErr := worker.Session.Agent.BindWorkspace(tracked.ExecutionWorkspace)
		if bindErr != nil {
			if fallbackErr := tracked.FallBackToSharedWorkspace(ctx, "worker tools cannot be rebound: "+bindErr.Error()); fallbackErr != nil {
				failure := errors.Join(bindErr, fallbackErr)
				_ = finishTrackedRun(tracked, failure)
				tracked.Close()
				w.manager.Release(teamID, roleID)
				return DispatchResult{}, failure
			}
		} else {
			restoreWorkspace = restore
		}
	}
	if tracked != nil {
		conversation.SetMessages(tracked.Messages[:len(tracked.Messages)-1])
	}
	withRunID := func(reply string) string {
		if tracked != nil {
			if reply == "" {
				reply = "Run: " + tracked.ID
			} else {
				reply += "\nRun: " + tracked.ID
			}
			if tracked.Isolation == runstore.IsolationWorktree {
				reply += " · isolated changes: mobius runs diff " + tracked.ID + " · merge: mobius runs merge " + tracked.ID
			} else {
				reply += " · shared workspace lock"
			}
		}
		if record != nil && record.OrchestrationID != "" {
			reply += "\nOrchestration: " + record.OrchestrationID
		}
		return reply
	}

	run := func() WorkerResult {
		runCtx, cancelRun := context.WithCancel(w.ctx)
		stopWatch := context.AfterFunc(ctx, cancelRun)
		defer func() {
			stopWatch()
			cancelRun()
		}()

		var answer string
		var err error
		cleanup := func() {
			if restoreWorkspace != nil {
				restoreWorkspace()
			}
			if tracked != nil {
				tracked.Close()
			}
		}
		finished := false
		defer func() {
			if !finished {
				cleanup()
				w.manager.Release(teamID, roleID)
			}
		}()
		finalize := func() {
			if tracked != nil {
				err = errors.Join(err, finishTrackedRun(tracked, err))
				if err != nil {
					err = fmt.Errorf("run %s: %w", tracked.ID, err)
				}
			}
			cleanup()
			finished = true
		}
		userMsg := queued
		if tracked != nil && tracked.Isolation == runstore.IsolationWorktree {
			userMsg += "\n\nMobius has assigned this run an isolated Git worktree at " + tracked.ExecutionWorkspace + ". Keep all file edits and shell commands inside that workspace; use relative paths and do not change directories to the original repository."
		}
		continuation := false
		for {
			instruction := userMsg
			if continuation {
				instruction = ""
			}
			observer := agent.RunObserver{}
			if tracked != nil {
				observer = runObserver(tracked)
			}
			answer, err = worker.Session.Agent.RunObserved(runCtx, conversation, instruction, observer)
			if err != nil {
				w.manager.FinishWorkerRun(teamID, roleID, nil, finalize)
				break
			}
			if w.manager.FinishWorkerRun(teamID, roleID, worker.Session.Agent, finalize) {
				break
			}
			continuation = true
		}
		if err == nil && strings.TrimSpace(answer) != "" {
			w.recordRecent(teamID+"/"+roleID, answer)
		}
		return WorkerResult{Reply: answer, Err: err}
	}

	if mode == DispatchSync {
		result := run()
		reply := ack
		if reply == "" {
			reply = result.Reply
		}
		if result.Err != nil {
			return DispatchResult{Kind: KindDelegate, Reply: withRunID(reply), TeamID: teamID, RoleID: roleID}, result.Err
		}
		return DispatchResult{Kind: KindDelegate, Reply: withRunID(reply), TeamID: teamID, RoleID: roleID}, nil
	}

	done := make(chan WorkerResult, 1)
	go func() {
		defer close(done)
		done <- run()
	}()
	reply := ack
	if reply == "" {
		reply = DelegateAck(teamID, roleID)
	}
	return DispatchResult{
		Kind:   KindDelegate,
		Reply:  withRunID(reply),
		TeamID: teamID,
		RoleID: roleID,
		Done:   done,
	}, nil
}
