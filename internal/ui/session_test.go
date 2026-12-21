package ui

import (
	"testing"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runCmdTree(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, subCmd := range batch {
			runCmdTree(subCmd)
		}
	}
}

func newSessionTestModel(initialVol int) (Model, *[]config.SessionState) {
	var saved []config.SessionState
	vol := initialVol
	model := Model{
		FocusedOn: MainView,
		Volume:    &vol,
		SessionPersister: NewSessionPersister(func(state config.SessionState) {
			saved = append(saved, state)
		}),
	}
	model.SelectedPlayListItems = list.New([]list.Item{}, list.NewDefaultDelegate(), 80, 20)
	model.QueueList = list.New([]list.Item{}, list.NewDefaultDelegate(), 40, 20)
	return model, &saved
}

func TestRepeatModeStringAndFromConfig(t *testing.T) {
	assert.Equal(t, string(config.RepeatOff), RepeatOff.String())
	assert.Equal(t, string(config.RepeatAll), RepeatAll.String())
	assert.Equal(t, string(config.RepeatOne), RepeatOne.String())

	assert.Equal(t, RepeatOff, RepeatModeFromConfig(""))
	assert.Equal(t, RepeatOff, RepeatModeFromConfig(config.RepeatMode("unknown")))
	assert.Equal(t, RepeatAll, RepeatModeFromConfig(config.RepeatMode(" ALL ")))
	assert.Equal(t, RepeatOne, RepeatModeFromConfig(config.RepeatMode("One")))
	assert.Equal(t, RepeatOff, RepeatModeFromConfig(config.RepeatOff))
	assert.Equal(t, RepeatAll, RepeatModeFromConfig(config.RepeatAll))
	assert.Equal(t, RepeatOne, RepeatModeFromConfig(config.RepeatOne))
}

func TestSessionPersistence_PlaybackControls(t *testing.T) {
	model, saved := newSessionTestModel(config.DefaultVolume)

	var cmd tea.Cmd
	model, cmd = model.toggleShuffle()
	runCmdTree(cmd)
	require.Len(t, *saved, 1)
	assert.True(t, (*saved)[0].Shuffle)
	assert.Equal(t, config.DefaultVolume, (*saved)[0].Volume)

	model, cmd = model.cycleRepeatMode()
	runCmdTree(cmd)
	require.Len(t, *saved, 2)
	assert.Equal(t, config.RepeatAll, (*saved)[1].Repeat)

	// No-op when already at max volume and unmuted.
	model, cmd = model.adjustVolume(volumeStep)
	assert.Nil(t, cmd)
	assert.Len(t, *saved, 2)

	// Mute persists.
	model, cmd = model.toggleMute()
	runCmdTree(cmd)
	require.Len(t, *saved, 3)
	assert.True(t, (*saved)[2].Muted)

	// Raising volume while muted at 100 unmutes and MUST persist.
	model, cmd = model.adjustVolume(volumeStep)
	runCmdTree(cmd)
	require.Len(t, *saved, 4)
	assert.False(t, (*saved)[3].Muted)
	assert.Equal(t, config.DefaultVolume, (*saved)[3].Volume)

	// Lowering volume persists.
	model, cmd = model.adjustVolume(-volumeStep)
	runCmdTree(cmd)
	require.Len(t, *saved, 5)
	assert.Equal(t, 95, (*saved)[4].Volume)

	// No-op when already at min volume.
	zero := config.MinVolume
	model.Volume = &zero
	model, cmd = model.adjustVolume(-volumeStep)
	assert.Nil(t, cmd)
	assert.Equal(t, config.MinVolume, model.currentVolume())
	assert.Len(t, *saved, 5)
}

func TestSessionPersistence_LofiStationRecording(t *testing.T) {
	model, saved := newSessionTestModel(80)

	lofiTrack := lofi.ToPlaylistTrack(lofi.Stream{ID: "chillhop", Name: "Chillhop Radio", URL: "https://example.com/chillhop"})
	cmd := model.recordLofiStation(lofiTrack)
	runCmdTree(cmd)
	require.Len(t, *saved, 1)
	assert.Equal(t, "chillhop", model.LastLofiStation)
	assert.Equal(t, "chillhop", (*saved)[0].LastLofiStation)

	// Replaying same station does not emit a redundant save.
	assert.Nil(t, model.recordLofiStation(lofiTrack))

	// Normal YouTube song must not overwrite LastLofiStation.
	normalTrack := types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "dQw4w9WgXcQ", Title: "Normal Song"},
	}
	assert.Nil(t, model.recordLofiStation(normalTrack))
	assert.Equal(t, "chillhop", model.LastLofiStation)
}

func TestSessionPersistence_PlaySelectedMusicRecordsLofiStation(t *testing.T) {
	model, saved := newSessionTestModel(70)
	model.CoreDepsPath = nil

	streamTrack := lofi.ToPlaylistTrack(lofi.Stream{ID: "jazz-lofi", Name: "Jazz Lofi", URL: "https://example.com/jazz"})
	model, cmd := model.PlaySelectedMusic(streamTrack)
	t.Cleanup(func() {
		if model.playbackCancel != nil {
			model.playbackCancel()
		}
	})
	require.NotNil(t, cmd)
	assert.Equal(t, "jazz-lofi", model.LastLofiStation)
	assert.Equal(t, uint64(1), model.SessionPersister.seq)

	// Flush writes the queued station without running the download command.
	model.SessionPersister.Flush()
	require.Len(t, *saved, 1)
	assert.Equal(t, "jazz-lofi", (*saved)[0].LastLofiStation)
}

