package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/petergabriel-dev/focus/internal/agent"
	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/config"
	"github.com/petergabriel-dev/focus/internal/provider"
	"github.com/petergabriel-dev/focus/internal/session"
	"github.com/petergabriel-dev/focus/internal/tools"
)

// UIEvent represents any event sent from the agent run to the UI channel.
type UIEvent interface {
	isUIEvent()
}

type TextDeltaMsg struct {
	Delta string
}

func (TextDeltaMsg) isUIEvent() {}

type ThinkingDeltaMsg struct {
	Delta string
}

func (ThinkingDeltaMsg) isUIEvent() {}

type ToolCallStartMsg struct {
	Name string
	ID   string
}

func (ToolCallStartMsg) isUIEvent() {}

type ToolResultMsg struct {
	Name    string
	CallID  string
	Content string
	IsError bool
}

func (ToolResultMsg) isUIEvent() {}

type RunFinishedMsg struct {
	Usage *provider.Usage
}

func (RunFinishedMsg) isUIEvent() {}

type RunErrorMsg struct {
	Error error
}

func (RunErrorMsg) isUIEvent() {}

type ExhaustedMsg struct {
	Message  string
	PlanType string
	ResetsAt string
}

func (ExhaustedMsg) isUIEvent() {}

type AbortedMsg struct {
	Reason string
}

func (AbortedMsg) isUIEvent() {}

type CompactionMsg struct {
	Status  string // "start", "success", "error"
	Message string
}

func (CompactionMsg) isUIEvent() {}

// agentRunner supports mocking the agent in unit tests.
type agentRunner interface {
	Run(ctx context.Context, branchID string, userInput string, maxTurnSteps int) error
}

// App encapsulates the application boundary and wireup of the agent loop.
type App struct {
	mu           sync.Mutex
	sessMgr      *session.Manager
	store        *session.Store
	workingDir   string
	activeModel  provider.Model
	activeEffort provider.ThinkingLevel
	cancelFunc   context.CancelFunc
	newAgentFunc func(prov any, reg any, store agent.SessionStore, prompt agent.SystemPromptSource, sink agent.EventSink) agentRunner
	maxTurns     int
	httpClient   *http.Client
	fallbackAuth provider.Auth
}

// NewApp creates a new App boundary instance.
func NewApp(sessMgr *session.Manager, workingDir string) *App {
	return &App{
		sessMgr:      sessMgr,
		workingDir:   workingDir,
		activeModel:  provider.DefaultModel(),
		activeEffort: provider.ThinkingLevelMedium,
		maxTurns:     25,
	}
}

// SetFallbackAuth sets the fallback credentials to be used instead of browser-based OAuth.
func (a *App) SetFallbackAuth(auth provider.Auth) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.fallbackAuth = auth
}

// FallbackAuth returns the current fallback credentials, if any.
func (a *App) FallbackAuth() provider.Auth {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.fallbackAuth
}

// ActiveModel returns the currently selected Codex Responses model.
func (a *App) ActiveModel() provider.Model {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activeModel
}

// SetActiveModel updates the active Codex Responses model for future turns, persists it, and re-clamps effort.
func (a *App) SetActiveModel(m provider.Model) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.activeModel = m

	if a.store != nil {
		_ = a.store.SetModel(m.ID)
	}

	clamped := provider.ClampThinkingLevel(m, a.activeEffort)
	a.activeEffort = clamped

	if a.store != nil {
		_ = a.store.SetReasoningEffort(string(clamped))
	}
}

// ActiveEffort returns the currently selected thinking level effort.
func (a *App) ActiveEffort() provider.ThinkingLevel {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.activeEffort
}

// SetActiveEffort updates the active thinking level effort for future turns and persists it.
func (a *App) SetActiveEffort(level provider.ThinkingLevel) {
	a.mu.Lock()
	defer a.mu.Unlock()

	clamped := provider.ClampThinkingLevel(a.activeModel, level)
	a.activeEffort = clamped

	if a.store != nil {
		_ = a.store.SetReasoningEffort(string(clamped))
	}
}

// MaxTurns returns the configured maximum turns per run.
func (a *App) MaxTurns() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.maxTurns
}

// SetMaxTurns sets the configured maximum turns per run.
func (a *App) SetMaxTurns(turns int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.maxTurns = turns
}

// Cancel terminates any in-flight agent run turn context.
func (a *App) Cancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancelFunc != nil {
		a.cancelFunc()
		a.cancelFunc = nil
	}
}

