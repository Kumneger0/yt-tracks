package ui

import (
	"context"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sendBackspace(model Model) Model {
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	return updated.(Model)
}

const (
	testNavFirstSection  = "Section One"
	testNavSecondSection = "Section Two"
)

func TestNav_SearchToDetailAndBackRestoresState(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = SearchResultMode
	model.SearchResult.SetItems([]list.Item{
		types.SearchResultAlbumItem{SearchResultAlbum: &musicpb.SearchResultAlbum{BrowseId: "MPRE1", Title: "Blue Album", Artists: []*musicpb.Artist{{Name: "Coltrane"}}}},
		types.SearchResultAlbumItem{SearchResultAlbum: &musicpb.SearchResultAlbum{BrowseId: "MPRE2", Title: "Giant Steps", Artists: []*musicpb.Artist{{Name: "Coltrane"}}}},
		types.SearchResultAlbumItem{SearchResultAlbum: &musicpb.SearchResultAlbum{BrowseId: "MPRE3", Title: "Rock Classic", Artists: []*musicpb.Artist{{Name: "Led"}}}},
	})
	model.SearchResult.SetFilterText("coltrane")
	model.SearchResult.Select(1)
	require.Equal(t, 1, model.SearchResult.Index())

	// Open selected album (Giant Steps).
	model, _ = model.navigateToDetailView("Giant Steps", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{}}
	})
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, []types.Breadcrumb{{Name: "Search"}, {Name: "Giant Steps"}}, model.BreadcrumbItems)

	// Simulate tracks loaded.
	track := makeTrack("t1", "Naima", "Coltrane")
	updated, _ := model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track}})
	model = updated.(Model)
	require.False(t, model.IsSearchLoading)

	// Backspace returns to SearchResultMode with items, filter, and cursor preserved.
	model = sendBackspace(model)
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	assert.Equal(t, MainView, model.FocusedOn)
	assert.Len(t, model.SearchResult.Items(), 3)
	assert.True(t, model.SearchResult.IsFiltered())
	assert.Equal(t, "coltrane", model.SearchResult.FilterValue())
	assert.Equal(t, 1, model.SearchResult.Index())
	selected, ok := model.SearchResult.SelectedItem().(types.SearchResultAlbumItem)
	require.True(t, ok)
	assert.Equal(t, "MPRE2", selected.BrowseId)
}

func TestNav_LibraryToPlaylistAndBackPreservesFilterAndCursor(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.Title = TitleLibrary
	model.BreadcrumbItems = []types.Breadcrumb{{Name: TitleLibrary, Icon: BookmarkIcon}}
	model.SelectedPlayListItems.SetItems([]list.Item{
		types.PlaylistItem{Playlist: &musicpb.Playlist{PlaylistId: "PL-CHILL-1", Title: "Chill Mix 1"}},
		types.PlaylistItem{Playlist: &musicpb.Playlist{PlaylistId: "PL-ROCK", Title: "Rock Mix"}},
		types.PlaylistItem{Playlist: &musicpb.Playlist{PlaylistId: "PL-CHILL-2", Title: "Chill Mix 2"}},
	})
	model.SelectedPlayListItems.SetFilterText("chill")
	model.SelectedPlayListItems.Select(1)

	model, _ = model.navigateToDetailView("Chill Mix 2", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	track := makeTrack("t1", "Track One", "Artist")
	updated, _ := model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track}})
	model = updated.(Model)
	assert.Equal(t, []types.Breadcrumb{{Name: TitleLibrary, Icon: BookmarkIcon}, {Name: "Chill Mix 2"}}, model.BreadcrumbItems)

	model = sendBackspace(model)
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, TitleLibrary, model.SelectedPlayListItems.Title)
	assert.Equal(t, []types.Breadcrumb{{Name: TitleLibrary, Icon: BookmarkIcon}}, model.BreadcrumbItems)
	assert.True(t, model.SelectedPlayListItems.IsFiltered())
	assert.Equal(t, "chill", model.SelectedPlayListItems.FilterValue())
	assert.Equal(t, 1, model.SelectedPlayListItems.Index())
	selected, ok := model.SelectedPlayListItems.SelectedItem().(types.PlaylistItem)
	require.True(t, ok)
	assert.Equal(t, "PL-CHILL-2", selected.PlaylistId)
}

