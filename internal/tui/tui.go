package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/petergabriel-dev/focus/internal/agent"
	"github.com/petergabriel-dev/focus/internal/app"
	"github.com/petergabriel-dev/focus/internal/auth"
	"github.com/petergabriel-dev/focus/internal/provider"
)

// Msg wrapper for when the channel is closed.
type channelClosedMsg struct{}

type compactFinishedMsg struct {
	err error
}

// Model representing the TUI state.
type Model struct {
	app               *app.App
	viewport          viewport.Model
	textarea          textarea.Model
	spinner           spinner.Model
	status            string // "idle", "thinking", "streaming", "tool:<name>", "aborting", "error"
	errorMessage      string
	transcript        []transcriptItem
	eventChan         <-chan app.UIEvent
	width             int
	height            int
	thinkingCollapsed bool
	focusedToolIdx    int

	activeOverlay overlayType
	overlayCursor int
	overlayItems  []string
	activeBranch  string

	lastPrompt    string
	lastExhausted app.ExhaustedMsg
	fallbackKeys  []*auth.APIKey
}

type transcriptItem struct {
	role     string // "user", "assistant", "toolResult", "system"
	text     string
	thinking string
	tools    []toolCallItem
}

type toolCallItem struct {
	id        string
	name      string
	arguments string
	result    string
	isError   bool
	expanded  bool
}

type overlayType int

const (
	overlayNone overlayType = iota
	overlayModelSelector
	overlayResumePicker
	overlayBranchTree
	overlayFallbackConsent
)

// NewModel initializes the TUI Model.
func NewModel(a *app.App) Model {
	ta := textarea.New()
	ta.Placeholder = "Ask Focus a question..."
	ta.Focus()
	ta.Prompt = "┃ "
	ta.CharLimit = 8192
	ta.SetWidth(80)
	ta.SetHeight(3)
	// Remove default margins
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle()

	vp := viewport.New(80, 20)
	vp.SetContent("Welcome to Focus! Ask a question to begin.\n")

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = lipgloss.NewStyle().Foreground(colorPurple)

	// Fetch active branch name if store is open
	activeBranch := "main"
	if branches, active, err := a.Branches(); err == nil {
		activeBranch = active
		_ = branches
	}

	m := Model{
		app:               a,
		textarea:          ta,
		viewport:          vp,
		spinner:           s,
		status:            "idle",
		thinkingCollapsed: false,
		focusedToolIdx:    -1,
		activeBranch:      activeBranch,
	}

	m.loadHistory()
	return m
}

func (m *Model) loadHistory() {
	history, err := m.app.History()
	if err != nil {
		return
	}

	var items []transcriptItem
	for _, msg := range history {
		if msg.Role == "user" {
			var text string
			for _, part := range msg.Content {
				if part.Type == agent.PartText {
					text += part.Text
				}
			}
			items = append(items, transcriptItem{role: "user", text: text})
		} else if msg.Role == "assistant" {
			var text, thinking string
			var tools []toolCallItem
			for _, part := range msg.Content {
				switch part.Type {
				case agent.PartText:
					text += part.Text
				case agent.PartThinking:
					thinking += part.Text
				case agent.PartToolCall:
					tools = append(tools, toolCallItem{
						id:        part.ToolCall.CallID,
						name:      part.ToolCall.Name,
						arguments: part.ToolCall.Arguments,
					})
				}
			}
			items = append(items, transcriptItem{
				role:     "assistant",
				text:     text,
				thinking: thinking,
				tools:    tools,
			})
		} else if msg.Role == "toolResult" {
			// Find last assistant message and update its tool results
			if len(items) > 0 {
				for i := len(items) - 1; i >= 0; i-- {
					if items[i].role == "assistant" {
						for _, part := range msg.Content {
							if part.Type == agent.PartToolResult {
								for tIdx, t := range items[i].tools {
									if t.id == part.ToolResult.CallID {
										items[i].tools[tIdx].result = part.ToolResult.Content
										items[i].tools[tIdx].isError = part.ToolResult.IsError
									}
								}
							}
						}
						break
					}
				}
			}
		} else if msg.Role == "system" {
			var text string
			for _, part := range msg.Content {
				if part.Type == agent.PartText {
					text += part.Text
				}
			}
			items = append(items, transcriptItem{role: "system", text: text})
		}
	}
	m.transcript = items
	m.updateViewportContent()
}

