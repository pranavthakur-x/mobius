package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"mobius/internal/runstore"
	"mobius/pkg/agent"
	"mobius/pkg/llm"
	"strings"
)

// Handle routes user input through commands, mentions, or orchestrator decide.
func (w *Workspace) Handle(ctx context.Context, input string, mode DispatchMode) (DispatchResult, error) {
	return w.handle(ctx, input, mode, nil)
}

// HandleTracked handles a chat turn and persists any dispatched worker run.
func (w *Workspace) HandleTracked(ctx context.Context, input string, mode DispatchMode, chatID, workspace string) (DispatchResult, error) {
	return w.handle(ctx, input, mode, &runstore.Record{ChatID: chatID, Workspace: workspace, Request: input})
}

func (w *Workspace) handle(ctx context.Context, input string, mode DispatchMode, record *runstore.Record) (DispatchResult, error) {
	res, err := w.route(ctx, input, mode, record)
	if err == nil {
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

func (w *Workspace) route(ctx context.Context, input string, mode DispatchMode, record *runstore.Record) (DispatchResult, error) {
	pc := parseInput(input, w.manager)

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
		running, err := w.manager.AddDirective(pc.teamID, pc.directive)
		if err != nil {
			return DispatchResult{}, err
		}
		note := fmt.Sprintf("[Team directive] %s", pc.directive)
		for _, worker := range running {
			worker.Session.Agent.PushNote(note)
		}
		return DispatchResult{Kind: KindCommand, Reply: fmt.Sprintf("Recorded directive for team %q.", pc.teamID)}, nil
	case cmdMention:
		teamID, ok := w.manager.TeamForRole(pc.roleID)
		if !ok {
			return DispatchResult{}, fmt.Errorf("role %q is not on any team", pc.roleID)
		}
		return w.dispatchTask(ctx, teamID, pc.roleID, pc.task, "", mode, record)
	case cmdTeamLead:
		team, ok := w.manager.Team(pc.teamID)
		if !ok {
			return DispatchResult{}, fmt.Errorf("unknown team %q", pc.teamID)
		}
		return w.dispatchTask(ctx, team.ID, team.DefaultLead, pc.task, "", mode, record)
	case cmdDecide:
		dec, err := w.Decide(ctx, input)
		if err != nil {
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
	default:
		if pc.raw == "" {
			return DispatchResult{}, fmt.Errorf("empty input")
		}
		dec, err := w.Decide(ctx, input)
		if err != nil {
			return DispatchResult{}, err
		}
		if dec.Action == "reply" {
			return DispatchResult{Kind: KindReply, Reply: dec.Reply}, nil
		}
		reply := dec.Reply
		if reply == "" {
			reply = DelegateAck(dec.TeamID, dec.RoleID)
		}
		return w.dispatchTask(ctx, dec.TeamID, dec.RoleID, dec.Task, reply, mode, record)
	}
}

func (w *Workspace) dispatchTask(ctx context.Context, teamID, roleID, task, ack string, mode DispatchMode, record *runstore.Record) (DispatchResult, error) {
	if err := w.manager.ValidateTarget(teamID, roleID); err != nil {
		return DispatchResult{}, err
	}
	worker, ok := w.manager.WorkerFor(teamID, roleID)
	if !ok {
		return DispatchResult{}, fmt.Errorf("worker not found")
	}

	queued := w.manager.TaskUserContent(teamID, task)
	if !w.manager.TryClaimOrPushNote(teamID, roleID, worker.Session.Agent, queued) {
		reply := ack
		if reply == "" {
			reply = fmt.Sprintf("Queued task for %s.", worker.Name)
		}
		return DispatchResult{
			Kind:   KindDelegate,
			Reply:  reply,
			TeamID: teamID,
			RoleID: roleID,
		}, nil
	}

	var tracked *runstore.Run
	if record != nil {
		record.TeamID, record.RoleID, record.Task = teamID, roleID, queued
		record.Model = worker.Session.Agent.GetModel()
		record.Messages = append(worker.Session.Context.Messages(), llm.Message{Role: llm.RoleUser, Content: queued})
		var err error
		tracked, err = runstore.Start(ctx, *record)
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
				_ = finishTrackedRun(tracked, "", failure)
				tracked.Close()
				w.manager.Release(teamID, roleID)
				return DispatchResult{}, failure
			}
		} else {
			restoreWorkspace = restore
		}
	}
	withRunID := func(reply string) string {
		if tracked == nil {
			return reply
		}
		if reply == "" {
			reply = "Run: " + tracked.ID
		} else {
			reply += "\nRun: " + tracked.ID
		}
		if tracked.Isolation == runstore.IsolationWorktree {
			return reply + " · isolated changes: mobius diff " + tracked.ID + " · merge: mobius merge " + tracked.ID
		}
		return reply + " · shared workspace lock"
	}

	run := func() WorkerResult {
		runCtx, cancelRun := context.WithCancel(w.ctx)
		stopWatch := context.AfterFunc(ctx, cancelRun)
		defer func() {
			stopWatch()
			cancelRun()
		}()

		if tracked != nil {
			defer tracked.Close()
		}
		if restoreWorkspace != nil {
			defer restoreWorkspace()
		}
		var answer string
		var err error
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
			answer, err = worker.Session.Agent.RunObserved(runCtx, worker.Session.Context, instruction, observer)
			if err != nil {
				w.manager.Release(teamID, roleID)
				break
			}
			if w.manager.FinishWorkerRun(teamID, roleID, worker.Session.Agent) {
				break
			}
			continuation = true
		}
		if tracked != nil {
			err = errors.Join(err, finishTrackedRun(tracked, answer, err))
			if err != nil {
				err = fmt.Errorf("run %s: %w", tracked.ID, err)
			}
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
