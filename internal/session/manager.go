package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/petergabriel-dev/focus/internal/agent"
)

type Manager struct {
	sessionsRoot string
	clock        func() time.Time
	idGen        func() string
}

func NewManager(sessionsRoot string, clock func() time.Time, idGen func() string) *Manager {
	if clock == nil {
		clock = time.Now
	}
	if idGen == nil {
		idGen = func() string {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			return fmt.Sprintf("sess_%s", hex.EncodeToString(b))
		}
	}
	return &Manager{
		sessionsRoot: sessionsRoot,
		clock:        clock,
		idGen:        idGen,
	}
}

func (m *Manager) SessionsRoot() string {
	return m.sessionsRoot
}

func (m *Manager) Create(workingDir string, name string) (string, error) {
	if err := os.MkdirAll(m.sessionsRoot, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(m.sessionsRoot, 0700); err != nil {
		return "", err
	}

	id := m.idGen()
	sessionDir := filepath.Join(m.sessionsRoot, id)
	if err := os.MkdirAll(sessionDir, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(sessionDir, 0700); err != nil {
		return "", err
	}

	now := m.clock()
	session := SessionFile{
		SchemaVersion:   SchemaVersion,
		SessionID:       id,
		CreatedAt:       now,
		UpdatedAt:       now,
		WorkingDir:      workingDir,
		Name:            name,
		ActiveBranchID:  "main",
		ActiveNodeID:    "",
		Model:           "gpt-5.4",
		ReasoningEffort: "medium",
	}
	if err := atomicWriteJSON(filepath.Join(sessionDir, "session.json"), session); err != nil {
		return "", err
	}

	branches := BranchesFile{
		SchemaVersion:  SchemaVersion,
		ActiveBranchID: "main",
		Branches: map[string]BranchInfo{
			"main": {HeadNodeID: "", Label: "main"},
		},
	}
	if err := atomicWriteJSON(filepath.Join(sessionDir, "branches.json"), branches); err != nil {
		return "", err
	}

	if err := os.WriteFile(filepath.Join(sessionDir, "nodes.jsonl"), []byte(""), 0600); err != nil {
		return "", err
	}

	indexPath := filepath.Join(m.sessionsRoot, "index.json")
	var index IndexFile
	data, err := os.ReadFile(indexPath)
	if err == nil {
		if err := json.Unmarshal(data, &index); err != nil {
			return "", fmt.Errorf("failed to parse index.json: %w", err)
		}
		if index.SchemaVersion != 1 && index.SchemaVersion != 2 {
			return "", fmt.Errorf("unknown schema version %d in index.json, expected 1 or 2", index.SchemaVersion)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	index.Sessions = append(index.Sessions, IndexSession{
		ID:             id,
		Name:           name,
		WorkingDir:     workingDir,
		UpdatedAt:      now,
		ActiveBranchID: "main",
	})
	index.SchemaVersion = SchemaVersion
	if err := atomicWriteJSON(indexPath, index); err != nil {
		return "", err
	}

	return id, nil
}

func (m *Manager) List() ([]IndexSession, error) {
	indexPath := filepath.Join(m.sessionsRoot, "index.json")
	var index IndexFile
	data, err := os.ReadFile(indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	if err := json.Unmarshal(data, &index); err != nil {
		return nil, fmt.Errorf("failed to parse index.json: %w", err)
	}

	if index.SchemaVersion != 1 && index.SchemaVersion != 2 {
		return nil, fmt.Errorf("unknown schema version %d in index.json, expected 1 or 2", index.SchemaVersion)
	}

	return index.Sessions, nil
}

func (m *Manager) Open(id string) (*Store, error) {
	sessionDir := filepath.Join(m.sessionsRoot, id)
	return NewStore(sessionDir, m.clock)
}

func (m *Manager) ForkNewSession(srcID string, nodeID string) (string, error) {
	srcStore, err := m.Open(srcID)
	if err != nil {
		return "", fmt.Errorf("failed to open source session: %w", err)
	}

	_, exists := srcStore.GetNode(nodeID)
	if !exists {
		return "", fmt.Errorf("source node %s does not exist", nodeID)
	}

	var path []agent.Message
	currID := nodeID
	for currID != "" {
		node, exists := srcStore.GetNode(currID)
		if !exists {
			return "", fmt.Errorf("broken parent link: node %s does not exist", currID)
		}
		path = append([]agent.Message{node}, path...)
		currID = node.ParentID
	}

	forkedID := m.idGen()
	sessionDir := filepath.Join(m.sessionsRoot, forkedID)
	if err := os.MkdirAll(sessionDir, 0700); err != nil {
		return "", err
	}
	if err := os.Chmod(sessionDir, 0700); err != nil {
		return "", err
	}

	now := m.clock()
	session := SessionFile{
		SchemaVersion:  SchemaVersion,
		SessionID:      forkedID,
		CreatedAt:      now,
		UpdatedAt:      now,
		WorkingDir:     srcStore.session.WorkingDir,
		Name:           fmt.Sprintf("Fork of %s", srcStore.session.Name),
		ActiveBranchID: "main",
		ActiveNodeID:   nodeID,
		ForkedFrom: &ForkedFromInfo{
			SourceSessionID: srcID,
			SourceNodeID:    nodeID,
		},
		Model:           srcStore.session.Model,
		ReasoningEffort: srcStore.session.ReasoningEffort,
	}
	if err := atomicWriteJSON(filepath.Join(sessionDir, "session.json"), session); err != nil {
		return "", err
	}

	branches := BranchesFile{
		SchemaVersion:  SchemaVersion,
		ActiveBranchID: "main",
		Branches: map[string]BranchInfo{
			"main": {HeadNodeID: nodeID, Label: "main"},
		},
	}
	if err := atomicWriteJSON(filepath.Join(sessionDir, "branches.json"), branches); err != nil {
		return "", err
	}

	nodesPath := filepath.Join(sessionDir, "nodes.jsonl")
	f, err := os.OpenFile(nodesPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return "", err
	}
	defer f.Close()

	if err := f.Chmod(0600); err != nil {
		return "", err
	}

	for _, node := range path {
		data, err := json.Marshal(node)
		if err != nil {
			return "", err
		}
		if _, err := f.Write(append(data, '\n')); err != nil {
			return "", err
		}
	}
	if err := f.Sync(); err != nil {
		return "", err
	}

	indexPath := filepath.Join(m.sessionsRoot, "index.json")
	var index IndexFile
	idxData, err := os.ReadFile(indexPath)
	if err == nil {
		if err := json.Unmarshal(idxData, &index); err != nil {
			return "", fmt.Errorf("failed to parse index.json: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	index.Sessions = append(index.Sessions, IndexSession{
		ID:             forkedID,
		Name:           session.Name,
		WorkingDir:     session.WorkingDir,
		UpdatedAt:      now,
		ActiveBranchID: "main",
	})
	index.SchemaVersion = SchemaVersion
	if err := atomicWriteJSON(indexPath, index); err != nil {
		return "", err
	}

	return forkedID, nil
}
