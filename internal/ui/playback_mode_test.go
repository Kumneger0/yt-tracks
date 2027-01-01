package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
)

func modeTestTrack(videoID string) *types.PlaylistTrackObject {
	return &types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: videoID, Title: videoID, DurationSeconds: 100},
	}
}

func modeTestTracks(ids ...string) []*types.PlaylistTrackObject {
	tracks := make([]*types.PlaylistTrackObject, 0, len(ids))
	for _, id := range ids {
		tracks = append(tracks, modeTestTrack(id))
	}
	return tracks
}

func contextIDs(tracks []*types.PlaylistTrackObject) []string {
	ids := make([]string, 0, len(tracks))
	for _, track := range tracks {
		ids = append(ids, track.Track.VideoId)
	}
	return ids
}

func reverseShuffle(n int, swap func(i, j int)) {
	for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
		swap(i, j)
	}
}

func noopShuffle(int, func(i, j int)) {}

// newModeTestModel returns a model playing the track at currentIdx of ids.
func newModeTestModel(currentIdx int, ids ...string) Model {
	model := newTestModel()
	model.FocusedOn = Player
	model.shuffleFunc = reverseShuffle
	model.SetPlaybackContext(modeTestTracks(ids...), "Mix", currentIdx)
	current := *model.PlaybackContext[currentIdx]
	model.SelectedTrack = &SelectedTrack{PlaylistTrackObject: current}
	return model
}

func pressKey(t *testing.T, model Model, runes string) (Model, tea.Cmd) {
	t.Helper()
	res, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(runes)})
	updated, ok := res.(Model)
	if !ok {
		t.Fatalf("unexpected model type %T", res)
	}
	return updated, cmd
}

func TestShuffle_ToggleKeepsCurrentFirstAndRestoresOrder(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(1, "a", "b", "c", "d")

	shuffled, _ := pressKey(t, model, "s")
	if !shuffled.ShuffleEnabled {
		t.Fatal("expected shuffle enabled after pressing s")
	}
	if got, want := contextIDs(shuffled.PlaybackContext), []string{"b", "d", "c", "a"}; !slices.Equal(got, want) {
		t.Fatalf("shuffled context = %v, want %v", got, want)
	}
	if shuffled.PlaylistContextIndex != 0 {
		t.Fatalf("PlaylistContextIndex = %d, want 0", shuffled.PlaylistContextIndex)
	}

	restored, _ := pressKey(t, shuffled, "s")
	if restored.ShuffleEnabled {
		t.Fatal("expected shuffle disabled after second press")
	}
	if got, want := contextIDs(restored.PlaybackContext), []string{"a", "b", "c", "d"}; !slices.Equal(got, want) {
		t.Fatalf("restored context = %v, want %v", got, want)
	}
	if restored.PlaylistContextIndex != 1 {
		t.Fatalf("restored PlaylistContextIndex = %d, want 1", restored.PlaylistContextIndex)
	}
}

func TestShuffle_IgnoredInSearchBar(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(0, "a", "b", "c")
	model.FocusedOn = SearchBar
	model.shuffleToggleForTest()
	if model.ShuffleEnabled {
		t.Fatal("expected shuffle to be ignored while search bar is focused")
	}
}

func (m *Model) shuffleToggleForTest() {
	updated, _ := m.toggleShuffle()
	*m = updated
}

func TestShuffle_NewContextIsShuffledWhileEnabled(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.shuffleFunc = reverseShuffle
	model.ShuffleEnabled = true
	model.SetPlaybackContext(modeTestTracks("a", "b", "c", "d"), "Mix", 2)

	if got, want := contextIDs(model.PlaybackContext), []string{"c", "d", "a", "b"}; !slices.Equal(got, want) {
		t.Fatalf("context = %v, want %v", got, want)
	}
	if model.PlaylistContextIndex != 0 {
		t.Fatalf("PlaylistContextIndex = %d, want 0", model.PlaylistContextIndex)
	}
}

