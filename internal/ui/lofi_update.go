package ui

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/kumneger0/yt-tracks/internal/types"
	"go.dalton.dog/bubbleup"
)

const (
	lofiDirectoryTimeout = 30 * time.Second
	lofiClickTimeout     = 10 * time.Second
)

func fetchLofiDirectoryCmd() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), lofiDirectoryTimeout)
		defer cancel()
		streams, err := lofi.FetchDirectory(ctx)
		if err != nil {
			return types.LofiDirectoryLoadedMsg{Err: err}
		}
		items := make([]types.LofiStreamItem, 0, len(streams))
		for _, stream := range streams {
			items = append(items, lofi.ToStreamItem(stream))
		}
		return types.LofiDirectoryLoadedMsg{Items: items}
	}
}

func reportStationClickCmd(stationUUID string) tea.Cmd {
	if strings.TrimSpace(stationUUID) == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), lofiClickTimeout)
		defer cancel()
		lofi.ReportStationClick(ctx, stationUUID)
		return nil
	}
}

func lofiTrackFromItem(item types.LofiStreamItem) types.PlaylistTrackObject {
	return lofi.ToPlaylistTrack(lofi.FromStreamItem(item))
}

func (m Model) currentLofiStreams() []lofi.Stream {
	directory := make([]lofi.Stream, 0, len(m.LofiDirectoryStreams))
	for _, item := range m.LofiDirectoryStreams {
		directory = append(directory, lofi.FromStreamItem(item))
	}
	return lofi.AllStreamsWithCustom(m.CustomLofiStreams, directory)
}

func buildLofiContextTracks(streams []lofi.Stream) []*types.PlaylistTrackObject {
	contextTracks := make([]*types.PlaylistTrackObject, 0, len(streams))
	for _, stream := range streams {
		track := lofi.ToPlaylistTrack(stream)
		contextTracks = append(contextTracks, &track)
	}
	return contextTracks
}

func (m *Model) refreshLofiPlaybackContext(contextTracks []*types.PlaylistTrackObject) tea.Cmd {
	if m.PlaybackContextKind != PlaybackContextLofi {
		return nil
	}
	activeIdx := m.PlaylistContextIndex
	if m.SelectedTrack != nil && m.SelectedTrack.Track != nil {
		for idx, track := range contextTracks {
			if track.Track != nil && track.Track.VideoId == m.SelectedTrack.Track.VideoId {
				activeIdx = idx
				break
			}
		}
	}
	if len(contextTracks) > 0 && (activeIdx < 0 || activeIdx >= len(contextTracks)) {
		activeIdx = 0
	}
	m.setLofiPlaybackContext(contextTracks, activeIdx)
	return m.SyncQueueList()
}

func (m *Model) applyLofiStreamList(streams []lofi.Stream, preserveSelection bool) ([]*types.PlaylistTrackObject, tea.Cmd) {
	var selectedID string
	if preserveSelection && m.SelectedPlayListItems.Index() > 0 {
		if current, ok := m.SelectedPlayListItems.SelectedItem().(types.LofiStreamItem); ok {
			selectedID = current.ID
		}
	}

	items := make([]list.Item, 0, len(streams))
	selectedIdx := 0
	for idx, stream := range streams {
		items = append(items, lofi.ToStreamItem(stream))
		if selectedID != "" && stream.ID == selectedID {
			selectedIdx = idx
		}
	}
	contextTracks := buildLofiContextTracks(streams)

	var setItemsCmd tea.Cmd
	if m.NormalViewKind == NormalViewLofi {
		if m.SelectedPlayListItems.FilterState() == list.FilterApplied {
			m.SelectedPlayListItems.SetItems(items)
			m.SelectedPlayListItems.SetFilterText(m.SelectedPlayListItems.FilterValue())
			if selectedID != "" {
				for visibleIdx, listItem := range m.SelectedPlayListItems.VisibleItems() {
					if streamItem, ok := listItem.(types.LofiStreamItem); ok && streamItem.ID == selectedID {
						m.SelectedPlayListItems.Select(visibleIdx)
						break
					}
				}
			}
		} else {
			setItemsCmd = wrapListCmd(listTargetPlaylist, m.SelectedPlayListItems.SetItems(items))
		}
	} else {
		dims := CalculateLayoutDimensions(m)
		m.SelectedPlayListItems = list.New(items, CustomDelegate{Model: m}, dims.MainWidth, dims.ContentHeight-4)
		m.SelectedPlayListItems.SetShowTitle(false)
		removeListDefaults(&m.SelectedPlayListItems)
		m.SelectedPlayListItems.Title = LofiStreamTitle
		m.NormalViewKind = NormalViewLofi
	}

	if len(items) > 0 && m.SelectedPlayListItems.FilterState() == list.Unfiltered {
		m.SelectedPlayListItems.Select(selectedIdx)
	}

	syncCmd := m.refreshLofiPlaybackContext(contextTracks)
	return contextTracks, tea.Batch(setItemsCmd, syncCmd)
}

