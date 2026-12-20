package ui

import (
	"context"
	"errors"
	"testing"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/gen/genconnect"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func selectSidebarSection(t *testing.T, sideBar *list.Model, section types.SidebarSection) {
	t.Helper()
	for idx, rawItem := range sideBar.Items() {
		item, ok := rawItem.(types.SidebarItem)
		if ok && item.ID == section {
			sideBar.Select(idx)
			return
		}
	}
	t.Fatalf("sidebar section %q not found", section)
}

func newSidebarTracksModel(client genconnect.MusicServiceClient) Model {
	model := makeFilterTestModel()
	model.YtMusicClient = client
	model.FocusedOn = SideView
	model.SideBarList.SetItems(DefaultSidebarItems())
	return model
}

func selectSidebarAndEnter(t *testing.T, model Model, section types.SidebarSection) Model {
	t.Helper()
	selectSidebarSection(t, &model.SideBarList, section)
	updated, cmd := model.handleSidebarEnter()
	require.NotNil(t, cmd)
	msgs := collectBatchMsgs(cmd)
	for _, msg := range msgs {
		if msg == nil {
			continue
		}
		nextModel, nextCmd := updated.Update(msg)
		updated = nextModel.(Model)
		if nextCmd != nil {
			updated, _ = execCmds(updated, nextCmd)
		}
	}
	return updated
}

func TestSidebarTracks_LikedSongsAndHistoryLoadAndPlay(t *testing.T) {
	cases := []struct {
		name       string
		section    types.SidebarSection
		title      string
		icon       string
		videoID    string
		songTitle  string
		artistName string
		verifyCall func(t *testing.T, client *stubMusicClient)
	}{
		{
			name:       "Liked Songs",
			section:    types.SidebarSectionLikedSongs,
			title:      TitleLikedSongs,
			icon:       LikedIcon,
			videoID:    "liked-1",
			songTitle:  "Favorite Song",
			artistName: "Fav Artist",
			verifyCall: func(t *testing.T, client *stubMusicClient) {
				t.Helper()
				assert.Equal(t, 1, client.savedCalls)
				assert.Equal(t, int32(defaultSidebarFetchLimit), client.savedLimit)
			},
		},
		{
			name:       "History",
			section:    types.SidebarSectionHistory,
			title:      TitleHistory,
			icon:       HistoryIcon,
			videoID:    "hist-1",
			songTitle:  "Recent Song",
			artistName: "Recent Artist",
			verifyCall: func(t *testing.T, client *stubMusicClient) {
				t.Helper()
				assert.Equal(t, 1, client.historyCalls)
				assert.Equal(t, int32(defaultSidebarFetchLimit), client.historyLimit)
			},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			song := &musicpb.Song{
				VideoId: testCase.videoID,
				Title:   testCase.songTitle,
				Artists: []*musicpb.Artist{{Name: testCase.artistName}},
			}
			client := &stubMusicClient{
				savedTracks:   []*musicpb.Song{song},
				historyTracks: []*musicpb.Song{song},
			}
			model := newSidebarTracksModel(client)
			model = selectSidebarAndEnter(t, model, testCase.section)

			testCase.verifyCall(t, client)
			assert.Equal(t, []types.Breadcrumb{{Name: testCase.title, Icon: testCase.icon}}, model.BreadcrumbItems)
			assert.False(t, model.IsSearchLoading)
			assert.Equal(t, NormalMode, model.MainViewMode)
			assert.Equal(t, NormalViewDefault, model.NormalViewKind)
			assert.Equal(t, MainView, model.FocusedOn)
			assert.Equal(t, testCase.title, model.SelectedPlayListItems.Title)
			require.Len(t, model.SelectedPlayListItems.Items(), 1)

			// Quick filter matches by title and artist.
			model, _ = sendKey(model, "/")
			model = typeAndDrain(model, testCase.artistName)
			assert.Len(t, model.SelectedPlayListItems.VisibleItems(), 1)
			model, _ = sendKey(model, "esc")

			// Pressing Enter plays track with the view title as PlaybackContextName.
			model, _ = sendKey(model, "enter")
			require.NotNil(t, model.SelectedTrack)
			assert.Equal(t, testCase.videoID, model.SelectedTrack.Track.VideoId)
			assert.Equal(t, testCase.title, model.PlaybackContextName)
		})
	}
}

