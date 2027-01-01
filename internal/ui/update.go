package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/godbus/dbus/v5"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/kumneger0/yt-tracks/internal/youtube"
	"go.dalton.dog/bubbleup"
)

const (
	keyTab                                   = "tab"
	keyShiftTab                              = "shift+tab"
	keyEnter                                 = "enter"
	keyBackspace                             = "backspace"
	keyDown                                  = "down"
	keyLeft                                  = "left"
	keyRight                                 = "right"
	keyCtrlC                                 = "ctrl+c"
	noLyricsLiveMsg                          = "Lyrics are not available for live lofi streams."
	defaultSidebarFetchLimit                 = 100
	historyReportTimeout                     = 10 * time.Second
	lrclibTimeout                            = 15 * time.Second
	timeoutErrorMessage                      = "Request timed out. Please check your connection and try again."
	seekStepSeconds                          = 10.0
	seekLargeStepSeconds                     = 30.0
	mprisObjectPath          dbus.ObjectPath = "/org/mpris/MediaPlayer2"
	mprisPlayerInterface                     = "org.mpris.MediaPlayer2.Player"
	mprisSeekedSignal                        = "org.mpris.MediaPlayer2.Player.Seeked"
	mprisPropPosition                        = "Position"
	mprisPropPlaybackStatus                  = "PlaybackStatus"
	mprisPropVolume                          = "Volume"
	mprisPropMetadata                        = "Metadata"
	mprisPropShuffle                         = "Shuffle"
	mprisPropLoopStatus                      = "LoopStatus"
	mprisStatusPlaying                       = "Playing"
	mprisStatusPaused                        = "Paused"
	mprisLoopStatusNone                      = "None"
	mprisLoopStatusTrack                     = "Track"
	mprisLoopStatusPlaylist                  = "Playlist"
)

func formatUserError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, os.ErrDeadlineExceeded) ||
		connect.CodeOf(err) == connect.CodeDeadlineExceeded {
		return timeoutErrorMessage
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return timeoutErrorMessage
	}
	lowerErr := strings.ToLower(err.Error())
	if strings.Contains(lowerErr, "context deadline exceeded") || strings.Contains(lowerErr, "deadline_exceeded") {
		return timeoutErrorMessage
	}
	return err.Error()
}

type MusicMetadata struct {
	artistName []string
	title      string
	length     int64
	albumName  string
	artURL     string
}

func getMusicMetadata(music MusicMetadata) map[string]any {
	return map[string]any{
		"mpris:trackid": "/org/mpris/MediaPlayer2/" + music.title,
		"xesam:title":   music.title,
		"xesam:artist":  music.artistName,
		"xesam:length":  music.length,
		"xesam:album":   music.albumName,
		"mpris:artUrl":  music.artURL,
	}
}

func resolveTrackArtURL(track *musicpb.Song) string {
	if track == nil {
		return ""
	}
	if artURL := selectBestThumbnailURL(track.Thumbnails); artURL != "" {
		return artURL
	}
	trimmedID := strings.TrimSpace(track.VideoId)
	if trimmedID != "" {
		return "https://i.ytimg.com/vi/" + trimmedID + "/hqdefault.jpg"
	}
	return ""
}

func selectBestThumbnailURL(thumbnails []*musicpb.Thumbnail) string {
	var bestURL string
	var bestArea int64

	for _, thumb := range thumbnails {
		if thumb == nil {
			continue
		}
		trimmedURL := strings.TrimSpace(thumb.Url)
		if trimmedURL == "" {
			continue
		}
		area := int64(thumb.Width) * int64(thumb.Height)
		if bestURL == "" || area >= bestArea {
			bestURL = trimmedURL
			bestArea = area
		}
	}

	return bestURL
}

func (m Model) getSearchResultModel(searchResponse *types.SearchResponse) Model {
	dims := CalculateLayoutDimensions(&m)
	m.SearchResult = list.New(searchResponse.Items, CustomDelegate{Model: &m}, dims.MainWidth, dims.ContentHeight-4)
	m.SearchResult.SetShowTitle(false)
	removeListDefaults(&m.SearchResult)
	return m
}

func (m Model) handleAddToPlaylistMessage(msg types.AddToPlaylistMsg) (tea.Model, tea.Cmd) {
	addCmd := func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		response, err := m.YtMusicClient.AddPlaylistItems(ctx, &musicpb.AddPlaylistItemsRequest{
			PlaylistId: msg.PlaylistID,
			VideoIds:   []string{msg.TrackID},
			Duplicates: msg.Duplicates,
		})

		isDup := false
		if err != nil || response == nil || !response.Success {
			itemsRes, itemsErr := m.YtMusicClient.GetPlaylistItems(ctx, &musicpb.GetPlaylistItemsRequest{
				PlaylistId: msg.PlaylistID,
				Limit:      200,
			})
			if itemsErr == nil && itemsRes != nil {
				for _, t := range itemsRes.Tracks {
					if t.VideoId == msg.TrackID {
						isDup = true
						break
					}
				}
			}
		}

		if !msg.Duplicates && isDup {
			return types.PromptDuplicateConfirmMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
			}
		}

		if err != nil {
			slog.Error(err.Error())
			return types.AddToPlaylistResponseMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
				Success:      false,
				Err:          err,
			}
		}
		if response == nil || !response.Success {
			errStr := "Failed to add song to playlist"
			if response != nil && response.Error != "" {
				errStr = response.Error
			}
			return types.AddToPlaylistResponseMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
				Success:      false,
				Err:          fmt.Errorf("%s", errStr),
			}
		}
		return types.AddToPlaylistResponseMsg{
			PlaylistID:   msg.PlaylistID,
			PlaylistName: msg.PlaylistName,
			TrackID:      msg.TrackID,
			TrackTitle:   msg.TrackTitle,
			Status:       response.Status,
			Success:      true,
		}
	}
	return m, addCmd
}

func (m Model) handleRemoveFromPlaylistMessage(msg types.RemoveFromPlaylistMsg) (tea.Model, tea.Cmd) {
	removeCmd := func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		result, err := m.YtMusicClient.GetPlaylistItems(ctx, &musicpb.GetPlaylistItemsRequest{
			PlaylistId: msg.PlaylistID,
			Limit:      200,
		})
		if err != nil {
			return types.RemoveFromPlaylistResponseMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
				Success:      false,
				Err:          err,
			}
		}

		var setVideoID *string
		for _, track := range result.Tracks {
			if track.VideoId == msg.TrackID {
				setVideoID = &track.SetVideoId
				break
			}
		}

		if setVideoID == nil {
			return types.RemoveFromPlaylistResponseMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
				Success:      false,
				Err:          errors.New("Failed to Find the track in this playlist"),
			}
		}
		response, err := m.YtMusicClient.RemovePlaylistItems(ctx, &musicpb.RemovePlaylistItemsRequest{
			PlaylistId: msg.PlaylistID,
			Videos: []*musicpb.PlaylistItemRef{
				{
					VideoId:    msg.TrackID,
					SetVideoId: *setVideoID,
				},
			},
		})
		if err != nil {
			slog.Error(err.Error())
			return types.RemoveFromPlaylistResponseMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
				Success:      false,
				Err:          err,
			}
		}
		if response == nil || !response.Success {
			errStr := "Failed to remove song from playlist"
			if response != nil && response.Error != "" {
				errStr = response.Error
			}
			return types.RemoveFromPlaylistResponseMsg{
				PlaylistID:   msg.PlaylistID,
				PlaylistName: msg.PlaylistName,
				TrackID:      msg.TrackID,
				TrackTitle:   msg.TrackTitle,
				Success:      false,
				Err:          fmt.Errorf("%s", errStr),
			}
		}
		return types.RemoveFromPlaylistResponseMsg{
			PlaylistID:   msg.PlaylistID,
			PlaylistName: msg.PlaylistName,
			TrackID:      msg.TrackID,
			TrackTitle:   msg.TrackTitle,
			Success:      true,
		}
	}
	return m, removeCmd
}

