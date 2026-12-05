// Package eventstore opens the Mobius SQLite event store for Go SDK callers.
package eventstore

import (
	"context"

	"mobius/internal/runstore"
	"mobius/pkg/events"
)

// Store persists agent events and provides a directory for large tool output.
type Store interface {
	events.EventStore
	ArtifactDir() string
}

// Open opens the SQLite store for workspace. The caller must close the store.
func Open(ctx context.Context, workspace string) (Store, error) {
	store, err := runstore.New(ctx, workspace)
	if err != nil {
		return nil, err
	}
	return store, nil
}
