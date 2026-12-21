package ui

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
)

type SearchFilter = types.SearchFilter

const (
	SearchFilterAll       = types.SearchFilterAll
	SearchFilterSongs     = types.SearchFilterSongs
	SearchFilterAlbums    = types.SearchFilterAlbums
	SearchFilterArtists   = types.SearchFilterArtists
	SearchFilterPlaylists = types.SearchFilterPlaylists
	SearchFilterPodcasts  = types.SearchFilterPodcasts
)

type searchFilterTab struct {
	Filter SearchFilter
	Label  string
	Key    string
}

var searchFilterTabs = []searchFilterTab{
	{Filter: SearchFilterAll, Label: "All", Key: "1"},
	{Filter: SearchFilterSongs, Label: "Songs", Key: "2"},
	{Filter: SearchFilterAlbums, Label: "Albums", Key: "3"},
	{Filter: SearchFilterArtists, Label: "Artists", Key: "4"},
	{Filter: SearchFilterPlaylists, Label: "Playlists", Key: "5"},
	{Filter: SearchFilterPodcasts, Label: "Podcasts", Key: "6"},
}

type searchCacheKey struct {
	query  string
	filter SearchFilter
}

type searchTabSpan struct {
	filter SearchFilter
	startX int
	endX   int
}

func searchFilterIndex(filter SearchFilter) int {
	for idx, tab := range searchFilterTabs {
		if tab.Filter == filter {
			return idx
		}
	}
	return 0
}

func nextSearchFilter(filter SearchFilter, delta int) SearchFilter {
	total := len(searchFilterTabs)
	idx := (searchFilterIndex(filter) + delta) % total
	if idx < 0 {
		idx += total
	}
	return searchFilterTabs[idx].Filter
}

func searchFilterForDigitKey(key string) (SearchFilter, bool) {
	for _, tab := range searchFilterTabs {
		if tab.Key == key {
			return tab.Filter, true
		}
	}
	return SearchFilterAll, false
}

func searchFilterLabel(filter SearchFilter) string {
	return searchFilterTabs[searchFilterIndex(filter)].Label
}

func computeSearchTabLayout(active SearchFilter, maxWidth int) (spans []searchTabSpan, line string) {
	activeStyle := lipgloss.NewStyle().
		Foreground(fgSelected).
		Background(bgSelected).
		Bold(true).
		Padding(0, 1)
	inactiveStyle := lipgloss.NewStyle().
		Foreground(textSecondary).
		Padding(0, 1)

	renderedTabs := make([]string, len(searchFilterTabs))
	tabWidths := make([]int, len(searchFilterTabs))
	for idx, tab := range searchFilterTabs {
		style := inactiveStyle
		if tab.Filter == active {
			style = activeStyle
		}
		rendered := style.Render(tab.Label)
		renderedTabs[idx] = rendered
		tabWidths[idx] = lipgloss.Width(rendered)
	}

	windowWidth := func(start, end int) int {
		width := 1 // leading space
		if start > 0 {
			width += 2 // "‹ "
		}
		for idx := start; idx <= end; idx++ {
			if idx > start {
				width++ // gap between tabs
			}
			width += tabWidths[idx]
		}
		if end < len(searchFilterTabs)-1 {
			width += 2 // " ›"
		}
		return width
	}

	start := 0
	end := len(searchFilterTabs) - 1
	if maxWidth > 0 && windowWidth(start, end) > maxWidth {
		activeIdx := searchFilterIndex(active)
		start, end = activeIdx, activeIdx
		for {
			expanded := false
			if end < len(searchFilterTabs)-1 && windowWidth(start, end+1) <= maxWidth {
				end++
				expanded = true
			}
			if start > 0 && windowWidth(start-1, end) <= maxWidth {
				start--
				expanded = true
			}
			if !expanded {
				break
			}
		}
	}

	var builder strings.Builder
	builder.WriteByte(' ')
	cursor := 1
	if start > 0 {
		builder.WriteString(dimmerStyle.Render("‹"))
		builder.WriteByte(' ')
		cursor += 2
	}

	spans = make([]searchTabSpan, 0, end-start+1)
	for idx := start; idx <= end; idx++ {
		if idx > start {
			builder.WriteByte(' ')
			cursor++
		}
		rendered := renderedTabs[idx]
		width := tabWidths[idx]
		spans = append(spans, searchTabSpan{
			filter: searchFilterTabs[idx].Filter,
			startX: cursor,
			endX:   cursor + width,
		})
		builder.WriteString(rendered)
		cursor += width
	}

	if end < len(searchFilterTabs)-1 {
		builder.WriteByte(' ')
		builder.WriteString(dimmerStyle.Render("›"))
	}

	line = builder.String()
	if maxWidth > 0 && lipgloss.Width(line) > maxWidth {
		line = lipgloss.NewStyle().MaxWidth(maxWidth).Render(line)
	}
	return spans, line
}

