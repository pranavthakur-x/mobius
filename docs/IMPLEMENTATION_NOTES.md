# Implementation Notes

This document records the recent OpenRouter configuration and resumable worker-run changes.

## Why SQLite was added

Worker progress needs to survive when the Mobius process closes or crashes. A normal in-memory conversation disappears at that point. SQLite gives Mobius a durable local record without requiring a database server or a network connection.

The database lives at `.mobius/runs.db`. It stores:

- Each run's request, worker role, model, status, last saved step, workspace, and conversation checkpoint.
- A timeline of run events, including tool starts, tool results, file changes, and verification results.

SQLite transactions keep a saved conversation checkpoint and its corresponding events together. WAL mode and a busy timeout help concurrent readers and writers. The database file and directory are created with owner-only permissions, and saved text is passed through the existing secret-redaction code.

The `internal/runstore` package owns database setup, schema upgrades, run records, locks, history viewing, Git diffs, and merge operations. Schema upgrades add the new run metadata to an existing database, so users do not need to delete earlier run history.

## How a tracked run is saved and resumed

The CLI turns on run tracking for normal chats. When the orchestrator delegates a task, Mobius creates a run record before the worker starts. The agent reports tool starts and completed steps to the run store. If Mobius stops during a tool call, the event remains visible as having an unconfirmed outcome. On resume, the model is told to inspect the workspace instead of blindly repeating that tool call.

The worker conversation, selected role, model, and workspace are saved. `mobius continue <run-id>` restores them and continues the same run. A per-run operating-system lock prevents two Mobius processes from continuing one run simultaneously.

## How worker file conflicts are reduced

For a clean Git repository, each tracked run gets its own Git worktree created from the starting commit. Tool instances and verification commands are pointed at that worktree. The saved worktree path lets a resumed run return to the same files.

If the repository has uncommitted changes, is not a Git repository, or a custom tool cannot make an independent copy for the worktree, Mobius uses the original folder under an exclusive workspace lock. Custom tools can support independent worktrees by implementing `tools.WorkDirCloner`.

Worktrees are a working-directory boundary, not an operating-system sandbox. A shell command or absolute file path can still access files outside its assigned worktree. The lock coordinates tracked Mobius runs; it does not block edits made by an IDE or another program.

## Inspecting and merging run changes

Use these commands from the same workspace where the run was started:

```bash
mobius view [run-id]             # List runs or inspect one run's timeline
mobius diff <run-id>             # Review tracked and new files changed by a worktree run
mobius merge <run-id>            # Apply and stage a run's changes in the original repository
mobius merge <run-id> --continue # Finish after resolving and staging a Git conflict
mobius continue <run-id>         # Resume an interrupted run
```

Merge does not create a Git commit. The original repository must be clean before a normal merge. The changes are staged for the user to review and commit. If Git reports a conflict, resolve and stage the files, then use `merge --continue`. Mobius blocks new tracked runs in that Git repository until the conflict is completed.

## OpenRouter free model configuration

The built-in OpenRouter endpoint is `https://openrouter.ai/api/v1`. The configured OpenRouter default and catalog use `openrouter/free`, and its configured prompt and completion prices are zero. `OPENROUTER_API_KEY` is read from the environment; keep its value in the local `.env` file and never add the secret to the repository. Other provider definitions remain available in the model configuration.

## Verification performed

The run-store tests cover database upgrades, worktree creation and resume, shared-workspace lock contention, diffs containing new files, staged merges, and conflict continuation. Agent and tool tests cover binding independent tool instances to a worktree. An orchestrator-level test checks that a delegated worker writes into its worktree and that its changes can then be merged.

The focused runstore, tools, agent, and orchestrator tests pass, including race-enabled runs. `go build ./...` and `go vet ./...` pass. On macOS, the full suite still fails in the unrelated existing `pkg/roles.TestLoadAllowsInternalSymlink` test because of its temporary-directory symlink path.
