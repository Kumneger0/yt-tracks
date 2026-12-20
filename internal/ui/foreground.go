package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
)

type FormField int

const (
	FieldTitle FormField = iota
	FieldDescription
	FieldPrivacy
	FieldSubmit
)

type ForegroundModel struct {
	ActiveModal           types.ModalType
	FocusIndex            FormField
	TitleInput            textinput.Model
	DescInput             textinput.Model
	PrivacyIndex          int
	PrivacyOptions        []string
	Width                 int
	Height                int
	ErrorMsg              string
	SuccessMsg            string
	IsSubmitting          bool
	IsLoading             bool
	Playlists             []*musicpb.Playlist
	PlaylistSelectIndex   int
	SelectedTrackID       string
	SelectedTrackTitle    string
	Membership            map[string]string
	TargetPlaylistID      string
	TargetPlaylistName    string
	ConfirmDuplicateIndex int
	HelpScrollOffset      int
}

func NewForegroundModel() *ForegroundModel {
	textInput := textinput.New()
	textInput.Placeholder = "My Awesome Playlist"
	textInput.Prompt = ""
	textInput.CharLimit = 100
	textInput.Width = 34
	textInput.Focus()

	dialogInput := textinput.New()
	dialogInput.Placeholder = "Optional description..."
	dialogInput.Prompt = ""
	dialogInput.CharLimit = 200
	dialogInput.Width = 34

	return &ForegroundModel{
		ActiveModal:    types.ModalTypeNone,
		FocusIndex:     FieldTitle,
		TitleInput:     textInput,
		DescInput:      dialogInput,
		PrivacyIndex:   0,
		PrivacyOptions: []string{"PRIVATE", "PUBLIC", "UNLISTED"},
	}
}

func (m *ForegroundModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m *ForegroundModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		return m, nil

	case types.OpenModalMsg:
		m.ActiveModal = msg.ModalType
		if msg.ModalType == types.ModalTypeCreatePlaylist {
			m.TitleInput.Reset()
			m.TitleInput.Focus()
			m.DescInput.Reset()
			m.DescInput.Blur()
			m.FocusIndex = FieldTitle
			m.PrivacyIndex = 0
			m.ErrorMsg = ""
			m.SuccessMsg = ""
			m.IsSubmitting = false
			m.IsLoading = false
			return m, textinput.Blink
		}
		if msg.ModalType == types.ModalTypePlaylistManagement {
			m.IsLoading = true
		}
		if msg.ModalType == types.ModalTypeHelp {
			m.HelpScrollOffset = 0
		}
		return m, nil

	case types.OpenAddToPlaylistLoadingMsg:
		m.ActiveModal = types.ModalTypePlaylistManagement
		m.SelectedTrackID = msg.TrackID
		m.SelectedTrackTitle = msg.TrackTitle
		m.Playlists = nil
		m.Membership = nil
		m.PlaylistSelectIndex = 0
		m.IsLoading = true
		m.IsSubmitting = false
		m.ErrorMsg = ""
		m.SuccessMsg = ""
		return m, nil

	case types.OpenAddToPlaylistModalMsg:
		if msg.TrackID == m.SelectedTrackID || m.SelectedTrackID == "" {
			m.ActiveModal = types.ModalTypePlaylistManagement
			m.SelectedTrackID = msg.TrackID
			m.SelectedTrackTitle = msg.TrackTitle
			m.Playlists = msg.Playlists
			m.Membership = msg.Membership
			m.PlaylistSelectIndex = 0
			m.IsLoading = false
			m.IsSubmitting = false
			if msg.Err != nil {
				m.ErrorMsg = fmt.Sprintf("Failed to fetch playlists: %s", formatUserError(msg.Err))
			} else {
				m.ErrorMsg = ""
			}
			m.SuccessMsg = ""
		}
		return m, nil

	case types.PromptDuplicateConfirmMsg:
		m.ActiveModal = types.ModalTypeDuplicateConfirm
		m.TargetPlaylistID = msg.PlaylistID
		m.TargetPlaylistName = msg.PlaylistName
		m.SelectedTrackID = msg.TrackID
		m.SelectedTrackTitle = msg.TrackTitle
		m.ConfirmDuplicateIndex = 0
		m.IsSubmitting = false
		m.IsLoading = false
		return m, nil

	case types.CloseModalMsg:
		m.ActiveModal = types.ModalTypeNone
		m.SelectedTrackID = ""
		m.SelectedTrackTitle = ""
		m.Playlists = nil
		m.Membership = nil
		m.PlaylistSelectIndex = 0
		m.IsLoading = false
		m.IsSubmitting = false
		m.ErrorMsg = ""
		m.SuccessMsg = ""
		m.TitleInput.Blur()
		m.DescInput.Blur()
		return m, nil

	case types.CreatePlaylistResponseMsg:
		if msg.Success {
			m.IsSubmitting = false
			m.ErrorMsg = ""
			m.TitleInput.Blur()
			m.TitleInput.Reset()
			m.DescInput.Reset()
			m.SuccessMsg = "Playlist created successfully! You can find it in your library."
			m.DescInput.Blur()
		} else {
			m.ErrorMsg = "Failed to create playlist. Please try again."
			m.IsSubmitting = false
			return m, nil
		}

	case types.AddToPlaylistResponseMsg:
		m.IsSubmitting = false
		if msg.Success {
			currentModal := m.ActiveModal
			m.ActiveModal = types.ModalTypeNone
			return m, func() tea.Msg {
				return types.CloseModalMsg{ModalType: currentModal}
			}
		}
		errStr := "Failed to add song to playlist. Please try again."
		if formattedErr := formatUserError(msg.Err); formattedErr != "" {
			errStr = formattedErr
		}
		m.ErrorMsg = errStr
		return m, nil

	case types.RemoveFromPlaylistResponseMsg:
		m.IsSubmitting = false
		if msg.Success {
			currentModal := m.ActiveModal
			m.ActiveModal = types.ModalTypeNone
			return m, func() tea.Msg {
				return types.CloseModalMsg{ModalType: currentModal}
			}
		}
		errStr := "Failed to remove song from playlist. Please try again."
		if formattedErr := formatUserError(msg.Err); formattedErr != "" {
			errStr = formattedErr
		}
		m.ErrorMsg = errStr
		return m, nil

	case tea.KeyMsg:
		return m.handleKeyMsg(msg)
	}

	return m, nil
}

