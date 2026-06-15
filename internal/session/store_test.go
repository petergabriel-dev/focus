package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/petergabriel-dev/focus/internal/agent"
)

func helperCreateSessionFiles(t *testing.T, dir string, sessionID string) {
	// Create sessions root with 0700
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("failed to create session dir: %v", err)
	}

	// Create parent directory for index.json (which is the parent of dir)
	parentDir := filepath.Dir(dir)
	if err := os.MkdirAll(parentDir, 0700); err != nil {
		t.Fatalf("failed to create parent dir: %v", err)
	}

	session := SessionFile{
		SchemaVersion:  SchemaVersion,
		SessionID:      sessionID,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
		WorkingDir:     "/dummy",
		Name:           "dummy name",
		ActiveBranchID: "main",
		ActiveNodeID:   "",
	}

	branches := BranchesFile{
		SchemaVersion:  SchemaVersion,
		ActiveBranchID: "main",
		Branches: map[string]BranchInfo{
			"main": {HeadNodeID: "", Label: "main"},
		},
	}

	if err := atomicWriteJSON(filepath.Join(dir, "session.json"), session); err != nil {
		t.Fatalf("failed to write session.json: %v", err)
	}
	if err := atomicWriteJSON(filepath.Join(dir, "branches.json"), branches); err != nil {
		t.Fatalf("failed to write branches.json: %v", err)
	}
	// empty nodes.jsonl
	if err := os.WriteFile(filepath.Join(dir, "nodes.jsonl"), []byte(""), 0600); err != nil {
		t.Fatalf("failed to create nodes.jsonl: %v", err)
	}
}

func TestStore_AppendHeadReload(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	clockVal := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }

	store, err := NewStore(sessDir, fakeClock)
	if err != nil {
		t.Fatalf("failed to create NewStore: %v", err)
	}

	msg1 := agent.Message{
		ID:        "msg_1",
		ParentID:  "",
		TurnID:    "turn_1",
		Role:      "user",
		CreatedAt: clockVal,
		Status:    agent.StatusComplete,
	}

	// 1. Append msg1
	if err := store.AppendNode(msg1); err != nil {
		t.Fatalf("failed to AppendNode msg1: %v", err)
	}

	// 2. Update head to msg1
	if err := store.UpdateHead("main", "msg_1"); err != nil {
		t.Fatalf("failed to UpdateHead: %v", err)
	}

	// 3. Append msg2 (child of msg1)
	msg2 := agent.Message{
		ID:        "msg_2",
		ParentID:  "msg_1",
		TurnID:    "turn_1",
		Role:      "assistant",
		CreatedAt: clockVal.Add(time.Second),
		Status:    agent.StatusComplete,
	}
	if err := store.AppendNode(msg2); err != nil {
		t.Fatalf("failed to AppendNode msg2: %v", err)
	}

	// 4. Update head to msg2
	if err := store.UpdateHead("main", "msg_2"); err != nil {
		t.Fatalf("failed to UpdateHead: %v", err)
	}

	// 5. Check in-memory state
	if store.ActiveNodeID() != "msg_2" {
		t.Errorf("expected active node msg_2, got %s", store.ActiveNodeID())
	}

	// 6. Reload from disk
	reloadedStore, err := NewStore(sessDir, fakeClock)
	if err != nil {
		t.Fatalf("failed to reload store: %v", err)
	}

	if reloadedStore.ActiveNodeID() != "msg_2" {
		t.Errorf("reloaded store: expected active node msg_2, got %s", reloadedStore.ActiveNodeID())
	}

	ctx, err := reloadedStore.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("LoadBranchContext failed: %v", err)
	}

	if len(ctx) != 2 {
		t.Fatalf("expected context length 2, got %d", len(ctx))
	}
	if ctx[0].ID != "msg_1" || ctx[1].ID != "msg_2" {
		t.Errorf("expected chronological order (msg1 -> msg2), got order: %s -> %s", ctx[0].ID, ctx[1].ID)
	}

	// Verify all files are 0600
	for _, fn := range []string{"session.json", "branches.json", "nodes.jsonl"} {
		info, err := os.Stat(filepath.Join(sessDir, fn))
		if err != nil {
			t.Fatalf("failed to stat file %s: %v", fn, err)
		}
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Errorf("expected permissions 0600 for %s, got %o", fn, perm)
		}
	}
	indexInfo, err := os.Stat(filepath.Join(tempDir, "sessions", "index.json"))
	if err != nil {
		t.Fatalf("failed to stat index.json: %v", err)
	}
	if perm := indexInfo.Mode().Perm(); perm != 0600 {
		t.Errorf("expected permissions 0600 for index.json, got %o", perm)
	}
}