func (m Model) handleUpdatePlaylistMessage(msg types.UpdatePlaylistMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	m.IsSearchLoading = false
	if msg.Playlist != nil {
		var playListItemSongs []list.Item
		for _, item := range msg.Playlist {
			playListItemSongs = append(playListItemSongs, *item)
		}
		m.MainViewMode = NormalMode
		m.NormalViewKind = NormalViewDefault
		m.IsSearchLoading = false
		var cmd tea.Cmd
		if m.IsOnPagination {
			m.IsOnPagination = false
			selectedPlayListItems := m.SelectedPlayListItems.Items()
			selectedPlayListItems = append(selectedPlayListItems, playListItemSongs...)
			cmd = wrapListCmd(listTargetPlaylist, m.SelectedPlayListItems.SetItems(selectedPlayListItems))
		} else {
			m.SelectedPlayListItems.ResetFilter()
			m.SelectedPlayListItems.ResetSelected()
			cmd = wrapListCmd(listTargetPlaylist, m.SelectedPlayListItems.SetItems(playListItemSongs))
			m.FocusedOn = MainView
			updateDelegate(&m)
		}
		if m.PendingContextName != "" {
			m.SelectedPlayListItems.Title = m.PendingContextName
		}
		if msg.PaginationInfo != nil {
			m.PaginationInfo = msg.PaginationInfo
		} else {
			m.PaginationInfo = nil
		}
		return m, cmd
	}
	if msg.Err != nil {
		m.IsOnPagination = false
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	dims := CalculateLayoutDimensions(&m)
	m.SelectedPlayListItems = list.New([]list.Item{}, CustomDelegate{Model: &m}, dims.MainWidth, dims.ContentHeight-4)
	m.SelectedPlayListItems.SetShowTitle(false)
	removeListDefaults(&m.SelectedPlayListItems)
	return m, nil
}

func (m Model) handleSearchAndDownloadMusicMessage(msg types.SearchAndDownloadMusicMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.playbackGen {
		if msg.Player != nil {
			_ = msg.Player.Close()
		}
		return m, nil
	}
	m.playbackPending = false
	m.pendingPausedState = nil
	if msg.Err != nil {
		slog.Error(msg.Err.Error())
		m.reconcilePlaybackFailure(msg.IsSeek)
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	if msg.Player == nil {
		return m, nil
	}
	if m.SelectedTrack == nil || m.SelectedTrack.Track == nil {
		_ = msg.Player.Close()
		return m, nil
	}
	if msg.VideoID != m.SelectedTrack.Track.VideoId {
		_ = msg.Player.Close()
		return m, nil
	}
	if msg.StreamAndDuration != nil {
		m.SelectedTrack.StreamAndDuration = msg.StreamAndDuration
		if m.SelectedTrack.Track.DurationSeconds == 0 && msg.StreamAndDuration.Duration != "" {
			if duration, err := strconv.ParseInt(msg.StreamAndDuration.Duration, 10, 64); err == nil {
				m.SelectedTrack.Track.DurationSeconds = int32(duration)
			} else {
				slog.Error(err.Error())
			}
		}
		if msg.StreamAndDuration.ViewCount > 0 {
			m.SelectedTrack.viewCount = msg.StreamAndDuration.ViewCount
		}
	}
	m.PlayerProcess = msg.Player
	m.applyPlayerVolume()
	m.applyPlaybackIntent(msg.Player)
	if msg.IsSeek {
		m.confirmSeekPlayback(msg)
	} else {
		m.hasPendingSeek = false
		m.pendingSeekTarget = 0
		m.confirmedPlayedSeconds = m.PlayedSeconds
	}
	var historyCmd tea.Cmd
	if !m.isPaused {
		historyCmd = m.recordPlaybackHistoryCmd()
	}
	if msg.IsSeek && m.SelectedTrack.initialSetupDone {
		return m, historyCmd
	}
	m.SelectedTrack.initialSetupDone = true
	var likedCmd tea.Cmd
	if m.SelectedTrack.IsYouTubeTrack() && m.YtMusicClient != nil {
		ytClient := m.YtMusicClient
		videoID := msg.VideoID
		likedCmd = func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			resp, err := ytClient.CheckUserSavedTrack(ctx, &musicpb.CheckUserSavedTrackRequest{
				VideoId: videoID,
			})
			if err != nil {
				return types.CheckUserSavedTrackResponseMsg{
					VideoID: videoID,
					Saved:   false,
					Err:     err,
				}
			}
			return types.CheckUserSavedTrackResponseMsg{
				VideoID: videoID,
				Saved:   resp.IsSaved,
				Err:     err,
			}
		}
	}

	nextTrack := m.peekNextTrack()
	var nextTrackStreamURLAndDurationCMD tea.Cmd
	if nextTrack != nil && nextTrack.IsYouTubeTrack() && m.CoreDepsPath != nil {
		if m.prefetchCancel != nil {
			m.prefetchCancel()
			m.prefetchCancel = nil
		}
		prefetchCtx, cancel := context.WithCancel(context.Background())
		m.prefetchCancel = cancel
		nextTrackStreamURLAndDurationCMD = func() tea.Msg {
			streamAndDuration, err := youtube.GetStreamURLAndDuration(prefetchCtx, nextTrack.Track.VideoId, m.CoreDepsPath.YtDlp)
			if prefetchCtx.Err() != nil {
				return nil
			}
			msg := types.NextTrackMsg{}
			msg.Result.TrackID = nextTrack.Track.VideoId

			if err != nil {
				msg.Err = err
				return msg
			}

			if streamAndDuration != nil {
				msg.Result.StreamAndDuration = *streamAndDuration
			}

			return msg
		}
	}
	return m, tea.Batch(likedCmd, historyCmd, nextTrackStreamURLAndDurationCMD)
}

func (m Model) handleNextTrackMessage(msg types.NextTrackMsg) (tea.Model, tea.Cmd) {
	m.prefetchCancel = nil

	if msg.Err != nil {
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		slog.Error(msg.Err.Error())
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}

	if msg.Result.TrackID == "" {
		return m, nil
	}

	// 1. Check and update the track in Queue
	if m.Queue != nil {
		for _, track := range m.Queue.AllTracks() {
			if track != nil && track.Track != nil && track.Track.VideoId == msg.Result.TrackID {
				track.StreamAndDuration = &msg.Result.StreamAndDuration
				m.Queue.UpdateTrack(track)
				break
			}
		}
	}

	// 2. Check and update the track in PlaybackContext
	for _, track := range m.PlaybackContext {
		if track != nil && track.Track != nil && track.Track.VideoId == msg.Result.TrackID {
			track.StreamAndDuration = &msg.Result.StreamAndDuration
			break
		}
	}

	return m, m.SyncQueueList()
}

func (m Model) handleGetLibraryMessage(msg types.GetLibraryMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	m.IsSearchLoading = false
	if msg.Err != nil {
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		slog.Error(msg.Err.Error())
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	if msg.Result == nil {
		return m, nil
	}

	var items []list.Item
	for _, s := range msg.Result.Songs {
		items = append(items, types.PlaylistTrackObject{Track: s})
	}
	for _, p := range msg.Result.Playlists {
		items = append(items, types.PlaylistItem{Playlist: p})
	}
	for _, al := range msg.Result.Albums {
		items = append(items, types.AlbumItem{Album: al})
	}
	for _, a := range msg.Result.Artists {
		items = append(items, types.FollowedArtistItem{FollowedArtist: a})
	}
	for _, c := range msg.Result.Channels {
		items = append(items, types.LibraryChannelItem{LibraryChannel: c})
	}
	for _, pod := range msg.Result.Podcasts {
		items = append(items, types.PodcastItem{Podcast: pod})
	}
	dims := CalculateLayoutDimensions(&m)
	m.SelectedPlayListItems = list.New(items, CustomDelegate{Model: &m}, dims.MainWidth, dims.ContentHeight-4)
	m.SelectedPlayListItems.Title = TitleLibrary
	m.SelectedPlayListItems.SetShowTitle(false)
	removeListDefaults(&m.SelectedPlayListItems)
	m.MainViewMode = NormalMode
	m.NormalViewKind = NormalViewDefault
	m.FocusedOn = MainView
	updateDelegate(&m)
	return m, nil
}

func (m Model) handlePlaylistDetailMessage(msg types.PlaylistDetailMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	if msg.Err != nil {
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		slog.Error(msg.Err.Error())
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	if msg.Playlist == nil {
		return m, nil
	}
	var tracks []*types.PlaylistTrackObject
	for _, track := range msg.Playlist.Tracks {
		tracks = append(tracks, &types.PlaylistTrackObject{Track: track})
	}
	gen := msg.Generation
	cmd := func() tea.Msg {
		return types.UpdatePlaylistMsg{Playlist: tracks, Generation: gen}
	}
	return m, cmd
}

func (m Model) handleUpdateHomePageContentMessage(msg types.UpdateHomePageContentMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	var items []list.Item
	contents := m.HomePageData.Sections[msg.Item.Index]
	if contents == nil {
		return m, nil
	}
	for _, content := range contents.Contents {
		items = append(items, types.HomePageContentItem{
			ItemTitle:       content.Title,
			PlaylistID:      content.PlaylistId,
			VideoID:         content.VideoId,
			BrowseID:        content.BrowseId,
			ContentType:     content.ContentType,
			Description:     content.Description,
			Artists:         content.Artists,
			DurationSeconds: content.DurationSeconds,
			Thumbnails:      content.Thumbnails,
		})
	}
	dims := CalculateLayoutDimensions(&m)
	m.HomePageList = list.New(items, CustomDelegate{Model: &m}, dims.MainWidth, dims.ContentHeight-4)
	m.HomePageList.SetShowTitle(false)
	m.IsSearchLoading = false
	removeListDefaults(&m.HomePageList)
	m.HomePageList.Title = msg.Item.Title()
	m.HomePageViewMode = HomePageContentView
	m.MainViewMode = HomePageMode
	return m, nil
}

func (m Model) handleSearchResultMessage(msg types.SearchResultMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	var alertCmd tea.Cmd
	if msg.Err != nil {
		m.IsSearchLoading = false
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		m.SearchFilter = m.searchResultFilter
		alertCmd = m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	if msg.Result == nil {
		m.IsSearchLoading = false
		return m, nil
	}
	if msg.Query != "" {
		if m.searchCache == nil {
			m.searchCache = make(map[searchCacheKey][]list.Item)
		}
		m.searchCache[searchCacheKey{query: msg.Query, filter: msg.Filter}] = slices.Clone(msg.Result.Items)
		m.searchResultQuery = msg.Query
	}
	if msg.Query != "" || msg.Filter != "" {
		m.searchResultFilter = msg.Filter
		m.SearchFilter = msg.Filter
	}
	m.MainViewMode = SearchResultMode
	model := m.getSearchResultModel(msg.Result)
	m = model
	m.focusSearchResults()
	return m, nil
}

const homePageRegionNotice = "YouTube Music may not be available in your region.\n\nIf you're in an unsupported country, connect a VPN\nand select Home in the sidebar to retry.\n\nTip: Lofi Stream still works without a VPN."

func formatHomePageError(err error) string {
	lower := strings.ToLower(err.Error())
	for _, marker := range []string{
		"not available in your country",
		"not available in your region",
		"unsupported country",
		"unsupported region",
		"not supported in your country",
		"not supported in your region",
		"geo-restricted",
		"geo restricted",
	} {
		if strings.Contains(lower, marker) {
			return homePageRegionNotice
		}
	}
	return formatUserError(err)
}

func (m Model) handleHomePageResponseMessage(msg types.HomePageResponseMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	var alertCmd tea.Cmd
	m.IsSearchLoading = false
	if msg.Err != nil {
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		slog.Error(msg.Err.Error())
		m.HomePageNotice = formatHomePageError(msg.Err)
		m.MainViewMode = HomePageMode
		alertCmd = m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	m.HomePageData = msg.Response
	var items []list.Item
	if msg.Response != nil {
		for i, section := range msg.Response.Sections {
			if strings.TrimSpace(section.Title) != "" {
				items = append(items, types.HomePageSectionItem{
					SectionTitle: section.Title,
					Index:        i,
				})
			}
		}
	}
	if len(items) == 0 {
		m.HomePageNotice = homePageRegionNotice
	} else {
		m.HomePageNotice = ""
	}

	dims := CalculateLayoutDimensions(&m)
	m.HomePageList = list.New(items, CustomDelegate{Model: &m}, dims.MainWidth, dims.ContentHeight-4)
	m.HomePageList.SetShowTitle(false)
	removeListDefaults(&m.HomePageList)
	m.HomePageList.Title = TitleHome
	m.HomePageViewMode = HomePageSectionView
	m.MainViewMode = HomePageMode
	m.FocusedOn = MainView
	updateDelegate(&m)
	return m, nil
}

func (m Model) handleRelatedSongsMessage(msg types.RelatedSongsMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		slog.Error(msg.Err.Error())
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	if msg.Related == nil || len(msg.Related.Sections) == 0 {
		slog.Error("Failed to Fetch Related Songs")
		return m, nil
	}
	var items []list.Item
	for _, section := range msg.Related.Sections {
		if section.Title != "" {
			items = append(items, types.HomePageSectionItem{SectionTitle: section.Title})
		}
		for _, content := range section.Contents {
			items = append(items, types.SongRelatedContentItem{SongRelatedContent: content})
		}
		if section.TextContent != "" {
			items = append(items, types.HomePageContentItem{
				ItemTitle:   section.Title,
				Description: section.TextContent,
			})
		}
	}
	dims := CalculateLayoutDimensions(&m)
	m.RelatedList = list.New(items, CustomDelegate{Model: &m}, dims.SidebarWidth, dims.ContentHeight)
	m.RelatedList.Title = "Related"
	removeListDefaults(&m.RelatedList)
	m.RelatedList.Title = "Related"
	m.RightColumnMode = RightColumnRelated
	return m, nil
}

func (m Model) handleLyricsMessage(msg types.LyricsMsg) (tea.Model, tea.Cmd) {
	if msg.Err != nil {
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		formattedErr := formatUserError(msg.Err)
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formattedErr)
		slog.Error(msg.Err.Error())
		m.LyricsView.SetContent(formattedErr)
		return m, alertCmd
	}
	if msg.LyricsResponse == nil || (msg.LyricsResponse.Lyrics == "" && len(msg.LyricsResponse.Lines) == 0) {
		m.LyricsView.SetContent(noLyricsStyle.Render("No lyrics found for this song."))
		m.CurrentLyrics = nil
		return m, nil
	}
	m.CurrentLyrics = msg.LyricsResponse
	m.updateLyricsView()
	return m, nil
}

func isPlaylistMessage(msg tea.Msg) bool {
	switch msg.(type) {
	case types.WatchPlaylistItemsMsg, types.CreatePlaylistMsg, types.CreatePlaylistResponseMsg,
		types.AddToPlaylistMsg, types.AddToPlaylistResponseMsg, types.RemoveFromPlaylistMsg,
		types.RemoveFromPlaylistResponseMsg, types.UpdatePlaylistMsg, types.RelatedSongsMsg,
		types.LyricsMsg, types.StartLofiStreamMsg, types.StartDirectPlayMsg,
		types.DirectPlayResolvedMsg, types.LoadLofiDirectoryMsg, types.LofiDirectoryLoadedMsg:
		return true
	default:
		return false
	}
}

func isSearchMessage(msg tea.Msg) bool {
	switch msg.(type) {
	case types.GetLibraryMsg, types.PlaylistDetailMsg, types.UpdateHomePageContentMsg,
		types.SearchAndDownloadMusicMsg, types.CheckUserSavedTrackResponseMsg,
		types.SearchingMsg, types.SearchResultMsg, types.LoadHomePageMsg,
		types.HomePageResponseMsg, types.NextTrackMsg,
		types.LikeUnlikeTrackResponseMsg:
		return true
	default:
		return false
	}
}

func isPlaybackMessage(msg tea.Msg) bool {
	switch msg.(type) {
	case types.DBusMessage, types.PlayedSecondsUpdateMsg:
		return true
	default:
		return false
	}
}

func isInputMessage(msg tea.Msg) bool {
	switch msg.(type) {
	case tea.WindowSizeMsg, tea.KeyMsg, tea.MouseMsg:
		return true
	default:
		return false
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if filterMsg, ok := msg.(listFilterMsg); ok {
		if targetList := m.listByTarget(filterMsg.target); targetList != nil && targetList.FilterState() != list.Unfiltered {
			updated, cmd := targetList.Update(filterMsg.msg)
			updated.SetSize(updated.Width(), updated.Height())
			if visible := len(updated.VisibleItems()); visible > 0 && updated.Index() >= visible {
				updated.Select(visible - 1)
			}
			*targetList = updated
			return m, wrapListCmd(filterMsg.target, cmd)
		}
		return m, nil
	}
	switch {
	case isPlaylistMessage(msg):
		return m.handlePlaylistMessage(msg)
	case isSearchMessage(msg):
		return m.handleSearchMessage(msg)
	case isPlaybackMessage(msg):
		return m.handlePlaybackMessage(msg)
	case isInputMessage(msg):
		return m.handleInputMessage(msg)
	default:
		model, cmd := updateFocusedComponent(&m, msg)
		m = model
		outAlert, outCmd := m.Alert.Update(msg)
		m.Alert = outAlert.(bubbleup.AlertModel)
		return m, tea.Batch(outCmd, cmd)
	}
}

func (m Model) handleWatchPlaylistItemsMessage(msg types.WatchPlaylistItemsMsg) (tea.Model, tea.Cmd) {
	if msg.PlaybackGen != 0 && msg.PlaybackGen != m.playbackGen {
		return m, nil
	}
	if msg.Err != nil {
		alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
		return m, alertCmd
	}
	if msg.WatchPlaylistItems == nil {
		slog.Error("Failed to fetch watch playlist items")
		return m, nil
	}
	var currentlyPlayingTrackID string
	if m.SelectedTrack != nil && m.SelectedTrack.Track != nil {
		currentlyPlayingTrackID = m.SelectedTrack.Track.VideoId
	}
	if currentlyPlayingTrackID != "" && currentlyPlayingTrackID != msg.SourceID {
		return m, nil
	}
	for _, song := range msg.WatchPlaylistItems.Tracks {
		if song.VideoId == currentlyPlayingTrackID {
			continue
		}
		track := &types.PlaylistTrackObject{Track: song}
		m.PlaybackContext = append(m.PlaybackContext, track)
		if m.originalPlaybackContext != nil {
			m.originalPlaybackContext = append(m.originalPlaybackContext, track)
		}
	}
	m.pendingWrapContext = nil
	if m.ShuffleEnabled && len(m.PlaybackContext) > 1 {
		m.applyShuffleToPlaybackContext(m.currentContextIndex())
	}
	m.PlaybackContextName = ""
	m.PlaybackContextKind = PlaybackContextDefault
	return m, m.SyncQueueList()
}

func (m Model) handlePlaylistMessage(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case types.StartLofiStreamMsg:
		return m.startLofiStream(msg.StationQuery, msg.ExactMatch)
	case types.StartDirectPlayMsg:
		return m.handleStartDirectPlay(msg.Target)
	case types.DirectPlayResolvedMsg:
		return m.handleDirectPlayResolved(msg)
	case types.LoadLofiDirectoryMsg:
		return m.startLofiDirectoryFetch()
	case types.LofiDirectoryLoadedMsg:
		return m.handleLofiDirectoryLoaded(msg)
	case types.WatchPlaylistItemsMsg:
		return m.handleWatchPlaylistItemsMessage(msg)
	case types.CreatePlaylistMsg:
		cmd := func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			response, err := m.YtMusicClient.CreatePlaylist(ctx, &musicpb.CreatePlaylistRequest{
				Title:         msg.Title,
				Description:   msg.Description,
				PrivacyStatus: msg.PrivacyStatus,
			})
			if err != nil {
				slog.Error(err.Error())
				return types.CreatePlaylistResponseMsg{Success: false, Err: err}
			}
			if response == nil {
				err := errors.New("failed to create playlist: nil response")
				slog.Error(err.Error())
				return types.CreatePlaylistResponseMsg{Success: false, Err: err}
			}
			if response.PlaylistId == "" {
				err := errors.New(response.GetError())
				slog.Error(err.Error())
				return types.CreatePlaylistResponseMsg{Success: false, Err: err}
			}
			return types.CreatePlaylistResponseMsg{Success: true, PlaylistID: response.PlaylistId}
		}
		return m, cmd
	case types.CreatePlaylistResponseMsg:
		if msg.Success {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.InfoKey, "Playlist created successfully!")
			return m, alertCmd
		} else if msg.Err != nil {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
			return m, alertCmd
		}
		return m, nil
	case types.AddToPlaylistMsg:
		return m.handleAddToPlaylistMessage(msg)
	case types.AddToPlaylistResponseMsg:
		if msg.Success {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.InfoKey, fmt.Sprintf("Added \"%s\" to %s", msg.TrackTitle, msg.PlaylistName))
			return m, alertCmd
		} else if msg.Err != nil {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
			return m, alertCmd
		}
		return m, nil
	case types.RemoveFromPlaylistMsg:
		return m.handleRemoveFromPlaylistMessage(msg)
	case types.RemoveFromPlaylistResponseMsg:
		if msg.Success {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.InfoKey, fmt.Sprintf("Removed \"%s\" from %s", msg.TrackTitle, msg.PlaylistName))
			return m, alertCmd
		} else if msg.Err != nil {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
			return m, alertCmd
		}
		return m, nil
	case types.UpdatePlaylistMsg:
		return m.handleUpdatePlaylistMessage(msg)
	case types.RelatedSongsMsg:
		return m.handleRelatedSongsMessage(msg)
	case types.LyricsMsg:
		return m.handleLyricsMessage(msg)
	default:
		return m, nil
	}
}

