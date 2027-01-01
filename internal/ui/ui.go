package ui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/gen/genconnect"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/kumneger0/yt-tracks/internal/queue"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/kumneger0/yt-tracks/internal/youtube"
	"go.dalton.dog/bubbleup"
)

type FocusedOn string

const (
	SideView  FocusedOn = "SIDE_VIEW"
	MainView  FocusedOn = "MAIN_VIEW"
	Player    FocusedOn = "PLAYER"
	SearchBar FocusedOn = "SEARCH_BAR"
	QueueList FocusedOn = "QUEUE_LIST"
)

type MainViewMode string

const (
	SearchResultMode MainViewMode = "SEARCH_RESULT_MODE"
	NormalMode       MainViewMode = "NORMAL_MODE"
	LyricsMode       MainViewMode = "LYRICS_MODE"
	HomePageMode     MainViewMode = "HOME_PAGE_MODE"
)

type HomePageViewMode int

const (
	HomePageSectionView HomePageViewMode = iota
	HomePageContentView
)

func DefaultSidebarItems() []list.Item {
	return []list.Item{
		types.SidebarItem{ID: types.SidebarSectionHome, Name: TitleHome, Icon: HomeIcon},
		types.SidebarItem{ID: types.SidebarSectionLibrary, Name: TitleLibrary, Icon: BookmarkIcon},
		types.SidebarItem{ID: types.SidebarSectionLikedSongs, Name: TitleLikedSongs, Icon: LikedIcon},
		types.SidebarItem{ID: types.SidebarSectionHistory, Name: TitleHistory, Icon: HistoryIcon},
		types.SidebarItem{ID: types.SidebarSectionLofi, Name: LofiStreamTitle, Icon: LofiIcon},
	}
}

const (
	TitleHome       = "Home"
	TitleLibrary    = "Library"
	TitleLikedSongs = "Liked Songs"
	TitleHistory    = "History"
	LofiStreamTitle = "Lofi Stream"
)

type RightColumnMode string

const (
	RightColumnQueue   RightColumnMode = "RIGHT_COLUMN_QUEUE"
	RightColumnRelated RightColumnMode = "RIGHT_COLUMN_RELATED"
)

type NormalViewKind int

const (
	NormalViewDefault NormalViewKind = iota
	NormalViewLofi
)

type PlaybackContextKind int

const (
	PlaybackContextDefault PlaybackContextKind = iota
	PlaybackContextLofi
)

const (
	volumeStep = 5
)

type RepeatMode int

const (
	RepeatOff RepeatMode = iota
	RepeatAll
	RepeatOne
)

type SelectedTrack struct {
	types.PlaylistTrackObject
	isLiked          bool
	viewCount        int64
	initialSetupDone bool
	historyRecorded  bool
}

type MusicQueueList struct {
	list.Model
	PaginationInfo *types.PaginationInfo
}

