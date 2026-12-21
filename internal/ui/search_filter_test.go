package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testSearchQuery      = "daft punk"
	testSearchSongID     = "s-1"
	testSearchAlbum      = "Discovery"
	testSearchAlbumID    = "al-1"
	testSearchTrackTitle = "Track"
)

func makeSearchFilterTestModel(client *stubMusicClient) Model {
	model := makeFilterTestModel()
	model.YtMusicClient = client
	model.Width = 120
	model.Height = 36
	model.UpdateListDimensions()
	return model
}

func runSearchCmd(t *testing.T, model Model, cmd tea.Cmd) Model {
	t.Helper()
	require.NotNil(t, cmd)
	msg := cmd()
	require.NotNil(t, msg)
	_, isLoading := msg.(types.SearchingMsg)
	require.False(t, isLoading, "executeSearch must set IsSearchLoading synchronously instead of returning SearchingMsg")
	updated, _ := model.Update(msg)
	return updated.(Model)
}

func findTabCoords(t *testing.T, renderedView, label string) (coordX, coordY int) {
	t.Helper()
	plain := ansi.Strip(renderedView)
	for rowIdx, line := range strings.Split(plain, "\n") {
		// Skip outer border (0) and search bar (1..2) so an active [Filter] chip isn't matched.
		if rowIdx < 3 {
			continue
		}
		if before, _, found := strings.Cut(line, label); found {
			return len([]rune(before)), rowIdx
		}
	}
	t.Fatalf("tab label %q not found in view:\n%s", label, plain)
	return -1, -1
}

func TestSearchFilter_KeysAndDigitJumps(t *testing.T) {
	client := &stubMusicClient{
		searchByFilter: map[string]*musicpb.GetSearchResultsResponse{
			"":          {Songs: []*musicpb.SearchResultSong{{VideoId: "all-1", Title: "All Song"}}},
			"songs":     {Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: "Only Song"}}},
			"albums":    {Albums: []*musicpb.SearchResultAlbum{{BrowseId: testSearchAlbumID, Title: testSearchAlbum}}},
			"artists":   {Artists: []*musicpb.SearchResultArtist{{BrowseId: "ar-1", Name: "Daft Punk"}}},
			"playlists": {Playlists: []*musicpb.SearchResultPlaylist{{BrowseId: "pl-1", Title: "Electro"}}},
			"podcasts":  {Podcasts: []*musicpb.SearchResultPodcast{{BrowseId: "pod-1", Title: "Synth Pod"}}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)

	model, cmd := model.handleSearchBarEnter()
	assert.True(t, model.IsSearchLoading)
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 1, client.searchCalls)
	assert.Equal(t, testSearchQuery, client.lastSearchQuery)
	assert.Equal(t, "", client.lastSearchFilter)

	// f cycles forward: All -> Songs -> Albums
	model, cmd = sendKey(model, "f")
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.Equal(t, "songs", client.lastSearchFilter)

	model, cmd = sendKey(model, "f")
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)
	assert.Equal(t, "albums", client.lastSearchFilter)

	// F cycles backward: Albums -> Songs (cached)
	callsBefore := client.searchCalls
	model, cmd = sendKey(model, "F")
	assert.Nil(t, cmd)
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.Equal(t, callsBefore, client.searchCalls)

	// Digits 1-6 jump directly to each tab.
	expected := []struct {
		key    string
		filter SearchFilter
	}{
		{"4", SearchFilterArtists},
		{"5", SearchFilterPlaylists},
		{"6", SearchFilterPodcasts},
		{"1", SearchFilterAll},
		{"3", SearchFilterAlbums},
		{"2", SearchFilterSongs},
	}
	for _, testCase := range expected {
		model, cmd = sendKey(model, testCase.key)
		if cmd != nil {
			model = runSearchCmd(t, model, cmd)
			assert.Equal(t, string(testCase.filter), client.lastSearchFilter)
		}
		assert.Equal(t, testCase.filter, model.SearchFilter)
	}

	// ctrl+f cycles from SearchResultMode (Songs -> Albums cached).
	callsBefore = client.searchCalls
	model, cmd = sendKey(model, "ctrl+f")
	assert.Nil(t, cmd)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)
	assert.Equal(t, callsBefore, client.searchCalls)
}

