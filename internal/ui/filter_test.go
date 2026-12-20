package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runCmdWithTimeout(cmd tea.Cmd) (tea.Msg, bool) {
	if cmd == nil {
		return nil, false
	}
	ch := make(chan tea.Msg, 1)
	go func() {
		ch <- cmd()
	}()
	select {
	case msg := <-ch:
		return msg, msg != nil
	case <-time.After(50 * time.Millisecond):
		return nil, false
	}
}

func execCmds(model Model, cmd tea.Cmd) (Model, []tea.Msg) {
	if cmd == nil {
		return model, nil
	}
	var seen []tea.Msg
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		msg, ok := runCmdWithTimeout(current)
		if !ok {
			continue
		}
		if batch, isBatch := msg.(tea.BatchMsg); isBatch {
			queue = append(queue, batch...)
			continue
		}
		seen = append(seen, msg)
		if _, isFilter := msg.(listFilterMsg); isFilter {
			updated, nextCmd := model.Update(msg)
			model = updated.(Model)
			if nextCmd != nil {
				queue = append(queue, nextCmd)
			}
		}
	}
	return model, seen
}

const (
	testArtistNujabes = "Nujabes"
	testSidebarTitle  = "yt-tracks"
)

func makeFilterTestModel() Model {
	model := newTestModel()
	RemoveListDefaults(&model.SelectedPlayListItems)
	RemoveListDefaults(&model.HomePageList)
	RemoveListDefaults(&model.SearchResult)
	RemoveListDefaults(&model.QueueList)
	RemoveListDefaults(&model.RelatedList)
	RemoveListDefaults(&model.SideBarList)
	model.SideBarList.SetFilteringEnabled(false)
	model.SideBarList.SetShowFilter(false)
	model.SideBarList.Title = testSidebarTitle
	model.QueueList.Title = "Queue"
	model.RelatedList.Title = "Related"
	model.RightColumnMode = RightColumnQueue
	model.UpdateListDimensions()
	return model
}

func makeTrack(videoID, title string, artistNames ...string) types.PlaylistTrackObject {
	artists := make([]*musicpb.Artist, 0, len(artistNames))
	for _, name := range artistNames {
		artists = append(artists, &musicpb.Artist{Name: name})
	}
	return types.PlaylistTrackObject{
		Track: &musicpb.Song{
			VideoId: videoID,
			Title:   title,
			Artists: artists,
		},
	}
}

func sendKey(model Model, keyStr string) (Model, tea.Cmd) {
	var msg tea.KeyMsg
	switch keyStr {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "ctrl+c":
		msg = tea.KeyMsg{Type: tea.KeyCtrlC}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(keyStr)}
	}
	updated, cmd := model.Update(msg)
	return updated.(Model), cmd
}

func typeAndDrain(model Model, text string) Model {
	for _, ch := range text {
		var cmd tea.Cmd
		model, cmd = sendKey(model, string(ch))
		model, _ = execCmds(model, cmd)
	}
	return model
}

