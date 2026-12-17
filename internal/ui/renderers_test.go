package ui

import (
	"bytes"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/list"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
)

func TestTruncateText(t *testing.T) {
	assert.Equal(t, "", truncateText("hello", 0))
	assert.Equal(t, "hello", truncateText("hello", 10))
	assert.Equal(t, "hel…", truncateText("hello world", 4))
}

func TestExtractItemDisplayInfo(t *testing.T) {
	tests := []struct {
		name         string
		item         list.Item
		selTrack     *SelectedTrack
		wantIcon     string
		wantTitle    string
		wantSubtitle string
	}{
		{
			name: "SongItem",
			item: types.SongItem{
				Song: &musicpb.Song{
					VideoId: "123",
					Title:   "My Song",
					Artists: []*musicpb.Artist{{Name: "Artist A"}, {Name: "Artist B"}},
				},
			},
			wantIcon:     "♫",
			wantTitle:    "My Song",
			wantSubtitle: "Artist A, Artist B",
		},
		{
			name: "AlbumItem",
			item: types.AlbumItem{
				Album: &musicpb.Album{
					Title: "Greatest Hits",
					Type:  "Album",
					Year:  "2024",
				},
			},
			wantIcon:     "◉",
			wantTitle:    "Greatest Hits",
			wantSubtitle: "Album • 2024",
		},
		{
			name: "PlaylistItem",
			item: types.PlaylistItem{
				Playlist: &musicpb.Playlist{
					Title:  "Party Mix",
					Author: "DJ Kool",
				},
			},
			wantIcon:     "☰",
			wantTitle:    "Party Mix",
			wantSubtitle: "DJ Kool",
		},
		{
			name: "SidebarItem",
			item: types.SidebarItem{
				Name: TitleLibrary,
				Icon: "🔖",
			},
			wantIcon:     "🔖",
			wantTitle:    TitleLibrary,
			wantSubtitle: "",
		},
		{
			name: "HomePageSectionItem",
			item: types.HomePageSectionItem{
				SectionTitle: "Quick Picks",
			},
			wantIcon:     "▸",
			wantTitle:    "Quick Picks",
			wantSubtitle: "",
		},
		{
			name: "PlaylistTrackObject (current)",
			item: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: "v1", Title: "Current Track"},
			},
			selTrack: &SelectedTrack{
				PlaylistTrackObject: types.PlaylistTrackObject{
					Track: &musicpb.Song{VideoId: "v1"},
				},
			},
			wantIcon:     "♫",
			wantTitle:    "Current Track (current)",
			wantSubtitle: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			icon, title, subtitle := extractItemDisplayInfo(tt.item, tt.selTrack)
			assert.Equal(t, tt.wantIcon, icon)
			assert.Equal(t, tt.wantTitle, title)
			assert.Equal(t, tt.wantSubtitle, subtitle)
		})
	}
}

func TestIsItemSelected(t *testing.T) {
	delegate := CustomDelegate{
		Model: &Model{
			FocusedOn: SideView,
		},
	}

	model := list.New([]list.Item{types.SidebarItem{Name: TitleHome}}, delegate, 20, 10)
	model.Title = "yt-tracks"

	assert.True(t, isItemSelected(delegate, model, 0))

	delegate.Model.FocusedOn = MainView
	model.Title = "Search Results"
	assert.True(t, isItemSelected(delegate, model, 0))

	model.Title = "Queue"
	assert.False(t, isItemSelected(delegate, model, 0))
}

func TestCustomDelegate_Render(t *testing.T) {
	delegate := CustomDelegate{
		Model: &Model{
			FocusedOn: SideView,
		},
	}

	model := list.New([]list.Item{types.SidebarItem{Name: TitleHome, Icon: "⌂"}}, delegate, 30, 10)
	model.Title = "yt-tracks"

	var buf bytes.Buffer
	delegate.Render(&buf, model, 0, types.SidebarItem{Name: TitleHome, Icon: "⌂"})
	assert.NotEmpty(t, buf.String())
	assert.Contains(t, buf.String(), TitleHome)
}

const (
	testBoxLofiTitle = "Box Lofi"
	testBoxLofiVidID = "lofi:box-lofi"
	testLofi247ID    = "lofi-24-7"
	testLofi247Name  = "Lofi 24/7"
	testLofi247URL   = "https://example.com/lofi247.mp3"
	testChilloutTag  = "chillout, lofi"
	testReyfmQuery   = "reyfm"
	testReyfmName    = "REYFM #LOFI"
)

