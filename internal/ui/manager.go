package ui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kumneger0/yt-tracks/internal/types"
	overlay "github.com/rmhubbert/bubbletea-overlay"
)

type SessionState int

const (
	Foreground SessionState = iota
	Background
)

type OverlayMode string

const (
	Search OverlayMode = "SEARCH"
)

type Manager struct {
	State        SessionState
	WindowWidth  int
	WindowHeight int
	Foreground   tea.Model
	Background   tea.Model
	OverlayMode  OverlayMode
}

func (m Manager) Init() tea.Cmd {
	return tea.Batch(
		m.Foreground.Init(),
		m.Background.Init(),
	)
}

func (m Manager) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case types.OpenModalMsg:
		m.State = Foreground
		var fgCmd, bgCmd tea.Cmd
		m.Foreground, fgCmd = m.Foreground.Update(msg)
		m.Background, bgCmd = m.Background.Update(msg)
		return m, tea.Batch(fgCmd, bgCmd)

	case types.CloseModalMsg:
		m.State = Background
		var fgCmd, bgCmd tea.Cmd
		m.Foreground, fgCmd = m.Foreground.Update(msg)
		m.Background, bgCmd = m.Background.Update(msg)
		return m, tea.Batch(fgCmd, bgCmd)
	}

	if m.State == Foreground {
		switch message.(type) {
		case tea.KeyMsg, tea.MouseMsg:
			var fgCmd tea.Cmd
			m.Foreground, fgCmd = m.Foreground.Update(message)
			return m, fgCmd
		}

		var fgCmd, bgCmd tea.Cmd
		m.Foreground, fgCmd = m.Foreground.Update(message)
		m.Background, bgCmd = m.Background.Update(message)
		return m, tea.Batch(fgCmd, bgCmd)
	}

	var cmd tea.Cmd
	m.Background, cmd = m.Background.Update(message)
	return m, cmd
}

func (m Manager) View() string {
	if m.State == Foreground {
		overlayView := overlay.New(
			m.Foreground,
			m.Background,
			overlay.Center,
			overlay.Center,
			0,
			0,
		)
		return overlayView.View()
	}
	return m.Background.View()
}
