package ui

import (
	"errors"
	"testing"

	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testDirectPlayVid2        = "vid2"
	testDirectPlayPlaylistID  = "PLabc"
	testDirectPlayYTMVideoURL = "https://music.youtube.com/watch?v=ytm123"
	testDirectPlayShortURL    = "https://youtu.be/short123"
	testDirectPlayPlaylistURL = "https://music.youtube.com/playlist?list=PLabc"
	testDirectPlayTargetVideo = "5NV6Rdv1a3I"
	testDirectPlayTargetTitle = "Get Lucky"
)

func TestParseDirectPlayTarget(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want directPlayTarget
	}{
		{
			name: "plain text query",
			raw:  "daft punk around the world",
			want: directPlayTarget{Kind: directPlayQuery, Raw: "daft punk around the world"},
		},
		{
			name: "non-youtube URL falls back to query",
			raw:  "https://example.com/watch?v=abc123",
			want: directPlayTarget{Kind: directPlayQuery, Raw: "https://example.com/watch?v=abc123"},
		},
		{
			name: "youtube watch video",
			raw:  "https://www.youtube.com/watch?v=vid123",
			want: directPlayTarget{Kind: directPlayVideo, Raw: "https://www.youtube.com/watch?v=vid123", VideoID: "vid123"},
		},
		{
			name: "youtube music watch video",
			raw:  testDirectPlayYTMVideoURL,
			want: directPlayTarget{Kind: directPlayVideo, Raw: testDirectPlayYTMVideoURL, VideoID: "ytm123"},
		},
		{
			name: "youtu.be short link",
			raw:  testDirectPlayShortURL,
			want: directPlayTarget{Kind: directPlayVideo, Raw: testDirectPlayShortURL, VideoID: "short123"},
		},
		{
			name: "youtube shorts link",
			raw:  "https://youtube.com/shorts/sh123",
			want: directPlayTarget{Kind: directPlayVideo, Raw: "https://youtube.com/shorts/sh123", VideoID: "sh123"},
		},
		{
			name: "playlist URL",
			raw:  testDirectPlayPlaylistURL,
			want: directPlayTarget{Kind: directPlayPlaylist, Raw: testDirectPlayPlaylistURL, PlaylistID: testDirectPlayPlaylistID},
		},
		{
			name: "watch URL with playlist and start video",
			raw:  "https://music.youtube.com/watch?v=vid2&list=PLabc",
			want: directPlayTarget{Kind: directPlayPlaylist, Raw: "https://music.youtube.com/watch?v=vid2&list=PLabc", PlaylistID: testDirectPlayPlaylistID, VideoID: testDirectPlayVid2},
		},
		{
			name: "watch URL with radio mix RD list resolves as video",
			raw:  "https://music.youtube.com/watch?v=vid2&list=RDAMVMvid2",
			want: directPlayTarget{Kind: directPlayVideo, Raw: "https://music.youtube.com/watch?v=vid2&list=RDAMVMvid2", VideoID: testDirectPlayVid2},
		},
		{
			name: "watch URL with curated RDCLAK playlist stays playlist",
			raw:  "https://music.youtube.com/watch?v=vid2&list=RDCLAK5uy_abc123",
			want: directPlayTarget{Kind: directPlayPlaylist, Raw: "https://music.youtube.com/watch?v=vid2&list=RDCLAK5uy_abc123", PlaylistID: "RDCLAK5uy_abc123", VideoID: testDirectPlayVid2},
		},
		{
			name: "album browse URL",
			raw:  "https://music.youtube.com/browse/MPREb_12345",
			want: directPlayTarget{Kind: directPlayAlbum, Raw: "https://music.youtube.com/browse/MPREb_12345", BrowseID: "MPREb_12345"},
		},
		{
			name: "VL playlist browse URL",
			raw:  "https://music.youtube.com/browse/VLPLxyz",
			want: directPlayTarget{Kind: directPlayPlaylist, Raw: "https://music.youtube.com/browse/VLPLxyz", PlaylistID: "PLxyz"},
		},
		{
			name: "zsh-escaped watch and playlist URL",
			raw:  `https://www.youtube.com/watch\?v\=5NV6Rdv1a3I\&list\=PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i`,
			want: directPlayTarget{
				Kind:       directPlayPlaylist,
				Raw:        "https://www.youtube.com/watch?v=5NV6Rdv1a3I&list=PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i",
				PlaylistID: "PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i",
				VideoID:    testDirectPlayTargetVideo,
			},
		},
		{
			name: "zsh-escaped video URL",
			raw:  `https://music.youtube.com/watch\?v\=ytm123`,
			want: directPlayTarget{Kind: directPlayVideo, Raw: testDirectPlayYTMVideoURL, VideoID: "ytm123"},
		},
		{
			name: "scheme-less youtu.be URL",
			raw:  "youtu.be/short123",
			want: directPlayTarget{Kind: directPlayVideo, Raw: testDirectPlayShortURL, VideoID: "short123"},
		},
		{
			name: "scheme-less playlist URL",
			raw:  "music.youtube.com/playlist?list=PLabc",
			want: directPlayTarget{Kind: directPlayPlaylist, Raw: testDirectPlayPlaylistURL, PlaylistID: testDirectPlayPlaylistID},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			assert.Equal(t, testCase.want, parseDirectPlayTarget(testCase.raw))
		})
	}
}

