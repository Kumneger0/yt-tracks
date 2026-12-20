package types // nolint:revive

import (
	musicpb "github.com/kumneger0/yt-tracks/gen"
)

type UserSavedTracksListItem struct {
	Name string
}

func (u UserSavedTracksListItem) FilterValue() string {
	return u.Name
}

func (u UserSavedTracksListItem) Title() string {
	return u.Name
}

type SidebarSection string

const (
	SidebarSectionHome       SidebarSection = "home"
	SidebarSectionLibrary    SidebarSection = "library"
	SidebarSectionLikedSongs SidebarSection = "liked_songs"
	SidebarSectionHistory    SidebarSection = "history"
	SidebarSectionLofi       SidebarSection = "lofi"
)

type SidebarItem struct {
	ID   SidebarSection
	Name string
	Icon string
}

func (h SidebarItem) FilterValue() string {
	return h.Name
}

func (h SidebarItem) Title() string {
	return h.Name
}

type HomePageSectionItem struct {
	SectionTitle    string
	Index           int
	Artists         []*musicpb.Artist
	DurationSeconds int32
}

func (h HomePageSectionItem) FilterValue() string {
	return h.SectionTitle
}

func (h HomePageSectionItem) Title() string {
	return h.SectionTitle
}

type HomePageContentItem struct {
	ItemTitle       string
	PlaylistID      string
	VideoID         string
	BrowseID        string
	ContentType     string
	Description     string
	Artists         []*musicpb.Artist
	DurationSeconds int32
	Thumbnails      []*musicpb.Thumbnail
}

func (h HomePageContentItem) FilterValue() string {
	return filterWithArtists(h.ItemTitle, h.Artists, h.Description)
}

func (h HomePageContentItem) Title() string {
	return h.ItemTitle
}

func (h HomePageContentItem) Subtitle() string {
	return h.Description
}

type Breadcrumb struct{ Name, Icon string }
