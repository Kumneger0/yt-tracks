package types // nolint:revive

import (
	"strings"

	musicpb "github.com/kumneger0/yt-tracks/gen"
)

func joinFilterParts(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	return strings.Join(cleaned, " ")
}

func filterWithArtists(title string, artists []*musicpb.Artist, fallback string) string {
	names := make([]string, 0, len(artists))
	for _, artist := range artists {
		if artist == nil {
			continue
		}
		trimmed := strings.TrimSpace(artist.Name)
		if trimmed != "" {
			names = append(names, trimmed)
		}
	}
	if len(names) > 0 {
		return joinFilterParts(title, strings.Join(names, " "))
	}
	if trimmedFallback := strings.TrimSpace(fallback); trimmedFallback != "" {
		return joinFilterParts(title, trimmedFallback)
	}
	return title
}

type SongItem struct {
	*musicpb.Song
}

func (s SongItem) FilterValue() string {
	if s.Song == nil {
		return ""
	}
	return filterWithArtists(s.Song.Title, s.Song.Artists, "")
}

type AlbumItem struct {
	*musicpb.Album
}

func (a AlbumItem) FilterValue() string {
	if a.Album == nil {
		return ""
	}
	return filterWithArtists(a.Album.Title+" (album)", a.Album.Artists, "")
}

type PlaylistItem struct {
	*musicpb.Playlist
}

func (p PlaylistItem) FilterValue() string {
	if p.Playlist == nil {
		return ""
	}
	return joinFilterParts(p.Playlist.Title+" (playlist)", p.Playlist.Author)
}

type ArtistItem struct {
	*musicpb.Artist
}

func (a ArtistItem) FilterValue() string {
	if a.Artist == nil {
		return ""
	}
	return a.Artist.Name + " (artist)"
}

type SearchResultSongItem struct {
	*musicpb.SearchResultSong
}

func (s SearchResultSongItem) FilterValue() string {
	if s.SearchResultSong == nil {
		return ""
	}
	return filterWithArtists(s.SearchResultSong.Title, s.SearchResultSong.Artists, "")
}

type SearchResultAlbumItem struct {
	*musicpb.SearchResultAlbum
}

func (s SearchResultAlbumItem) FilterValue() string {
	if s.SearchResultAlbum == nil {
		return ""
	}
	return filterWithArtists(s.SearchResultAlbum.Title+" (album)", s.SearchResultAlbum.Artists, "")
}

type SearchResultArtistItem struct {
	*musicpb.SearchResultArtist
}

func (s SearchResultArtistItem) FilterValue() string {
	if s.SearchResultArtist == nil {
		return ""
	}
	return s.SearchResultArtist.Name + " (artist)"
}

type SearchResultPlaylistItem struct {
	*musicpb.SearchResultPlaylist
}

func (s SearchResultPlaylistItem) FilterValue() string {
	if s.SearchResultPlaylist == nil {
		return ""
	}
	return joinFilterParts(s.SearchResultPlaylist.Title+" (playlist)", s.SearchResultPlaylist.Author)
}

type SearchResultPodcastItem struct {
	*musicpb.SearchResultPodcast
}

func (s SearchResultPodcastItem) FilterValue() string {
	if s.SearchResultPodcast == nil {
		return ""
	}
	return joinFilterParts(s.SearchResultPodcast.Title+" (podcast)", s.SearchResultPodcast.Author)
}

type SearchResultEpisodeItem struct {
	*musicpb.SearchResultEpisode
}

func (s SearchResultEpisodeItem) FilterValue() string {
	if s.SearchResultEpisode == nil {
		return ""
	}
	return joinFilterParts(s.SearchResultEpisode.Title+" (episode)", s.SearchResultEpisode.PodcastName)
}

type SongRelatedContentItem struct {
	*musicpb.SongRelatedContent
}

func (s SongRelatedContentItem) FilterValue() string {
	if s.SongRelatedContent == nil {
		return ""
	}
	return filterWithArtists(s.SongRelatedContent.Title, s.SongRelatedContent.Artists, s.SongRelatedContent.Description)
}

func (f FollowedArtistItem) FilterValue() string {
	if f.FollowedArtist == nil {
		return ""
	}
	return f.FollowedArtist.Name + " (artist)"
}

type FollowedArtistItem struct {
	*musicpb.FollowedArtist
}

type LibraryChannelItem struct {
	*musicpb.LibraryChannel
}

func (c LibraryChannelItem) FilterValue() string {
	if c.LibraryChannel == nil {
		return ""
	}
	return c.LibraryChannel.Name + " (channel)"
}

type PodcastItem struct {
	*musicpb.Podcast
}

func (p PodcastItem) FilterValue() string {
	if p.Podcast == nil {
		return ""
	}
	return joinFilterParts(p.Podcast.Title+" (podcast)", p.Podcast.Author)
}

type LofiStreamItem struct {
	ID          string
	Name        string
	Description string
	URL         string
	Votes       int
	ClickCount  int
	Bitrate     int
	Codec       string
	StationUUID string
	IsCustom    bool
}

func (l LofiStreamItem) FilterValue() string {
	if l.Description == "" {
		return l.Name
	}
	return l.Name + " " + l.Description
}