func TestInit_WithInitialPlayTarget(t *testing.T) {
	model := makeFilterTestModel()
	model.InitialPlayTarget = testSearchQuery

	msgs := collectBatchMsgs(model.Init())
	var sawDirectPlay, sawLofiDir, sawHome bool
	for _, msg := range msgs {
		switch typed := msg.(type) {
		case types.StartDirectPlayMsg:
			sawDirectPlay = true
			assert.Equal(t, testSearchQuery, typed.Target)
		case types.LoadLofiDirectoryMsg:
			sawLofiDir = true
		case types.LoadHomePageMsg:
			sawHome = true
		}
	}
	assert.True(t, sawDirectPlay)
	assert.True(t, sawLofiDir)
	assert.False(t, sawHome)
}

func TestDirectPlay_QuerySearchAndFallback(t *testing.T) {
	client := &stubMusicClient{
		searchByFilter: map[string]*musicpb.GetSearchResultsResponse{
			string(SearchFilterSongs): {Songs: []*musicpb.SearchResultSong{{VideoId: "top-1", Title: "Around the World"}}},
		},
	}
	model := makeSearchFilterTestModel(client)

	updated, startCmd := model.Update(types.StartDirectPlayMsg{Target: testSearchQuery})
	model = updated.(Model)
	assert.True(t, model.IsSearchLoading)
	require.NotNil(t, startCmd)

	resolved := startCmd()
	updated, afterCmd := model.Update(resolved)
	model = updated.(Model)
	assert.False(t, model.IsSearchLoading)
	assert.Equal(t, SearchResultMode, model.MainViewMode)
	assert.Equal(t, SearchFilterSongs, model.SearchFilter)
	assert.Equal(t, SearchFilterSongs, model.searchResultFilter)
	assert.Equal(t, testSearchQuery, model.SearchQuery)
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, "top-1", model.SelectedTrack.Track.VideoId)
	assert.NotNil(t, afterCmd)
	_ = collectBatchMsgs(afterCmd)
	assert.Equal(t, 1, client.watchCalls)
	assert.Equal(t, "top-1", client.lastWatchVideoID)

	// Fallback to SearchFilterAll when "songs" returns empty.
	fallbackClient := &stubMusicClient{
		searchByFilter: map[string]*musicpb.GetSearchResultsResponse{
			string(SearchFilterSongs): {},
			"":                        {Songs: []*musicpb.SearchResultSong{{VideoId: "all-1", Title: "Fallback Song"}}},
		},
	}
	fbModel := makeSearchFilterTestModel(fallbackClient)
	updated, fbCmd := fbModel.Update(types.StartDirectPlayMsg{Target: "rare track"})
	fbModel = updated.(Model)
	updated, _ = fbModel.Update(fbCmd())
	fbModel = updated.(Model)
	assert.Equal(t, 2, fallbackClient.searchCalls)
	assert.Equal(t, SearchFilterAll, fbModel.SearchFilter)
	require.NotNil(t, fbModel.SelectedTrack)
	assert.Equal(t, "all-1", fbModel.SelectedTrack.Track.VideoId)

	// No matches returns error alert while showing SearchResultMode.
	emptyClient := &stubMusicClient{}
	emptyModel := makeSearchFilterTestModel(emptyClient)
	updated, emptyCmd := emptyModel.Update(types.StartDirectPlayMsg{Target: "nope"})
	emptyModel = updated.(Model)
	updated, alertCmd := emptyModel.Update(emptyCmd())
	emptyModel = updated.(Model)
	assert.Equal(t, SearchResultMode, emptyModel.MainViewMode)
	assert.NotNil(t, alertCmd)
}