func TestShuffle_RemovedTrackIsNotResurrectedOnToggleOff(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(0, "a", "b", "c", "d")
	model.shuffleFunc = noopShuffle
	model, _ = pressKey(t, model, "s")
	model.SyncQueueList()

	removeIdx := -1
	for idx, item := range model.QueueList.Items() {
		if track, ok := item.(types.PlaylistTrackObject); ok && track.Track.VideoId == "c" {
			removeIdx = idx
		}
	}
	if removeIdx == -1 {
		t.Fatal("expected track c in queue list")
	}
	model.QueueList.Select(removeIdx)
	model.FocusedOn = QueueList
	model, _ = pressKey(t, model, "r")

	if slices.Contains(contextIDs(model.PlaybackContext), "c") {
		t.Fatalf("expected c removed from context, got %v", contextIDs(model.PlaybackContext))
	}
	model, _ = pressKey(t, model, "s")
	if got, want := contextIDs(model.PlaybackContext), []string{"a", "b", "d"}; !slices.Equal(got, want) {
		t.Fatalf("context after toggling off = %v, want %v", got, want)
	}
}

func TestRepeat_CycleAndQueueListKeepsRemoveBehavior(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(0, "a", "b")
	for _, want := range []RepeatMode{RepeatAll, RepeatOne, RepeatOff} {
		model, _ = pressKey(t, model, "r")
		if model.RepeatMode != want {
			t.Fatalf("RepeatMode = %v, want %v", model.RepeatMode, want)
		}
	}

	model.FocusedOn = QueueList
	model, _ = pressKey(t, model, "r")
	if model.RepeatMode != RepeatOff {
		t.Fatalf("r in queue list must not change repeat mode, got %v", model.RepeatMode)
	}

	model.FocusedOn = SearchBar
	updated, cmd := model.cycleRepeatMode()
	if cmd != nil || updated.RepeatMode != RepeatOff {
		t.Fatal("expected repeat cycle ignored in search bar")
	}
}

func TestRepeatOne_NaturalEndReplaysSameTrack(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(0, "a", "b")
	model.RepeatMode = RepeatOne
	queued := modeTestTrack("q")
	model.Queue.AddTrack(queued)
	model.PlayedSeconds = 98

	if next := model.peekNextTrack(); next != nil {
		t.Fatalf("peekNextTrack with RepeatOne = %v, want nil", next)
	}

	res, cmd := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 99.5})
	updated := res.(Model)
	if cmd == nil {
		t.Fatal("expected replay cmd")
	}
	updated.cancelPlaybackForTest()
	if updated.SelectedTrack.Track.VideoId != "a" {
		t.Fatalf("SelectedTrack = %q, want a", updated.SelectedTrack.Track.VideoId)
	}
	if updated.Queue.Len() != 1 {
		t.Fatalf("queue length = %d, want 1 (untouched)", updated.Queue.Len())
	}
	if updated.PlaylistContextIndex != 0 {
		t.Fatalf("PlaylistContextIndex = %d, want 0", updated.PlaylistContextIndex)
	}

	manual, _ := pressKey(t, model, "n")
	manual.cancelPlaybackForTest()
	if manual.SelectedTrack.Track.VideoId != "q" {
		t.Fatalf("manual next = %q, want q", manual.SelectedTrack.Track.VideoId)
	}
}

