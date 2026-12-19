package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
)

const (
	testTrackID    = "track123"
	testTrackTitle = "Blinding Lights"
	testPlaylistID = "PL1"
)

func TestForegroundModel_CreatePlaylistModal(t *testing.T) {
	foreground := NewForegroundModel()

	model, _ := foreground.Update(types.OpenModalMsg{ModalType: types.ModalTypeCreatePlaylist})
	foreground = model.(*ForegroundModel)

	if foreground.ActiveModal != types.ModalTypeCreatePlaylist {
		t.Fatalf("expected ActiveModal to be ModalTypeCreatePlaylist, got %v", foreground.ActiveModal)
	}
	if foreground.FocusIndex != FieldTitle {
		t.Fatalf("expected initial FocusIndex to be FieldTitle, got %v", foreground.FocusIndex)
	}

	view := foreground.View()
	if view == "" {
		t.Fatalf("expected non-empty view when modal is active")
	}

	model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyTab})
	foreground = model.(*ForegroundModel)
	if foreground.FocusIndex != FieldDescription {
		t.Fatalf("expected FocusIndex to be FieldDescription after Tab, got %v", foreground.FocusIndex)
	}

	model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyTab})
	foreground = model.(*ForegroundModel)
	if foreground.FocusIndex != FieldPrivacy {
		t.Fatalf("expected FocusIndex to be FieldPrivacy after second Tab, got %v", foreground.FocusIndex)
	}

	model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
	foreground = model.(*ForegroundModel)
	if foreground.PrivacyOptions[foreground.PrivacyIndex] != "PUBLIC" {
		t.Fatalf("expected Privacy status to be PUBLIC after Space, got %s", foreground.PrivacyOptions[foreground.PrivacyIndex])
	}

	model, cmd := foreground.Update(tea.KeyMsg{Type: tea.KeyEsc})
	foreground = model.(*ForegroundModel)
	if foreground.ActiveModal != types.ModalTypeNone {
		t.Fatalf("expected ActiveModal to be ModalTypeNone after Esc, got %v", foreground.ActiveModal)
	}
	if cmd == nil {
		t.Fatalf("expected CloseModalMsg command on Esc")
	}
}

func TestForegroundModel_AddToPlaylistModal(t *testing.T) {
	foreground := NewForegroundModel()

	model, _ := foreground.Update(types.OpenAddToPlaylistLoadingMsg{
		TrackID:    testTrackID,
		TrackTitle: testTrackTitle,
	})
	foreground = model.(*ForegroundModel)

	if foreground.ActiveModal != types.ModalTypePlaylistManagement || !foreground.IsLoading {
		t.Fatalf("expected ModalTypePlaylistManagement with IsLoading=true")
	}

	loadingView := foreground.View()
	if loadingView == "" {
		t.Fatalf("expected non-empty loading view")
	}

	pls := []*musicpb.Playlist{
		{PlaylistId: testPlaylistID, Title: "Chill Vibes", Count: 10},
		{PlaylistId: "PL2", Title: "Workout Hits", Count: 25},
	}

	model, _ = foreground.Update(types.OpenAddToPlaylistModalMsg{
		TrackID:    testTrackID,
		TrackTitle: testTrackTitle,
		Playlists:  pls,
	})
	foreground = model.(*ForegroundModel)

	if foreground.IsLoading {
		t.Fatalf("expected IsLoading=false after playlists arrive")
	}

	model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyDown})
	foreground = model.(*ForegroundModel)
	if foreground.PlaylistSelectIndex != 1 {
		t.Fatalf("expected PlaylistSelectIndex to be 1 after Down, got %d", foreground.PlaylistSelectIndex)
	}

	model, cmd := foreground.Update(tea.KeyMsg{Type: tea.KeyEnter})
	foreground = model.(*ForegroundModel)
	if !foreground.IsSubmitting {
		t.Fatalf("expected IsSubmitting to be true on Enter")
	}
	if cmd == nil {
		t.Fatalf("expected command on Enter")
	}

	model, _ = foreground.Update(types.AddToPlaylistResponseMsg{Success: true})
	foreground = model.(*ForegroundModel)
	if foreground.ActiveModal != types.ModalTypeNone {
		t.Fatalf("expected modal to close on Success, got %v", foreground.ActiveModal)
	}
}