func (m Model) playLofiStream(stream lofi.Stream, contextTracks []*types.PlaylistTrackObject, selectedIdx int) (Model, tea.Cmd) {
	if len(contextTracks) > 0 && selectedIdx >= 0 && selectedIdx < len(contextTracks) {
		if m.NormalViewKind == NormalViewLofi && m.SelectedPlayListItems.FilterState() == list.Unfiltered {
			m.SelectedPlayListItems.Select(selectedIdx)
		}
		m.setLofiPlaybackContext(contextTracks, selectedIdx)
	}

	chosenTrack := lofi.ToPlaylistTrack(stream)
	appendToPlayHistory(&m, &chosenTrack)
	m.PlayHistoryIndex = len(m.PlayHistory) - 1

	model, playCmd := m.PlaySelectedMusic(chosenTrack)
	m = model
	if stream.StationUUID != "" {
		return m, tea.Batch(playCmd, reportStationClickCmd(stream.StationUUID))
	}
	return m, playCmd
}

func matchLofiStream(streams []lofi.Stream, query string, exact bool) (int, bool) {
	if exact {
		return lofi.MatchStreamExact(streams, query)
	}
	return lofi.MatchStream(streams, query)
}

func (m Model) playMatchedLofiStream(streams []lofi.Stream, contextTracks []*types.PlaylistTrackObject, query string, exact bool) (Model, tea.Cmd) {
	if len(streams) == 0 {
		return m, nil
	}

	var cmds []tea.Cmd
	selectedIdx, matched := matchLofiStream(streams, query, exact)
	if !matched {
		selectedIdx = 0
		if strings.TrimSpace(query) != "" {
			cmds = append(cmds, m.Alert.NewAlertCmd(bubbleup.InfoKey, fmt.Sprintf("Station %q not found; playing %s", query, streams[0].Name)))
		}
	}

	var playCmd tea.Cmd
	m, playCmd = m.playLofiStream(streams[selectedIdx], contextTracks, selectedIdx)
	cmds = append(cmds, playCmd)
	return m, tea.Batch(cmds...)
}

func (m Model) enterLofiStreamView() (Model, []lofi.Stream, []*types.PlaylistTrackObject, []tea.Cmd) {
	m.clearNavHistory()
	m.cancelNavigation()
	m.cancelLyrics()

	streams := m.currentLofiStreams()
	contextTracks, syncCmd := m.applyLofiStreamList(streams, false)
	m.BreadcrumbItems = []types.Breadcrumb{{Name: LofiStreamTitle, Icon: LofiIcon}}
	m.IsSearchLoading = false
	m.PaginationInfo = nil
	m.IsOnPagination = false
	m.MainViewMode = NormalMode
	m.NormalViewKind = NormalViewLofi
	m.FocusedOn = MainView
	updateDelegate(&m)

	var cmds []tea.Cmd
	if syncCmd != nil {
		cmds = append(cmds, syncCmd)
	}
	var fetchCmd tea.Cmd
	m, fetchCmd = m.startLofiDirectoryFetch()
	if fetchCmd != nil {
		cmds = append(cmds, fetchCmd)
	}
	return m, streams, contextTracks, cmds
}

