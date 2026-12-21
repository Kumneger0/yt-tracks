package lofi

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/types"
)

const VideoIDPrefix = "lofi:"

type Stream struct {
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

func DefaultStreams() []Stream {
	return []Stream{
		{
			ID:          "box-lofi",
			Name:        "Box Lofi",
			Description: "Lofi hip-hop & study beats",
			URL:         "https://play.streamafrica.net/lofiradio",
		},
		{
			ID:          "fluxfm-chillhop",
			Name:        "FluxFM Chillhop",
			Description: "Relaxed chillhop & instrumental beats",
			URL:         "https://streams.fluxfm.de/Chillhop/mp3-320/streams.fluxfm.de/",
		},
		{
			ID:          "ilove-chillhop",
			Name:        "I Love Chillhop",
			Description: "24/7 chillhop & lofi beats",
			URL:         "https://streams.ilovemusic.de/iloveradio17.mp3",
		},
		{
			ID:          "nightride-chillsynth",
			Name:        "Chillsynth FM",
			Description: "Chill synthwave & dark ambient",
			URL:         "https://stream.nightride.fm/chillsynth.mp3",
		},
		{
			ID:          "nightride-synthwave",
			Name:        "Nightride FM",
			Description: "24/7 synthwave & outrun",
			URL:         "https://stream.nightride.fm/nightride.mp3",
		},
		{
			ID:          "nightwave-plaza",
			Name:        "Nightwave Plaza",
			Description: "24/7 vaporwave & chillwave",
			URL:         "https://radio.plaza.one/mp3",
		},
		{
			ID:          "somafm-vaporwaves",
			Name:        "SomaFM Vaporwaves",
			Description: "Dreamy vaporwave & future funk",
			URL:         "https://ice2.somafm.com/vaporwaves-128-mp3",
		},
		{
			ID:          "somafm-dronezone",
			Name:        "SomaFM Drone Zone",
			Description: "Atmospheric ambient for deep focus",
			URL:         "https://ice2.somafm.com/dronezone-128-mp3",
		},
		{
			ID:          "somafm-deepspaceone",
			Name:        "SomaFM Deep Space One",
			Description: "Deep ambient space music",
			URL:         "https://ice2.somafm.com/deepspaceone-128-mp3",
		},
	}
}

func ResolveStreams(custom []config.LofiStream) []Stream {
	return AllStreams(custom, nil)
}

func AllStreams(custom []config.LofiStream, directory []Stream) []Stream {
	return MergeStreams(custom, DefaultStreams(), directory)
}

func CustomStreams(custom []config.LofiStream) []Stream {
	return buildCustomStreams(custom)
}

func AllStreamsWithCustom(customStreams []Stream, directory []Stream) []Stream {
	return mergeStreamLists(customStreams, DefaultStreams(), directory)
}

func MergeStreams(custom []config.LofiStream, defaults []Stream, directory []Stream) []Stream {
	return mergeStreamLists(buildCustomStreams(custom), defaults, directory)
}

func mergeStreamLists(customStreams []Stream, defaults []Stream, directory []Stream) []Stream {
	seenURLs := make(map[string]struct{}, len(customStreams)+len(defaults)+len(directory))
	validCustom := make([]Stream, 0, len(customStreams))
	for _, entry := range customStreams {
		streamURL := strings.TrimSpace(entry.URL)
		if strings.TrimSpace(entry.Name) == "" || !isValidStreamURL(streamURL) {
			continue
		}
		normURL := normalizeStreamURL(streamURL)
		if _, exists := seenURLs[normURL]; exists {
			continue
		}
		seenURLs[normURL] = struct{}{}
		entry.IsCustom = true
		validCustom = append(validCustom, entry)
	}

	candidates := make([]Stream, 0, len(defaults)+len(directory))
	defaultByURL := make(map[string]int, len(defaults))
	seenNames := make(map[string]int, len(defaults)+len(directory))

	for _, entry := range defaults {
		normURL := normalizeStreamURL(entry.URL)
		if _, exists := seenURLs[normURL]; exists {
			continue
		}
		seenURLs[normURL] = struct{}{}
		idx := len(candidates)
		candidates = append(candidates, entry)
		defaultByURL[normURL] = idx
		seenNames[strings.ToLower(strings.TrimSpace(entry.Name))] = idx
	}

	for _, entry := range directory {
		mergeDirectoryStream(entry, seenURLs, defaultByURL, seenNames, &candidates)
	}

	popular := make([]Stream, 0, len(candidates))
	fallbackCurated := make([]Stream, 0, len(defaults))
	for _, entry := range candidates {
		if entry.Votes > 0 {
			popular = append(popular, entry)
		} else {
			fallbackCurated = append(fallbackCurated, entry)
		}
	}

	slices.SortFunc(popular, compareStreamsByPopularity)

	merged := make([]Stream, 0, len(validCustom)+len(popular)+len(fallbackCurated))
	merged = append(merged, validCustom...)
	merged = append(merged, popular...)
	merged = append(merged, fallbackCurated...)
	ensureUniqueStreamIDs(merged, defaultByURL)
	return merged
}

func buildCustomStreams(custom []config.LofiStream) []Stream {
	seenURLs := make(map[string]struct{}, len(custom))
	resolved := make([]Stream, 0, len(custom))
	for idx, entry := range custom {
		name := strings.TrimSpace(entry.Name)
		streamURL := strings.TrimSpace(entry.URL)
		if name == "" || !isValidStreamURL(streamURL) {
			continue
		}
		normURL := normalizeStreamURL(streamURL)
		if _, exists := seenURLs[normURL]; exists {
			continue
		}
		seenURLs[normURL] = struct{}{}

		description := strings.TrimSpace(entry.Description)
		if description == "" {
			description = "Custom lofi stream"
		}

		resolved = append(resolved, Stream{
			ID:          "custom-" + slugifyName(name, fmt.Sprintf("%d", idx+1)),
			Name:        name,
			Description: description,
			URL:         streamURL,
			IsCustom:    true,
		})
	}
	return resolved
}

func mergeDirectoryStream(
	entry Stream,
	seenURLs map[string]struct{},
	defaultByURL map[string]int,
	seenNames map[string]int,
	candidates *[]Stream,
) {
	streamURL := strings.TrimSpace(entry.URL)
	name := strings.TrimSpace(entry.Name)
	if name == "" || !isValidStreamURL(streamURL) {
		return
	}
	entry.Name = name
	entry.URL = streamURL
	normURL := normalizeStreamURL(streamURL)
	if idx, isDefault := defaultByURL[normURL]; isDefault {
		enrichStreamMetadata(&(*candidates)[idx], entry)
		return
	}
	if _, exists := seenURLs[normURL]; exists {
		return
	}

	lowerName := strings.ToLower(name)
	if idx, nameExists := seenNames[lowerName]; nameExists {
		if entry.Votes > (*candidates)[idx].Votes {
			if _, protectedDefault := defaultByURL[normalizeStreamURL((*candidates)[idx].URL)]; !protectedDefault {
				seenURLs[normURL] = struct{}{}
				(*candidates)[idx] = entry
			} else {
				enrichStreamPopularity(&(*candidates)[idx], entry)
			}
		}
		return
	}

	seenURLs[normURL] = struct{}{}
	seenNames[lowerName] = len(*candidates)
	*candidates = append(*candidates, entry)
}

func enrichStreamPopularity(target *Stream, source Stream) {
	if source.Votes > target.Votes {
		target.Votes = source.Votes
	}
	if source.ClickCount > target.ClickCount {
		target.ClickCount = source.ClickCount
	}
}

func enrichStreamMetadata(target *Stream, source Stream) {
	if source.Votes > target.Votes || target.StationUUID == "" {
		enrichStreamPopularity(target, source)
		if source.Bitrate > 0 && target.Bitrate == 0 {
			target.Bitrate = source.Bitrate
		}
		if source.Codec != "" && target.Codec == "" {
			target.Codec = source.Codec
		}
		if source.StationUUID != "" && target.StationUUID == "" {
			target.StationUUID = source.StationUUID
		}
	}
}

func compareStreamsByPopularity(left, right Stream) int {
	if left.Votes != right.Votes {
		return right.Votes - left.Votes
	}
	if left.ClickCount != right.ClickCount {
		return right.ClickCount - left.ClickCount
	}
	return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
}

func ensureUniqueStreamIDs(streams []Stream, defaultByURL map[string]int) {
	assigned := make(map[string]struct{}, len(streams))
	directoryIndices := make([]int, 0, len(streams))

	for idx := range streams {
		if _, isDefault := defaultByURL[normalizeStreamURL(streams[idx].URL)]; isDefault {
			assignUniqueID(streams, idx, assigned)
		}
	}

	for idx := range streams {
		if streams[idx].IsCustom {
			assignUniqueID(streams, idx, assigned)
			continue
		}
		if _, isDefault := defaultByURL[normalizeStreamURL(streams[idx].URL)]; !isDefault {
			directoryIndices = append(directoryIndices, idx)
		}
	}

	slices.SortFunc(directoryIndices, func(leftIdx, rightIdx int) int {
		left := streams[leftIdx]
		right := streams[rightIdx]
		if cmp := strings.Compare(left.StationUUID, right.StationUUID); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(normalizeStreamURL(left.URL), normalizeStreamURL(right.URL)); cmp != 0 {
			return cmp
		}
		return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})

	for _, idx := range directoryIndices {
		assignUniqueID(streams, idx, assigned)
	}
}

func assignUniqueID(streams []Stream, idx int, assigned map[string]struct{}) {
	baseID := streams[idx].ID
	if baseID == "" {
		baseID = slugifyName(streams[idx].Name, fmt.Sprintf("station-%d", idx+1))
	}
	if _, exists := assigned[baseID]; !exists {
		streams[idx].ID = baseID
		assigned[baseID] = struct{}{}
		return
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", baseID, suffix)
		if _, exists := assigned[candidate]; !exists {
			streams[idx].ID = candidate
			assigned[candidate] = struct{}{}
			return
		}
	}
}

func ToStreamItem(stream Stream) types.LofiStreamItem {
	return types.LofiStreamItem{
		ID:          stream.ID,
		Name:        stream.Name,
		Description: stream.Description,
		URL:         stream.URL,
		Votes:       stream.Votes,
		ClickCount:  stream.ClickCount,
		Bitrate:     stream.Bitrate,
		Codec:       stream.Codec,
		StationUUID: stream.StationUUID,
		IsCustom:    stream.IsCustom,
	}
}

func FromStreamItem(item types.LofiStreamItem) Stream {
	return Stream{
		ID:          item.ID,
		Name:        item.Name,
		Description: item.Description,
		URL:         item.URL,
		Votes:       item.Votes,
		ClickCount:  item.ClickCount,
		Bitrate:     item.Bitrate,
		Codec:       item.Codec,
		StationUUID: item.StationUUID,
		IsCustom:    item.IsCustom,
	}
}

func FormatCount(count int) string {
	if count < 0 {
		count = 0
	}
	if count >= 1_000_000 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1_000_000), ".0") + "M"
	}
	if count >= 1_000 {
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1_000), ".0") + "k"
	}
	return strconv.Itoa(count)
}

