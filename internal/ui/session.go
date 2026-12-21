package ui

import (
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/kumneger0/yt-tracks/internal/types"
)

// SessionPersister serializes asynchronous session writes and flushes pending state on exit.
type SessionPersister struct {
	mu          sync.Mutex
	saveFn      func(config.SessionState)
	seq         uint64
	lastApplied uint64
	latestState config.SessionState
	dirty       bool
}

// NewSessionPersister constructs a SessionPersister; returns nil when saveFn is nil.
func NewSessionPersister(saveFn func(config.SessionState)) *SessionPersister {
	if saveFn == nil {
		return nil
	}
	return &SessionPersister{saveFn: saveFn}
}

func (p *SessionPersister) Schedule(state config.SessionState) tea.Cmd {
	if p == nil || p.saveFn == nil {
		return nil
	}
	p.mu.Lock()
	p.seq++
	seq := p.seq
	p.latestState = state
	p.dirty = true
	p.mu.Unlock()

	return func() tea.Msg {
		p.mu.Lock()
		defer p.mu.Unlock()
		if seq <= p.lastApplied {
			return nil
		}
		p.saveFn(state)
		p.lastApplied = seq
		if seq >= p.seq {
			p.dirty = false
		}
		return nil
	}
}

func (p *SessionPersister) Flush() {
	if p == nil || p.saveFn == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.dirty {
		return
	}
	p.saveFn(p.latestState)
	p.lastApplied = p.seq
	p.dirty = false
}

func (r RepeatMode) toConfig() config.RepeatMode {
	switch r {
	case RepeatAll:
		return config.RepeatAll
	case RepeatOne:
		return config.RepeatOne
	default:
		return config.RepeatOff
	}
}

func (r RepeatMode) String() string {
	return string(r.toConfig())
}

func RepeatModeFromConfig(mode config.RepeatMode) RepeatMode {
	switch config.ParseRepeatMode(string(mode)) {
	case config.RepeatAll:
		return RepeatAll
	case config.RepeatOne:
		return RepeatOne
	default:
		return RepeatOff
	}
}

func (m *Model) sessionState() config.SessionState {
	return config.SessionState{
		Volume:          m.currentVolume(),
		Muted:           m.IsMuted,
		Shuffle:         m.ShuffleEnabled,
		Repeat:          m.RepeatMode.toConfig(),
		LastLofiStation: m.LastLofiStation,
	}
}

func (m *Model) persistSessionCmd() tea.Cmd {
	return m.SessionPersister.Schedule(m.sessionState())
}

func (m *Model) recordLofiStation(selectedMusic types.PlaylistTrackObject) tea.Cmd {
	stationID, ok := lofi.StationIDFromTrack(selectedMusic)
	if !ok || stationID == m.LastLofiStation {
		return nil
	}
	m.LastLofiStation = stationID
	return m.persistSessionCmd()
}