func TestDirectPlay_VideoURLAndMetadataFallback(t *testing.T) {
	client := &stubMusicClient{
		trackResp: &musicpb.GetTrackResponse{
			Track: &musicpb.Song{VideoId: "vid123", Title: "Fetched Title"},
		},
	}
	model := makeSearchFilterTestModel(client)
	updated, cmd := model.Update(types.StartDirectPlayMsg{Target: "https://youtu.be/vid123"})
	model = updated.(Model)
	updated, playCmd := model.Update(cmd())
	model = updated.(Model)

	assert.Equal(t, 1, client.trackCalls)
	assert.Equal(t, "vid123", client.lastTrackVideoID)
	assert.Equal(t, NormalMode, model.MainViewMode)
	assert.Equal(t, "Fetched Title", model.SelectedPlayListItems.Title)
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, "vid123", model.SelectedTrack.Track.VideoId)
	_ = collectBatchMsgs(playCmd)
	assert.Equal(t, 1, client.watchCalls)

	// Metadata failure still plays with VideoID as title.
	errClient := &stubMusicClient{trackErr: errors.New("metadata unavailable")}
	errModel := makeSearchFilterTestModel(errClient)
	updated, errCmd := errModel.Update(types.StartDirectPlayMsg{Target: "https://www.youtube.com/watch?v=fb99"})
	errModel = updated.(Model)
	updated, _ = errModel.Update(errCmd())
	errModel = updated.(Model)
	require.NotNil(t, errModel.SelectedTrack)
	assert.Equal(t, "fb99", errModel.SelectedTrack.Track.VideoId)
	assert.Equal(t, "fb99", errModel.SelectedTrack.Track.Title)
}

func TestDirectPlay_PlaylistAndAlbumURLs(t *testing.T) {
	client := &stubMusicClient{
		playlistResp: &musicpb.GetPlaylistItemsResponse{
			Title: "Mixtape",
			Tracks: []*musicpb.Song{
				{VideoId: "p-1", Title: "First"},
				{VideoId: "p-2", Title: "Second"},
			},
		},
		albumResp: &musicpb.GetAlbumTracksResponse{
			Title:      testSearchAlbum,
			Thumbnails: []*musicpb.Thumbnail{{Url: "https://img.example/cover.jpg"}},
			Tracks: []*musicpb.Song{
				{VideoId: "a-1", Title: "One More Time"},
				{VideoId: "a-2", Title: "Aerodynamic"},
			},
		},
	}
	model := makeSearchFilterTestModel(client)

	// Playlist with ?v=p-2 starts at index 1.
	updated, plCmd := model.Update(types.StartDirectPlayMsg{Target: "https://music.youtube.com/watch?v=p-2&list=PL123"})
	model = updated.(Model)
	updated, _ = model.Update(plCmd())
	model = updated.(Model)
	assert.Equal(t, "PL123", client.lastPlaylistID)
	assert.Equal(t, "Mixtape", model.PlaybackContextName)
	assert.Len(t, model.PlaybackContext, 2)
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, "p-2", model.SelectedTrack.Track.VideoId)
	assert.Equal(t, 1, model.SelectedPlayListItems.Index())

	// Album browse URL backfills thumbnails and starts at index 0.
	updated, alCmd := model.Update(types.StartDirectPlayMsg{Target: "https://music.youtube.com/browse/MPREb_123"})
	model = updated.(Model)
	updated, _ = model.Update(alCmd())
	model = updated.(Model)
	assert.Equal(t, "MPREb_123", client.lastAlbumBrowseID)
	assert.Equal(t, testSearchAlbum, model.PlaybackContextName)
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, "a-1", model.SelectedTrack.Track.VideoId)
	require.Len(t, model.SelectedTrack.Track.Thumbnails, 1)
	assert.Equal(t, "https://img.example/cover.jpg", model.SelectedTrack.Track.Thumbnails[0].Url)
}

func TestDirectPlay_VideoNotInPlaylistAndPlaylistFailureFallback(t *testing.T) {
	// Video not present in playlist tracks: prepended at index 0 with playlist queued after.
	client := &stubMusicClient{
		trackResp: &musicpb.GetTrackResponse{
			Track: &musicpb.Song{VideoId: testDirectPlayTargetVideo, Title: testDirectPlayTargetTitle},
		},
		playlistResp: &musicpb.GetPlaylistItemsResponse{
			Title: "Top Charts",
			Tracks: []*musicpb.Song{
				{VideoId: "other-1", Title: "Other Song"},
			},
		},
	}
	model := makeSearchFilterTestModel(client)
	updated, cmd := model.Update(types.StartDirectPlayMsg{
		Target: "https://www.youtube.com/watch?v=5NV6Rdv1a3I&list=PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i",
	})
	model = updated.(Model)
	updated, _ = model.Update(cmd())
	model = updated.(Model)
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, testDirectPlayTargetVideo, model.SelectedTrack.Track.VideoId)
	assert.Len(t, model.PlaybackContext, 2)
	assert.Equal(t, "other-1", model.PlaybackContext[1].Track.VideoId)

	// Playlist fetch error with v=: falls back to playing v= as a single video.
	errClient := &stubMusicClient{
		playlistErr: errors.New("playlist unavailable"),
		trackResp: &musicpb.GetTrackResponse{
			Track: &musicpb.Song{VideoId: testDirectPlayTargetVideo, Title: testDirectPlayTargetTitle},
		},
	}
	errModel := makeSearchFilterTestModel(errClient)
	updated, errCmd := errModel.Update(types.StartDirectPlayMsg{
		Target: "https://www.youtube.com/watch?v=5NV6Rdv1a3I&list=PLprivate",
	})
	errModel = updated.(Model)
	updated, _ = errModel.Update(errCmd())
	errModel = updated.(Model)
	require.NotNil(t, errModel.SelectedTrack)
	assert.Equal(t, testDirectPlayTargetVideo, errModel.SelectedTrack.Track.VideoId)
	assert.Equal(t, testDirectPlayTargetTitle, errModel.SelectedPlayListItems.Title)
}