func (m *Model) updateViewportContent() {
	var sb strings.Builder
	for _, item := range m.transcript {
		if item.role == "user" {
			sb.WriteString(styleUserHeader.Render("● You"))
			sb.WriteString("\n")
			sb.WriteString(styleUserText.Render(item.text))
			sb.WriteString("\n\n")
		} else if item.role == "system" {
			sb.WriteString(styleSystemHeader.Render("⚙ System"))
			sb.WriteString("\n")
			sb.WriteString(styleSystemText.Render(item.text))
			sb.WriteString("\n\n")
		} else if item.role == "assistant" {
			sb.WriteString(styleAsstHeader.Render("● Focus"))
			sb.WriteString("\n")

			// Thinking block
			if item.thinking != "" {
				if m.thinkingCollapsed {
					sb.WriteString(styleThinkingHeader.Render("▸ [Thinking (collapsed - Ctrl+T to expand)]"))
					sb.WriteString("\n")
				} else {
					sb.WriteString(styleThinkingHeader.Render("▾ [Thinking]"))
					sb.WriteString("\n")
					sb.WriteString(styleThinkingText.Render(item.thinking))
					sb.WriteString("\n")
				}
			}

			// Text content
			if item.text != "" {
				sb.WriteString(styleAsstText.Render(item.text))
				sb.WriteString("\n")
			}

			// Tool calls
			for _, tool := range item.tools {
				statusStr := "running..."
				if tool.result != "" {
					if tool.isError {
						statusStr = styleToolResultError.Render("failed")
					} else {
						statusStr = styleToolResultSuccess.Render("success")
					}
				}
				sb.WriteString(styleToolHeader.Render(fmt.Sprintf("⚙ Tool: %s (%s)", tool.name, statusStr)))
				sb.WriteString("\n")

				if tool.expanded {
					if tool.arguments != "" {
						argsText := tool.arguments
						if len(argsText) > 1000 {
							argsText = argsText[:1000] + " ... [TRUNCATED]"
						}
						sb.WriteString(styleThinkingText.Render(fmt.Sprintf("Arguments: %s", argsText)))
						sb.WriteString("\n")
					}
					if tool.result != "" {
						resText := tool.result
						if len(resText) > 1000 {
							resText = resText[:1000] + " ... [TRUNCATED]"
						}
						sb.WriteString(styleAsstText.Render(fmt.Sprintf("Result: %s", resText)))
						sb.WriteString("\n")
					}
				}
			}
			sb.WriteString("\n")
		}
	}

	wasAtBottom := m.viewport.AtBottom()
	m.viewport.SetContent(sb.String())
	if wasAtBottom {
		m.viewport.GotoBottom()
	}
}

// waitForEvent reads from the event channel and produces a Bubble Tea msg.
func waitForEvent(ch <-chan app.UIEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return channelClosedMsg{}
		}
		return ev
	}
}

// Init handles component initialization.
func (m Model) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, m.spinner.Tick)
}