func TestSearchFilter_CacheAndNewQueryKeepsActiveFilter(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: "Track 1"}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)

	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 1, client.searchCalls)

	// Switch to Songs (1 new RPC).
	model, cmd = sendKey(model, "2")
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 2, client.searchCalls)
	assert.Equal(t, "songs", client.lastSearchFilter)

	// Switch back to All (cache hit, 0 new RPCs).
	model, cmd = sendKey(model, "1")
	assert.Nil(t, cmd)
	assert.Equal(t, 2, client.searchCalls)

	// Switch to Songs again (cache hit, 0 new RPCs).
	model, cmd = sendKey(model, "2")
	assert.Nil(t, cmd)
	assert.Equal(t, 2, client.searchCalls)

	// Submit a brand new query: cache clears and active Songs tab is kept.
	model.FocusedOn = SearchBar
	model.Search.SetValue("justice")
	model, cmd = model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 3, client.searchCalls)
	assert.Equal(t, "justice", client.lastSearchQuery)
	assert.Equal(t, "songs", client.lastSearchFilter)
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
}

func TestSearchFilter_CtrlFInSearchBarDefersRPCAndKeepsFocus(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: "Track 1"}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 1, client.searchCalls)

	// Focus SearchBar and press ctrl+f: updates filter & chip without blurring or firing RPC.
	model.FocusedOn = SearchBar
	model.Search.Focus()
	model, cmd = sendKey(model, "ctrl+f")
	assert.Nil(t, cmd)
	assert.Equal(t, SearchBar, model.FocusedOn)
	assert.True(t, model.Search.Focused())
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.Equal(t, 1, client.searchCalls)
	assert.Equal(t, testSearchQuery, model.Search.Value())
	assert.Contains(t, ansi.Strip(renderSearchBar(&model, 60)), "[Songs]")

	// Pressing Enter searches with the new filter even though query text is unchanged.
	model, cmd = model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 2, client.searchCalls)
	assert.Equal(t, testSearchQuery, client.lastSearchQuery)
	assert.Equal(t, "songs", client.lastSearchFilter)
	assert.Equal(t, MainView, model.FocusedOn)
}

func TestSearchFilter_QuickFilterIsolationAndReset(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{
				{VideoId: testSearchSongID, Title: "One More Time"},
				{VideoId: "s-2", Title: "Harder Better"},
			},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)

	// Typing 'f' and '2' while in / filter types into the filter input instead of switching tabs.
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "f2")
	assert.Equal(t, SearchFilterAll, model.SearchFilter)
	assert.Equal(t, "f2", model.SearchResult.FilterValue())
	assert.Equal(t, 1, client.searchCalls)

	// Apply filter, then switch tabs: new tab results have no leftover / filter.
	model, _ = sendKey(model, "enter")
	model, cmd = sendKey(model, "2")
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.False(t, model.SearchResult.IsFiltered())
}

func TestSearchFilter_StaleGenerationDroppedAndSyncLoading(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: "New"}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.FocusedOn = SearchBar
	model.Search.Focus()
	model.Search.SetValue(testSearchQuery)

	model, firstCmd := model.handleSearchBarEnter()
	assert.True(t, model.IsSearchLoading)
	assert.Equal(t, MainView, model.FocusedOn)
	assert.False(t, model.Search.Focused())
	staleGen := model.navigationGen

	// Switch to Songs via ctrl+f before first search completes.
	model, secondCmd := sendKey(model, "ctrl+f")
	assert.True(t, model.IsSearchLoading)
	assert.NotEqual(t, staleGen, model.navigationGen)
	assert.Nil(t, firstCmd())
	assert.Equal(t, 0, client.searchCalls)

	// Late SearchResultMsg from stale generation must be dropped.
	updated, cmd := model.Update(types.SearchResultMsg{
		Generation: staleGen,
		Query:      testSearchQuery,
		Filter:     SearchFilterAll,
		Result:     &types.SearchResponse{Items: nil},
	})
	afterStale := updated.(Model)
	assert.Nil(t, cmd)
	assert.True(t, afterStale.IsSearchLoading)

	// Current generation completes cleanly.
	afterFresh := runSearchCmd(t, afterStale, secondCmd)
	assert.False(t, afterFresh.IsSearchLoading)
	assert.Equal(t, SearchFilterSongs, afterFresh.SearchFilter)
}

