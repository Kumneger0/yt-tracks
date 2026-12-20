package ui

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/kumneger0/yt-tracks/internal/types"
)

type CustomDelegate struct {
	list.DefaultDelegate
	*Model
}

func (d CustomDelegate) Height() int {
	return 1
}

func (d CustomDelegate) Spacing() int {
	return 0
}

func (d CustomDelegate) Update(msg tea.Msg, m *list.Model) tea.Cmd {
	return nil
}

func (d CustomDelegate) Render(writer io.Writer, listModel list.Model, index int, item list.Item) {
	isSelected := isItemSelected(d, listModel, index)
	var selectedTrack *SelectedTrack
	if d.Model != nil {
		selectedTrack = d.Model.SelectedTrack
	}
	icon, title, subtitle := extractItemDisplayInfo(item, selectedTrack)
	rendered := formatRenderedItemLine(icon, title, subtitle, listModel.Width(), isSelected)
	fmt.Fprint(writer, rendered)
}

func isItemSelected(d CustomDelegate, listModel list.Model, index int) bool {
	if d.Model == nil || listModel.SettingFilter() {
		return false
	}
	title := listModel.Title
	switch d.Model.FocusedOn {
	case SideView:
		if strings.EqualFold(title, "yt-tracks") {
			return listModel.Index() == index
		}
	case MainView:
		if !strings.EqualFold(title, "Related") && !strings.EqualFold(title, "Queue") && !strings.EqualFold(title, "yt-tracks") {
			return listModel.Index() == index
		}
	case QueueList:
		if strings.EqualFold(title, "Related") || strings.EqualFold(title, "Queue") {
			return listModel.Index() == index
		}
	}
	return false
}

const (
	defaultPlaylistSubtitle = "Playlist"
	contentTypeSong         = "song"
	contentTypeAlbum        = "album"
	contentTypeVideo        = "video"
)