func TestStore_ParentValidation(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test-parent")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	store, err := NewStore(sessDir, nil)
	if err != nil {
		t.Fatalf("failed to create Store: %v", err)
	}

	// Try to append node with missing parent ID
	badMsg := agent.Message{
		ID:        "msg_bad",
		ParentID:  "non_existent_parent",
		CreatedAt: time.Now(),
		Status:    agent.StatusComplete,
	}

	err = store.AppendNode(badMsg)
	if err == nil {
		t.Errorf("expected parent validation error, got nil")
	} else if !strings.Contains(err.Error(), "parent node non_existent_parent does not exist") {
		t.Errorf("expected parent missing error message, got: %v", err)
	}
}

func TestStore_SimulatedCrash(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test-crash")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	store, err := NewStore(sessDir, nil)
	if err != nil {
		t.Fatalf("failed to create Store: %v", err)
	}

	// 1. Append msg1 and advance head
	msg1 := agent.Message{
		ID:        "msg_1",
		ParentID:  "",
		CreatedAt: time.Now(),
		Status:    agent.StatusComplete,
	}
	_ = store.AppendNode(msg1)
	_ = store.UpdateHead("main", "msg_1")

	// 2. Append msg2 BUT CRASH (do not call UpdateHead)
	msg2 := agent.Message{
		ID:        "msg_2",
		ParentID:  "msg_1",
		CreatedAt: time.Now().Add(time.Second),
		Status:    agent.StatusComplete,
	}
	_ = store.AppendNode(msg2)

	// 3. Reload store
	reloaded, err := NewStore(sessDir, nil)
	if err != nil {
		t.Fatalf("failed to reload: %v", err)
	}

	// 4. Verify that head still points to msg_1
	if reloaded.ActiveNodeID() != "msg_1" {
		t.Errorf("expected active head to remain msg_1, got %s", reloaded.ActiveNodeID())
	}

	// 5. Verify that msg_2 exists in the in-memory map of nodes (orphan node)
	_, exists := reloaded.GetNode("msg_2")
	if !exists {
		t.Errorf("expected orphan node msg_2 to be loaded in the index, but it was missing")
	}

	// 6. Verify that context built from main does not include msg_2
	ctx, err := reloaded.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("LoadBranchContext failed: %v", err)
	}
	if len(ctx) != 1 || ctx[0].ID != "msg_1" {
		t.Errorf("expected branch context to only contain msg_1, got: %+v", ctx)
	}
}

