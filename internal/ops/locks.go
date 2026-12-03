// Package ops is the use-case layer shared by MCP and the CLI.
// It holds orchestration such as AIDF call order, polling, result retrieval, and result directory management;
// input parsing and output text belong to each adapter (the MCP handlers in internal/tools, and the CLI).
// This package does not import the MCP SDK.
package ops

import "sync"

// keyedMutex provides an independent mutex per key. When the refcount reaches 0 the key is removed from the map
// so uuid keys do not grow without bound in a long-lived stdio process.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*refLock
}

type refLock struct {
	mu  sync.Mutex
	ref int
}

func newKeyedMutex() *keyedMutex {
	return &keyedMutex{locks: make(map[string]*refLock)}
}

// lock acquires key's mutex and returns the unlock function for the caller to call.
// The ref is incremented first under the map lock, so the key is not deleted while waiters exist.
func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	rl := k.locks[key]
	if rl == nil {
		rl = &refLock{}
		k.locks[key] = rl
	}
	rl.ref++
	k.mu.Unlock()

	rl.mu.Lock()

	return k.unlockFn(key, rl)
}

// tryLock tries key's mutex without blocking. If it is already held, it returns (nil, false).
// Used so best-effort cleanup (CleanupExpired) does not race with an active retrieval.
func (k *keyedMutex) tryLock(key string) (func(), bool) {
	k.mu.Lock()
	rl := k.locks[key]
	if rl == nil {
		rl = &refLock{}
		k.locks[key] = rl
	}
	rl.ref++
	k.mu.Unlock()

	if !rl.mu.TryLock() {
		// Acquisition failed — undo the ref (remove the key if there are no waiters).
		k.mu.Lock()
		rl.ref--
		if rl.ref == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
		return nil, false
	}
	return k.unlockFn(key, rl), true
}

// unlockFn builds the unlock function returned by lock/tryLock (shared ref decrement and key reclamation).
func (k *keyedMutex) unlockFn(key string, rl *refLock) func() {
	return func() {
		rl.mu.Unlock()
		k.mu.Lock()
		rl.ref--
		if rl.ref == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}

// resultLocks is a process-wide mutex that serializes writes to result directories (output_dir/<uuid>/)
// per uuid. Shared by the parse_file completion path and check_result.
var resultLocks = newKeyedMutex()