//nolint:gocyclo // i think this is fine for now, as it is just a renderer function
func extractItemDisplayInfo(item list.Item, selectedTrack *SelectedTrack) (icon, title, subtitle string) {
	switch item := item.(type) {
	case types.SongItem:
		icon = SongIcon
		if item.Song != nil {
			title = item.Title
			subtitle = formatArtistNames(item.Artists)
		}
	case types.SearchResultSongItem:
		icon = SongIcon
		if item.SearchResultSong != nil {
			title = item.Title
			subtitle = formatArtistNames(item.Artists)
		}
	case types.SearchResultArtistItem:
		icon = ArtistIcon
		if item.SearchResultArtist != nil {
			title = item.Name
			if item.Subscribers != "" {
				subtitle = fmt.Sprintf("%s — %s subscribers", item.Name, item.Subscribers)
			} else {
				subtitle = "Artist"
			}
		}
	case types.SearchResultPlaylistItem:
		icon = PlaylistIcon
		if item.SearchResultPlaylist != nil {
			title = item.Title
			if item.Author != "" {
				subtitle = item.Author
			} else {
				subtitle = defaultPlaylistSubtitle
			}
		}
	case types.SearchResultAlbumItem:
		icon = AlbumIcon
		if item.SearchResultAlbum != nil {
			title = item.Title
			subtitle = fmt.Sprintf("%s • %s", item.Type, item.Year)
		}
	case types.SearchResultPodcastItem:
		icon = PodcastIcon
		if item.SearchResultPodcast != nil {
			title = item.Title
			if item.Author != "" {
				subtitle = fmt.Sprintf("%s — podcast", item.Author)
			} else {
				subtitle = "Podcast Show"
			}
		}
	case types.SearchResultEpisodeItem:
		icon = EpisodeIcon
		if item.SearchResultEpisode != nil {
			title = item.Title
			switch {
			case item.PodcastName != "" && item.Date != "":
				subtitle = fmt.Sprintf("%s • %s", item.PodcastName, item.Date)
			case item.PodcastName != "":
				subtitle = item.PodcastName
			default:
				subtitle = "Podcast Episode"
			}
		}
	case types.AlbumItem:
		icon = AlbumIcon
		if item.Album != nil {
			title = item.Title
			subtitle = fmt.Sprintf("%s • %s", item.Type, item.Year)
		}
	case types.PlaylistItem:
		icon = PlaylistIcon
		if item.Playlist != nil {
			title = item.Title
			if item.Author != "" {
				subtitle = item.Author
			} else {
				subtitle = defaultPlaylistSubtitle
			}
		}
	case types.FollowedArtistItem:
		icon = ArtistIcon
		if item.FollowedArtist != nil {
			title = item.Name
			if item.Subscribers != "" {
				subtitle = item.Subscribers
			} else {
				subtitle = "Artist"
			}
		}
	case types.LibraryChannelItem:
		icon = ArtistIcon
		if item.LibraryChannel != nil {
			title = item.Name
			subtitle = "Channel"
		}
	case types.PodcastItem:
		icon = PodcastIcon
		if item.Podcast != nil {
			title = item.Title
			subtitle = item.Author
		}
	case types.SongRelatedContentItem:
		if item.SongRelatedContent != nil {
			switch {
			case item.VideoId != "" || item.ContentType == contentTypeSong || item.ContentType == contentTypeVideo:
				icon = SongIcon
			case item.ContentType == "artist" || strings.HasPrefix(item.BrowseId, "UC") || item.Subscribers != "":
				icon = ArtistIcon
			case item.ContentType == contentTypeAlbum || strings.HasPrefix(item.BrowseId, "MPRE"):
				icon = AlbumIcon
			default:
				icon = PlaylistIcon
			}
			title = item.Title
			subtitle = item.Description
		}
	case types.PlaylistTrackObject:
		icon = SongIcon
		if item.IsLive {
			icon = LofiIcon
		}
		if item.Track != nil {
			title = item.Track.Title
			if selectedTrack != nil && selectedTrack.Track != nil &&
				item.Track.VideoId == selectedTrack.Track.VideoId {
				title += " (current)"
			}
			subtitle = formatArtistNames(item.Track.Artists)
		}
	case types.LofiStreamItem:
		icon = LofiIcon
		title = item.Name
		subtitle = lofi.FormatStreamSubtitle(item)
		if selectedTrack != nil && selectedTrack.Track != nil &&
			selectedTrack.Track.VideoId == lofi.VideoIDPrefix+item.ID {
			title += " (live)"
		}
	case types.SidebarItem:
		icon = item.Icon
		title = item.Name
	case types.HomePageContentItem:
		switch {
		case item.VideoID != "" || item.ContentType == contentTypeSong || item.ContentType == contentTypeVideo:
			icon = SongIcon
		case item.ContentType == contentTypeAlbum || strings.HasPrefix(item.BrowseID, "MPRE"):
			icon = AlbumIcon
		default:
			icon = PlaylistIcon
		}
		title = item.ItemTitle
		if len(item.Artists) > 0 {
			subtitle = formatArtistNames(item.Artists)
		} else {
			subtitle = item.Description
		}
	case types.HomePageSectionItem:
		icon = SectionIcon
		title = item.SectionTitle
	case types.UserSavedTracksListItem:
		title = item.FilterValue()
		icon = LikedIcon
	}
	return icon, title, subtitle
}

func formatArtistNames(artists []*musicpb.Artist) string {
	if len(artists) == 0 {
		return ""
	}
	names := make([]string, 0, len(artists))
	for _, a := range artists {
		if a != nil && a.Name != "" {
			names = append(names, a.Name)
		}
	}
	return strings.Join(names, ", ")
}