func (m Model) handleSearchMessage(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case types.GetLibraryMsg:
		return m.handleGetLibraryMessage(msg)
	case types.PlaylistDetailMsg:
		return m.handlePlaylistDetailMessage(msg)
	case types.UpdateHomePageContentMsg:
		return m.handleUpdateHomePageContentMessage(msg)
	case types.SearchAndDownloadMusicMsg:
		return m.handleSearchAndDownloadMusicMessage(msg)
	case types.NextTrackMsg:
		return m.handleNextTrackMessage(msg)
	case types.CheckUserSavedTrackResponseMsg:
		if m.SelectedTrack == nil || m.SelectedTrack.Track == nil || m.SelectedTrack.Track.VideoId != msg.VideoID {
			return m, nil
		}
		if msg.Err != nil {
			slog.Error(msg.Err.Error())
			alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
			return m, alertCmd
		}
		m.SelectedTrack.isLiked = msg.Saved
		return m, nil
	case types.SearchingMsg:
		m.IsSearchLoading = true
		return m, nil
	case types.SearchResultMsg:
		return m.handleSearchResultMessage(msg)
	case types.LoadHomePageMsg:
		return m.fetchHomePage()
	case types.HomePageResponseMsg:
		return m.handleHomePageResponseMessage(msg)
	case types.LikeUnlikeTrackResponseMsg:
		if msg.Err != nil {
			alertCmd := m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
			return m, alertCmd
		}
		title := strings.TrimSpace(msg.TrackTitle)
		if m.SelectedTrack != nil && m.SelectedTrack.Track != nil && m.SelectedTrack.Track.VideoId == msg.TrackID {
			m.SelectedTrack.isLiked = msg.Liked
			if title == "" {
				title = strings.TrimSpace(m.SelectedTrack.Track.Title)
			}
		}
		return m, m.Alert.NewAlertCmd(bubbleup.InfoKey, formatLikeToastMessage(title, msg.Liked))
	default:
		return m, nil
	}
}

func (m Model) handlePlaybackMessage(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case types.DBusMessage:
		model, cmd := m.handleDbusMessage(msg)
		m = model
		return m, cmd
	case types.PlayedSecondsUpdateMsg:
		if msg.Generation != 0 && msg.Generation != m.playbackGen {
			return m, nil
		}
		if m.SelectedTrack == nil || m.SelectedTrack.Track == nil || m.hasPendingSeek {
			return m, nil
		}
		oldSec := int(m.PlayedSeconds)
		m.PlayedSeconds = msg.CurrentSeconds
		m.confirmedPlayedSeconds = msg.CurrentSeconds
		if int(m.PlayedSeconds) == oldSec {
			return m, nil
		}
		if m.CurrentLyrics != nil {
			m.updateLyricsView()
		}
		totalDurationInSeconds := m.SelectedTrack.Track.DurationSeconds
		if !m.SelectedTrack.IsLive && totalDurationInSeconds > 0 && (float64(totalDurationInSeconds)-m.PlayedSeconds) < 1 {
			model, cmd := m.handleTrackEnded()
			m = model
			return m, cmd
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) handleInputMessage(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width - 4
		m.Height = msg.Height - 4
		dims := calculateLayoutDimensions(&m)
		m.LibraryWidth = dims.SidebarWidth
		m.MainViewWidth = dims.MainWidth
		m.PlayerSectionHeight = dims.InputHeight
		m.LyricsView.Width = max(dims.MainWidth-6, 10)
		m.LyricsView.Height = max(dims.ContentHeight-6, 10)
		m.UpdateListDimensions()
		return m, nil
	case tea.KeyMsg:
		if m.isFilteringActiveList() {
			keyStr := msg.String()
			if keyStr == keyCtrlC {
				return m.handleActionKey(keyCtrlC)
			}
			if activeList := m.focusedList(); activeList != nil && activeList.FilterValue() == "" &&
				(keyStr == keyEnter || keyStr == "up" || keyStr == keyDown) {
				activeList.ResetFilter()
				return m, nil
			}
			return m.updateFocusedAndAlert(msg)
		}
		model, cmd, consumed := m.handleKeyPress(msg)
		m = model
		if cmd != nil {
			var searchCmd tea.Cmd
			if m.FocusedOn == SearchBar {
				m.Search, searchCmd = m.Search.Update(msg)
			}
			return m, tea.Batch(cmd, searchCmd)
		}
		if consumed {
			outAlert, alertCmd := m.Alert.Update(msg)
			m.Alert = outAlert.(bubbleup.AlertModel)
			return m, alertCmd
		}
		return m.updateFocusedAndAlert(msg)
	case tea.MouseMsg:
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			if target, ok := hitTestSearchFilterTab(&m, msg.X, msg.Y); ok {
				return m.selectSearchFilter(target)
			}
		}
		x := msg.X
		y := msg.Y
		if x > m.LibraryWidth && x <= (m.LibraryWidth+m.MainViewWidth) && y <= (m.Height-m.PlayerSectionHeight) {
			if m.MainViewMode == LyricsMode && m.FocusedOn != SearchBar {
				lyricsModel, cmd := m.LyricsView.Update(msg)
				m.LyricsView = lyricsModel
				return m, cmd
			}
		}
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) handleDbusMessage(msg types.DBusMessage) (Model, tea.Cmd) {
	switch msg.MessageType {
	case types.NextTrack:
		model, cmd := m.handleMusicChange(true)
		m = model
		return m, cmd
	case types.PreviousTrack:
		model, cmd := m.handleMusicChange(false)
		m = model
		return m, cmd
	case types.PlayPause:
		model, cmd := m.HandleMusicPausePlay()
		m = model
		return m, cmd
	case types.Play:
		return m.HandleMusicPlay()
	case types.Pause:
		return m.HandleMusicPause()
	case types.SetShuffle:
		return m.setShuffle(msg.Shuffle)
	case types.SetLoopStatus:
		mode, ok := repeatModeFromMPRISLoopStatus(msg.LoopStatus)
		if !ok {
			return m, nil
		}
		return m.setRepeatMode(mode)
	}
	return m, nil
}

func (m Model) handlePagination(listModel *list.Model, currentIndex *int) (Model, tea.Cmd) {
	if listModel == nil {
		return m, nil
	}
	if currentIndex == nil {
		index := listModel.GlobalIndex()
		currentIndex = &index
	}
	totalItems := listModel.Items()
	if *currentIndex+5 >= len(totalItems) && m.PaginationInfo != nil && m.PaginationInfo.Next != "" {
		if m.IsOnPagination {
			return m, nil
		}
		m.IsOnPagination = true
		var paginationInfo *types.PaginationInfo
		paginationInfo = m.PaginationInfo
		return m, getNextPageItems(&m, paginationInfo)
	}
	return m, nil
}

func (m Model) handleKeyPress(msg tea.KeyMsg) (Model, tea.Cmd, bool) {
	key := msg.String()

	switch key {
	case "ctrl+t":
		model, cmd := m.handleCreatePlaylistKey()
		return model, cmd, false
	case "ctrl+p":
		model, cmd := m.openPlaylistManagementModal()
		return model, cmd, false
	case "?":
		model, cmd := m.handleHelpKey()
		return model, cmd, false
	case keyDown, "j":
		model, cmd := m.handleVerticalNavigationKey(msg, true)
		return model, cmd, false
	case "up", "k":
		model, cmd := m.handleVerticalNavigationKey(msg, false)
		return model, cmd, false
	case "ctrl+k":
		model, cmd := m.handleSearchFocusKey()
		return model, cmd, false
	case "esc", "escape":
		model, cmd := m.handleEscapeKey()
		return model, cmd, true
	case keyBackspace:
		consumed := m.FocusedOn != SearchBar
		model, cmd := m.handleBackspaceKey()
		return model, cmd, consumed
	case "a", "r", "s", "ctrl+l", "l", " ", "b", "n", "+", "=", "-", "m", keyLeft, keyRight, "shift+left", "shift+right", "ctrl+q", "q", keyCtrlC:
		model, cmd := m.handleActionKey(key)
		return model, cmd, false
	case keyTab:
		model := changeFocusMode(&m, false)
		return model, nil, false
	case keyShiftTab:
		model := changeFocusMode(&m, true)
		return model, nil, false
	case keyEnter:
		model, cmd := m.handleEnterKey()
		return model, cmd, false
	default:
		return m.handleSearchFilterKey(key)
	}
}

func (m Model) handleHelpKey() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		return m, nil
	}
	return m, func() tea.Msg {
		return types.OpenModalMsg{ModalType: types.ModalTypeHelp}
	}
}

func (m Model) handleCreatePlaylistKey() (Model, tea.Cmd) {
	openCreatePlaylistModal := func() tea.Msg {
		return types.OpenModalMsg{
			ModalType: types.ModalTypeCreatePlaylist,
		}
	}
	return m, openCreatePlaylistModal
}

func (m Model) handleVerticalNavigationKey(msg tea.KeyMsg, isDown bool) (Model, tea.Cmd) {
	if m.MainViewMode == LyricsMode && m.FocusedOn == MainView {
		var cmd tea.Cmd
		m.LyricsView, cmd = m.LyricsView.Update(msg)
		return m, cmd
	}
	if m.FocusedOn != MainView && m.FocusedOn != QueueList {
		return m, nil
	}
	if m.MainViewMode == HomePageMode {
		return m, nil
	}
	if isDown {
		listModel := getListItemForMusicToChoose(&m, m.FocusedOn)
		return m.handlePagination(listModel, nil)
	}
	return m, nil
}

func (m Model) handleSearchFocusKey() (Model, tea.Cmd) {
	m.FocusedOn = SearchBar
	return m, m.Search.Focus()
}

func (m Model) handleSearchFilterKey(key string) (Model, tea.Cmd, bool) {
	if key == "ctrl+f" {
		if m.FocusedOn == SearchBar {
			return m.cycleSearchBarFilter(), nil, true
		}
		if m.FocusedOn == MainView && m.MainViewMode == SearchResultMode {
			model, cmd := m.selectSearchFilter(nextSearchFilter(m.SearchFilter, 1))
			return model, cmd, true
		}
		return m, nil, false
	}
	if m.FocusedOn != MainView || m.MainViewMode != SearchResultMode {
		return m, nil, false
	}
	switch key {
	case "f":
		model, cmd := m.selectSearchFilter(nextSearchFilter(m.SearchFilter, 1))
		return model, cmd, true
	case "F":
		model, cmd := m.selectSearchFilter(nextSearchFilter(m.SearchFilter, -1))
		return model, cmd, true
	default:
		if target, ok := searchFilterForDigitKey(key); ok {
			model, cmd := m.selectSearchFilter(target)
			return model, cmd, true
		}
		return m, nil, false
	}
}

func (m Model) handleBackspaceKey() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar || m.MainViewMode == LyricsMode {
		return m, nil
	}
	return m.navigateBack()
}

func (m Model) handleEscapeKey() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		if m.MainViewMode == SearchResultMode && !m.IsSearchLoading {
			m.SearchFilter = m.searchResultFilter
		}
		m.Search.Blur()
		m.FocusedOn = SideView
		return m, nil
	}
	if activeList := m.focusedList(); activeList != nil && activeList.IsFiltered() {
		activeList.ResetFilter()
		return m, nil
	}
	if m.MainViewMode == LyricsMode {
		return m, nil
	}
	return m.navigateBack()
}

func (m Model) handleActionKey(key string) (Model, tea.Cmd) {
	switch key {
	case "a":
		return m.addMusicToQueue()
	case "r":
		if m.FocusedOn == QueueList {
			return m.removeTrackFromQueue()
		}
		return m.cycleRepeatMode()
	case "s":
		return m.toggleShuffle()
	case "ctrl+l":
		return m.toggleLyricsMode()
	case "l":
		return m.handleLikeTrack()
	case " ":
		if m.FocusedOn == SearchBar {
			return m, nil
		}
		return m.HandleMusicPausePlay()
	case "b":
		if m.FocusedOn != Player {
			return m, nil
		}
		return m.handleMusicChange(false)
	case "n":
		if m.FocusedOn != Player {
			return m, nil
		}
		return m.handleMusicChange(true)
	case "+", "=":
		return m.adjustVolume(volumeStep)
	case "-":
		return m.adjustVolume(-volumeStep)
	case "m":
		return m.toggleMute()
	case keyLeft:
		return m.seekTrack(-seekStepSeconds)
	case keyRight:
		return m.seekTrack(seekStepSeconds)
	case "shift+left":
		return m.seekTrack(-seekLargeStepSeconds)
	case "shift+right":
		return m.seekTrack(seekLargeStepSeconds)
	case "ctrl+q":
		if m.FocusedOn != QueueList {
			return m, nil
		}
		m.toggleRightColumnMode()
		return m, nil
	case "q", keyCtrlC:
		if m.FocusedOn == SearchBar {
			return m, nil
		}
		if m.playbackCancel != nil {
			m.playbackCancel()
			m.playbackCancel = nil
		}
		if m.navigationCancel != nil {
			m.navigationCancel()
			m.navigationCancel = nil
		}
		if m.prefetchCancel != nil {
			m.prefetchCancel()
			m.prefetchCancel = nil
		}
		m.cancelLyrics()
		if m.PlayerProcess != nil {
			err := m.PlayerProcess.Close()
			if err != nil {
				slog.Error(err.Error())
			}
			m.PlayerProcess = nil
		}
		m.SessionPersister.Flush()
		return m, tea.Quit
	default:
		return m, nil
	}
}

func (m *Model) removeTrackFromQueue() (Model, tea.Cmd) {
	var cmd tea.Cmd
	showRelated := m.isShowingRelated()
	if m.FocusedOn == QueueList && !showRelated {
		shouldIRemoveFromPlaybackContext := true
		if m.Queue != nil && m.Queue.Len() > 0 {
			selectedIdx := m.QueueList.GlobalIndex()
			userQueueTracks := m.Queue.AllTracks()
			trackIdx := selectedIdx - 1
			if trackIdx >= 0 && trackIdx < len(userQueueTracks) {
				shouldIRemoveFromPlaybackContext = false
				m.Queue.RemoveTrackAtIndex(trackIdx)
				cmd = m.SyncQueueList()
			}
		}

		if shouldIRemoveFromPlaybackContext {
			if removed := m.selectedContextTrackFromQueueList(); removed != nil {
				m.removeContextTrackPointer(removed)
				cmd = m.SyncQueueList()
			}
		}
		return *m, cmd
	}
	return *m, nil
}