func TestSidebarTracks_EmptyAndNilResponses(t *testing.T) {
	client := &stubMusicClient{
		savedNilResp:   true,
		historyNilResp: true,
	}
	model := newSidebarTracksModel(client)

	model = selectSidebarAndEnter(t, model, types.SidebarSectionLikedSongs)
	assert.False(t, model.IsSearchLoading)
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, TitleLikedSongs, model.SelectedPlayListItems.Title)
	assert.Empty(t, model.SelectedPlayListItems.Items())

	model.FocusedOn = SideView
	model = selectSidebarAndEnter(t, model, types.SidebarSectionHistory)
	assert.False(t, model.IsSearchLoading)
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, TitleHistory, model.SelectedPlayListItems.Title)
	assert.Empty(t, model.SelectedPlayListItems.Items())
}

func TestSidebarTracks_ErrorAndCanceledHandling(t *testing.T) {
	client := &stubMusicClient{savedErr: errors.New("backend unavailable")}
	model := newSidebarTracksModel(client)
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionLikedSongs)

	updated, cmd := model.handleSidebarEnter()
	require.NotNil(t, cmd)
	msgs := collectBatchMsgs(cmd)
	var errAlertCmd tea.Cmd
	for _, msg := range msgs {
		nextModel, nextCmd := updated.Update(msg)
		updated = nextModel.(Model)
		if _, isUpdate := msg.(types.UpdatePlaylistMsg); isUpdate {
			errAlertCmd = nextCmd
		}
	}
	assert.False(t, updated.IsSearchLoading)
	assert.NotNil(t, errAlertCmd)

	// context.Canceled produces no error alert.
	_, cancelCmd := updated.Update(types.UpdatePlaylistMsg{Err: context.Canceled})
	assert.Nil(t, cancelCmd)
}

func TestSidebarTracks_SwitchingCancelsInFlightRequest(t *testing.T) {
	client := &stubMusicClient{
		savedTracks:   []*musicpb.Song{{VideoId: "l1", Title: "Liked"}},
		historyTracks: []*musicpb.Song{{VideoId: "h1", Title: "Recent"}},
	}
	model := newSidebarTracksModel(client)
	model.IsOnPagination = true
	model.PaginationInfo = &types.PaginationInfo{NextItemID: "pl-1", NextPageURLType: types.NextPageURLTypeUserSavedItems}
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionLikedSongs)

	model, likedCmd := model.handleSidebarEnter()
	require.NotNil(t, likedCmd)
	assert.True(t, model.IsSearchLoading)
	assert.False(t, model.IsOnPagination)
	assert.Nil(t, model.PaginationInfo)

	// Switch to History before Liked Songs command executes.
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionHistory)
	model, _ = model.handleSidebarEnter()
	assert.True(t, model.IsSearchLoading)
	assert.Equal(t, TitleHistory, model.PendingContextName)

	// Running the superseded Liked Songs command should see canceled context and return nil
	// (no batched SearchingMsg wrapper).
	assert.Nil(t, likedCmd())
	assert.Equal(t, 0, client.savedCalls)
}

func TestSidebarTracks_PaginationRepliesStampedWithNavGen(t *testing.T) {
	client := &stubMusicClient{
		savedTracks: []*musicpb.Song{{VideoId: "page-2", Title: "Page 2"}},
	}
	model := newSidebarTracksModel(client)
	model.navigationGen = 1
	pageCmd := getNextPageItems(&model, &types.PaginationInfo{
		NextPageURLType: types.NextPageURLTypeUserSavedItems,
	})
	require.NotNil(t, pageCmd)

	// Navigate to History, advancing navigationGen.
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionHistory)
	model, _ = model.handleSidebarEnter()
	model.SelectedPlayListItems.Title = TitleHistory

	pageMsg := pageCmd()
	updated, _ := model.Update(pageMsg)
	after := updated.(Model)
	assert.True(t, after.IsSearchLoading)
	assert.Equal(t, TitleHistory, after.SelectedPlayListItems.Title)
	assert.Empty(t, after.SelectedPlayListItems.Items())
}