func searchHeaderTabsWidth(model *Model, maxWidth int) (tabsWidth int, badge string) {
	if model.SearchResult.IsFiltered() {
		badge = renderFilterBadge(&model.SearchResult, max(maxWidth/2, 12))
		if badge != "" {
			return max(maxWidth-lipgloss.Width(badge), 12), badge
		}
	}
	return maxWidth, ""
}

func renderSearchFilterHeader(model *Model, maxWidth int) string {
	tabsWidth, badge := searchHeaderTabsWidth(model, maxWidth)
	_, tabs := computeSearchTabLayout(model.SearchFilter, tabsWidth)
	if badge == "" {
		return tabs
	}
	combined := tabs + badge
	if maxWidth > 0 && lipgloss.Width(combined) > maxWidth {
		return lipgloss.NewStyle().MaxWidth(maxWidth).Render(combined)
	}
	return combined
}

func hitTestSearchFilterTab(model *Model, mouseX, mouseY int) (SearchFilter, bool) {
	if model.MainViewMode != SearchResultMode {
		return SearchFilterAll, false
	}
	dims := CalculateLayoutDimensions(model)
	tabRow := 1 + lipgloss.Height(renderSearchBar(model, dims.MainWidth))
	if mouseY != tabRow {
		return SearchFilterAll, false
	}
	// sideBarView occupies SidebarWidth+2 cols; mainView left border is at SidebarWidth+2.
	mainInnerStartX := dims.SidebarWidth + 3
	relX := mouseX - mainInnerStartX
	if relX < 0 {
		return SearchFilterAll, false
	}
	tabsWidth, _ := searchHeaderTabsWidth(model, dims.MainWidth)
	spans, _ := computeSearchTabLayout(model.SearchFilter, tabsWidth)
	for _, span := range spans {
		if relX >= span.startX && relX < span.endX {
			return span.filter, true
		}
	}
	return SearchFilterAll, false
}

func renderEmptySearchResults(query string, filter SearchFilter, width, height int) string {
	noun := "results"
	if filter != SearchFilterAll {
		noun = strings.ToLower(searchFilterLabel(filter))
	}
	message := fmt.Sprintf("No %s found for %q", noun, query)
	return lipgloss.NewStyle().
		Padding(1, 2).
		Width(max(width-4, 10)).
		Height(max(height-6, 4)).
		Align(lipgloss.Center, lipgloss.Center).
		Foreground(textSecondary).
		Render(message)
}

func convertSearchResponseItems(searchResults *musicpb.GetSearchResultsResponse) []list.Item {
	var items []list.Item
	if searchResults == nil {
		return items
	}
	for _, s := range searchResults.Songs {
		items = append(items, types.SearchResultSongItem{SearchResultSong: s})
	}
	for _, a := range searchResults.Artists {
		items = append(items, types.SearchResultArtistItem{SearchResultArtist: a})
	}
	for _, p := range searchResults.Playlists {
		items = append(items, types.SearchResultPlaylistItem{SearchResultPlaylist: p})
	}
	for _, al := range searchResults.Albums {
		items = append(items, types.SearchResultAlbumItem{SearchResultAlbum: al})
	}
	for _, pod := range searchResults.Podcasts {
		items = append(items, types.SearchResultPodcastItem{SearchResultPodcast: pod})
	}
	for _, ep := range searchResults.Episodes {
		items = append(items, types.SearchResultEpisodeItem{SearchResultEpisode: ep})
	}
	return items
}

