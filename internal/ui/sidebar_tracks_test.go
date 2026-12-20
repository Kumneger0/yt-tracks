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

type stubSidebarTracksClient struct {
	genconnect.MusicServiceClient
	savedCalls     int
	savedLimit     int32
	savedTracks    []*musicpb.Song
	savedErr       error
	historyCalls   int
	historyLimit   int32
	historyTracks  []*musicpb.Song
	historyErr     error
	savedNilResp   bool
	historyNilResp bool
}

func (s *stubSidebarTracksClient) GetUserSavedTracks(_ context.Context, req *musicpb.GetUserSavedTracksRequest) (*musicpb.GetUserSavedTracksResponse, error) {
	s.savedCalls++
	s.savedLimit = req.Limit
	if s.savedErr != nil {
		return nil, s.savedErr
	}
	if s.savedNilResp {
		return nil, nil //nolint:nilnil // simulates nil RPC response for defensive handling test
	}
	return &musicpb.GetUserSavedTracksResponse{Tracks: s.savedTracks, Total: int32(len(s.savedTracks))}, nil
}

func (s *stubSidebarTracksClient) GetUserTopItems(_ context.Context, req *musicpb.GetUserTopItemsRequest) (*musicpb.GetUserTopItemsResponse, error) {
	s.historyCalls++
	s.historyLimit = req.Limit
	if s.historyErr != nil {
		return nil, s.historyErr
	}
	if s.historyNilResp {
		return nil, nil //nolint:nilnil // simulates nil RPC response for defensive handling test
	}
	return &musicpb.GetUserTopItemsResponse{Tracks: s.historyTracks, Total: int32(len(s.historyTracks))}, nil
}

func newSidebarTracksModel(client genconnect.MusicServiceClient) Model {
	model := makeFilterTestModel()
	model.YtMusicClient = client
	model.FocusedOn = SideView
	model.SideBarList.SetItems([]list.Item{
		types.SidebarItem{Name: TitleHome, Icon: HomeIcon},
		types.SidebarItem{Name: TitleLibrary, Icon: BookmarkIcon},
		types.SidebarItem{Name: TitleLikedSongs, Icon: LikedIcon},
		types.SidebarItem{Name: TitleHistory, Icon: HistoryIcon},
		types.SidebarItem{Name: LofiStreamTitle, Icon: LofiIcon},
	})
	return model
}

func selectSidebarAndEnter(t *testing.T, model Model, index int) Model {
	t.Helper()
	model.SideBarList.Select(index)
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
		name         string
		sidebarIndex int
		title        string
		icon         string
		videoID      string
		songTitle    string
		artistName   string
		verifyCall   func(t *testing.T, client *stubSidebarTracksClient)
	}{
		{
			name:         "Liked Songs",
			sidebarIndex: 2,
			title:        TitleLikedSongs,
			icon:         LikedIcon,
			videoID:      "liked-1",
			songTitle:    "Favorite Song",
			artistName:   "Fav Artist",
			verifyCall: func(t *testing.T, client *stubSidebarTracksClient) {
				t.Helper()
				assert.Equal(t, 1, client.savedCalls)
				assert.Equal(t, int32(defaultSidebarTracksLimit), client.savedLimit)
			},
		},
		{
			name:         "History",
			sidebarIndex: 3,
			title:        TitleHistory,
			icon:         HistoryIcon,
			videoID:      "hist-1",
			songTitle:    "Recent Song",
			artistName:   "Recent Artist",
			verifyCall: func(t *testing.T, client *stubSidebarTracksClient) {
				t.Helper()
				assert.Equal(t, 1, client.historyCalls)
				assert.Equal(t, int32(defaultSidebarTracksLimit), client.historyLimit)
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
			client := &stubSidebarTracksClient{
				savedTracks:   []*musicpb.Song{song},
				historyTracks: []*musicpb.Song{song},
			}
			model := newSidebarTracksModel(client)
			model = selectSidebarAndEnter(t, model, testCase.sidebarIndex)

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
	client := &stubSidebarTracksClient{
		savedNilResp:   true,
		historyNilResp: true,
	}
	model := newSidebarTracksModel(client)

	model = selectSidebarAndEnter(t, model, 2)
	assert.False(t, model.IsSearchLoading)
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, TitleLikedSongs, model.SelectedPlayListItems.Title)
	assert.Empty(t, model.SelectedPlayListItems.Items())

	model.FocusedOn = SideView
	model = selectSidebarAndEnter(t, model, 3)
	assert.False(t, model.IsSearchLoading)
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, TitleHistory, model.SelectedPlayListItems.Title)
	assert.Empty(t, model.SelectedPlayListItems.Items())
}

func TestSidebarTracks_ErrorAndCanceledHandling(t *testing.T) {
	client := &stubSidebarTracksClient{savedErr: errors.New("backend unavailable")}
	model := newSidebarTracksModel(client)
	model.SideBarList.Select(2)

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
	client := &stubSidebarTracksClient{
		savedTracks:   []*musicpb.Song{{VideoId: "l1", Title: "Liked"}},
		historyTracks: []*musicpb.Song{{VideoId: "h1", Title: "Recent"}},
	}
	model := newSidebarTracksModel(client)
	model.SideBarList.Select(2)

	model, likedCmd := model.handleSidebarEnter()
	require.NotNil(t, likedCmd)

	// Switch to History before Liked Songs command executes.
	model.SideBarList.Select(3)
	model, _ = model.handleSidebarEnter()
	assert.Equal(t, TitleHistory, model.PendingContextName)

	// Running the superseded Liked Songs command should see canceled context and return nil.
	for _, msg := range collectBatchMsgs(likedCmd) {
		if _, isLoading := msg.(types.SearchingMsg); isLoading {
			continue
		}
		assert.Nil(t, msg)
	}
	assert.Equal(t, 0, client.savedCalls)
}
