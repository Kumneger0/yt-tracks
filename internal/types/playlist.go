package types // nolint:revive

import (
	musicpb "github.com/kumneger0/yt-tracks/gen"
)

type PlaylistItemsResponse struct {
	Total int                    `json:"total"`
	Items []*PlaylistTrackObject `json:"items"`
}

type PlaylistTrackObject struct {
	Track             *musicpb.Song      `json:"track"`
	StreamAndDuration *StreamAndDuration `json:"streamAndDuration"`
	IsItFromQueue     bool               `json:"isItFromQueue"`
	IsItFromSearch    bool               `json:"-"`
	IsLive            bool               `json:"-"`
	DirectURL         string             `json:"-"`
}

func (playlist PlaylistTrackObject) FilterValue() string {
	if playlist.Track == nil {
		return ""
	}
	return filterWithArtists(playlist.Track.Title, playlist.Track.Artists, "")
}

func (playlist PlaylistTrackObject) Title() string {
	if playlist.Track == nil {
		return ""
	}
	return playlist.Track.Title
}

func (playlist PlaylistTrackObject) IsYouTubeTrack() bool {
	return playlist.Track != nil && !playlist.IsLive && playlist.DirectURL == "" && playlist.Track.VideoId != ""
}
