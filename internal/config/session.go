package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	sessionFileName = "session.json"

	DefaultVolume = 100
	MinVolume     = 0
	MaxVolume     = 100
)

// RepeatMode represents the persisted repeat playback mode.
type RepeatMode string

const (
	RepeatOff RepeatMode = "off"
	RepeatAll RepeatMode = "all"
	RepeatOne RepeatMode = "one"
)

// ParseRepeatMode normalizes a raw repeat string into a valid RepeatMode.
func ParseRepeatMode(raw string) RepeatMode {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(RepeatAll):
		return RepeatAll
	case string(RepeatOne):
		return RepeatOne
	default:
		return RepeatOff
	}
}

// ClampVolume constrains volume to the supported [MinVolume, MaxVolume] range.
func ClampVolume(volume int) int {
	return min(max(volume, MinVolume), MaxVolume)
}

var sessionSaveMu sync.Mutex

// SessionState stores lightweight playback preferences persisted between runs.
type SessionState struct {
	Volume          int        `json:"volume"`
	Muted           bool       `json:"muted"`
	Shuffle         bool       `json:"shuffle"`
	Repeat          RepeatMode `json:"repeat"`
	LastLofiStation string     `json:"last_lofi_station,omitempty"`
}

func DefaultSessionState() SessionState {
	return SessionState{
		Volume: DefaultVolume,
		Repeat: RepeatOff,
	}
}

func SessionPath(goos string) string {
	return filepath.Join(GetStateDir(goos), sessionFileName)
}

func NormalizeSessionState(state SessionState) SessionState {
	state.Volume = ClampVolume(state.Volume)
	state.Repeat = ParseRepeatMode(string(state.Repeat))
	state.LastLofiStation = strings.TrimSpace(state.LastLofiStation)
	return state
}

func LoadSession(goos string) SessionState {
	data, err := os.ReadFile(SessionPath(goos))
	if err != nil {
		return DefaultSessionState()
	}
	state := DefaultSessionState()
	if err := json.Unmarshal(data, &state); err != nil {
		return DefaultSessionState()
	}
	return NormalizeSessionState(state)
}

func SaveSession(goos string, state SessionState) error {
	sessionSaveMu.Lock()
	defer sessionSaveMu.Unlock()

	normalized := NormalizeSessionState(state)
	payload, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal session state: %w", err)
	}
	payload = append(payload, '\n')

	targetPath := SessionPath(goos)
	stateDir := filepath.Dir(targetPath)
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}

	tmpFile, err := os.CreateTemp(stateDir, "session-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp session file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := func() {
		_ = os.Remove(tmpPath)
	}

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		cleanupTmp()
		return fmt.Errorf("chmod temp session file: %w", err)
	}
	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		cleanupTmp()
		return fmt.Errorf("write temp session file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		cleanupTmp()
		return fmt.Errorf("close temp session file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		cleanupTmp()
		return fmt.Errorf("rename session file: %w", err)
	}
	return nil
}