func FormatStreamSubtitle(item types.LofiStreamItem) string {
	parts := make([]string, 0, 3)
	switch {
	case item.IsCustom:
		parts = append(parts, "★ Custom")
	case item.Votes > 0:
		parts = append(parts, "★ "+FormatCount(item.Votes))
	default:
		parts = append(parts, "Curated")
	}
	if item.Bitrate > 0 {
		parts = append(parts, fmt.Sprintf("%dk", item.Bitrate))
	}
	if desc := strings.TrimSpace(item.Description); desc != "" {
		parts = append(parts, desc)
	}
	return strings.Join(parts, " · ")
}

func MatchStreamExact(streams []Stream, query string) (int, bool) {
	if len(streams) == 0 {
		return -1, false
	}
	trimmed := strings.ToLower(strings.TrimSpace(query))
	if trimmed == "" {
		return 0, true
	}

	for idx, stream := range streams {
		if strings.ToLower(stream.ID) == trimmed || strings.ToLower(stream.Name) == trimmed {
			return idx, true
		}
	}

	return -1, false
}

func MatchStream(streams []Stream, query string) (int, bool) {
	if idx, found := MatchStreamExact(streams, query); found {
		return idx, true
	}
	if len(streams) == 0 {
		return -1, false
	}
	trimmed := strings.ToLower(strings.TrimSpace(query))

	for idx, stream := range streams {
		if strings.Contains(strings.ToLower(stream.ID), trimmed) ||
			strings.Contains(strings.ToLower(stream.Name), trimmed) ||
			strings.Contains(strings.ToLower(stream.Description), trimmed) {
			return idx, true
		}
	}

	return -1, false
}