func (m Model) startLofiDirectoryFetch() (Model, tea.Cmd) {
	if m.LofiDirectoryLoaded || m.LofiDirectoryLoading {
		return m, nil
	}
	m.LofiDirectoryLoading = true
	return m, fetchLofiDirectoryCmd()
}

func (m Model) openLofiStreamView() (Model, tea.Cmd) {
	m, _, _, cmds := m.enterLofiStreamView()
	return m, tea.Batch(cmds...)
}

func (m Model) startLofiStream(stationQuery string, exact bool) (Model, tea.Cmd) {
	m, streams, contextTracks, cmds := m.enterLofiStreamView()
	if len(contextTracks) == 0 {
		return m, tea.Batch(cmds...)
	}

	trimmedQuery := strings.TrimSpace(stationQuery)
	if _, matched := matchLofiStream(streams, stationQuery, exact); !matched && trimmedQuery != "" && !m.LofiDirectoryLoaded {
		m.PendingLofiStation = stationQuery
		m.pendingLofiStationExact = exact
		return m, tea.Batch(cmds...)
	}

	var playCmd tea.Cmd
	m, playCmd = m.playMatchedLofiStream(streams, contextTracks, stationQuery, exact)
	cmds = append(cmds, playCmd)
	return m, tea.Batch(cmds...)
}

func (m Model) handleLofiDirectoryLoaded(msg types.LofiDirectoryLoadedMsg) (Model, tea.Cmd) {
	m.LofiDirectoryLoading = false
	if msg.Err != nil {
		slog.Warn("failed to load lofi radio directory", "err", msg.Err)
	} else {
		m.LofiDirectoryLoaded = true
		m.LofiDirectoryStreams = msg.Items
	}

	streams := m.currentLofiStreams()
	var contextTracks []*types.PlaylistTrackObject
	var syncCmd tea.Cmd
	isViewingLofi := m.MainViewMode == NormalMode && m.NormalViewKind == NormalViewLofi
	if isViewingLofi {
		contextTracks, syncCmd = m.applyLofiStreamList(streams, true)
		updateDelegate(&m)
	} else if m.PlaybackContextKind == PlaybackContextLofi {
		contextTracks = buildLofiContextTracks(streams)
		syncCmd = m.refreshLofiPlaybackContext(contextTracks)
	}

	var cmds []tea.Cmd
	if syncCmd != nil {
		cmds = append(cmds, syncCmd)
	}
	if msg.Err != nil && isViewingLofi {
		cmds = append(cmds, m.Alert.NewAlertCmd(bubbleup.ErrorKey, "Could not load lofi radio directory; showing built-in stations"))
	}

	pending := m.PendingLofiStation
	pendingExact := m.pendingLofiStationExact
	m.PendingLofiStation = ""
	m.pendingLofiStationExact = false
	if pending == "" || len(streams) == 0 {
		return m, tea.Batch(cmds...)
	}

	if len(contextTracks) == 0 {
		contextTracks = buildLofiContextTracks(streams)
	}

	var playCmd tea.Cmd
	m, playCmd = m.playMatchedLofiStream(streams, contextTracks, pending, pendingExact)
	if playCmd != nil {
		cmds = append(cmds, playCmd)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) handleLofiStreamItemEnter(selectedItem types.LofiStreamItem) (Model, tea.Cmd) {
	items := m.SelectedPlayListItems.Items()
	streams := make([]lofi.Stream, 0, len(items))
	selectedIdx := -1
	for _, listItem := range items {
		streamItem, ok := listItem.(types.LofiStreamItem)
		if !ok {
			continue
		}
		if streamItem.ID == selectedItem.ID && streamItem.URL == selectedItem.URL {
			selectedIdx = len(streams)
		}
		streams = append(streams, lofi.FromStreamItem(streamItem))
	}

	contextTracks := buildLofiContextTracks(streams)
	return m.playLofiStream(lofi.FromStreamItem(selectedItem), contextTracks, selectedIdx)
}