func TestSearchFilter_MouseClickFromSearchBarAndModalBlocking(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Albums: []*musicpb.SearchResultAlbum{{BrowseId: testSearchAlbumID, Title: testSearchAlbum}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 1, client.searchCalls)

	// Clicking a tab while FocusedOn == SearchBar runs executeSearch immediately and blurs.
	model.FocusedOn = SearchBar
	model.Search.Focus()
	albumsX, albumsY := findTabCoords(t, model.View(), "Albums")
	updated, clickCmd := model.Update(tea.MouseMsg{
		X:      albumsX,
		Y:      albumsY,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	model = runSearchCmd(t, updated.(Model), clickCmd)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)
	assert.Equal(t, MainView, model.FocusedOn)
	assert.False(t, model.Search.Focused())
	assert.Equal(t, 2, client.searchCalls)

	// Clicking a tab while a modal is open (Manager.State == Foreground) must be blocked.
	manager := Manager{
		State:      Foreground,
		Foreground: NewForegroundModel(),
		Background: model,
	}
	podcastsX, podcastsY := findTabCoords(t, model.View(), "Podcasts")
	nextMgr, _ := manager.Update(tea.MouseMsg{
		X:      podcastsX,
		Y:      podcastsY,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	bgAfter := nextMgr.(Manager).Background.(Model)
	assert.Equal(t, SearchFilterAlbums, bgAfter.SearchFilter)
	assert.Equal(t, 2, client.searchCalls)
}

func TestSearchFilter_EscapeRestoresPillAndErrorAllowsRetry(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, SearchFilterAll, model.SearchFilter)

	// ctrl+f then Esc in SearchBar restores pill back to searchResultFilter.
	model.FocusedOn = SearchBar
	model.Search.Focus()
	model, _ = sendKey(model, "ctrl+f")
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	model, _ = sendKey(model, "esc")
	assert.Equal(t, SearchFilterAll, model.SearchFilter)
	assert.Equal(t, SideView, model.FocusedOn)

	// RPC error on Albums reverts active pill to All and allows retry.
	model.FocusedOn = MainView
	client.searchErr = errors.New("backend down")
	model, errCmd := sendKey(model, "3")
	model = runSearchCmd(t, model, errCmd)
	assert.Equal(t, SearchFilterAll, model.SearchFilter)
	assert.Len(t, model.SearchResult.Items(), 1)
	callsAfterErr := client.searchCalls

	client.searchErr = nil
	model, retryCmd := sendKey(model, "3")
	model = runSearchCmd(t, model, retryCmd)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)
	assert.Equal(t, callsAfterErr+1, client.searchCalls)
}

func TestSearchFilter_CtrlFIgnoredOutsideSearchPanesAndEagerReset(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)

	// ctrl+f in SideView, QueueList, or Player must not switch tabs or steal focus.
	for _, pane := range []FocusedOn{SideView, QueueList, Player} {
		model.FocusedOn = pane
		model, ignoredCmd := sendKey(model, "ctrl+f")
		assert.Nil(t, ignoredCmd)
		assert.Equal(t, pane, model.FocusedOn)
		assert.Equal(t, SearchFilterAll, model.SearchFilter)
		assert.Equal(t, 1, client.searchCalls)
	}

	// Eager ResetFilter on async tab switch (before RPC completes).
	model.FocusedOn = MainView
	model.SearchResult.SetFilterText("Track")
	require.True(t, model.SearchResult.IsFiltered())
	model, loadingCmd := sendKey(model, "2")
	assert.True(t, model.IsSearchLoading)
	assert.False(t, model.SearchResult.IsFiltered())
	model = runSearchCmd(t, model, loadingCmd)

	// Eager ResetFilter on Fast-path 2 (pre-populated SearchResult without cache).
	model.searchCache = nil
	model.SearchResult.SetFilterText("Track")
	require.True(t, model.SearchResult.IsFiltered())
	model, fastCmd := model.executeSearch(testSearchQuery, SearchFilterSongs)
	assert.Nil(t, fastCmd)
	assert.False(t, model.SearchResult.IsFiltered())
}

func TestSearchFilter_BackNavigationPreservesFilter(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Albums: []*musicpb.SearchResultAlbum{{BrowseId: testSearchAlbumID, Title: testSearchAlbum}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	model, cmd = sendKey(model, "3")
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)

	// Drill into album detail view and navigate back with Backspace.
	model, _ = model.navigateToDetailView(testSearchAlbum, func(_ context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{}}
	})
	model, _ = sendKey(model, "backspace")
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	assert.Equal(t, testSearchQuery, model.SearchQuery)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)
	assert.Equal(t, SearchFilterAlbums, model.searchResultFilter)
}

