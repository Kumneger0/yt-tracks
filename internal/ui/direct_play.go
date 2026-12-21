package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/gen/genconnect"
	"github.com/kumneger0/yt-tracks/internal/types"
	"go.dalton.dog/bubbleup"
)

type directPlayKind int

const (
	directPlayQuery directPlayKind = iota
	directPlayVideo
	directPlayPlaylist
	directPlayAlbum
)

type directPlayTarget struct {
	Kind       directPlayKind
	Raw        string
	VideoID    string
	PlaylistID string
	BrowseID   string
}

var (
	youtubeHosts      = []string{"youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com"}
	shortYouTubeHosts = []string{"youtu.be", "www.youtu.be"}

	shellURLEscapeReplacer = strings.NewReplacer(
		`\?`, "?",
		`\=`, "=",
		`\&`, "&",
		`\#`, "#",
		`\%`, "%",
		`\~`, "~",
	)
)

func isYouTubeHost(host string) bool {
	return slices.Contains(youtubeHosts, strings.ToLower(host))
}

func isShortYouTubeHost(host string) bool {
	return slices.Contains(shortYouTubeHosts, strings.ToLower(host))
}

func isRadioMixList(listID string) bool {
	return strings.HasPrefix(listID, "RD") && !strings.HasPrefix(listID, "RDCLAK")
}

func hasSchemeLessYouTubePrefix(raw string) bool {
	lower := strings.ToLower(raw)
	for _, host := range youtubeHosts {
		if strings.HasPrefix(lower, host+"/") {
			return true
		}
	}
	for _, host := range shortYouTubeHosts {
		if strings.HasPrefix(lower, host+"/") {
			return true
		}
	}
	return false
}

func normalizeDirectPlayURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	hasScheme := strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
	if !hasScheme && !hasSchemeLessYouTubePrefix(trimmed) {
		return trimmed
	}
	unescaped := shellURLEscapeReplacer.Replace(trimmed)
	if !hasScheme {
		return "https://" + unescaped
	}
	return unescaped
}

func directPlayTargetForVideoAndList(normalized, videoID, listID string) directPlayTarget {
	if listID != "" && !isRadioMixList(listID) {
		return directPlayTarget{Kind: directPlayPlaylist, Raw: normalized, PlaylistID: listID, VideoID: videoID}
	}
	return directPlayTarget{Kind: directPlayVideo, Raw: normalized, VideoID: videoID}
}

func parseDirectPlayTarget(raw string) directPlayTarget {
	trimmed := strings.TrimSpace(raw)
	fallback := directPlayTarget{Kind: directPlayQuery, Raw: trimmed}
	if trimmed == "" {
		return fallback
	}

	normalized := normalizeDirectPlayURL(trimmed)
	parsed, err := url.Parse(normalized)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fallback
	}
	host := parsed.Hostname()
	query := parsed.Query()
	listID := strings.TrimSpace(query.Get("list"))
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")

	if isShortYouTubeHost(host) {
		videoID := strings.TrimSpace(segments[0])
		if videoID == "" {
			return fallback
		}
		return directPlayTargetForVideoAndList(normalized, videoID, listID)
	}

	if !isYouTubeHost(host) || len(segments) == 0 || segments[0] == "" {
		return fallback
	}

	switch segments[0] {
	case "playlist":
		if listID != "" {
			return directPlayTarget{Kind: directPlayPlaylist, Raw: normalized, PlaylistID: listID}
		}
	case "browse":
		if len(segments) >= 2 {
			browseID := strings.TrimSpace(segments[1])
			if strings.HasPrefix(browseID, "MPRE") {
				return directPlayTarget{Kind: directPlayAlbum, Raw: normalized, BrowseID: browseID}
			}
			if strings.HasPrefix(browseID, "VL") && len(browseID) > 2 {
				return directPlayTarget{Kind: directPlayPlaylist, Raw: normalized, PlaylistID: strings.TrimPrefix(browseID, "VL")}
			}
		}
	case "watch":
		videoID := strings.TrimSpace(query.Get("v"))
		if videoID != "" {
			return directPlayTargetForVideoAndList(normalized, videoID, listID)
		}
		if listID != "" {
			return directPlayTarget{Kind: directPlayPlaylist, Raw: normalized, PlaylistID: listID}
		}
	case "shorts", "embed", "live":
		if len(segments) >= 2 && strings.TrimSpace(segments[1]) != "" {
			return directPlayTarget{Kind: directPlayVideo, Raw: normalized, VideoID: strings.TrimSpace(segments[1])}
		}
	}

	return fallback
}

