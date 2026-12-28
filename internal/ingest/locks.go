package ingest

import (
	"context"
	"sync"
)

// keyedLocks serializes mutations for one unit or FAQ while allowing other
// units and expensive preparation for the same unit to proceed independently.
type keyedLocks struct {
	mu      sync.Mutex
	entries map[identity]*lockEntry
}

type lockEntry struct {
	users int
	token chan struct{}
}

func (l *keyedLocks) acquire(ctx context.Context, id identity) (func(), error) {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[identity]*lockEntry)
	}
	entry := l.entries[id]
	if entry == nil {
		entry = &lockEntry{token: make(chan struct{}, 1)}
		l.entries[id] = entry
	}
	entry.users++
	l.mu.Unlock()

	free := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(l.entries, id)
		}
	}
	select {
	case <-ctx.Done():
		free()
		return nil, ctx.Err()
	case entry.token <- struct{}{}:
		release := func() {
			<-entry.token
			free()
		}
		if err := ctx.Err(); err != nil {
			release()
			return nil, err
		}
		return release, nil
	}
}