func formatRenderedItemLine(icon, title, subtitle string, availableWidth int, isSelected bool) string {
	if availableWidth <= 0 {
		availableWidth = 40
	}

	prefix := fmt.Sprintf(" %s %s", icon, title)
	prefixWidth := lipgloss.Width(prefix)

	if subtitle != "" && availableWidth >= prefixWidth+8 {
		sep := " · "
		sepWidth := lipgloss.Width(sep)
		maxSubWidth := availableWidth - prefixWidth - sepWidth - 1
		if maxSubWidth > 3 {
			sub := truncateText(subtitle, maxSubWidth)
			if isSelected {
				return selectedStyle.Render(prefix) +
					selectedStyle.Foreground(lipgloss.Color("#D4D4D8")).Render(sep+sub+" ")
			}
			return normalStyle.Render(prefix) +
				dimStyle.Render(sep+sub+" ")
		}
	}

	if prefixWidth > availableWidth-1 {
		iconWidth := lipgloss.Width(fmt.Sprintf(" %s ", icon))
		maxTitleWidth := availableWidth - iconWidth - 1
		if maxTitleWidth > 3 {
			title = truncateText(title, maxTitleWidth)
			prefix = fmt.Sprintf(" %s %s", icon, title)
		}
	}
	str := prefix + " "
	if isSelected {
		return selectedStyle.Render(str)
	}
	return normalStyle.Render(str)
}