func TestRepeatOff_StopsAtEndOfContext(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(1, "a", "b")
	closed := 0
	model.PlayerProcess = &types.Player{Close: func() error {
		closed++
		return nil
	}}
	model.PlayedSeconds = 98

	if next := model.peekNextTrack(); next != nil {
		t.Fatalf("peekNextTrack at end with RepeatOff = %v, want nil", next)
	}

	res, cmd := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 99.5})
	stopped := res.(Model)
	if cmd != nil {
		t.Fatal("expected no cmd when playback stops")
	}
	if closed != 1 || stopped.PlayerProcess != nil {
		t.Fatalf("expected player closed once and cleared, closed=%d player=%v", closed, stopped.PlayerProcess)
	}
	if !stopped.isPaused || stopped.PlayedSeconds != 0 || stopped.IsPlaying() {
		t.Fatalf("expected stopped state, isPaused=%v played=%v playing=%v", stopped.isPaused, stopped.PlayedSeconds, stopped.IsPlaying())
	}

	manual, manualCmd := pressKey(t, model, "n")
	if manualCmd != nil || manual.SelectedTrack.Track.VideoId != "b" {
		t.Fatalf("manual next at end should be a no-op, got track=%q cmd=%v", manual.SelectedTrack.Track.VideoId, manualCmd)
	}

	model.SyncQueueList()
	for _, item := range model.QueueList.Items() {
		if section, ok := item.(types.HomePageSectionItem); ok {
			t.Fatalf("unexpected section %q once context is exhausted", section.SectionTitle)
		}
	}
}

func TestRepeatAll_WrapsAndReshufflesWithoutBackToBack(t *testing.T) {
	t.Parallel()

	plain := newModeTestModel(1, "a", "b")
	plain.RepeatMode = RepeatAll
	if next := plain.peekNextTrack(); next == nil || next.Track.VideoId != "a" {
		t.Fatalf("peekNextTrack wrap = %v, want a", next)
	}
	wrapped, _ := pressKey(t, plain, "n")
	wrapped.cancelPlaybackForTest()
	if wrapped.SelectedTrack.Track.VideoId != "a" || wrapped.PlaylistContextIndex != 0 {
		t.Fatalf("wrap = track %q idx %d, want a/0", wrapped.SelectedTrack.Track.VideoId, wrapped.PlaylistContextIndex)
	}

	shuffled := newModeTestModel(2, "a", "b", "c")
	shuffled.RepeatMode = RepeatAll
	shuffled.ShuffleEnabled = true
	// reverse shuffle puts the finishing track "c" first; it must be swapped away.
	wrappedShuffled, _ := pressKey(t, shuffled, "n")
	wrappedShuffled.cancelPlaybackForTest()
	if wrappedShuffled.SelectedTrack.Track.VideoId == "c" {
		t.Fatal("finishing track must not repeat back-to-back after reshuffle")
	}
	if got := wrappedShuffled.PlaybackContext[0].Track.VideoId; got == "c" {
		t.Fatalf("reshuffled context starts with finishing track: %v", contextIDs(wrappedShuffled.PlaybackContext))
	}
}

func TestPlaybackModeIndicator(t *testing.T) {
	t.Parallel()

	cases := []struct {
		shuffle bool
		repeat  RepeatMode
		want    string
	}{
		{false, RepeatOff, ""},
		{true, RepeatOff, "🔀"},
		{false, RepeatAll, "🔁"},
		{false, RepeatOne, "🔂"},
		{true, RepeatOne, "🔀 🔂"},
	}
	for _, tc := range cases {
		if got := formatPlaybackModeIndicator(tc.shuffle, tc.repeat); got != tc.want {
			t.Errorf("formatPlaybackModeIndicator(%v, %v) = %q, want %q", tc.shuffle, tc.repeat, got, tc.want)
		}
	}
}

func TestRenderNowPlayingAndControls_ShowPlaybackModes(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(0, "a", "b")
	model.Width = 80
	if out := renderNowPlaying(&model, 10*time.Second, 100*time.Second); containsAny(out, "🔀", "🔁", "🔂") {
		t.Fatalf("expected no mode icons when off, got %q", out)
	}

	model.ShuffleEnabled = true
	model.RepeatMode = RepeatOne
	out := renderNowPlaying(&model, 10*time.Second, 100*time.Second)
	if !containsAny(out, "🔀") || !containsAny(out, "🔂") {
		t.Fatalf("expected shuffle and repeat-one icons, got %q", out)
	}

	controls := renderPlayerControls(&model)
	if !containsAny(controls, "shuffle") || !containsAny(controls, "repeat") {
		t.Fatalf("expected shuffle and repeat hints in controls, got %q", controls)
	}
}