func TestRenderNowPlaying_LiveVsTrack(t *testing.T) {
	liveModel := &Model{
		Width: 80,
		SelectedTrack: &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId: testBoxLofiVidID,
					Title:   testBoxLofiTitle,
					Artists: []*musicpb.Artist{{Name: "Study beats"}},
				},
				IsLive: true,
			},
		},
	}
	liveOut := renderNowPlaying(liveModel, 75*time.Second, 0)
	assert.Contains(t, liveOut, "LIVE")
	assert.Contains(t, liveOut, "01:15")
	assert.NotContains(t, liveOut, UnlikedIcon)
	assert.NotContains(t, liveOut, LikedIcon)

	songModel := &Model{
		Width: 80,
		SelectedTrack: &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         "vid1",
					Title:           "Normal Track",
					DurationSeconds: 180,
				},
			},
		},
	}
	songOut := renderNowPlaying(songModel, 30*time.Second, 180*time.Second)
	assert.Contains(t, songOut, "00:30 / 03:00")
	assert.Contains(t, songOut, UnlikedIcon)
	assert.NotContains(t, songOut, "LIVE")
}

func TestExtractItemDisplayInfo_LofiStreamPopularity(t *testing.T) {
	t.Parallel()

	popular := types.LofiStreamItem{
		ID:          testLofi247ID,
		Name:        testLofi247Name,
		Description: testChilloutTag,
		Votes:       1361,
		Bitrate:     128,
	}
	icon, title, subtitle := extractItemDisplayInfo(popular, nil)
	assert.Equal(t, LofiIcon, icon)
	assert.Equal(t, testLofi247Name, title)
	assert.Equal(t, "★ 1.4k · 128k · chillout, lofi", subtitle)

	custom := types.LofiStreamItem{
		ID:          "custom-study",
		Name:        "Study Radio",
		Description: "Custom beats",
		IsCustom:    true,
	}
	_, _, customSub := extractItemDisplayInfo(custom, nil)
	assert.Equal(t, "★ Custom · Custom beats", customSub)

	curated := types.LofiStreamItem{
		ID:          "box-lofi",
		Name:        testBoxLofiTitle,
		Description: "Study beats",
	}
	_, _, curatedSub := extractItemDisplayInfo(curated, nil)
	assert.Equal(t, "Curated · Study beats", curatedSub)
}

func TestFormatViewCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		count int64
		want  string
	}{
		{name: "negative", count: -5, want: ""},
		{name: "zero", count: 0, want: ""},
		{name: "one", count: 1, want: "1"},
		{name: "hundreds", count: 950, want: "950"},
		{name: "exact thousand", count: 1_000, want: "1K"},
		{name: "fractional thousand", count: 1_450, want: "1.4K"},
		{name: "exact million", count: 1_000_000, want: "1M"},
		{name: "fractional million", count: 12_500_000, want: "12.5M"},
		{name: "exact billion", count: 1_022_638_641, want: "1B"},
		{name: "fractional billion", count: 3_700_000_000, want: "3.7B"},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, testCase.want, formatViewCount(testCase.count))
		})
	}
}

func TestRenderNowPlaying_ViewCount(t *testing.T) {
	t.Parallel()

	withViews := &Model{
		Width: 100,
		SelectedTrack: &SelectedTrack{
			viewCount: 1_022_638_641,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         "vid1",
					Title:           "Normal Track",
					DurationSeconds: 180,
				},
			},
		},
	}
	outWithViews := renderNowPlaying(withViews, 30*time.Second, 180*time.Second)
	assert.Contains(t, outWithViews, "· 1B views")

	singleView := &Model{
		Width: 100,
		SelectedTrack: &SelectedTrack{
			viewCount: 1,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         "vid2",
					Title:           "Rare Track",
					DurationSeconds: 180,
				},
			},
		},
	}
	outSingle := renderNowPlaying(singleView, 10*time.Second, 180*time.Second)
	assert.Contains(t, outSingle, "· 1 view")
	assert.NotContains(t, outSingle, "1 views")

	noViews := &Model{
		Width: 100,
		SelectedTrack: &SelectedTrack{
			viewCount: 0,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         "vid3",
					Title:           "No Views Track",
					DurationSeconds: 180,
				},
			},
		},
	}
	outNoViews := renderNowPlaying(noViews, 10*time.Second, 180*time.Second)
	assert.NotContains(t, outNoViews, "view")

	liveStream := &Model{
		Width: 100,
		SelectedTrack: &SelectedTrack{
			viewCount: 5000,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId: testBoxLofiVidID,
					Title:   testBoxLofiTitle,
				},
				IsLive: true,
			},
		},
	}
	outLive := renderNowPlaying(liveStream, 10*time.Second, 0)
	assert.NotContains(t, outLive, "views")
}