func TestNav_MultiLevelHomeDrillDownAndBack(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = HomePageMode
	model.HomePageViewMode = HomePageSectionView
	model.BreadcrumbItems = []types.Breadcrumb{{Name: TitleHome, Icon: HomeIcon}}
	model.HomePageData = &musicpb.GetHomePageResponse{
		Sections: []*musicpb.HomePageSection{
			{Title: testNavFirstSection},
			{
				Title: testNavSecondSection,
				Contents: []*musicpb.HomePageContent{
					{Title: "Item A", PlaylistId: "PLA"},
					{Title: "Item B", PlaylistId: "PLB"},
				},
			},
		},
	}
	model.HomePageList.SetItems([]list.Item{
		types.HomePageSectionItem{SectionTitle: testNavFirstSection, Index: 0},
		types.HomePageSectionItem{SectionTitle: testNavSecondSection, Index: 1},
	})
	model.HomePageList.Select(1)

	// Open second section.
	model, sectionCmd := sendKey(model, "enter")
	require.NotNil(t, sectionCmd)
	updated, _ := model.Update(sectionCmd())
	model = updated.(Model)
	require.Equal(t, HomePageContentView, model.HomePageViewMode)
	model.HomePageList.Select(1)

	// Open Item B playlist.
	model, _ = model.navigateToDetailView("Item B", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	track := makeTrack("t1", "Song B", "Artist")
	updated, _ = model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track}})
	model = updated.(Model)

	// Backspace returns to Home Content at Item B.
	model = sendBackspace(model)
	assert.Equal(t, HomePageMode, model.MainViewMode)
	assert.Equal(t, HomePageContentView, model.HomePageViewMode)
	assert.Equal(t, 1, model.HomePageList.Index())
	assert.Equal(t, []types.Breadcrumb{{Name: TitleHome, Icon: HomeIcon}, {Name: testNavSecondSection}}, model.BreadcrumbItems)

	// Esc returns to Home Sections at Second Section.
	model, _ = sendKey(model, "esc")
	assert.Equal(t, HomePageMode, model.MainViewMode)
	assert.Equal(t, HomePageSectionView, model.HomePageViewMode)
	assert.Equal(t, 1, model.HomePageList.Index())
	assert.Equal(t, []types.Breadcrumb{{Name: TitleHome, Icon: HomeIcon}}, model.BreadcrumbItems)
}

func TestNav_RelatedColumnOpensDetailAndBackspaceRestoresMainView(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnRelated
	model.MainViewMode = SearchResultMode
	model.SearchResult.SetItems([]list.Item{
		types.SearchResultSongItem{SearchResultSong: &musicpb.SearchResultSong{VideoId: "s1", Title: "Original Song"}},
	})
	model.RelatedList.SetItems([]list.Item{
		types.SongRelatedContentItem{SongRelatedContent: &musicpb.SongRelatedContent{BrowseId: "UC123", Title: "Related Artist", ContentType: "artist"}},
	})

	model, _ = model.navigateToDetailView("Related Artist", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, MainView, model.FocusedOn)

	model = sendBackspace(model)
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	assert.Len(t, model.SearchResult.Items(), 1)
}

func TestNav_BackspaceIgnoredInSearchBarAndFilterInput(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = SearchResultMode
	model.SearchResult.SetItems([]list.Item{makeTrack("v1", "Track One", "Alpha")})
	model, _ = model.navigateToDetailView("Album", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	track := makeTrack("t1", "Song One", "Beta")
	updated, _ := model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track}})
	model = updated.(Model)
	require.Len(t, model.navHistory, 1)

	// Backspace in SearchBar edits input and keeps navHistory intact.
	model.FocusedOn = SearchBar
	model.Search.Focus()
	model.Search.SetValue("abc")
	model = sendBackspace(model)
	assert.Equal(t, "ab", model.Search.Value())
	assert.Len(t, model.navHistory, 1)

	// Backspace while typing / filter edits filter input and keeps navHistory intact.
	model.FocusedOn = MainView
	model.Search.Blur()
	model, _ = sendKey(model, "/")
	model = typeAndDrain(model, "so")
	require.True(t, model.SelectedPlayListItems.SettingFilter())
	model = sendBackspace(model)
	assert.Equal(t, "s", model.SelectedPlayListItems.FilterValue())
	assert.Len(t, model.navHistory, 1)
}