// StartTurn builds and initiates a multi-turn agent run in a goroutine, returning an event channel.
func (a *App) StartTurn(ctx context.Context, userInput string) (<-chan UIEvent, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.store == nil {
		return nil, errors.New("no active session open")
	}

	// Make sure we cancel any previous active run context first
	if a.cancelFunc != nil {
		a.cancelFunc()
	}

	runCtx, cancel := context.WithCancel(ctx)
	a.cancelFunc = cancel

	ch := make(chan UIEvent, 256)
	sink := &channelEventSink{
		ctx: runCtx,
		ch:  ch,
	}

	// 1. Authenticate and build provider client
	var client *provider.CodexClient
	var modelOverride *provider.Model
	var effortOverride *provider.ThinkingLevel

	if a.fallbackAuth != nil {
		client = provider.NewCodexClient(a.fallbackAuth, a.httpClient)
		if apiKey, ok := a.fallbackAuth.(*auth.APIKey); ok && apiKey.DefaultModel != "" {
			m, _ := provider.ModelByID(apiKey.DefaultModel)
			modelOverride = &m
			clamped := provider.ClampThinkingLevel(m, a.activeEffort)
			effortOverride = &clamped
		}
	} else {
		creds, err := auth.EnsureValid(runCtx)
		if err != nil {
			cancel()
			return nil, err
		}
		client = provider.NewCodexClient(creds, a.httpClient)
	}

	// 2. Build tool registry with real OS components
	fs := tools.RealFileSystem{}
	runner := tools.NewRealProcessRunner()
	pm := tools.NewPathMutex()
	readTool := tools.NewReadTool(fs, a.workingDir)
	writeTool := tools.NewWriteTool(fs, a.workingDir, pm)
	editTool := tools.NewEditTool(fs, a.workingDir, pm)
	bashTool := tools.NewBashTool(fs, runner, a.workingDir)
	registry := tools.NewRegistry(readTool, writeTool, editTool, bashTool)

	promptSource := agent.NewDefaultSystemPromptSource()
	var agRunner agentRunner
	if a.newAgentFunc != nil {
		agRunner = a.newAgentFunc(client, registry, a.store, promptSource, sink)
	} else {
		realAgent := agent.NewAgent(client, registry, a.store, promptSource, sink, nil, nil)
		realAgent.Model = a.activeModel
		realAgent.ReasoningEffort = a.activeEffort
		agRunner = realAgent
	}

	if realAgent, ok := agRunner.(*agent.Agent); ok {
		if modelOverride != nil {
			realAgent.Model = *modelOverride
		}
		if effortOverride != nil {
			realAgent.ReasoningEffort = *effortOverride
		}
	}

	activeBranch := a.store.ActiveBranchID()
	if activeBranch == "" {
		activeBranch = "main"
	}

	go func() {
		defer func() {
			close(ch)
			a.mu.Lock()
			a.cancelFunc = nil
			a.mu.Unlock()
		}()

		maxTurns := a.MaxTurns()
		err := agRunner.Run(runCtx, activeBranch, userInput, maxTurns)
		if err != nil {
			var appEv UIEvent
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				appEv = AbortedMsg{Reason: err.Error()}
			} else if usageErr, ok := err.(*provider.UsageExhausted); ok {
				appEv = ExhaustedMsg{
					Message:  usageErr.Message,
					PlanType: usageErr.PlanType,
					ResetsAt: usageErr.ResetsAt,
				}
			} else {
				appEv = RunErrorMsg{Error: err}
			}
			ch <- appEv
			return
		}

		var usage *provider.Usage
		hasStepCapReached := false
		sink.mu.Lock()
		if sink.hasUsage {
			u := sink.accumulatedUsage
			usage = &u
		}
		if sink.stepCapReached {
			hasStepCapReached = true
		}
		sink.mu.Unlock()

		if hasStepCapReached {
			ch <- AbortedMsg{Reason: "max turns exceeded"}
			return
		}

		ch <- RunFinishedMsg{Usage: usage}
	}()

	return ch, nil
}

// channelEventSink bridges agent loop internal events to the public UIEvent channel.
type channelEventSink struct {
	ctx              context.Context
	ch               chan<- UIEvent
	mu               sync.Mutex
	accumulatedUsage provider.Usage
	hasUsage         bool
	stepCapReached   bool
}