func TestFilterValue_IncludesArtistsAndAuthors(t *testing.T) {
	track := makeTrack("v1", "Midnight City", "M83", "Guest Artist")
	assert.Equal(t, "Midnight City M83 Guest Artist", track.FilterValue())

	song := types.SongItem{Song: &musicpb.Song{Title: "Blue in Green", Artists: []*musicpb.Artist{{Name: "Miles Davis"}}}}
	assert.Equal(t, "Blue in Green Miles Davis", song.FilterValue())

	searchSong := types.SearchResultSongItem{SearchResultSong: &musicpb.SearchResultSong{Title: "Nuvole Bianche", Artists: []*musicpb.Artist{{Name: "Ludovico Einaudi"}}}}
	assert.Equal(t, "Nuvole Bianche Ludovico Einaudi", searchSong.FilterValue())

	homeItem := types.HomePageContentItem{ItemTitle: "Sunset", Artists: []*musicpb.Artist{{Name: testArtistNujabes}}}
	assert.Equal(t, "Sunset Nujabes", homeItem.FilterValue())

	homeFallback := types.HomePageContentItem{ItemTitle: "Chill Mix", Description: "Curated Beats"}
	assert.Equal(t, "Chill Mix Curated Beats", homeFallback.FilterValue())

	related := types.SongRelatedContentItem{SongRelatedContent: &musicpb.SongRelatedContent{Title: "Feather", Artists: []*musicpb.Artist{{Name: testArtistNujabes}}}}
	assert.Equal(t, "Feather Nujabes", related.FilterValue())

	playlist := types.PlaylistItem{Playlist: &musicpb.Playlist{Title: "Coding Flow", Author: "Alex"}}
	assert.Equal(t, "Coding Flow (playlist) Alex", playlist.FilterValue())

	searchPlaylist := types.SearchResultPlaylistItem{SearchResultPlaylist: &musicpb.SearchResultPlaylist{Title: "Lo-Fi", Author: "ChilledCow"}}
	assert.Equal(t, "Lo-Fi (playlist) ChilledCow", searchPlaylist.FilterValue())

	podcast := types.PodcastItem{Podcast: &musicpb.Podcast{Title: "Tech Talk", Author: "Jane"}}
	assert.Equal(t, "Tech Talk (podcast) Jane", podcast.FilterValue())

	searchPodcast := types.SearchResultPodcastItem{SearchResultPodcast: &musicpb.SearchResultPodcast{Title: "Go Time", Author: "Changelog"}}
	assert.Equal(t, "Go Time (podcast) Changelog", searchPodcast.FilterValue())

	episode := types.SearchResultEpisodeItem{SearchResultEpisode: &musicpb.SearchResultEpisode{Title: "Concurrency", PodcastName: "Go Time"}}
	assert.Equal(t, "Concurrency (episode) Go Time", episode.FilterValue())

	album := types.AlbumItem{Album: &musicpb.Album{Title: "Kind of Blue", Artists: []*musicpb.Artist{{Name: "Miles Davis"}}}}
	assert.Equal(t, "Kind of Blue (album) Miles Davis", album.FilterValue())

	searchAlbum := types.SearchResultAlbumItem{SearchResultAlbum: &musicpb.SearchResultAlbum{Title: "Discovery", Artists: []*musicpb.Artist{{Name: "Daft Punk"}}}}
	assert.Equal(t, "Discovery (album) Daft Punk", searchAlbum.FilterValue())
}

func TestFilter_SlashScopeAndSidebarDisabled(t *testing.T) {
	items := []list.Item{makeTrack("v1", "Alpha", "Artist One")}

	model := makeFilterTestModel()
	model.SideBarList.SetItems([]list.Item{types.SidebarItem{Name: TitleHome}})
	model.FocusedOn = SideView
	model, _ = sendKey(model, "/")
	assert.False(t, model.SideBarList.SettingFilter())

	cases := []struct {
		name  string
		setup func(target *Model)
		check func(target *Model) *list.Model
	}{
		{
			name: "SelectedPlayListItems",
			setup: func(target *Model) {
				target.FocusedOn = MainView
				target.MainViewMode = NormalMode
				target.SelectedPlayListItems.SetItems(items)
			},
			check: func(target *Model) *list.Model { return &target.SelectedPlayListItems },
		},
		{
			name: "HomePageList",
			setup: func(target *Model) {
				target.FocusedOn = MainView
				target.MainViewMode = HomePageMode
				target.HomePageList.SetItems(items)
			},
			check: func(target *Model) *list.Model { return &target.HomePageList },
		},
		{
			name: "SearchResult",
			setup: func(target *Model) {
				target.FocusedOn = MainView
				target.MainViewMode = SearchResultMode
				target.SearchResult.SetItems(items)
			},
			check: func(target *Model) *list.Model { return &target.SearchResult },
		},
		{
			name: "QueueList",
			setup: func(target *Model) {
				target.FocusedOn = QueueList
				target.RightColumnMode = RightColumnQueue
				target.QueueList.SetItems(items)
			},
			check: func(target *Model) *list.Model { return &target.QueueList },
		},
		{
			name: "RelatedList",
			setup: func(target *Model) {
				target.FocusedOn = QueueList
				target.RightColumnMode = RightColumnRelated
				target.RelatedList.SetItems(items)
			},
			check: func(target *Model) *list.Model { return &target.RelatedList },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caseModel := makeFilterTestModel()
			tc.setup(&caseModel)
			caseModel, _ = sendKey(caseModel, "/")
			assert.True(t, tc.check(&caseModel).SettingFilter())
		})
	}
}

