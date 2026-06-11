package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/petergabriel-dev/focus/internal/agent"
)

func TestManager_CreateListOpen(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-manager-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	clockVal := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }

	sessCount := 0
	fakeIDGen := func() string {
		sessCount++
		return fmt.Sprintf("sess_%d", sessCount)
	}

	mgr := NewManager(tempDir, fakeClock, fakeIDGen)

	// 1. Create a session
	id1, err := mgr.Create("/working/dir1", "Session One")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if id1 != "sess_1" {
		t.Errorf("expected session ID sess_1, got %s", id1)
	}

	// 2. Create another session
	id2, err := mgr.Create("/working/dir2", "Session Two")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if id2 != "sess_2" {
		t.Errorf("expected session ID sess_2, got %s", id2)
	}

	// 3. List sessions and check
	list, err := mgr.List()
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}

	if len(list) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(list))
	}

	if list[0].ID != "sess_1" || list[0].Name != "Session One" || list[0].WorkingDir != "/working/dir1" {
		t.Errorf("incorrect list[0] data: %+v", list[0])
	}
	if list[1].ID != "sess_2" || list[1].Name != "Session Two" || list[1].WorkingDir != "/working/dir2" {
		t.Errorf("incorrect list[1] data: %+v", list[1])
	}

	// 4. Open session 1, append node, and reopen
	store, err := mgr.Open("sess_1")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	node := agent.Message{
		ID:        "node_a",
		ParentID:  "",
		Role:      "user",
		CreatedAt: clockVal,
		Status:    agent.StatusComplete,
	}

	if err := store.AppendNode(node); err != nil {
		t.Fatalf("AppendNode failed: %v", err)
	}
	if err := store.UpdateHead("main", "node_a"); err != nil {
		t.Fatalf("UpdateHead failed: %v", err)
	}

	// Reopen
	store2, err := mgr.Open("sess_1")
	if err != nil {
		t.Fatalf("Reopen failed: %v", err)
	}

	if store2.ActiveNodeID() != "node_a" {
		t.Errorf("expected reopened store to have active head node_a, got %s", store2.ActiveNodeID())
	}
}

func TestManager_ForkNewSession(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-manager-test-fork")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	clockVal := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }

	sessCount := 0
	fakeIDGen := func() string {
		sessCount++
		return fmt.Sprintf("sess_%d", sessCount)
	}

	mgr := NewManager(tempDir, fakeClock, fakeIDGen)

	// Create source session
	srcID, err := mgr.Create("/src/dir", "Source Session")
	if err != nil {
		t.Fatalf("failed to create src session: %v", err)
	}

	store, err := mgr.Open(srcID)
	if err != nil {
		t.Fatalf("failed to open src: %v", err)
	}

	// Append msg1 -> msg2 -> msg3
	msg1 := agent.Message{ID: "msg1", ParentID: "", CreatedAt: clockVal, Status: agent.StatusComplete}
	msg2 := agent.Message{ID: "msg2", ParentID: "msg1", CreatedAt: clockVal.Add(time.Second), Status: agent.StatusComplete}
	msg3 := agent.Message{ID: "msg3", ParentID: "msg2", CreatedAt: clockVal.Add(2 * time.Second), Status: agent.StatusComplete}

	_ = store.AppendNode(msg1)
	_ = store.UpdateHead("main", "msg1")
	_ = store.AppendNode(msg2)
	_ = store.UpdateHead("main", "msg2")
	_ = store.AppendNode(msg3)
	_ = store.UpdateHead("main", "msg3")

	// Fork new session at msg2 (the middle node)
	forkedID, err := mgr.ForkNewSession(srcID, "msg2")
	if err != nil {
		t.Fatalf("ForkNewSession failed: %v", err)
	}

	if forkedID == srcID {
		t.Errorf("forked session ID should be different from source")
	}

	// Open forked session
	forkedStore, err := mgr.Open(forkedID)
	if err != nil {
		t.Fatalf("failed to open forked session: %v", err)
	}

	// Verify ID preservation and head
	if forkedStore.ActiveNodeID() != "msg2" {
		t.Errorf("expected forked active head node to be msg2, got %s", forkedStore.ActiveNodeID())
	}

	ctx, err := forkedStore.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("failed to load context: %v", err)
	}

	if len(ctx) != 2 {
		t.Fatalf("expected 2 ancestor nodes, got %d", len(ctx))
	}
	if ctx[0].ID != "msg1" || ctx[1].ID != "msg2" {
		t.Errorf("expected ancestors msg1 and msg2, got %+v", ctx)
	}

	// Verify ForkedFrom metadata
	if forkedStore.session.ForkedFrom == nil {
		t.Fatalf("expected ForkedFrom metadata, got nil")
	}
	if forkedStore.session.ForkedFrom.SourceSessionID != srcID {
		t.Errorf("expected sourceSessionId %s, got %s", srcID, forkedStore.session.ForkedFrom.SourceSessionID)
	}
	if forkedStore.session.ForkedFrom.SourceNodeID != "msg2" {
		t.Errorf("expected sourceNodeId msg2, got %s", forkedStore.session.ForkedFrom.SourceNodeID)
	}

	// Verify source session is completely unaffected
	srcStoreReloaded, _ := mgr.Open(srcID)
	if srcStoreReloaded.ActiveNodeID() != "msg3" {
		t.Errorf("source session active head was mutated! expected msg3, got %s", srcStoreReloaded.ActiveNodeID())
	}
}

func TestManager_Recovery(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-manager-recovery")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	mgr := NewManager(tempDir, nil, nil)

	// Test malformed index.json
	indexPath := filepath.Join(tempDir, "index.json")
	if err := os.WriteFile(indexPath, []byte("invalid json"), 0600); err != nil {
		t.Fatalf("failed to write malformed index: %v", err)
	}

	_, err = mgr.List()
	if err == nil {
		t.Errorf("expected error reading malformed index, got nil")
	}

	// Test incorrect schemaVersion in index.json
	badIndex := IndexFile{
		SchemaVersion: 99,
		Sessions:      []IndexSession{},
	}
	data, _ := json.Marshal(badIndex)
	_ = os.WriteFile(indexPath, data, 0600)

	_, err = mgr.List()
	if err == nil {
		t.Errorf("expected error for unsupported schema version, got nil")
	} else if !strings.Contains(err.Error(), "unknown schema version 99") {
		t.Errorf("expected schema version error message, got: %v", err)
	}
}