func searchResultSongToProto(song *musicpb.SearchResultSong) *musicpb.Song {
	if song == nil {
		return nil
	}
	return &musicpb.Song{
		VideoId:         song.VideoId,
		Title:           song.Title,
		Artists:         song.Artists,
		Album:           song.Album,
		AlbumId:         song.AlbumId,
		DurationSeconds: song.DurationSeconds,
		Liked:           song.Liked,
		Thumbnails:      song.Thumbnails,
		IsExplicit:      song.IsExplicit,
		Url:             song.Url,
	}
}

func fetchWatchPlaylistCmd(ytClient genconnect.MusicServiceClient, videoID string, playbackGen uint64) tea.Cmd {
	if ytClient == nil || videoID == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		watchPlaylistItems, err := ytClient.GetWatchPlaylistItems(ctx, &musicpb.GetWatchPlaylistItemsRequest{
			VideoId: videoID,
			Limit:   100,
		})
		return types.WatchPlaylistItemsMsg{
			SourceID:           videoID,
			PlaybackGen:        playbackGen,
			WatchPlaylistItems: watchPlaylistItems,
			Err:                err,
		}
	}
}

func (m Model) playStandaloneWithWatch(track types.PlaylistTrackObject) (Model, tea.Cmd) {
	videoID := ""
	if track.Track != nil {
		videoID = track.Track.VideoId
	}
	m, playCmd := m.playStandaloneTrack(track)
	watchCmd := fetchWatchPlaylistCmd(m.YtMusicClient, videoID, m.playbackGen)
	return m, tea.Batch(playCmd, watchCmd)
}

func fetchDirectPlayVideoSong(ctx context.Context, ytClient genconnect.MusicServiceClient, videoID string) *musicpb.Song {
	resp, err := ytClient.GetTrack(ctx, &musicpb.GetTrackRequest{VideoId: videoID})
	if err == nil && resp != nil && resp.Track != nil && resp.Track.VideoId != "" {
		return resp.Track
	}
	return &musicpb.Song{VideoId: videoID, Title: videoID}
}

func resolveDirectPlayQuery(ctx context.Context, ytClient genconnect.MusicServiceClient, gen uint64, query string) tea.Msg {
	usedFilter := SearchFilterSongs
	resp, err := ytClient.GetSearchResults(ctx, &musicpb.GetSearchResultsRequest{
		Query:  query,
		Filter: string(SearchFilterSongs),
	})
	if ctx.Err() != nil {
		return nil
	}
	if err == nil && (resp == nil || len(resp.Songs) == 0) {
		usedFilter = SearchFilterAll
		resp, err = ytClient.GetSearchResults(ctx, &musicpb.GetSearchResultsRequest{
			Query:  query,
			Filter: string(SearchFilterAll),
		})
		if ctx.Err() != nil {
			return nil
		}
	}
	if err != nil {
		return types.DirectPlayResolvedMsg{Generation: gen, Target: query, IsSearch: true, Filter: usedFilter, Err: err}
	}
	items := convertSearchResponseItems(resp)
	searchResp := &types.SearchResponse{Items: items}
	var topSong *musicpb.Song
	if resp != nil {
		for _, candidate := range resp.Songs {
			converted := searchResultSongToProto(candidate)
			if converted != nil && converted.VideoId != "" {
				topSong = converted
				break
			}
		}
	}
	if topSong == nil {
		return types.DirectPlayResolvedMsg{
			Generation: gen,
			Target:     query,
			IsSearch:   true,
			Filter:     usedFilter,
			SearchResp: searchResp,
			Err:        fmt.Errorf("no matching tracks found for %q", query),
		}
	}
	return types.DirectPlayResolvedMsg{
		Generation: gen,
		Target:     query,
		Title:      topSong.Title,
		IsSearch:   true,
		Filter:     usedFilter,
		SearchResp: searchResp,
		Track:      &types.PlaylistTrackObject{Track: topSong},
	}
}

func resolveDirectPlayVideo(ctx context.Context, ytClient genconnect.MusicServiceClient, gen uint64, parsed directPlayTarget) tea.Msg {
	song := fetchDirectPlayVideoSong(ctx, ytClient, parsed.VideoID)
	if ctx.Err() != nil {
		return nil
	}
	track := &types.PlaylistTrackObject{Track: song}
	return types.DirectPlayResolvedMsg{
		Generation:   gen,
		Target:       parsed.Raw,
		Title:        song.Title,
		IsCollection: false,
		Track:        track,
	}
}