type Model struct {
	BreadcrumbItems       []types.Breadcrumb
	navHistory            []navEntry
	SideBarList           list.Model
	Alert                 bubbleup.AlertModel
	SelectedPlayListItems list.Model
	LyricsView            viewport.Model
	FocusedOn             FocusedOn
	MainViewMode
	lyricsReturnMode         MainViewMode
	PlayerProcess            *types.Player
	playbackCancel           context.CancelFunc
	playbackGen              uint64
	playbackPending          bool
	isPaused                 bool
	pendingPausedState       *atomic.Bool
	hasPendingSeek           bool
	pendingSeekTarget        float64
	confirmedPlayedSeconds   float64
	navigationCancel         context.CancelFunc
	navigationGen            uint64
	prefetchCancel           context.CancelFunc
	lyricsCancel             context.CancelFunc
	SelectedTrack            *SelectedTrack
	PlayedSeconds            float64
	Height                   int
	Width                    int
	LibraryWidth             int
	MainViewWidth            int
	PlayerSectionHeight      int
	Search                   textinput.Model
	Queue                    *queue.RingQueue
	QueueList                list.Model
	PlaybackContext          []*types.PlaylistTrackObject
	ShuffleEnabled           bool
	RepeatMode               RepeatMode
	originalPlaybackContext  []*types.PlaylistTrackObject
	pendingWrapContext       []*types.PlaylistTrackObject
	savedPendingContextTrack *types.PlaylistTrackObject
	shuffleFunc              func(n int, swap func(i, j int))
	PlaybackContextName      string
	PlaybackContextKind      PlaybackContextKind
	PendingContextName       string
	PlaylistContextIndex     int
	PlayHistory              []*types.PlaylistTrackObject
	PlayHistoryIndex         int
	YtMusicClient            genconnect.MusicServiceClient
	DBusConn                 *Instance
	SearchQuery              string
	searchResultQuery        string
	SearchFilter             SearchFilter
	searchResultFilter       SearchFilter
	pendingSearchFilter      SearchFilter
	searchCache              map[searchCacheKey][]list.Item
	IsSearchLoading          bool
	SearchResult             list.Model
	PaginationInfo           *types.PaginationInfo
	IsOnPagination           bool
	CoreDepsPath             *youtube.CoreDepsPath
	HomePageData             *musicpb.GetHomePageResponse
	HomePageList             list.Model
	HomePageNotice           string
	HomePageViewMode         HomePageViewMode
	RelatedList              list.Model
	RightColumnMode          RightColumnMode
	CurrentLyrics            *musicpb.GetLyricsResponse
	NormalViewKind           NormalViewKind
	StartInLofiMode          bool
	InitialLofiStation       string
	InitialLofiStationExact  bool
	InitialPlayTarget        string
	CustomLofiStreams        []lofi.Stream
	LofiDirectoryStreams     []types.LofiStreamItem
	LofiDirectoryLoaded      bool
	LofiDirectoryLoading     bool
	PendingLofiStation       string
	pendingLofiStationExact  bool
	Volume                   *int
	IsMuted                  bool
	LastLofiStation          string
	SessionPersister         *SessionPersister
}

type Instance struct {
	Props          *prop.Properties
	Conn           *dbus.Conn
	setPropFunc    func(iface, property string, value any) error
	emitSignalFunc func(path dbus.ObjectPath, name string, values ...any) error
}

func (ins *Instance) setProperty(property string, value any) (err error) {
	if ins == nil {
		return nil
	}
	if ins.setPropFunc != nil {
		return ins.setPropFunc(mprisPlayerInterface, property, value)
	}
	if ins.Props == nil {
		return nil
	}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("mpris set %s: %v", property, r)
		}
	}()
	ins.Props.SetMust(mprisPlayerInterface, property, value)
	return nil
}

func (ins *Instance) emitSignal(path dbus.ObjectPath, name string, values ...any) error {
	if ins == nil {
		return nil
	}
	if ins.emitSignalFunc != nil {
		return ins.emitSignalFunc(path, name, values...)
	}
	if ins.Conn == nil {
		return nil
	}
	return ins.Conn.Emit(path, name, values...)
}

func (m Model) Init() tea.Cmd {
	m.applyPlayerVolume()
	m.setMPRISShuffle(m.ShuffleEnabled)
	m.setMPRISLoopStatus(m.RepeatMode)
	if m.StartInLofiMode {
		stationQuery := m.InitialLofiStation
		exactMatch := m.InitialLofiStationExact
		startLofiCmd := func() tea.Msg {
			return types.StartLofiStreamMsg{StationQuery: stationQuery, ExactMatch: exactMatch}
		}
		return tea.Batch(m.Alert.Init(), startLofiCmd, tea.SetWindowTitle("yt-tracks"))
	}

	if playTarget := strings.TrimSpace(m.InitialPlayTarget); playTarget != "" {
		startPlayCmd := func() tea.Msg {
			return types.StartDirectPlayMsg{Target: playTarget}
		}
		loadLofiCmd := func() tea.Msg {
			return types.LoadLofiDirectoryMsg{}
		}
		return tea.Batch(m.Alert.Init(), startPlayCmd, loadLofiCmd, tea.SetWindowTitle("yt-tracks"))
	}

	loadHomeCmd := func() tea.Msg {
		return types.LoadHomePageMsg{}
	}
	loadLofiCmd := func() tea.Msg {
		return types.LoadLofiDirectoryMsg{}
	}
	return tea.Batch(m.Alert.Init(), SendLoadingCmd(), loadHomeCmd, loadLofiCmd, tea.SetWindowTitle("yt-tracks"))
}

