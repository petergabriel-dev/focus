package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/petergabriel-dev/focus/internal/agent"
	"github.com/petergabriel-dev/focus/internal/app"
)

// Msg wrapper for when the channel is closed.
type channelClosedMsg struct{}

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
		} else if item.role == "assistant" {
			sb.WriteString(styleAsstHeader.Render("● Focus"))
			sb.WriteString("\n")

			// Thinking block
			if item.thinking != "" {
				if m.thinkingCollapsed {
					sb.WriteString(styleThinkingHeader.Render("▸ [Thinking (collapsed - Shift+Tab/Ctrl+T to expand)]"))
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
		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit

		case tea.KeyEsc:
			if m.status == "streaming" || m.status == "thinking" || strings.HasPrefix(m.status, "tool:") {
				m.status = "aborting"
				m.app.Cancel()
			}
			return m, nil

		case tea.KeyShiftTab, tea.KeyCtrlT:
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
			// Shift+Enter to newline, Enter to submit
			if msg.Alt || strings.Contains(msg.String(), "shift") {
				// handled by textarea default keybindings
			} else {
				if m.status == "idle" || m.status == "error" {
					prompt := strings.TrimSpace(m.textarea.Value())
					if prompt != "" {
						m.textarea.Reset()
						m.transcript = append(m.transcript, transcriptItem{
							role: "user",
							text: prompt,
						})
						m.status = "thinking"
						m.updateViewportContent()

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
		m.updateViewportContent()

	case app.RunErrorMsg:
		m.status = "error"
		m.errorMessage = msg.Error.Error()
		m.eventChan = nil

	case app.AbortedMsg:
		m.status = "idle"
		m.eventChan = nil
		m.updateViewportContent()

	case channelClosedMsg:
		m.status = "idle"
		m.eventChan = nil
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
	headerText := fmt.Sprintf(" Focus v0.1.0 — Session: %s | Branch: %s | Model: %s", "active", m.activeBranch, modelName)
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

	// 4. Textarea / Input
	sb.WriteString(m.textarea.View())
	sb.WriteString("\n")

	// 5. Footer
	footerText := "Enter: Send | Shift+Enter: Newline | Esc: Abort | Shift+Tab: Toggle Thinking | Ctrl+O: Toggle Tool | Ctrl+C: Quit"
	sb.WriteString(styleFooter.Render(footerText))

	return sb.String()
}
