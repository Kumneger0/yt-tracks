package types // nolint:revive

import (
	"io"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/ebitengine/oto/v3"
	musicpb "github.com/kumneger0/yt-tracks/gen"
)

type NextPageURLType string

const (
	NextPageURLTypePlaylistTracks NextPageURLType = "playlistTracks"
	NextPageURLTypeUserSavedItems NextPageURLType = "userSavedItems"
)

type PaginationInfo struct {
	Next            string
	NextPageURLType NextPageURLType
	NextItemID      string
}

type UpdatePlaylistMsg struct {
	Playlist       []*PlaylistTrackObject
	Err            error
	PaginationInfo *PaginationInfo
	Generation     uint64
}

var PlayedSecondsUpdateChan = make(chan PlayedSecondsUpdateMsg)

type PlayedSecondsUpdateMsg struct {
	CurrentSeconds float64
	Generation     uint64
}

type MessageType string

const (
	NextTrack     MessageType = "nextTrack"
	PreviousTrack MessageType = "previousTrack"
	PlayPause     MessageType = "playPause"
	Play          MessageType = "play"
	Pause         MessageType = "pause"
	SetShuffle    MessageType = "setShuffle"
	SetLoopStatus MessageType = "setLoopStatus"
)

type DBusMessage struct {
	MessageType
	Shuffle    bool
	LoopStatus string
}

type SearchingMsg struct{}

type StartLofiStreamMsg struct {
	StationQuery string
	ExactMatch   bool
}

type StartDirectPlayMsg struct {
	Target string
}

type DirectPlayResolvedMsg struct {
	Generation   uint64
	Target       string
	Title        string
	IsSearch     bool
	IsCollection bool
	SearchResp   *SearchResponse
	Filter       SearchFilter
	Tracks       []*PlaylistTrackObject
	StartIndex   int
	Track        *PlaylistTrackObject
	Err          error
}

type LoadHomePageMsg struct{}

type LoadLofiDirectoryMsg struct{}

type LofiDirectoryLoadedMsg struct {
	Items []LofiStreamItem
	Err   error
}

type SearchFilter string

const (
	SearchFilterAll       SearchFilter = ""
	SearchFilterSongs     SearchFilter = "songs"
	SearchFilterAlbums    SearchFilter = "albums"
	SearchFilterArtists   SearchFilter = "artists"
	SearchFilterPlaylists SearchFilter = "playlists"
	SearchFilterPodcasts  SearchFilter = "podcasts"
)

type SearchResultMsg struct {
	Result     *SearchResponse
	Err        error
	Generation uint64
	Query      string
	Filter     SearchFilter
}

type PythonBackendHealthResponseMsg struct {
	Response *musicpb.HealthCheckResponse
	Err      error
}

type CheckUserSavedTrackResponseMsg struct {
	VideoID string
	Saved   bool
	Err     error
}

type LikeUnlikeTrackResponseMsg struct {
	TrackID    string
	TrackTitle string
	Liked      bool
	Err        error
}

type SearchAndDownloadMusicMsg struct {
	Player             *Player
	VideoID            string
	Err                error
	StreamAndDuration  *StreamAndDuration
	Generation         uint64
	IsSeek             bool
	StartOffsetSeconds float64
}

type StreamAndDuration struct {
	URL         string
	Duration    string
	ViewCount   int64
	HTTPHeaders map[string]string
	FetchedAt   time.Time
}

func (s *StreamAndDuration) IsFresh(maxAge time.Duration) bool {
	if s == nil || s.URL == "" || s.FetchedAt.IsZero() {
		return false
	}
	return time.Since(s.FetchedAt) < maxAge
}

type NextTrackMsg struct {
	Result struct {
		TrackID           string
		StreamAndDuration StreamAndDuration
	}
	Err error
}

type Player struct {
	OtoPlayer         *oto.Player
	Close             func() error
	SetVolumeFunc     func(float64)
	PlayFunc          func()
	PauseFunc         func()
	IsPlayingFunc     func() bool
	ByteCounterReader *ByteCounterReader
}

func (player *Player) HasControls() bool {
	return player != nil && (player.OtoPlayer != nil || player.PlayFunc != nil || player.PauseFunc != nil || player.IsPlayingFunc != nil)
}

func (player *Player) Play() {
	if player == nil {
		return
	}
	if player.PlayFunc != nil {
		player.PlayFunc()
		return
	}
	if player.OtoPlayer != nil {
		player.OtoPlayer.Play()
	}
}

