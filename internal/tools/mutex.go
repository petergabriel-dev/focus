package tools

import (
	"sync"
)

// pathLock represents a single file path lock with reference counting.
type pathLock struct {
	mu       sync.Mutex
	refCount int
}

// PathMutex provides serialization for operations targeting the same file path.
type PathMutex struct {
	mu    sync.Mutex
	locks map[string]*pathLock
}

// NewPathMutex creates an initialized PathMutex.
func NewPathMutex() *PathMutex {
	return &PathMutex{
		locks: make(map[string]*pathLock),
	}
}

// Lock acquires a lock for the given resolved path and returns an unlock function.
func (pm *PathMutex) Lock(path string) func() {
	pm.mu.Lock()
	l, exists := pm.locks[path]
	if !exists {
		l = &pathLock{}
		pm.locks[path] = l
	}
	l.refCount++
	pm.mu.Unlock()

	l.mu.Lock()

	return func() {
		pm.mu.Lock()
		l.refCount--
		if l.refCount == 0 {
			delete(pm.locks, path)
		}
		pm.mu.Unlock()
		l.mu.Unlock()
	}
}