func (m *Model) selectedContextTrackFromQueueList() *types.PlaylistTrackObject {
	selectedTrack, ok := m.QueueList.SelectedItem().(types.PlaylistTrackObject)
	if !ok || selectedTrack.Track == nil {
		return nil
	}
	order, startIdx, ok := m.contextPreviewOrder()
	if !ok {
		return nil
	}
	selectedRow := m.QueueList.GlobalIndex()
	headerOffset := 1
	if m.Queue != nil && m.Queue.Len() > 0 {
		headerOffset += m.Queue.Len() + 1
	}
	orderIdx := startIdx + (selectedRow - headerOffset)
	if orderIdx >= startIdx && orderIdx < len(order) && order[orderIdx] != nil &&
		trackVideoID(order[orderIdx]) == selectedTrack.Track.VideoId {
		return order[orderIdx]
	}
	if idx := slices.IndexFunc(m.PlaybackContext, func(track *types.PlaylistTrackObject) bool {
		return trackVideoID(track) == selectedTrack.Track.VideoId
	}); idx >= 0 {
		return m.PlaybackContext[idx]
	}
	return nil
}

func (m *Model) removeContextTrackPointer(removed *types.PlaylistTrackObject) {
	if m.savedPendingContextTrack == removed {
		if idx := slices.Index(m.originalPlaybackContext, removed); idx >= 0 && idx+1 < len(m.originalPlaybackContext) {
			m.savedPendingContextTrack = m.originalPlaybackContext[idx+1]
		} else {
			m.savedPendingContextTrack = nil
		}
	}
	if len(m.originalPlaybackContext) > 0 {
		m.originalPlaybackContext = slices.DeleteFunc(slices.Clone(m.originalPlaybackContext), func(track *types.PlaylistTrackObject) bool {
			return track == removed
		})
	}
	if len(m.pendingWrapContext) > 0 {
		m.pendingWrapContext = slices.DeleteFunc(slices.Clone(m.pendingWrapContext), func(track *types.PlaylistTrackObject) bool {
			return track == removed
		})
	}
	if itemIndex := slices.Index(m.PlaybackContext, removed); itemIndex >= 0 {
		m.PlaybackContext = slices.Delete(slices.Clone(m.PlaybackContext), itemIndex, itemIndex+1)
		if itemIndex < m.PlaylistContextIndex {
			m.PlaylistContextIndex--
		}
	}
}

func (m *Model) openPlaylistManagementModal() (Model, tea.Cmd) {
	trackID, trackTitle := m.getCurrentSelectedTrack()
	if trackID == "" {
		return *m, nil
	}
	openAddToPlaylistCmd := func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		userPlaylists, err := m.YtMusicClient.GetUserPlaylists(ctx, &musicpb.GetUserPlaylistsRequest{Limit: 100})
		if err != nil {
			return types.OpenAddToPlaylistModalMsg{
				TrackID:    trackID,
				TrackTitle: trackTitle,
				Err:        err,
			}
		}
		var pls []*musicpb.Playlist
		if userPlaylists != nil {
			pls = userPlaylists.Playlists
		}
		return types.OpenAddToPlaylistModalMsg{
			TrackID:    trackID,
			TrackTitle: trackTitle,
			Playlists:  pls,
		}
	}
	return *m, tea.Batch(
		tea.Sequence(
			func() tea.Msg {
				return types.OpenAddToPlaylistLoadingMsg{
					TrackID:    trackID,
					TrackTitle: trackTitle,
				}
			},
			func() tea.Msg {
				return types.OpenModalMsg{ModalType: types.ModalTypePlaylistManagement}
			},
		),
		openAddToPlaylistCmd,
	)
}

func formatLikeToastMessage(title string, liked bool) string {
	trimmedTitle := strings.TrimSpace(title)
	if liked {
		if trimmedTitle != "" {
			return fmt.Sprintf("Added \"%s\" to liked songs", trimmedTitle)
		}
		return "Added song to liked songs"
	}
	if trimmedTitle != "" {
		return fmt.Sprintf("Removed \"%s\" from liked songs", trimmedTitle)
	}
	return "Removed song from liked songs"
}

func (m *Model) handleLikeTrack() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		return *m, nil
	}
	if m.SelectedTrack != nil && m.SelectedTrack.IsYouTubeTrack() {
		trackID := m.SelectedTrack.Track.VideoId
		trackTitle := m.SelectedTrack.Track.Title
		shouldRemove := m.SelectedTrack.isLiked
		targetLikedState := !shouldRemove

		cmd := func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, err := m.YtMusicClient.SaveRemoveTrack(ctx, &musicpb.SaveRemoveTrackRequest{
				VideoIds: []string{trackID},
				IsRemove: shouldRemove,
			})
			if err != nil {
				slog.Error(err.Error())
			}
			return types.LikeUnlikeTrackResponseMsg{
				TrackID:    trackID,
				TrackTitle: trackTitle,
				Liked:      targetLikedState,
				Err:        err,
			}
		}
		return *m, cmd
	}
	return *m, nil
}

func getNextPageItems(model *Model, paginationInfo *types.PaginationInfo) tea.Cmd {
	gen := model.navigationGen
	switch paginationInfo.NextPageURLType {
	case types.NextPageURLTypePlaylistTracks:
		return func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			playlistItems, err := model.YtMusicClient.GetPlaylistItems(ctx, &musicpb.GetPlaylistItemsRequest{
				PlaylistId: paginationInfo.NextItemID,
				Limit:      100,
			})
			if err != nil {
				return types.UpdatePlaylistMsg{
					Playlist:   nil,
					Err:        err,
					Generation: gen,
				}
			}
			var tracks []*types.PlaylistTrackObject
			for _, track := range playlistItems.Tracks {
				tracks = append(tracks, &types.PlaylistTrackObject{
					Track: track,
				})
			}
			return types.UpdatePlaylistMsg{
				Playlist:       tracks,
				Err:            nil,
				PaginationInfo: paginationInfo,
				Generation:     gen,
			}
		}
	case types.NextPageURLTypeUserSavedItems:
		return func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			userSavedTracks, err := model.YtMusicClient.GetUserSavedTracks(ctx, &musicpb.GetUserSavedTracksRequest{
				Limit: 100,
			})
			if err != nil {
				return types.UpdatePlaylistMsg{
					Playlist:   nil,
					Err:        err,
					Generation: gen,
				}
			}
			var playlistItems []*types.PlaylistTrackObject
			for _, item := range userSavedTracks.Tracks {
				playlistItems = append(playlistItems, &types.PlaylistTrackObject{
					Track: item,
				})
			}
			return types.UpdatePlaylistMsg{
				Playlist:       playlistItems,
				Err:            nil,
				PaginationInfo: paginationInfo,
				Generation:     gen,
			}
		}
	}
	return nil
}

type lrclibQuery struct {
	videoID     string
	trackName   string
	albumName   string
	artistName  string
	durationSec int32
}

func (m *Model) cancelNavigation() {
	m.navigationGen++
	m.IsSearchLoading = false
	if m.navigationCancel != nil {
		m.navigationCancel()
		m.navigationCancel = nil
	}
}

func stampNavGeneration(msg tea.Msg, gen uint64) tea.Msg {
	switch typed := msg.(type) {
	case types.UpdatePlaylistMsg:
		typed.Generation = gen
		return typed
	case types.PlaylistDetailMsg:
		typed.Generation = gen
		return typed
	default:
		return msg
	}
}

func (m *Model) cancelLyrics() {
	if m.lyricsCancel != nil {
		m.lyricsCancel()
		m.lyricsCancel = nil
	}
}

func (m Model) toggleLyricsMode() (Model, tea.Cmd) {
	if m.MainViewMode == LyricsMode {
		returnMode := m.lyricsReturnMode
		if returnMode == "" || returnMode == LyricsMode {
			returnMode = NormalMode
		}
		m.MainViewMode = returnMode
		m.lyricsReturnMode = ""
		m.cancelLyrics()
		return m, nil
	}
	return m.getMusicLyrics()
}

func (m Model) getMusicLyrics() (Model, tea.Cmd) {
	m.cancelLyrics()
	if m.MainViewMode != LyricsMode {
		m.lyricsReturnMode = m.MainViewMode
	}
	m.MainViewMode = LyricsMode
	m.FocusedOn = MainView
	if m.SelectedTrack == nil || m.SelectedTrack.Track == nil {
		m.LyricsView.SetContent(noLyricsStyle.Render("No track selected."))
		return m, nil
	}
	if m.SelectedTrack.IsLive {
		m.LyricsView.SetContent(noLyricsStyle.Render(noLyricsLiveMsg))
		return m, nil
	}

	m.LyricsView.SetContent("  ⟳ Loading lyrics...")
	query := lrclibQuery{
		videoID:     m.SelectedTrack.Track.VideoId,
		trackName:   m.SelectedTrack.Track.Title,
		albumName:   m.SelectedTrack.Track.Album,
		durationSec: m.SelectedTrack.Track.DurationSeconds,
	}
	if len(m.SelectedTrack.Track.Artists) > 0 {
		query.artistName = m.SelectedTrack.Track.Artists[0].Name
	}

	ytClient := m.YtMusicClient
	lyricsCtx, cancel := context.WithCancel(context.Background())
	m.lyricsCancel = cancel

	lyricsCmd := func() tea.Msg {
		defer cancel()

		var backendResp *musicpb.GetLyricsResponse
		lyricsResponse, err := ytClient.GetLyrics(lyricsCtx, &musicpb.GetLyricsRequest{
			VideoId:    query.videoID,
			Timestamps: true,
		})
		if lyricsCtx.Err() != nil {
			return nil
		}
		if err == nil && lyricsResponse != nil {
			backendResp = lyricsResponse
		}

		if err != nil {
			slog.Debug("backend GetLyrics failed", "videoId", query.videoID, "err", err)
		}

		if backendResp != nil && backendResp.HasTimestamps && len(backendResp.Lines) > 0 {
			return types.LyricsMsg{LyricsResponse: backendResp}
		}

		lrclibResp := fetchLrclib(lyricsCtx, query)
		if lyricsCtx.Err() != nil {
			return nil
		}

		if lrclibResp != nil && lrclibResp.SyncedLyrics != "" {
			lines := parseSyncedLyrics(lrclibResp.SyncedLyrics)
			if len(lines) > 0 {
				return types.LyricsMsg{
					LyricsResponse: &musicpb.GetLyricsResponse{
						HasTimestamps: true,
						Lines:         lines,
						Source:        "lrclib.net",
					},
				}
			}
		}

		if backendResp != nil && backendResp.Lyrics != "" {
			return types.LyricsMsg{LyricsResponse: backendResp}
		}

		if lrclibResp != nil && lrclibResp.PlainLyrics != "" {
			return types.LyricsMsg{
				LyricsResponse: &musicpb.GetLyricsResponse{
					Lyrics: lrclibResp.PlainLyrics,
					Source: "lrclib.net",
				},
			}
		}

		return types.LyricsMsg{LyricsResponse: nil, Err: err}
	}

	return m, lyricsCmd
}

type lrclibResponse struct {
	SyncedLyrics string `json:"syncedLyrics"`
	PlainLyrics  string `json:"plainLyrics"`
}

func fetchLrclib(ctx context.Context, query lrclibQuery) *lrclibResponse {
	params := url.Values{}
	params.Add("track_name", query.trackName)
	if query.albumName != "" {
		params.Add("album_name", query.albumName)
	}
	if query.artistName != "" {
		params.Add("artist_name", query.artistName)
	}
	if query.durationSec > 0 {
		params.Add("duration", strconv.FormatInt(int64(query.durationSec), 10))
	}

	reqCtx, reqCancel := context.WithTimeout(ctx, lrclibTimeout)
	defer reqCancel()

	req, err := http.NewRequestWithContext(reqCtx, "GET", "https://lrclib.net/api/get?"+params.Encode(), nil)
	if err != nil {
		slog.Debug("lrclib NewRequest error", "err", err)
		return nil
	}
	req.Header.Set("User-Agent", "yt-tracks/1.0")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Debug("lrclib request failed", "err", err)
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Debug("lrclib non-200 status code", "status", resp.StatusCode)
		return nil
	}

	limitedReader := io.LimitReader(resp.Body, 512*1024)
	data, err := io.ReadAll(limitedReader)
	if err != nil {
		slog.Debug("lrclib read body error", "err", err)
		return nil
	}

	var result lrclibResponse
	if err := json.Unmarshal(data, &result); err != nil {
		slog.Debug("lrclib unmarshal error", "err", err)
		return nil
	}
	return &result
}

func parseSyncedLyrics(synced string) []*musicpb.LyricLine {
	var lines []*musicpb.LyricLine
	for rawLine := range strings.SplitSeq(synced, "\n") {
		rawLine = strings.TrimSpace(rawLine)
		if rawLine == "" || !strings.HasPrefix(rawLine, "[") {
			continue
		}
		closeBracket := strings.Index(rawLine, "]")
		if closeBracket == -1 {
			continue
		}
		timestamp := rawLine[1:closeBracket]
		text := strings.TrimSpace(rawLine[closeBracket+1:])

		millis, ok := parseLRCTimestamp(timestamp)
		if !ok {
			continue
		}
		lines = append(lines, &musicpb.LyricLine{
			Text:      text,
			StartTime: millis,
		})
	}
	for i := 0; i < len(lines)-1; i++ {
		lines[i].EndTime = lines[i+1].StartTime
	}
	return lines
}

func parseLRCTimestamp(ts string) (int32, bool) {
	parts := strings.Split(ts, ":")
	if len(parts) != 2 {
		return 0, false
	}
	if strings.HasPrefix(parts[0], "-") {
		return 0, false
	}
	minutes, err := strconv.Atoi(parts[0])
	if err != nil || minutes < 0 {
		return 0, false
	}
	secParts := strings.Split(parts[1], ".")
	if len(secParts) > 2 {
		return 0, false
	}
	if strings.HasPrefix(secParts[0], "-") {
		return 0, false
	}
	seconds, err := strconv.Atoi(secParts[0])
	if err != nil || seconds < 0 || seconds >= 60 {
		return 0, false
	}
	var fracMs int
	if len(secParts) == 2 {
		frac := secParts[1]
		if len(frac) == 0 || len(frac) > 3 || strings.HasPrefix(frac, "-") {
			return 0, false
		}
		fracVal, err := strconv.Atoi(frac)
		if err != nil || fracVal < 0 {
			return 0, false
		}
		switch len(frac) {
		case 1:
			fracMs = fracVal * 100
		case 2:
			fracMs = fracVal * 10
		case 3:
			fracMs = fracVal
		}
	}

	return int32(minutes*60000 + seconds*1000 + fracMs), true
}

