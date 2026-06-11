package tools

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWriteTool_SuccessAndParentDirCreation(t *testing.T) {
	fs := NewFakeFileSystem()
	fs.MkdirAll("/work", 0755)
	pm := NewPathMutex()
	tool := NewWriteTool(fs, "/work", pm)

	// Write simple file in root
	res := tool.Run(context.Background(), Call{
		ID:        "c1",
		Name:      "write",
		Arguments: `{"path": "file.txt", "content": "hello world"}`,
	})
	if res.IsError {
		t.Fatalf("expected no error, got: %s", res.Content)
	}
	if !strings.Contains(res.Content, "Wrote 11 bytes") {
		t.Errorf("unexpected content: %q", res.Content)
	}
	meta := res.Metadata
	if meta["bytesWritten"] != 11 || meta["createdParentDirectories"] != false {
		t.Errorf("unexpected metadata: %+v", meta)
	}

	// Verify file content via ReadFile
	data, _ := fs.ReadFile("/work/file.txt")
	if string(data) != "hello world" {
		t.Errorf("expected 'hello world', got %q", string(data))
	}

	// Write file requiring parent directory creation
	resNested := tool.Run(context.Background(), Call{
		ID:        "c2",
		Name:      "write",
		Arguments: `{"path": "nested/dir/app.go", "content": "package main"}`,
	})
	if resNested.IsError {
		t.Fatalf("expected no error, got: %s", resNested.Content)
	}
	metaNested := resNested.Metadata
	if metaNested["bytesWritten"] != 12 || metaNested["createdParentDirectories"] != true {
		t.Errorf("unexpected metadata: %+v", metaNested)
	}

	dataNested, _ := fs.ReadFile("/work/nested/dir/app.go")
	if string(dataNested) != "package main" {
		t.Errorf("expected 'package main', got %q", string(dataNested))
	}
}

func TestWriteTool_Rejections(t *testing.T) {
	fs := NewFakeFileSystem()
	pm := NewPathMutex()
	tool := NewWriteTool(fs, "/work", pm)

	// Prep a directory
	fs.MkdirAll("/work/folder", 0755)
	// Prep a file
	fs.WriteFile("/work/somefile.txt", []byte("xyz"), 0644)

	// 1. Path is a directory
	resDir := tool.Run(context.Background(), Call{
		ID:        "c1",
		Name:      "write",
		Arguments: `{"path": "folder", "content": "data"}`,
	})
	if !resDir.IsError {
		t.Error("expected error when writing to a directory")
	}
	if !strings.Contains(resDir.Content, "is a directory") {
		t.Errorf("expected directory error message, got: %q", resDir.Content)
	}

	// 2. Parent path is a file, not a directory
	resParentFile := tool.Run(context.Background(), Call{
		ID:        "c2",
		Name:      "write",
		Arguments: `{"path": "somefile.txt/nested.txt", "content": "data"}`,
	})
	if !resParentFile.IsError {
		t.Error("expected error when parent path is a file")
	}
	if !strings.Contains(resParentFile.Content, "parent of") && !strings.Contains(resParentFile.Content, "not a directory") {
		t.Errorf("expected parent file error message, got: %q", resParentFile.Content)
	}
}

// TestWriteTool_Concurrency verifies that concurrent writes to the same path serialize
// and do not race.
func TestWriteTool_Concurrency(t *testing.T) {
	fs := NewFakeFileSystem()
	pm := NewPathMutex()

	var active int32
	var maxActive int32

	wg := sync.WaitGroup{}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			// Injecting a sleep logic inside write requires mocking/wrapping the fs.
			// Let's create a custom FileSystem wrap that sleeps on WriteFile to verify.
			wrapFS := &sleepyFileSystem{
				FileSystem: fs,
				onWrite: func() {
					current := atomic.AddInt32(&active, 1)
					if current > 1 {
						atomic.StoreInt32(&maxActive, current)
					}
					time.Sleep(10 * time.Millisecond)
					atomic.AddInt32(&active, -1)
				},
			}
			customTool := NewWriteTool(wrapFS, "/work", pm)

			customTool.Run(context.Background(), Call{
				ID:        fmt.Sprintf("call-%d", id),
				Name:      "write",
				Arguments: `{"path": "shared.txt", "content": "concurrency test"}`,
			})
		}(i)
	}
	wg.Wait()

	if maxActive > 1 {
		t.Errorf("expected serialized writes on the same file path, but detected %d active writers", maxActive)
	}
}

type sleepyFileSystem struct {
	FileSystem
	onWrite func()
}

func (s *sleepyFileSystem) WriteFile(name string, data []byte, perm os.FileMode) error {
	s.onWrite()
	return s.FileSystem.WriteFile(name, data, perm)
}
