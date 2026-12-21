package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSessionGOOS = "linux"

func TestLoadSession_MissingFileReturnsDefaults(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	got := LoadSession(testSessionGOOS)
	assert.Equal(t, DefaultSessionState(), got)
}

func TestLoadSession_MalformedJSONReturnsDefaults(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)

	target := SessionPath(testSessionGOOS)
	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
	require.NoError(t, os.WriteFile(target, []byte("{not valid json"), 0o600))

	got := LoadSession(testSessionGOOS)
	assert.Equal(t, DefaultSessionState(), got)
}

func TestLoadSession_EmptyObjectPreservesDefaultVolume(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)

	target := SessionPath(testSessionGOOS)
	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
	require.NoError(t, os.WriteFile(target, []byte("{}"), 0o600))

	got := LoadSession(testSessionGOOS)
	assert.Equal(t, DefaultVolume, got.Volume)
	assert.Equal(t, RepeatOff, got.Repeat)
}

func TestLoadSession_ExplicitZeroVolumePreserved(t *testing.T) {
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)

	target := SessionPath(testSessionGOOS)
	require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o755))
	require.NoError(t, os.WriteFile(target, []byte(`{"volume": 0, "muted": true}`), 0o600))

	got := LoadSession(testSessionGOOS)
	assert.Equal(t, MinVolume, got.Volume)
	assert.True(t, got.Muted)
}

func TestSaveAndLoadSession_RoundTrip(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	want := SessionState{
		Volume:          75,
		Muted:           true,
		Shuffle:         true,
		Repeat:          RepeatOne,
		LastLofiStation: "lofi-girl",
	}
	require.NoError(t, SaveSession(testSessionGOOS, want))

	got := LoadSession(testSessionGOOS)
	assert.Equal(t, want, got)
}

func TestParseRepeatMode(t *testing.T) {
	assert.Equal(t, RepeatOff, ParseRepeatMode(""))
	assert.Equal(t, RepeatOff, ParseRepeatMode("bogus"))
	assert.Equal(t, RepeatAll, ParseRepeatMode(" ALL "))
	assert.Equal(t, RepeatOne, ParseRepeatMode("One"))
	assert.Equal(t, RepeatOff, ParseRepeatMode("off"))
}

func TestNormalizeSessionState_ClampsAndNormalizes(t *testing.T) {
	low := NormalizeSessionState(SessionState{Volume: -10, Repeat: RepeatMode("bogus"), LastLofiStation: "  chill  "})
	assert.Equal(t, MinVolume, low.Volume)
	assert.Equal(t, RepeatOff, low.Repeat)
	assert.Equal(t, "chill", low.LastLofiStation)

	high := NormalizeSessionState(SessionState{Volume: 150, Repeat: RepeatMode(" ALL ")})
	assert.Equal(t, MaxVolume, high.Volume)
	assert.Equal(t, RepeatAll, high.Repeat)
}

func TestSaveSession_AtomicOverwriteLeavesNoTempFiles(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	require.NoError(t, SaveSession(testSessionGOOS, SessionState{Volume: 60, Repeat: RepeatAll}))
	require.NoError(t, SaveSession(testSessionGOOS, SessionState{Volume: 45, Repeat: RepeatOne}))

	stateDir := filepath.Dir(SessionPath(testSessionGOOS))
	entries, err := os.ReadDir(stateDir)
	require.NoError(t, err)
	for _, entry := range entries {
		assert.False(t, strings.HasPrefix(entry.Name(), "session-") && strings.HasSuffix(entry.Name(), ".tmp"),
			"unexpected temp file left behind: %s", entry.Name())
	}

	got := LoadSession(testSessionGOOS)
	assert.Equal(t, 45, got.Volume)
	assert.Equal(t, RepeatOne, got.Repeat)
}