func TestStore_RecoveryMissingBranches(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test-recovery")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	// We append two nodes directly to the file to simulate existing nodes
	nodesPath := filepath.Join(sessDir, "nodes.jsonl")
	f, err := os.OpenFile(nodesPath, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatalf("failed to open nodes file: %v", err)
	}

	t1 := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Second)

	msg1 := agent.Message{
		ID:        "node_1",
		ParentID:  "",
		CreatedAt: t1,
		Status:    agent.StatusComplete,
	}
	msg2 := agent.Message{
		ID:        "node_2",
		ParentID:  "node_1",
		CreatedAt: t2,
		Status:    agent.StatusComplete,
	}

	data1, _ := json.Marshal(msg1)
	data2, _ := json.Marshal(msg2)
	_, _ = f.Write(append(data1, '\n'))
	_, _ = f.Write(append(data2, '\n'))
	f.Close()

	// Delete branches.json to trigger recovery
	branchesPath := filepath.Join(sessDir, "branches.json")
	if err := os.Remove(branchesPath); err != nil {
		t.Fatalf("failed to delete branches.json: %v", err)
	}

	// Open Store - should recover and set active head to the latest leaf (node_2)
	store, err := NewStore(sessDir, func() time.Time { return t2 })
	if err != nil {
		t.Fatalf("failed to create store with recovery: %v", err)
	}

	if store.ActiveBranchID() != "main" {
		t.Errorf("expected active branch main, got %s", store.ActiveBranchID())
	}
	if store.ActiveNodeID() != "node_2" {
		t.Errorf("expected active head to fall back to latest leaf node_2, got %s", store.ActiveNodeID())
	}

	// Verify branches.json was recreated
	if _, err := os.Stat(branchesPath); err != nil {
		t.Errorf("expected branches.json to be recreated, got error: %v", err)
	}
}

func TestStore_RecoveryMissingHead(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test-recovery-head")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	t1 := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)

	// Append node_1
	nodesPath := filepath.Join(sessDir, "nodes.jsonl")
	f, _ := os.OpenFile(nodesPath, os.O_WRONLY|os.O_APPEND, 0600)
	msg1 := agent.Message{
		ID:        "node_1",
		ParentID:  "",
		CreatedAt: t1,
		Status:    agent.StatusComplete,
	}
	data1, _ := json.Marshal(msg1)
	_, _ = f.Write(append(data1, '\n'))
	f.Close()

	// Update branches.json to point head to "non_existent_node"
	branches := BranchesFile{
		SchemaVersion:  SchemaVersion,
		ActiveBranchID: "main",
		Branches: map[string]BranchInfo{
			"main": {HeadNodeID: "non_existent_node", Label: "main"},
		},
	}
	_ = atomicWriteJSON(filepath.Join(sessDir, "branches.json"), branches)

	// Open Store - should fall back to valid leaf (node_1)
	store, err := NewStore(sessDir, func() time.Time { return t1 })
	if err != nil {
		t.Fatalf("failed to load store: %v", err)
	}

	if store.ActiveNodeID() != "node_1" {
		t.Errorf("expected active node to fall back to node_1, got %s", store.ActiveNodeID())
	}
}