func renderBreadcrumbs(items []types.Breadcrumb) string {
	if len(items) == 0 {
		return ""
	}

	parts := make([]string, 0, len(items)*2)
	for idx, item := range items {
		label := item.Name
		if item.Icon != "" {
			label = fmt.Sprintf("%s %s", item.Icon, item.Name)
		}
		itemStyle := lipgloss.NewStyle().Foreground(accentColor).Bold(true)
		if idx == len(items)-1 {
			itemStyle = itemStyle.Foreground(textPrimary).Bold(true)
		} else {
			itemStyle = itemStyle.Foreground(accentColor)
		}

		parts = append(parts, itemStyle.Render(label))
		if idx < len(items)-1 {
			parts = append(parts, lipgloss.NewStyle().Foreground(textDim).Render("▸"))
		}
	}

	return lipgloss.NewStyle().Padding(0, 0, 0, 1).Render(strings.Join(parts, " "))
}

func (m Model) View() string {
	dimensions := calculateLayoutDimensions(&m)
	sideBarView := getStyle(&m, dimensions.ContentHeight, dimensions.SidebarWidth, SideView).Render(m.SideBarList.View())
	searchBar := renderSearchBar(&m, dimensions.MainWidth)
	breadcrumb := renderBreadcrumbs(m.BreadcrumbItems)
	if m.MainViewMode == NormalMode && m.NormalViewKind == NormalViewLofi && m.LofiDirectoryLoading {
		breadcrumb += dimmerStyle.Render("  ⟳ Loading stations...")
	}
	var mainView string
	switch {
	case m.IsSearchLoading:
		loadingHeader := breadcrumb
		if m.MainViewMode == SearchResultMode {
			loadingHeader = renderSearchFilterHeader(&m, dimensions.MainWidth)
		}
		loadingText := dimmerStyle.Render("  ⟳ Loading...")
		mainView = getStyle(&m, dimensions.ContentHeight, dimensions.MainWidth, MainView).Render(
			lipgloss.JoinVertical(lipgloss.Top, searchBar, loadingHeader, loadingText),
		)
	case m.MainViewMode == SearchResultMode:
		resultHeader := renderSearchFilterHeader(&m, dimensions.MainWidth)
		searchContent := lipgloss.NewStyle().Padding(1, 0, 0, 0).Render(renderListView(m.SearchResult))
		if len(m.SearchResult.Items()) == 0 && !m.SearchResult.SettingFilter() && !m.SearchResult.IsFiltered() && strings.TrimSpace(m.SearchQuery) != "" {
			searchContent = renderEmptySearchResults(m.SearchQuery, m.SearchFilter, dimensions.MainWidth, dimensions.ContentHeight)
		}
		mainView = getStyle(&m, dimensions.ContentHeight, dimensions.MainWidth, MainView).Render(
			lipgloss.JoinVertical(lipgloss.Top, searchBar, resultHeader, searchContent),
		)
	case m.MainViewMode == LyricsMode:
		trackName := ""
		if m.SelectedTrack != nil && m.SelectedTrack.Track != nil {
			trackName = " • " + m.SelectedTrack.Track.Title
		}
		lyricsHeader := titleStyle.Render("  📝 Lyrics" + trackName)
		lyricsPadded := lipgloss.NewStyle().Padding(1, 2).Render(m.LyricsView.View())
		mainView = getStyle(&m, dimensions.ContentHeight, dimensions.MainWidth, MainView).Render(
			lipgloss.JoinVertical(lipgloss.Top, searchBar, breadcrumb, lyricsHeader, lyricsPadded),
		)
	case m.MainViewMode == HomePageMode:
		breadcrumb = appendFilterBadge(breadcrumb, &m.HomePageList, dimensions.MainWidth)
		homeContent := lipgloss.NewStyle().Padding(1, 0, 0, 0).Render(renderListView(m.HomePageList))
		if len(m.HomePageList.Items()) == 0 && m.HomePageNotice != "" {
			notice := lipgloss.NewStyle().
				Width(max(dimensions.MainWidth-4, 10)).
				Height(max(dimensions.ContentHeight-6, 4)).
				Align(lipgloss.Center, lipgloss.Center).
				Foreground(textSecondary).
				Render(m.HomePageNotice)
			homeContent = lipgloss.NewStyle().Padding(1, 2).Render(notice)
		}
		mainView = getStyle(&m, dimensions.ContentHeight, dimensions.MainWidth, MainView).Render(
			lipgloss.JoinVertical(lipgloss.Top, searchBar, breadcrumb, homeContent),
		)
	default:
		breadcrumb = appendFilterBadge(breadcrumb, &m.SelectedPlayListItems, dimensions.MainWidth)
		mainView = getStyle(&m, dimensions.ContentHeight, dimensions.MainWidth, MainView).
			Render(lipgloss.JoinVertical(lipgloss.Top, searchBar, breadcrumb, lipgloss.NewStyle().Padding(1, 0, 0, 0).Render(renderListView(m.SelectedPlayListItems))))
	}

	var playingView string

	if m.SelectedTrack != nil && m.SelectedTrack.Track != nil {
		playedSeconds := int(m.PlayedSeconds)
		currentPosition := time.Second * time.Duration(playedSeconds)
		total := time.Duration(m.SelectedTrack.Track.DurationSeconds) * time.Second
		playingView = renderNowPlaying(&m, currentPosition, total)
	}

	controls := renderPlayerControls(&m)
	playingCombined := strings.TrimSpace(playingView) + "\n" + controls

	playing := getPlayerStyles(&m, dimensions).
		Foreground(playerFg).
		Render(playingCombined)
	var rightColumnList list.Model
	if m.isShowingRelated() {
		rightColumnList = m.RelatedList
	} else {
		rightColumnList = m.QueueList
	}
	var rightColumnView string
	if badge := renderFilterBadge(&rightColumnList, dimensions.SidebarWidth); badge != "" {
		rightColumnList.SetHeight(max(dimensions.ContentHeight-1, 1))
		rightColumnView = lipgloss.JoinVertical(lipgloss.Left, badge, renderListView(rightColumnList))
	} else {
		rightColumnView = renderListView(rightColumnList)
	}
	queueList := getStyle(&m, dimensions.ContentHeight, dimensions.SidebarWidth, QueueList).Render(rightColumnView)
	combinedView := lipgloss.JoinVertical(lipgloss.Top,
		lipgloss.JoinHorizontal(lipgloss.Top, sideBarView, mainView, queueList),
		playing,
	)
	return m.Alert.Render(combinedView)
}