func truncateText(text string, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(text) <= maxW {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 && lipgloss.Width(string(runes)+"…") > maxW {
		runes = runes[:len(runes)-1]
	}
	if len(runes) == 0 {
		return ""
	}
	return string(runes) + "…"
}

func renderSearchBar(model *Model, width int) string {
	if width < 20 {
		width = 20
	}
	var chip string
	chipGap := 0
	if model.SearchFilter != SearchFilterAll {
		chip = lipgloss.NewStyle().Foreground(accentColor).Bold(true).Render("[" + searchFilterLabel(model.SearchFilter) + "]")
		chipGap = lipgloss.Width(chip) + 2
	}
	inputWidth := max(width-6-chipGap, 6)
	model.Search.Width = inputWidth

	box := lipgloss.NewStyle().
		Width(width).
		Padding(0, 1).
		Margin(0).
		BorderBottom(true).
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(borderNormal).
		Foreground(textPrimary)

	var content string
	if model.Search.Value() == "" && !model.Search.Focused() {
		content = dimmerStyle.Render("🔍 Search tracks, artists, playlists...")
	} else {
		content = strings.TrimRight(model.Search.View(), "\n")
	}
	if chip != "" {
		innerWidth := max(width-2, 10)
		leftMax := max(innerWidth-lipgloss.Width(chip)-1, 4)
		left := lipgloss.NewStyle().MaxWidth(leftMax).Render(content)
		gap := max(innerWidth-lipgloss.Width(left)-lipgloss.Width(chip), 1)
		content = left + strings.Repeat(" ", gap) + chip
	}
	return strings.TrimRight(box.Render(content), "\n")
}

func renderNowPlaying(model *Model, currentPosition, totalDuration time.Duration) string {
	selectedTrack := model.SelectedTrack
	if selectedTrack == nil || selectedTrack.Track == nil {
		return ""
	}
	var artistNames []string
	var artists = selectedTrack.Track.Artists
	for _, artist := range artists {
		artistNames = append(artistNames, artist.Name)
	}
	artistName := strings.Join(artistNames, ", ")
	trackName := selectedTrack.Track.Title

	var likedIndicator string
	if selectedTrack.isLiked {
		likedIndicator = " " + LikedIcon
	} else {
		likedIndicator = " " + UnlikedIcon
	}

	barWidth := model.Width
	var progressFloat float64
	if totalDuration == 0 {
		progressFloat = 1.0
	} else {
		progressFloat = float64(currentPosition.Abs()) / float64(totalDuration.Abs()) * float64(barWidth)
	}
	progress := max(min(int(math.Max(progressFloat, 1)), barWidth), 0)

	filled := lipgloss.NewStyle().Foreground(progressFilled).Render(strings.Repeat("━", progress))
	empty := lipgloss.NewStyle().Foreground(progressEmpty).Render(strings.Repeat("─", max(barWidth-progress, 0)))

	playIcon := PauseIcon
	if model.IsPlaying() {
		playIcon = PlayIcon
	}

	trackInfo := lipgloss.NewStyle().Foreground(textPrimary).Bold(true).Render(
		fmt.Sprintf("%s %s", playIcon, trackName),
	)
	artistInfo := dimStyle.Render(fmt.Sprintf(" — %s", artistName))
	volumeInfo := dimStyle.Render("  " + formatVolumeIndicator(model.currentVolume(), model.IsMuted))
	var modeInfo string
	if indicator := formatPlaybackModeIndicator(model.ShuffleEnabled, model.RepeatMode); indicator != "" {
		modeInfo = lipgloss.NewStyle().Foreground(accentColor).Render("  " + indicator)
	}
	volumeInfo += modeInfo
	var metaLine string
	if selectedTrack.IsLive {
		filled := lipgloss.NewStyle().Foreground(progressFilled).Render(strings.Repeat("━", max(barWidth, 0)))
		liveBadge := lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171")).Bold(true).Render("  ● LIVE")
		elapsedInfo := dimStyle.Render("  " + formatTime(currentPosition))
		metaLine = fmt.Sprintf("%s%s%s%s%s", trackInfo, artistInfo, liveBadge, elapsedInfo, volumeInfo)
		if model.Width > 0 && model.Height > 0 {
			dims := CalculateLayoutDimensions(&Model{Width: model.Width, Height: model.Height})
			metaLine = lipgloss.NewStyle().MaxWidth(dims.MainWidth + (dims.SidebarWidth*2 + 4)).Render(metaLine)
		}
		return fmt.Sprintf("%s\n%s\n", metaLine, filled)
	}

	showHours := currentPosition >= time.Hour || totalDuration >= time.Hour
	timeInfo := dimStyle.Render(fmt.Sprintf(
		"  %s / %s",
		formatTimeWithHours(currentPosition, showHours),
		formatTimeWithHours(totalDuration, showHours),
	))
	var viewInfo string
	if formattedViews := formatViewCount(selectedTrack.viewCount); formattedViews != "" {
		viewLabel := "views"
		if selectedTrack.viewCount == 1 {
			viewLabel = "view"
		}
		viewInfo = dimStyle.Render(fmt.Sprintf("  · %s %s", formattedViews, viewLabel))
	}
	likeInfo := lipgloss.NewStyle().Foreground(lipgloss.Color("#F87171")).Render(likedIndicator)

	metaLine = fmt.Sprintf("%s%s%s%s%s%s", trackInfo, artistInfo, timeInfo, viewInfo, likeInfo, volumeInfo)
	if model.Width > 0 && model.Height > 0 {
		dims := CalculateLayoutDimensions(&Model{Width: model.Width, Height: model.Height})
		metaLine = lipgloss.NewStyle().MaxWidth(dims.MainWidth + (dims.SidebarWidth*2 + 4)).Render(metaLine)
	}
	return fmt.Sprintf("%s\n%s%s\n", metaLine, filled, empty)
}

func formatPlaybackModeIndicator(shuffle bool, repeat RepeatMode) string {
	var parts []string
	if shuffle {
		parts = append(parts, "🔀")
	}
	switch repeat {
	case RepeatAll:
		parts = append(parts, "🔁")
	case RepeatOne:
		parts = append(parts, "🔂")
	case RepeatOff:
	}
	return strings.Join(parts, " ")
}

func formatVolumeIndicator(volume int, muted bool) string {
	if muted {
		return "🔇 Muted"
	}
	switch {
	case volume <= 0:
		return "🔇 0%"
	case volume <= 33:
		return fmt.Sprintf("🔈 %d%%", volume)
	case volume <= 66:
		return fmt.Sprintf("🔉 %d%%", volume)
	default:
		return fmt.Sprintf("🔊 %d%%", volume)
	}
}

func formatViewCount(count int64) string {
	if count <= 0 {
		return ""
	}
	switch {
	case count >= 1_000_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1_000_000_000), ".0") + "B"
	case count >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1_000_000), ".0") + "M"
	case count >= 1_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(count)/1_000), ".0") + "K"
	default:
		return strconv.FormatInt(count, 10)
	}
}