// Update handles incoming TUI messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		if m.activeOverlay != overlayNone {
			switch msg.Type {
			case tea.KeyEsc:
				m.activeOverlay = overlayNone
				return m, nil

			case tea.KeyUp, tea.KeyLeft:
				if m.overlayCursor > 0 {
					m.overlayCursor--
				}
				return m, nil

			case tea.KeyDown, tea.KeyRight:
				if m.overlayCursor < len(m.overlayItems)-1 {
					m.overlayCursor++
				}
				return m, nil

			case tea.KeyEnter:
				if len(m.overlayItems) == 0 {
					m.activeOverlay = overlayNone
					return m, nil
				}
				switch m.activeOverlay {
				case overlayModelSelector:
					selectedModel := strings.TrimSpace(m.overlayItems[m.overlayCursor])
					var foundModel provider.Model
					switch selectedModel {
					case "gpt-5.3-codex-spark":
						foundModel = provider.ModelGPT53CodexSpark
					case "gpt-5.4":
						foundModel = provider.ModelGPT54
					case "gpt-5.4-mini":
						foundModel = provider.ModelGPT54Mini
					case "gpt-5.5":
						foundModel = provider.ModelGPT55
					}
					m.app.SetActiveModel(foundModel)
					m.activeOverlay = overlayNone
					return m, nil

				case overlayResumePicker:
					parts := strings.Split(m.overlayItems[m.overlayCursor], " ")
					selectedSessID := parts[0]
					if err := m.app.ResumeSession(selectedSessID); err != nil {
						m.status = "error"
						m.errorMessage = err.Error()
					} else {
						m.loadHistory()
						if _, active, err := m.app.Branches(); err == nil {
							m.activeBranch = active
						}
					}
					m.activeOverlay = overlayNone
					return m, nil

				case overlayBranchTree:
					selectedBranch := strings.TrimSpace(m.overlayItems[m.overlayCursor])
					if strings.HasPrefix(selectedBranch, "*") {
						selectedBranch = strings.TrimSpace(strings.TrimPrefix(selectedBranch, "*"))
					}
					if err := m.app.SwitchBranch(selectedBranch); err != nil {
						m.status = "error"
						m.errorMessage = err.Error()
					} else {
						m.activeBranch = selectedBranch
						m.loadHistory()
					}
					m.activeOverlay = overlayNone
					return m, nil

				case overlayFallbackConsent:
					selectedOption := m.overlayItems[m.overlayCursor]
					if selectedOption == "Decline Fallback" {
						m.status = "error"
						m.errorMessage = m.lastExhausted.Message
						m.activeOverlay = overlayNone
						m.app.SetFallbackAuth(nil)
						return m, nil
					}

					var fallbackKey *auth.APIKey
					for _, k := range m.fallbackKeys {
						if k.Label == selectedOption {
							fallbackKey = k
							break
						}
					}

					if fallbackKey != nil {
						m.app.SetFallbackAuth(fallbackKey)
						eventChan, err := m.app.StartTurn(context.Background(), m.lastPrompt)
						if err != nil {
							m.status = "error"
							m.errorMessage = err.Error()
							m.activeOverlay = overlayNone
							m.app.SetFallbackAuth(nil)
							return m, nil
						}
						m.eventChan = eventChan
						m.activeOverlay = overlayNone
						m.status = "thinking"
						return m, waitForEvent(m.eventChan)
					}

					m.activeOverlay = overlayNone
					return m, nil
				}
			}

			if msg.String() == "k" {
				if m.overlayCursor > 0 {
					m.overlayCursor--
				}
				return m, nil
			}
			if msg.String() == "j" {
				if m.overlayCursor < len(m.overlayItems)-1 {
					m.overlayCursor++
				}
				return m, nil
			}

			return m, nil
		}

		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit

		case tea.KeyCtrlL:
			m.activeOverlay = overlayModelSelector
			m.overlayCursor = 0
			m.overlayItems = []string{
				"gpt-5.3-codex-spark",
				"gpt-5.4",
				"gpt-5.4-mini",
				"gpt-5.5",
			}
			activeID := m.app.ActiveModel().ID
			for idx, item := range m.overlayItems {
				if item == activeID {
					m.overlayCursor = idx
					break
				}
			}
			return m, nil

		case tea.KeyCtrlP:
			active := m.app.ActiveModel().ID
			var nextModel provider.Model
			switch active {
			case "gpt-5.3-codex-spark":
				nextModel = provider.ModelGPT54
			case "gpt-5.4":
				nextModel = provider.ModelGPT54Mini
			case "gpt-5.4-mini":
				nextModel = provider.ModelGPT55
			case "gpt-5.5":
				nextModel = provider.ModelGPT53CodexSpark
			default:
				nextModel = provider.ModelGPT54
			}
			m.app.SetActiveModel(nextModel)
			return m, nil

		case tea.KeyEsc:
			if m.status == "streaming" || m.status == "thinking" || strings.HasPrefix(m.status, "tool:") {
				m.status = "aborting"
				m.app.Cancel()
			}
			return m, nil

		case tea.KeyShiftTab:
			model := m.app.ActiveModel()
			levels := provider.SupportedThinkingLevels(model)
			if len(levels) > 0 {
				active := m.app.ActiveEffort()
				idx := -1
				for i, lvl := range levels {
					if lvl == active {
						idx = i
						break
					}
				}
				nextIdx := 0
				if idx != -1 {
					nextIdx = (idx + 1) % len(levels)
				}
				m.app.SetActiveEffort(levels[nextIdx])
			}
			return m, nil

		case tea.KeyCtrlT:
			m.thinkingCollapsed = !m.thinkingCollapsed
			m.updateViewportContent()
			return m, nil

		case tea.KeyCtrlO:
			if len(m.transcript) > 0 {
				for i := len(m.transcript) - 1; i >= 0; i-- {
					if m.transcript[i].role == "assistant" && len(m.transcript[i].tools) > 0 {
						idx := m.focusedToolIdx
						if idx < 0 || idx >= len(m.transcript[i].tools) {
							idx = len(m.transcript[i].tools) - 1
						}
						if idx >= 0 && idx < len(m.transcript[i].tools) {
							m.transcript[i].tools[idx].expanded = !m.transcript[i].tools[idx].expanded
							m.updateViewportContent()
						}
						break
					}
				}
			}
			return m, nil

		case tea.KeyEnter:
			if msg.Alt || strings.Contains(msg.String(), "shift") {
				// handled by textarea default keybindings
			} else {
				if m.status == "idle" || m.status == "error" {
					prompt := strings.TrimSpace(m.textarea.Value())
					if prompt != "" {
						if strings.HasPrefix(prompt, "/") {
							parts := strings.Fields(prompt)
							cmdName := parts[0]
							m.textarea.Reset()

							switch cmdName {
							case "/quit":
								return m, tea.Quit

							case "/new":
								newSessID, err := m.app.NewSession("")
								if err != nil {
									m.status = "error"
									m.errorMessage = fmt.Sprintf("failed to create session: %v", err)
									return m, nil
								}
								if err := m.app.ResumeSession(newSessID); err != nil {
									m.status = "error"
									m.errorMessage = fmt.Sprintf("failed to resume session: %v", err)
									return m, nil
								}
								m.activeBranch = "main"
								m.focusedToolIdx = -1
								m.thinkingCollapsed = false
								m.transcript = nil
								m.updateViewportContent()
								return m, nil

							case "/resume":
								sessions, err := m.app.ListSessions()
								if err != nil {
									m.status = "error"
									m.errorMessage = fmt.Sprintf("failed to list sessions: %v", err)
									return m, nil
								}
								m.activeOverlay = overlayResumePicker
								m.overlayCursor = 0
								m.overlayItems = nil
								for _, s := range sessions {
									namePart := s.Name
									if namePart == "" {
										namePart = "unnamed"
									}
									m.overlayItems = append(m.overlayItems, fmt.Sprintf("%s (%s) - %s", s.ID, namePart, s.WorkingDir))
								}
								return m, nil

							case "/tree":
								branches, active, err := m.app.Branches()
								if err != nil {
									m.status = "error"
									m.errorMessage = fmt.Sprintf("failed to get branches: %v", err)
									return m, nil
								}
								m.activeOverlay = overlayBranchTree
								m.overlayCursor = 0
								m.overlayItems = nil
								for bName := range branches {
									marker := "  "
									if bName == active {
										marker = "* "
									}
									m.overlayItems = append(m.overlayItems, marker+bName)
								}
								for idx, item := range m.overlayItems {
									if strings.HasPrefix(item, "*") {
										m.overlayCursor = idx
										break
									}
								}
								return m, nil

							case "/fork":
								branchName := "branch-" + fmt.Sprintf("%d", time.Now().Unix()%100000)
								if len(parts) > 1 {
									branchName = parts[1]
								}
								history, err := m.app.History()
								if err != nil {
									m.status = "error"
									m.errorMessage = fmt.Sprintf("failed to get history: %v", err)
									return m, nil
								}
								activeNodeID := ""
								if len(history) > 0 {
									activeNodeID = history[len(history)-1].ID
								}
								if err := m.app.Fork(activeNodeID, branchName); err != nil {
									m.status = "error"
									m.errorMessage = fmt.Sprintf("failed to fork branch: %v", err)
									return m, nil
								}
								m.activeBranch = branchName
								m.loadHistory()
								return m, nil

							case "/compact":
								instructions := ""
								if len(parts) > 1 {
									instructions = strings.Join(parts[1:], " ")
								}
								m.status = "thinking"
								return m, func() tea.Msg {
									err := m.app.Compact(instructions)
									return compactFinishedMsg{err: err}
								}

							default:
								m.status = "error"
								m.errorMessage = fmt.Sprintf("unknown command: %s", cmdName)
								return m, nil
							}
						}

						m.textarea.Reset()
						m.transcript = append(m.transcript, transcriptItem{
							role: "user",
							text: prompt,
						})
						m.status = "thinking"
						m.updateViewportContent()

						m.lastPrompt = prompt

						eventChan, err := m.app.StartTurn(context.Background(), prompt)
						if err != nil {
							m.status = "error"
							m.errorMessage = err.Error()
							return m, nil
						}
						m.eventChan = eventChan
						return m, waitForEvent(m.eventChan)
					}
				}
				return m, nil
			}
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		headerHeight := 3
		footerHeight := 2
		inputHeight := 5
		statusHeight := 1
		vpHeight := m.height - headerHeight - footerHeight - inputHeight - statusHeight
		if vpHeight < 5 {
			vpHeight = 5
		}

		m.viewport.Width = m.width
		m.viewport.Height = vpHeight
		m.textarea.SetWidth(m.width)

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		cmds = append(cmds, cmd)

	// App stream events
	case app.TextDeltaMsg:
		if len(m.transcript) == 0 || m.transcript[len(m.transcript)-1].role != "assistant" {
			m.transcript = append(m.transcript, transcriptItem{role: "assistant"})
		}
		last := &m.transcript[len(m.transcript)-1]
		last.text += msg.Delta
		m.status = "streaming"
		m.updateViewportContent()
		cmds = append(cmds, waitForEvent(m.eventChan))

	case app.ThinkingDeltaMsg:
		if len(m.transcript) == 0 || m.transcript[len(m.transcript)-1].role != "assistant" {
			m.transcript = append(m.transcript, transcriptItem{role: "assistant"})
		}
		last := &m.transcript[len(m.transcript)-1]
		last.thinking += msg.Delta
		m.status = "thinking"
		m.updateViewportContent()
		cmds = append(cmds, waitForEvent(m.eventChan))

	case app.ToolCallStartMsg:
		if len(m.transcript) == 0 || m.transcript[len(m.transcript)-1].role != "assistant" {
			m.transcript = append(m.transcript, transcriptItem{role: "assistant"})
		}
		last := &m.transcript[len(m.transcript)-1]
		last.tools = append(last.tools, toolCallItem{
			id:   msg.ID,
			name: msg.Name,
		})
		m.focusedToolIdx = len(last.tools) - 1
		m.status = fmt.Sprintf("tool:%s", msg.Name)
		m.updateViewportContent()
		cmds = append(cmds, waitForEvent(m.eventChan))

	case app.ToolResultMsg:
		if len(m.transcript) > 0 {
			last := &m.transcript[len(m.transcript)-1]
			for idx, t := range last.tools {
				if t.id == msg.CallID || t.name == msg.Name {
					last.tools[idx].result = msg.Content
					last.tools[idx].isError = msg.IsError
				}
			}
		}
		m.updateViewportContent()
		cmds = append(cmds, waitForEvent(m.eventChan))

	case app.RunFinishedMsg:
		m.status = "idle"
		m.eventChan = nil
		m.app.SetFallbackAuth(nil)
		m.updateViewportContent()

	case app.RunErrorMsg:
		m.status = "error"
		m.errorMessage = msg.Error.Error()
		m.eventChan = nil
		m.app.SetFallbackAuth(nil)

	case app.AbortedMsg:
		m.status = "idle"
		m.eventChan = nil
		m.app.SetFallbackAuth(nil)
		m.updateViewportContent()

	case app.ExhaustedMsg:
		keys, err := auth.ListKeys()
		if err != nil {
			m.status = "error"
			m.errorMessage = fmt.Sprintf("Error listing API keys: %v", err)
			m.eventChan = nil
			return m, nil
		}

		m.activeOverlay = overlayFallbackConsent
		m.overlayCursor = 0
		m.overlayItems = nil
		m.lastExhausted = msg
		m.fallbackKeys = keys

		for _, k := range keys {
			m.overlayItems = append(m.overlayItems, k.Label)
		}
		m.overlayItems = append(m.overlayItems, "Decline Fallback")
		m.eventChan = nil
		return m, nil

	case channelClosedMsg:
		m.status = "idle"
		m.eventChan = nil

	case compactFinishedMsg:
		if msg.err != nil {
			m.status = "error"
			m.errorMessage = fmt.Sprintf("Compaction failed: %v", msg.err)
		} else {
			m.status = "idle"
			m.loadHistory()
		}
	}

	// Route events to components when appropriate
	if m.status == "idle" || m.status == "error" {
		var cmd tea.Cmd
		m.textarea, cmd = m.textarea.Update(msg)
		cmds = append(cmds, cmd)
	}

	var cmd tea.Cmd
	m.viewport, cmd = m.viewport.Update(msg)
	cmds = append(cmds, cmd)

	return m, tea.Batch(cmds...)
}