func TestNav_EscapeClearsFilterFirstWhileBackspaceGoesBackImmediately(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = SearchResultMode
	model.SearchResult.SetItems([]list.Item{makeTrack("v1", "Search Item", "Alpha")})

	model, _ = model.navigateToDetailView("Playlist", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	track1 := makeTrack("t1", "Jazz Song", "Coltrane")
	track2 := makeTrack("t2", "Rock Song", "Led")
	updated, _ := model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track1, &track2}})
	model = updated.(Model)
	model.SelectedPlayListItems.SetFilterText("jazz")

	// First Esc clears filter, stays in detail view.
	model, _ = sendKey(model, "esc")
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.False(t, model.SelectedPlayListItems.IsFiltered())

	// Re-apply filter; Backspace goes back immediately without needing two presses.
	model.SelectedPlayListItems.SetFilterText("jazz")
	model = sendBackspace(model)
	assert.Equal(t, SearchResultMode, model.MainViewMode)

	// Also verify two Esc presses step out of filtered detail view.
	model, _ = model.navigateToDetailView("Playlist", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	updated, _ = model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track1, &track2}})
	model = updated.(Model)
	model.SelectedPlayListItems.SetFilterText("rock")
	model, _ = sendKey(model, "esc")
	assert.Equal(t, NormalMode, model.MainViewMode)
	model, _ = sendKey(model, "esc")
	assert.Equal(t, SearchResultMode, model.MainViewMode)
}

func TestNav_BackspaceCancelsInFlightDetailRequest(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = SearchResultMode
	model.SearchResult.SetItems([]list.Item{makeTrack("v1", "Search Result", "Alpha")})

	var capturedErr error
	model, navCmd := model.navigateToDetailView("Slow Album", func(ctx context.Context) tea.Msg {
		capturedErr = ctx.Err()
		return types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{}}
	})
	// Loading state must be set synchronously without a separate SearchingMsg.
	assert.True(t, model.IsSearchLoading)
	require.NotNil(t, navCmd)

	// Press Backspace before fetch finishes.
	model = sendBackspace(model)
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	assert.False(t, model.IsSearchLoading)

	// Running the fetch command now should observe canceled context and return nil (no SearchingMsg).
	msg := navCmd()
	assert.Nil(t, msg)
	assert.ErrorIs(t, capturedErr, context.Canceled)

	// Delayed canceled errors must not surface an alert error.
	_, errCmd := model.Update(types.UpdatePlaylistMsg{Err: context.Canceled})
	assert.Nil(t, errCmd)
	_, detailErrCmd := model.Update(types.PlaylistDetailMsg{Err: context.Canceled})
	assert.Nil(t, detailErrCmd)
}

func TestNav_EscapeBackPreservesRestoredListFilter(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.Title = TitleLibrary
	model.BreadcrumbItems = []types.Breadcrumb{{Name: TitleLibrary, Icon: BookmarkIcon}}
	model.SelectedPlayListItems.SetItems([]list.Item{
		types.PlaylistItem{Playlist: &musicpb.Playlist{PlaylistId: "PL-LIB-1", Title: "Chill Mix"}},
		types.PlaylistItem{Playlist: &musicpb.Playlist{PlaylistId: "PL-LIB-2", Title: "Rock Mix"}},
	})
	model.SelectedPlayListItems.SetFilterText("chill")
	require.True(t, model.SelectedPlayListItems.IsFiltered())

	model, _ = model.navigateToDetailView("Chill Mix", func(ctx context.Context) tea.Msg {
		return types.UpdatePlaylistMsg{}
	})
	track := makeTrack("t1", "Song One", "Artist")
	updated, _ := model.Update(types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{&track}})
	model = updated.(Model)
	require.False(t, model.SelectedPlayListItems.IsFiltered())

	// Esc restores Library and must NOT forward Esc to the restored list to clear its saved filter.
	model, _ = sendKey(model, "esc")
	assert.Equal(t, TitleLibrary, model.SelectedPlayListItems.Title)
	assert.True(t, model.SelectedPlayListItems.IsFiltered())
	assert.Equal(t, "chill", model.SelectedPlayListItems.FilterValue())
	assert.Len(t, model.SelectedPlayListItems.VisibleItems(), 1)
}