func TestStore_WithinSessionOps(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test-ops")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	t1 := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	store, err := NewStore(sessDir, func() time.Time { return t1 })
	if err != nil {
		t.Fatalf("failed to create Store: %v", err)
	}

	// 1. Build a basic linear tree: root -> child1
	root := agent.Message{
		ID:        "root",
		ParentID:  "",
		CreatedAt: t1,
		Status:    agent.StatusComplete,
	}
	_ = store.AppendNode(root)
	_ = store.UpdateHead("main", "root")

	child1 := agent.Message{
		ID:        "child1",
		ParentID:  "root",
		CreatedAt: t1.Add(time.Second),
		Status:    agent.StatusComplete,
	}
	_ = store.AppendNode(child1)
	_ = store.UpdateHead("main", "child1")

	// 2. Branch at a historical node (root) to create a new branch 'feature'
	if err := store.BranchAt("root", "feature"); err != nil {
		t.Fatalf("BranchAt failed: %v", err)
	}

	if store.ActiveBranchID() != "feature" {
		t.Errorf("expected active branch to be 'feature', got %s", store.ActiveBranchID())
	}
	if store.ActiveNodeID() != "root" {
		t.Errorf("expected active node to be 'root', got %s", store.ActiveNodeID())
	}

	// 3. Append to the new 'feature' branch. This creates divergent children under root (child1 vs child2).
	child2 := agent.Message{
		ID:        "child2",
		ParentID:  "root",
		CreatedAt: t1.Add(time.Second * 2),
		Status:    agent.StatusComplete,
	}
	if err := store.AppendNode(child2); err != nil {
		t.Fatalf("failed to AppendNode child2: %v", err)
	}
	if err := store.UpdateHead("feature", "child2"); err != nil {
		t.Fatalf("failed to UpdateHead feature: %v", err)
	}

	// Verify divergent children
	ctxFeature, _ := store.LoadBranchContext("feature")
	if len(ctxFeature) != 2 || ctxFeature[0].ID != "root" || ctxFeature[1].ID != "child2" {
		t.Errorf("incorrect feature context: %+v", ctxFeature)
	}

	ctxMain, _ := store.LoadBranchContext("main")
	if len(ctxMain) != 2 || ctxMain[0].ID != "root" || ctxMain[1].ID != "child1" {
		t.Errorf("incorrect main context: %+v", ctxMain)
	}

	// 4. Switch branch back to 'main' and verify the active leaf updates
	if err := store.SwitchBranch("main"); err != nil {
		t.Fatalf("SwitchBranch main failed: %v", err)
	}
	if store.ActiveBranchID() != "main" {
		t.Errorf("expected active branch 'main', got %s", store.ActiveBranchID())
	}
	if store.ActiveNodeID() != "child1" {
		t.Errorf("expected active node 'child1', got %s", store.ActiveNodeID())
	}

	// Append under main and ensure it extends main
	child3 := agent.Message{
		ID:        "child3",
		ParentID:  "child1",
		CreatedAt: t1.Add(time.Second * 3),
		Status:    agent.StatusComplete,
	}
	_ = store.AppendNode(child3)
	_ = store.UpdateHead("main", "child3")

	ctxMainUpdated, _ := store.LoadBranchContext("main")
	if len(ctxMainUpdated) != 3 || ctxMainUpdated[2].ID != "child3" {
		t.Errorf("expected main context to be root->child1->child3, got: %+v", ctxMainUpdated)
	}

	// 5. Navigation read-only-ness and movement
	// Navigate to parent of child3 (should be child1)
	next, err := store.Navigate("parent", "")
	if err != nil {
		t.Fatalf("Navigate parent failed: %v", err)
	}
	if next != "child1" {
		t.Errorf("expected navigated node to be child1, got %s", next)
	}
	if store.ActiveNodeID() != "child1" {
		t.Errorf("expected active node to update to child1, got %s", store.ActiveNodeID())
	}

	// Ensure branch heads did not change
	reloadedBranchesData, _ := os.ReadFile(filepath.Join(sessDir, "branches.json"))
	var reloadedBranches BranchesFile
	_ = json.Unmarshal(reloadedBranchesData, &reloadedBranches)
	if reloadedBranches.Branches["main"].HeadNodeID != "child3" {
		t.Errorf("branch head mutated during navigation! expected child3, got %s", reloadedBranches.Branches["main"].HeadNodeID)
	}

	// Navigate to child of child1 (should navigate to child3 since it's the only child)
	next, err = store.Navigate("child", "")
	if err != nil {
		t.Fatalf("Navigate child failed: %v", err)
	}
	if next != "child3" {
		t.Errorf("expected child navigate to yield child3, got %s", next)
	}

	// First navigate to child2
	_, _ = store.Navigate("node", "child2")
	next, err = store.Navigate("sibling", "")
	if err != nil {
		t.Fatalf("Navigate sibling failed: %v", err)
	}
	if next != "child1" {
		t.Errorf("expected sibling of child2 to navigate to child1, got %s", next)
	}
}

