package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/petergabriel-dev/focus/internal/agent"
)

const SchemaVersion = 2

type IndexSession struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	WorkingDir     string    `json:"workingDir"`
	UpdatedAt      time.Time `json:"updatedAt"`
	ActiveBranchID string    `json:"activeBranchId"`
}

type IndexFile struct {
	SchemaVersion int            `json:"schemaVersion"`
	Sessions      []IndexSession `json:"sessions"`
}

type ForkedFromInfo struct {
	SourceSessionID string `json:"sourceSessionId"`
	SourceNodeID    string `json:"sourceNodeId"`
}

type SessionFile struct {
	SchemaVersion   int             `json:"schemaVersion"`
	SessionID       string          `json:"sessionId"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
	WorkingDir      string          `json:"workingDir"`
	Name            string          `json:"name"`
	ActiveBranchID  string          `json:"activeBranchId"`
	ActiveNodeID    string          `json:"activeNodeId"`
	ForkedFrom      *ForkedFromInfo `json:"forkedFrom,omitempty"`
	Model           string          `json:"model,omitempty"`
	ReasoningEffort string          `json:"reasoningEffort,omitempty"`
}

type BranchInfo struct {
	HeadNodeID string `json:"headNodeId"`
	Label      string `json:"label"`
}

type BranchesFile struct {
	SchemaVersion  int                   `json:"schemaVersion"`
	ActiveBranchID string                `json:"activeBranchId"`
	Branches       map[string]BranchInfo `json:"branches"`
}

type Store struct {
	mu       sync.RWMutex
	dir      string
	nodes    map[string]agent.Message
	branches *BranchesFile
	session  *SessionFile
	clock    func() time.Time
}

func atomicWriteJSON(path string, data interface{}) error {
	dir := filepath.Dir(path)
	tmpFile, err := os.CreateTemp(dir, "atomic-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	defer func() {
		if _, err := os.Stat(tmpPath); err == nil {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0600); err != nil {
		_ = tmpFile.Close()
		return err
	}

	encoder := json.NewEncoder(tmpFile)
	if err := encoder.Encode(data); err != nil {
		_ = tmpFile.Close()
		return err
	}

	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	return os.Rename(tmpPath, path)
}

func NewStore(dir string, clock func() time.Time) (*Store, error) {
	if clock == nil {
		clock = time.Now
	}

	// 1. Load session.json
	sessionPath := filepath.Join(dir, "session.json")
	sessionData, err := os.ReadFile(sessionPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read session.json: %w", err)
	}

	var session SessionFile
	if err := json.Unmarshal(sessionData, &session); err != nil {
		return nil, fmt.Errorf("failed to parse session.json: %w", err)
	}

	if session.SchemaVersion != 1 && session.SchemaVersion != 2 {
		return nil, fmt.Errorf("unknown schema version %d in session.json, expected 1 or 2", session.SchemaVersion)
	}

	// 2. Load nodes.jsonl
	nodes := make(map[string]agent.Message)
	nodesPath := filepath.Join(dir, "nodes.jsonl")
	nodesFile, err := os.OpenFile(nodesPath, os.O_RDONLY|os.O_CREATE, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to open nodes.jsonl: %w", err)
	}
	defer nodesFile.Close()

	scanner := bufio.NewScanner(nodesFile)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var msg agent.Message
		if err := json.Unmarshal(line, &msg); err != nil {
			return nil, fmt.Errorf("line %d: malformed JSON in nodes.jsonl: %w", lineNum, err)
		}

		if _, exists := nodes[msg.ID]; exists {
			return nil, fmt.Errorf("duplicate node ID: %s", msg.ID)
		}
		nodes[msg.ID] = msg
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed reading nodes.jsonl: %w", err)
	}

	// Helper to find latest leaf
	findLatestLeaf := func() string {
		if len(nodes) == 0 {
			return ""
		}
		parentIDs := make(map[string]bool)
		for _, node := range nodes {
			if node.ParentID != "" {
				parentIDs[node.ParentID] = true
			}
		}
		var latest agent.Message
		for _, node := range nodes {
			if !parentIDs[node.ID] {
				if latest.ID == "" || node.CreatedAt.After(latest.CreatedAt) {
					latest = node
				}
			}
		}
		if latest.ID == "" {
			// Cyclic fallback
			for _, node := range nodes {
				if latest.ID == "" || node.CreatedAt.After(latest.CreatedAt) {
					latest = node
				}
			}
		}
		return latest.ID
	}

	// 3. Load branches.json
	branchesPath := filepath.Join(dir, "branches.json")
	var branches BranchesFile
	branchesData, err := os.ReadFile(branchesPath)
	if err != nil {
		if os.IsNotExist(err) {
			// Recovery: missing branches.json
			fmt.Fprintf(os.Stderr, "warning: branches.json missing, recovering branches from nodes\n")
			fallbackID := findLatestLeaf()
			branches = BranchesFile{
				SchemaVersion:  SchemaVersion,
				ActiveBranchID: "main",
				Branches: map[string]BranchInfo{
					"main": {HeadNodeID: fallbackID, Label: "main"},
				},
			}
			// Write branches.json
			if err := atomicWriteJSON(branchesPath, branches); err != nil {
				return nil, fmt.Errorf("failed to recover and write branches.json: %w", err)
			}
		} else {
			return nil, fmt.Errorf("failed to read branches.json: %w", err)
		}
	} else {
		if err := json.Unmarshal(branchesData, &branches); err != nil {
			return nil, fmt.Errorf("failed to parse branches.json: %w", err)
		}
		if branches.SchemaVersion != 1 && branches.SchemaVersion != 2 {
			return nil, fmt.Errorf("unknown schema version %d in branches.json, expected 1 or 2", branches.SchemaVersion)
		}
	}

	// 4. Validate branch head pointing to missing node
	if branches.ActiveBranchID == "" {
		branches.ActiveBranchID = "main"
	}
	if branches.Branches == nil {
		branches.Branches = make(map[string]BranchInfo)
	}

	activeBranch, hasActiveBranch := branches.Branches[branches.ActiveBranchID]
	if !hasActiveBranch {
		fallbackID := findLatestLeaf()
		fmt.Fprintf(os.Stderr, "warning: active branch %s missing in branches.json, falling back to leaf %s\n", branches.ActiveBranchID, fallbackID)
		branches.Branches[branches.ActiveBranchID] = BranchInfo{HeadNodeID: fallbackID, Label: branches.ActiveBranchID}
		if err := atomicWriteJSON(branchesPath, branches); err != nil {
			return nil, fmt.Errorf("failed to write branches.json recovery: %w", err)
		}
		activeBranch = branches.Branches[branches.ActiveBranchID]
	}

	if activeBranch.HeadNodeID != "" {
		if _, exists := nodes[activeBranch.HeadNodeID]; !exists {
			fallbackID := findLatestLeaf()
			fmt.Fprintf(os.Stderr, "warning: branch %s head points to missing node %s, falling back to leaf %s\n", branches.ActiveBranchID, activeBranch.HeadNodeID, fallbackID)
			activeBranch.HeadNodeID = fallbackID
			branches.Branches[branches.ActiveBranchID] = activeBranch
			if err := atomicWriteJSON(branchesPath, branches); err != nil {
				return nil, fmt.Errorf("failed to write branches.json recovery: %w", err)
			}
		}
	}

	// Mirror to session in case session.ActiveBranchID/ActiveNodeID is out of sync
	if session.ActiveBranchID != branches.ActiveBranchID || session.ActiveNodeID != branches.Branches[branches.ActiveBranchID].HeadNodeID {
		session.ActiveBranchID = branches.ActiveBranchID
		session.ActiveNodeID = branches.Branches[branches.ActiveBranchID].HeadNodeID
		session.UpdatedAt = clock()
		if err := atomicWriteJSON(sessionPath, session); err != nil {
			return nil, fmt.Errorf("failed to mirror recovery to session.json: %w", err)
		}
	}

	store := &Store{
		dir:      dir,
		nodes:    nodes,
		branches: &branches,
		session:  &session,
		clock:    clock,
	}

	// Make sure index.json is also mirrored
	if err := store.mirrorToIndex(); err != nil {
		return nil, fmt.Errorf("failed to mirror to index.json: %w", err)
	}

	return store, nil
}

func (s *Store) AppendNode(node agent.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Validate duplicate ID
	if _, exists := s.nodes[node.ID]; exists {
		return fmt.Errorf("duplicate node ID: %s", node.ID)
	}

	// Validate parent
	if node.ParentID != "" {
		if _, exists := s.nodes[node.ParentID]; !exists {
			return fmt.Errorf("parent node %s does not exist", node.ParentID)
		}
	}

	// Append to nodes.jsonl
	nodesPath := filepath.Join(s.dir, "nodes.jsonl")
	f, err := os.OpenFile(nodesPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := f.Chmod(0600); err != nil {
		return err
	}

	data, err := json.Marshal(node)
	if err != nil {
		return err
	}

	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}

	if err := f.Sync(); err != nil {
		return err
	}

	// Update in-memory index
	s.nodes[node.ID] = node

	return nil
}

func (s *Store) UpdateHead(branchID string, nodeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Ensure the node ID actually exists (can be empty for an empty branch)
	if nodeID != "" {
		if _, exists := s.nodes[nodeID]; !exists {
			return fmt.Errorf("node %s does not exist", nodeID)
		}
	}

	// Update branch head in-memory
	b, ok := s.branches.Branches[branchID]
	if !ok {
		b = BranchInfo{Label: branchID}
	}
	b.HeadNodeID = nodeID
	s.branches.Branches[branchID] = b
	s.branches.ActiveBranchID = branchID

	// Write branches.json atomically
	branchesPath := filepath.Join(s.dir, "branches.json")
	if err := atomicWriteJSON(branchesPath, s.branches); err != nil {
		return err
	}

	// Mirror to session.json
	s.session.ActiveBranchID = branchID
	s.session.ActiveNodeID = nodeID
	s.session.UpdatedAt = s.clock()

	sessionPath := filepath.Join(s.dir, "session.json")
	if err := atomicWriteJSON(sessionPath, s.session); err != nil {
		return err
	}

	// Mirror to index.json
	return s.mirrorToIndex()
}

func (s *Store) Model() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.session.Model
}

func (s *Store) SetModel(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session.Model = id
	s.session.UpdatedAt = s.clock()
	sessionPath := filepath.Join(s.dir, "session.json")
	return atomicWriteJSON(sessionPath, s.session)
}

func (s *Store) ReasoningEffort() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.session.ReasoningEffort
}

func (s *Store) SetReasoningEffort(level string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.session.ReasoningEffort = level
	s.session.UpdatedAt = s.clock()
	sessionPath := filepath.Join(s.dir, "session.json")
	return atomicWriteJSON(sessionPath, s.session)
}

func applyCompaction(path []agent.Message) []agent.Message {
	var compactionNode *agent.Message
	var compactionIdx = -1

	// Walk from leaf (end of path) to root (start of path) to find the latest compaction node
	for i := len(path) - 1; i >= 0; i-- {
		if path[i].Role == agent.RoleCompaction {
			compactionNode = &path[i]
			compactionIdx = i
			break
		}
	}

	if compactionNode == nil {
		return path
	}

	// Build summary message
	summaryText := fmt.Sprintf("The conversation history before this point was compacted into the following summary:\n\n<summary>\n%s\n</summary>", compactionNode.Summary)
	summaryMsg := agent.Message{
		ID:        compactionNode.ID + "_summary",
		ParentID:  compactionNode.ParentID,
		TurnID:    compactionNode.TurnID,
		Role:      "system",
		CreatedAt: compactionNode.CreatedAt,
		Content: []agent.ContentPart{
			{
				Type: agent.PartText,
				Text: summaryText,
			},
		},
		Status: agent.StatusComplete,
	}

	var context []agent.Message
	context = append(context, summaryMsg)

	// Emit kept messages (from FirstKeptNodeID up to the compaction node, exclusive)
	if compactionNode.FirstKeptNodeID != "" {
		foundFirstKept := false
		for i := 0; i < compactionIdx; i++ {
			if path[i].ID == compactionNode.FirstKeptNodeID {
				foundFirstKept = true
			}
			if foundFirstKept {
				context = append(context, path[i])
			}
		}
	}

	// Emit messages after compaction
	for i := compactionIdx + 1; i < len(path); i++ {
		context = append(context, path[i])
	}

	return context
}

func (s *Store) LoadBranchContext(branchID string) ([]agent.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var startID string
	if branchID == s.session.ActiveBranchID {
		startID = s.session.ActiveNodeID
	} else {
		b, ok := s.branches.Branches[branchID]
		if !ok {
			return nil, nil
		}
		startID = b.HeadNodeID
	}

	var context []agent.Message
	currID := startID
	for currID != "" {
		node, ok := s.nodes[currID]
		if !ok {
			break
		}
		context = append([]agent.Message{node}, context...)
		currID = node.ParentID
	}
	return applyCompaction(context), nil
}

func (s *Store) LoadRawBranchContext(branchID string) ([]agent.Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var startID string
	if branchID == s.session.ActiveBranchID {
		startID = s.session.ActiveNodeID
	} else {
		b, ok := s.branches.Branches[branchID]
		if !ok {
			return nil, nil
		}
		startID = b.HeadNodeID
	}

	var context []agent.Message
	currID := startID
	for currID != "" {
		node, ok := s.nodes[currID]
		if !ok {
			break
		}
		context = append([]agent.Message{node}, context...)
		currID = node.ParentID
	}
	return context, nil
}

func (s *Store) BranchAt(nodeID string, branchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if nodeID != "" {
		if _, exists := s.nodes[nodeID]; !exists {
			return fmt.Errorf("node %s does not exist", nodeID)
		}
	}

	s.branches.Branches[branchID] = BranchInfo{
		HeadNodeID: nodeID,
		Label:      branchID,
	}
	s.branches.ActiveBranchID = branchID

	branchesPath := filepath.Join(s.dir, "branches.json")
	if err := atomicWriteJSON(branchesPath, s.branches); err != nil {
		return err
	}

	s.session.ActiveBranchID = branchID
	s.session.ActiveNodeID = nodeID
	s.session.UpdatedAt = s.clock()

	sessionPath := filepath.Join(s.dir, "session.json")
	if err := atomicWriteJSON(sessionPath, s.session); err != nil {
		return err
	}

	return s.mirrorToIndex()
}

func (s *Store) SwitchBranch(branchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	b, exists := s.branches.Branches[branchID]
	if !exists {
		return fmt.Errorf("branch %s does not exist", branchID)
	}

	s.branches.ActiveBranchID = branchID
	branchesPath := filepath.Join(s.dir, "branches.json")
	if err := atomicWriteJSON(branchesPath, s.branches); err != nil {
		return err
	}

	s.session.ActiveBranchID = branchID
	s.session.ActiveNodeID = b.HeadNodeID
	s.session.UpdatedAt = s.clock()

	sessionPath := filepath.Join(s.dir, "session.json")
	if err := atomicWriteJSON(sessionPath, s.session); err != nil {
		return err
	}

	return s.mirrorToIndex()
}

func (s *Store) Navigate(direction string, targetID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var nextID string
	switch direction {
	case "node":
		if targetID == "" {
			return "", fmt.Errorf("target node ID required")
		}
		if _, exists := s.nodes[targetID]; !exists {
			return "", fmt.Errorf("node %s does not exist", targetID)
		}
		nextID = targetID

	case "parent":
		if s.session.ActiveNodeID == "" {
			return "", fmt.Errorf("cannot navigate parent of empty session")
		}
		curr, exists := s.nodes[s.session.ActiveNodeID]
		if !exists {
			return "", fmt.Errorf("current active node %s does not exist in store", s.session.ActiveNodeID)
		}
		if curr.ParentID == "" {
			return "", fmt.Errorf("already at root node")
		}
		nextID = curr.ParentID

	case "child":
		var children []agent.Message
		for _, node := range s.nodes {
			if node.ParentID == s.session.ActiveNodeID {
				children = append(children, node)
			}
		}
		if len(children) == 0 {
			return "", fmt.Errorf("no children found for node %s", s.session.ActiveNodeID)
		}

		if targetID != "" {
			found := false
			for _, c := range children {
				if c.ID == targetID {
					nextID = targetID
					found = true
					break
				}
			}
			if !found {
				return "", fmt.Errorf("node %s is not a child of %s", targetID, s.session.ActiveNodeID)
			}
		} else {
			var latest agent.Message
			for _, c := range children {
				if latest.ID == "" || c.CreatedAt.After(latest.CreatedAt) {
					latest = c
				}
			}
			nextID = latest.ID
		}

	case "sibling":
		if s.session.ActiveNodeID == "" {
			return "", fmt.Errorf("cannot navigate sibling of empty session")
		}
		curr, exists := s.nodes[s.session.ActiveNodeID]
		if !exists {
			return "", fmt.Errorf("current active node %s does not exist in store", s.session.ActiveNodeID)
		}
		parentID := curr.ParentID

		var siblings []agent.Message
		for _, node := range s.nodes {
			if node.ParentID == parentID && node.ID != s.session.ActiveNodeID {
				siblings = append(siblings, node)
			}
		}
		if len(siblings) == 0 {
			return "", fmt.Errorf("no siblings found for node %s", s.session.ActiveNodeID)
		}

		if targetID != "" {
			found := false
			for _, sib := range siblings {
				if sib.ID == targetID {
					nextID = targetID
					found = true
					break
				}
			}
			if !found {
				return "", fmt.Errorf("node %s is not a sibling of %s", targetID, s.session.ActiveNodeID)
			}
		} else {
			var latest agent.Message
			for _, sib := range siblings {
				if latest.ID == "" || sib.CreatedAt.After(latest.CreatedAt) {
					latest = sib
				}
			}
			nextID = latest.ID
		}

	default:
		if targetID != "" {
			if _, exists := s.nodes[targetID]; !exists {
				return "", fmt.Errorf("node %s does not exist", targetID)
			}
			nextID = targetID
		} else {
			return "", fmt.Errorf("invalid navigation direction: %s", direction)
		}
	}

	s.session.ActiveNodeID = nextID
	s.session.UpdatedAt = s.clock()

	sessionPath := filepath.Join(s.dir, "session.json")
	if err := atomicWriteJSON(sessionPath, s.session); err != nil {
		return "", err
	}

	if err := s.mirrorToIndex(); err != nil {
		return "", err
	}

	return nextID, nil
}

func (s *Store) ActiveBranchID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.session.ActiveBranchID
}

// Branches returns a copy of all branches in the session and the active branch ID.
func (s *Store) Branches() (map[string]BranchInfo, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make(map[string]BranchInfo)
	for k, v := range s.branches.Branches {
		res[k] = v
	}
	return res, s.branches.ActiveBranchID
}

func (s *Store) ActiveNodeID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.session.ActiveNodeID
}

func (s *Store) GetNode(nodeID string) (agent.Message, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	node, exists := s.nodes[nodeID]
	return node, exists
}

func (s *Store) mirrorToIndex() error {
	indexPath := filepath.Join(filepath.Dir(s.dir), "index.json")

	var index IndexFile
	data, err := os.ReadFile(indexPath)
	if err == nil {
		if err := json.Unmarshal(data, &index); err != nil {
			return fmt.Errorf("failed to unmarshal index.json: %w", err)
		}
		if index.SchemaVersion != 1 && index.SchemaVersion != 2 {
			return fmt.Errorf("unknown schema version %d in index.json, expected 1 or 2", index.SchemaVersion)
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	found := false
	for i, sess := range index.Sessions {
		if sess.ID == s.session.SessionID {
			index.Sessions[i].ActiveBranchID = s.session.ActiveBranchID
			index.Sessions[i].UpdatedAt = s.session.UpdatedAt
			found = true
			break
		}
	}

	if !found {
		index.Sessions = append(index.Sessions, IndexSession{
			ID:             s.session.SessionID,
			Name:           s.session.Name,
			WorkingDir:     s.session.WorkingDir,
			UpdatedAt:      s.session.UpdatedAt,
			ActiveBranchID: s.session.ActiveBranchID,
		})
	}

	index.SchemaVersion = SchemaVersion
	return atomicWriteJSON(indexPath, index)
}