func TestRenderPlayerControls_FitsSingleLineWithoutLayoutShift(t *testing.T) {
	t.Parallel()

	for _, size := range []struct{ width, height int }{
		{60, 24},
		{80, 24},
		{80, 30},
		{100, 30},
		{120, 40},
	} {
		model := newModeTestModel(0, "a", "b")
		model.Width = size.width
		model.Height = size.height
		model.FocusedOn = Player

		dims := CalculateLayoutDimensions(&model)
		maxWidth := dims.MainWidth + (dims.SidebarWidth*2 + 4)
		controls := renderPlayerControls(&model)

		if strings.Contains(controls, "\n") {
			t.Fatalf("%dx%d: controls wrapped to multiple lines: %q", size.width, size.height, controls)
		}
		if got := len([]rune(controls)); got == 0 {
			t.Fatalf("%dx%d: expected non-empty controls", size.width, size.height)
		}
		if gotWidth := lipgloss.Width(controls); gotWidth > maxWidth {
			t.Fatalf("%dx%d: controls width = %d, want <= %d", size.width, size.height, gotWidth, maxWidth)
		}
		renderedPlayer := getPlayerStyles(&model, dims).Render("title\nbar\n" + controls)
		lines := strings.Split(renderedPlayer, "\n")
		wantMaxLines := max(dims.InputHeight, 3) + 2
		if len(lines) > wantMaxLines {
			t.Fatalf("%dx%d: player height = %d lines, want <= %d", size.width, size.height, len(lines), wantMaxLines)
		}
		if !strings.Contains(renderedPlayer, "title") || !strings.Contains(renderedPlayer, "bar") || !strings.Contains(renderedPlayer, "space") {
			t.Fatalf("%dx%d: expected title, bar, and controls visible, got %q", size.width, size.height, renderedPlayer)
		}
		if !strings.Contains(lines[len(lines)-1], "╰") || !strings.Contains(lines[len(lines)-1], "╯") {
			t.Fatalf("%dx%d: expected bottom border preserved, got last line %q", size.width, size.height, lines[len(lines)-1])
		}
	}
}

func TestRestorePlaybackContextOrder_PreservesDuplicateOccurrence(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(2, "a", "b", "a")
	model.ShuffleEnabled = true
	model.applyShuffleToPlaybackContext(2)

	model.restorePlaybackContextOrder()
	if model.PlaylistContextIndex != 2 {
		t.Fatalf("PlaylistContextIndex = %d, want 2 (second occurrence of 'a')", model.PlaylistContextIndex)
	}
}

func TestReshufflePlaybackContextForWrap_DuplicatesAndAllIdentical(t *testing.T) {
	t.Parallel()

	dupModel := newModeTestModel(3, "c", "a", "c", "c")
	dupModel.RepeatMode = RepeatAll
	dupModel.ShuffleEnabled = true
	dupModel.reshufflePlaybackContextForWrap()
	if got := dupModel.PlaybackContext[0].Track.VideoId; got != "a" {
		t.Fatalf("first track after wrap = %q, want \"a\" (%v)", got, contextIDs(dupModel.PlaybackContext))
	}

	allSame := newModeTestModel(1, "x", "x", "x")
	allSame.RepeatMode = RepeatAll
	allSame.ShuffleEnabled = true
	allSame.reshufflePlaybackContextForWrap()
	if len(allSame.PlaybackContext) != 3 || allSame.PlaylistContextIndex != 0 {
		t.Fatalf("unexpected all-identical wrap state: len=%d idx=%d", len(allSame.PlaybackContext), allSame.PlaylistContextIndex)
	}
}

