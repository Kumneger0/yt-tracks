package lofi

import (
	"net/url"
	"strings"
	"testing"

	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/types"
)

const (
	testBoxLofiID   = "box-lofi"
	testBoxLofiName = "Box Lofi"
	testStudyBeats  = "Study beats"
	testLofi247Name = "Lofi 24/7"
	testChilloutTag = "chillout, lofi"
)

func TestDefaultStreams(t *testing.T) {
	t.Parallel()

	streams := DefaultStreams()
	if len(streams) == 0 {
		t.Fatal("expected non-empty default streams")
	}

	for _, stream := range streams {
		if stream.ID == "" || stream.Name == "" || stream.URL == "" {
			t.Fatalf("incomplete default stream: %+v", stream)
		}
		parsed, err := url.ParseRequestURI(stream.URL)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			t.Fatalf("invalid default stream URL %q: err=%v", stream.URL, err)
		}
	}
}

func TestResolveStreams(t *testing.T) {
	t.Parallel()

	defaults := DefaultStreams()
	custom := []config.LofiStream{
		{Name: "  My Lofi  ", Description: "Study vibes", URL: "https://example.com/lofi.mp3"},
		{Name: "Missing URL", URL: ""},
		{Name: "Invalid Scheme", URL: "ftp://example.com/lofi.mp3"},
		{Name: "", URL: "https://example.com/noname.mp3"},
		{Name: "Duplicate Custom", URL: "https://example.com/lofi.mp3"},
		{Name: "Duplicate Default", URL: defaults[0].URL},
	}

	resolved := ResolveStreams(custom)
	if len(resolved) != len(defaults)+1 {
		t.Fatalf("ResolveStreams len = %d, want %d", len(resolved), len(defaults)+1)
	}

	if resolved[0].Name != "My Lofi" || resolved[0].ID != "custom-my-lofi" {
		t.Fatalf("unexpected first stream: %+v", resolved[0])
	}
	if resolved[0].Description != "Study vibes" {
		t.Fatalf("unexpected first description: %q", resolved[0].Description)
	}
}

func TestMatchStream(t *testing.T) {
	t.Parallel()

	const plazaID = "nightwave-plaza"
	streams := DefaultStreams()

	tests := []struct {
		name      string
		query     string
		wantFound bool
		wantID    string
	}{
		{name: "empty query selects first", query: "", wantFound: true, wantID: streams[0].ID},
		{name: "exact id", query: plazaID, wantFound: true, wantID: plazaID},
		{name: "case insensitive partial name", query: "chillsynth", wantFound: true, wantID: "nightride-chillsynth"},
		{name: "description match", query: "vaporwave", wantFound: true, wantID: plazaID},
		{name: "no match", query: "nonexistent-station-xyz", wantFound: false},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			idx, found := MatchStream(streams, testCase.query)
			if found != testCase.wantFound {
				t.Fatalf("MatchStream(%q) found = %v, want %v", testCase.query, found, testCase.wantFound)
			}
			if found && streams[idx].ID != testCase.wantID {
				t.Fatalf("MatchStream(%q) ID = %q, want %q", testCase.query, streams[idx].ID, testCase.wantID)
			}
		})
	}
}

func TestToPlaylistTrack(t *testing.T) {
	t.Parallel()

	stream := Stream{
		ID:          testBoxLofiID,
		Name:        testBoxLofiName,
		Description: testStudyBeats,
		URL:         "https://play.streamafrica.net/lofiradio",
	}

	track := ToPlaylistTrack(stream)
	if !track.IsLive {
		t.Fatal("expected IsLive to be true")
	}
	if track.DirectURL != stream.URL {
		t.Fatalf("DirectURL = %q, want %q", track.DirectURL, stream.URL)
	}
	if track.Track == nil || !strings.HasPrefix(track.Track.VideoId, VideoIDPrefix) {
		t.Fatalf("unexpected Track VideoId: %+v", track.Track)
	}
	if track.Track.Title != testBoxLofiName || len(track.Track.Artists) != 1 || track.Track.Artists[0].Name != testStudyBeats {
		t.Fatalf("unexpected Track metadata: %+v", track.Track)
	}
}

func TestFormatCount(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		count int
		want  string
	}{
		{name: "negative", count: -5, want: "0"},
		{name: "small", count: 421, want: "421"},
		{name: "exact thousand", count: 1000, want: "1k"},
		{name: "fractional thousand", count: 1361, want: "1.4k"},
		{name: "million", count: 1_200_000, want: "1.2M"},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := FormatCount(testCase.count); got != testCase.want {
				t.Fatalf("FormatCount(%d) = %q, want %q", testCase.count, got, testCase.want)
			}
		})
	}
}