func TestForegroundModel_DuplicateConfirmModal(t *testing.T) {
	foreground := NewForegroundModel()

	model, _ := foreground.Update(types.PromptDuplicateConfirmMsg{
		PlaylistID:   testPlaylistID,
		PlaylistName: "Chill Vibes",
		TrackID:      testTrackID,
		TrackTitle:   testTrackTitle,
	})
	foreground = model.(*ForegroundModel)

	if foreground.ActiveModal != types.ModalTypeDuplicateConfirm {
		t.Fatalf("expected ModalTypeDuplicateConfirm, got %v", foreground.ActiveModal)
	}

	view := foreground.View()
	if view == "" {
		t.Fatalf("expected non-empty view for DuplicateConfirm modal")
	}

	model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyRight})
	foreground = model.(*ForegroundModel)
	if foreground.ConfirmDuplicateIndex != 1 {
		t.Fatalf("expected ConfirmDuplicateIndex to be 1 (No), got %d", foreground.ConfirmDuplicateIndex)
	}
}

func TestForegroundModel_HelpModal(t *testing.T) {
	foreground := NewForegroundModel()

	model, _ := foreground.Update(types.OpenModalMsg{ModalType: types.ModalTypeHelp})
	foreground = model.(*ForegroundModel)
	if foreground.ActiveModal != types.ModalTypeHelp {
		t.Fatalf("expected ModalTypeHelp, got %v", foreground.ActiveModal)
	}

	view := foreground.View()
	if !strings.Contains(view, "Keyboard Shortcuts") || !strings.Contains(view, "Space") || !strings.Contains(view, "Ctrl+t") {
		t.Fatalf("expected shortcuts content in help modal, got %q", view)
	}

	for _, closeKey := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune{'?'}},
		{Type: tea.KeyRunes, Runes: []rune{'q'}},
		{Type: tea.KeyEsc},
	} {
		model, _ = foreground.Update(types.OpenModalMsg{ModalType: types.ModalTypeHelp})
		foreground = model.(*ForegroundModel)
		model, cmd := foreground.Update(closeKey)
		foreground = model.(*ForegroundModel)
		if foreground.ActiveModal != types.ModalTypeNone {
			t.Fatalf("expected help modal closed on %q, got %v", closeKey.String(), foreground.ActiveModal)
		}
		if cmd == nil {
			t.Fatalf("expected CloseModalMsg cmd on %q", closeKey.String())
		}
		msg, ok := cmd().(types.CloseModalMsg)
		if !ok || msg.ModalType != types.ModalTypeHelp {
			t.Fatalf("expected CloseModalMsg{ModalTypeHelp}, got %#v", msg)
		}
	}
}

func TestForegroundModel_HelpModalFitsAndScrollsInSmallTerminal(t *testing.T) {
	foreground := NewForegroundModel()
	model, _ := foreground.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	foreground = model.(*ForegroundModel)

	model, _ = foreground.Update(types.OpenModalMsg{ModalType: types.ModalTypeHelp})
	foreground = model.(*ForegroundModel)

	view := foreground.View()
	lines := strings.Split(view, "\n")
	if len(lines) > 24 {
		t.Fatalf("help modal height = %d lines, want <= 24", len(lines))
	}
	if !strings.Contains(view, "Keyboard Shortcuts") || !strings.Contains(view, "Navigation & Focus") {
		t.Fatalf("expected top header and Navigation section visible at scroll 0, got %q", view)
	}
	if !strings.Contains(view, "scroll") {
		t.Fatalf("expected scroll hint when help modal overflows, got %q", view)
	}

	for range 40 {
		model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
		foreground = model.(*ForegroundModel)
	}
	scrolled := foreground.View()
	if !strings.Contains(scrolled, "Toggle help / Quit") {
		t.Fatalf("expected bottom shortcut visible after scrolling down, got %q", scrolled)
	}
	if foreground.HelpScrollOffset != foreground.maxHelpScrollOffset() {
		t.Fatalf("HelpScrollOffset = %d, want clamped %d", foreground.HelpScrollOffset, foreground.maxHelpScrollOffset())
	}

	for range 40 {
		model, _ = foreground.Update(tea.KeyMsg{Type: tea.KeyUp})
		foreground = model.(*ForegroundModel)
	}
	if foreground.HelpScrollOffset != 0 {
		t.Fatalf("HelpScrollOffset after scrolling up = %d, want 0", foreground.HelpScrollOffset)
	}
}