func (m *Model) toggleRightColumnMode() {
	if m.RightColumnMode == RightColumnRelated || m.RightColumnMode == "" {
		m.RightColumnMode = RightColumnQueue
	} else {
		m.RightColumnMode = RightColumnRelated
		if len(m.RelatedList.Items()) > 0 {
			m.RelatedList.Select(0)
		}
	}
}

func (m *Model) updateLyricsView() {
	if m.CurrentLyrics == nil {
		return
	}

	activeStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#A855F7"))
	inactiveStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#A1A1AA"))
	sourceStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("#71717A")).Italic(true)

	switch {
	case m.CurrentLyrics.HasTimestamps && len(m.CurrentLyrics.Lines) > 0:
		currentMS := max(int32(m.PlayedSeconds*1000)-750, 0)
		activeIdx := -1

		for i, line := range m.CurrentLyrics.Lines {
			if line.StartTime <= currentMS {
				activeIdx = i
			} else {
				break
			}
		}

		if activeIdx < 0 && len(m.CurrentLyrics.Lines) > 0 {
			activeIdx = 0
		}

		var lines []string
		for i, line := range m.CurrentLyrics.Lines {
			if i == activeIdx {
				lines = append(lines, activeStyle.Render("▶ "+line.Text))
			} else {
				lines = append(lines, inactiveStyle.Render("  "+line.Text))
			}
		}

		lyricsText := strings.Join(lines, "\n")
		if m.CurrentLyrics.Source != "" {
			lyricsText = lyricsText + "\n\n" + sourceStyle.Render(m.CurrentLyrics.Source)
		}

		m.LyricsView.SetContent(lyricsText)

		if activeIdx >= 0 && m.LyricsView.Height > 0 {
			targetOffset := max(activeIdx-(m.LyricsView.Height/2), 0)
			m.LyricsView.SetYOffset(targetOffset)
		}
	case m.CurrentLyrics.Lyrics != "":
		lyricsText := m.CurrentLyrics.Lyrics
		if m.CurrentLyrics.Source != "" {
			lyricsText = lyricsText + "\n\n" + sourceStyle.Render(m.CurrentLyrics.Source)
		}
		m.LyricsView.SetContent(lyricsText)
	default:
		m.LyricsView.SetContent(noLyricsStyle.Render("No lyrics available for this song."))
	}
}

func (m Model) peekNextTrack() *types.PlaylistTrackObject {
	if m.RepeatMode == RepeatOne {
		return nil
	}
	if m.Queue != nil && m.Queue.Len() > 0 {
		return m.Queue.Current()
	}

	if len(m.PlaybackContext) > 0 {
		idx := m.PlaylistContextIndex
		if idx >= 0 && idx < len(m.PlaybackContext) &&
			m.SelectedTrack != nil && m.SelectedTrack.Track != nil &&
			m.PlaybackContext[idx].Track != nil &&
			m.SelectedTrack.Track.VideoId == m.PlaybackContext[idx].Track.VideoId {
			idx++
		}
		if idx >= len(m.PlaybackContext) {
			if m.RepeatMode != RepeatAll {
				return nil
			}
			if m.ShuffleEnabled {
				if len(m.pendingWrapContext) > 0 {
					return m.pendingWrapContext[0]
				}
				return nil
			}
			idx = 0
		}
		if idx >= 0 {
			return m.PlaybackContext[idx]
		}
	}

	if len(m.PlayHistory) > 0 {
		nextIdx := m.PlayHistoryIndex + 1
		if nextIdx < len(m.PlayHistory) {
			return m.PlayHistory[nextIdx]
		}
		if m.RepeatMode == RepeatAll {
			return m.PlayHistory[0]
		}
	}

	return nil
}

func (m *Model) currentContextIndex() int {
	if m.SelectedTrack == nil || m.SelectedTrack.Track == nil {
		return -1
	}
	videoID := m.SelectedTrack.Track.VideoId
	if idx := m.PlaylistContextIndex; idx >= 0 && idx < len(m.PlaybackContext) &&
		m.PlaybackContext[idx] != nil && m.PlaybackContext[idx].Track != nil && m.PlaybackContext[idx].Track.VideoId == videoID {
		return idx
	}
	for idx, track := range m.PlaybackContext {
		if track != nil && track.Track != nil && track.Track.VideoId == videoID {
			return idx
		}
	}
	return -1
}

func (r RepeatMode) toMPRISLoopStatus() string {
	switch r {
	case RepeatOne:
		return mprisLoopStatusTrack
	case RepeatAll:
		return mprisLoopStatusPlaylist
	default:
		return mprisLoopStatusNone
	}
}

func repeatModeFromMPRISLoopStatus(status string) (RepeatMode, bool) {
	switch status {
	case mprisLoopStatusNone:
		return RepeatOff, true
	case mprisLoopStatusTrack:
		return RepeatOne, true
	case mprisLoopStatusPlaylist:
		return RepeatAll, true
	default:
		return RepeatOff, false
	}
}

func (m *Model) setMPRISShuffle(enabled bool) {
	if dbusErr := m.DBusConn.setProperty(mprisPropShuffle, enabled); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
}

func (m *Model) setMPRISLoopStatus(mode RepeatMode) {
	if dbusErr := m.DBusConn.setProperty(mprisPropLoopStatus, mode.toMPRISLoopStatus()); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
}

func (m Model) toggleShuffle() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		return m, nil
	}
	return m.setShuffle(!m.ShuffleEnabled)
}

func (m Model) setShuffle(enabled bool) (Model, tea.Cmd) {
	if m.ShuffleEnabled == enabled {
		m.setMPRISShuffle(m.ShuffleEnabled)
		return m, nil
	}
	m.ShuffleEnabled = enabled
	label := "Shuffle: Off"
	if m.ShuffleEnabled {
		label = "Shuffle: On"
		m.applyShuffleToPlaybackContext(m.currentContextIndex())
	} else {
		m.restorePlaybackContextOrder()
	}
	m.setMPRISShuffle(m.ShuffleEnabled)
	return m, tea.Batch(m.SyncQueueList(), m.Alert.NewAlertCmd(bubbleup.InfoKey, label), m.persistSessionCmd())
}

func (m Model) cycleRepeatMode() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		return m, nil
	}
	var next RepeatMode
	switch m.RepeatMode {
	case RepeatOff:
		next = RepeatAll
	case RepeatAll:
		next = RepeatOne
	default:
		next = RepeatOff
	}
	return m.setRepeatMode(next)
}

func (m Model) setRepeatMode(mode RepeatMode) (Model, tea.Cmd) {
	if m.RepeatMode == mode {
		m.setMPRISLoopStatus(m.RepeatMode)
		return m, nil
	}
	m.pendingWrapContext = nil
	m.RepeatMode = mode
	var label string
	switch m.RepeatMode {
	case RepeatAll:
		label = "Repeat: All"
	case RepeatOne:
		label = "Repeat: One"
	default:
		label = "Repeat: Off"
	}
	m.setMPRISLoopStatus(m.RepeatMode)
	return m, tea.Batch(m.SyncQueueList(), m.Alert.NewAlertCmd(bubbleup.InfoKey, label), m.persistSessionCmd())
}

func (m Model) adjustVolume(delta int) (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		return m, nil
	}
	prevVol := m.currentVolume()
	prevMuted := m.IsMuted
	if delta > 0 && m.IsMuted {
		m.IsMuted = false
	}
	nextVol := config.ClampVolume(prevVol + delta)
	m.Volume = &nextVol
	m.applyPlayerVolume()
	if nextVol == prevVol && m.IsMuted == prevMuted {
		return m, nil
	}
	return m, m.persistSessionCmd()
}

func (m Model) toggleMute() (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar {
		return m, nil
	}
	vol := m.currentVolume()
	m.Volume = &vol
	m.IsMuted = !m.IsMuted
	m.applyPlayerVolume()
	return m, m.persistSessionCmd()
}

func (m *Model) applyPlayerVolume() {
	vol := m.effectiveVolumeFloat()
	if m.PlayerProcess != nil {
		m.PlayerProcess.SetVolume(vol)
	}
	if dbusErr := m.DBusConn.setProperty(mprisPropVolume, vol); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
}

func (m *Model) setMPRISPlaybackStatus(status string) {
	if dbusErr := m.DBusConn.setProperty(mprisPropPlaybackStatus, status); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
}

func (m *Model) setMPRISPosition(seconds float64) {
	if dbusErr := m.DBusConn.setProperty(mprisPropPosition, int64(seconds*1_000_000)); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
}

func (m *Model) emitMPRISSeeked(seconds float64) {
	if dbusErr := m.DBusConn.emitSignal(mprisObjectPath, mprisSeekedSignal, int64(seconds*1_000_000)); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
}

func (m *Model) applyPlaybackIntent(player *types.Player) {
	if player == nil {
		return
	}
	if m.isPaused {
		player.Pause()
		m.setMPRISPlaybackStatus(mprisStatusPaused)
		return
	}
	if player.HasControls() && !player.IsPlaying() {
		player.Play()
	}
	m.setMPRISPlaybackStatus(mprisStatusPlaying)
}

func (m *Model) confirmSeekPlayback(msg types.SearchAndDownloadMusicMsg) {
	confirmedPos := m.PlayedSeconds
	switch {
	case m.hasPendingSeek:
		confirmedPos = m.pendingSeekTarget
	case msg.StartOffsetSeconds > 0:
		confirmedPos = msg.StartOffsetSeconds
	}
	m.hasPendingSeek = false
	m.pendingSeekTarget = 0
	m.PlayedSeconds = confirmedPos
	m.confirmedPlayedSeconds = confirmedPos
	m.setMPRISPosition(confirmedPos)
	m.emitMPRISSeeked(confirmedPos)
	if m.CurrentLyrics != nil {
		m.updateLyricsView()
	}
}

func (m *Model) reconcilePlaybackFailure(isSeek bool) {
	if isSeek || m.hasPendingSeek {
		m.PlayedSeconds = m.confirmedPlayedSeconds
		m.hasPendingSeek = false
		m.pendingSeekTarget = 0
		if m.CurrentLyrics != nil {
			m.updateLyricsView()
		}
	}
	m.isPaused = true
	m.setMPRISPosition(m.confirmedPlayedSeconds)
	m.setMPRISPlaybackStatus(mprisStatusPaused)
}

func clampSeekTarget(currentSeconds, deltaSeconds float64, durationSeconds int32) float64 {
	target := max(currentSeconds+deltaSeconds, 0)
	if durationSeconds > 0 {
		maxSeek := max(float64(durationSeconds)-2, 0)
		target = min(target, maxSeek)
	}
	return target
}

func (m Model) seekTrack(deltaSeconds float64) (Model, tea.Cmd) {
	if m.FocusedOn == SearchBar || m.SelectedTrack == nil || !m.SelectedTrack.IsYouTubeTrack() {
		return m, nil
	}

	if !m.hasPendingSeek {
		m.confirmedPlayedSeconds = m.PlayedSeconds
	}

	target := clampSeekTarget(m.PlayedSeconds, deltaSeconds, m.SelectedTrack.Track.DurationSeconds)
	m.hasPendingSeek = true
	m.pendingSeekTarget = target
	m.PlayedSeconds = target
	if m.CurrentLyrics != nil {
		m.updateLyricsView()
	}

	if m.PlayerProcess != nil && m.PlayerProcess.HasControls() {
		m.isPaused = !m.PlayerProcess.IsPlaying()
	}

	if m.playbackCancel != nil {
		m.playbackCancel()
		m.playbackCancel = nil
	}
	if m.PlayerProcess != nil {
		if err := m.PlayerProcess.Close(); err != nil {
			slog.Error(err.Error())
		}
		m.PlayerProcess = nil
	}

	m.playbackGen++
	m.playbackPending = true
	pausedState := &atomic.Bool{}
	pausedState.Store(m.isPaused)
	m.pendingPausedState = pausedState

	playCtx, cancel := context.WithCancel(context.Background())
	m.playbackCancel = cancel

	trackCopy := m.SelectedTrack.PlaylistTrackObject
	cmd := youtube.SearchAndDownloadMusicWithOptions(
		playCtx,
		&trackCopy,
		m.CoreDepsPath,
		youtube.PlaybackOptions{
			InitialVolume:      m.effectiveVolumeFloat(),
			StartOffsetSeconds: target,
			Generation:         m.playbackGen,
			IsSeek:             true,
			StartPaused:        m.isPaused,
			PausedState:        pausedState,
		},
	)

	return m, cmd
}

func (m Model) handleMusicChange(isForward bool) (Model, tea.Cmd) {
	return m.advanceTrack(isForward, false)
}

func (m *Model) stopFinishedPlayback() {
	if m.playbackCancel != nil {
		m.playbackCancel()
		m.playbackCancel = nil
	}
	if m.PlayerProcess != nil {
		if err := m.PlayerProcess.Close(); err != nil {
			slog.Error(err.Error())
		}
		m.PlayerProcess = nil
	}
	m.playbackGen++
	m.playbackPending = false
	m.pendingPausedState = nil
	m.hasPendingSeek = false
	m.pendingSeekTarget = 0
	m.isPaused = true
	m.PlayedSeconds = 0
	m.confirmedPlayedSeconds = 0
	m.setMPRISPosition(0)
	m.setMPRISPlaybackStatus(mprisStatusPaused)
}

func (m Model) handleTrackEnded() (Model, tea.Cmd) {
	if m.RepeatMode == RepeatOne && m.SelectedTrack != nil && m.SelectedTrack.Track != nil {
		track := m.SelectedTrack.PlaylistTrackObject
		m.PendingLofiStation = ""
		m.pendingLofiStationExact = false
		m.PlayedSeconds = 0
		return m.PlaySelectedMusic(track)
	}
	return m.advanceTrack(true, true)
}

