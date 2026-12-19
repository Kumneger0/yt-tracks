package ui

import (
	"github.com/charmbracelet/lipgloss"
)

var (
	accentColor    = lipgloss.Color("#7D56F4")
	accentDim      = lipgloss.Color("#5A3DB5")
	textPrimary    = lipgloss.Color("#E4E4E7")
	textSecondary  = lipgloss.Color("#A1A1AA")
	textDim        = lipgloss.Color("#71717A")
	borderFocused  = lipgloss.Color("#7D56F4")
	borderNormal   = lipgloss.Color("#3F3F46")
	bgSelected     = lipgloss.Color("#7D56F4")
	fgSelected     = lipgloss.Color("#FAFAFA")
	progressFilled = lipgloss.Color("#7D56F4")
	progressEmpty  = lipgloss.Color("#3F3F46")
	playerFg       = lipgloss.Color("#E4E4E7")
)

var (
	normalStyle = lipgloss.NewStyle().
			Foreground(textPrimary)

	selectedStyle = lipgloss.NewStyle().
			Foreground(fgSelected).
			Background(bgSelected).
			Bold(true)

	dimStyle = lipgloss.NewStyle().
			Foreground(textSecondary)

	dimmerStyle = lipgloss.NewStyle().
			Foreground(textDim)

	noLyricsStyle = lipgloss.NewStyle().
			Foreground(textDim).
			Italic(true)

	titleStyle = lipgloss.NewStyle().
			Foreground(accentColor).
			Bold(true)
)

func getBorderColor(isFocused bool) lipgloss.Color {
	if isFocused {
		return borderFocused
	}
	return borderNormal
}

func getPlayerStyles(m *Model, dims LayoutDimensions) lipgloss.Style {
	width := dims.MainWidth + (dims.SidebarWidth*2 + 4)
	contentHeight := max(dims.InputHeight, 3)
	return getStyle(m, contentHeight, width, Player).
		MaxHeight(contentHeight + 2)
}

func getStyle(model *Model, height, width int, focusedOn FocusedOn) lipgloss.Style {
	isFocused := model.FocusedOn == focusedOn
	border := lipgloss.RoundedBorder()
	style := lipgloss.NewStyle().
		Width(width).
		Height(height).
		Padding(0).
		Border(border).
		BorderForeground(getBorderColor(isFocused))
	return style
}