func ToPlaylistTrack(stream Stream) types.PlaylistTrackObject {
	description := stream.Description
	if description == "" {
		description = "24/7 Lofi Stream"
	}
	return types.PlaylistTrackObject{
		Track: &musicpb.Song{
			VideoId: VideoIDPrefix + stream.ID,
			Title:   stream.Name,
			Artists: []*musicpb.Artist{{Name: description}},
		},
		IsLive:    true,
		DirectURL: stream.URL,
	}
}

func StationIDFromTrack(track types.PlaylistTrackObject) (string, bool) {
	if track.Track == nil || !strings.HasPrefix(track.Track.VideoId, VideoIDPrefix) {
		return "", false
	}
	stationID := strings.TrimSpace(strings.TrimPrefix(track.Track.VideoId, VideoIDPrefix))
	if stationID == "" {
		stationID = strings.TrimSpace(track.Track.Title)
	}
	if stationID == "" {
		return "", false
	}
	return stationID, true
}

func isValidStreamURL(rawURL string) bool {
	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return false
	}
	return (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

func normalizeStreamURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	parsed, err := url.ParseRequestURI(trimmed)
	if err != nil {
		return strings.ToLower(strings.TrimRight(trimmed, "/"))
	}
	cleanPath := strings.TrimRight(parsed.Path, "/")
	base := strings.ToLower(parsed.Host) + cleanPath
	if parsed.RawQuery != "" {
		return base + "?" + parsed.RawQuery
	}
	return base
}

func slugifyName(name, fallback string) string {
	var builder strings.Builder
	lastDash := false
	for _, char := range strings.ToLower(name) {
		isAlnum := (char >= 'a' && char <= 'z') || (char >= '0' && char <= '9')
		if isAlnum {
			builder.WriteRune(char)
			lastDash = false
		} else if !lastDash && builder.Len() > 0 {
			builder.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(builder.String(), "-")
	if slug == "" {
		return fallback
	}
	return slug
}