func (player *Player) Pause() {
	if player == nil {
		return
	}
	if player.PauseFunc != nil {
		player.PauseFunc()
		return
	}
	if player.OtoPlayer != nil {
		player.OtoPlayer.Pause()
	}
}

func (player *Player) IsPlaying() bool {
	if player == nil {
		return false
	}
	if player.IsPlayingFunc != nil {
		return player.IsPlayingFunc()
	}
	if player.OtoPlayer != nil {
		return player.OtoPlayer.IsPlaying()
	}
	return false
}

func (player *Player) SetVolume(volume float64) {
	if player == nil {
		return
	}
	if player.SetVolumeFunc != nil {
		player.SetVolumeFunc(volume)
		return
	}
	if player.OtoPlayer != nil {
		player.OtoPlayer.SetVolume(volume)
	}
}

type ByteCounterReader struct {
	R             io.Reader
	OffsetSeconds float64
	Generation    uint64
	total         atomic.Int64
}

func (b *ByteCounterReader) Read(p []byte) (int, error) {
	bytesRead, err := b.R.Read(p)
	if bytesRead > 0 {
		b.total.Add(int64(bytesRead))
		currentSeconds := b.CurrentSeconds()
		generation := b.Generation
		go func() {
			PlayedSecondsUpdateChan <- PlayedSecondsUpdateMsg{
				CurrentSeconds: currentSeconds,
				Generation:     generation,
			}
		}()
	}
	if err != nil && err != io.EOF {
		slog.Error(err.Error())
	}
	return bytesRead, err
}

func (b *ByteCounterReader) CurrentSeconds() float64 {
	return b.OffsetSeconds + float64(b.total.Load())/176400.0
}

type HomePageResponseMsg struct {
	Response   *musicpb.GetHomePageResponse
	Err        error
	Generation uint64
}

type UpdateHomePageContentMsg struct {
	Item       HomePageSectionItem
	Generation uint64
}

type PlaylistDetailMsg struct {
	Playlist   *musicpb.GetPlaylistItemsResponse
	Err        error
	Generation uint64
}

type GetLibraryMsg struct {
	Result     *musicpb.GetLibraryResponse
	Err        error
	Generation uint64
}

type RelatedSongsMsg struct {
	Related *musicpb.GetSongRelatedResponse
	Err     error
}
type WatchPlaylistItemsMsg struct {
	SourceID           string
	PlaybackGen        uint64
	WatchPlaylistItems *musicpb.GetWatchPlaylistItemsResponse
	Err                error
}

type LyricsMsg struct {
	LyricsResponse *musicpb.GetLyricsResponse
	Err            error
}

type ModalType int

const (
	ModalTypeNone ModalType = iota
	ModalTypeCreatePlaylist
	ModalTypePlaylistManagement
	ModalTypeDuplicateConfirm
	ModalTypeHelp
)

type OpenModalMsg struct {
	ModalType ModalType
}

type CloseModalMsg struct {
	ModalType ModalType
}

type CreatePlaylistMsg struct {
	Title         string
	Description   string
	PrivacyStatus string
	VideoIDs      []string
}

type CreatePlaylistResponseMsg struct {
	PlaylistID string
	Success    bool
	Err        error
}

type OpenAddToPlaylistLoadingMsg struct {
	TrackID    string
	TrackTitle string
}

type OpenAddToPlaylistModalMsg struct {
	TrackID    string
	TrackTitle string
	Playlists  []*musicpb.Playlist
	Membership map[string]string
	Err        error
}

type AddToPlaylistMsg struct {
	PlaylistID   string
	PlaylistName string
	TrackID      string
	TrackTitle   string
	Duplicates   bool
}

type AddToPlaylistResponseMsg struct {
	PlaylistID   string
	PlaylistName string
	TrackID      string
	TrackTitle   string
	Status       string
	Success      bool
	IsDuplicate  bool
	Err          error
}

type RemoveFromPlaylistMsg struct {
	PlaylistID   string
	PlaylistName string
	TrackID      string
	TrackTitle   string
}

type RemoveFromPlaylistResponseMsg struct {
	PlaylistID   string
	PlaylistName string
	TrackID      string
	TrackTitle   string
	Success      bool
	Err          error
}

type PromptDuplicateConfirmMsg struct {
	PlaylistID   string
	PlaylistName string
	TrackID      string
	TrackTitle   string
}