func (m *Model) nextForwardTrack() (track *types.PlaylistTrackObject, fromHistory bool) {
	switch {
	case m.Queue != nil && m.Queue.Len() > 0:
		return m.Queue.PopFirst(), false
	case len(m.PlaybackContext) > 0:
		idx := m.PlaylistContextIndex
		if idx >= 0 && idx < len(m.PlaybackContext) &&
			m.SelectedTrack != nil && m.SelectedTrack.Track != nil &&
			m.PlaybackContext[idx].Track != nil &&
			m.SelectedTrack.Track.VideoId == m.PlaybackContext[idx].Track.VideoId {
			idx++
		}
		if idx >= len(m.PlaybackContext) {
			if m.RepeatMode != RepeatAll {
				return nil, false
			}
			if m.ShuffleEnabled && len(m.PlaybackContext) > 1 {
				m.reshufflePlaybackContextForWrap()
			}
			idx = 0
		}
		if idx >= 0 {
			m.PlaylistContextIndex = idx
			return m.PlaybackContext[idx], false
		}
	case len(m.PlayHistory) > 0:
		switch {
		case m.PlayHistoryIndex < len(m.PlayHistory)-1:
			m.PlayHistoryIndex++
		case m.RepeatMode == RepeatAll:
			m.PlayHistoryIndex = 0
		default:
			return nil, true
		}
		return m.PlayHistory[m.PlayHistoryIndex], true
	}
	return nil, false
}

func (m Model) advanceTrack(isForward, autoAdvance bool) (Model, tea.Cmd) {
	var track *types.PlaylistTrackObject

	if isForward {
		var fromHistory bool
		track, fromHistory = m.nextForwardTrack()
		if !fromHistory && track != nil {
			appendToPlayHistory(&m, track)
			m.PlayHistoryIndex = len(m.PlayHistory) - 1
		}
	}

	if !isForward && len(m.PlayHistory) > 0 {
		if m.PlayHistoryIndex > 0 {
			m.PlayHistoryIndex--
		}
		track = m.PlayHistory[m.PlayHistoryIndex]
	}

	if track == nil && autoAdvance {
		m.stopFinishedPlayback()
		return m, nil
	}

	if track != nil {
		m.PendingLofiStation = ""
		m.pendingLofiStationExact = false
		m.PlayedSeconds = 0
		model, cmd := m.PlaySelectedMusic(*track)
		m = model
		return m, cmd
	}

	return m, nil
}

func extractTrackObject(item list.Item) *types.PlaylistTrackObject {
	if item == nil {
		return nil
	}
	switch typedItem := item.(type) {
	case types.PlaylistTrackObject:
		if typedItem.Track != nil {
			return &typedItem
		}
	case types.SongItem:
		if typedItem.Song != nil {
			return &types.PlaylistTrackObject{Track: typedItem.Song}
		}
	case types.SearchResultSongItem:
		if typedItem.SearchResultSong != nil {
			song := &musicpb.Song{
				VideoId:         typedItem.VideoId,
				Title:           typedItem.Title,
				Artists:         typedItem.Artists,
				Album:           typedItem.Album,
				AlbumId:         typedItem.AlbumId,
				DurationSeconds: typedItem.DurationSeconds,
				Liked:           typedItem.Liked,
				Thumbnails:      typedItem.Thumbnails,
				IsExplicit:      typedItem.IsExplicit,
				Url:             typedItem.Url,
			}
			return &types.PlaylistTrackObject{Track: song}
		}
	case types.HomePageContentItem:
		vID := typedItem.VideoID
		if vID == "" {
			vID = typedItem.PlaylistID
		}
		if vID != "" {
			return &types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:    vID,
					Title:      typedItem.ItemTitle,
					Thumbnails: typedItem.Thumbnails,
				},
			}
		}
	case types.SongRelatedContentItem:
		if typedItem.SongRelatedContent != nil && typedItem.VideoId != "" {
			return &types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:    typedItem.VideoId,
					Title:      typedItem.Title,
					Artists:    typedItem.Artists,
					Thumbnails: typedItem.Thumbnails,
				},
			}
		}
	case types.LofiStreamItem:
		track := lofiTrackFromItem(typedItem)
		return &track
	}
	return nil
}

func (m Model) addMusicToQueue() (Model, tea.Cmd) {
	var selectedItem list.Item

	switch m.FocusedOn {
	case MainView:
		switch m.MainViewMode {
		case NormalMode:
			selectedItem = m.SelectedPlayListItems.SelectedItem()
		case SearchResultMode:
			if len(m.SearchResult.Items()) > 0 {
				selectedItem = m.SearchResult.SelectedItem()
			}
		case HomePageMode:
			if m.HomePageViewMode == HomePageContentView && len(m.HomePageList.Items()) > 0 {
				selectedItem = m.HomePageList.SelectedItem()
			}
		}
	case QueueList:
		if m.isShowingRelated() && len(m.RelatedList.Items()) > 0 {
			selectedItem = m.RelatedList.SelectedItem()
		}
	}

	track := extractTrackObject(selectedItem)
	if track == nil || track.Track == nil {
		return m, nil
	}

	m.Queue.AddTrack(track)
	toastCmd := m.Alert.NewAlertCmd(bubbleup.InfoKey, fmt.Sprintf("Added \"%s\" to queue", track.Title()))
	return m, tea.Batch(toastCmd, m.SyncQueueList())
}

func (m Model) resumeStoppedTrack() (Model, tea.Cmd) {
	if m.SelectedTrack == nil || m.SelectedTrack.Track == nil || m.CoreDepsPath == nil {
		return m, nil
	}
	if m.playbackCancel != nil {
		m.playbackCancel()
		m.playbackCancel = nil
	}
	m.isPaused = false
	m.playbackPending = true
	m.playbackGen++
	pausedState := &atomic.Bool{}
	m.pendingPausedState = pausedState

	playCtx, cancel := context.WithCancel(context.Background())
	m.playbackCancel = cancel

	startOffset := 0.0
	isSeek := false
	if m.SelectedTrack.IsYouTubeTrack() && m.confirmedPlayedSeconds > 0 {
		startOffset = m.confirmedPlayedSeconds
		isSeek = true
		m.hasPendingSeek = true
		m.pendingSeekTarget = startOffset
	}

	trackCopy := m.SelectedTrack.PlaylistTrackObject
	cmd := youtube.SearchAndDownloadMusicWithOptions(
		playCtx,
		&trackCopy,
		m.CoreDepsPath,
		youtube.PlaybackOptions{
			InitialVolume:      m.effectiveVolumeFloat(),
			StartOffsetSeconds: startOffset,
			Generation:         m.playbackGen,
			IsSeek:             isSeek,
			StartPaused:        false,
			PausedState:        pausedState,
		},
	)
	m.setMPRISPlaybackStatus(mprisStatusPlaying)
	return m, cmd
}

func (m *Model) recordPlaybackHistoryCmd() tea.Cmd {
	if m.SelectedTrack == nil || m.SelectedTrack.Track == nil {
		return nil
	}
	if m.SelectedTrack.historyRecorded || !m.SelectedTrack.IsYouTubeTrack() || m.YtMusicClient == nil {
		return nil
	}
	videoID := m.SelectedTrack.Track.VideoId
	if videoID == "" {
		return nil
	}
	m.SelectedTrack.historyRecorded = true
	ytClient := m.YtMusicClient
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), historyReportTimeout)
		defer cancel()
		resp, err := ytClient.AddHistoryItem(ctx, &musicpb.AddHistoryItemRequest{
			VideoId: videoID,
		})
		if err != nil {
			slog.Debug("failed to record history item", "videoId", videoID, "err", err)
		} else if resp == nil || !resp.Success {
			slog.Debug("history item was not recorded", "videoId", videoID)
		}
		return nil
	}
}

func (m Model) HandleMusicPause() (Model, tea.Cmd) {
	if m.PlayerProcess != nil && m.PlayerProcess.HasControls() {
		if m.PlayerProcess.IsPlaying() {
			m.PlayerProcess.Pause()
		}
		m.isPaused = true
		m.setMPRISPlaybackStatus(mprisStatusPaused)
		return m, nil
	}
	if m.SelectedTrack == nil {
		return m, nil
	}
	if m.playbackPending {
		m.isPaused = true
		if m.pendingPausedState != nil {
			m.pendingPausedState.Store(true)
		}
		m.setMPRISPlaybackStatus(mprisStatusPaused)
		return m, nil
	}
	return m, nil
}

func (m Model) HandleMusicPlay() (Model, tea.Cmd) {
	if m.PlayerProcess != nil && m.PlayerProcess.HasControls() {
		if !m.PlayerProcess.IsPlaying() {
			m.PlayerProcess.Play()
			m.isPaused = false
			m.setMPRISPlaybackStatus(mprisStatusPlaying)
			return m, m.recordPlaybackHistoryCmd()
		}
		m.isPaused = false
		m.setMPRISPlaybackStatus(mprisStatusPlaying)
		return m, nil
	}
	if m.SelectedTrack == nil {
		return m, nil
	}
	if m.playbackPending {
		m.isPaused = false
		if m.pendingPausedState != nil {
			m.pendingPausedState.Store(false)
		}
		m.setMPRISPlaybackStatus(mprisStatusPlaying)
		return m, nil
	}
	if m.PlayerProcess == nil && m.CoreDepsPath != nil {
		return m.resumeStoppedTrack()
	}
	return m, nil
}

func (m Model) HandleMusicPausePlay() (Model, tea.Cmd) {
	if m.PlayerProcess != nil && m.PlayerProcess.HasControls() {
		if m.PlayerProcess.IsPlaying() {
			m.PlayerProcess.Pause()
			m.isPaused = true
			m.setMPRISPlaybackStatus(mprisStatusPaused)
			return m, nil
		}
		m.PlayerProcess.Play()
		m.isPaused = false
		m.setMPRISPlaybackStatus(mprisStatusPlaying)
		return m, m.recordPlaybackHistoryCmd()
	}
	if m.SelectedTrack == nil {
		return m, nil
	}
	if m.playbackPending {
		m.isPaused = !m.isPaused
		if m.pendingPausedState != nil {
			m.pendingPausedState.Store(m.isPaused)
		}
		if m.isPaused {
			m.setMPRISPlaybackStatus(mprisStatusPaused)
		} else {
			m.setMPRISPlaybackStatus(mprisStatusPlaying)
		}
		return m, nil
	}
	if m.PlayerProcess == nil && m.CoreDepsPath != nil {
		return m.resumeStoppedTrack()
	}
	return m, nil
}

func getListItemForMusicToChoose(model *Model, focusedOn FocusedOn) *list.Model {
	if focusedOn == MainView && model.MainViewMode == HomePageMode {
		if model.HomePageViewMode == HomePageSectionView {
			return &model.HomePageList
		}
	}
	if focusedOn == MainView && model.MainViewMode == SearchResultMode {
		return &model.SearchResult
	}
	if focusedOn == MainView && model.MainViewMode == NormalMode {
		return &model.SelectedPlayListItems
	}
	if focusedOn == QueueList {
		if model.isShowingRelated() {
			return &model.RelatedList
		}
		return &model.QueueList
	}
	return nil
}

func (m Model) handleEnterKey() (Model, tea.Cmd) {
	switch m.FocusedOn {
	case SideView:
		return m.handleSidebarEnter()
	case MainView, QueueList:
		return m.handleMainViewOrQueueEnter()
	case SearchBar:
		return m.handleSearchBarEnter()
	default:
		return m, nil
	}
}

func (m Model) fetchHomePage() (Model, tea.Cmd) {
	m.cancelNavigation()
	m.cancelLyrics()
	gen := m.navigationGen
	ctx, cancel := context.WithCancel(context.Background())
	m.navigationCancel = cancel
	homePageFeed := func() tea.Msg {
		defer cancel()
		homePage, err := m.YtMusicClient.GetHomePage(ctx, &musicpb.GetHomePageRequest{})
		if ctx.Err() != nil {
			return nil
		}
		var resp *musicpb.GetHomePageResponse
		if homePage != nil {
			resp = homePage
		}
		return types.HomePageResponseMsg{
			Response:   resp,
			Err:        err,
			Generation: gen,
		}
	}
	return m, tea.Batch(SendLoadingCmd(), homePageFeed)
}

func (m Model) fetchSidebarTracks(title string, fetch func(ctx context.Context) ([]*musicpb.Song, error)) (Model, tea.Cmd) {
	m.clearNavHistory()
	m.cancelNavigation()
	m.cancelLyrics()
	m.IsOnPagination = false
	m.PaginationInfo = nil
	m.IsSearchLoading = true
	gen := m.navigationGen
	ctx, cancel := context.WithCancel(context.Background())
	m.navigationCancel = cancel
	m.PendingContextName = title
	fetchCmd := func() tea.Msg {
		defer cancel()
		if ctx.Err() != nil {
			return nil
		}
		songs, err := fetch(ctx)
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.Error(err.Error())
			return types.UpdatePlaylistMsg{Err: err, Generation: gen}
		}
		tracks := make([]*types.PlaylistTrackObject, 0, len(songs))
		for _, song := range songs {
			if song == nil {
				continue
			}
			tracks = append(tracks, &types.PlaylistTrackObject{Track: song})
		}
		return types.UpdatePlaylistMsg{Playlist: tracks, Generation: gen}
	}
	return m, fetchCmd
}

func sidebarSectionForItem(item types.SidebarItem) types.SidebarSection {
	if item.ID != "" {
		return item.ID
	}
	itemName := strings.TrimSpace(item.Name)
	switch {
	case strings.EqualFold(itemName, TitleHome):
		return types.SidebarSectionHome
	case strings.EqualFold(itemName, TitleLibrary):
		return types.SidebarSectionLibrary
	case strings.EqualFold(itemName, TitleLikedSongs):
		return types.SidebarSectionLikedSongs
	case strings.EqualFold(itemName, TitleHistory):
		return types.SidebarSectionHistory
	case strings.EqualFold(itemName, LofiStreamTitle):
		return types.SidebarSectionLofi
	default:
		return ""
	}
}