func (m *ForegroundModel) handleKeyMsg(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.ActiveModal == types.ModalTypeNone {
		return m, nil
	}
	switch msg.String() {
	case "esc", keyCtrlC:
		currentModal := m.ActiveModal
		m.ActiveModal = types.ModalTypeNone
		return m, func() tea.Msg {
			return types.CloseModalMsg{ModalType: currentModal}
		}
	}

	if m.ActiveModal == types.ModalTypeHelp {
		switch msg.String() {
		case "?", "q":
			m.ActiveModal = types.ModalTypeNone
			m.HelpScrollOffset = 0
			return m, func() tea.Msg {
				return types.CloseModalMsg{ModalType: types.ModalTypeHelp}
			}
		case "j", keyDown:
			if maxOffset := m.maxHelpScrollOffset(); m.HelpScrollOffset < maxOffset {
				m.HelpScrollOffset++
			}
		case "k", "up":
			if m.HelpScrollOffset > 0 {
				m.HelpScrollOffset--
			}
		}
		return m, nil
	}

	if m.ActiveModal == types.ModalTypeCreatePlaylist {
		switch msg.String() {
		case "tab", "down":
			m.FocusIndex = (m.FocusIndex + 1) % 4
			m.updateFocus()
			return m, nil

		case "shift+tab", "up":
			m.FocusIndex = (m.FocusIndex - 1 + 4) % 4
			m.updateFocus()
			return m, nil

		case keyLeft, "h":
			if m.FocusIndex == FieldPrivacy {
				m.PrivacyIndex = (m.PrivacyIndex - 1 + len(m.PrivacyOptions)) % len(m.PrivacyOptions)
				return m, nil
			}

		case keyRight, "l", "space", " ":
			if m.FocusIndex == FieldPrivacy {
				m.PrivacyIndex = (m.PrivacyIndex + 1) % len(m.PrivacyOptions)
				return m, nil
			}

		case keyEnter:
			if m.FocusIndex == FieldSubmit || m.FocusIndex == FieldTitle || m.FocusIndex == FieldDescription {
				title := strings.TrimSpace(m.TitleInput.Value())
				if title == "" {
					m.ErrorMsg = "Playlist title is required"
					return m, nil
				}
				m.IsSubmitting = true
				m.ErrorMsg = ""
				desc := strings.TrimSpace(m.DescInput.Value())
				privacy := m.PrivacyOptions[m.PrivacyIndex]
				return m, func() tea.Msg {
					return types.CreatePlaylistMsg{
						Title:         title,
						Description:   desc,
						PrivacyStatus: privacy,
					}
				}
			}
		}

		var cmd tea.Cmd
		switch m.FocusIndex {
		case FieldTitle:
			m.TitleInput, cmd = m.TitleInput.Update(msg)
		case FieldDescription:
			m.DescInput, cmd = m.DescInput.Update(msg)
		}
		return m, cmd
	}

	if m.ActiveModal == types.ModalTypePlaylistManagement {
		return m.handlePlaylistManagementKeyMsg(msg)
	}

	if m.ActiveModal == types.ModalTypeDuplicateConfirm {
		if m.IsSubmitting {
			return m, nil
		}
		switch msg.String() {
		case keyLeft, "h", keyRight, "l", "tab", "shift+tab":
			m.ConfirmDuplicateIndex = (m.ConfirmDuplicateIndex + 1) % 2
			return m, nil
		case "enter":
			if m.ConfirmDuplicateIndex == 0 {
				plID := m.TargetPlaylistID
				plName := m.TargetPlaylistName
				trID := m.SelectedTrackID
				trTitle := m.SelectedTrackTitle
				m.IsSubmitting = true
				m.ErrorMsg = ""
				return m, func() tea.Msg {
					return types.AddToPlaylistMsg{
						PlaylistID:   plID,
						PlaylistName: plName,
						TrackID:      trID,
						TrackTitle:   trTitle,
						Duplicates:   true,
					}
				}
			}
			m.ActiveModal = types.ModalTypeNone
			return m, func() tea.Msg {
				return types.CloseModalMsg{ModalType: types.ModalTypeDuplicateConfirm}
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *ForegroundModel) handlePlaylistManagementKeyMsg(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.IsLoading || m.IsSubmitting {
		return m, nil
	}
	switch msg.String() {
	case "down", "j":
		if len(m.Playlists) > 0 {
			m.PlaylistSelectIndex = (m.PlaylistSelectIndex + 1) % len(m.Playlists)
		}
		return m, nil
	case "up", "k":
		if len(m.Playlists) > 0 {
			m.PlaylistSelectIndex = (m.PlaylistSelectIndex - 1 + len(m.Playlists)) % len(m.Playlists)
		}
		return m, nil
	case "r":
		if len(m.Playlists) > 0 && m.PlaylistSelectIndex >= 0 && m.PlaylistSelectIndex < len(m.Playlists) {
			playlist := m.Playlists[m.PlaylistSelectIndex]
			trackID := m.SelectedTrackID
			trackTitle := m.SelectedTrackTitle
			m.IsSubmitting = true
			m.ErrorMsg = ""
			return m, func() tea.Msg {
				return types.RemoveFromPlaylistMsg{
					PlaylistID:   playlist.PlaylistId,
					PlaylistName: playlist.Title,
					TrackID:      trackID,
					TrackTitle:   trackTitle,
				}
			}
		}
	case "enter", "a":
		if len(m.Playlists) > 0 && m.PlaylistSelectIndex >= 0 && m.PlaylistSelectIndex < len(m.Playlists) {
			playlist := m.Playlists[m.PlaylistSelectIndex]
			trackID := m.SelectedTrackID
			trackTitle := m.SelectedTrackTitle
			m.IsSubmitting = true
			m.ErrorMsg = ""
			return m, func() tea.Msg {
				return types.AddToPlaylistMsg{
					PlaylistID:   playlist.PlaylistId,
					PlaylistName: playlist.Title,
					TrackID:      trackID,
					TrackTitle:   trackTitle,
					Duplicates:   false,
				}
			}
		}
	}
	return m, nil
}

func (m *ForegroundModel) updateFocus() {
	switch m.FocusIndex {
	case FieldTitle:
		m.TitleInput.Focus()
		m.DescInput.Blur()
	case FieldDescription:
		m.TitleInput.Blur()
		m.DescInput.Focus()
	default:
		m.TitleInput.Blur()
		m.DescInput.Blur()
	}
}

func (m *ForegroundModel) View() string {
	switch m.ActiveModal {
	case types.ModalTypeCreatePlaylist:
		return m.renderCreatePlaylistModal()
	case types.ModalTypePlaylistManagement:
		return m.renderPlaylistManagementModal()
	case types.ModalTypeDuplicateConfirm:
		return m.renderDuplicateConfirmModal()
	case types.ModalTypeHelp:
		return m.renderHelpModal()
	default:
		return ""
	}
}

func (m *ForegroundModel) renderCreatePlaylistModal() string {
	if m.IsSubmitting {
		return lipgloss.NewStyle().
			Width(54).
			Height(12).
			Align(lipgloss.Center, lipgloss.Center).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#7D56F4")).
			Padding(1, 2).
			Background(lipgloss.Color("#18181B")).
			Render("Creating playlist...")
	}
	modalWidth := 54
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true)
	labelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A1A1AA")).Width(14)
	focusedLabelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Width(14)
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	errorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#EF4444")).Bold(true)
	successStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#22C55E")).Bold(true)

	header := accentStyle.Render("➕ Create New Playlist [Ctrl+t]")

	var titleLabel string
	if m.FocusIndex == FieldTitle {
		titleLabel = focusedLabelStyle.Render("Title *")
	} else {
		titleLabel = labelStyle.Render("Title *")
	}
	titleRow := fmt.Sprintf("%s %s", titleLabel, m.TitleInput.View())

	var descLabel string
	if m.FocusIndex == FieldDescription {
		descLabel = focusedLabelStyle.Render("Description")
	} else {
		descLabel = labelStyle.Render("Description")
	}
	descRow := fmt.Sprintf("%s %s", descLabel, m.DescInput.View())

	var privacyLabel string
	if m.FocusIndex == FieldPrivacy {
		privacyLabel = focusedLabelStyle.Render("Privacy")
	} else {
		privacyLabel = labelStyle.Render("Privacy")
	}

	var privacyPills []string
	for i, opt := range m.PrivacyOptions {
		if i == m.PrivacyIndex {
			if m.FocusIndex == FieldPrivacy {
				pill := lipgloss.NewStyle().
					Foreground(lipgloss.Color("#FAFAFA")).
					Background(lipgloss.Color("#7D56F4")).
					Bold(true).
					Padding(0, 1).
					Render("● " + opt)
				privacyPills = append(privacyPills, pill)
			} else {
				pill := lipgloss.NewStyle().
					Foreground(lipgloss.Color("#7D56F4")).
					Bold(true).
					Padding(0, 1).
					Render("● " + opt)
				privacyPills = append(privacyPills, pill)
			}
		} else {
			pill := lipgloss.NewStyle().
				Foreground(lipgloss.Color("#71717A")).
				Padding(0, 1).
				Render("○ " + opt)
			privacyPills = append(privacyPills, pill)
		}
	}
	privacyRow := fmt.Sprintf("%s %s", privacyLabel, strings.Join(privacyPills, " "))

	var submitBtn string
	if m.FocusIndex == FieldSubmit {
		submitBtn = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FAFAFA")).
			Background(lipgloss.Color("#7D56F4")).
			Bold(true).
			Padding(0, 3).
			Render("✓ Create Playlist")
	} else {
		submitBtn = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#E4E4E7")).
			Background(lipgloss.Color("#3F3F46")).
			Padding(0, 3).
			Render("  Create Playlist")
	}
	submitContainer := lipgloss.NewStyle().Align(lipgloss.Center).Width(modalWidth - 4).Render(submitBtn)

	errContent := ""
	if m.ErrorMsg != "" {
		errContent = errorStyle.Render("⚠ " + m.ErrorMsg)
	}

	successContent := ""
	if m.SuccessMsg != "" {
		successContent = successStyle.Render("✓ " + m.SuccessMsg)
	}

	divider := dimStyle.Render(strings.Repeat("─", modalWidth-4))
	keybindHelp := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#A1A1AA")).
		Align(lipgloss.Center).
		Width(modalWidth - 4).
		Render("Tab/↑↓ Focus • Space Privacy • Enter Submit • Esc Cancel")

	contentParts := []string{
		header,
		divider,
		titleRow,
		descRow,
		privacyRow,
	}
	if errContent != "" {
		contentParts = append(contentParts, errContent)
	}
	if successContent != "" {
		contentParts = append(contentParts, successContent)
	}
	contentParts = append(contentParts, submitContainer, divider, keybindHelp)

	body := strings.Join(contentParts, "\n\n")

	modalBox := lipgloss.NewStyle().
		Width(modalWidth).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(1, 2).
		Background(lipgloss.Color("#18181B")).
		Render(body)

	return modalBox
}

func (m *ForegroundModel) renderPlaylistManagementModal() string {
	modalWidth := 58
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	normalStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#E4E4E7"))
	errorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#EF4444")).Bold(true)
	selectedStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#FAFAFA")).
		Background(lipgloss.Color("#7D56F4")).
		Bold(true).
		Padding(0, 1)

	trackName := m.SelectedTrackTitle
	if trackName == "" {
		trackName = "Track"
	}
	header := accentStyle.Render(fmt.Sprintf("📋 Manage Playlist for \"%s\" [Ctrl+p]", trackName))
	divider := dimStyle.Render(strings.Repeat("─", modalWidth-4))
	keybindHelp := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#A1A1AA")).
		Align(lipgloss.Center).
		Width(modalWidth - 4).
		Render("↑/↓ Select • R to Remove • Enter Add to Playlist • Esc Close")

	var middleSection string

	switch {
	case m.IsLoading:
		middleSection = lipgloss.NewStyle().
			Height(5).
			Align(lipgloss.Center, lipgloss.Center).
			Width(modalWidth - 4).
			Foreground(lipgloss.Color("#A1A1AA")).
			Render("⏳ Fetching your playlists...")
	case m.IsSubmitting:
		middleSection = lipgloss.NewStyle().
			Height(5).
			Align(lipgloss.Center, lipgloss.Center).
			Width(modalWidth - 4).
			Foreground(lipgloss.Color("#A1A1AA")).
			Render("⏳ Updating playlist...")
	default:
		var listRows []string
		if len(m.Playlists) == 0 {
			listRows = append(listRows, dimStyle.Render("No editable playlists found in library."))
		} else {
			for idx, playlist := range m.Playlists {
				itemTitle := playlist.Title
				if itemTitle == "" {
					itemTitle = "Untitled Playlist"
				}
				countStr := ""
				if playlist.Count > 0 {
					countStr = fmt.Sprintf(" (%d tracks)", playlist.Count)
				}
				line := fmt.Sprintf("%s%s", itemTitle, countStr)
				if idx == m.PlaylistSelectIndex {
					listRows = append(listRows, selectedStyle.Render("▶ "+line))
				} else {
					listRows = append(listRows, normalStyle.Render("  "+line))
				}
			}
		}
		if m.ErrorMsg != "" {
			listRows = append(listRows, errorStyle.Render("⚠ "+m.ErrorMsg))
		}
		middleSection = strings.Join(listRows, "\n")
	}

	contentParts := []string{
		header,
		divider,
		middleSection,
		divider,
		keybindHelp,
	}

	body := strings.Join(contentParts, "\n\n")

	return lipgloss.NewStyle().
		Width(modalWidth).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(1, 2).
		Background(lipgloss.Color("#18181B")).
		Render(body)
}

func (m *ForegroundModel) renderDuplicateConfirmModal() string {
	modalWidth := 56
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#F59E0B")).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))
	textStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#E4E4E7"))

	header := accentStyle.Render("⚠️ Duplicate Song Notice")
	divider := dimStyle.Render(strings.Repeat("─", modalWidth-4))
	var msgText string
	if m.IsSubmitting {
		msgText = lipgloss.NewStyle().
			Height(2).
			Align(lipgloss.Center, lipgloss.Center).
			Width(modalWidth - 4).
			Foreground(lipgloss.Color("#A1A1AA")).
			Render("⏳ Updating playlist...")
	} else {
		msgText = textStyle.Render(fmt.Sprintf("\"%s\" is already in playlist \"%s\".\nDo you want to add it as a duplicate?", m.SelectedTrackTitle, m.TargetPlaylistName))
	}

	var btnYes, btnNo string
	if m.ConfirmDuplicateIndex == 0 {
		btnYes = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FAFAFA")).
			Background(lipgloss.Color("#7D56F4")).
			Bold(true).
			Padding(0, 2).
			Render("● Yes (Add Duplicate)")
		btnNo = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#A1A1AA")).
			Background(lipgloss.Color("#3F3F46")).
			Padding(0, 2).
			Render("○ No (Cancel)")
	} else {
		btnYes = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#A1A1AA")).
			Background(lipgloss.Color("#3F3F46")).
			Padding(0, 2).
			Render("○ Yes (Add Duplicate)")
		btnNo = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#FAFAFA")).
			Background(lipgloss.Color("#7D56F4")).
			Bold(true).
			Padding(0, 2).
			Render("● No (Cancel)")
	}

	var btnRow string
	if !m.IsSubmitting {
		btnRow = fmt.Sprintf("%s    %s", btnYes, btnNo)
	}

	btnContainer := lipgloss.NewStyle().Align(lipgloss.Center).Width(modalWidth - 4).Render(btnRow)
	keybindHelp := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#A1A1AA")).
		Align(lipgloss.Center).
		Width(modalWidth - 4).
		Render("←/→ Select • Enter Confirm • Esc Cancel")

	bodyParts := []string{
		header,
		divider,
		msgText,
		btnContainer,
		divider,
		keybindHelp,
	}

	body := strings.Join(bodyParts, "\n\n")

	return lipgloss.NewStyle().
		Width(modalWidth).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#F59E0B")).
		Padding(1, 2).
		Background(lipgloss.Color("#18181B")).
		Render(body)
}

func helpModalBodyLines() []string {
	sectionStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#E4E4E7")).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true).Width(18)
	descStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A1A1AA"))

	row := func(keys, desc string) string {
		return keyStyle.Render(keys) + descStyle.Render(desc)
	}

	return []string{
		sectionStyle.Render("Navigation & Focus"),
		row("Tab / Shift+Tab", "Cycle focus between panes"),
		row("Ctrl+k", "Focus search bar"),
		row("f / F / 1-6", "Switch search filter tab"),
		row("Ctrl+f", "Cycle search filter (in search)"),
		row("/", "Filter current list"),
		row("j/k or ↑/↓", "Move in list / scroll lyrics"),
		row("Enter", "Play track / open item"),
		row("Backspace", "Go back to previous view"),
		row("Esc", "Clear filter / back / blur / close modal"),
		"",
		sectionStyle.Render("Playback"),
		row("Space", "Play / Pause (global outside search)"),
		row("n / b", "Next / Previous track (player focused)"),
		row("← / →", "Seek backward / forward 10s"),
		row("Shift+← / →", "Seek backward / forward 30s"),
		row("+ / = / -", "Volume up / down by 5%"),
		row("m", "Mute / Unmute"),
		row("s", "Toggle shuffle"),
		row("r", "Cycle repeat (Off → All → One)"),
		row("l", "Like / Unlike current track"),
		row("Ctrl+l", "Toggle synced lyrics"),
		"",
		sectionStyle.Render("Queue & Playlists"),
		row("a", "Add selected track to queue"),
		row("r", "Remove track (queue list focused)"),
		row("Ctrl+q", "Toggle Queue / Related column"),
		row("Ctrl+t", "Create new playlist"),
		row("Ctrl+p", "Manage playlists for track"),
		row("? / q / Ctrl+c", "Toggle help / Quit"),
	}
}

func (m *ForegroundModel) helpVisibleBodyCount(totalBody int) int {
	if m.Height <= 0 {
		return totalBody
	}
	const chromeLines = 8
	visible := m.Height - chromeLines
	if visible < 1 {
		return 1
	}
	return min(visible, totalBody)
}

func (m *ForegroundModel) maxHelpScrollOffset() int {
	bodyCount := len(helpModalBodyLines())
	visible := m.helpVisibleBodyCount(bodyCount)
	return max(bodyCount-visible, 0)
}

func (m *ForegroundModel) renderHelpModal() string {
	modalWidth := 64
	accentStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#7D56F4")).Bold(true)
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A"))

	body := helpModalBodyLines()
	visible := m.helpVisibleBodyCount(len(body))
	offset := min(max(m.HelpScrollOffset, 0), max(len(body)-visible, 0))
	visibleBody := body[offset : offset+visible]

	footer := "Press Esc, ?, or q to close"
	if len(body) > visible {
		footer = "j/k or ↑/↓ to scroll · Esc, ?, or q to close"
	}

	sections := make([]string, 0, len(visibleBody)+4)
	sections = append(sections, accentStyle.Render("Keyboard Shortcuts [?]"), "")
	sections = append(sections, visibleBody...)
	sections = append(sections, "", dimStyle.Render(footer))

	return lipgloss.NewStyle().
		Width(modalWidth).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#7D56F4")).
		Padding(1, 2).
		Background(lipgloss.Color("#18181B")).
		Render(strings.Join(sections, "\n"))
}