func formatTime(duration time.Duration) string {
	return formatTimeWithHours(duration, false)
}

func formatTimeWithHours(duration time.Duration, forceHours bool) string {
	totalSeconds := int64(max(duration, 0) / time.Second)
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60
	if forceHours || hours > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

type LayoutDimensions struct {
	SidebarWidth  int
	MainWidth     int
	ContentHeight int
	InputHeight   int
}

func CalculateLayoutDimensions(model *Model) LayoutDimensions {
	if model.Width <= 0 || model.Height <= 0 {
		model.Width = 100
		model.Height = 30
	}
	sidebarWidth := model.Width * 22 / 100
	inputHeight := min(max(model.Height*10/100, 2), 3)
	mainCenterArea := max(model.Width-(sidebarWidth*2)-2, 10)

	return LayoutDimensions{
		SidebarWidth:  sidebarWidth,
		MainWidth:     mainCenterArea,
		ContentHeight: model.Height * 90 / 100,
		InputHeight:   inputHeight,
	}
}

func calculateLayoutDimensions(m *Model) LayoutDimensions {
	return CalculateLayoutDimensions(m)
}

func (m *Model) UpdateListDimensions() {
	dimensions := CalculateLayoutDimensions(m)
	m.SideBarList.SetSize(dimensions.SidebarWidth, dimensions.ContentHeight)
	m.SelectedPlayListItems.SetSize(dimensions.MainWidth, dimensions.ContentHeight-4)
	m.SearchResult.SetSize(dimensions.MainWidth, dimensions.ContentHeight-4)
	m.HomePageList.SetSize(dimensions.MainWidth, dimensions.ContentHeight-4)
	m.QueueList.SetSize(dimensions.SidebarWidth, dimensions.ContentHeight)
	if len(m.RelatedList.Items()) > 0 {
		m.RelatedList.SetSize(dimensions.SidebarWidth, dimensions.ContentHeight)
	}
}

func (m *Model) SetPlaybackContext(tracks []*types.PlaylistTrackObject, name string, currentIndex int) {
	m.originalPlaybackContext = nil
	m.pendingWrapContext = nil
	m.savedPendingContextTrack = nil
	m.PlaybackContext = tracks
	m.PlaybackContextName = name
	m.PlaybackContextKind = PlaybackContextDefault
	m.PlaylistContextIndex = currentIndex
	if m.ShuffleEnabled && len(tracks) > 1 {
		m.applyShuffleToPlaybackContext(currentIndex)
	}
}

func (m *Model) shuffleSlice(length int, swap func(i, j int)) {
	if m.shuffleFunc != nil {
		m.shuffleFunc(length, swap)
		return
	}
	rand.Shuffle(length, swap)
}

// applyShuffleToPlaybackContext shuffles the playback context, keeping the
// anchor track (the one currently playing) at index 0.
func (m *Model) applyShuffleToPlaybackContext(anchorIndex int) {
	if len(m.PlaybackContext) <= 1 {
		return
	}
	if m.originalPlaybackContext == nil {
		m.originalPlaybackContext = slices.Clone(m.PlaybackContext)
	}
	m.pendingWrapContext = nil
	shuffled := slices.Clone(m.PlaybackContext)
	if anchorIndex >= 0 && anchorIndex < len(shuffled) {
		m.savedPendingContextTrack = nil
		shuffled[0], shuffled[anchorIndex] = shuffled[anchorIndex], shuffled[0]
		rest := shuffled[1:]
		m.shuffleSlice(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	} else {
		if m.savedPendingContextTrack == nil && m.PlaylistContextIndex >= 0 && m.PlaylistContextIndex < len(m.PlaybackContext) {
			m.savedPendingContextTrack = m.PlaybackContext[m.PlaylistContextIndex]
		}
		m.shuffleSlice(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	}
	m.PlaybackContext = shuffled
	m.PlaylistContextIndex = 0
}

func trackVideoID(track *types.PlaylistTrackObject) string {
	if track == nil || track.Track == nil {
		return ""
	}
	return track.Track.VideoId
}

func (m *Model) selectedVideoID() string {
	if m.SelectedTrack == nil || m.SelectedTrack.Track == nil {
		return ""
	}
	return m.SelectedTrack.Track.VideoId
}

func (m *Model) restorePlaybackContextOrder() {
	if len(m.originalPlaybackContext) == 0 {
		return
	}
	var active *types.PlaylistTrackObject
	if idx := m.currentContextIndex(); idx >= 0 && idx < len(m.PlaybackContext) {
		active = m.PlaybackContext[idx]
	}

	pending := m.savedPendingContextTrack
	m.savedPendingContextTrack = nil
	m.pendingWrapContext = nil
	m.PlaybackContext = m.originalPlaybackContext
	m.originalPlaybackContext = nil
	m.PlaylistContextIndex = 0

	if active != nil {
		if idx := slices.Index(m.PlaybackContext, active); idx >= 0 {
			m.PlaylistContextIndex = idx
			return
		}
	}
	if videoID := m.selectedVideoID(); videoID != "" {
		if idx := slices.IndexFunc(m.PlaybackContext, func(track *types.PlaylistTrackObject) bool {
			return trackVideoID(track) == videoID
		}); idx >= 0 {
			m.PlaylistContextIndex = idx
			return
		}
	}
	if pending != nil {
		if idx := slices.Index(m.PlaybackContext, pending); idx >= 0 {
			m.PlaylistContextIndex = idx
		}
	}
}

func (m *Model) computeShuffledWrapOrder() []*types.PlaylistTrackObject {
	shuffled := slices.Clone(m.PlaybackContext)
	m.shuffleSlice(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })

	finishedID := m.selectedVideoID()
	if finishedID != "" && trackVideoID(shuffled[0]) == finishedID {
		if idx := slices.IndexFunc(shuffled[1:], func(track *types.PlaylistTrackObject) bool {
			id := trackVideoID(track)
			return id != "" && id != finishedID
		}); idx >= 0 {
			shuffled[0], shuffled[idx+1] = shuffled[idx+1], shuffled[0]
		}
	}
	return shuffled
}

func (m *Model) reshufflePlaybackContextForWrap() {
	if len(m.PlaybackContext) <= 1 {
		return
	}
	if len(m.pendingWrapContext) == len(m.PlaybackContext) {
		m.PlaybackContext = m.pendingWrapContext
	} else {
		m.PlaybackContext = m.computeShuffledWrapOrder()
	}
	m.pendingWrapContext = nil
	m.PlaylistContextIndex = 0
}

func (m *Model) contextPreviewOrder() (order []*types.PlaylistTrackObject, startIdx int, ok bool) {
	limit := len(m.PlaybackContext)
	if limit == 0 {
		return nil, 0, false
	}
	startIdx = m.PlaylistContextIndex
	if startIdx >= 0 && startIdx < limit && m.PlaybackContext[startIdx] != nil && m.PlaybackContext[startIdx].Track != nil &&
		m.SelectedTrack != nil && m.SelectedTrack.Track != nil && m.SelectedTrack.Track.VideoId == m.PlaybackContext[startIdx].Track.VideoId {
		startIdx++
	}
	if startIdx >= limit && m.RepeatMode != RepeatAll {
		return nil, 0, false
	}
	if startIdx < 0 || startIdx >= limit {
		if startIdx >= limit && m.ShuffleEnabled && limit > 1 {
			if len(m.pendingWrapContext) != limit {
				m.pendingWrapContext = m.computeShuffledWrapOrder()
			}
			return m.pendingWrapContext, 0, true
		}
		return m.PlaybackContext, 0, true
	}
	return m.PlaybackContext, startIdx, true
}

func (m *Model) setLofiPlaybackContext(tracks []*types.PlaylistTrackObject, currentIndex int) {
	m.SetPlaybackContext(tracks, LofiStreamTitle, currentIndex)
	m.PlaybackContextKind = PlaybackContextLofi
}

func (m *Model) contextQueueItems() []list.Item {
	order, startIdx, ok := m.contextPreviewOrder()
	if !ok {
		return nil
	}

	title := "Next Up"
	if m.PlaybackContextName != "" {
		title = "Next from " + m.PlaybackContextName
	}
	items := []list.Item{types.HomePageSectionItem{SectionTitle: title}}
	for idx := startIdx; idx < len(order); idx++ {
		if order[idx] != nil {
			items = append(items, *order[idx])
		}
	}
	return items
}

func (m *Model) SyncQueueList() tea.Cmd {
	var items []list.Item
	if m.Queue != nil && m.Queue.Len() > 0 {
		userQueueTracks := m.Queue.AllTracks()
		items = append(items, types.HomePageSectionItem{SectionTitle: "Queue"})
		for _, t := range userQueueTracks {
			if t != nil {
				items = append(items, *t)
			}
		}
	}

	items = append(items, m.contextQueueItems()...)

	if len(items) == 0 && len(m.PlayHistory) > 0 {
		items = append(items, types.HomePageSectionItem{SectionTitle: "Recently Played"})
		for _, track := range slices.Backward(m.PlayHistory) {
			if track != nil {
				items = append(items, *track)
			}
		}
	}
	return wrapListCmd(listTargetQueue, m.QueueList.SetItems(items))
}

func RemoveListDefaults(listToRemoveDefaults *list.Model) {
	if listToRemoveDefaults != nil {
		listToRemoveDefaults.SetShowFilter(false)
		listToRemoveDefaults.SetShowPagination(false)
		listToRemoveDefaults.SetShowHelp(false)
		listToRemoveDefaults.SetShowStatusBar(false)
		listToRemoveDefaults.DisableQuitKeybindings()
		configureListFilter(listToRemoveDefaults)
	}
}

func removeListDefaults(listToRemoveDefaults *list.Model) {
	RemoveListDefaults(listToRemoveDefaults)
}

func (m *Model) IsPlaying() bool {
	if m == nil {
		return false
	}
	if m.PlayerProcess != nil && m.PlayerProcess.HasControls() {
		return m.PlayerProcess.IsPlaying()
	}
	return m.SelectedTrack != nil && m.playbackPending && !m.isPaused
}

func (m *Model) currentVolume() int {
	if m == nil || m.Volume == nil {
		return config.DefaultVolume
	}
	return config.ClampVolume(*m.Volume)
}

func (m *Model) effectiveVolumeFloat() float64 {
	if m != nil && m.IsMuted {
		return 0
	}
	return float64(m.currentVolume()) / float64(config.MaxVolume)
}