func (m *Model) focusSearchResults() {
	m.IsSearchLoading = false
	m.Search.Blur()
	m.FocusedOn = MainView
	updateDelegate(m)
}

func (m Model) executeSearch(rawQuery string, filter SearchFilter) (Model, tea.Cmd) {
	query := strings.TrimSpace(rawQuery)
	if query == "" {
		return m, nil
	}

	m.SearchResult.ResetFilter()
	m.cancelLyrics()
	m.cancelNavigation()
	m.clearNavHistory()
	m.IsOnPagination = false
	m.PaginationInfo = nil

	wasSearchLoading := m.MainViewMode == SearchResultMode && m.IsSearchLoading
	prevQuery := m.SearchQuery
	prevResultQuery := m.searchResultQuery
	prevResultFilter := m.searchResultFilter
	effectiveResultQuery := prevResultQuery
	if effectiveResultQuery == "" && !wasSearchLoading {
		effectiveResultQuery = prevQuery
	}
	if query != prevQuery {
		m.searchCache = nil
	}

	m.SearchQuery = query
	m.SearchFilter = filter
	m.MainViewMode = SearchResultMode

	// Fast-path 1: cached result for this query + filter.
	if cached, ok := m.searchCache[searchCacheKey{query: query, filter: filter}]; ok {
		m = m.getSearchResultModel(&types.SearchResponse{Items: slices.Clone(cached)})
		m.searchResultQuery = query
		m.searchResultFilter = filter
		m.focusSearchResults()
		return m, nil
	}

	// Fast-path 2: pre-populated SearchResult without cache (e.g., tests).
	if query == effectiveResultQuery && filter == prevResultFilter && len(m.SearchResult.Items()) > 0 {
		m.searchResultQuery = query
		m.focusSearchResults()
		return m, nil
	}

	m.Search.Blur()
	m.FocusedOn = MainView
	updateDelegate(&m)
	m.IsSearchLoading = true
	m.pendingSearchFilter = filter
	gen := m.navigationGen
	ctx, cancel := context.WithCancel(context.Background())
	m.navigationCancel = cancel
	ytClient := m.YtMusicClient

	searchingCmd := func() tea.Msg {
		defer cancel()
		if ctx.Err() != nil {
			return nil
		}
		searchResults, err := ytClient.GetSearchResults(ctx, &musicpb.GetSearchResultsRequest{
			Query:  query,
			Filter: string(filter),
		})
		if ctx.Err() != nil {
			return nil
		}
		if err != nil {
			slog.Error(err.Error())
			return types.SearchResultMsg{
				Result:     nil,
				Err:        err,
				Generation: gen,
				Query:      query,
				Filter:     filter,
			}
		}
		return types.SearchResultMsg{
			Result:     &types.SearchResponse{Items: convertSearchResponseItems(searchResults)},
			Err:        nil,
			Generation: gen,
			Query:      query,
			Filter:     filter,
		}
	}
	return m, searchingCmd
}

func (m Model) cycleSearchBarFilter() Model {
	m.SearchFilter = nextSearchFilter(m.SearchFilter, 1)
	return m
}

func (m Model) selectSearchFilter(target SearchFilter) (Model, tea.Cmd) {
	hasQuery := strings.TrimSpace(m.SearchQuery) != ""
	if !hasQuery {
		m.SearchFilter = target
		return m, nil
	}
	if m.IsSearchLoading && m.MainViewMode == SearchResultMode {
		if target == m.pendingSearchFilter {
			m.SearchFilter = target
			return m, nil
		}
		return m.executeSearch(m.SearchQuery, target)
	}
	if m.SearchFilter == m.searchResultFilter && m.searchResultFilter == target && (m.searchResultQuery == "" || m.searchResultQuery == m.SearchQuery) {
		return m, nil
	}
	return m.executeSearch(m.SearchQuery, target)
}