func TestFilter_IsolatesHotkeysWhileTypingAndCtrlCQuits(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.SetItems([]list.Item{makeTrack("v1", "Track", "Artist")})

	model, _ = sendKey(model, "/")
	require.True(t, model.SelectedPlayListItems.SettingFilter())

	overlappingKeys := []string{"q", "a", "s", "r", "l", "m", "j", "k", " ", "?", "+", "-"}
	for _, keyStr := range overlappingKeys {
		var cmd tea.Cmd
		model, cmd = sendKey(model, keyStr)
		assert.False(t, model.ShuffleEnabled, "key %q should not toggle shuffle", keyStr)
		assert.Equal(t, RepeatOff, model.RepeatMode, "key %q should not cycle repeat", keyStr)
		assert.False(t, model.IsMuted, "key %q should not toggle mute", keyStr)
		assert.Equal(t, 0, model.Queue.Len(), "key %q should not queue track", keyStr)
		_, msgs := execCmds(model, cmd)
		for _, msg := range msgs {
			_, isQuit := msg.(tea.QuitMsg)
			assert.False(t, isQuit, "key %q should not quit while filtering", keyStr)
			openModal, isOpenModal := msg.(types.OpenModalMsg)
			assert.False(t, isOpenModal && openModal.ModalType == types.ModalTypeHelp, "key %q should not open help", keyStr)
		}
	}
	assert.Equal(t, "qasrlmjk ?+-", model.SelectedPlayListItems.FilterValue())

	_, quitCmd := sendKey(model, "ctrl+c")
	require.NotNil(t, quitCmd)
	_, isQuit := quitCmd().(tea.QuitMsg)
	assert.True(t, isQuit)
}

func TestFilter_MatchByTitleAndArtistAndPlayUsesGlobalIndex(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.Title = "Favorites"
	trackA := makeTrack("v1", "Alpha", "Miles")
	trackB := makeTrack("v2", "Beta", testArtistNujabes)
	trackC := makeTrack("v3", "Alpha", testArtistNujabes)
	model.SelectedPlayListItems.SetItems([]list.Item{trackA, trackB, trackC})

	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "nujabes")
	require.Len(t, model.SelectedPlayListItems.VisibleItems(), 2)

	model, _ = sendKey(model, "enter")
	assert.True(t, model.SelectedPlayListItems.IsFiltered())

	model, _ = sendKey(model, "j")
	assert.Equal(t, 2, model.SelectedPlayListItems.GlobalIndex())

	model, _ = sendKey(model, "enter")
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, "v3", model.SelectedTrack.Track.VideoId)
	assert.Equal(t, 2, model.PlaylistContextIndex)
	assert.Len(t, model.PlaybackContext, 3)

	// Clear and match by title.
	model, _ = sendKey(model, "esc")
	assert.False(t, model.SelectedPlayListItems.IsFiltered())
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "beta")
	require.Len(t, model.SelectedPlayListItems.VisibleItems(), 1)
	assert.Equal(t, 1, model.SelectedPlayListItems.GlobalIndex())
}

func TestFilter_QueueRemoveUsesGlobalIndex(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue
	track1 := makeTrack("q1", "First Song", "Alpha")
	track2 := makeTrack("q2", "Second Song", "Bravo")
	track3 := makeTrack("q3", "Third Song", "Charlie")
	model.Queue.AddTrack(&track1)
	model.Queue.AddTrack(&track2)
	model.Queue.AddTrack(&track3)
	model.SyncQueueList()

	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "bravo")
	require.Len(t, model.QueueList.VisibleItems(), 1)
	assert.Equal(t, 2, model.QueueList.GlobalIndex())

	model, _ = sendKey(model, "enter")
	require.True(t, model.QueueList.IsFiltered())

	model, cmd := sendKey(model, "r")
	model, _ = execCmds(model, cmd)

	remaining := model.Queue.AllTracks()
	require.Len(t, remaining, 2)
	assert.Equal(t, "q1", remaining[0].Track.VideoId)
	assert.Equal(t, "q3", remaining[1].Track.VideoId)
}