func TestSyncQueueList_RepeatAllShuffleWrapMatchesNextTrack(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(2, "a", "b", "c")
	model.RepeatMode = RepeatAll
	model.ShuffleEnabled = true

	model.SyncQueueList()
	var previewIDs []string
	for _, item := range model.QueueList.Items() {
		if track, ok := item.(types.PlaylistTrackObject); ok && track.Track != nil {
			previewIDs = append(previewIDs, track.Track.VideoId)
		}
	}
	if len(previewIDs) != 3 {
		t.Fatalf("expected 3 preview tracks, got %v", previewIDs)
	}
	if previewIDs[0] == "c" {
		t.Fatalf("preview first track should not repeat finishing track 'c': %v", previewIDs)
	}

	nextTrack, _ := model.nextForwardTrack()
	if nextTrack == nil || nextTrack.Track == nil {
		t.Fatal("expected non-nil nextForwardTrack")
	}
	if nextTrack.Track.VideoId != previewIDs[0] {
		t.Fatalf("nextForwardTrack = %q, want preview[0] = %q", nextTrack.Track.VideoId, previewIDs[0])
	}
}

func TestStopFinishedPlayback_AdvancesGenerationToIgnoreStaleTicks(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(1, "a", "b")
	model.playbackGen = 4
	model.PlayedSeconds = 98
	model.confirmedPlayedSeconds = 98

	res, cmd := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 99.5, Generation: 4})
	stopped := res.(Model)
	if cmd != nil {
		t.Fatal("expected nil cmd when stopping at end of context")
	}
	if stopped.playbackGen != 5 {
		t.Fatalf("playbackGen = %d, want 5", stopped.playbackGen)
	}
	if stopped.PlayedSeconds != 0 {
		t.Fatalf("PlayedSeconds = %v, want 0", stopped.PlayedSeconds)
	}

	staleRes, _ := stopped.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 99.8, Generation: 4})
	if staleRes.(Model).PlayedSeconds != 0 {
		t.Fatalf("stale progress tick overwrote PlayedSeconds: got %v, want 0", staleRes.(Model).PlayedSeconds)
	}
}

func TestSyncQueueList_RepeatAllShuffleWrapKeepsActiveContextUntilAdvance(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(2, "a", "b", "c")
	model.RepeatMode = RepeatAll
	model.ShuffleEnabled = true
	origOrder := contextIDs(model.PlaybackContext)

	model.SyncQueueList()
	if got := contextIDs(model.PlaybackContext); !slices.Equal(got, origOrder) {
		t.Fatalf("SyncQueueList mutated active PlaybackContext: got %v, want %v", got, origOrder)
	}
	if model.PlaylistContextIndex != 2 {
		t.Fatalf("SyncQueueList mutated PlaylistContextIndex: got %d, want 2", model.PlaylistContextIndex)
	}
	if len(model.pendingWrapContext) != 3 {
		t.Fatalf("expected pendingWrapContext populated, got %v", contextIDs(model.pendingWrapContext))
	}

	previewFirst := model.pendingWrapContext[0].Track.VideoId
	if previewFirst == "c" {
		t.Fatalf("pendingWrapContext starts with finishing track 'c': %v", contextIDs(model.pendingWrapContext))
	}
	if next := model.peekNextTrack(); next == nil || next.Track.VideoId != previewFirst {
		t.Fatalf("peekNextTrack = %v, want %q", next, previewFirst)
	}

	model.RepeatMode = RepeatOff
	model.SyncQueueList()
	if got := contextIDs(model.PlaybackContext); !slices.Equal(got, origOrder) {
		t.Fatalf("active context changed after canceling RepeatAll: got %v, want %v", got, origOrder)
	}
}

