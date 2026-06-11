package tools

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPathMutex_Serialization(t *testing.T) {
	pm := NewPathMutex()
	path := "/work/project/file.go"

	var active int32
	var maxActive int32

	wg := sync.WaitGroup{}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := pm.Lock(path)
			defer unlock()

			current := atomic.AddInt32(&active, 1)
			if current > 1 {
				atomic.StoreInt32(&maxActive, current)
			}
			time.Sleep(10 * time.Millisecond)
			atomic.AddInt32(&active, -1)
		}()
	}
	wg.Wait()

	if maxActive > 1 {
		t.Errorf("expected serialized execution, got max active goroutines = %d", maxActive)
	}
}

func TestPathMutex_Concurrency(t *testing.T) {
	pm := NewPathMutex()
	path1 := "/work/project/file1.go"
	path2 := "/work/project/file2.go"

	unlock1 := pm.Lock(path1)

	// Try to lock path2 in a goroutine; it should not block
	done := make(chan bool, 1)
	go func() {
		unlock2 := pm.Lock(path2)
		unlock2()
		done <- true
	}()

	select {
	case <-done:
		// success, path2 did not block on path1
	case <-time.After(100 * time.Millisecond):
		t.Error("lock on path2 blocked on path1")
	}
	unlock1()
}