func resolveDirectPlayPlaylist(ctx context.Context, ytClient genconnect.MusicServiceClient, gen uint64, parsed directPlayTarget) tea.Msg {
	resp, err := ytClient.GetPlaylistItems(ctx, &musicpb.GetPlaylistItemsRequest{
		PlaylistId: parsed.PlaylistID,
		Limit:      defaultSidebarFetchLimit,
	})
	if ctx.Err() != nil {
		return nil
	}
	var tracks []*types.PlaylistTrackObject
	startIdx := 0
	foundVideo := false
	if err == nil && resp != nil {
		tracks = make([]*types.PlaylistTrackObject, 0, len(resp.Tracks))
		for _, song := range resp.Tracks {
			if song == nil || strings.TrimSpace(song.VideoId) == "" {
				continue
			}
			if parsed.VideoID != "" && !foundVideo && song.VideoId == parsed.VideoID {
				startIdx = len(tracks)
				foundVideo = true
			}
			tracks = append(tracks, &types.PlaylistTrackObject{Track: song})
		}
	}
	if len(tracks) == 0 {
		if parsed.VideoID != "" {
			return resolveDirectPlayVideo(ctx, ytClient, gen, parsed)
		}
		if err != nil {
			return types.DirectPlayResolvedMsg{Generation: gen, Target: parsed.Raw, Err: err}
		}
		return types.DirectPlayResolvedMsg{Generation: gen, Target: parsed.Raw, Err: fmt.Errorf("playlist is empty or unavailable")}
	}
	if parsed.VideoID != "" && !foundVideo {
		requestedSong := fetchDirectPlayVideoSong(ctx, ytClient, parsed.VideoID)
		if ctx.Err() != nil {
			return nil
		}
		tracks = slices.Insert(tracks, 0, &types.PlaylistTrackObject{Track: requestedSong})
		startIdx = 0
	}
	title := strings.TrimSpace(resp.Title)
	if title == "" {
		title = "Playlist"
	}
	return types.DirectPlayResolvedMsg{
		Generation:   gen,
		Target:       parsed.Raw,
		Title:        title,
		IsCollection: true,
		Tracks:       tracks,
		StartIndex:   startIdx,
	}
}

func resolveDirectPlayAlbum(ctx context.Context, ytClient genconnect.MusicServiceClient, gen uint64, parsed directPlayTarget) tea.Msg {
	resp, err := ytClient.GetAlbumTracks(ctx, &musicpb.GetAlbumTracksRequest{
		BrowseId: parsed.BrowseID,
	})
	if ctx.Err() != nil {
		return nil
	}
	if err != nil {
		return types.DirectPlayResolvedMsg{Generation: gen, Target: parsed.Raw, Err: err}
	}
	if resp == nil || len(resp.Tracks) == 0 {
		return types.DirectPlayResolvedMsg{Generation: gen, Target: parsed.Raw, Err: fmt.Errorf("album is empty or unavailable")}
	}
	tracks := make([]*types.PlaylistTrackObject, 0, len(resp.Tracks))
	for _, song := range resp.Tracks {
		if song == nil || strings.TrimSpace(song.VideoId) == "" {
			continue
		}
		if len(song.Thumbnails) == 0 && len(resp.Thumbnails) > 0 {
			song.Thumbnails = resp.Thumbnails
		}
		tracks = append(tracks, &types.PlaylistTrackObject{Track: song})
	}
	if len(tracks) == 0 {
		return types.DirectPlayResolvedMsg{Generation: gen, Target: parsed.Raw, Err: fmt.Errorf("album is empty or unavailable")}
	}
	title := strings.TrimSpace(resp.Title)
	if title == "" {
		title = "Album"
	}
	return types.DirectPlayResolvedMsg{
		Generation:   gen,
		Target:       parsed.Raw,
		Title:        title,
		IsCollection: true,
		Tracks:       tracks,
		StartIndex:   0,
	}
}