// View composes the TUI elements.
func (m Model) View() string {
	var sb strings.Builder

	// 1. Header
	modelName := m.app.ActiveModel().ID
	activeEffort := m.app.ActiveEffort()
	headerText := fmt.Sprintf(" Focus v0.1.0 — Session: %s | Branch: %s | Model: %s | Effort: %s", "active", m.activeBranch, modelName, activeEffort)
	sb.WriteString(styleHeader.Render(headerText))
	sb.WriteString("\n\n")

	// 2. Viewport
	sb.WriteString(m.viewport.View())
	sb.WriteString("\n")

	// 3. Status bar
	statusText := ""
	switch {
	case m.status == "thinking":
		statusText = fmt.Sprintf("%s Focus is thinking...", m.spinner.View())
	case m.status == "streaming":
		statusText = fmt.Sprintf("%s Focus is typing...", m.spinner.View())
	case strings.HasPrefix(m.status, "tool:"):
		toolName := strings.TrimPrefix(m.status, "tool:")
		statusText = fmt.Sprintf("%s Executing tool: %s...", m.spinner.View(), toolName)
	case m.status == "aborting":
		statusText = "Aborting run..."
	case m.status == "error":
		statusText = styleToolResultError.Render(fmt.Sprintf("Error: %s", m.errorMessage))
	default:
		statusText = "Idle"
	}
	sb.WriteString(styleStatusLine.Render(statusText))
	sb.WriteString("\n\n")

	// 4. Textarea / Input or Overlay
	if m.activeOverlay != overlayNone {
		sb.WriteString(m.renderOverlay())
		sb.WriteString("\n")
	} else {
		sb.WriteString(m.textarea.View())
		sb.WriteString("\n")
	}

	// 5. Footer
	footerText := "Enter: Send | Shift+Enter: Newline | Esc: Abort | Ctrl+T: Toggle Thinking | Shift+Tab: Cycle Effort | Ctrl+O: Toggle Tool | Ctrl+L: Models | Ctrl+C: Quit"
	sb.WriteString(styleFooter.Render(footerText))

	return sb.String()
}

