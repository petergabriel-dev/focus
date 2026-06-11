package tools

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// FileSystem defines the standard file operations needed by tools.
type FileSystem interface {
	Stat(name string) (os.FileInfo, error)
	ReadFile(name string) ([]byte, error)
	WriteFile(name string, data []byte, perm os.FileMode) error
	MkdirAll(path string, perm os.FileMode) error
}

// RealFileSystem implements FileSystem using the real host OS.
type RealFileSystem struct{}

func (RealFileSystem) Stat(name string) (os.FileInfo, error) {
	return os.Stat(name)
}

func (RealFileSystem) ReadFile(name string) ([]byte, error) {
	return os.ReadFile(name)
}

func (RealFileSystem) WriteFile(name string, data []byte, perm os.FileMode) error {
	return os.WriteFile(name, data, perm)
}

func (RealFileSystem) MkdirAll(path string, perm os.FileMode) error {
	return os.MkdirAll(path, perm)
}

// FakeFileInfo implements os.FileInfo for testing.
type FakeFileInfo struct {
	name    string
	size    int64
	mode    os.FileMode
	modTime time.Time
	isDir   bool
}

func (f *FakeFileInfo) Name() string       { return f.name }
func (f *FakeFileInfo) Size() int64        { return f.size }
func (f *FakeFileInfo) Mode() os.FileMode  { return f.mode }
func (f *FakeFileInfo) ModTime() time.Time { return f.modTime }
func (f *FakeFileInfo) IsDir() bool        { return f.isDir }
func (f *FakeFileInfo) Sys() any           { return nil }

// FakeFileSystem is an in-memory FileSystem for unit tests.
type FakeFileSystem struct {
	mu    sync.RWMutex
	files map[string][]byte
	dirs  map[string]bool
}

// NewFakeFileSystem creates an initialized FakeFileSystem.
func NewFakeFileSystem() *FakeFileSystem {
	fs := &FakeFileSystem{
		files: make(map[string][]byte),
		dirs:  make(map[string]bool),
	}
	fs.dirs["."] = true
	fs.dirs["/"] = true
	return fs
}

func (fs *FakeFileSystem) Stat(name string) (os.FileInfo, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	clean := filepath.Clean(name)
	if data, ok := fs.files[clean]; ok {
		return &FakeFileInfo{
			name:    filepath.Base(clean),
			size:    int64(len(data)),
			mode:    0644,
			modTime: time.Now(),
			isDir:   false,
		}, nil
	}
	if _, ok := fs.dirs[clean]; ok {
		return &FakeFileInfo{
			name:    filepath.Base(clean),
			size:    0,
			mode:    0755 | os.ModeDir,
			modTime: time.Now(),
			isDir:   true,
		}, nil
	}
	return nil, os.ErrNotExist
}

func (fs *FakeFileSystem) ReadFile(name string) ([]byte, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	clean := filepath.Clean(name)
	if _, ok := fs.dirs[clean]; ok {
		return nil, &os.PathError{Op: "read", Path: name, Err: errors.New("is a directory")}
	}
	if data, ok := fs.files[clean]; ok {
		cpy := make([]byte, len(data))
		copy(cpy, data)
		return cpy, nil
	}
	return nil, os.ErrNotExist
}

func (fs *FakeFileSystem) WriteFile(name string, data []byte, perm os.FileMode) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	clean := filepath.Clean(name)
	if _, ok := fs.dirs[clean]; ok {
		return &os.PathError{Op: "write", Path: name, Err: errors.New("is a directory")}
	}

	parent := filepath.Dir(clean)
	if parent != "." && parent != "/" && parent != "" {
		if _, ok := fs.dirs[parent]; !ok {
			return &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
		}
	}

	cpy := make([]byte, len(data))
	copy(cpy, data)
	fs.files[clean] = cpy
	return nil
}

func (fs *FakeFileSystem) MkdirAll(path string, perm os.FileMode) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	clean := filepath.Clean(path)
	if _, ok := fs.files[clean]; ok {
		return &os.PathError{Op: "mkdir", Path: path, Err: errors.New("file exists")}
	}

	parts := strings.Split(clean, string(filepath.Separator))
	curr := ""
	for i, part := range parts {
		if part == "" && i == 0 {
			curr = string(filepath.Separator)
			continue
		}
		if curr == string(filepath.Separator) {
			curr += part
		} else if curr == "" {
			curr = part
		} else {
			curr = curr + string(filepath.Separator) + part
		}
		if _, ok := fs.files[curr]; ok {
			return &os.PathError{Op: "mkdir", Path: curr, Err: errors.New("file exists")}
		}
		fs.dirs[curr] = true
	}

	return nil
}

// AddFile is a test helper that inserts a file and ensures its parent directories exist in dirs.
func (fs *FakeFileSystem) AddFile(path string, data []byte) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	clean := filepath.Clean(path)
	parent := filepath.Dir(clean)
	if parent != "." && parent != "/" && parent != "" {
		parts := strings.Split(parent, string(filepath.Separator))
		curr := ""
		for i, part := range parts {
			if part == "" && i == 0 {
				curr = string(filepath.Separator)
				continue
			}
			if curr == string(filepath.Separator) {
				curr += part
			} else if curr == "" {
				curr = part
			} else {
				curr = curr + string(filepath.Separator) + part
			}
			fs.dirs[curr] = true
		}
	}

	cpy := make([]byte, len(data))
	copy(cpy, data)
	fs.files[clean] = cpy
}
