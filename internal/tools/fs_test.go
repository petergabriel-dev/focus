package tools

import (
	"os"
	"testing"
)

func TestFakeFileSystem(t *testing.T) {
	fs := NewFakeFileSystem()

	// Test Stat of missing
	_, err := fs.Stat("foo.txt")
	if !os.IsNotExist(err) {
		t.Errorf("expected os.IsNotExist error for missing file, got: %v", err)
	}

	// Test WriteFile and Stat of file
	err = fs.WriteFile("foo.txt", []byte("hello"), 0644)
	if err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	info, err := fs.Stat("foo.txt")
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}
	if info.IsDir() {
		t.Error("expected file, got directory")
	}
	if info.Size() != 5 {
		t.Errorf("expected size 5, got %d", info.Size())
	}

	// Test ReadFile of file
	data, err := fs.ReadFile("foo.txt")
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(data) != "hello" {
		t.Errorf("expected 'hello', got %q", string(data))
	}

	// Test MkdirAll
	err = fs.MkdirAll("dir/sub", 0755)
	if err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	info, err = fs.Stat("dir/sub")
	if err != nil {
		t.Fatalf("Stat of created directory failed: %v", err)
	}
	if !info.IsDir() {
		t.Error("expected directory, got file")
	}

	// Test WriteFile in new directory
	err = fs.WriteFile("dir/sub/bar.txt", []byte("world"), 0644)
	if err != nil {
		t.Fatalf("WriteFile in sub-directory failed: %v", err)
	}

	// Test WriteFile in non-existent directory (should fail)
	err = fs.WriteFile("absent/bar.txt", []byte("fail"), 0644)
	if err == nil {
		t.Error("expected WriteFile to fail in non-existent directory")
	}
}
