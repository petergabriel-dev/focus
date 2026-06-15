package tui

import "github.com/charmbracelet/lipgloss"

// Theme colors
var (
	colorPurple    = lipgloss.Color("#7D56F4")
	colorBlue      = lipgloss.Color("#00D2FF")
	colorGreen     = lipgloss.Color("#00E676")
	colorYellow    = lipgloss.Color("#FFD600")
	colorRed       = lipgloss.Color("#FF1744")
	colorGray      = lipgloss.Color("#757575")
	colorDarkGray  = lipgloss.Color("#212121")
	colorLightGray = lipgloss.Color("#E0E0E0")
	colorBgDark    = lipgloss.Color("#121212")
)

// UI styles
var (
	styleHeader = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(colorPurple).
			Padding(0, 1).
			Bold(true)

	styleFooter = lipgloss.NewStyle().
			Foreground(colorGray).
			Border(lipgloss.NormalBorder(), true, false, false, false).
			BorderForeground(colorDarkGray).
			PaddingTop(1)

	styleUserHeader = lipgloss.NewStyle().
			Foreground(colorBlue).
			Bold(true)

	styleUserText = lipgloss.NewStyle().
			Foreground(colorLightGray)

	styleAsstHeader = lipgloss.NewStyle().
			Foreground(colorGreen).
			Bold(true)

	styleAsstText = lipgloss.NewStyle().
			Foreground(colorLightGray)

	styleThinkingHeader = lipgloss.NewStyle().
				Foreground(colorGray).
				Italic(true)

	styleThinkingText = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#A0A0A0")).
				Italic(true)

	styleToolHeader = lipgloss.NewStyle().
			Foreground(colorYellow).
			Bold(true)

	styleToolResultSuccess = lipgloss.NewStyle().
				Foreground(colorGreen)

	styleToolResultError = lipgloss.NewStyle().
				Foreground(colorRed)

	styleStatusLine = lipgloss.NewStyle().
			Foreground(colorLightGray).
			Background(colorDarkGray).
			Padding(0, 1)

	styleOverlayBorder = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colorPurple).
				Padding(1, 2)

	styleOverlayTitle = lipgloss.NewStyle().
				Foreground(colorBlue).
				Bold(true).
				MarginBottom(1)

	styleOverlaySelected = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#FFFFFF")).
				Background(colorPurple).
				Bold(true)

	styleOverlayItem = lipgloss.NewStyle().
				Foreground(colorLightGray)

	styleSystemHeader = lipgloss.NewStyle().
				Foreground(colorPurple).
				Bold(true)

	styleSystemText = lipgloss.NewStyle().
				Foreground(colorGray).
				Italic(true)
)