func TestFilter_EscapePrecedenceAndNoQuit(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = HomePageMode
	model.HomePageViewMode = HomePageContentView
	model.HomePageData = &musicpb.GetHomePageResponse{
		Sections: []*musicpb.HomePageSection{{Title: "Top Picks"}},
	}
	model.HomePageList.SetItems([]list.Item{
		types.HomePageContentItem{ItemTitle: "Daydream", Artists: []*musicpb.Artist{{Name: testArtistNujabes}}},
		types.HomePageContentItem{ItemTitle: "Nightfall", Artists: []*musicpb.Artist{{Name: "Miles"}}},
	})

	// Esc while Filtering cancels and restores all items.
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "night")
	require.Len(t, model.HomePageList.VisibleItems(), 1)
	model, cmd := sendKey(model, "esc")
	assert.Nil(t, cmd)
	assert.Equal(t, list.Unfiltered, model.HomePageList.FilterState())
	assert.Len(t, model.HomePageList.VisibleItems(), 2)
	assert.Equal(t, HomePageContentView, model.HomePageViewMode)

	// Esc while FilterApplied clears filter first, second Esc goes back to sections.
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "night")
	model, _ = sendKey(model, "enter")
	require.True(t, model.HomePageList.IsFiltered())

	model, cmd = sendKey(model, "esc")
	assert.Nil(t, cmd)
	assert.False(t, model.HomePageList.IsFiltered())
	assert.Equal(t, HomePageContentView, model.HomePageViewMode)

	model, cmd = sendKey(model, "esc")
	assert.Nil(t, cmd)
	assert.Equal(t, HomePageSectionView, model.HomePageViewMode)

	// Esc while Unfiltered never emits tea.Quit.
	model, cmd = sendKey(model, "esc")
	_, msgs := execCmds(model, cmd)
	for _, msg := range msgs {
		_, isQuit := msg.(tea.QuitMsg)
		assert.False(t, isQuit)
	}
}

func TestFilter_AsyncSetItemsIsolationAndResetOnNewPlaylist(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode

	track1 := makeTrack("p1", "Jazz Night", "Alpha")
	track2 := makeTrack("p2", "Rock Anthem", "Beta")
	model.SelectedPlayListItems.SetItems([]list.Item{track1, track2})
	model.SelectedPlayListItems.SetFilterText("jazz")
	require.Len(t, model.SelectedPlayListItems.VisibleItems(), 1)

	qTrack1 := makeTrack("q1", "Lo-Fi Rain", "Chill")
	qTrack2 := makeTrack("q2", "Metal Storm", "Loud")
	model.Queue.AddTrack(&qTrack1)
	model.Queue.AddTrack(&qTrack2)
	model.SyncQueueList()
	model.QueueList.SetFilterText("rain")

	// Updating QueueList while MainView is focused routes only to QueueList.
	qTrack3 := makeTrack("q3", "Rainy Afternoon", "Chill")
	model.Queue.AddTrack(&qTrack3)
	syncCmd := model.SyncQueueList()
	model, _ = execCmds(model, syncCmd)

	assert.Len(t, model.SelectedPlayListItems.VisibleItems(), 1)
	assert.Equal(t, "p1", model.SelectedPlayListItems.VisibleItems()[0].(types.PlaylistTrackObject).Track.VideoId)
	assert.Len(t, model.QueueList.VisibleItems(), 2)

	// Loading a new playlist (non-pagination) resets filter.
	newTrack := makeTrack("n1", "Completely Different", "Gamma")
	updated, plCmd := model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&newTrack}})
	model = updated.(Model)
	model, _ = execCmds(model, plCmd)
	assert.Equal(t, list.Unfiltered, model.SelectedPlayListItems.FilterState())
	assert.Len(t, model.SelectedPlayListItems.VisibleItems(), 1)
}

func TestFilter_LofiDirectoryReloadPreservesFilter(t *testing.T) {
	model := makeFilterTestModel()
	model, _ = model.openLofiStreamView()
	model.LofiDirectoryLoading = false

	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "chill")
	model, _ = sendKey(model, "enter")
	require.True(t, model.SelectedPlayListItems.IsFiltered())

	model, reloadCmd := model.handleLofiDirectoryLoaded(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{ID: "dir-chill", Name: "Directory Chill Radio", Description: "chill beats", URL: "https://example.com/chill"},
			{ID: "dir-synth", Name: "Synthwave FM", Description: "retro", URL: "https://example.com/synth"},
		},
	})
	model, _ = execCmds(model, reloadCmd)

	assert.True(t, model.SelectedPlayListItems.IsFiltered())
	assert.NotEmpty(t, model.SelectedPlayListItems.VisibleItems())
	foundDirChill := false
	for _, item := range model.SelectedPlayListItems.VisibleItems() {
		if stream, ok := item.(types.LofiStreamItem); ok && stream.ID == "dir-chill" {
			foundDirChill = true
		}
	}
	assert.True(t, foundDirChill)
}