func (s *channelEventSink) Emit(ev agent.AgentEvent) {
	var appEv UIEvent
	switch ev.Type {
	case "text_delta":
		if delta, ok := ev.Payload.(string); ok {
			appEv = TextDeltaMsg{Delta: delta}
		}
	case "thinking_delta":
		if delta, ok := ev.Payload.(string); ok {
			appEv = ThinkingDeltaMsg{Delta: delta}
		}
	case "tool_call_start":
		if tc, ok := ev.Payload.(*provider.ToolCall); ok {
			appEv = ToolCallStartMsg{Name: tc.Name, ID: tc.ID}
		}
	case "tool_result":
		if tr, ok := ev.Payload.(agent.AgentToolResult); ok {
			appEv = ToolResultMsg{
				Name:    tr.Name,
				CallID:  tr.CallID,
				Content: tr.Content,
				IsError: tr.IsError,
			}
		}
	case "assistant_stream_done":
		var msg agent.Message
		var ok bool
		if msg, ok = ev.Payload.(agent.Message); !ok {
			var msgPtr *agent.Message
			if msgPtr, ok = ev.Payload.(*agent.Message); ok && msgPtr != nil {
				msg = *msgPtr
			}
		}
		if ok {
			s.mu.Lock()
			s.accumulatedUsage.Input += msg.Usage.Input
			s.accumulatedUsage.Output += msg.Usage.Output
			s.accumulatedUsage.CacheRead += msg.Usage.CacheRead
			s.accumulatedUsage.CacheWrite += msg.Usage.CacheWrite
			s.accumulatedUsage.TotalTokens += msg.Usage.TotalTokens
			s.hasUsage = true
			s.mu.Unlock()
		}
	case "step_cap_reached":
		s.mu.Lock()
		s.stepCapReached = true
		s.mu.Unlock()
	case "error":
		if msg, ok := ev.Payload.(string); ok {
			appEv = RunErrorMsg{Error: errors.New(msg)}
		}
	case "aborted":
		if msg, ok := ev.Payload.(string); ok {
			appEv = AbortedMsg{Reason: msg}
		}
	case "compaction_start":
		appEv = CompactionMsg{Status: "start", Message: "Session auto-compaction started"}
	case "compaction_success":
		appEv = CompactionMsg{Status: "success", Message: "Session auto-compaction succeeded"}
	case "compaction_error":
		if msg, ok := ev.Payload.(string); ok {
			appEv = CompactionMsg{Status: "error", Message: msg}
		} else {
			appEv = CompactionMsg{Status: "error", Message: "auto-compaction failed"}
		}
	}

	if appEv != nil {
		select {
		case s.ch <- appEv:
		case <-s.ctx.Done():
		}
	}
}

// ListSessions lists all known sessions from the manager.
func (a *App) ListSessions() ([]session.IndexSession, error) {
	return a.sessMgr.List()
}

// NewSession creates and registers a new session directory in the current workspace.
func (a *App) NewSession(name string) (string, error) {
	return a.sessMgr.Create(a.workingDir, name)
}

// ResumeSession loads and opens the store for an existing session by ID.
func (a *App) ResumeSession(sessionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	store, err := a.sessMgr.Open(sessionID)
	if err != nil {
		return err
	}
	a.store = store

	persistedModelID := store.Model()
	var activeModel provider.Model
	if persistedModelID != "" {
		var found bool
		if activeModel, found = provider.ModelByID(persistedModelID); !found {
			activeModel = provider.DefaultModel()
		}
	} else {
		activeModel = provider.DefaultModel()
	}

	persistedEffortStr := store.ReasoningEffort()
	var activeEffort provider.ThinkingLevel
	if persistedEffortStr != "" {
		activeEffort = provider.ClampThinkingLevel(activeModel, provider.ThinkingLevel(persistedEffortStr))
	} else {
		activeEffort = provider.ClampThinkingLevel(activeModel, provider.ThinkingLevelMedium)
	}

	a.activeModel = activeModel
	a.activeEffort = activeEffort

	return nil
}

// History returns the conversation messages for the current active branch.
func (a *App) History() ([]agent.Message, error) {
	a.mu.Lock()
	store := a.store
	a.mu.Unlock()

	if store == nil {
		return nil, errors.New("no active session")
	}
	return store.LoadBranchContext(store.ActiveBranchID())
}

// Branches returns the mapping of branch info and the active branch ID.
func (a *App) Branches() (map[string]session.BranchInfo, string, error) {
	a.mu.Lock()
	store := a.store
	a.mu.Unlock()

	if store == nil {
		return nil, "", errors.New("no active session")
	}
	branches, activeBranchID := store.Branches()
	return branches, activeBranchID, nil
}

// Fork creates a new branch name starting from the specified node ID, and switches to it.
func (a *App) Fork(nodeID string, newBranchName string) error {
	a.mu.Lock()
	store := a.store
	a.mu.Unlock()

	if store == nil {
		return errors.New("no active session")
	}
	return store.BranchAt(nodeID, newBranchName)
}

// SwitchBranch switches the current active branch.
func (a *App) SwitchBranch(branchName string) error {
	a.mu.Lock()
	store := a.store
	a.mu.Unlock()

	if store == nil {
		return errors.New("no active session")
	}
	return store.SwitchBranch(branchName)
}

// Compact manually triggers a compaction of the active branch's history with the given custom instructions.
func (a *App) Compact(instructions string) error {
	a.mu.Lock()
	store := a.store
	activeModel := a.activeModel
	httpClient := a.httpClient
	a.mu.Unlock()

	if store == nil {
		return errors.New("no active session")
	}

	ctx := context.Background()
	creds, err := auth.EnsureValid(ctx)
	if err != nil {
		return err
	}

	client := provider.NewCodexClient(creds, httpClient)

	settings, err := config.LoadSettings()
	if err != nil {
		return err
	}

	branchID := store.ActiveBranchID()
	if branchID == "" {
		branchID = "main"
	}

	idGen := func() string {
		bytes := make([]byte, 16)
		_, _ = rand.Read(bytes)
		return hex.EncodeToString(bytes)
	}

	return agent.Compact(ctx, client, store, branchID, settings.Compaction, activeModel, instructions, idGen, time.Now)
}