func TestDirectPlay_SingleTrackCollectionAndNilSafety(t *testing.T) {
	client := &stubMusicClient{}
	model := makeSearchFilterTestModel(client)

	// Single-track collection preserves PlaybackContextName and does NOT fetch watch radio.
	updated, cmd := model.Update(types.DirectPlayResolvedMsg{
		Title:        "Solo EP",
		IsCollection: true,
		Tracks: []*types.PlaylistTrackObject{
			nil,
			{Track: nil},
			{Track: &musicpb.Song{VideoId: "solo-1", Title: "Only Track"}},
		},
		StartIndex: 0,
	})
	model = updated.(Model)
	_ = collectBatchMsgs(cmd)
	assert.Equal(t, "Solo EP", model.PlaybackContextName)
	assert.Len(t, model.PlaybackContext, 1)
	assert.Equal(t, 0, client.watchCalls)
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, "solo-1", model.SelectedTrack.Track.VideoId)

	// Nil Track on non-collection message does not panic.
	updated, nilCmd := model.Update(types.DirectPlayResolvedMsg{
		Title:        "Empty",
		IsCollection: false,
		Track:        nil,
	})
	_ = updated
	assert.Nil(t, nilCmd)
}

func TestDirectPlay_StaleGenerationDropped(t *testing.T) {
	client := &stubMusicClient{
		searchByFilter: map[string]*musicpb.GetSearchResultsResponse{
			string(SearchFilterSongs): {Songs: []*musicpb.SearchResultSong{{VideoId: "late-1", Title: "Late Track"}}},
		},
	}
	model := makeSearchFilterTestModel(client)
	updated, cmd := model.Update(types.StartDirectPlayMsg{Target: testSearchQuery})
	model = updated.(Model)
	staleGen := model.navigationGen

	// User navigates away before resolution completes.
	model.cancelNavigation()
	assert.Nil(t, cmd())
	assert.Equal(t, 0, client.searchCalls)

	updated, afterCmd := model.Update(types.DirectPlayResolvedMsg{
		Generation: staleGen,
		Target:     testSearchQuery,
		IsSearch:   true,
		Track:      &types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "late-1", Title: "Late Track"}},
	})
	model = updated.(Model)
	assert.Nil(t, afterCmd)
	assert.Nil(t, model.SelectedTrack)
}

func TestDirectPlay_SearchBarAcceptsYouTubeURLAndBlurs(t *testing.T) {
	client := &stubMusicClient{
		playlistResp: &musicpb.GetPlaylistItemsResponse{
			Title: "Top Charts",
			Tracks: []*musicpb.Song{
				{VideoId: testDirectPlayTargetVideo, Title: testDirectPlayTargetTitle},
			},
		},
	}
	model := makeSearchFilterTestModel(client)
	model.FocusedOn = SearchBar
	model.Search.Focus()
	model.Search.SetValue(`https://www.youtube.com/watch\?v\=5NV6Rdv1a3I\&list\=PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i`)

	model, cmd := model.handleSearchBarEnter()
	assert.Equal(t, MainView, model.FocusedOn)
	assert.False(t, model.Search.Focused())
	assert.True(t, model.IsSearchLoading)
	require.NotNil(t, cmd)

	updated, _ := model.Update(cmd())
	model = updated.(Model)
	assert.Equal(t, 0, client.searchCalls)
	assert.Equal(t, 1, client.playlistCalls)
	assert.Equal(t, "PL4fGSI1pDJn6puJdseH2Rt9sMvt9E2M4i", client.lastPlaylistID)
	assert.Equal(t, MainView, model.FocusedOn)
	assert.False(t, model.Search.Focused())
	require.NotNil(t, model.SelectedTrack)
	assert.Equal(t, testDirectPlayTargetVideo, model.SelectedTrack.Track.VideoId)
}