func TestSearchFilter_MouseClickActivatesTab(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)

	view := model.View()
	for _, target := range []struct {
		label  string
		filter SearchFilter
	}{
		{"Albums", SearchFilterAlbums},
		{"Podcasts", SearchFilterPodcasts},
	} {
		coordX, coordY := findTabCoords(t, view, target.label)
		updated, clickCmd := model.Update(tea.MouseMsg{
			X:      coordX,
			Y:      coordY,
			Action: tea.MouseActionPress,
			Button: tea.MouseButtonLeft,
		})
		model = runSearchCmd(t, updated.(Model), clickCmd)
		assert.Equal(t, target.filter, model.SearchFilter)
		assert.Equal(t, string(target.filter), client.lastSearchFilter)
		view = model.View()
	}
}

func TestSearchFilter_NarrowWrappedSearchBarMouseClick(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Albums: []*musicpb.SearchResultAlbum{{BrowseId: testSearchAlbumID, Title: testSearchAlbum}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Width = 70
	model.UpdateListDimensions()
	model.MainViewMode = SearchResultMode
	model.FocusedOn = MainView
	model.SearchQuery = testSearchQuery
	model.Search.SetValue("")
	model.Search.Blur()
	model.SearchFilter = SearchFilterAll

	view := model.View()
	albumsX, albumsY := findTabCoords(t, view, "Albums")
	assert.Greater(t, albumsY, 3, "expected wrapped placeholder to push tab row past y=3")

	updated, clickCmd := model.Update(tea.MouseMsg{
		X:      albumsX,
		Y:      albumsY,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	model = runSearchCmd(t, updated.(Model), clickCmd)
	assert.Equal(t, SearchFilterAlbums, model.SearchFilter)
	assert.Equal(t, "albums", client.lastSearchFilter)
}

func TestSearchFilter_NewQueryLoadingDoesNotReuseOldQueryItems(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, 1, client.searchCalls)
	assert.Equal(t, testSearchQuery, model.searchResultQuery)

	// Submit new query B with Songs filter, leaving query A's items in SearchResult while loading.
	model.Search.SetValue("justice")
	model.SearchFilter = SearchFilterSongs
	model, bSongsCmd := model.handleSearchBarEnter()
	assert.True(t, model.IsSearchLoading)
	assert.Equal(t, "justice", model.SearchQuery)
	assert.Equal(t, testSearchQuery, model.searchResultQuery)

	// Switching to All before B completes must NOT reuse A's All items.
	model, bAllCmd := sendKey(model, "1")
	require.NotNil(t, bAllCmd)
	assert.Nil(t, bSongsCmd())
	model = runSearchCmd(t, model, bAllCmd)
	assert.Equal(t, 2, client.searchCalls)
	assert.Equal(t, "justice", client.lastSearchQuery)
	assert.Equal(t, "", client.lastSearchFilter)
	assert.Equal(t, "justice", model.searchResultQuery)
}

func TestSearchFilter_NavHistorySavesCommittedFilterNotDraft(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, cmd := model.handleSearchBarEnter()
	model = runSearchCmd(t, model, cmd)
	assert.Equal(t, SearchFilterAll, model.searchResultFilter)

	// Create unsubmitted Songs draft in SearchBar and return focus to MainView via Tab twice.
	model, _ = sendKey(model, "ctrl+k")
	model, _ = sendKey(model, "ctrl+f")
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.Equal(t, SearchFilterAll, model.searchResultFilter)
	model.FocusedOn = MainView

	// Drill into album and navigate back: restored filter must be committed All, not draft Songs.
	model, _ = model.navigateToDetailView(testSearchAlbum, func(_ context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{}}
	})
	model, _ = sendKey(model, "backspace")
	assert.Equal(t, SearchFilterAll, model.SearchFilter)
	assert.Equal(t, SearchFilterAll, model.searchResultFilter)
	assert.Equal(t, testSearchQuery, model.searchResultQuery)

	callsBefore := client.searchCalls
	model, songsCmd := sendKey(model, "2")
	model = runSearchCmd(t, model, songsCmd)
	assert.Equal(t, callsBefore+1, client.searchCalls)
	assert.Equal(t, "songs", client.lastSearchFilter)
}

func TestSearchFilter_ClickDraftedTabWhileOtherFilterLoads(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, allCmd := model.handleSearchBarEnter()
	assert.True(t, model.IsSearchLoading)
	assert.Equal(t, SearchFilterAll, model.pendingSearchFilter)

	// Focus SearchBar and draft Songs while All is still in flight.
	model, _ = sendKey(model, "ctrl+k")
	model, _ = sendKey(model, "ctrl+f")
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.Equal(t, SearchFilterAll, model.pendingSearchFilter)

	// Clicking Songs must cancel the pending All RPC and start a Songs RPC.
	songsX, songsY := findTabCoords(t, model.View(), "Songs")
	updated, songsCmd := model.Update(tea.MouseMsg{
		X:      songsX,
		Y:      songsY,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	model = updated.(Model)
	require.NotNil(t, songsCmd)
	assert.Nil(t, allCmd())
	assert.Equal(t, SearchFilterSongs, model.pendingSearchFilter)
	model = runSearchCmd(t, model, songsCmd)
	assert.Equal(t, 1, client.searchCalls)
	assert.Equal(t, "songs", client.lastSearchFilter)
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
}

func TestSearchFilter_CompletionSyncsActiveTabFromAcceptedResponse(t *testing.T) {
	client := &stubMusicClient{
		searchResp: &musicpb.GetSearchResultsResponse{
			Songs: []*musicpb.SearchResultSong{{VideoId: testSearchSongID, Title: testSearchTrackTitle}},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.Search.SetValue(testSearchQuery)
	model, allCmd := model.handleSearchBarEnter()
	assert.True(t, model.IsSearchLoading)

	// Draft Songs in SearchBar while All is still loading (same navigationGen).
	model, _ = sendKey(model, "ctrl+k")
	model, _ = sendKey(model, "ctrl+f")
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)

	// Accepted All response returns focus to MainView and syncs SearchFilter back to All.
	model = runSearchCmd(t, model, allCmd)
	assert.Equal(t, MainView, model.FocusedOn)
	assert.Equal(t, SearchFilterAll, model.SearchFilter)
	assert.Equal(t, SearchFilterAll, model.searchResultFilter)
}

func TestSearchFilter_NarrowHeaderStaysSingleLineAndShowsActiveTab(t *testing.T) {
	model := makeSearchFilterTestModel(&stubMusicClient{})
	model.MainViewMode = SearchResultMode
	model.SearchFilter = SearchFilterPodcasts
	items := make([]list.Item, 0, 20)
	for idx := range 20 {
		items = append(items, makeTrack(fmt.Sprintf("id-%d", idx), fmt.Sprintf("Track %d", idx), "Artist"))
	}
	model.SearchResult.SetItems(items)

	for _, width := range []int{24, 34, 48} {
		t.Run(fmt.Sprintf("width_%d", width), func(t *testing.T) {
			header := renderSearchFilterHeader(&model, width)
			plain := ansi.Strip(header)
			assert.NotContains(t, plain, "\n")
			assert.LessOrEqual(t, len([]rune(plain)), width)
			assert.Contains(t, plain, "Podcasts")
		})
	}

	// With an active / filter badge sharing the header row.
	model.SearchResult.SetFilterText("Track 1")
	header := renderSearchFilterHeader(&model, 48)
	plain := ansi.Strip(header)
	assert.NotContains(t, plain, "\n")
	assert.Contains(t, plain, "Podcasts")
	assert.Contains(t, plain, "Track 1")
}

func TestSearchFilter_EmptyStateAndDocsHints(t *testing.T) {
	model := makeSearchFilterTestModel(&stubMusicClient{})
	model.MainViewMode = SearchResultMode
	model.FocusedOn = MainView
	model.SearchQuery = "nonexistent"
	model.SearchFilter = SearchFilterSongs

	plainView := ansi.Strip(model.View())
	assert.Contains(t, plainView, `No songs found for "nonexistent"`)

	assert.Contains(t, ansi.Strip(renderPlayerControls(&model)), "f/1-6")
	model.FocusedOn = SearchBar
	assert.Contains(t, ansi.Strip(renderPlayerControls(&model)), "ctrl+f")

	helpText := strings.Join(helpModalBodyLines(), "\n")
	assert.Contains(t, helpText, "f / F / 1-6")
	assert.Contains(t, helpText, "Ctrl+f")
}