func TestStore_BranchesAccessor(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-branches-test")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionID := "sess_branches_test"
	sessDir := filepath.Join(tempDir, "sessions", sessionID)
	helperCreateSessionFiles(t, sessDir, sessionID)

	clockVal := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	fakeClock := func() time.Time { return clockVal }

	store, err := NewStore(sessDir, fakeClock)
	if err != nil {
		t.Fatalf("failed to create NewStore: %v", err)
	}

	addNode := func(id, parent string) {
		msg := agent.Message{
			ID:        id,
			ParentID:  parent,
			TurnID:    "turn_1",
			Role:      "user",
			CreatedAt: clockVal,
			Status:    agent.StatusComplete,
		}
		if err := store.AppendNode(msg); err != nil {
			t.Fatalf("AppendNode failed: %v", err)
		}
	}

	addNode("msg_root", "")
	addNode("msg_left", "msg_root")
	addNode("msg_right", "msg_root")

	if err := store.UpdateHead("main", "msg_left"); err != nil {
		t.Fatalf("UpdateHead failed: %v", err)
	}

	if err := store.BranchAt("msg_right", "feature"); err != nil {
		t.Fatalf("BranchAt failed: %v", err)
	}

	branches, activeBranch := store.Branches()

	if activeBranch != "feature" {
		t.Errorf("Expected active branch to be 'feature', got %q", activeBranch)
	}

	if len(branches) != 2 {
		t.Fatalf("Expected 2 branches, got %d", len(branches))
	}

	mainBranch, ok := branches["main"]
	if !ok {
		t.Error("Expected branch 'main' to exist")
	} else if mainBranch.HeadNodeID != "msg_left" {
		t.Errorf("Expected main head to be 'msg_left', got %q", mainBranch.HeadNodeID)
	}

	featBranch, ok := branches["feature"]
	if !ok {
		t.Error("Expected branch 'feature' to exist")
	} else if featBranch.HeadNodeID != "msg_right" {
		t.Errorf("Expected feature head to be 'msg_right', got %q", featBranch.HeadNodeID)
	}

	if err := store.SwitchBranch("main"); err != nil {
		t.Fatalf("SwitchBranch failed: %v", err)
	}

	branches, activeBranch = store.Branches()
	if activeBranch != "main" {
		t.Errorf("Expected active branch to be 'main' after switch, got %q", activeBranch)
	}
}