func TestSessionPersistence_StaleOutOfOrderSaveRejected(t *testing.T) {
	model, saved := newSessionTestModel(90)

	firstCmd := model.persistSessionCmd()
	nextVol := 85
	model.Volume = &nextVol
	secondCmd := model.persistSessionCmd()

	// Execute the newer save first, then the stale older save.
	runCmdTree(secondCmd)
	runCmdTree(firstCmd)

	require.Len(t, *saved, 1)
	assert.Equal(t, 85, (*saved)[0].Volume)
}

func TestSessionPersistence_FlushOnQuitPersistsPendingState(t *testing.T) {
	model, saved := newSessionTestModel(80)

	// Schedule a state change without running the returned async tea.Cmd.
	model, staleCmd := model.adjustVolume(-volumeStep)
	require.NotNil(t, staleCmd)
	assert.Empty(t, *saved)

	// Pressing 'q' must flush pending state synchronously and still return tea.QuitMsg directly.
	_, quitCmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	require.NotNil(t, quitCmd)
	_, isQuit := quitCmd().(tea.QuitMsg)
	assert.True(t, isQuit)

	require.Len(t, *saved, 1)
	assert.Equal(t, 75, (*saved)[0].Volume)

	// Running the stale async cmd afterwards must not re-invoke saveFn.
	runCmdTree(staleCmd)
	assert.Len(t, *saved, 1)
}

func TestSessionPersistence_NilPersisterIsNoOp(t *testing.T) {
	vol := 50
	model := Model{
		FocusedOn: MainView,
		Volume:    &vol,
	}

	assert.Nil(t, model.persistSessionCmd())
	var cmd tea.Cmd
	model, cmd = model.adjustVolume(volumeStep)
	assert.Nil(t, cmd)
	model, cmd = model.toggleMute()
	assert.Nil(t, cmd)
	assert.True(t, model.IsMuted)
	model.SessionPersister.Flush()
}

func TestSessionPersistence_StartLofiStreamUsesRestoredAndExplicitStation(t *testing.T) {
	builtins := lofi.DefaultStreams()
	require.GreaterOrEqual(t, len(builtins), 2)
	target := builtins[1]
	override := builtins[0]

	model, _ := newSessionTestModel(80)
	model.LofiDirectoryLoaded = true
	model.InitialLofiStation = target.ID
	model.InitialLofiStationExact = true
	model.LastLofiStation = target.ID

	updated, _ := model.startLofiStream(model.InitialLofiStation, model.InitialLofiStationExact)
	t.Cleanup(func() {
		if updated.playbackCancel != nil {
			updated.playbackCancel()
		}
	})
	require.NotNil(t, updated.SelectedTrack)
	assert.Equal(t, lofi.VideoIDPrefix+target.ID, updated.SelectedTrack.Track.VideoId)

	// Explicit station overrides restored station.
	explicitModel, _ := newSessionTestModel(80)
	explicitModel.LofiDirectoryLoaded = true
	explicitModel.LastLofiStation = target.ID
	explicitUpdated, _ := explicitModel.startLofiStream(override.ID, false)
	t.Cleanup(func() {
		if explicitUpdated.playbackCancel != nil {
			explicitUpdated.playbackCancel()
		}
	})
	require.NotNil(t, explicitUpdated.SelectedTrack)
	assert.Equal(t, lofi.VideoIDPrefix+override.ID, explicitUpdated.SelectedTrack.Track.VideoId)
	assert.Equal(t, override.ID, explicitUpdated.LastLofiStation)
}

func TestSessionPersistence_ExactSavedStationWaitsForDirectory(t *testing.T) {
	const remoteID = "lofi" // Substring of built-in station IDs/names; must not match built-ins early.

	model, _ := newSessionTestModel(80)
	model.LofiDirectoryLoaded = false
	model.InitialLofiStation = remoteID
	model.InitialLofiStationExact = true

	// Before directory load, must defer instead of falsely playing a built-in substring match.
	waiting, _ := model.startLofiStream(remoteID, true)
	assert.Nil(t, waiting.SelectedTrack)
	assert.Equal(t, remoteID, waiting.PendingLofiStation)
	assert.True(t, waiting.pendingLofiStationExact)

	// Once directory loads with exact match, plays the remote station.
	loadedRes, _ := waiting.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{ID: remoteID, Name: "Exact Remote Lofi", URL: "https://example.com/exact-lofi"},
		},
	})
	playing := loadedRes.(Model)
	t.Cleanup(func() {
		if playing.playbackCancel != nil {
			playing.playbackCancel()
		}
	})
	require.NotNil(t, playing.SelectedTrack)
	assert.Equal(t, lofi.VideoIDPrefix+remoteID, playing.SelectedTrack.Track.VideoId)
	assert.Equal(t, "Exact Remote Lofi", playing.SelectedTrack.Track.Title)
	assert.Empty(t, playing.PendingLofiStation)
	assert.False(t, playing.pendingLofiStationExact)

	// When a saved exact station is missing after directory load, falls back cleanly to streams[0].
	builtins := lofi.DefaultStreams()
	require.NotEmpty(t, builtins)
	missingModel, _ := newSessionTestModel(80)
	missingModel.LofiDirectoryLoaded = false
	missingWaiting, _ := missingModel.startLofiStream(remoteID, true)
	missingRes, _ := missingWaiting.Update(types.LofiDirectoryLoadedMsg{Items: nil})
	missingPlaying := missingRes.(Model)
	t.Cleanup(func() {
		if missingPlaying.playbackCancel != nil {
			missingPlaying.playbackCancel()
		}
	})
	require.NotNil(t, missingPlaying.SelectedTrack)
	assert.Equal(t, lofi.VideoIDPrefix+builtins[0].ID, missingPlaying.SelectedTrack.Track.VideoId)
}