func TestFilter_ViewBadgesEmptyStateControlsAndHelp(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.SetItems([]list.Item{makeTrack("v1", "Sunrise", "Alpha")})
	model.Queue.AddTrack(&types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "q1", Title: "Moonlight"}})
	model.SyncQueueList()

	// Empty state while typing a non-matching query.
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "zzzzz")
	assert.Contains(t, model.View(), "No matching items")
	controls := renderPlayerControls(&model)
	assert.Contains(t, controls, "apply")
	assert.Contains(t, controls, "cancel")

	// Badge on MainView when FilterApplied.
	model, _ = sendKey(model, "esc")
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "sun")
	model, _ = sendKey(model, "enter")
	assert.Contains(t, model.View(), `"sun"`)
	assert.Contains(t, renderPlayerControls(&model), "clear filter")

	// Badge on QueueList when FilterApplied.
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "moon")
	model, _ = sendKey(model, "enter")
	assert.Contains(t, model.View(), `"moon"`)
	assert.Contains(t, renderPlayerControls(&model), "clear filter")

	// Help modal documents /.
	helpText := strings.Join(helpModalBodyLines(), "\n")
	assert.Contains(t, helpText, "Filter current list")
	assert.Contains(t, helpText, "/")
}

func TestFilter_PreservesTitleSpacingAndNoPhantomBlankLine(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.SetShowTitle(false)
	model.SelectedPlayListItems.SetItems([]list.Item{makeTrack("v1", "Sunrise", "Alpha")})
	model.Queue.AddTrack(&types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "q1", Title: "Moonlight"}})
	model.SyncQueueList()

	// Default title bar bottom padding is preserved for titled panes.
	assert.Equal(t, 1, model.SideBarList.Styles.TitleBar.GetPaddingBottom())
	assert.Equal(t, 1, model.QueueList.Styles.TitleBar.GetPaddingBottom())
	assert.Equal(t, 1, model.RelatedList.Styles.TitleBar.GetPaddingBottom())

	// No phantom empty first line when Unfiltered.
	unfilteredLines := strings.Split(renderListView(model.SelectedPlayListItems), "\n")
	require.NotEmpty(t, unfilteredLines)
	assert.NotEmpty(t, strings.TrimSpace(unfilteredLines[0]))

	// Filter bar renders while SettingFilter() on titleless MainView list.
	model, _ = sendKey(model, "/")
	filteringMainView := renderListView(model.SelectedPlayListItems)
	assert.Contains(t, filteringMainView, "/ ")
	assert.Contains(t, filteringMainView, "Sunrise")

	// No phantom empty first line when FilterApplied.
	model = typeAndDrain(model, "sun")
	model, _ = sendKey(model, "enter")
	require.True(t, model.SelectedPlayListItems.IsFiltered())
	appliedLines := strings.Split(renderListView(model.SelectedPlayListItems), "\n")
	require.NotEmpty(t, appliedLines)
	assert.NotEmpty(t, strings.TrimSpace(appliedLines[0]))

	// Filter bar renders while SettingFilter() on titled QueueList.
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue
	model, _ = sendKey(model, "/")
	filteringQueueView := renderListView(model.QueueList)
	assert.Contains(t, filteringQueueView, "/ ")
	assert.Contains(t, filteringQueueView, "Moonlight")
}

func TestFilter_HidesItemHighlightWhileTyping(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.SetItems([]list.Item{
		makeTrack("v1", "Rainshadow", "Blue Wednesday"),
		makeTrack("v2", "Sunrise", "Alpha"),
	})
	delegate := CustomDelegate{Model: &model}

	assert.True(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))

	model, _ = sendKey(model, "/")
	require.True(t, model.SelectedPlayListItems.SettingFilter())
	assert.False(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))

	model = typeAndDrain(model, "rain")
	model, _ = sendKey(model, "enter")
	require.True(t, model.SelectedPlayListItems.IsFiltered())
	assert.True(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))

	model, _ = sendKey(model, "/")
	require.True(t, model.SelectedPlayListItems.SettingFilter())
	assert.False(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))

	model, _ = sendKey(model, "esc")
	require.Equal(t, list.Unfiltered, model.SelectedPlayListItems.FilterState())
	assert.True(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))
}

