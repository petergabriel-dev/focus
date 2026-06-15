package agent

import (
	"fmt"
	"sync"
)

// SessionStore defines the interface for branching session node persistence.
type SessionStore interface {
	AppendNode(node Message) error
	LoadBranchContext(branchID string) ([]Message, error)
	LoadRawBranchContext(branchID string) ([]Message, error)
	UpdateHead(branchID string, nodeID string) error
}

// MemorySessionStore implements an in-memory SessionStore for testing and M3.
type MemorySessionStore struct {
	mu       sync.RWMutex
	nodes    map[string]Message
	branches map[string]string // branchID -> headNodeID
}

// NewMemorySessionStore constructs an initialized MemorySessionStore.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{
		nodes:    make(map[string]Message),
		branches: make(map[string]string),
	}
}

// AppendNode appends a message node to the session transcript tree.
func (s *MemorySessionStore) AppendNode(node Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes[node.ID] = node
	return nil
}

// UpdateHead updates the head pointer of a branch to reference a node ID.
func (s *MemorySessionStore) UpdateHead(branchID string, nodeID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.branches[branchID] = nodeID
	return nil
}

func applyCompaction(path []Message) []Message {
	var compactionNode *Message
	var compactionIdx = -1

	// Walk from leaf (end of path) to root (start of path) to find the latest compaction node
	for i := len(path) - 1; i >= 0; i-- {
		if path[i].Role == RoleCompaction {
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
	summaryMsg := Message{
		ID:              compactionNode.ID + "_summary",
		ParentID:        compactionNode.ParentID,
		TurnID:          compactionNode.TurnID,
		Role:            "system",
		CreatedAt:       compactionNode.CreatedAt,
		Content: []ContentPart{
			{
				Type: PartText,
				Text: summaryText,
			},
		},
		Status:          StatusComplete,
		Summary:         "",
		FirstKeptNodeID: "",
		TokensBefore:    0,
	}

	var context []Message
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

// LoadBranchContext resolves parent node links recursively from a branch head
// and returns the chronological sequence of transcript messages.
func (s *MemorySessionStore) LoadBranchContext(branchID string) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	headID, ok := s.branches[branchID]
	if !ok {
		return nil, nil
	}

	var context []Message
	currID := headID
	for currID != "" {
		node, ok := s.nodes[currID]
		if !ok {
			break
		}
		// Prepend to maintain chronological order
		context = append([]Message{node}, context...)
		currID = node.ParentID
	}
	return applyCompaction(context), nil
}

func (s *MemorySessionStore) LoadRawBranchContext(branchID string) ([]Message, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	headID, ok := s.branches[branchID]
	if !ok {
		return nil, nil
	}

	var context []Message
	currID := headID
	for currID != "" {
		node, ok := s.nodes[currID]
		if !ok {
			break
		}
		context = append([]Message{node}, context...)
		currID = node.ParentID
	}
	return context, nil
}
