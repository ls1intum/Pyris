package ingest

import (
	"context"
	"sync"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
)

// keyedLocks serializes mutations for one unit or FAQ while allowing other
// units and expensive preparation for the same unit to proceed independently.
type keyedLocks struct {
	mu      sync.Mutex
	entries map[courseindex.Owner]*lockEntry
}

type lockEntry struct {
	users int
	token chan struct{}
}

func (l *keyedLocks) acquire(ctx context.Context, owner courseindex.Owner) (func(), error) {
	l.mu.Lock()
	if l.entries == nil {
		l.entries = make(map[courseindex.Owner]*lockEntry)
	}
	entry := l.entries[owner]
	if entry == nil {
		entry = &lockEntry{token: make(chan struct{}, 1)}
		l.entries[owner] = entry
	}
	entry.users++
	l.mu.Unlock()

	leave := func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(l.entries, owner)
		}
	}
	select {
	case <-ctx.Done():
		leave()
		return nil, ctx.Err()
	case entry.token <- struct{}{}:
		release := func() {
			<-entry.token
			leave()
		}
		if err := ctx.Err(); err != nil {
			release()
			return nil, err
		}
		return release, nil
	}
}
