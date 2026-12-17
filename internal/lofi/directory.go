package lofi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	radioBrowserUserAgent = "yt-tracks/1.0"
	radioBrowserTagLimit  = 40
	minDirectoryBitrate   = 64
	minDirectoryVotes     = 20
	minDirectoryClicks    = 5
	maxStationNameRunes   = 80
)

var (
	radioBrowserMirrors = []string{
		"https://de1.api.radio-browser.info",
		"https://de2.api.radio-browser.info",
		"https://fi1.api.radio-browser.info",
	}
	radioBrowserTags = []string{"lofi", "lo-fi", "chillhop"}
	excludedTags     = map[string]struct{}{
		"news":        {},
		"talk":        {},
		"politics":    {},
		"sports":      {},
		"religion":    {},
		"comedy":      {},
		"speech":      {},
		"information": {},
	}
	defaultDirectoryClient = &http.Client{Timeout: 30 * time.Second}
	defaultClickClient     = &http.Client{Timeout: 10 * time.Second}
)

type rawDirectoryStation struct {
	StationUUID string `json:"stationuuid"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	URLResolved string `json:"url_resolved"`
	Tags        string `json:"tags"`
	Codec       string `json:"codec"`
	Bitrate     int    `json:"bitrate"`
	Votes       int    `json:"votes"`
	ClickCount  int    `json:"clickcount"`
	LastCheckOK int    `json:"lastcheckok"`
	HLS         int    `json:"hls"`
}

func FetchDirectory(ctx context.Context) ([]Stream, error) {
	return fetchDirectoryFromMirrors(ctx, defaultDirectoryClient, radioBrowserMirrors)
}

func ReportStationClick(ctx context.Context, stationUUID string) {
	reportStationClickToMirrors(ctx, defaultClickClient, radioBrowserMirrors, stationUUID)
}

func fetchDirectoryFromMirrors(ctx context.Context, client *http.Client, mirrors []string) ([]Stream, error) {
	var lastErr error
	for idx, mirror := range mirrors {
		if ctx.Err() != nil {
			lastErr = ctx.Err()
			break
		}
		mirrorCtx, cancel := mirrorAttemptContext(ctx, len(mirrors)-idx)
		stations, err := fetchMirrorStations(mirrorCtx, client, mirror)
		cancel()
		if err == nil {
			return stations, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		return nil, fmt.Errorf("no radio browser mirrors configured")
	}
	return nil, lastErr
}

func mirrorAttemptContext(ctx context.Context, remainingMirrors int) (context.Context, context.CancelFunc) {
	if remainingMirrors <= 1 {
		return ctx, func() {}
	}
	deadline, hasDeadline := ctx.Deadline()
	if !hasDeadline {
		return ctx, func() {}
	}
	remaining := time.Until(deadline)
	if remaining <= 0 {
		return ctx, func() {}
	}
	budget := remaining / time.Duration(remainingMirrors)
	if budget <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, budget)
}

func fetchMirrorStations(ctx context.Context, client *http.Client, mirror string) ([]Stream, error) {
	type tagFetchResult struct {
		stations []rawDirectoryStation
		err      error
	}

	results := make([]tagFetchResult, len(radioBrowserTags))
	var waitGroup sync.WaitGroup
	for idx, tag := range radioBrowserTags {
		waitGroup.Go(func() {
			rawStations, err := fetchTagStations(ctx, client, mirror, tag)
			results[idx] = tagFetchResult{stations: rawStations, err: err}
		})
	}
	waitGroup.Wait()

	collected := make([]Stream, 0, radioBrowserTagLimit*len(radioBrowserTags))
	var lastErr error
	anySucceeded := false

	for _, res := range results {
		if res.err != nil {
			lastErr = res.err
			continue
		}
		anySucceeded = true
		for _, raw := range res.stations {
			if parsed, ok := parseDirectoryStation(raw); ok {
				collected = append(collected, parsed)
			}
		}
	}

	if !anySucceeded {
		return nil, lastErr
	}

	return dedupeAndSortDirectoryStreams(collected), nil
}

func fetchTagStations(ctx context.Context, client *http.Client, mirror, tag string) ([]rawDirectoryStation, error) {
	endpoint := fmt.Sprintf(
		"%s/json/stations/bytag/%s?order=votes&reverse=true&limit=%d&hidebroken=true",
		strings.TrimRight(mirror, "/"),
		url.PathEscape(tag),
		radioBrowserTagLimit,
	)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", radioBrowserUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("radio browser returned status %d", resp.StatusCode)
	}

	var stations []rawDirectoryStation
	if err := json.NewDecoder(resp.Body).Decode(&stations); err != nil {
		return nil, err
	}
	return stations, nil
}

func parseDirectoryStation(raw rawDirectoryStation) (Stream, bool) {
	if raw.LastCheckOK != 1 || raw.HLS != 0 {
		return Stream{}, false
	}
	if raw.Bitrate > 0 && raw.Bitrate < minDirectoryBitrate {
		return Stream{}, false
	}
	if raw.Votes < minDirectoryVotes && raw.ClickCount < minDirectoryClicks {
		return Stream{}, false
	}

	streamURL := strings.TrimSpace(raw.URLResolved)
	if streamURL == "" {
		streamURL = strings.TrimSpace(raw.URL)
	}
	if !isValidStreamURL(streamURL) {
		return Stream{}, false
	}

	name := strings.Join(strings.Fields(raw.Name), " ")
	if name == "" || len([]rune(name)) > maxStationNameRunes {
		return Stream{}, false
	}

	tags := parseStationTags(raw.Tags)
	for _, tag := range tags {
		if _, blocked := excludedTags[tag]; blocked {
			return Stream{}, false
		}
	}

	description := formatTagSummary(tags)
	fallbackID := "station"
	if len(raw.StationUUID) >= 8 {
		fallbackID = "station-" + strings.ToLower(raw.StationUUID[:8])
	}

	return Stream{
		ID:          slugifyName(name, fallbackID),
		Name:        name,
		Description: description,
		URL:         streamURL,
		Votes:       raw.Votes,
		ClickCount:  raw.ClickCount,
		Bitrate:     raw.Bitrate,
		Codec:       strings.TrimSpace(raw.Codec),
		StationUUID: strings.TrimSpace(raw.StationUUID),
	}, true
}

func parseStationTags(rawTags string) []string {
	parts := strings.Split(rawTags, ",")
	tags := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		clean := strings.ToLower(strings.TrimSpace(part))
		if clean == "" {
			continue
		}
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = struct{}{}
		tags = append(tags, clean)
	}
	return tags
}

func formatTagSummary(tags []string) string {
	if len(tags) == 0 {
		return "Lofi radio"
	}
	limit := min(len(tags), 3)
	return strings.Join(tags[:limit], ", ")
}

func dedupeAndSortDirectoryStreams(streams []Stream) []Stream {
	seenURLs := make(map[string]struct{}, len(streams))
	byName := make(map[string]int, len(streams))
	unique := make([]Stream, 0, len(streams))

	for _, entry := range streams {
		normURL := normalizeStreamURL(entry.URL)
		if _, exists := seenURLs[normURL]; exists {
			continue
		}
		lowerName := strings.ToLower(entry.Name)
		if idx, exists := byName[lowerName]; exists {
			if entry.Votes > unique[idx].Votes {
				seenURLs[normURL] = struct{}{}
				unique[idx] = entry
			}
			continue
		}
		seenURLs[normURL] = struct{}{}
		byName[lowerName] = len(unique)
		unique = append(unique, entry)
	}

	slices.SortFunc(unique, compareStreamsByPopularity)
	return unique
}

func reportStationClickToMirrors(ctx context.Context, client *http.Client, mirrors []string, stationUUID string) {
	trimmedUUID := strings.TrimSpace(stationUUID)
	if trimmedUUID == "" || client == nil {
		return
	}
	for _, mirror := range mirrors {
		endpoint := fmt.Sprintf("%s/json/url/%s", strings.TrimRight(mirror, "/"), url.PathEscape(trimmedUUID))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", radioBrowserUserAgent)
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return
		}
	}
}