func TestFilter_EmptyInputExitsOnEnterUpDown(t *testing.T) {
	for _, exitKey := range []string{"enter", "up", "down"} {
		t.Run(exitKey, func(t *testing.T) {
			model := makeFilterTestModel()
			model.FocusedOn = MainView
			model.MainViewMode = NormalMode
			model.SelectedPlayListItems.SetItems([]list.Item{makeTrack("v1", "Rainshadow", "Alpha")})
			delegate := CustomDelegate{Model: &model}

			model, _ = sendKey(model, "/")
			require.True(t, model.SelectedPlayListItems.SettingFilter())
			assert.False(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))

			model, _ = sendKey(model, exitKey)
			assert.Equal(t, list.Unfiltered, model.SelectedPlayListItems.FilterState())
			assert.True(t, isItemSelected(delegate, model.SelectedPlayListItems, 0))
		})
	}
}

func TestFilter_RightColumnAndLoadingGuards(t *testing.T) {
	items := []list.Item{makeTrack("v1", "Sunrise", "Alpha")}

	// Empty RelatedList shown in View: `/` must NOT silently filter hidden QueueList.
	model := makeFilterTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnRelated
	model.QueueList.SetItems(items)
	model.RelatedList.SetItems(nil)
	model, _ = sendKey(model, "/")
	assert.False(t, model.QueueList.SettingFilter())
	assert.False(t, model.RelatedList.SettingFilter())

	// Default empty RightColumnMode shows QueueList in View: `/` must target QueueList, not hidden RelatedList.
	model2 := makeFilterTestModel()
	model2.FocusedOn = QueueList
	model2.RightColumnMode = ""
	model2.QueueList.SetItems(items)
	model2.RelatedList.SetItems(items)
	model2, _ = sendKey(model2, "/")
	assert.True(t, model2.QueueList.SettingFilter())
	assert.False(t, model2.RelatedList.SettingFilter())

	// While IsSearchLoading hides MainView list, `/` must NOT open an invisible filter.
	loadingModel := makeFilterTestModel()
	loadingModel.FocusedOn = MainView
	loadingModel.MainViewMode = NormalMode
	loadingModel.SelectedPlayListItems.SetItems(items)
	loadingModel.IsSearchLoading = true
	loadingModel, _ = sendKey(loadingModel, "/")
	assert.False(t, loadingModel.SelectedPlayListItems.SettingFilter())
}

func collectFilterMsgs(cmd tea.Cmd) []listFilterMsg {
	var collected []listFilterMsg
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		msg, ok := runCmdWithTimeout(current)
		if !ok {
			continue
		}
		if batch, isBatch := msg.(tea.BatchMsg); isBatch {
			queue = append(queue, batch...)
			continue
		}
		if filterMsg, isFilter := msg.(listFilterMsg); isFilter {
			collected = append(collected, filterMsg)
		}
	}
	return collected
}

func TestFilter_StaleFilterMatchesDiscardedAfterClear(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue
	trackAlpha := makeTrack("a1", "Alpha Track", "One")
	trackZulu := makeTrack("z1", "Zulu Track", "Two")
	trackZinc := makeTrack("z2", "Zinc Track", "Three")
	model.Queue.AddTrack(&trackAlpha)
	model.Queue.AddTrack(&trackZulu)
	model.Queue.AddTrack(&trackZinc)
	model.SyncQueueList()

	// Type /z, capture async listFilterMsg before applying it.
	model, _ = sendKey(model, "/")
	model, typeCmd := sendKey(model, "z")
	staleMsgs := collectFilterMsgs(typeCmd)
	require.NotEmpty(t, staleMsgs)

	// Cancel filter with Esc, select Alpha (row 1).
	model, _ = sendKey(model, "esc")
	require.Equal(t, list.Unfiltered, model.QueueList.FilterState())
	model, _ = sendKey(model, "down")
	require.Equal(t, 1, model.QueueList.GlobalIndex())

	// Deliver stale match result after filter was cleared.
	for _, stale := range staleMsgs {
		updated, _ := model.Update(stale)
		model = updated.(Model)
	}
	assert.Equal(t, 1, model.QueueList.GlobalIndex())

	// Remove must delete Alpha, not Zulu/Zinc.
	model, rmCmd := sendKey(model, "r")
	model, _ = execCmds(model, rmCmd)
	remaining := model.Queue.AllTracks()
	require.Len(t, remaining, 2)
	assert.Equal(t, "z1", remaining[0].Track.VideoId)
	assert.Equal(t, "z2", remaining[1].Track.VideoId)
}