func TestNav_StaleNavigationMessagesRejectedByGeneration(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = HomePageMode
	model.HomePageViewMode = HomePageSectionView
	model.HomePageData = &musicpb.GetHomePageResponse{
		Sections: []*musicpb.HomePageSection{
			{Title: testNavFirstSection, Contents: []*musicpb.HomePageContent{{Title: "Card A", PlaylistId: "PLA"}}},
		},
	}
	model.HomePageList.SetItems([]list.Item{
		types.HomePageSectionItem{SectionTitle: testNavFirstSection, Index: 0},
	})

	// Capture an UpdateHomePageContentMsg, then cancel navigation before delivering it.
	model, sectionCmd := sendKey(model, "enter")
	require.NotNil(t, sectionCmd)
	staleHomeMsg := sectionCmd()
	model.cancelNavigation()
	updated, _ := model.Update(staleHomeMsg)
	model = updated.(Model)
	assert.Equal(t, HomePageSectionView, model.HomePageViewMode)

	// Start a playlist detail fetch, capture its stamped PlaylistDetailMsg, then go back.
	model, detailCmd := model.navigateToDetailView("Card A", func(ctx context.Context) tea.Msg {
		return types.PlaylistDetailMsg{
			Playlist: &musicpb.GetPlaylistItemsResponse{Tracks: []*musicpb.Song{{VideoId: "x1", Title: "Stale Song"}}},
		}
	})
	staleDetailMsg, ok := detailCmd().(types.PlaylistDetailMsg)
	require.True(t, ok)
	require.NotZero(t, staleDetailMsg.Generation)

	model = sendBackspace(model)
	assert.Equal(t, HomePageMode, model.MainViewMode)

	// Delivering the stale PlaylistDetailMsg must be ignored.
	updated, followUp := model.Update(staleDetailMsg)
	model = updated.(Model)
	assert.Nil(t, followUp)
	assert.Equal(t, HomePageMode, model.MainViewMode)

	// Even if a follow-up UpdatePlaylistMsg with the stale generation arrives, it must be ignored.
	staleTrack := makeTrack("x1", "Stale Song", "Artist")
	updated, _ = model.Update(types.UpdatePlaylistMsg{
		Playlist:   []*types.PlaylistTrackObject{&staleTrack},
		Generation: staleDetailMsg.Generation,
	})
	model = updated.(Model)
	assert.Equal(t, HomePageMode, model.MainViewMode)
}

func TestNav_CachedSearchCancelsDetailFetchAndClearsLoading(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = SearchResultMode
	model.SearchQuery = "lofi"
	model.Search.SetValue("lofi")
	model.SearchResult.SetItems([]list.Item{makeTrack("s1", "Cached Track", "Artist")})

	var capturedErr error
	model, detailCmd := model.navigateToDetailView("Slow Playlist", func(ctx context.Context) tea.Msg {
		capturedErr = ctx.Err()
		return types.UpdatePlaylistMsg{Playlist: []*types.PlaylistTrackObject{}}
	})
	require.True(t, model.IsSearchLoading)

	// Pressing Enter in SearchBar with the cached query cancels the detail fetch and clears loading.
	model.FocusedOn = SearchBar
	model, _ = model.handleSearchBarEnter()
	assert.False(t, model.IsSearchLoading)
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	assert.Equal(t, MainView, model.FocusedOn)

	assert.Nil(t, detailCmd())
	assert.ErrorIs(t, capturedErr, context.Canceled)
}

func TestNav_RootNavigationClearsHistoryAndStackCaps(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.SetItems([]list.Item{makeTrack("v1", "One", "A")})

	for idx := range maxNavHistory + 5 {
		model.SelectedPlayListItems.Title = strings.Repeat("x", idx%3+1)
		model.pushNavHistory()
	}
	assert.Len(t, model.navHistory, maxNavHistory)

	// Lofi Stream root entry clears history.
	model, _ = model.openLofiStreamView()
	assert.Empty(t, model.navHistory)

	// SearchBar enter clears history.
	model.pushNavHistory()
	require.NotEmpty(t, model.navHistory)
	model.Search.SetValue("same")
	model.SearchQuery = "same"
	model.SearchResult.SetItems([]list.Item{makeTrack("s1", "Song", "A")})
	model, _ = model.handleSearchBarEnter()
	assert.Empty(t, model.navHistory)
}

func TestNav_FooterAndHelpDocumentBackspace(t *testing.T) {
	model := makeFilterTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = SearchResultMode
	model.SearchResult.SetItems([]list.Item{makeTrack("v1", "Track", "Artist")})

	assert.NotContains(t, renderPlayerControls(&model), "bksp")

	model.pushNavHistory()
	assert.Contains(t, renderPlayerControls(&model), "bksp")

	helpText := strings.Join(helpModalBodyLines(), "\n")
	assert.Contains(t, helpText, "Backspace")
	assert.Contains(t, helpText, "Go back to previous view")
}