func TestSessionModelAndEffort(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-test-model-effort")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionsRoot := filepath.Join(tempDir, "sessions")
	mgr := NewManager(sessionsRoot, nil, nil)

	// 1. Verify Create seeds defaults
	sessID, err := mgr.Create("/dummy", "my session")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	store, err := mgr.Open(sessID)
	if err != nil {
		t.Fatalf("failed to open session: %v", err)
	}

	if store.Model() != "gpt-5.4" {
		t.Errorf("expected default model 'gpt-5.4', got %q", store.Model())
	}
	if store.ReasoningEffort() != "medium" {
		t.Errorf("expected default effort 'medium', got %q", store.ReasoningEffort())
	}

	// 2. Verify SetModel and SetReasoningEffort persist to disk
	if err := store.SetModel("gpt-5.5"); err != nil {
		t.Fatalf("failed to set model: %v", err)
	}
	if err := store.SetReasoningEffort("high"); err != nil {
		t.Fatalf("failed to set reasoning effort: %v", err)
	}

	// Re-open store to verify persistence
	store2, err := mgr.Open(sessID)
	if err != nil {
		t.Fatalf("failed to reopen session: %v", err)
	}
	if store2.Model() != "gpt-5.5" {
		t.Errorf("expected model 'gpt-5.5' after reopen, got %q", store2.Model())
	}
	if store2.ReasoningEffort() != "high" {
		t.Errorf("expected effort 'high' after reopen, got %q", store2.ReasoningEffort())
	}

	// 3. Verify ForkNewSession copies both
	// We need a node in store2 so we can fork it
	dummyNode := agent.Message{
		ID:        "msg_root",
		Role:      "user",
		CreatedAt: time.Now(),
		Status:    agent.StatusComplete,
	}
	if err := store2.AppendNode(dummyNode); err != nil {
		t.Fatalf("failed to append node: %v", err)
	}
	if err := store2.UpdateHead("main", "msg_root"); err != nil {
		t.Fatalf("failed to update head: %v", err)
	}

	forkedID, err := mgr.ForkNewSession(sessID, "msg_root")
	if err != nil {
		t.Fatalf("failed to fork session: %v", err)
	}

	forkedStore, err := mgr.Open(forkedID)
	if err != nil {
		t.Fatalf("failed to open forked session: %v", err)
	}
	if forkedStore.Model() != "gpt-5.5" {
		t.Errorf("expected forked model to be 'gpt-5.5', got %q", forkedStore.Model())
	}
	if forkedStore.ReasoningEffort() != "high" {
		t.Errorf("expected forked effort to be 'high', got %q", forkedStore.ReasoningEffort())
	}

	// 4. Verify backwards compatibility (missing fields in session.json)
	compatSessID := "sess_compat"
	compatDir := filepath.Join(sessionsRoot, compatSessID)
	if err := os.MkdirAll(compatDir, 0700); err != nil {
		t.Fatalf("failed to create compat dir: %v", err)
	}

	// Raw session JSON without model/reasoningEffort
	rawJSON := `{"schemaVersion":1,"sessionId":"sess_compat","createdAt":"2026-06-11T12:00:00Z","updatedAt":"2026-06-11T12:00:00Z","workingDir":"/compat","name":"compat session","activeBranchId":"main","activeNodeId":""}`
	if err := os.WriteFile(filepath.Join(compatDir, "session.json"), []byte(rawJSON), 0600); err != nil {
		t.Fatalf("failed to write compat session.json: %v", err)
	}
	branchesJSON := `{"schemaVersion":1,"activeBranchId":"main","branches":{"main":{"headNodeId":"","label":"main"}}}`
	if err := os.WriteFile(filepath.Join(compatDir, "branches.json"), []byte(branchesJSON), 0600); err != nil {
		t.Fatalf("failed to write compat branches.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(compatDir, "nodes.jsonl"), []byte(""), 0600); err != nil {
		t.Fatalf("failed to write compat nodes.jsonl: %v", err)
	}

	compatStore, err := mgr.Open(compatSessID)
	if err != nil {
		t.Fatalf("failed to open compat session: %v", err)
	}
	if compatStore.Model() != "" {
		t.Errorf("expected empty model for compat session, got %q", compatStore.Model())
	}
	if compatStore.ReasoningEffort() != "" {
		t.Errorf("expected empty reasoning effort for compat session, got %q", compatStore.ReasoningEffort())
	}
}

func TestStore_SchemaV2AndCompactionNode(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-schema-v2")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionsRoot := filepath.Join(tempDir, "sessions")
	mgr := NewManager(sessionsRoot, nil, nil)

	// 1. Create and verify v1 session
	v1SessID := "sess_v1"
	v1Dir := filepath.Join(sessionsRoot, v1SessID)
	if err := os.MkdirAll(v1Dir, 0700); err != nil {
		t.Fatalf("failed to create v1 dir: %v", err)
	}
	v1SessionJSON := `{"schemaVersion":1,"sessionId":"sess_v1","createdAt":"2026-06-11T12:00:00Z","updatedAt":"2026-06-11T12:00:00Z","workingDir":"/v1","name":"v1 session","activeBranchId":"main","activeNodeId":""}`
	if err := os.WriteFile(filepath.Join(v1Dir, "session.json"), []byte(v1SessionJSON), 0600); err != nil {
		t.Fatalf("failed to write v1 session.json: %v", err)
	}
	v1BranchesJSON := `{"schemaVersion":1,"activeBranchId":"main","branches":{"main":{"headNodeId":"","label":"main"}}}`
	if err := os.WriteFile(filepath.Join(v1Dir, "branches.json"), []byte(v1BranchesJSON), 0600); err != nil {
		t.Fatalf("failed to write v1 branches.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(v1Dir, "nodes.jsonl"), []byte(""), 0600); err != nil {
		t.Fatalf("failed to write v1 nodes.jsonl: %v", err)
	}

	v1Store, err := mgr.Open(v1SessID)
	if err != nil {
		t.Fatalf("failed to open v1 session: %v", err)
	}
	if v1Store == nil {
		t.Fatalf("v1 store is nil")
	}

	// 2. Create and verify v2 session with a compaction node
	v2SessID, err := mgr.Create("/v2", "v2 session")
	if err != nil {
		t.Fatalf("failed to create v2 session: %v", err)
	}

	v2Store, err := mgr.Open(v2SessID)
	if err != nil {
		t.Fatalf("failed to open v2 session: %v", err)
	}

	// Append a normal node
	msgNormal := agent.Message{
		ID:        "msg_1",
		ParentID:  "",
		TurnID:    "turn_1",
		Role:      "user",
		CreatedAt: time.Now(),
		Status:    agent.StatusComplete,
	}
	if err := v2Store.AppendNode(msgNormal); err != nil {
		t.Fatalf("failed to append normal node: %v", err)
	}

	// Append a compaction node
	msgCompaction := agent.Message{
		ID:              "msg_compact",
		ParentID:        "msg_1",
		TurnID:          "turn_2",
		Role:            agent.RoleCompaction,
		CreatedAt:       time.Now(),
		Status:          agent.StatusComplete,
		Summary:         "This is a compaction summary",
		FirstKeptNodeID: "msg_1",
		TokensBefore:    1500,
	}
	if err := v2Store.AppendNode(msgCompaction); err != nil {
		t.Fatalf("failed to append compaction node: %v", err)
	}
	if err := v2Store.UpdateHead("main", "msg_compact"); err != nil {
		t.Fatalf("failed to update head to compaction node: %v", err)
	}

	// Reload store and check compaction node fields
	reloadedStore, err := mgr.Open(v2SessID)
	if err != nil {
		t.Fatalf("failed to reload v2 store: %v", err)
	}

	compactNode, exists := reloadedStore.GetNode("msg_compact")
	if !exists {
		t.Fatalf("compaction node not found in reloaded store")
	}

	if compactNode.Role != agent.RoleCompaction {
		t.Errorf("expected role %q, got %q", agent.RoleCompaction, compactNode.Role)
	}
	if compactNode.Summary != "This is a compaction summary" {
		t.Errorf("expected summary %q, got %q", "This is a compaction summary", compactNode.Summary)
	}
	if compactNode.FirstKeptNodeID != "msg_1" {
		t.Errorf("expected FirstKeptNodeID %q, got %q", "msg_1", compactNode.FirstKeptNodeID)
	}
	if compactNode.TokensBefore != 1500 {
		t.Errorf("expected TokensBefore 1500, got %d", compactNode.TokensBefore)
	}
}

func TestStore_CompactionContextReconstruction(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "focus-store-compaction-reconstruct")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	sessionsRoot := filepath.Join(tempDir, "sessions")
	mgr := NewManager(sessionsRoot, nil, nil)

	sessID, err := mgr.Create("/proj", "compaction test")
	if err != nil {
		t.Fatalf("failed to create session: %v", err)
	}

	store, err := mgr.Open(sessID)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}

	// Setup nodes:
	// msg_1 (user) -> msg_2 (assistant) -> msg_3 (user) -> msg_compact (compaction) -> msg_4 (user) -> msg_5 (assistant)
	// Sibling branch from msg_2: msg_sib_3
	nodes := []agent.Message{
		{ID: "msg_1", ParentID: "", TurnID: "t1", Role: "user", Status: agent.StatusComplete},
		{ID: "msg_2", ParentID: "msg_1", TurnID: "t1", Role: "assistant", Status: agent.StatusComplete},
		{ID: "msg_3", ParentID: "msg_2", TurnID: "t2", Role: "user", Status: agent.StatusComplete},
		{
			ID:              "msg_compact",
			ParentID:        "msg_3",
			TurnID:          "t2",
			Role:            agent.RoleCompaction,
			Status:          agent.StatusComplete,
			Summary:         "compaction summary text",
			FirstKeptNodeID: "msg_2",
			TokensBefore:    100,
		},
		{ID: "msg_4", ParentID: "msg_compact", TurnID: "t3", Role: "user", Status: agent.StatusComplete},
		{ID: "msg_5", ParentID: "msg_4", TurnID: "t3", Role: "assistant", Status: agent.StatusComplete},
		{ID: "msg_sib_3", ParentID: "msg_2", TurnID: "t2_sib", Role: "user", Status: agent.StatusComplete},
	}

	for _, n := range nodes {
		if err := store.AppendNode(n); err != nil {
			t.Fatalf("failed to append node %s: %v", n.ID, err)
		}
	}

	// 1. Test no compaction (walk from msg_2)
	// Should return: msg_1 -> msg_2
	if err := store.UpdateHead("main", "msg_2"); err != nil {
		t.Fatalf("UpdateHead failed: %v", err)
	}
	ctxNoComp, err := store.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("LoadBranchContext failed: %v", err)
	}
	if len(ctxNoComp) != 2 || ctxNoComp[0].ID != "msg_1" || ctxNoComp[1].ID != "msg_2" {
		t.Errorf("expected msg_1 -> msg_2, got length %d", len(ctxNoComp))
	}

	// 2. Test compaction substitution (walk from msg_5)
	// msg_compact has FirstKeptNodeID: "msg_2".
	// Expected context:
	// - msg_compact_summary (system summary)
	// - msg_2 (assistant, first kept node)
	// - msg_3 (user)
	// - msg_4 (user, after compaction)
	// - msg_5 (assistant, after compaction)
	// Note: msg_1 is excluded.
	if err := store.UpdateHead("main", "msg_5"); err != nil {
		t.Fatalf("UpdateHead failed: %v", err)
	}
	ctxComp, err := store.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("LoadBranchContext failed: %v", err)
	}

	if len(ctxComp) != 5 {
		t.Fatalf("expected compacted context length 5, got %d", len(ctxComp))
	}
	if ctxComp[0].Role != "system" || !strings.Contains(ctxComp[0].ID, "_summary") || !strings.Contains(ctxComp[0].Content[0].Text, "compaction summary text") {
		t.Errorf("expected summary node first, got: %+v", ctxComp[0])
	}
	if ctxComp[1].ID != "msg_2" {
		t.Errorf("expected msg_2 (first kept node) next, got: %s", ctxComp[1].ID)
	}
	if ctxComp[2].ID != "msg_3" {
		t.Errorf("expected msg_3, got: %s", ctxComp[2].ID)
	}
	if ctxComp[3].ID != "msg_4" {
		t.Errorf("expected msg_4, got: %s", ctxComp[3].ID)
	}
	if ctxComp[4].ID != "msg_5" {
		t.Errorf("expected msg_5, got: %s", ctxComp[4].ID)
	}

	// 3. Test fork-before-compaction sees full history (fork from msg_3)
	// Expected context from msg_3: msg_1 -> msg_2 -> msg_3
	forkID, err := mgr.ForkNewSession(sessID, "msg_3")
	if err != nil {
		t.Fatalf("ForkNewSession failed: %v", err)
	}
	forkStore, err := mgr.Open(forkID)
	if err != nil {
		t.Fatalf("Open forkStore failed: %v", err)
	}
	ctxFork, err := forkStore.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("LoadBranchContext failed on fork: %v", err)
	}
	if len(ctxFork) != 3 || ctxFork[0].ID != "msg_1" || ctxFork[1].ID != "msg_2" || ctxFork[2].ID != "msg_3" {
		t.Errorf("expected msg_1 -> msg_2 -> msg_3 for fork, got length %d", len(ctxFork))
	}

	// 4. Test sibling branch unaffected (walk from msg_sib_3)
	// Expected context: msg_1 -> msg_2 -> msg_sib_3
	if err := store.BranchAt("msg_sib_3", "sib_branch"); err != nil {
		t.Fatalf("BranchAt failed: %v", err)
	}
	ctxSib, err := store.LoadBranchContext("sib_branch")
	if err != nil {
		t.Fatalf("LoadBranchContext failed on sibling branch: %v", err)
	}
	if len(ctxSib) != 3 || ctxSib[0].ID != "msg_1" || ctxSib[1].ID != "msg_2" || ctxSib[2].ID != "msg_sib_3" {
		t.Errorf("expected msg_1 -> msg_2 -> msg_sib_3 for sibling, got length %d", len(ctxSib))
	}
}