func (m Model) handleStartDirectPlay(rawTarget string) (Model, tea.Cmd) {
	target := strings.TrimSpace(rawTarget)
	if target == "" {
		return m, nil
	}
	m.Search.Blur()
	m.FocusedOn = MainView
	updateDelegate(&m)
	m.cancelNavigation()
	m.cancelLyrics()
	m.clearNavHistory()
	m.IsOnPagination = false
	m.PaginationInfo = nil
	if m.YtMusicClient == nil {
		m.IsSearchLoading = false
		return m, nil
	}
	m.IsSearchLoading = true
	gen := m.navigationGen
	ctx, cancel := context.WithCancel(context.Background())
	m.navigationCancel = cancel
	ytClient := m.YtMusicClient
	parsed := parseDirectPlayTarget(target)

	resolveCmd := func() tea.Msg {
		defer cancel()
		if ctx.Err() != nil {
			return nil
		}
		switch parsed.Kind {
		case directPlayVideo:
			return resolveDirectPlayVideo(ctx, ytClient, gen, parsed)
		case directPlayPlaylist:
			return resolveDirectPlayPlaylist(ctx, ytClient, gen, parsed)
		case directPlayAlbum:
			return resolveDirectPlayAlbum(ctx, ytClient, gen, parsed)
		default:
			return resolveDirectPlayQuery(ctx, ytClient, gen, parsed.Raw)
		}
	}
	return m, resolveCmd
}

func (m Model) applyDirectPlaySearchState(target string, filter SearchFilter, searchResp *types.SearchResponse) Model {
	m.Search.SetValue(target)
	m.SearchQuery = target
	m.searchResultQuery = target
	m.SearchFilter = filter
	m.searchResultFilter = filter
	if searchResp != nil {
		if m.searchCache == nil {
			m.searchCache = make(map[searchCacheKey][]list.Item)
		}
		m.searchCache[searchCacheKey{query: target, filter: filter}] = slices.Clone(searchResp.Items)
		m = m.getSearchResultModel(searchResp)
	}
	m.MainViewMode = SearchResultMode
	m.focusSearchResults()
	return m
}

func (m Model) applyDirectPlayNormalView(title string, tracks []*types.PlaylistTrackObject, selectedIdx int) (Model, tea.Cmd) {
	listItems := make([]list.Item, 0, len(tracks))
	for _, track := range tracks {
		listItems = append(listItems, *track)
	}
	m.SelectedPlayListItems.ResetFilter()
	listCmd := wrapListCmd(listTargetPlaylist, m.SelectedPlayListItems.SetItems(listItems))
	m.SelectedPlayListItems.Select(selectedIdx)
	m.SelectedPlayListItems.Title = title
	m.MainViewMode = NormalMode
	m.NormalViewKind = NormalViewDefault
	m.Search.Blur()
	m.FocusedOn = MainView
	m.BreadcrumbItems = []types.Breadcrumb{{Name: title, Icon: PlayIcon}}
	updateDelegate(&m)
	return m, listCmd
}

func (m Model) handleDirectPlayResolved(msg types.DirectPlayResolvedMsg) (tea.Model, tea.Cmd) {
	if msg.Generation != 0 && msg.Generation != m.navigationGen {
		return m, nil
	}
	m.IsSearchLoading = false
	if msg.Err != nil {
		if errors.Is(msg.Err, context.Canceled) {
			return m, nil
		}
		if msg.IsSearch && msg.SearchResp != nil {
			m = m.applyDirectPlaySearchState(msg.Target, msg.Filter, msg.SearchResp)
		}
		return m, m.Alert.NewAlertCmd(bubbleup.ErrorKey, formatUserError(msg.Err))
	}

	if msg.IsSearch {
		m = m.applyDirectPlaySearchState(msg.Target, msg.Filter, msg.SearchResp)
		if msg.Track == nil || msg.Track.Track == nil {
			return m, nil
		}
		return m.playStandaloneWithWatch(*msg.Track)
	}

	if !msg.IsCollection {
		if msg.Track == nil || msg.Track.Track == nil {
			return m, nil
		}
		m, listCmd := m.applyDirectPlayNormalView(msg.Title, []*types.PlaylistTrackObject{msg.Track}, 0)
		m, playCmd := m.playStandaloneWithWatch(*msg.Track)
		return m, tea.Batch(listCmd, playCmd)
	}

	validTracks := make([]*types.PlaylistTrackObject, 0, len(msg.Tracks))
	for _, track := range msg.Tracks {
		if track != nil && track.Track != nil && strings.TrimSpace(track.Track.VideoId) != "" {
			validTracks = append(validTracks, track)
		}
	}
	if len(validTracks) == 0 {
		return m, nil
	}
	startIdx := min(max(msg.StartIndex, 0), len(validTracks)-1)
	m, listCmd := m.applyDirectPlayNormalView(msg.Title, validTracks, startIdx)
	m.SetPlaybackContext(validTracks, msg.Title, startIdx)
	m, playCmd := m.PlaySelectedMusic(*validTracks[startIdx])
	return m, tea.Batch(listCmd, playCmd)
}