func TestRemoveTrackFromQueue_RemovesExactDuplicateOccurrence(t *testing.T) {
	t.Parallel()

	model := newModeTestModel(0, "x", "a", "b", "a")
	model.FocusedOn = QueueList
	model.ShuffleEnabled = true
	model.shuffleFunc = noopShuffle
	model, _ = pressKey(t, model, "s")
	model.SyncQueueList()

	secondA := model.PlaybackContext[3]
	secondARow := 3
	model.QueueList.Select(secondARow)
	model, _ = pressKey(t, model, "r")

	if len(model.PlaybackContext) != 3 {
		t.Fatalf("expected 3 tracks left in context, got %v", contextIDs(model.PlaybackContext))
	}
	if slices.Contains(model.PlaybackContext, secondA) {
		t.Fatal("expected the second duplicate 'a' pointer to be removed")
	}
	if model.PlaybackContext[1].Track.VideoId != "a" {
		t.Fatalf("expected first duplicate 'a' preserved, got %v", contextIDs(model.PlaybackContext))
	}
	model, _ = pressKey(t, model, "s")
	if got, want := contextIDs(model.PlaybackContext), []string{"x", "a", "b"}; !slices.Equal(got, want) {
		t.Fatalf("restored order after removing second duplicate = %v, want %v", got, want)
	}
}

func TestShuffle_PreservesPendingContextPositionForQueuedTrack(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = Player
	model.shuffleFunc = reverseShuffle
	model.SetPlaybackContext(modeTestTracks("a", "b", "c", "d"), "Mix", 2)
	model.SelectedTrack = &SelectedTrack{PlaylistTrackObject: *modeTestTrack("q")}

	shuffled, _ := pressKey(t, model, "s")
	if !shuffled.ShuffleEnabled {
		t.Fatal("expected shuffle enabled")
	}

	restored, _ := pressKey(t, shuffled, "s")
	if restored.ShuffleEnabled {
		t.Fatal("expected shuffle disabled")
	}
	if got, want := contextIDs(restored.PlaybackContext), []string{"a", "b", "c", "d"}; !slices.Equal(got, want) {
		t.Fatalf("restored context = %v, want %v", got, want)
	}
	if restored.PlaylistContextIndex != 2 {
		t.Fatalf("restored PlaylistContextIndex = %d, want 2 (track c)", restored.PlaylistContextIndex)
	}
	next, _ := restored.nextForwardTrack()
	if next == nil || next.Track.VideoId != "c" {
		t.Fatalf("nextForwardTrack after restore = %v, want c", next)
	}
}

func TestMPRIS_ShuffleAndLoopStatusSync(t *testing.T) {
	t.Parallel()

	var propWrites []recordedDBusProp
	model := newTestModel()
	model.FocusedOn = Player
	model.shuffleFunc = reverseShuffle
	model.ShuffleEnabled = true
	model.RepeatMode = RepeatAll
	model.DBusConn = &Instance{
		setPropFunc: func(iface, property string, value any) error {
			propWrites = append(propWrites, recordedDBusProp{iface: iface, property: property, value: value})
			return nil
		},
	}

	_ = model.Init()

	var sawInitShuffle, sawInitLoop bool
	for _, w := range propWrites {
		if w.property == mprisPropShuffle && w.value == true {
			sawInitShuffle = true
		}
		if w.property == mprisPropLoopStatus && w.value == mprisLoopStatusPlaylist {
			sawInitLoop = true
		}
	}
	if !sawInitShuffle || !sawInitLoop {
		t.Fatalf("Init() did not sync initial Shuffle/LoopStatus to MPRIS: %+v", propWrites)
	}

	// Reset and test keyboard toggles push to MPRIS.
	propWrites = nil
	model.SetPlaybackContext(modeTestTracks("a", "b", "c"), "Mix", 0)
	model.SelectedTrack = &SelectedTrack{PlaylistTrackObject: *model.PlaybackContext[0]}

	model, _ = pressKey(t, model, "s")
	if model.ShuffleEnabled {
		t.Fatal("expected shuffle disabled after pressing s")
	}
	model, _ = pressKey(t, model, "r")
	if model.RepeatMode != RepeatOne {
		t.Fatalf("RepeatMode = %v, want RepeatOne", model.RepeatMode)
	}

	var sawShuffleOff, sawLoopTrack bool
	for _, w := range propWrites {
		if w.property == mprisPropShuffle && w.value == false {
			sawShuffleOff = true
		}
		if w.property == mprisPropLoopStatus && w.value == mprisLoopStatusTrack {
			sawLoopTrack = true
		}
	}
	if !sawShuffleOff || !sawLoopTrack {
		t.Fatalf("keyboard toggles did not sync Shuffle/LoopStatus to MPRIS: %+v", propWrites)
	}

	// Incoming MPRIS updates should apply even while SearchBar is focused.
	model.FocusedOn = SearchBar
	updated, _ := model.Update(types.DBusMessage{MessageType: types.SetShuffle, Shuffle: true})
	model = updated.(Model)
	if !model.ShuffleEnabled {
		t.Fatal("expected ShuffleEnabled = true after MPRIS SetShuffle")
	}
	if got, want := contextIDs(model.PlaybackContext), []string{"a", "c", "b"}; !slices.Equal(got, want) {
		t.Fatalf("PlaybackContext after MPRIS SetShuffle = %v, want %v", got, want)
	}

	updated, _ = model.Update(types.DBusMessage{MessageType: types.SetLoopStatus, LoopStatus: mprisLoopStatusNone})
	model = updated.(Model)
	if model.RepeatMode != RepeatOff {
		t.Fatalf("RepeatMode after MPRIS SetLoopStatus(None) = %v, want RepeatOff", model.RepeatMode)
	}

	updated, _ = model.Update(types.DBusMessage{MessageType: types.SetLoopStatus, LoopStatus: mprisLoopStatusPlaylist})
	model = updated.(Model)
	if model.RepeatMode != RepeatAll {
		t.Fatalf("RepeatMode after MPRIS SetLoopStatus(Playlist) = %v, want RepeatAll", model.RepeatMode)
	}
}

