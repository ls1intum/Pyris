package ingest

// This file makes operations for the same unit wait for each other.

import (
	"context"
	"sync"

	"github.com/ls1intum/Pyris/internal/ingest/courseindex"
)

// keyedLocks contains one lock for each unit or FAQ in use. Others can be
// changed at the same time. The locks work inside this process only. Artemis
// makes sure that two processes do not work on the same unit.
type keyedLocks struct {
	// mu protects entries and the number of users.
	mu sync.Mutex
	// entries contains only locks that somebody holds or waits for.
	entries map[courseindex.Owner]*lockEntry
}

// lockEntry is the lock of one owner.
type lockEntry struct {
	// users is the number of holders and waiters. The entry is removed at 0.
	users int
	// token contains one element while the lock is held. A channel is used
	// because waiting for a [sync.Mutex] cannot be canceled.
	token chan struct{}
}

// acquire waits for the lock of an owner and returns the function that releases
// it. Call it exactly once. If ctx ends first, it returns the error of ctx.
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