func TestSidebarTracks_IgnoresStaleHomeAndLibraryMsgs(t *testing.T) {
	model := newSidebarTracksModel(&stubMusicClient{})
	model.IsSearchLoading = true
	model.MainViewMode = NormalMode
	model.SelectedPlayListItems.Title = TitleHistory
	model.navigationGen = 5

	afterHome, homeCmd := model.Update(types.HomePageResponseMsg{
		Generation: 4,
		Response:   &musicpb.GetHomePageResponse{},
	})
	homeModel := afterHome.(Model)
	assert.Nil(t, homeCmd)
	assert.True(t, homeModel.IsSearchLoading)
	assert.Equal(t, NormalMode, homeModel.MainViewMode)

	afterLib, libCmd := homeModel.Update(types.GetLibraryMsg{
		Generation: 4,
		Result:     &musicpb.GetLibraryResponse{},
	})
	libModel := afterLib.(Model)
	assert.Nil(t, libCmd)
	assert.True(t, libModel.IsSearchLoading)
	assert.Equal(t, TitleHistory, libModel.SelectedPlayListItems.Title)
}

func TestCheckUserSavedTrackResponseMsg_IgnoresStaleOrNilTrack(t *testing.T) {
	model := newSidebarTracksModel(&stubMusicClient{})

	// Nil SelectedTrack must not panic or emit an alert.
	updated, cmd := model.Update(types.CheckUserSavedTrackResponseMsg{VideoID: testHistoryVideoID, Saved: true})
	assert.Nil(t, cmd)
	assert.Nil(t, updated.(Model).SelectedTrack)

	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: "track-b", Title: "Track B"},
		},
		isLiked: false,
	}

	// Mismatched success response must not modify isLiked.
	updated, cmd = model.Update(types.CheckUserSavedTrackResponseMsg{VideoID: "track-a", Saved: true})
	assert.Nil(t, cmd)
	assert.False(t, updated.(Model).SelectedTrack.isLiked)

	// Mismatched error response must not emit an alert.
	updated, cmd = model.Update(types.CheckUserSavedTrackResponseMsg{VideoID: "track-a", Err: errors.New("stale error")})
	assert.Nil(t, cmd)
	assert.False(t, updated.(Model).SelectedTrack.isLiked)

	// Matching response updates isLiked.
	updated, cmd = model.Update(types.CheckUserSavedTrackResponseMsg{VideoID: "track-b", Saved: true})
	assert.Nil(t, cmd)
	assert.True(t, updated.(Model).SelectedTrack.isLiked)
}

func TestSidebarTracks_ClearsNavHistory(t *testing.T) {
	for _, section := range []types.SidebarSection{types.SidebarSectionLikedSongs, types.SidebarSectionHistory} {
		t.Run(string(section), func(t *testing.T) {
			model := newSidebarTracksModel(&stubMusicClient{})
			model.pushNavHistory()
			require.NotEmpty(t, model.navHistory)

			selectSidebarSection(t, &model.SideBarList, section)
			model, _ = model.handleSidebarEnter()
			assert.Empty(t, model.navHistory)
		})
	}
}

func TestSidebarTracks_IgnoresStaleUpdatePlaylistMsg(t *testing.T) {
	client := &stubMusicClient{}
	model := newSidebarTracksModel(client)
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionLikedSongs)
	model, _ = model.handleSidebarEnter()
	staleGen := model.navigationGen

	// Switch to History so navigationGen advances and IsSearchLoading is true.
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionHistory)
	model, _ = model.handleSidebarEnter()
	model.IsSearchLoading = true
	model.SelectedPlayListItems.Title = TitleHistory

	updated, cmd := model.Update(types.UpdatePlaylistMsg{
		Generation: staleGen,
		Playlist: []*types.PlaylistTrackObject{
			{Track: &musicpb.Song{VideoId: "stale-1", Title: "Stale Song"}},
		},
	})
	after := updated.(Model)
	assert.Nil(t, cmd)
	assert.True(t, after.IsSearchLoading)
	assert.Equal(t, TitleHistory, after.SelectedPlayListItems.Title)
	assert.Empty(t, after.SelectedPlayListItems.Items())
}

const testHistoryVideoID = "yt-123"

