// Package session manages active agent sessions and defines the interface for
// storing chat transcripts.
//
// Key types and entry points are [Session], [NewSession], [NewRoleSession],
// [Manager], [NewManager], [ChatStore], [ChatRecord], and [TranscriptTurn].
//
// # Concurrency
//
// [Session] and [Manager] are safe for concurrent use via internal RWMutex
// synchronization.
//
// # Boundaries
//
// Default and role sessions load workspace guides from "config/guides.toml"
// via internal/guides when present and append the agent's configured limits to
// the system prompt.
package session