func TestFormatStreamSubtitle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item types.LofiStreamItem
		want string
	}{
		{
			name: "custom stream",
			item: types.LofiStreamItem{Name: "Custom", Description: "Desk vibes", IsCustom: true},
			want: "★ Custom · Desk vibes",
		},
		{
			name: "popular with bitrate",
			item: types.LofiStreamItem{Name: testLofi247Name, Description: testChilloutTag, Votes: 1361, Bitrate: 128},
			want: "★ 1.4k · 128k · chillout, lofi",
		},
		{
			name: "curated fallback",
			item: types.LofiStreamItem{Name: testBoxLofiName, Description: testStudyBeats},
			want: "Curated · Study beats",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := FormatStreamSubtitle(testCase.item); got != testCase.want {
				t.Fatalf("FormatStreamSubtitle() = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestMergeStreams(t *testing.T) {
	t.Parallel()

	custom := []config.LofiStream{
		{Name: "My Station", Description: "Custom beats", URL: "https://example.com/custom.mp3"},
	}
	defaults := []Stream{
		{ID: "nightwave-plaza", Name: "Nightwave Plaza", Description: "Vaporwave", URL: "https://radio.plaza.one/mp3"},
		{ID: testBoxLofiID, Name: testBoxLofiName, Description: "Study", URL: "https://play.streamafrica.net/lofiradio"},
	}
	directory := []Stream{
		{
			ID:          "nightwave-plaza-mp3",
			Name:        "Nightwave Plaza MP3",
			Description: "vaporwave",
			URL:         "http://radio.plaza.one/mp3/",
			Votes:       600,
			ClickCount:  10,
			Bitrate:     182,
			StationUUID: "uuid-plaza",
		},
		{
			ID:          "lofi-24-7",
			Name:        testLofi247Name,
			Description: testChilloutTag,
			URL:         "https://example.com/lofi247.mp3",
			Votes:       1361,
			ClickCount:  115,
			Bitrate:     128,
			StationUUID: "uuid-247",
		},
		{
			ID:          "lofi-24-7-dup",
			Name:        testLofi247Name,
			Description: "dup",
			URL:         "https://example.com/lofi247-alt.mp3",
			Votes:       200,
			StationUUID: "uuid-dup",
		},
		{
			ID:          "custom-dup",
			Name:        "Custom Dup",
			Description: "ignored",
			URL:         "http://example.com/custom.mp3/",
			Votes:       9999,
		},
	}

	merged := MergeStreams(custom, defaults, directory)
	if len(merged) != 4 {
		t.Fatalf("MergeStreams len = %d, want 4 (%+v)", len(merged), merged)
	}
	if !merged[0].IsCustom || merged[0].Name != "My Station" {
		t.Fatalf("expected custom stream pinned first, got %+v", merged[0])
	}
	if merged[1].Name != testLofi247Name || merged[1].Votes != 1361 {
		t.Fatalf("expected highest voted station second, got %+v", merged[1])
	}
	if merged[2].ID != "nightwave-plaza" || merged[2].URL != "https://radio.plaza.one/mp3" || merged[2].Votes != 600 || merged[2].StationUUID != "uuid-plaza" {
		t.Fatalf("expected enriched default third without duplicate, got %+v", merged[2])
	}
	if merged[3].ID != testBoxLofiID || merged[3].Votes != 0 {
		t.Fatalf("expected unranked default last, got %+v", merged[3])
	}
}

func TestAllStreamsWithCustom(t *testing.T) {
	t.Parallel()

	custom := CustomStreams([]config.LofiStream{
		{Name: "Desk Beats", URL: "https://example.com/desk.mp3"},
		{Name: "Invalid", URL: "ftp://example.com/bad.mp3"},
	})
	if len(custom) != 1 || custom[0].ID != "custom-desk-beats" {
		t.Fatalf("unexpected CustomStreams result: %+v", custom)
	}

	allWithCustom := AllStreamsWithCustom(custom, nil)
	allDirect := AllStreams([]config.LofiStream{{Name: "Desk Beats", URL: "https://example.com/desk.mp3"}}, nil)
	if len(allWithCustom) != len(allDirect) || allWithCustom[0].ID != allDirect[0].ID {
		t.Fatalf("AllStreamsWithCustom mismatch: got %+v vs %+v", allWithCustom[0], allDirect[0])
	}
}
