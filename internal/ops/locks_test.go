package ops

import (
	"testing"
	"time"
)

func TestKeyedMutexRefcountCleanup(t *testing.T) {
	k := newKeyedMutex()
	unlock := k.lock("a")
	unlock()
	k.mu.Lock()
	n := len(k.locks)
	k.mu.Unlock()
	if n != 0 {
		t.Errorf("keys left in the internal map after lock/unlock: %d (refcount cleanup failed)", n)
	}
}

func TestKeyedMutexDistinctKeysDoNotSerialize(t *testing.T) {
	k := newKeyedMutex()
	u1 := k.lock("a") // holding a
	done := make(chan struct{})
	go func() {
		u2 := k.lock("b") // a different key b must be acquired immediately
		u2()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("different keys were serialized (suspected global lock)")
	}
	u1()
}