func (m Model) handleSidebarEnter() (Model, tea.Cmd) {
	item, ok := m.SideBarList.SelectedItem().(types.SidebarItem)
	if !ok {
		return m, nil
	}
	m.BreadcrumbItems = []types.Breadcrumb{{Name: item.Name, Icon: item.Icon}}

	switch sidebarSectionForItem(item) {
	case types.SidebarSectionHome:
		m.clearNavHistory()
		return m.fetchHomePage()
	case types.SidebarSectionLibrary:
		m.clearNavHistory()
		m.cancelNavigation()
		m.cancelLyrics()
		gen := m.navigationGen
		ctx, cancel := context.WithCancel(context.Background())
		m.navigationCancel = cancel
		m.PendingContextName = TitleLibrary
		libraryCmd := func() tea.Msg {
			defer cancel()
			library, err := m.YtMusicClient.GetLibrary(ctx, &musicpb.GetLibraryRequest{Limit: defaultSidebarFetchLimit})
			if ctx.Err() != nil {
				return nil
			}
			var libResp *musicpb.GetLibraryResponse
			if library != nil {
				libResp = library
			}
			return types.GetLibraryMsg{
				Result:     libResp,
				Err:        err,
				Generation: gen,
			}
		}
		return m, tea.Batch(SendLoadingCmd(), libraryCmd)
	case types.SidebarSectionLikedSongs:
		return m.fetchSidebarTracks(TitleLikedSongs, func(ctx context.Context) ([]*musicpb.Song, error) {
			resp, err := m.YtMusicClient.GetUserSavedTracks(ctx, &musicpb.GetUserSavedTracksRequest{
				Limit: defaultSidebarFetchLimit,
			})
			if err != nil || resp == nil {
				return nil, err
			}
			return resp.Tracks, nil
		})
	case types.SidebarSectionHistory:
		return m.fetchSidebarTracks(TitleHistory, func(ctx context.Context) ([]*musicpb.Song, error) {
			resp, err := m.YtMusicClient.GetUserTopItems(ctx, &musicpb.GetUserTopItemsRequest{
				Limit: defaultSidebarFetchLimit,
			})
			if err != nil || resp == nil {
				return nil, err
			}
			return resp.Tracks, nil
		})
	case types.SidebarSectionLofi:
		return m.openLofiStreamView()
	default:
		return m, nil
	}
}

func (m Model) navigateToDetailView(title string, fetchFn func(ctx context.Context) tea.Msg) (Model, tea.Cmd) {
	m.cancelNavigation()
	m.cancelLyrics()
	m.pushNavHistory()
	if trimmed := strings.TrimSpace(title); trimmed != "" {
		if m.MainViewMode == SearchResultMode {
			m.BreadcrumbItems = []types.Breadcrumb{{Name: "Search"}, {Name: trimmed}}
		} else {
			m.BreadcrumbItems = append(slices.Clone(m.BreadcrumbItems), types.Breadcrumb{Name: trimmed})
		}
	}
	m.MainViewMode = NormalMode
	m.NormalViewKind = NormalViewDefault
	m.FocusedOn = MainView
	m.IsOnPagination = false
	m.PaginationInfo = nil
	m.IsSearchLoading = true
	gen := m.navigationGen
	ctx, cancel := context.WithCancel(context.Background())
	m.navigationCancel = cancel
	fetchCmd := func() tea.Msg {
		defer cancel()
		msg := fetchFn(ctx)
		if ctx.Err() != nil {
			return nil
		}
		return stampNavGeneration(msg, gen)
	}
	updateDelegate(&m)
	return m, fetchCmd
}

func appendToPlayHistory(model *Model, track *types.PlaylistTrackObject) {
	if track == nil || track.Track == nil {
		return
	}
	if len(model.PlayHistory) > 0 {
		lastTrack := model.PlayHistory[len(model.PlayHistory)-1]
		if lastTrack != nil && lastTrack.Track != nil && lastTrack.Track.VideoId == track.Track.VideoId {
			model.PlayHistoryIndex = len(model.PlayHistory) - 1
			return
		}
	}
	trackCopy := *track
	model.PlayHistory = append(model.PlayHistory, &trackCopy)
	if len(model.PlayHistory) > 200 {
		trim := len(model.PlayHistory) - 200
		model.PlayHistory = model.PlayHistory[trim:]
	}
	model.PlayHistoryIndex = len(model.PlayHistory) - 1
}

func (m Model) playStandaloneTrack(track types.PlaylistTrackObject) (Model, tea.Cmd) {
	m.PlaybackContext = nil
	m.originalPlaybackContext = nil
	m.pendingWrapContext = nil
	m.savedPendingContextTrack = nil
	m.PlaybackContextName = ""
	m.PlaybackContextKind = PlaybackContextDefault
	m.PlaylistContextIndex = 0

	return m.PlaySelectedMusic(track)
}

func (m Model) playTrackFromList(track types.PlaylistTrackObject) (Model, tea.Cmd) {
	playlistItems := m.SelectedPlayListItems.Items()
	var contextTracks []*types.PlaylistTrackObject
	for _, item := range playlistItems {
		if pt, ok := item.(types.PlaylistTrackObject); ok {
			copy := pt
			contextTracks = append(contextTracks, &copy)
		}
	}

	contextName := m.SelectedPlayListItems.Title
	if contextName == "" {
		contextName = m.PendingContextName
	}
	if contextName == "" {
		contextName = "Playlist"
	}
	sourceIdx := m.SelectedPlayListItems.GlobalIndex()
	occurrence := 0
	for i, item := range playlistItems {
		if pt, ok := item.(types.PlaylistTrackObject); ok && pt.Track != nil && pt.Track.VideoId == track.Track.VideoId {
			occurrence++
		}
		if i == sourceIdx {
			break
		}
	}
	selectedIdx := 0
	seen := 0
	for i, ct := range contextTracks {
		if ct.Track != nil && ct.Track.VideoId == track.Track.VideoId {
			seen++
			if seen == occurrence {
				selectedIdx = i
				break
			}
		}
	}
	m.SetPlaybackContext(contextTracks, contextName, selectedIdx)

	return m.PlaySelectedMusic(track)
}

func (m Model) handleHomePageEnter() (Model, tea.Cmd) {
	if m.HomePageViewMode == HomePageSectionView {
		listItemToChooseMusicFrom := getListItemForMusicToChoose(&m, m.FocusedOn)
		if listItemToChooseMusicFrom == nil {
			return m, nil
		}
		item, ok := listItemToChooseMusicFrom.SelectedItem().(types.HomePageSectionItem)
		if !ok {
			return m, nil
		}
		m.cancelNavigation()
		gen := m.navigationGen
		cmd := func() tea.Msg {
			return types.UpdateHomePageContentMsg{Item: item, Generation: gen}
		}
		m.pushNavHistory()
		m.BreadcrumbItems = append(m.BreadcrumbItems, types.Breadcrumb{Name: item.SectionTitle, Icon: ""})
		return m, cmd
	}

	if m.HomePageViewMode == HomePageContentView {
		item, ok := m.HomePageList.SelectedItem().(types.HomePageContentItem)
		if !ok {
			return m, nil
		}
		if item.VideoID != "" {
			var contextTracks []*types.PlaylistTrackObject
			for _, hpItem := range m.HomePageList.Items() {
				if contentItem, ok := hpItem.(types.HomePageContentItem); ok {
					if contentItem.VideoID != "" {
						contextTracks = append(contextTracks, &types.PlaylistTrackObject{
							Track: &musicpb.Song{
								VideoId:         contentItem.VideoID,
								Title:           contentItem.ItemTitle,
								Artists:         contentItem.Artists,
								DurationSeconds: contentItem.DurationSeconds,
								Thumbnails:      contentItem.Thumbnails,
							},
						})
					}
				}
			}

			trackID := item.VideoID
			playlistTrack := types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:    trackID,
					Title:      item.ItemTitle,
					Artists:    item.Artists,
					Thumbnails: item.Thumbnails,
				},
			}

			contextName := m.HomePageList.Title
			if contextName == "" {
				contextName = "Home"
			}
			sourceIdx := m.HomePageList.GlobalIndex()
			occurrence := 0
			for i, hpItem := range m.HomePageList.Items() {
				if ci, ok := hpItem.(types.HomePageContentItem); ok && ci.VideoID == trackID {
					occurrence++
				}
				if i == sourceIdx {
					break
				}
			}
			selectedIdx := 0
			seen := 0
			for i, ct := range contextTracks {
				if ct.Track != nil && ct.Track.VideoId == trackID {
					seen++
					if seen == occurrence {
						selectedIdx = i
						break
					}
				}
			}
			if len(contextTracks) > 0 {
				m.SetPlaybackContext(contextTracks, contextName, selectedIdx)
			}

			return m.PlaySelectedMusic(playlistTrack)
		} else if item.ContentType == "album" || strings.HasPrefix(item.BrowseID, "MPRE") {
			browseID := item.BrowseID
			if browseID == "" {
				browseID = item.PlaylistID
			}
			m.PendingContextName = item.ItemTitle
			return m.navigateToDetailView(item.ItemTitle, func(ctx context.Context) tea.Msg {
				return m.fetchAlbumTracks(ctx, browseID)
			})
		}
		playlistID := item.PlaylistID
		if playlistID == "" {
			playlistID = item.BrowseID
		}
		m.PendingContextName = item.ItemTitle
		return m.navigateToDetailView(item.ItemTitle, func(ctx context.Context) tea.Msg {
			return m.fetchPlaylistDetail(ctx, playlistID)
		})
	}

	return m, nil
}

func (m Model) handleMainViewOrQueueEnter() (Model, tea.Cmd) {
	if m.MainViewMode == HomePageMode && m.FocusedOn == MainView {
		return m.handleHomePageEnter()
	}

	listItemToChooseMusicFrom := getListItemForMusicToChoose(&m, m.FocusedOn)
	if listItemToChooseMusicFrom == nil {
		return m, nil
	}

	return m.handleSelectedMainViewItem(listItemToChooseMusicFrom.SelectedItem())
}

func (m Model) handleSelectedMainViewItem(item any) (Model, tea.Cmd) {
	switch selectedItem := item.(type) {
	case types.PlaylistTrackObject:
		return m.handlePlaylistTrackEnter(selectedItem)
	case types.SongItem:
		return m.handleSongItemEnter(selectedItem)
	case types.SearchResultSongItem:
		return m.handleSearchResultSongItemEnter(selectedItem)
	case types.SearchResultPlaylistItem:
		title := ""
		if selectedItem.SearchResultPlaylist != nil {
			title = selectedItem.SearchResultPlaylist.Title
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchPlaylistItems(ctx, selectedItem.BrowseId)
		})
	case types.SearchResultAlbumItem:
		title := ""
		if selectedItem.SearchResultAlbum != nil {
			title = selectedItem.SearchResultAlbum.Title
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchAlbumTracks(ctx, selectedItem.BrowseId)
		})
	case types.SearchResultArtistItem:
		title := ""
		if selectedItem.SearchResultArtist != nil {
			title = selectedItem.SearchResultArtist.Name
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchArtistTracks(ctx, selectedItem.BrowseId)
		})
	case types.SearchResultPodcastItem:
		title := ""
		if selectedItem.SearchResultPodcast != nil {
			title = selectedItem.SearchResultPodcast.Title
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchPlaylistItems(ctx, selectedItem.BrowseId)
		})
	case types.SearchResultEpisodeItem:
		return m.playStandaloneTrack(types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId:    selectedItem.VideoId,
				Title:      selectedItem.Title,
				Thumbnails: selectedItem.Thumbnails,
			},
		})
	case types.PlaylistItem:
		title := ""
		if selectedItem.Playlist != nil {
			title = selectedItem.Playlist.Title
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchPlaylistItems(ctx, selectedItem.PlaylistId)
		})
	case types.AlbumItem:
		title := ""
		if selectedItem.Album != nil {
			title = selectedItem.Album.Title
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchAlbumTracks(ctx, selectedItem.BrowseId)
		})
	case types.ArtistItem:
		title := ""
		if selectedItem.Artist != nil {
			title = selectedItem.Artist.Name
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchArtistTracks(ctx, selectedItem.Id)
		})
	case types.FollowedArtistItem:
		title := ""
		if selectedItem.FollowedArtist != nil {
			title = selectedItem.FollowedArtist.Name
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchArtistTracks(ctx, selectedItem.ChannelId)
		})
	case types.LibraryChannelItem:
		title := ""
		if selectedItem.LibraryChannel != nil {
			title = selectedItem.LibraryChannel.Name
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchArtistTracks(ctx, selectedItem.BrowseId)
		})
	case types.PodcastItem:
		title := ""
		if selectedItem.Podcast != nil {
			title = selectedItem.Podcast.Title
			m.PendingContextName = title
		}
		return m.navigateToDetailView(title, func(ctx context.Context) tea.Msg {
			return m.fetchPlaylistItems(ctx, selectedItem.PodcastId)
		})
	case types.SongRelatedContentItem:
		return m.handleRelatedContentItemEnter(selectedItem)
	case types.LofiStreamItem:
		return m.handleLofiStreamItemEnter(selectedItem)
	default:
		return m, nil
	}
}

func (m Model) handlePlaylistTrackEnter(selectedItem types.PlaylistTrackObject) (Model, tea.Cmd) {
	if selectedItem.Track == nil {
		return m, nil
	}
	var relatedSongsCmd tea.Cmd
	if selectedItem.IsYouTubeTrack() {
		relatedSongsCmd = func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			relatedSongs, err := m.YtMusicClient.GetSongRelated(ctx, &musicpb.GetSongRelatedRequest{
				VideoId: selectedItem.Track.VideoId,
			})
			var relResp *musicpb.GetSongRelatedResponse
			if relatedSongs != nil {
				relResp = relatedSongs
			}
			return types.RelatedSongsMsg{
				Related: relResp,
				Err:     err,
			}
		}
	}

	var queueListUpdateCmd tea.Cmd
	if m.FocusedOn == QueueList {
		selectedIdx := m.QueueList.GlobalIndex()
		inQueue := false
		if m.Queue != nil && m.Queue.Len() > 0 {
			userQueueTracks := m.Queue.AllTracks()
			trackIdx := selectedIdx - 1
			if trackIdx >= 0 && trackIdx < len(userQueueTracks) {
				inQueue = true
				for i := 0; i <= trackIdx; i++ {
					m.Queue.PopFirst()
				}
				queueListUpdateCmd = m.SyncQueueList()
				if len(m.QueueList.Items()) > 0 {
					m.QueueList.Select(0)
				}
			}
		}

		if !inQueue && len(m.PlaybackContext) > 0 {
			for idx, ctxTrack := range m.PlaybackContext {
				if ctxTrack != nil && ctxTrack.Track != nil && selectedItem.Track != nil && ctxTrack.Track.VideoId == selectedItem.Track.VideoId {
					m.PlaylistContextIndex = idx
					queueListUpdateCmd = m.SyncQueueList()
					if len(m.QueueList.Items()) > 0 {
						m.QueueList.Select(0)
					}
					break
				}
			}
		}

		m, cmd := m.PlaySelectedMusic(selectedItem)
		return m, tea.Batch(cmd, relatedSongsCmd, queueListUpdateCmd)
	}

	m, cmd := m.playTrackFromList(selectedItem)
	return m, tea.Batch(cmd, relatedSongsCmd, queueListUpdateCmd)
}