func TestFilter_QueueRemoveContextTrackWithNonEmptyUserQueue(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue
	queued := makeTrack("uq1", "Queued Song", "One")
	ctxOne := makeTrack("c1", "Context Jazz One", "Miles")
	ctxTwo := makeTrack("c2", "Context Rock Two", "Led")
	model.Queue.AddTrack(&queued)
	model.SetPlaybackContext([]*types.PlaylistTrackObject{&ctxOne, &ctxTwo}, "Mix", 0)
	model.SyncQueueList()

	// Filter to a context track while user queue is non-empty.
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "jazz")
	model, _ = sendKey(model, "enter")
	require.True(t, model.QueueList.IsFiltered())
	require.Len(t, model.QueueList.VisibleItems(), 1)

	// Single press of r must remove the context track and keep the user queue intact.
	model, rmCmd := sendKey(model, "r")
	model, _ = execCmds(model, rmCmd)
	require.Equal(t, 1, model.Queue.Len())
	assert.Equal(t, "uq1", model.Queue.AllTracks()[0].Track.VideoId)
	require.Len(t, model.PlaybackContext, 1)
	assert.Equal(t, "c2", model.PlaybackContext[0].Track.VideoId)
}

func TestFilter_RefreshRecalculatesPaginationAndRestoresLofiSelection(t *testing.T) {
	// Async SyncQueueList refresh recalculates pagination when FilterApplied.
	queueModel := makeFilterTestModel()
	queueModel.FocusedOn = QueueList
	queueModel.RightColumnMode = RightColumnQueue
	queueModel.QueueList.SetSize(30, 5)
	for _, id := range []string{"q1", "q2"} {
		track := makeTrack(id, "Match "+id, "Artist")
		queueModel.Queue.AddTrack(&track)
	}
	queueModel.SyncQueueList()
	queueModel.QueueList.SetFilterText("match")
	require.Equal(t, 1, queueModel.QueueList.Paginator.TotalPages)

	for _, id := range []string{"q3", "q4", "q5", "q6"} {
		track := makeTrack(id, "Match "+id, "Artist")
		queueModel.Queue.AddTrack(&track)
	}
	syncCmd := queueModel.SyncQueueList()
	queueModel, _ = execCmds(queueModel, syncCmd)
	assert.Greater(t, queueModel.QueueList.Paginator.TotalPages, 1)

	// Lofi directory reload with FilterApplied recalculates pagination and restores selected ID.
	lofiModel := makeFilterTestModel()
	lofiModel, _ = lofiModel.openLofiStreamView()
	lofiModel.LofiDirectoryLoading = false
	lofiModel.SelectedPlayListItems.SetSize(40, 2)

	lofiModel, _ = sendKey(lofiModel, "/")
	lofiModel = typeAndDrain(lofiModel, "chill")
	lofiModel, _ = sendKey(lofiModel, "enter")
	require.True(t, lofiModel.SelectedPlayListItems.IsFiltered())
	require.GreaterOrEqual(t, len(lofiModel.SelectedPlayListItems.VisibleItems()), 2)

	// Move to second matching station and record its ID.
	lofiModel, _ = sendKey(lofiModel, "down")
	selectedBefore, isLofiBefore := lofiModel.SelectedPlayListItems.SelectedItem().(types.LofiStreamItem)
	require.True(t, isLofiBefore)

	// Reload directory with higher-voted stations inserted ahead of existing matches.
	lofiModel, reloadCmd := lofiModel.handleLofiDirectoryLoaded(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{ID: "top-chill-1", Name: "Top Chill 1", Description: "chill beats", URL: "https://example.com/1", Votes: 500},
			{ID: "top-chill-2", Name: "Top Chill 2", Description: "chill vibes", URL: "https://example.com/2", Votes: 400},
			{ID: "top-chill-3", Name: "Top Chill 3", Description: "chill lofi", URL: "https://example.com/3", Votes: 300},
		},
	})
	lofiModel, _ = execCmds(lofiModel, reloadCmd)

	assert.True(t, lofiModel.SelectedPlayListItems.IsFiltered())
	assert.Greater(t, lofiModel.SelectedPlayListItems.Paginator.TotalPages, 1)
	selectedAfter, ok := lofiModel.SelectedPlayListItems.SelectedItem().(types.LofiStreamItem)
	require.True(t, ok)
	assert.Equal(t, selectedBefore.ID, selectedAfter.ID)
}