func joinPartsToWidth(parts []string, sep string, maxWidth int) string {
	if len(parts) == 0 {
		return ""
	}
	if maxWidth <= 0 {
		return strings.Join(parts, sep)
	}
	var kept []string
	used := 0
	sepWidth := lipgloss.Width(sep)
	for _, part := range parts {
		partWidth := lipgloss.Width(part)
		needed := partWidth
		if len(kept) > 0 {
			needed += sepWidth
		}
		if used+needed > maxWidth {
			break
		}
		kept = append(kept, part)
		used += needed
	}
	if len(kept) == 0 {
		return lipgloss.NewStyle().MaxWidth(maxWidth).Render(parts[0])
	}
	return strings.Join(kept, sep)
}

func renderPlayerControls(model *Model) string {
	key := lipgloss.NewStyle().Foreground(accentColor).Bold(true)
	sep := dimmerStyle.Render(" │ ")
	label := lipgloss.NewStyle().Foreground(textSecondary)

	playPauseLabel := "play"
	if model.IsPlaying() {
		playPauseLabel = "pause"
	}

	var parts []string
	hasTrack := model.isCurrentFocusTrack()

	hint := func(keys, text string) string {
		return key.Render(keys) + " " + label.Render(text)
	}
	appendFilterAndTrackHints := func() {
		parts = append(parts, hint("/", "filter"))
		if model.isActiveListFiltered() {
			parts = append(parts, hint("esc", "clear filter"))
		}
		parts = append(parts, hint("space", playPauseLabel))
		if hasTrack {
			parts = append(parts, hint("ctrl+p", "playlist"))
		}
	}

	switch {
	case model.isFilteringActiveList():
		parts = append(parts,
			hint("enter/↑/↓", "apply"),
			hint("esc", "cancel"),
		)
	case model.FocusedOn == SideView:
		parts = append(parts,
			hint("enter", "select"),
			hint("space", playPauseLabel),
			hint("ctrl+t", "new playlist"),
			hint("tab", "main"),
			hint("ctrl+k", "search"),
			hint("?", "help"),
			hint("q", "quit"),
		)
	case model.FocusedOn == MainView:
		if model.MainViewMode == LyricsMode {
			parts = append(parts,
				hint("j/k", "scroll"),
				hint("space", playPauseLabel),
				hint("ctrl+l", "close"),
				hint("tab", "queue"),
				hint("ctrl+k", "search"),
				hint("?", "help"),
				hint("q", "quit"),
			)
		} else {
			parts = append(parts,
				hint("enter", "play"),
				hint("a", "queue"),
			)
			if model.canNavigateBack() {
				parts = append(parts, hint("bksp", "back"))
			}
			if model.MainViewMode == SearchResultMode {
				parts = append(parts, hint("f/1-6", "tabs"))
			}
			appendFilterAndTrackHints()
			parts = append(parts,
				hint("tab", "queue"),
				hint("ctrl+k", "search"),
				hint("?", "help"),
				hint("q", "quit"),
			)
		}
	case model.FocusedOn == QueueList:
		parts = append(parts, hint("enter", "play"))
		appendFilterAndTrackHints()
		parts = append(parts,
			hint("r", "remove"),
			hint("ctrl+q", "related"),
			hint("tab", "player"),
			hint("?", "help"),
			hint("q", "quit"),
		)
	case model.FocusedOn == Player:
		parts = append(parts,
			hint("space", playPauseLabel),
			hint("b/n", "prev/next"),
			hint("←/→", "seek"),
			hint("+/-", "vol"),
			hint("m", "mute"),
			hint("s", "shuffle"),
			hint("r", "repeat"),
			hint("?", "help"),
			hint("l", "like"),
			hint("ctrl+l", "lyrics"),
		)
		if hasTrack {
			parts = append(parts, hint("ctrl+p", "playlist"))
		}
	case model.FocusedOn == SearchBar:
		parts = append(parts,
			hint("enter", "search"),
			hint("ctrl+f", "filter"),
			hint("esc", "cancel"),
		)
	default:
		parts = append(parts,
			hint("space", playPauseLabel),
			hint("ctrl+k", "search"),
			hint("?", "help"),
			hint("q", "quit"),
		)
	}

	dims := CalculateLayoutDimensions(model)
	maxWidth := dims.MainWidth + (dims.SidebarWidth*2 + 4)
	return joinPartsToWidth(parts, sep, maxWidth)
}