func TestAddHistoryItem_RecordedOnceOnYouTubePlaybackStart(t *testing.T) {
	client := &stubMusicClient{}
	model := newSidebarTracksModel(client)
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: testHistoryVideoID, Title: "Song"},
		},
	}

	// Initial playback start calls AddHistoryItem once.
	updated, cmd := model.Update(types.SearchAndDownloadMusicMsg{
		Player:  &types.Player{},
		VideoID: testHistoryVideoID,
	})
	model = updated.(Model)
	msgs := collectBatchMsgs(cmd)
	assert.Equal(t, 1, client.addHistoryCalls)
	assert.Equal(t, testHistoryVideoID, client.lastHistoryVideoID)
	for _, msg := range msgs {
		_, isSaved := msg.(types.CheckUserSavedTrackResponseMsg)
		assert.True(t, isSaved)
	}

	// Subsequent seek after initialSetupDone must NOT record history again.
	updated, seekCmd := model.Update(types.SearchAndDownloadMusicMsg{
		Player:  &types.Player{},
		VideoID: testHistoryVideoID,
		IsSeek:  true,
	})
	model = updated.(Model)
	assert.Nil(t, seekCmd)
	assert.Equal(t, 1, client.addHistoryCalls)

	// Resuming a stopped track after a failed seek at 0s sends IsSeek=false
	// and must NOT record history a second time.
	updated, resumeCmd := model.Update(types.SearchAndDownloadMusicMsg{
		Player:  &types.Player{},
		VideoID: testHistoryVideoID,
		IsSeek:  false,
	})
	model = updated.(Model)
	_ = collectBatchMsgs(resumeCmd)
	assert.Equal(t, 1, client.addHistoryCalls)

	// Live Lofi stream must NOT record history.
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track:  &musicpb.Song{VideoId: "lofi:box", Title: "Box Lofi"},
			IsLive: true,
		},
	}
	updated, liveCmd := model.Update(types.SearchAndDownloadMusicMsg{
		Player:  &types.Player{},
		VideoID: "lofi:box",
	})
	_ = updated
	assert.Nil(t, collectBatchMsgs(liveCmd))
	assert.Equal(t, 1, client.addHistoryCalls)

	// RPC error is swallowed silently without surfacing any error message.
	errClient := &stubMusicClient{addHistoryErr: errors.New("network error")}
	errModel := newSidebarTracksModel(errClient)
	errModel.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: "yt-456", Title: "Song 2"},
		},
	}
	_, errCmd := errModel.Update(types.SearchAndDownloadMusicMsg{
		Player:  &types.Player{},
		VideoID: "yt-456",
	})
	errMsgs := collectBatchMsgs(errCmd)
	assert.Equal(t, 1, errClient.addHistoryCalls)
	assert.Equal(t, "yt-456", errClient.lastHistoryVideoID)
	for _, msg := range errMsgs {
		_, isSaved := msg.(types.CheckUserSavedTrackResponseMsg)
		assert.True(t, isSaved)
	}
}

func TestAddHistoryItem_DeferredWhenTrackStartsPaused(t *testing.T) {
	client := &stubMusicClient{}
	model := newSidebarTracksModel(client)
	model.isPaused = true
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: testHistoryVideoID, Title: "Song"},
		},
	}
	player, _, _ := newTestPlayerWithControls(true)

	updated, startCmd := model.Update(types.SearchAndDownloadMusicMsg{
		Player:  player,
		VideoID: testHistoryVideoID,
	})
	model = updated.(Model)
	_ = collectBatchMsgs(startCmd)
	assert.Equal(t, 0, client.addHistoryCalls)

	// Unpausing triggers history recording once.
	model, unpauseCmd := model.HandleMusicPausePlay()
	require.NotNil(t, unpauseCmd)
	assert.Nil(t, unpauseCmd())
	assert.Equal(t, 1, client.addHistoryCalls)
	assert.Equal(t, testHistoryVideoID, client.lastHistoryVideoID)

	// Pausing and unpausing again must NOT record history a second time.
	model, pauseCmd := model.HandleMusicPausePlay()
	assert.Nil(t, pauseCmd)
	_, secondUnpauseCmd := model.HandleMusicPausePlay()
	assert.Nil(t, secondUnpauseCmd)
	assert.Equal(t, 1, client.addHistoryCalls)
}