func (m Model) renderOverlay() string {
	var sb strings.Builder
	title := ""
	switch m.activeOverlay {
	case overlayModelSelector:
		title = "Select Model"
	case overlayResumePicker:
		title = "Select Session to Resume"
	case overlayBranchTree:
		title = "Select Branch to Switch"
	case overlayFallbackConsent:
		title = "ChatGPT Usage Limit Reached"
	}

	sb.WriteString(styleOverlayTitle.Render(title))
	sb.WriteString("\n")

	if m.activeOverlay == overlayFallbackConsent {
		sb.WriteString(styleUserText.Render(m.lastExhausted.Message))
		sb.WriteString("\n")
		if m.lastExhausted.ResetsAt != "" {
			sb.WriteString(styleSystemText.Render(fmt.Sprintf("Resets at: %s", m.lastExhausted.ResetsAt)))
			sb.WriteString("\n")
		}
		sb.WriteString(styleThinkingText.Render("Warning: Fallback key uses official OpenAI billing (charges apply)."))
		sb.WriteString("\n\n")
	}

	for idx, item := range m.overlayItems {
		label := item
		if m.activeOverlay == overlayFallbackConsent && item != "Decline Fallback" {
			providerStr := "openai"
			for _, k := range m.fallbackKeys {
				if k.Label == item {
					if k.Provider != "" {
						providerStr = k.Provider
					}
					break
				}
			}
			label = fmt.Sprintf("Use API key: %s (%s billing)", item, providerStr)
		}
		if idx == m.overlayCursor {
			sb.WriteString(styleOverlaySelected.Render(fmt.Sprintf("> %s", label)))
		} else {
			sb.WriteString(styleOverlayItem.Render(fmt.Sprintf("  %s", label)))
		}
		sb.WriteString("\n")
	}

	sb.WriteString("\n[Up/Down/j/k: Navigate | Enter: Select | Esc: Close]")
	return styleOverlayBorder.Render(sb.String())
}