func TestMPRIS_ExplicitPlayAndPauseIdempotent(t *testing.T) {
	t.Parallel()

	playing := true
	pauseCalls := 0
	playCalls := 0
	var statuses []string

	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{PlaylistTrackObject: *modeTestTrack("a")}
	model.PlayerProcess = &types.Player{
		IsPlayingFunc: func() bool { return playing },
		PauseFunc: func() {
			playing = false
			pauseCalls++
		},
		PlayFunc: func() {
			playing = true
			playCalls++
		},
	}
	model.DBusConn = &Instance{
		setPropFunc: func(_, property string, value any) error {
			if property == mprisPropPlaybackStatus {
				statuses = append(statuses, value.(string))
			}
			return nil
		},
	}

	// Explicit Pause pauses once; second Pause is idempotent.
	updated, _ := model.Update(types.DBusMessage{MessageType: types.Pause})
	model = updated.(Model)
	updated, _ = model.Update(types.DBusMessage{MessageType: types.Pause})
	model = updated.(Model)

	if playing || !model.isPaused || pauseCalls != 1 {
		t.Fatalf("after 2x Pause: playing=%v isPaused=%v pauseCalls=%d, want false/true/1", playing, model.isPaused, pauseCalls)
	}
	if len(statuses) == 0 || statuses[len(statuses)-1] != mprisStatusPaused {
		t.Fatalf("MPRIS statuses after Pause = %v, want last %q", statuses, mprisStatusPaused)
	}

	// Explicit Play resumes once; second Play is idempotent.
	updated, _ = model.Update(types.DBusMessage{MessageType: types.Play})
	model = updated.(Model)
	updated, _ = model.Update(types.DBusMessage{MessageType: types.Play})
	model = updated.(Model)

	if !playing || model.isPaused || playCalls != 1 {
		t.Fatalf("after 2x Play: playing=%v isPaused=%v playCalls=%d, want true/false/1", playing, model.isPaused, playCalls)
	}
	if statuses[len(statuses)-1] != mprisStatusPlaying {
		t.Fatalf("MPRIS statuses after Play = %v, want last %q", statuses, mprisStatusPlaying)
	}
}

func containsAny(haystack string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(haystack, needle) {
			return true
		}
	}
	return false
}
