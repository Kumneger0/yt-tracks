package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type listFilterTarget uint8

const (
	listTargetNone listFilterTarget = iota
	listTargetPlaylist
	listTargetSearch
	listTargetHome
	listTargetQueue
	listTargetRelated
)

type listFilterMsg struct {
	target listFilterTarget
	msg    tea.Msg
}

func configureListFilter(target *list.Model) {
	if target == nil {
		return
	}
	target.FilterInput.Prompt = "/ "
	target.FilterInput.PromptStyle = lipgloss.NewStyle().Foreground(accentColor).Bold(true)
	target.FilterInput.TextStyle = lipgloss.NewStyle().Foreground(textPrimary)
	target.FilterInput.Cursor.Style = lipgloss.NewStyle().Foreground(accentColor)
	target.Styles.FilterPrompt = lipgloss.NewStyle().Foreground(accentColor).Bold(true)
	target.Styles.FilterCursor = lipgloss.NewStyle().Foreground(accentColor)
	target.KeyMap.AcceptWhileFiltering = key.NewBinding(
		key.WithKeys("enter", "up", "down"),
		key.WithHelp("enter", "apply filter"),
	)
}

func wrapListCmd(target listFilterTarget, cmd tea.Cmd) tea.Cmd {
	if cmd == nil || target == listTargetNone {
		return cmd
	}
	return func() tea.Msg {
		result := cmd()
		if result == nil {
			return nil
		}
		if batch, ok := result.(tea.BatchMsg); ok {
			wrapped := make(tea.BatchMsg, len(batch))
			for idx, subCmd := range batch {
				wrapped[idx] = wrapListCmd(target, subCmd)
			}
			return wrapped
		}
		if _, ok := result.(list.FilterMatchesMsg); ok {
			return listFilterMsg{target: target, msg: result}
		}
		return result
	}
}

func (m *Model) isShowingRelated() bool {
	return m.RightColumnMode == RightColumnRelated
}

func (m *Model) listByTarget(target listFilterTarget) *list.Model {
	switch target {
	case listTargetPlaylist:
		return &m.SelectedPlayListItems
	case listTargetSearch:
		return &m.SearchResult
	case listTargetHome:
		return &m.HomePageList
	case listTargetQueue:
		return &m.QueueList
	case listTargetRelated:
		return &m.RelatedList
	default:
		return nil
	}
}

func (m *Model) focusedListTarget() listFilterTarget {
	switch m.FocusedOn {
	case MainView:
		if m.IsSearchLoading {
			return listTargetNone
		}
		switch m.MainViewMode {
		case NormalMode:
			return listTargetPlaylist
		case SearchResultMode:
			return listTargetSearch
		case HomePageMode:
			return listTargetHome
		}
	case QueueList:
		if m.isShowingRelated() {
			return listTargetRelated
		}
		return listTargetQueue
	}
	return listTargetNone
}

func (m *Model) focusedList() *list.Model {
	return m.listByTarget(m.focusedListTarget())
}

func (m *Model) isFilteringActiveList() bool {
	activeList := m.focusedList()
	return activeList != nil && activeList.SettingFilter()
}

func (m *Model) isActiveListFiltered() bool {
	activeList := m.focusedList()
	return activeList != nil && activeList.IsFiltered()
}

func appendFilterBadge(header string, target *list.Model, paneWidth int) string {
	badge := renderFilterBadge(target, max(paneWidth-lipgloss.Width(header), 12))
	if badge == "" {
		return header
	}
	return header + badge
}

func renderFilterBadge(target *list.Model, maxWidth int) string {
	if target == nil || !target.IsFiltered() {
		return ""
	}
	query := strings.TrimSpace(target.FilterValue())
	visible := len(target.VisibleItems())
	total := len(target.Items())

	queryStyle := lipgloss.NewStyle().Foreground(accentColor).Bold(true)
	fullBadge := fmt.Sprintf("  %s %q (%d/%d) · esc clear", dimmerStyle.Render("filter:"), query, visible, total)
	if maxWidth > 0 && lipgloss.Width(fullBadge) > maxWidth {
		maxQueryLen := max(maxWidth-12, 3)
		shortQuery := truncateText(query, maxQueryLen)
		compact := fmt.Sprintf(" %s (%d/%d)", queryStyle.Render(fmt.Sprintf("%q", shortQuery)), visible, total)
		return lipgloss.NewStyle().MaxWidth(maxWidth).Render(compact)
	}
	return fmt.Sprintf("  %s %s %s",
		dimmerStyle.Render("filter:"),
		queryStyle.Render(fmt.Sprintf("%q", query)),
		dimmerStyle.Render(fmt.Sprintf("(%d/%d) · esc clear", visible, total)),
	)
}

func renderEmptyFilterView(filterBar string) string {
	return lipgloss.JoinVertical(lipgloss.Left, filterBar, dimmerStyle.Render("  No matching items"))
}

func renderListView(target list.Model) string {
	if !target.SettingFilter() {
		return target.View()
	}
	if target.ShowTitle() {
		if len(target.VisibleItems()) == 0 {
			return renderEmptyFilterView(target.Styles.TitleBar.Render(target.FilterInput.View()))
		}
		target.SetShowFilter(true)
		return target.View()
	}
	filterBar := lipgloss.NewStyle().Padding(0, 0, 0, 1).Render(target.FilterInput.View())
	if len(target.VisibleItems()) == 0 {
		return renderEmptyFilterView(filterBar)
	}
	target.SetHeight(max(target.Height()-1, 1))
	return lipgloss.JoinVertical(lipgloss.Left, filterBar, target.View())
}