func TestFormatTime(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		duration   time.Duration
		forceHours bool
		want       string
	}{
		{name: "negative", duration: -5 * time.Second, want: "00:00"},
		{name: "zero", duration: 0, want: "00:00"},
		{name: "under one hour", duration: 75 * time.Second, want: "01:15"},
		{name: "just under one hour", duration: 59*time.Minute + 59*time.Second, want: "59:59"},
		{name: "exact one hour", duration: time.Hour, want: "01:00:00"},
		{name: "hundred minutes", duration: 100 * time.Minute, want: "01:40:00"},
		{name: "multi-digit hours", duration: 12*time.Hour + 3*time.Minute + 4*time.Second, want: "12:03:04"},
		{name: "forced hours under one hour", duration: 30 * time.Second, forceHours: true, want: "00:00:30"},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if testCase.forceHours {
				assert.Equal(t, testCase.want, formatTimeWithHours(testCase.duration, true))
				return
			}
			assert.Equal(t, testCase.want, formatTime(testCase.duration))
		})
	}
}

func TestRenderNowPlaying_LongDuration(t *testing.T) {
	t.Parallel()

	longTrack := &Model{
		Width: 100,
		SelectedTrack: &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         "long-vid",
					Title:           "100 Minute Mix",
					DurationSeconds: 6000,
				},
			},
		},
	}
	songOut := renderNowPlaying(longTrack, 30*time.Second, 100*time.Minute)
	assert.Contains(t, songOut, "00:00:30 / 01:40:00")
	assert.NotContains(t, songOut, "100:00")

	liveStream := &Model{
		Width: 100,
		SelectedTrack: &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId: testBoxLofiVidID,
					Title:   testBoxLofiTitle,
				},
				IsLive: true,
			},
		},
	}
	liveOut := renderNowPlaying(liveStream, 100*time.Minute, 0)
	assert.Contains(t, liveOut, "01:40:00")
	assert.NotContains(t, liveOut, "100:00")
}

func TestFormatVolumeIndicator(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		volume int
		muted  bool
		want   string
	}{
		{name: "muted overrides volume", volume: 80, muted: true, want: "🔇 Muted"},
		{name: "zero volume", volume: 0, muted: false, want: "🔇 0%"},
		{name: "low volume", volume: 20, muted: false, want: "🔈 20%"},
		{name: "medium volume", volume: 50, muted: false, want: "🔉 50%"},
		{name: "high volume", volume: 100, muted: false, want: "🔊 100%"},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, testCase.want, formatVolumeIndicator(testCase.volume, testCase.muted))
		})
	}
}

func TestRenderNowPlaying_VolumeAndMute(t *testing.T) {
	t.Parallel()

	vol75 := 75
	songModel := &Model{
		Width:  100,
		Volume: &vol75,
		SelectedTrack: &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         testVideoID1,
					Title:           "Track",
					DurationSeconds: 180,
				},
			},
		},
	}
	assert.Contains(t, renderNowPlaying(songModel, 10*time.Second, 180*time.Second), "🔊 75%")

	songModel.IsMuted = true
	assert.Contains(t, renderNowPlaying(songModel, 10*time.Second, 180*time.Second), "🔇 Muted")

	vol40 := 40
	liveModel := &Model{
		Width:  100,
		Volume: &vol40,
		SelectedTrack: &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId: testBoxLofiVidID,
					Title:   testBoxLofiTitle,
				},
				IsLive: true,
			},
		},
	}
	assert.Contains(t, renderNowPlaying(liveModel, 15*time.Second, 0), "🔉 40%")

	liveModel.IsMuted = true
	assert.Contains(t, renderNowPlaying(liveModel, 15*time.Second, 0), "🔇 Muted")
}
