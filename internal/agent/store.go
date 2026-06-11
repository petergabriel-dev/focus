package agent

import (
	"sync"
)

// SessionStore defines the interface for branching session node persistence.
type SessionStore interface {
	AppendNode(node Message) error
	LoadBranchContext(branchID string) ([]Message, error)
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
	return context, nil
}