func (m Model) handleSongItemEnter(selectedItem types.SongItem) (Model, tea.Cmd) {
	playlistTrack := types.PlaylistTrackObject{Track: selectedItem.Song}
	relatedSongsCmd := func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		relatedSongs, err := m.YtMusicClient.GetSongRelated(ctx, &musicpb.GetSongRelatedRequest{
			VideoId: selectedItem.VideoId,
		})
		var relResp *musicpb.GetSongRelatedResponse
		if relatedSongs != nil {
			relResp = relatedSongs
		}
		return types.RelatedSongsMsg{
			Related: relResp,
			Err:     err,
		}
	}
	m, cmd := m.playTrackFromList(playlistTrack)
	return m, tea.Batch(cmd, relatedSongsCmd)
}

func (m Model) handleSearchResultSongItemEnter(selectedItem types.SearchResultSongItem) (Model, tea.Cmd) {
	song := searchResultSongToProto(selectedItem.SearchResultSong)
	if song == nil {
		return m, nil
	}
	return m.playStandaloneWithWatch(types.PlaylistTrackObject{Track: song})
}

func (m Model) handleRelatedContentItemEnter(selectedItem types.SongRelatedContentItem) (Model, tea.Cmd) {
	if selectedItem.SongRelatedContent != nil {
		m.PendingContextName = selectedItem.SongRelatedContent.Title
	}
	switch {
	case selectedItem.VideoId != "" || selectedItem.ContentType == "song" || selectedItem.ContentType == "video":
		playlistTrack := types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId:    selectedItem.VideoId,
				Title:      selectedItem.Title,
				Artists:    selectedItem.Artists,
				Thumbnails: selectedItem.Thumbnails,
			},
		}
		relatedSongsCmd := func() tea.Msg {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			relatedSongs, err := m.YtMusicClient.GetSongRelated(ctx, &musicpb.GetSongRelatedRequest{
				VideoId: selectedItem.VideoId,
			})
			var relResp *musicpb.GetSongRelatedResponse
			if relatedSongs != nil {
				relResp = relatedSongs
			}
			return types.RelatedSongsMsg{
				Related: relResp,
				Err:     err,
			}
		}
		m, cmd := m.PlaySelectedMusic(playlistTrack)
		return m, tea.Batch(cmd, relatedSongsCmd)
	case selectedItem.ContentType == "artist" || strings.HasPrefix(selectedItem.BrowseId, "UC") || selectedItem.Subscribers != "":
		return m.navigateToDetailView(m.PendingContextName, func(ctx context.Context) tea.Msg {
			return m.fetchArtistTracks(ctx, selectedItem.BrowseId)
		})
	case selectedItem.ContentType == "album" || strings.HasPrefix(selectedItem.BrowseId, "MPRE"):
		return m.navigateToDetailView(m.PendingContextName, func(ctx context.Context) tea.Msg {
			return m.fetchAlbumTracks(ctx, selectedItem.BrowseId)
		})
	case selectedItem.ContentType == "playlist" || (selectedItem.PlaylistId != "" && selectedItem.ContentType == ""):
		playlistID := selectedItem.PlaylistId
		if playlistID == "" {
			playlistID = selectedItem.BrowseId
		}
		return m.navigateToDetailView(m.PendingContextName, func(ctx context.Context) tea.Msg {
			return m.fetchPlaylistItems(ctx, playlistID)
		})
	case selectedItem.BrowseId != "":
		return m.navigateToDetailView(m.PendingContextName, func(ctx context.Context) tea.Msg {
			return m.fetchArtistTracks(ctx, selectedItem.BrowseId)
		})
	default:
		return m, nil
	}
}

func (m Model) handleSearchBarEnter() (Model, tea.Cmd) {
	raw := m.Search.Value()
	if parseDirectPlayTarget(raw).Kind != directPlayQuery {
		return m.handleStartDirectPlay(raw)
	}
	return m.executeSearch(raw, m.SearchFilter)
}

func (m Model) fetchArtistTracks(ctx context.Context, artistID string) tea.Msg {
	artistSongs, err := m.YtMusicClient.GetArtistTopTracks(ctx, &musicpb.GetArtistTopTracksRequest{
		ChannelId: artistID,
	})
	if err != nil {
		if ctx.Err() == nil {
			slog.Error(err.Error())
		}
		return types.UpdatePlaylistMsg{
			Playlist: nil,
			Err:      err,
		}
	}
	var tracks []*types.PlaylistTrackObject
	for _, track := range artistSongs.Tracks {
		tracks = append(tracks, &types.PlaylistTrackObject{
			Track: track,
		})
	}
	return types.UpdatePlaylistMsg{
		Playlist: tracks,
		Err:      nil,
	}
}

func (m Model) fetchAlbumTracks(ctx context.Context, albumID string) tea.Msg {
	albumResp, err := m.YtMusicClient.GetAlbumTracks(ctx, &musicpb.GetAlbumTracksRequest{
		BrowseId: albumID,
	})
	if err != nil {
		if ctx.Err() == nil {
			slog.Error(err.Error())
		}
		return types.UpdatePlaylistMsg{
			Playlist: nil,
			Err:      err,
		}
	}
	var tracks []*types.PlaylistTrackObject
	for _, track := range albumResp.Tracks {
		if len(track.Thumbnails) == 0 && len(albumResp.Thumbnails) > 0 {
			track.Thumbnails = albumResp.Thumbnails
		}
		tracks = append(tracks, &types.PlaylistTrackObject{
			Track: track,
		})
	}
	return types.UpdatePlaylistMsg{
		Playlist: tracks,
		Err:      nil,
	}
}

func (m Model) fetchPlaylistItems(ctx context.Context, playlistID string) tea.Msg {
	playlistItems, err := m.YtMusicClient.GetPlaylistItems(ctx, &musicpb.GetPlaylistItemsRequest{
		PlaylistId: playlistID,
		Limit:      100,
	})
	if err != nil {
		if ctx.Err() == nil {
			slog.Error(err.Error())
		}
		return types.UpdatePlaylistMsg{
			Playlist: nil,
			Err:      err,
		}
	}
	var tracks []*types.PlaylistTrackObject
	for _, track := range playlistItems.Tracks {
		tracks = append(tracks, &types.PlaylistTrackObject{
			Track: track,
		})
	}
	return types.UpdatePlaylistMsg{
		Playlist: tracks,
		Err:      nil,
	}
}

func (m Model) fetchPlaylistDetail(ctx context.Context, playlistID string) tea.Msg {
	playlistItems, err := m.YtMusicClient.GetPlaylistItems(ctx, &musicpb.GetPlaylistItemsRequest{
		PlaylistId: playlistID,
	})
	var plResp *musicpb.GetPlaylistItemsResponse
	if playlistItems != nil {
		plResp = playlistItems
	}
	return types.PlaylistDetailMsg{
		Playlist: plResp,
		Err:      err,
	}
}

func (m Model) PlaySelectedMusic(selectedMusic types.PlaylistTrackObject) (Model, tea.Cmd) {
	if selectedMusic.Track == nil {
		return m, nil
	}
	var cmds []tea.Cmd
	var artistNames []string
	for _, artist := range selectedMusic.Track.Artists {
		artistNames = append(artistNames, artist.Name)
	}
	if m.playbackCancel != nil {
		m.playbackCancel()
		m.playbackCancel = nil
	}
	if m.prefetchCancel != nil {
		m.prefetchCancel()
		m.prefetchCancel = nil
	}
	m.cancelLyrics()
	if m.PlayerProcess != nil {
		err := m.PlayerProcess.Close()
		if err != nil {
			slog.Error(err.Error())
		}
		m.PlayerProcess = nil
	}

	m.playbackGen++
	m.isPaused = false
	m.playbackPending = true
	m.hasPendingSeek = false
	m.pendingSeekTarget = 0
	pausedState := &atomic.Bool{}
	m.pendingPausedState = pausedState

	playCtx, cancel := context.WithCancel(context.Background())
	m.playbackCancel = cancel
	cmd := youtube.SearchAndDownloadMusicWithOptions(
		playCtx,
		&selectedMusic,
		m.CoreDepsPath,
		youtube.PlaybackOptions{
			InitialVolume: m.effectiveVolumeFloat(),
			Generation:    m.playbackGen,
			PausedState:   pausedState,
		},
	)
	m.CurrentLyrics = nil
	m.LyricsView.SetContent("")

	artURL := resolveTrackArtURL(selectedMusic.Track)
	if selectedMusic.IsLive {
		artURL = selectBestThumbnailURL(selectedMusic.Track.Thumbnails)
	}

	if persistCmd := m.recordLofiStation(selectedMusic); persistCmd != nil {
		cmds = append(cmds, persistCmd)
	}
	cmds = append(cmds, cmd)
	metadata := getMusicMetadata(MusicMetadata{
		artistName: artistNames,
		length:     int64(selectedMusic.Track.DurationSeconds * 1000),
		title:      selectedMusic.Track.Title,
		albumName:  selectedMusic.Track.Album,
		artURL:     artURL,
	})

	if dbusErr := m.DBusConn.setProperty(mprisPropMetadata, metadata); dbusErr != nil {
		slog.Error(dbusErr.Error())
	}
	m.setMPRISPosition(0)
	m.setMPRISPlaybackStatus(mprisStatusPlaying)
	m.PendingLofiStation = ""
	m.pendingLofiStationExact = false
	m.PlayedSeconds = 0
	m.confirmedPlayedSeconds = 0
	var initialViewCount int64
	if selectedMusic.StreamAndDuration != nil && selectedMusic.StreamAndDuration.ViewCount > 0 {
		initialViewCount = selectedMusic.StreamAndDuration.ViewCount
	}
	m.SelectedTrack = &SelectedTrack{
		isLiked:             false,
		viewCount:           initialViewCount,
		PlaylistTrackObject: selectedMusic,
	}

	cmds = append(cmds, m.SyncQueueList())
	if m.MainViewMode == LyricsMode {
		model, cmd := m.getMusicLyrics()
		m = model
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func changeFocusMode(model *Model, shift bool) Model {
	var next, prev FocusedOn
	switch model.FocusedOn {
	case SideView:
		next, prev = MainView, Player
	case MainView:
		next = QueueList
		prev = SideView
	case QueueList:
		prev = MainView
		next = Player
	case Player:
		next, prev = SideView, QueueList
	default:
		if shift {
			items := model.SelectedPlayListItems.Items()
			if len(items) > 0 {
				model.FocusedOn = MainView
				model.SelectedPlayListItems.Select(len(items) - 1)
			} else {
				model.FocusedOn = SideView
			}
			return *model
		}
		model.FocusedOn = SideView
		return *model
	}

	if shift {
		model.FocusedOn = prev
	} else {
		model.FocusedOn = next
	}

	updateDelegate(model)
	return *model
}

func updateDelegate(model *Model) {
	if model == nil {
		return
	}
	model.SelectedPlayListItems.SetDelegate(CustomDelegate{Model: model})
	model.QueueList.SetDelegate(CustomDelegate{Model: model})
	model.SideBarList.SetDelegate(CustomDelegate{Model: model})
	model.HomePageList.SetDelegate(CustomDelegate{Model: model})
	model.SearchResult.SetDelegate(CustomDelegate{Model: model})
	model.RelatedList.SetDelegate(CustomDelegate{Model: model})
}

func (m Model) updateFocusedAndAlert(msg tea.Msg) (tea.Model, tea.Cmd) {
	model, focusCmd := updateFocusedComponent(&m, msg)
	m = model
	outAlert, alertCmd := m.Alert.Update(msg)
	m.Alert = outAlert.(bubbleup.AlertModel)
	return m, tea.Batch(focusCmd, alertCmd)
}

func updateFocusedComponent(model *Model, msg tea.Msg) (Model, tea.Cmd) {
	var cmd tea.Cmd
	switch model.FocusedOn {
	case SearchBar:
		model.Search.Focus()
		model.Search, cmd = model.Search.Update(msg)
		return *model, cmd
	case SideView:
		model.Search.Blur()
		model.SideBarList, cmd = model.SideBarList.Update(msg)
		return *model, cmd
	default:
		if target := model.focusedListTarget(); target != listTargetNone {
			if targetList := model.listByTarget(target); targetList != nil {
				if _, isFilterMatches := msg.(list.FilterMatchesMsg); isFilterMatches && targetList.FilterState() == list.Unfiltered {
					return *model, nil
				}
				updated, listCmd := targetList.Update(msg)
				*targetList = updated
				return *model, wrapListCmd(target, listCmd)
			}
		}
	}
	return *model, nil
}

func SendLoadingCmd() tea.Cmd {
	return func() tea.Msg {
		return types.SearchingMsg{}
	}
}

func selectableYouTubeTrack(track *types.PlaylistTrackObject) (string, string) {
	if track == nil || !track.IsYouTubeTrack() {
		return "", ""
	}
	return track.Track.VideoId, track.Track.Title
}

func (m Model) getCurrentSelectedTrack() (string, string) {
	if m.FocusedOn == Player {
		if m.SelectedTrack == nil {
			return "", ""
		}
		return selectableYouTubeTrack(&m.SelectedTrack.PlaylistTrackObject)
	}

	listModel := getListItemForMusicToChoose(&m, m.FocusedOn)
	if listModel != nil && len(listModel.Items()) > 0 {
		selectedItem := listModel.SelectedItem()
		if selectedItem != nil {
			switch item := selectedItem.(type) {
			case types.LofiStreamItem:
				return "", ""
			case types.PlaylistTrackObject:
				if item.IsLive || item.DirectURL != "" {
					return "", ""
				}
				if id, title := selectableYouTubeTrack(&item); id != "" {
					return id, title
				}
			case types.SongItem:
				if item.Song != nil && item.Song.VideoId != "" {
					return item.Song.VideoId, item.Song.Title
				}
			case types.SearchResultSongItem:
				if item.SearchResultSong != nil && item.SearchResultSong.VideoId != "" {
					return item.SearchResultSong.VideoId, item.SearchResultSong.Title
				}
			case types.HomePageContentItem:
				if item.VideoID != "" {
					return item.VideoID, item.Title()
				}
			case types.SongRelatedContentItem:
				if item.SongRelatedContent != nil && item.SongRelatedContent.VideoId != "" {
					return item.SongRelatedContent.VideoId, item.SongRelatedContent.Title
				}
			}
		}
	}

	if m.SelectedTrack != nil {
		return selectableYouTubeTrack(&m.SelectedTrack.PlaylistTrackObject)
	}

	return "", ""
}

func (m Model) isCurrentFocusTrack() bool {
	trackID, _ := m.getCurrentSelectedTrack()
	return trackID != ""
}
