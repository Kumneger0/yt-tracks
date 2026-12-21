package ui

import (
	"slices"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kumneger0/yt-tracks/internal/types"
)

const maxNavHistory = 25

type navEntry struct {
	mainViewMode     MainViewMode
	normalViewKind   NormalViewKind
	homePageViewMode HomePageViewMode
	breadcrumbs      []types.Breadcrumb
	listTitle        string
	items            []list.Item
	selectedIndex    int
	filterQuery      string
	filterApplied    bool
	paginationInfo   *types.PaginationInfo
	homePageNotice   string
	searchQuery      string
	searchFilter     SearchFilter
}

func clonePaginationInfo(info *types.PaginationInfo) *types.PaginationInfo {
	if info == nil {
		return nil
	}
	copied := *info
	return &copied
}

func (m *Model) clearNavHistory() {
	m.navHistory = nil
}

func (m *Model) canNavigateBack() bool {
	return len(m.navHistory) > 0 || (m.MainViewMode == HomePageMode && m.HomePageViewMode == HomePageContentView && m.HomePageData != nil)
}

func (m *Model) currentMainList() *list.Model {
	switch m.MainViewMode {
	case HomePageMode:
		return &m.HomePageList
	case SearchResultMode:
		return &m.SearchResult
	case NormalMode:
		return &m.SelectedPlayListItems
	default:
		return nil
	}
}

func (m *Model) pushNavHistory() {
	if m.IsSearchLoading || m.MainViewMode == LyricsMode {
		return
	}
	sourceList := m.currentMainList()
	if sourceList == nil {
		return
	}
	isFiltered := sourceList.IsFiltered()
	filterQuery := ""
	if isFiltered {
		filterQuery = sourceList.FilterValue()
	}
	navSearchQuery := m.searchResultQuery
	if navSearchQuery == "" {
		navSearchQuery = m.SearchQuery
	}
	entry := navEntry{
		mainViewMode:     m.MainViewMode,
		normalViewKind:   m.NormalViewKind,
		homePageViewMode: m.HomePageViewMode,
		breadcrumbs:      slices.Clone(m.BreadcrumbItems),
		listTitle:        sourceList.Title,
		items:            slices.Clone(sourceList.Items()),
		selectedIndex:    sourceList.Index(),
		filterQuery:      filterQuery,
		filterApplied:    isFiltered,
		paginationInfo:   clonePaginationInfo(m.PaginationInfo),
		homePageNotice:   m.HomePageNotice,
		searchQuery:      navSearchQuery,
		searchFilter:     m.searchResultFilter,
	}
	m.navHistory = append(m.navHistory, entry)
	if len(m.navHistory) > maxNavHistory {
		m.navHistory = m.navHistory[len(m.navHistory)-maxNavHistory:]
	}
}

func (m *Model) restoreNavEntry(entry navEntry) {
	m.cancelNavigation()
	m.cancelLyrics()
	m.IsSearchLoading = false
	m.IsOnPagination = false
	m.MainViewMode = entry.mainViewMode
	m.NormalViewKind = entry.normalViewKind
	m.HomePageViewMode = entry.homePageViewMode
	m.BreadcrumbItems = slices.Clone(entry.breadcrumbs)
	m.PaginationInfo = clonePaginationInfo(entry.paginationInfo)
	m.HomePageNotice = entry.homePageNotice
	m.FocusedOn = MainView

	dims := CalculateLayoutDimensions(m)
	rebuilt := list.New(slices.Clone(entry.items), CustomDelegate{Model: m}, dims.MainWidth, dims.ContentHeight-4)
	rebuilt.SetShowTitle(false)
	removeListDefaults(&rebuilt)
	rebuilt.Title = entry.listTitle
	if entry.filterApplied && entry.filterQuery != "" {
		rebuilt.SetFilterText(entry.filterQuery)
	}
	if visible := len(rebuilt.VisibleItems()); visible > 0 {
		clampedIdx := min(max(entry.selectedIndex, 0), visible-1)
		rebuilt.Select(clampedIdx)
	}

	switch entry.mainViewMode {
	case HomePageMode:
		m.HomePageList = rebuilt
	case SearchResultMode:
		m.SearchResult = rebuilt
		m.SearchQuery = entry.searchQuery
		m.searchResultQuery = entry.searchQuery
		m.SearchFilter = entry.searchFilter
		m.searchResultFilter = entry.searchFilter
	default:
		m.SelectedPlayListItems = rebuilt
	}
	updateDelegate(m)
}

func (m *Model) navigateBack() (Model, tea.Cmd) {
	if len(m.navHistory) > 0 {
		lastIdx := len(m.navHistory) - 1
		entry := m.navHistory[lastIdx]
		m.navHistory = m.navHistory[:lastIdx]
		m.restoreNavEntry(entry)
		return *m, nil
	}
	if m.MainViewMode == HomePageMode && m.HomePageViewMode == HomePageContentView && m.HomePageData != nil {
		m.cancelNavigation()
		items := make([]list.Item, 0, len(m.HomePageData.Sections))
		for idx, section := range m.HomePageData.Sections {
			items = append(items, types.HomePageSectionItem{
				SectionTitle: section.Title,
				Index:        idx,
			})
		}
		dims := CalculateLayoutDimensions(m)
		m.HomePageList = list.New(items, CustomDelegate{Model: m}, dims.MainWidth, dims.ContentHeight-4)
		m.HomePageList.SetShowTitle(false)
		removeListDefaults(&m.HomePageList)
		m.HomePageList.Title = TitleHome
		m.HomePageViewMode = HomePageSectionView
		if len(m.BreadcrumbItems) > 1 {
			m.BreadcrumbItems = slices.Clone(m.BreadcrumbItems[:1])
		}
		updateDelegate(m)
		return *m, nil
	}
	return *m, nil
}
