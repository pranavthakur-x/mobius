# Implementation notes

## Why SQLite

Mobius needs a reliable record of the work a worker has finished. A message such as “I’m editing the file” is useful in chat, but resuming the worker requires its saved conversation, step number, workspace, and tool results. SQLite lets Mobius commit those together and query them later without running a separate database service.

The CLI normally uses one database at `<launch-directory>/.mobius/mobius.db`. If the launch directory is read-only and has no existing unified database, Mobius creates a persistent database for that workspace in the user configuration directory. Tracked runs still need access to create their worktree or acquire a workspace lock.

| Table | What it stores |
| --- | --- |
| `chats` and `chat_turns` | Chat names, active selection, deletion markers, and visible turns |
| `orchestrations` | User request, coordinator decision, linked worker run, outcome, and restart status |
| `runs` | Worker role, task, model, worktree, status, and latest checkpoint |
| `events` | Tool starts and results, file changes, verification, and run status changes |

Worker events are saved through the same event representation as other telemetry. Mobius records a tool start before running it and commits the outcome with the next checkpoint. It removes recognized secrets before writing chats and events. Large tool outputs are kept in `.mobius/artifacts/`, with a reference and a short observation saved in the event.

SQLite uses WAL mode so readers can inspect progress during writes. The CLI shares one connection pool for chat, run, and event writes. Write transactions reserve the writer up front and wait up to five seconds for a busy database.

## Existing workspaces

Mobius uses `.mobius/mobius.db` for chats, events, orchestrations, and runs. Close any old Mobius processes and run `mobius [directory] migrate` to import history from `.mobius/chats/`, `.mobius/events/`, or `.mobius/runs.db`. The import runs in one transaction, preserves existing SQLite chats and runs, and keeps the original files. Running it again for the same workspace skips an already completed import.

The database belongs to the launch workspace. Changing the tool directory during a session keeps chat and run history in that database.

## Worker resume and worktrees

A new worktree run starts with its role instructions and the current task. This avoids carrying instructions from an earlier worktree whose edits may still be unmerged. When a worker resumes, Mobius restores the saved conversation, uses the saved model and workspace, and asks the worker to inspect files if a tool might have been interrupted. Each orchestration request is recorded before routing, followed by its structured decision and linked worker run. Worker outcomes are added back to the coordinator's compact routing memory, which is restored when that chat loads. `orchestration continue` resumes the linked worker, uses a saved decision when dispatch had not started, or retries routing from the saved request when the process stopped before a decision was saved.

Clean Git repositories use a separate worktree for each run. Mobius ignores its own untracked runtime files when checking cleanliness. Dirty and non-Git directories use an exclusive workspace lock. Worker claims stay held until history, tool bindings, and locks are cleaned up. Built-in file tools use Go's rooted filesystem access to reject paths and symlinks that lead outside the workspace. Shell commands still use the host shell and inherit the Mobius process's permissions.

## Commands

Run these from the workspace where you launched Mobius, or put that workspace before `runs`.

| Command | What it does |
| --- | --- |
| `mobius [directory] migrate` | Import the workspace's old saved history into SQLite |
| `mobius runs view [run-id]` | List runs or show one run's history |
| `mobius runs diff <run-id>` | Read the worktree changes |
| `mobius runs continue <run-id> [--model <model>]` | Continue from the saved worker checkpoint |
| `mobius runs merge <run-id>` | Apply the worktree changes to the original repository and stage them |
| `mobius runs merge <run-id> --continue` | Record a merge after you resolve and stage conflicts |
| `mobius runs discard <run-id>` | Remove the inactive worktree and keep the run history |
| `mobius orchestration view <orchestration-id>` | Show the saved coordinator request, decision, worker link, and result |
| `mobius orchestration continue <orchestration-id>` | Resume the linked worker or recover the saved coordinator decision |

View and diff open existing history without initializing storage. A merge streams its patch to a temporary file and caps the patch at 256 MiB. Git stages the result for review. A merge conflict blocks new tracked runs in the affected repository until it is resolved or the original Git workspace is restored and the run is discarded.

## OpenRouter

The OpenRouter configuration keeps `openrouter/free` as the default at `https://openrouter.ai/api/v1`. The previous model entries are also in the catalog for compatibility with existing settings and saved runs. Set `OPENROUTER_API_KEY` in the local `.env`.
