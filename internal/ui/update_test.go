package ui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/godbus/dbus/v5"
	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/gen/genconnect"
	"github.com/kumneger0/yt-tracks/internal/queue"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/kumneger0/yt-tracks/internal/youtube"
	"go.dalton.dog/bubbleup"
)

const (
	testVideoID1       = "vid1"
	testSongID1        = "song1"
	currentSong        = "Current Song"
	currentVideoID     = "current-video"
	watchTrack1        = "Watch Track 1"
	watchTrack2        = "Watch Track 2"
	watchVideoID1      = "watch1"
	watchVideoID2      = "watch2"
	currentTrackID     = "current"
	testSongTitle      = "Test Song"
	fallbackTrackTitle = "Fallback Track"
)

func newTestModel() Model {
	model := Model{
		FocusedOn:    SideView,
		MainViewMode: HomePageMode,
		Alert:        *bubbleup.NewAlertModel(80, false, 5*time.Second),
		Width:        120,
		Height:       40,
	}
	dims := CalculateLayoutDimensions(&model)
	delegate := CustomDelegate{Model: &model}
	model.SideBarList = list.New(nil, delegate, dims.SidebarWidth, dims.ContentHeight)
	model.SelectedPlayListItems = list.New(nil, delegate, dims.MainWidth, dims.ContentHeight)
	model.HomePageList = list.New(nil, delegate, dims.MainWidth, dims.ContentHeight)
	model.SearchResult = list.New(nil, delegate, dims.MainWidth, dims.ContentHeight)
	model.RelatedList = list.New(nil, delegate, dims.SidebarWidth, dims.ContentHeight)
	model.QueueList = list.New(nil, delegate, dims.SidebarWidth, dims.ContentHeight)
	model.Queue = queue.NewRingQueue()
	model.Search = textinput.New()
	return model
}

func TestUpdate_WindowSizeMsg(t *testing.T) {
	model := newTestModel()
	msg := tea.WindowSizeMsg{Width: 120, Height: 40}

	result, _ := model.Update(msg)
	updated := result.(Model)

	if updated.Width != 116 {
		t.Errorf("Width: want 116, got %d", updated.Width)
	}
	if updated.Height != 36 {
		t.Errorf("Height: want 36, got %d", updated.Height)
	}
	if updated.LibraryWidth == 0 {
		t.Error("LibraryWidth was not set")
	}
	if updated.MainViewWidth == 0 {
		t.Error("MainViewWidth was not set")
	}
}

func TestUpdate_SearchingMsg(t *testing.T) {
	model := newTestModel()
	model.IsSearchLoading = false

	result, _ := model.Update(types.SearchingMsg{})
	updated := result.(Model)

	if !updated.IsSearchLoading {
		t.Error("IsSearchLoading should be true after SearchingMsg")
	}
}

func TestUpdate_PlayedSecondsUpdateMsg_NilTrack(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = nil

	result, _ := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 42.0})
	updated := result.(Model)

	if updated.PlayedSeconds != 0 {
		t.Errorf("PlayedSeconds: want 0, got %f", updated.PlayedSeconds)
	}
}

func TestUpdate_PlayedSecondsUpdateMsg_UpdatesSeconds(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{DurationSeconds: 200},
		},
	}

	result, _ := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 55.5})
	updated := result.(Model)

	if updated.PlayedSeconds != 55.5 {
		t.Errorf("PlayedSeconds: want 55.5, got %f", updated.PlayedSeconds)
	}
}

func TestUpdate_LikeUnlikeTrackMsg(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		isLiked: false,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: testVideoID1, Title: testSongTitle},
		},
	}

	result, cmd := model.Update(types.LikeUnlikeTrackResponseMsg{
		TrackID:    testVideoID1,
		TrackTitle: testSongTitle,
		Liked:      true,
	})
	updated := result.(Model)

	if !updated.SelectedTrack.isLiked {
		t.Error("track should be liked after LikeUnlikeTrackMsg{Like: true}")
	}
	if cmd == nil {
		t.Fatal("expected alert cmd when liking a track")
	}

	alertResult, _ := updated.Update(cmd())
	withAlert := alertResult.(Model)
	if !strings.Contains(withAlert.View(), `Added "`+testSongTitle+`" to liked songs`) {
		t.Errorf("expected View to contain liked toast, got %q", withAlert.View())
	}

	unlikeResult, unlikeCmd := withAlert.Update(types.LikeUnlikeTrackResponseMsg{
		TrackID:    testVideoID1,
		TrackTitle: testSongTitle,
		Liked:      false,
	})
	unliked := unlikeResult.(Model)
	if unliked.SelectedTrack.isLiked {
		t.Error("track should be unliked after LikeUnlikeTrackMsg{Liked: false}")
	}
	if unlikeCmd == nil {
		t.Fatal("expected alert cmd when unliking a track")
	}

	unlikedAlertResult, _ := unliked.Update(unlikeCmd())
	withUnlikeAlert := unlikedAlertResult.(Model)
	if !strings.Contains(withUnlikeAlert.View(), `Removed "`+testSongTitle+`" from liked songs`) {
		t.Errorf("expected View to contain unliked toast, got %q", withUnlikeAlert.View())
	}
}

func TestUpdate_LikeUnlikeTrackMsg_TitleFallbackAndError(t *testing.T) {
	t.Parallel()

	t.Run("fallback to SelectedTrack title on matching ID", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.SelectedTrack = &SelectedTrack{
			isLiked: false,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: testVideoID1, Title: fallbackTrackTitle},
			},
		}

		matchingResult, matchingCmd := model.Update(types.LikeUnlikeTrackResponseMsg{
			TrackID: testVideoID1,
			Liked:   true,
		})
		matchingModel := matchingResult.(Model)
		if matchingCmd == nil {
			t.Fatal("expected alert cmd when TrackTitle is empty on matching track")
		}
		matchingAlertRes, _ := matchingModel.Update(matchingCmd())
		if !strings.Contains(matchingAlertRes.(Model).View(), `Added "`+fallbackTrackTitle+`" to liked songs`) {
			t.Errorf("expected fallback track title in toast, got %q", matchingAlertRes.(Model).View())
		}
	})

	t.Run("generic message when TrackTitle empty and TrackID differs", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.SelectedTrack = &SelectedTrack{
			isLiked: false,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: testVideoID1, Title: fallbackTrackTitle},
			},
		}

		otherResult, otherCmd := model.Update(types.LikeUnlikeTrackResponseMsg{
			TrackID: "other",
			Liked:   false,
		})
		otherModel := otherResult.(Model)
		if otherModel.SelectedTrack.isLiked {
			t.Error("track should remain unliked when TrackID doesn't match")
		}
		if otherCmd == nil {
			t.Fatal("expected generic alert cmd when TrackTitle is empty and TrackID differs")
		}
		otherAlertRes, _ := otherModel.Update(otherCmd())
		if !strings.Contains(otherAlertRes.(Model).View(), "Removed song from liked songs") {
			t.Errorf("expected generic unlike toast, got %q", otherAlertRes.(Model).View())
		}
	})

	t.Run("error keeps isLiked unchanged and shows error toast", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.SelectedTrack = &SelectedTrack{
			isLiked: false,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: testVideoID1, Title: fallbackTrackTitle},
			},
		}

		errResult, errCmd := model.Update(types.LikeUnlikeTrackResponseMsg{
			TrackID: testVideoID1,
			Liked:   true,
			Err:     errors.New("rate failed"),
		})
		errModel := errResult.(Model)
		if errModel.SelectedTrack.isLiked {
			t.Error("isLiked should remain unchanged on error")
		}
		if errCmd == nil {
			t.Fatal("expected error alert cmd when Err != nil")
		}
		errAlertRes, _ := errModel.Update(errCmd())
		if !strings.Contains(errAlertRes.(Model).View(), "rate failed") {
			t.Errorf("expected error toast in View, got %q", errAlertRes.(Model).View())
		}
	})
}

func TestUpdate_LikeKey_IgnoredInSearchBar(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = SearchBar
	model.Search.Focus()
	model.SelectedTrack = &SelectedTrack{
		isLiked: false,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: testVideoID1, Title: "Playing Track"},
		},
	}

	res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	updated := res.(Model)
	if updated.Search.Value() != "l" {
		t.Errorf("Search input value = %q, want %q", updated.Search.Value(), "l")
	}

	_, likeCmd := model.handleLikeTrack()
	if likeCmd != nil {
		t.Fatal("expected handleLikeTrack to return nil cmd when SearchBar is focused")
	}
}

func TestUpdate_LikeUnlikeTrackMsg_DifferentID(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		isLiked: false,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: testVideoID1},
		},
	}

	result, _ := model.Update(types.LikeUnlikeTrackResponseMsg{TrackID: "other", Liked: true})
	updated := result.(Model)

	if updated.SelectedTrack.isLiked {
		t.Error("track should remain unliked when TrackID doesn't match")
	}
}

func TestUpdate_CheckUserSavedTrackMsg(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		isLiked: false,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: testVideoID1},
		},
	}

	result, _ := model.Update(types.CheckUserSavedTrackResponseMsg{VideoID: testVideoID1, Saved: true})
	updated := result.(Model)

	if !updated.SelectedTrack.isLiked {
		t.Error("isLiked should be true after CheckUserSavedTrackResponseMsg{Saved: true}")
	}
}

func TestUpdate_HomePageResponseMsg_Success(t *testing.T) {
	model := newTestModel()
	model.IsSearchLoading = true

	resp := &musicpb.GetHomePageResponse{
		Sections: []*musicpb.HomePageSection{
			{Title: "Quick picks"},
			{Title: "Listen again"},
		},
	}

	result, _ := model.Update(types.HomePageResponseMsg{Response: resp})
	updated := result.(Model)

	if updated.IsSearchLoading {
		t.Error("IsSearchLoading should be false after HomePageResponseMsg")
	}
	if updated.MainViewMode != HomePageMode {
		t.Errorf("MainViewMode: want %q, got %q", HomePageMode, updated.MainViewMode)
	}
	if updated.HomePageViewMode != HomePageSectionView {
		t.Errorf("HomePageViewMode: want HomePageSectionView, got %d", updated.HomePageViewMode)
	}
	if updated.HomePageData == nil {
		t.Fatal("HomePageData should not be nil")
	}
	items := updated.HomePageList.Items()
	if len(items) != 2 {
		t.Fatalf("HomePageList items: want 2, got %d", len(items))
	}
}

func TestUpdate_HomePageResponseMsg_Error(t *testing.T) {
	model := newTestModel()
	model.IsSearchLoading = true

	result, cmd := model.Update(types.HomePageResponseMsg{Err: errors.New("network down")})
	updated := result.(Model)

	if updated.IsSearchLoading {
		t.Error("IsSearchLoading should be false on error")
	}
	if cmd == nil {
		t.Error("cmd should not be nil (alert batch)")
	}
	if updated.HomePageNotice == "" {
		t.Error("expected HomePageNotice to be populated on error")
	}
}

func TestUpdate_HomePageResponseMsg_EmptyAndRegionNotice(t *testing.T) {
	t.Parallel()

	t.Run("empty sections show VPN notice in Home view and clear on retry", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.IsSearchLoading = true

		res, _ := model.Update(types.HomePageResponseMsg{Response: &musicpb.GetHomePageResponse{}})
		updated := res.(Model)
		if updated.HomePageNotice != homePageRegionNotice {
			t.Fatalf("HomePageNotice = %q, want %q", updated.HomePageNotice, homePageRegionNotice)
		}
		if view := updated.View(); !strings.Contains(view, "not be available in your region") {
			t.Fatalf("expected region notice in View(), got %q", view)
		}

		res, _ = updated.Update(types.HomePageResponseMsg{
			Response: &musicpb.GetHomePageResponse{
				Sections: []*musicpb.HomePageSection{{Title: "Quick picks"}},
			},
		})
		retried := res.(Model)
		if retried.HomePageNotice != "" {
			t.Fatalf("expected HomePageNotice cleared after non-empty response, got %q", retried.HomePageNotice)
		}
	})

	t.Run("region error shows VPN notice", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		res, cmd := model.Update(types.HomePageResponseMsg{Err: errors.New("YouTube Music is not available in your country")})
		updated := res.(Model)
		if cmd == nil {
			t.Fatal("expected alert cmd on region error")
		}
		if updated.HomePageNotice != homePageRegionNotice {
			t.Fatalf("HomePageNotice = %q, want %q", updated.HomePageNotice, homePageRegionNotice)
		}
	})
}

func TestUpdate_LyricsMsg_NoLyrics(t *testing.T) {
	model := newTestModel()
	model.CurrentLyrics = &musicpb.GetLyricsResponse{}

	result, _ := model.Update(types.LyricsMsg{LyricsResponse: nil})
	updated := result.(Model)

	if updated.CurrentLyrics != nil {
		t.Error("CurrentLyrics should be nil when no lyrics found")
	}
}

func TestUpdate_LyricsMsg_WithLyrics(t *testing.T) {
	model := newTestModel()

	lyrics := &musicpb.GetLyricsResponse{
		Lyrics: "Hello world",
	}

	result, _ := model.Update(types.LyricsMsg{LyricsResponse: lyrics})
	updated := result.(Model)

	if updated.CurrentLyrics == nil {
		t.Fatal("CurrentLyrics should not be nil")
	}
	if updated.CurrentLyrics.Lyrics != "Hello world" {
		t.Errorf("Lyrics: want %q, got %q", "Hello world", updated.CurrentLyrics.Lyrics)
	}
}

func TestUpdate_LyricsMsg_CanceledErrorSuppressed(t *testing.T) {
	model := newTestModel()

	res, cmd := model.Update(types.LyricsMsg{Err: context.Canceled})
	_ = res.(Model)

	if cmd != nil {
		t.Errorf("expected nil cmd for context.Canceled LyricsMsg, got %v", cmd)
	}
}

func TestFormatUserError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "nil error",
			err:  nil,
			want: "",
		},
		{
			name: "context deadline exceeded",
			err:  context.DeadlineExceeded,
			want: timeoutErrorMessage,
		},
		{
			name: "os deadline exceeded",
			err:  os.ErrDeadlineExceeded,
			want: timeoutErrorMessage,
		},
		{
			name: "connect deadline exceeded",
			err:  connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded),
			want: timeoutErrorMessage,
		},
		{
			name: "wrapped deadline exceeded text",
			err:  errors.New("deadline_exceeded: context deadline exceeded"),
			want: timeoutErrorMessage,
		},
		{
			name: "regular error unchanged",
			err:  errors.New("network unreachable"),
			want: "network unreachable",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			if got := formatUserError(testCase.err); got != testCase.want {
				t.Fatalf("formatUserError(%v) = %q, want %q", testCase.err, got, testCase.want)
			}
		})
	}
}

func TestUpdate_LyricsMsg_DeadlineExceededShowsFriendlyMessage(t *testing.T) {
	model := newTestModel()
	model.LyricsView.Width = 80
	model.LyricsView.Height = 20

	res, cmd := model.Update(types.LyricsMsg{
		Err: connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded),
	})
	updated := res.(Model)

	if cmd == nil {
		t.Fatal("expected non-nil alert cmd on deadline exceeded")
	}
	view := updated.LyricsView.View()
	if !strings.Contains(view, timeoutErrorMessage) {
		t.Fatalf("expected LyricsView to contain %q, got %q", timeoutErrorMessage, view)
	}
	if strings.Contains(view, "context deadline exceeded") || strings.Contains(view, "deadline_exceeded") {
		t.Fatalf("expected raw deadline text to be hidden in LyricsView, got %q", view)
	}
}

func TestUpdate_GetLibraryMsg_Error(t *testing.T) {
	model := newTestModel()
	model.IsSearchLoading = true

	result, cmd := model.Update(types.GetLibraryMsg{Err: errors.New("auth failed")})
	updated := result.(Model)

	if updated.IsSearchLoading {
		t.Error("IsSearchLoading should be false on error")
	}
	if cmd == nil {
		t.Error("cmd should not be nil (alert)")
	}
}

func TestUpdate_KeyMsg_Quit(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView

	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})

	if cmd == nil {
		t.Fatal("cmd should not be nil after quit key")
	}
}

func TestUpdate_KeyMsg_TabCyclesFocus(t *testing.T) {
	tests := []struct {
		name     string
		start    FocusedOn
		key      tea.KeyType
		wantNext FocusedOn
	}{
		{"SideView->tab->MainView", SideView, tea.KeyTab, MainView},
		{"MainView->tab->QueueList", MainView, tea.KeyTab, QueueList},
		{"QueueList->tab->Player", QueueList, tea.KeyTab, Player},
		{"Player->tab->SideView", Player, tea.KeyTab, SideView},
		{"MainView->shift+tab->SideView", MainView, tea.KeyShiftTab, SideView},
		{"Player->shift+tab->QueueList", Player, tea.KeyShiftTab, QueueList},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			model := newTestModel()
			model.FocusedOn = testCase.start
			result, _ := model.Update(tea.KeyMsg{Type: testCase.key})
			updated := result.(Model)
			if updated.FocusedOn != testCase.wantNext {
				t.Errorf("FocusedOn: want %q, got %q", testCase.wantNext, updated.FocusedOn)
			}
		})
	}
}

func TestUpdate_KeyMsg_CtrlK_OpensSearchBar(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	updated := result.(Model)

	if updated.FocusedOn != SearchBar {
		t.Errorf("FocusedOn: want SearchBar, got %q", updated.FocusedOn)
	}
}

func TestUpdate_KeyMsg_CtrlQ_TogglesRightColumn(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlQ})
	updated := result.(Model)

	if updated.RightColumnMode == RightColumnQueue {
		t.Error("RightColumnMode should have toggled away from RightColumnQueue")
	}
}

func TestUpdate_LyricsView_JKScrolling(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = LyricsMode
	model.LyricsView.SetContent("Line 1\nLine 2\nLine 3\nLine 4\nLine 5")

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})
	updated := result.(Model)
	if updated.MainViewMode != LyricsMode {
		t.Errorf("MainViewMode: want LyricsMode, got %v", updated.MainViewMode)
	}

	result2, _ := updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	updated2 := result2.(Model)
	if updated2.MainViewMode != LyricsMode {
		t.Errorf("MainViewMode: want LyricsMode, got %v", updated2.MainViewMode)
	}
}

func TestUpdate_QueueList_RemovalAndNavigation(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue

	trackObj := types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: testSongID1, Title: "Song 1"}}
	model.Queue = queue.NewRingQueue()
	model.Queue.AddTrack(&trackObj)
	model.SyncQueueList()
	model.QueueList.Select(1)

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	updated := result.(Model)
	if updated.Queue.Len() != 0 {
		t.Errorf("Queue items: want 0 after removal, got %d", updated.Queue.Len())
	}

	resultTab, _ := model.Update(tea.KeyMsg{Type: tea.KeyTab})
	updatedTab := resultTab.(Model)
	if updatedTab.FocusedOn != Player {
		t.Errorf("FocusedOn after tab: want Player, got %s", updatedTab.FocusedOn)
	}

	resultShiftTab, _ := model.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	updatedShiftTab := resultShiftTab.(Model)
	if updatedShiftTab.FocusedOn != MainView {
		t.Errorf("FocusedOn after shift+tab: want MainView, got %s", updatedShiftTab.FocusedOn)
	}
}

func TestUpdate_QueueList_MultiTrackRemovalAndPlayback(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue

	t1 := types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: testSongID1, Title: "Song 1"}}
	t2 := types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "song2", Title: "Song 2"}}
	t3 := types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "song3", Title: "Song 3"}}

	model.Queue = queue.NewRingQueue()
	model.Queue.AddTrack(&t1)
	model.Queue.AddTrack(&t2)
	model.Queue.AddTrack(&t3)
	model.SyncQueueList()

	// Select row 2 (which is track 2, since row 0 is header "Queue", row 1 is track 1, row 2 is track 2)
	model.QueueList.Select(2)

	// Press 'r' to remove selected row 2 (Song 2)
	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	updated := result.(Model)

	if updated.Queue.Len() != 2 {
		t.Fatalf("Queue items: want 2 after removal of middle track, got %d", updated.Queue.Len())
	}

	tracks := updated.Queue.AllTracks()
	if len(tracks) == 2 && (tracks[0].Track.VideoId != testSongID1 || tracks[1].Track.VideoId != "song3") {
		t.Errorf("Remaining tracks want [song1, song3], got [%s, %s]", tracks[0].Track.VideoId, tracks[1].Track.VideoId)
	}

	// Select row 1 (song1) and press Enter
	updated.QueueList.Select(1)
	resEnter, _ := updated.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mPlayed := resEnter.(Model)
	if mPlayed.SelectedTrack == nil || mPlayed.SelectedTrack.Track == nil || mPlayed.SelectedTrack.Track.VideoId != testSongID1 {
		t.Errorf("Played track: want song1, got %v", mPlayed.SelectedTrack)
	}
}

func TestUpdate_QueueList_ContextItemSelection(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnQueue

	t1 := &types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "ctx1", Title: "Context 1"}}
	t2 := &types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "ctx2", Title: "Context 2"}}
	t3 := &types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "ctx3", Title: "Context 3"}}

	model.SetPlaybackContext([]*types.PlaylistTrackObject{t1, t2, t3}, "My Playlist", 0)
	model.SyncQueueList()

	// Select row 2 in QueueList (row 0 is header "Next from My Playlist", row 1 is ctx1, row 2 is ctx2)
	model.QueueList.Select(2)

	resEnter, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mPlayed := resEnter.(Model)

	if mPlayed.PlaylistContextIndex != 1 {
		t.Errorf("PlaylistContextIndex: want 1 for ctx2, got %d", mPlayed.PlaylistContextIndex)
	}
	if mPlayed.SelectedTrack == nil || mPlayed.SelectedTrack.Track.VideoId != "ctx2" {
		t.Errorf("Played track: want ctx2, got %v", mPlayed.SelectedTrack)
	}
}

func TestUpdate_PlayerActions(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = Player
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: "v1", Title: "Test Song"},
		},
	}

	_, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})

	_, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})

	_, _ = model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})

	_, cmdLike := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	if cmdLike == nil {
		t.Error("cmdLike should not be nil when pressing 'l' on selected track")
	}

	resultLyrics, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	updatedLyrics := resultLyrics.(Model)
	if updatedLyrics.MainViewMode != LyricsMode {
		t.Errorf("MainViewMode after ctrl+l: want LyricsMode, got %v", updatedLyrics.MainViewMode)
	}
	if updatedLyrics.FocusedOn != MainView {
		t.Errorf("FocusedOn after ctrl+l: want MainView, got %s", updatedLyrics.FocusedOn)
	}
}

func TestUpdate_GlobalPlayPause(t *testing.T) {
	t.Parallel()

	for _, focus := range []FocusedOn{SideView, MainView, QueueList, Player} {
		t.Run("toggles play/pause from "+string(focus), func(t *testing.T) {
			t.Parallel()

			model := newTestModel()
			model.FocusedOn = focus
			player, playCalls, pauseCalls := newTestPlayerWithControls(true)
			model.PlayerProcess = player
			model.SelectedTrack = &SelectedTrack{
				PlaylistTrackObject: types.PlaylistTrackObject{
					Track: &musicpb.Song{VideoId: testVideoID1, Title: testSongTitle},
				},
			}

			res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
			paused := res.(Model)
			if *pauseCalls != 1 || !paused.isPaused {
				t.Fatalf("expected pause from %s: pauseCalls=%d isPaused=%v", focus, *pauseCalls, paused.isPaused)
			}

			res, _ = paused.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
			playing := res.(Model)
			if *playCalls != 1 || playing.isPaused {
				t.Fatalf("expected resume from %s: playCalls=%d isPaused=%v", focus, *playCalls, playing.isPaused)
			}
		})
	}

	t.Run("ignored when SearchBar is focused", func(t *testing.T) {
		t.Parallel()

		model := newTestModel()
		model.FocusedOn = SearchBar
		model.Search.Focus()
		player, _, pauseCalls := newTestPlayerWithControls(true)
		model.PlayerProcess = player
		model.SelectedTrack = &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: testVideoID1, Title: testSongTitle},
			},
		}

		res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
		updated := res.(Model)
		if *pauseCalls != 0 || updated.isPaused {
			t.Fatalf("expected Space ignored in SearchBar: pauseCalls=%d isPaused=%v", *pauseCalls, updated.isPaused)
		}
		if updated.Search.Value() != " " {
			t.Fatalf("expected Space typed into SearchBar, got %q", updated.Search.Value())
		}
	})
}

func TestUpdate_HelpModalKey(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = Player
	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if cmd == nil {
		t.Fatal("expected OpenModalMsg cmd when pressing ?")
	}
	msg, ok := cmd().(types.OpenModalMsg)
	if !ok || msg.ModalType != types.ModalTypeHelp {
		t.Fatalf("expected OpenModalMsg{ModalTypeHelp}, got %#v", msg)
	}

	searchModel := newTestModel()
	searchModel.FocusedOn = SearchBar
	searchModel.Search.Focus()
	res, searchCmd := searchModel.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	if searchCmd != nil {
		if m, isOpen := searchCmd().(types.OpenModalMsg); isOpen && m.ModalType == types.ModalTypeHelp {
			t.Fatal("expected ? not to open help modal while SearchBar is focused")
		}
	}
	if res.(Model).Search.Value() != "?" {
		t.Fatalf("expected ? typed into SearchBar, got %q", res.(Model).Search.Value())
	}
}

func TestUpdate_SearchBar_FocusSubmitCancel(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView

	resFocus, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	updatedFocus := resFocus.(Model)
	if updatedFocus.FocusedOn != SearchBar {
		t.Fatalf("FocusedOn: want SearchBar, got %s", updatedFocus.FocusedOn)
	}

	updatedFocus.Search.SetValue("Kendrick")

	_, cmdQ := updatedFocus.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmdQ != nil {
		msg := cmdQ()
		if msg == tea.Quit() {
			t.Error("q in SearchBar should not quit application")
		}
	}

	resCancel, _ := updatedFocus.Update(tea.KeyMsg{Type: tea.KeyEscape})
	updatedCancel := resCancel.(Model)
	if updatedCancel.FocusedOn == SearchBar {
		t.Errorf("FocusedOn after escape: should not be SearchBar, got %s", updatedCancel.FocusedOn)
	}

	resSubmit, cmdSubmit := updatedFocus.Update(tea.KeyMsg{Type: tea.KeyEnter})
	submittedModel := resSubmit.(Model)
	if cmdSubmit == nil {
		t.Error("cmdSubmit should not be nil when pressing enter in SearchBar")
	}
	if submittedModel.FocusedOn != MainView {
		t.Errorf("FocusedOn after enter: want %s, got %s", MainView, submittedModel.FocusedOn)
	}
	if submittedModel.Search.Focused() {
		t.Error("Search input should be blurred after submitting search")
	}
}

func TestUpdate_SongRelatedContent_ArtistSelection(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = QueueList
	model.RightColumnMode = RightColumnRelated

	artistItem := types.SongRelatedContentItem{
		SongRelatedContent: &musicpb.SongRelatedContent{
			Title:       "Kendrick Lamar",
			BrowseId:    "UCq3V-gFmAdGlc8c-1M8-g",
			ContentType: "artist",
			Subscribers: "10M",
		},
	}

	model.RelatedList = list.New([]list.Item{artistItem}, CustomDelegate{Model: &model}, 20, 10)

	_, cmd := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Error("cmd should not be nil when selecting related artist")
	}
}

func TestParseLRCTimestamp(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		wantMs int32
		wantOK bool
	}{
		{"1-digit fraction", "01:19.6", 79600, true},
		{"2-digit fraction", "00:19.67", 19670, true},
		{"3-digit fraction", "02:10.123", 130123, true},
		{"no fraction", "01:30", 90000, true},
		{"invalid format", "invalid", 0, false},
		{"invalid minutes", "xx:10.00", 0, false},
		{"invalid seconds", "01:yy.00", 0, false},
		{"negative minutes", "-01:10.00", 0, false},
		{"seconds equal to 60", "01:60.00", 0, false},
		{"seconds above 60", "01:75.00", 0, false},
		{"fraction longer than 3 digits", "01:10.1234", 0, false},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			gotMs, gotOK := parseLRCTimestamp(testCase.input)
			if gotOK != testCase.wantOK {
				t.Errorf("parseLRCTimestamp(%q) ok = %v, want %v", testCase.input, gotOK, testCase.wantOK)
			}
			if gotMs != testCase.wantMs {
				t.Errorf("parseLRCTimestamp(%q) ms = %d, want %d", testCase.input, gotMs, testCase.wantMs)
			}
		})
	}
}

func TestParseSyncedLyrics(t *testing.T) {
	synced := `[ar: Rick Astley]
[ti: Never Gonna Give You Up]
[00:19.67] Line 1
[00:23.56] Line 2
[00:27.92] Line 3
`
	lines := parseSyncedLyrics(synced)
	if len(lines) != 3 {
		t.Fatalf("parseSyncedLyrics lines length: want 3, got %d", len(lines))
	}

	if lines[0].Text != "Line 1" || lines[0].StartTime != 19670 || lines[0].EndTime != 23560 {
		t.Errorf("Line 0: got text=%q, start=%d, end=%d", lines[0].Text, lines[0].StartTime, lines[0].EndTime)
	}
	if lines[1].Text != "Line 2" || lines[1].StartTime != 23560 || lines[1].EndTime != 27920 {
		t.Errorf("Line 1: got text=%q, start=%d, end=%d", lines[1].Text, lines[1].StartTime, lines[1].EndTime)
	}
	if lines[2].Text != "Line 3" || lines[2].StartTime != 27920 || lines[2].EndTime != 0 {
		t.Errorf("Line 2 (last): got text=%q, start=%d, end=%d (want end=0)", lines[2].Text, lines[2].StartTime, lines[2].EndTime)
	}
}

func TestUpdate_WatchPlaylistItemsMsg_Error(t *testing.T) {
	model := newTestModel()

	result, cmd := model.Update(types.WatchPlaylistItemsMsg{Err: errors.New("fetch failed")})
	updated := result.(Model)

	if cmd == nil {
		t.Error("cmd should not be nil on error (alert expected)")
	}
	if updated.Queue.Len() != 0 {
		t.Errorf("Queue items: want 0 on error, got %d", updated.Queue.Len())
	}
}

func TestUpdate_WatchPlaylistItemsMsg_NilResponse(t *testing.T) {
	model := newTestModel()

	result, cmd := model.Update(types.WatchPlaylistItemsMsg{WatchPlaylistItems: nil})
	updated := result.(Model)

	if cmd != nil {
		t.Error("cmd should be nil when WatchPlaylistItems is nil")
	}
	if updated.Queue.Len() != 0 {
		t.Errorf("Queue items: want 0 on nil response, got %d", updated.Queue.Len())
	}
}

func TestUpdate_WatchPlaylistItemsMsg_AddsTracks(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: currentVideoID, Title: currentSong},
		},
	}

	watchResp := &musicpb.GetWatchPlaylistItemsResponse{
		Tracks: []*musicpb.Song{
			{VideoId: watchVideoID1, Title: watchTrack1},
			{VideoId: watchVideoID2, Title: watchTrack2},
			{VideoId: "watch3", Title: "Watch Track 3"},
		},
	}

	msg := types.WatchPlaylistItemsMsg{
		SourceID:           currentVideoID,
		WatchPlaylistItems: watchResp,
	}

	result, _ := model.Update(msg)
	updated := result.(Model)

	if len(updated.PlaybackContext) != 3 {
		t.Fatalf("Queue items: want 3, got %d", len(updated.PlaybackContext))
	}

	tracks := updated.PlaybackContext
	expectedIDs := []string{watchVideoID1, watchVideoID2, "watch3"}
	for i, id := range expectedIDs {
		if tracks[i].Track.VideoId != id {
			t.Errorf("Track %d: want VideoId %q, got %q", i, id, tracks[i].Track.VideoId)
		}
	}
}

func TestUpdate_WatchPlaylistItemsMsg_SourceMismatch(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: currentVideoID, Title: currentSong},
		},
	}

	watchResp := &musicpb.GetWatchPlaylistItemsResponse{
		Tracks: []*musicpb.Song{
			{VideoId: watchVideoID1, Title: watchTrack1},
		},
	}

	msg := types.WatchPlaylistItemsMsg{
		SourceID:           "different-video",
		WatchPlaylistItems: watchResp,
	}

	result, cmd := model.Update(msg)
	updated := result.(Model)

	if cmd != nil {
		t.Error("cmd should be nil when SourceID doesn't match current track")
	}
	if updated.Queue.Len() != 0 {
		t.Errorf("Queue items: want 0 on source mismatch, got %d", updated.Queue.Len())
	}
}

func TestUpdate_WatchPlaylistItemsMsg_NoSelectedTrack(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = nil

	watchResp := &musicpb.GetWatchPlaylistItemsResponse{
		Tracks: []*musicpb.Song{
			{VideoId: watchVideoID1, Title: watchTrack1},
			{VideoId: watchVideoID2, Title: watchTrack2},
		},
	}

	msg := types.WatchPlaylistItemsMsg{
		SourceID:           "some-video",
		WatchPlaylistItems: watchResp,
	}

	result, _ := model.Update(msg)
	updated := result.(Model)

	if len(updated.PlaybackContext) != 2 {
		t.Errorf("Queue items: want 2 when no selected track, got %d", len(updated.PlaybackContext))
	}
}

func TestUpdate_WatchPlaylistItemsMsg_EmptyTracks(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: currentVideoID, Title: currentSong},
		},
	}

	watchResp := &musicpb.GetWatchPlaylistItemsResponse{
		Tracks: []*musicpb.Song{},
	}

	msg := types.WatchPlaylistItemsMsg{
		SourceID:           currentVideoID,
		WatchPlaylistItems: watchResp,
	}

	result, _ := model.Update(msg)
	updated := result.(Model)

	if updated.Queue.Len() != 0 {
		t.Errorf("Queue items: want 0 with empty tracks, got %d", updated.Queue.Len())
	}
}

func TestUpdate_WatchPlaylistItemsMsg_AppendsToExistingQueue(t *testing.T) {
	model := newTestModel()
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: currentVideoID, Title: currentSong},
		},
	}

	existing := types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "existing1", Title: "Existing Track"}}
	model.Queue.AddTrack(&existing)
	model.SyncQueueList()

	watchResp := &musicpb.GetWatchPlaylistItemsResponse{
		Tracks: []*musicpb.Song{
			{VideoId: currentVideoID, Title: currentSong},
			{VideoId: watchVideoID1, Title: watchTrack1},
			{VideoId: watchVideoID2, Title: watchTrack2},
		},
	}

	msg := types.WatchPlaylistItemsMsg{
		SourceID:           currentVideoID,
		WatchPlaylistItems: watchResp,
	}

	result, _ := model.Update(msg)
	updated := result.(Model)
	model.SyncQueueList()

	items := updated.QueueList.Items()
	var tracks []*types.PlaylistTrackObject
	for _, item := range items {
		if track, ok := item.(types.PlaylistTrackObject); ok {
			tracks = append(tracks, &track)
		}
	}

	if len(tracks) != 3 {
		t.Fatalf("Queue items: want 3 (1 existing + 2 new), got %d", len(tracks))
	}

	if tracks[0].Track.VideoId != "existing1" {
		t.Errorf("Track 0: want existing1, got %q", tracks[0].Track.VideoId)
	}
	if tracks[1].Track.VideoId != watchVideoID1 {
		t.Errorf("Track 1: want watch1, got %q", tracks[1].Track.VideoId)
	}
	if tracks[2].Track.VideoId != watchVideoID2 {
		t.Errorf("Track 2: want watch2, got %q", tracks[2].Track.VideoId)
	}
}

func TestUpdate_WatchPlaylistItems_EmptyContext_FirstTrackSelected(t *testing.T) {
	model := newTestModel()
	model.PlaybackContext = nil
	model.PlaylistContextIndex = 0
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{VideoId: currentTrackID, Title: currentSong},
		},
	}

	msg := types.WatchPlaylistItemsMsg{
		SourceID: currentTrackID,
		WatchPlaylistItems: &musicpb.GetWatchPlaylistItemsResponse{
			Tracks: []*musicpb.Song{
				{VideoId: currentTrackID, Title: currentSong},
				{VideoId: "next1", Title: "Next 1"},
				{VideoId: "next2", Title: "Next 2"},
				{VideoId: "next3", Title: "Next 3"},
			},
		},
	}

	result, _ := model.Update(msg)
	updated := result.(Model)

	if len(updated.PlaybackContext) != 3 {
		t.Fatalf("PlaybackContext length: want 3, got %d", len(updated.PlaybackContext))
	}

	if updated.PlaylistContextIndex != 0 {
		t.Errorf("PlaylistContextIndex: want 0, got %d", updated.PlaylistContextIndex)
	}
	if updated.PlaybackContext[0].Track.VideoId != "next1" {
		t.Errorf("First next track: want next1, got %s", updated.PlaybackContext[0].Track.VideoId)
	}
}

func TestUpdate_HomePageEnter_NonVideoBeforePlayable_CorrectIndex(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = HomePageMode
	model.HomePageViewMode = HomePageContentView

	dims := CalculateLayoutDimensions(&model)
	delegate := CustomDelegate{Model: &model}
	items := []list.Item{
		types.HomePageContentItem{ItemTitle: "Some Album", BrowseID: "MPRE_album1", ContentType: "album", VideoID: ""},
		types.HomePageContentItem{ItemTitle: "Song A", VideoID: "vidA", Artists: []*musicpb.Artist{{Name: "Artist A"}}},
		types.HomePageContentItem{ItemTitle: "Song B", VideoID: "vidB", Artists: []*musicpb.Artist{{Name: "Artist B"}}},
	}
	model.HomePageList = list.New(items, delegate, dims.MainWidth, dims.ContentHeight)
	model.HomePageList.Title = "Test Section"

	model.HomePageList.Select(1)

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := result.(Model)

	if len(updated.PlaybackContext) != 2 {
		t.Fatalf("PlaybackContext length: want 2, got %d", len(updated.PlaybackContext))
	}

	if updated.PlaylistContextIndex != 0 {
		t.Errorf("PlaylistContextIndex: want 0 (filtered position of Song A), got %d", updated.PlaylistContextIndex)
	}

	if updated.PlaybackContext[0].Track.VideoId != "vidA" {
		t.Errorf("PlaybackContext[0]: want vidA, got %s", updated.PlaybackContext[0].Track.VideoId)
	}
	if updated.PlaybackContext[1].Track.VideoId != "vidB" {
		t.Errorf("PlaybackContext[1]: want vidB, got %s", updated.PlaybackContext[1].Track.VideoId)
	}
}

func TestUpdate_PlayTrackFromList_DuplicateVideoId(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = NormalMode

	dims := CalculateLayoutDimensions(&model)
	delegate := CustomDelegate{Model: &model}
	items := []list.Item{
		types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "songA", Title: "Song A (1st)"}},
		types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "songB", Title: "Song B"}},
		types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "songA", Title: "Song A (2nd)"}},
		types.PlaylistTrackObject{Track: &musicpb.Song{VideoId: "songC", Title: "Song C"}},
	}
	model.SelectedPlayListItems = list.New(items, delegate, dims.MainWidth, dims.ContentHeight)
	model.SelectedPlayListItems.Title = "Test Playlist"

	model.SelectedPlayListItems.Select(2)

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := result.(Model)

	if len(updated.PlaybackContext) != 4 {
		t.Fatalf("PlaybackContext length: want 4, got %d", len(updated.PlaybackContext))
	}
	if updated.PlaylistContextIndex != 2 {
		t.Errorf("PlaylistContextIndex: want 2 (2nd occurrence of songA), got %d", updated.PlaylistContextIndex)
	}

	if updated.PlaybackContext[3].Track.VideoId != "songC" {
		t.Errorf("Next track after 2nd songA: want songC at index 3, got %s", updated.PlaybackContext[3].Track.VideoId)
	}
}

func TestUpdate_HomePageEnter_DuplicateVideoId(t *testing.T) {
	model := newTestModel()
	model.FocusedOn = MainView
	model.MainViewMode = HomePageMode
	model.HomePageViewMode = HomePageContentView

	dims := CalculateLayoutDimensions(&model)
	delegate := CustomDelegate{Model: &model}
	items := []list.Item{
		types.HomePageContentItem{ItemTitle: "Song X (1st)", VideoID: "vidX"},
		types.HomePageContentItem{ItemTitle: "Song Y", VideoID: "vidY"},
		types.HomePageContentItem{ItemTitle: "Song X (2nd)", VideoID: "vidX"},
		types.HomePageContentItem{ItemTitle: "Song Z", VideoID: "vidZ"},
	}
	model.HomePageList = list.New(items, delegate, dims.MainWidth, dims.ContentHeight)
	model.HomePageList.Title = "Test Section"

	model.HomePageList.Select(2)

	result, _ := model.Update(tea.KeyMsg{Type: tea.KeyEnter})
	updated := result.(Model)

	if len(updated.PlaybackContext) != 4 {
		t.Fatalf("PlaybackContext length: want 4, got %d", len(updated.PlaybackContext))
	}
	if updated.PlaylistContextIndex != 2 {
		t.Errorf("PlaylistContextIndex: want 2 (2nd occurrence of vidX), got %d", updated.PlaylistContextIndex)
	}

	if updated.PlaybackContext[3].Track.VideoId != "vidZ" {
		t.Errorf("Next track after 2nd vidX: want vidZ at index 3, got %s", updated.PlaybackContext[3].Track.VideoId)
	}
}

func TestUpdate_NextTrackMsg(t *testing.T) {
	model := newTestModel()

	qTrack := &types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "next-in-queue", Title: "Queue Track"},
	}
	model.Queue.AddTrack(qTrack)

	ctxTrack := &types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "next-in-ctx", Title: "Context Track"},
	}
	model.PlaybackContext = []*types.PlaylistTrackObject{ctxTrack}

	// 1. Update queue track
	queueMsg := types.NextTrackMsg{}
	queueMsg.Result.TrackID = "next-in-queue"
	queueMsg.Result.StreamAndDuration = types.StreamAndDuration{
		URL:      "http://stream.url/queue",
		Duration: "180",
	}

	res, _ := model.Update(queueMsg)
	updated := res.(Model)

	tracks := updated.Queue.AllTracks()
	if len(tracks) != 1 || tracks[0].StreamAndDuration == nil || tracks[0].StreamAndDuration.URL != "http://stream.url/queue" {
		t.Fatalf("expected queue track to have stream URL updated")
	}

	// 2. Update context track
	ctxMsg := types.NextTrackMsg{}
	ctxMsg.Result.TrackID = "next-in-ctx"
	ctxMsg.Result.StreamAndDuration = types.StreamAndDuration{
		URL:      "http://stream.url/ctx",
		Duration: "200",
	}

	res, _ = updated.Update(ctxMsg)
	updated = res.(Model)

	if len(updated.PlaybackContext) != 1 || updated.PlaybackContext[0].StreamAndDuration == nil || updated.PlaybackContext[0].StreamAndDuration.URL != "http://stream.url/ctx" {
		t.Fatalf("expected context track to have stream URL updated")
	}
}

func TestUpdate_NextTrackMsg_CanceledErrorSuppressed(t *testing.T) {
	model := newTestModel()

	canceledMsg := types.NextTrackMsg{
		Err: context.Canceled,
	}

	res, cmd := model.Update(canceledMsg)
	_ = res.(Model)

	if cmd != nil {
		t.Errorf("expected nil cmd for context.Canceled NextTrackMsg, got %v", cmd)
	}
}

func TestUpdate_PrefetchCancelOnPlaybackChange(t *testing.T) {
	model := newTestModel()

	canceled := false
	model.prefetchCancel = func() {
		canceled = true
	}

	track := types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "new-track"},
	}

	updated, _ := model.PlaySelectedMusic(track)
	if !canceled {
		t.Fatal("expected prefetchCancel to be called when PlaySelectedMusic is invoked")
	}
	if updated.prefetchCancel != nil {
		t.Fatal("expected prefetchCancel to be cleared after PlaySelectedMusic")
	}
}

func TestUpdate_LyricsCancelOnPlaybackChange(t *testing.T) {
	model := newTestModel()

	canceled := false
	model.lyricsCancel = func() {
		canceled = true
	}

	track := types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "new-track"},
	}

	updated, _ := model.PlaySelectedMusic(track)
	if !canceled {
		t.Fatal("expected lyricsCancel to be called when PlaySelectedMusic is invoked")
	}
	if updated.lyricsCancel != nil {
		t.Fatal("expected lyricsCancel to be cleared after PlaySelectedMusic")
	}
}

func TestUpdate_LyricsCancelOnExitLyricsMode(t *testing.T) {
	model := newTestModel()
	model.MainViewMode = LyricsMode

	canceled := false
	model.lyricsCancel = func() {
		canceled = true
	}

	res, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	updated := res.(Model)

	if !canceled {
		t.Fatal("expected lyricsCancel to be called when exiting LyricsMode with ctrl+l")
	}
	if updated.lyricsCancel != nil {
		t.Fatal("expected lyricsCancel to be cleared after exiting LyricsMode")
	}
	if updated.MainViewMode != NormalMode {
		t.Fatalf("expected MainViewMode to switch to NormalMode, got %v", updated.MainViewMode)
	}
}

func TestUpdate_CtrlL_RestoresPreviousViewMode(t *testing.T) {
	t.Parallel()

	for _, startMode := range []MainViewMode{HomePageMode, SearchResultMode, NormalMode} {
		t.Run(string(startMode), func(t *testing.T) {
			t.Parallel()

			model := newTestModel()
			model.MainViewMode = startMode
			if startMode == HomePageMode {
				model.HomePageViewMode = HomePageContentView
			}

			// Open lyrics with ctrl+l.
			res, _ := model.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
			opened := res.(Model)
			if opened.MainViewMode != LyricsMode {
				t.Fatalf("after opening lyrics: MainViewMode = %v, want %v", opened.MainViewMode, LyricsMode)
			}

			// Simulate a track change refreshing lyrics while already in LyricsMode.
			refreshed, _ := opened.getMusicLyrics()
			if refreshed.MainViewMode != LyricsMode {
				t.Fatalf("after refreshing lyrics: MainViewMode = %v, want %v", refreshed.MainViewMode, LyricsMode)
			}

			// Close lyrics with ctrl+l; should return to original view mode.
			res, _ = refreshed.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
			closed := res.(Model)
			if closed.MainViewMode != startMode {
				t.Fatalf("after closing lyrics: MainViewMode = %v, want %v", closed.MainViewMode, startMode)
			}
			if startMode == HomePageMode && closed.HomePageViewMode != HomePageContentView {
				t.Fatalf("HomePageViewMode = %v, want %v", closed.HomePageViewMode, HomePageContentView)
			}
		})
	}
}

func TestUpdate_LyricsMsg_PreservesCurrentViewMode(t *testing.T) {
	model := newTestModel()
	model.MainViewMode = NormalMode

	res, _ := model.Update(types.LyricsMsg{
		LyricsResponse: &musicpb.GetLyricsResponse{Lyrics: "hi"},
	})
	updated := res.(Model)

	if updated.MainViewMode != NormalMode {
		t.Fatalf("expected MainViewMode to remain NormalMode, got %v", updated.MainViewMode)
	}
}

func TestUpdate_SidebarEnterCancelsLyrics(t *testing.T) {
	targets := []string{TitleHome, TitleLibrary, TitleLikedSongs, TitleHistory, LofiStreamTitle}

	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			model := newTestModel()
			model.MainViewMode = LyricsMode
			model.SideBarList.SetItems([]list.Item{types.SidebarItem{Name: target}})
			model.SideBarList.Select(0)

			canceled := false
			model.lyricsCancel = func() {
				canceled = true
			}

			updated, _ := model.handleSidebarEnter()
			if !canceled {
				t.Fatalf("expected lyricsCancel to be called when navigating to %s", target)
			}
			if updated.lyricsCancel != nil {
				t.Fatalf("expected lyricsCancel to be cleared after navigating to %s", target)
			}
		})
	}
}

func TestUpdate_LoadHomePageMsg_SetsNavigationCancel(t *testing.T) {
	model := newTestModel()

	prevNavCanceled := false
	model.navigationCancel = func() {
		prevNavCanceled = true
	}
	prevLyricsCanceled := false
	model.lyricsCancel = func() {
		prevLyricsCanceled = true
	}

	res, _ := model.Update(types.LoadHomePageMsg{})
	updated := res.(Model)

	if !prevNavCanceled {
		t.Fatal("expected previous navigationCancel to be called")
	}
	if !prevLyricsCanceled {
		t.Fatal("expected previous lyricsCancel to be called")
	}
	if updated.navigationCancel == nil {
		t.Fatal("expected navigationCancel to be set for LoadHomePageMsg")
	}
	updated.cancelNavigation()
}

func TestUpdate_SearchBarEnter_CancelsPreviousNavigationAndLyrics(t *testing.T) {
	model := newTestModel()
	model.Search.SetValue("lofi beats")

	prevNavCanceled := false
	model.navigationCancel = func() {
		prevNavCanceled = true
	}
	prevLyricsCanceled := false
	model.lyricsCancel = func() {
		prevLyricsCanceled = true
	}

	updated, _ := model.handleSearchBarEnter()

	if !prevNavCanceled {
		t.Fatal("expected previous navigationCancel to be called on search")
	}
	if !prevLyricsCanceled {
		t.Fatal("expected previous lyricsCancel to be called on search")
	}
	if updated.navigationCancel == nil {
		t.Fatal("expected navigationCancel to be set on search")
	}
	updated.cancelNavigation()
}

func TestUpdate_SearchResultMsg_CanceledErrorSuppressed(t *testing.T) {
	model := newTestModel()
	model.IsSearchLoading = true

	res, cmd := model.Update(types.SearchResultMsg{Err: context.Canceled})
	updated := res.(Model)

	if updated.IsSearchLoading {
		t.Fatal("expected IsSearchLoading to be cleared on canceled SearchResultMsg")
	}
	if cmd != nil {
		t.Fatalf("expected nil cmd for context.Canceled SearchResultMsg, got %v", cmd)
	}
}

func TestSelectBestThumbnailURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		thumbnails []*musicpb.Thumbnail
		expected   string
	}{
		{
			name:       "nil slice",
			thumbnails: nil,
			expected:   "",
		},
		{
			name:       "empty slice",
			thumbnails: []*musicpb.Thumbnail{},
			expected:   "",
		},
		{
			name: "skips nil and blank urls",
			thumbnails: []*musicpb.Thumbnail{
				nil,
				{Url: "   ", Width: 500, Height: 500},
				{Url: " https://example.com/cover.jpg ", Width: 120, Height: 120},
			},
			expected: "https://example.com/cover.jpg",
		},
		{
			name: "selects highest resolution",
			thumbnails: []*musicpb.Thumbnail{
				{Url: "https://example.com/small.jpg", Width: 60, Height: 60},
				{Url: "https://example.com/large.jpg", Width: 544, Height: 544},
				{Url: "https://example.com/medium.jpg", Width: 226, Height: 226},
			},
			expected: "https://example.com/large.jpg",
		},
		{
			name: "falls back to last non-empty when dimensions are zero",
			thumbnails: []*musicpb.Thumbnail{
				{Url: "https://example.com/first.jpg"},
				{Url: "https://example.com/last.jpg"},
			},
			expected: "https://example.com/last.jpg",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := selectBestThumbnailURL(testCase.thumbnails)
			if got != testCase.expected {
				t.Fatalf("selectBestThumbnailURL() = %q, want %q", got, testCase.expected)
			}
		})
	}
}

func TestGetMusicMetadataArtURL(t *testing.T) {
	t.Parallel()

	withArt := getMusicMetadata(MusicMetadata{
		title:  "Track One",
		artURL: "https://example.com/art.jpg",
	})
	if got, ok := withArt["mpris:artUrl"]; !ok || got != "https://example.com/art.jpg" {
		t.Fatalf("mpris:artUrl = %v (present=%v), want https://example.com/art.jpg", got, ok)
	}

	withoutArt := getMusicMetadata(MusicMetadata{
		title: "Track Two",
	})
	if got, ok := withoutArt["mpris:artUrl"]; !ok || got != "" {
		t.Fatalf("expected mpris:artUrl to be empty string when artURL is empty, got %v (present=%v)", got, ok)
	}
}

func TestResolveTrackArtURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		track    *musicpb.Song
		expected string
	}{
		{
			name:     "nil track",
			track:    nil,
			expected: "",
		},
		{
			name: "prefers thumbnail over video id",
			track: &musicpb.Song{
				VideoId: "abc123",
				Thumbnails: []*musicpb.Thumbnail{
					{Url: "https://example.com/thumb.jpg", Width: 226, Height: 226},
				},
			},
			expected: "https://example.com/thumb.jpg",
		},
		{
			name: "falls back to ytimg url when thumbnails empty",
			track: &musicpb.Song{
				VideoId: "abc123",
			},
			expected: "https://i.ytimg.com/vi/abc123/hqdefault.jpg",
		},
		{
			name:     "empty when neither thumbnails nor video id exist",
			track:    &musicpb.Song{},
			expected: "",
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := resolveTrackArtURL(testCase.track)
			if got != testCase.expected {
				t.Fatalf("resolveTrackArtURL() = %q, want %q", got, testCase.expected)
			}
		})
	}
}

func TestSidebarEnter_OpensLofiStream(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.SideBarList.SetItems(DefaultSidebarItems())
	selectSidebarSection(t, &model.SideBarList, types.SidebarSectionLofi)

	updated, _ := model.handleSidebarEnter()
	if updated.MainViewMode != NormalMode {
		t.Fatalf("MainViewMode = %v, want %v", updated.MainViewMode, NormalMode)
	}
	if updated.NormalViewKind != NormalViewLofi {
		t.Fatalf("NormalViewKind = %v, want %v", updated.NormalViewKind, NormalViewLofi)
	}
	if updated.FocusedOn != MainView {
		t.Fatalf("FocusedOn = %v, want %v", updated.FocusedOn, MainView)
	}
	if updated.SelectedPlayListItems.Title != LofiStreamTitle {
		t.Fatalf("SelectedPlayListItems.Title = %q, want %q", updated.SelectedPlayListItems.Title, LofiStreamTitle)
	}
	if len(updated.SelectedPlayListItems.Items()) == 0 {
		t.Fatal("expected Lofi Stream list to be populated")
	}
}

func TestStartLofiStreamMsg_PlaysLiveStream(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	res, _ := model.Update(types.StartLofiStreamMsg{StationQuery: "nightwave"})
	updated := res.(Model)

	if updated.MainViewMode != NormalMode {
		t.Fatalf("MainViewMode = %v, want %v", updated.MainViewMode, NormalMode)
	}
	if updated.SelectedTrack == nil || updated.SelectedTrack.Track == nil {
		t.Fatal("expected SelectedTrack to be set")
	}
	if !updated.SelectedTrack.IsLive {
		t.Fatal("expected SelectedTrack.IsLive to be true")
	}
	if updated.SelectedTrack.DirectURL == "" {
		t.Fatal("expected SelectedTrack.DirectURL to be non-empty")
	}
	if updated.SelectedTrack.Track.Title != "Nightwave Plaza" {
		t.Fatalf("SelectedTrack Title = %q, want %q", updated.SelectedTrack.Track.Title, "Nightwave Plaza")
	}
}

func TestLiveStream_SkipsLikeAndPlaylistManagement(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = Player
	model.SelectedTrack = &SelectedTrack{
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId: testBoxLofiVidID,
				Title:   testBoxLofiTitle,
			},
			IsLive:    true,
			DirectURL: "https://play.streamafrica.net/lofiradio",
		},
	}

	_, likeCmd := model.handleLikeTrack()
	if likeCmd != nil {
		t.Fatalf("expected nil cmd from handleLikeTrack on live stream, got %v", likeCmd)
	}

	trackID, trackTitle := model.getCurrentSelectedTrack()
	if trackID != "" || trackTitle != "" {
		t.Fatalf("expected empty selected track for live stream, got (%q, %q)", trackID, trackTitle)
	}

	lyricsModel, lyricsCmd := model.getMusicLyrics()
	if lyricsCmd != nil {
		t.Fatalf("expected nil cmd from getMusicLyrics on live stream, got %v", lyricsCmd)
	}
	if lyricsModel.MainViewMode != LyricsMode {
		t.Fatalf("MainViewMode = %v, want %v", lyricsModel.MainViewMode, LyricsMode)
	}

	model.MainViewMode = LyricsMode
	model.LyricsView.Width = 80
	model.LyricsView.Height = 20
	playModel, playCmd := model.PlaySelectedMusic(model.SelectedTrack.PlaylistTrackObject)
	if playCmd == nil {
		t.Fatal("expected playback cmd from PlaySelectedMusic")
	}
	if !strings.Contains(playModel.LyricsView.View(), noLyricsLiveMsg) {
		t.Fatalf("expected live no-lyrics message in LyricsView, got %q", playModel.LyricsView.View())
	}
}

func TestHandleLofiStreamItemEnter_SetsContextAndPlays(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model, _ = model.openLofiStreamView()
	items := model.SelectedPlayListItems.Items()
	if len(items) < 2 {
		t.Fatalf("expected at least 2 lofi streams, got %d", len(items))
	}
	chosen, ok := items[1].(types.LofiStreamItem)
	if !ok {
		t.Fatalf("expected LofiStreamItem, got %T", items[1])
	}

	updated, cmd := model.handleLofiStreamItemEnter(chosen)
	if cmd == nil {
		t.Fatal("expected non-nil cmd when starting lofi stream")
	}
	if updated.PlaybackContextKind != PlaybackContextLofi {
		t.Fatalf("PlaybackContextKind = %v, want %v", updated.PlaybackContextKind, PlaybackContextLofi)
	}
	if updated.PlaylistContextIndex != 1 {
		t.Fatalf("PlaylistContextIndex = %d, want 1", updated.PlaylistContextIndex)
	}
	if updated.SelectedTrack == nil || updated.SelectedTrack.Track == nil || updated.SelectedTrack.Track.Title != chosen.Name {
		t.Fatalf("unexpected SelectedTrack: %+v", updated.SelectedTrack)
	}
}

func TestHandleLofiDirectoryLoaded_UpdatesListAndPreservesSelection(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model, _ = model.openLofiStreamView()
	model.SelectedPlayListItems.Select(2)
	selectedBefore, isLofiItem := model.SelectedPlayListItems.SelectedItem().(types.LofiStreamItem)
	if !isLofiItem {
		t.Fatal("expected selected item to be LofiStreamItem")
	}

	res, _ := model.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:          testLofi247ID,
				Name:        testLofi247Name,
				Description: testChilloutTag,
				URL:         testLofi247URL,
				Votes:       1361,
				Bitrate:     128,
			},
		},
	})
	updated := res.(Model)

	if !updated.LofiDirectoryLoaded {
		t.Fatal("expected LofiDirectoryLoaded to be true")
	}
	if updated.SelectedPlayListItems.Title != LofiStreamTitle {
		t.Fatalf("Title = %q, want %q", updated.SelectedPlayListItems.Title, LofiStreamTitle)
	}
	first, firstOk := updated.SelectedPlayListItems.Items()[0].(types.LofiStreamItem)
	if !firstOk || first.Name != testLofi247Name || first.Votes != 1361 {
		t.Fatalf("expected top popular directory station first, got %+v", updated.SelectedPlayListItems.Items()[0])
	}
	selectedAfter, afterOk := updated.SelectedPlayListItems.SelectedItem().(types.LofiStreamItem)
	if !afterOk || selectedAfter.ID != selectedBefore.ID {
		t.Fatalf("expected selection %q preserved, got %+v", selectedBefore.ID, selectedAfter)
	}
}

func TestHandleLofiDirectoryLoaded_DoesNotClobberOtherViews(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.MainViewMode = HomePageMode
	model.SelectedPlayListItems.Title = "My Playlist"

	res, _ := model.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:   testLofi247ID,
				Name: testLofi247Name,
				URL:  testLofi247URL,
			},
		},
	})
	updated := res.(Model)

	if updated.MainViewMode != HomePageMode {
		t.Fatalf("MainViewMode = %v, want %v", updated.MainViewMode, HomePageMode)
	}
	if updated.SelectedPlayListItems.Title != "My Playlist" {
		t.Fatalf("SelectedPlayListItems.Title = %q, want %q", updated.SelectedPlayListItems.Title, "My Playlist")
	}
}

func TestStartLofiStreamMsg_WaitsForDirectoryAndResolvesPendingStation(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	res, cmd := model.Update(types.StartLofiStreamMsg{StationQuery: testReyfmQuery})
	waiting := res.(Model)

	if cmd == nil {
		t.Fatal("expected background directory fetch cmd when station is not in defaults")
	}
	if waiting.PendingLofiStation != testReyfmQuery {
		t.Fatalf("PendingLofiStation = %q, want %q", waiting.PendingLofiStation, testReyfmQuery)
	}
	if waiting.SelectedTrack != nil {
		t.Fatal("expected playback to wait for directory before falling back")
	}

	resAfter, _ := waiting.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:          "reyfm-lofi",
				Name:        testReyfmName,
				Description: "chill, lofi",
				URL:         "https://listen.reyfm.de/lofi_320kbps.mp3",
				Votes:       421,
				Bitrate:     320,
			},
		},
	})
	playing := resAfter.(Model)

	if playing.PendingLofiStation != "" {
		t.Fatalf("expected PendingLofiStation to clear, got %q", playing.PendingLofiStation)
	}
	if playing.SelectedTrack == nil || playing.SelectedTrack.Track == nil {
		t.Fatal("expected SelectedTrack to be populated after directory load")
	}
	if playing.SelectedTrack.Track.Title != testReyfmName {
		t.Fatalf("SelectedTrack Title = %q, want %q", playing.SelectedTrack.Track.Title, testReyfmName)
	}
}

func TestHandleLofiDirectoryLoaded_RemapsContextIndexAndSyncsQueueOffLofiView(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model, _ = model.openLofiStreamView()
	items := model.SelectedPlayListItems.Items()
	chosen, ok := items[0].(types.LofiStreamItem)
	if !ok {
		t.Fatalf("expected LofiStreamItem, got %T", items[0])
	}
	model, _ = model.handleLofiStreamItemEnter(chosen)

	model.MainViewMode = HomePageMode
	res, _ := model.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:          testLofi247ID,
				Name:        testLofi247Name,
				Description: testChilloutTag,
				URL:         testLofi247URL,
				Votes:       1361,
				Bitrate:     128,
			},
		},
	})
	updated := res.(Model)

	if updated.PlaylistContextIndex < 0 || updated.PlaylistContextIndex >= len(updated.PlaybackContext) {
		t.Fatalf("out-of-range PlaylistContextIndex: %d", updated.PlaylistContextIndex)
	}
	activeTrack := updated.PlaybackContext[updated.PlaylistContextIndex]
	if activeTrack == nil || activeTrack.Track == nil || activeTrack.Track.VideoId != updated.SelectedTrack.Track.VideoId {
		t.Fatalf("expected PlaylistContextIndex to point to playing track %q, got %+v", updated.SelectedTrack.Track.VideoId, activeTrack)
	}
	if len(updated.QueueList.Items()) == 0 {
		t.Fatal("expected QueueList to be populated after SyncQueueList")
	}
	foundDirectoryInContext := false
	for _, track := range updated.PlaybackContext {
		if track != nil && track.Track != nil && track.Track.Title == testLofi247Name {
			foundDirectoryInContext = true
			break
		}
	}
	if !foundDirectoryInContext {
		t.Fatalf("expected %q in refreshed PlaybackContext", testLofi247Name)
	}
}

func TestStartLofiStreamMsg_NewSelectionCancelsPendingStation(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	res, _ := model.Update(types.StartLofiStreamMsg{StationQuery: testReyfmQuery})
	waiting := res.(Model)
	if waiting.PendingLofiStation != testReyfmQuery {
		t.Fatalf("PendingLofiStation = %q, want %q", waiting.PendingLofiStation, testReyfmQuery)
	}

	manualTrack := types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "user-song", Title: "User Choice"},
	}
	waiting, _ = waiting.PlaySelectedMusic(manualTrack)
	if waiting.PendingLofiStation != "" {
		t.Fatalf("expected PendingLofiStation cleared after manual playback, got %q", waiting.PendingLofiStation)
	}

	resAfter, _ := waiting.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:    "reyfm-lofi",
				Name:  testReyfmName,
				URL:   "https://listen.reyfm.de/lofi_320kbps.mp3",
				Votes: 421,
			},
		},
	})
	after := resAfter.(Model)
	if after.SelectedTrack == nil || after.SelectedTrack.Track == nil || after.SelectedTrack.Track.VideoId != "user-song" {
		t.Fatalf("expected delayed directory load not to override user selection, got %+v", after.SelectedTrack)
	}
}

func TestHandlePlaylistTrackEnter_LiveTrackSkipsGetSongRelated(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = QueueList
	liveTrack := types.PlaylistTrackObject{
		Track: &musicpb.Song{
			VideoId: "lofi:box-lofi",
			Title:   testBoxLofiTitle,
		},
		IsLive:    true,
		DirectURL: "https://play.streamafrica.net/lofiradio",
	}

	updated, cmd := model.handlePlaylistTrackEnter(liveTrack)
	if updated.SelectedTrack == nil || updated.SelectedTrack.Track == nil || updated.SelectedTrack.Track.VideoId != testBoxLofiVidID {
		t.Fatalf("expected live track to start playing, got %+v", updated.SelectedTrack)
	}
	if cmd == nil {
		t.Fatal("expected non-nil playback cmd")
	}
}

func TestHandleLofiDirectoryLoaded_KeepsTopPositionWhenSelectionUntouched(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model, _ = model.openLofiStreamView()
	if model.SelectedPlayListItems.Index() != 0 {
		t.Fatalf("initial index = %d, want 0", model.SelectedPlayListItems.Index())
	}

	res, _ := model.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:          testLofi247ID,
				Name:        testLofi247Name,
				Description: testChilloutTag,
				URL:         testLofi247URL,
				Votes:       1361,
				Bitrate:     128,
			},
		},
	})
	updated := res.(Model)

	if updated.SelectedPlayListItems.Index() != 0 {
		t.Fatalf("Index() = %d, want 0 when selection was untouched", updated.SelectedPlayListItems.Index())
	}
	selected, ok := updated.SelectedPlayListItems.SelectedItem().(types.LofiStreamItem)
	if !ok || selected.Name != testLofi247Name {
		t.Fatalf("expected top popular station %q selected, got %+v", testLofi247Name, selected)
	}
}

func TestLofiDirectoryLoading_StateDedupAndIndicator(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	res, cmd := model.Update(types.LoadLofiDirectoryMsg{})
	loading := res.(Model)
	if !loading.LofiDirectoryLoading {
		t.Fatal("expected LofiDirectoryLoading to be true after LoadLofiDirectoryMsg")
	}
	if cmd == nil {
		t.Fatal("expected non-nil fetch cmd from LoadLofiDirectoryMsg")
	}

	deduped, dupCmd := loading.Update(types.LoadLofiDirectoryMsg{})
	if dupCmd != nil {
		t.Fatal("expected nil cmd when directory fetch is already in flight")
	}

	lofiView, openCmd := deduped.(Model).openLofiStreamView()
	if openCmd != nil {
		t.Fatal("expected openLofiStreamView not to trigger duplicate directory fetch while loading")
	}
	if !strings.Contains(lofiView.View(), "Loading stations...") {
		t.Fatalf("expected View to show loading indicator while LofiDirectoryLoading, got %q", lofiView.View())
	}

	loadedRes, _ := lofiView.Update(types.LofiDirectoryLoadedMsg{
		Items: []types.LofiStreamItem{
			{
				ID:    testLofi247ID,
				Name:  testLofi247Name,
				URL:   testLofi247URL,
				Votes: 1361,
			},
		},
	})
	loaded := loadedRes.(Model)
	if loaded.LofiDirectoryLoading {
		t.Fatal("expected LofiDirectoryLoading to be cleared after LofiDirectoryLoadedMsg")
	}
	if !loaded.LofiDirectoryLoaded {
		t.Fatal("expected LofiDirectoryLoaded to be true after successful load")
	}
	if strings.Contains(loaded.View(), "Loading stations...") {
		t.Fatal("expected loading indicator to disappear after LofiDirectoryLoadedMsg")
	}
}

func TestHandleLofiDirectoryLoaded_ErrorAllowsRetryAndScopesToast(t *testing.T) {
	t.Parallel()

	t.Run("background failure on home view suppresses toast and allows retry", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.MainViewMode = HomePageMode
		model.LofiDirectoryLoading = true

		res, cmd := model.Update(types.LofiDirectoryLoadedMsg{Err: errors.New("network timeout")})
		updated := res.(Model)
		if updated.LofiDirectoryLoading {
			t.Fatal("expected LofiDirectoryLoading to be false after error")
		}
		if updated.LofiDirectoryLoaded {
			t.Fatal("expected LofiDirectoryLoaded to remain false after error")
		}
		if cmd != nil {
			t.Fatalf("expected nil cmd on background error off lofi view, got %v", cmd)
		}

		retried, retryCmd := updated.openLofiStreamView()
		if !retried.LofiDirectoryLoading || retryCmd == nil {
			t.Fatal("expected opening lofi view after failed prefetch to retry directory fetch")
		}
	})

	t.Run("failure while viewing lofi shows error toast and allows retry", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model, _ = model.openLofiStreamView()

		res, cmd := model.Update(types.LofiDirectoryLoadedMsg{Err: errors.New("network timeout")})
		updated := res.(Model)
		if updated.LofiDirectoryLoading || updated.LofiDirectoryLoaded {
			t.Fatalf("unexpected loading/loaded flags after error: loading=%v loaded=%v", updated.LofiDirectoryLoading, updated.LofiDirectoryLoaded)
		}
		if cmd == nil {
			t.Fatal("expected error toast cmd when directory fails while viewing lofi")
		}
		alertRes, _ := updated.Update(cmd())
		if !strings.Contains(alertRes.(Model).View(), "Could not load lofi radio directory") {
			t.Fatalf("expected error toast in View, got %q", alertRes.(Model).View())
		}
	})
}

func TestInit_PrefetchesLofiDirectory(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	initCmd := model.Init()
	if initCmd == nil {
		t.Fatal("expected non-nil Init cmd")
	}

	batchMsg, ok := initCmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg from Init(), got %T", initCmd())
	}

	foundLofiPrefetch := false
	for _, subCmd := range batchMsg {
		if subCmd == nil {
			continue
		}
		if _, isLofiLoad := subCmd().(types.LoadLofiDirectoryMsg); isLofiLoad {
			foundLofiPrefetch = true
			break
		}
	}
	if !foundLofiPrefetch {
		t.Fatal("expected Init() batch to include types.LoadLofiDirectoryMsg")
	}
}

func TestSelectedTrackViewCount_PrefetchedAndDownloaded(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	prefetchedTrack := types.PlaylistTrackObject{
		Track: &musicpb.Song{
			VideoId: testVideoID1,
			Title:   testSongTitle,
		},
		StreamAndDuration: &types.StreamAndDuration{
			URL:       "https://example.com/audio.webm",
			Duration:  "200",
			ViewCount: 4_500_000,
			FetchedAt: time.Now(),
		},
	}

	playedModel, _ := model.PlaySelectedMusic(prefetchedTrack)
	if playedModel.SelectedTrack == nil || playedModel.SelectedTrack.viewCount != 4_500_000 {
		t.Fatalf("expected prefetched viewCount 4500000, got %+v", playedModel.SelectedTrack)
	}
	if !strings.Contains(playedModel.View(), "4.5M views") {
		t.Fatalf("expected View to render 4.5M views, got %q", playedModel.View())
	}

	nextTrack := types.PlaylistTrackObject{
		Track: &musicpb.Song{
			VideoId: "vid-next",
			Title:   "Next Song",
		},
	}
	switchedModel, _ := playedModel.PlaySelectedMusic(nextTrack)
	if switchedModel.SelectedTrack == nil || switchedModel.SelectedTrack.viewCount != 0 {
		t.Fatalf("expected viewCount reset to 0 on track switch, got %+v", switchedModel.SelectedTrack)
	}

	res, _ := switchedModel.Update(types.SearchAndDownloadMusicMsg{
		Player:  &types.Player{},
		VideoID: "vid-next",
		StreamAndDuration: &types.StreamAndDuration{
			Duration:  "180",
			ViewCount: 12_300,
		},
	})
	downloaded := res.(Model)
	if downloaded.SelectedTrack == nil || downloaded.SelectedTrack.viewCount != 12_300 {
		t.Fatalf("expected downloaded viewCount 12300, got %+v", downloaded.SelectedTrack)
	}
	if !strings.Contains(downloaded.View(), "12.3K views") {
		t.Fatalf("expected View to render 12.3K views, got %q", downloaded.View())
	}
}

func TestUpdate_VolumeAndMuteControls(t *testing.T) {
	t.Parallel()

	t.Run("decrease, clamp, increase, and mute toggle update player", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		var volumeCalls []float64
		model.PlayerProcess = &types.Player{
			SetVolumeFunc: func(volume float64) {
				volumeCalls = append(volumeCalls, volume)
			},
		}

		res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'-'}})
		updated := res.(Model)
		if updated.currentVolume() != 95 {
			t.Fatalf("Volume after '-': want 95, got %d", updated.currentVolume())
		}

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'+'}})
		updated = res.(Model)
		if updated.currentVolume() != 100 {
			t.Fatalf("Volume after '+': want 100, got %d", updated.currentVolume())
		}

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'='}})
		updated = res.(Model)
		if updated.currentVolume() != 100 {
			t.Fatalf("Volume clamped after '=': want 100, got %d", updated.currentVolume())
		}

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'-'}})
		updated = res.(Model)
		if updated.currentVolume() != 95 {
			t.Fatalf("Volume after second '-': want 95, got %d", updated.currentVolume())
		}

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
		updated = res.(Model)
		if !updated.IsMuted || updated.effectiveVolumeFloat() != 0 {
			t.Fatalf("expected muted state with 0 effective volume, got muted=%v eff=%v", updated.IsMuted, updated.effectiveVolumeFloat())
		}

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
		updated = res.(Model)
		if updated.IsMuted || updated.currentVolume() != 95 {
			t.Fatalf("expected unmuted at 95, got muted=%v vol=%d", updated.IsMuted, updated.currentVolume())
		}

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
		updated = res.(Model)
		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'='}})
		updated = res.(Model)
		if updated.IsMuted || updated.currentVolume() != 100 {
			t.Fatalf("expected '=' while muted to unmute and raise to 100, got muted=%v vol=%d", updated.IsMuted, updated.currentVolume())
		}

		volZero := 0
		updated.Volume = &volZero
		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'-'}})
		updated = res.(Model)
		if updated.currentVolume() != 0 {
			t.Fatalf("Volume clamped at 0: want 0, got %d", updated.currentVolume())
		}

		wantCalls := []float64{0.95, 1.0, 1.0, 0.95, 0.0, 0.95, 0.0, 1.0, 0.0}
		if len(volumeCalls) != len(wantCalls) {
			t.Fatalf("volumeCalls = %v, want %v", volumeCalls, wantCalls)
		}
		for idx, want := range wantCalls {
			if volumeCalls[idx] != want {
				t.Fatalf("volumeCalls[%d] = %v, want %v", idx, volumeCalls[idx], want)
			}
		}
	})

	t.Run("ignored while SearchBar is focused", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.FocusedOn = SearchBar
		model.Search.Focus()
		vol80 := 80
		model.Volume = &vol80

		for _, r := range []rune{'+', '=', '-', 'm'} {
			res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			model = res.(Model)
		}
		if model.currentVolume() != 80 || model.IsMuted {
			t.Fatalf("expected volume/mute unchanged while typing in SearchBar, got vol=%d muted=%v", model.currentVolume(), model.IsMuted)
		}
		if model.Search.Value() != "+=-m" {
			t.Fatalf("Search.Value() = %q, want %q", model.Search.Value(), "+=-m")
		}
	})

	t.Run("applied when SearchAndDownloadMusicMsg arrives", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		vol40 := 40
		model.Volume = &vol40
		model.SelectedTrack = &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: testVideoID1, Title: testSongTitle},
			},
		}

		var appliedVolume float64 = -1
		player := &types.Player{
			SetVolumeFunc: func(volume float64) {
				appliedVolume = volume
			},
		}
		res, _ := model.Update(types.SearchAndDownloadMusicMsg{
			Player:  player,
			VideoID: testVideoID1,
		})
		updated := res.(Model)
		if updated.PlayerProcess != player {
			t.Fatal("expected PlayerProcess to be set")
		}
		if appliedVolume != 0.4 {
			t.Fatalf("appliedVolume = %v, want 0.4", appliedVolume)
		}
	})
}

func TestUpdate_SeekControlsAndClamping(t *testing.T) {
	t.Parallel()

	t.Run("arrow keys seek 10s/30s, clamp bounds, close player, and bump generation", func(t *testing.T) {
		t.Parallel()
		model := newTestModel()
		model.FocusedOn = Player
		model.PlayedSeconds = 20
		model.playbackGen = 3
		closedCount := 0
		model.PlayerProcess = &types.Player{
			Close: func() error {
				closedCount++
				return nil
			},
		}
		model.SelectedTrack = &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         testVideoID1,
					Title:           testSongTitle,
					DurationSeconds: 100,
				},
				StreamAndDuration: &types.StreamAndDuration{
					URL:       "https://example.com/audio.webm",
					FetchedAt: time.Now(),
				},
			},
		}

		res, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRight})
		updated := res.(Model)
		if cmd == nil {
			t.Fatal("expected non-nil playback cmd on seek forward")
		}
		if updated.PlayedSeconds != 30 {
			t.Fatalf("PlayedSeconds after right = %v, want 30", updated.PlayedSeconds)
		}
		if updated.playbackGen != 4 {
			t.Fatalf("playbackGen after right = %d, want 4", updated.playbackGen)
		}
		if closedCount != 1 {
			t.Fatalf("closedCount = %d, want 1", closedCount)
		}
		if updated.PlayerProcess != nil {
			t.Fatal("expected PlayerProcess cleared while seek restarts playback")
		}
		updated.cancelPlaybackForTest()

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyShiftRight})
		updated = res.(Model)
		if updated.PlayedSeconds != 60 {
			t.Fatalf("PlayedSeconds after shift+right = %v, want 60", updated.PlayedSeconds)
		}
		updated.cancelPlaybackForTest()

		updated.PlayedSeconds = 90
		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyShiftRight})
		updated = res.(Model)
		if updated.PlayedSeconds != 98 {
			t.Fatalf("PlayedSeconds clamped near end = %v, want 98", updated.PlayedSeconds)
		}
		updated.cancelPlaybackForTest()

		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyLeft})
		updated = res.(Model)
		if updated.PlayedSeconds != 88 {
			t.Fatalf("PlayedSeconds after left = %v, want 88", updated.PlayedSeconds)
		}
		updated.cancelPlaybackForTest()

		updated.PlayedSeconds = 15
		res, _ = updated.Update(tea.KeyMsg{Type: tea.KeyShiftLeft})
		updated = res.(Model)
		if updated.PlayedSeconds != 0 {
			t.Fatalf("PlayedSeconds clamped at start = %v, want 0", updated.PlayedSeconds)
		}
		updated.cancelPlaybackForTest()
	})

	t.Run("ignored in SearchBar and on live streams", func(t *testing.T) {
		t.Parallel()
		searchModel := newTestModel()
		searchModel.FocusedOn = SearchBar
		searchModel.Search.Focus()
		searchModel.PlayedSeconds = 25
		searchModel.SelectedTrack = &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{VideoId: testVideoID1, DurationSeconds: 100},
			},
		}

		res, cmd := searchModel.Update(tea.KeyMsg{Type: tea.KeyRight})
		if cmd != nil || res.(Model).PlayedSeconds != 25 {
			t.Fatalf("expected seek ignored in SearchBar, got cmd=%v played=%v", cmd, res.(Model).PlayedSeconds)
		}

		liveModel := newTestModel()
		liveModel.FocusedOn = Player
		liveModel.PlayedSeconds = 40
		liveModel.SelectedTrack = &SelectedTrack{
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track:     &musicpb.Song{VideoId: testBoxLofiVidID, Title: testBoxLofiTitle},
				IsLive:    true,
				DirectURL: "https://example.com/lofi-live",
			},
		}

		liveRes, liveCmd := liveModel.Update(tea.KeyMsg{Type: tea.KeyRight})
		if liveCmd != nil || liveRes.(Model).PlayedSeconds != 40 {
			t.Fatalf("expected seek ignored on live stream, got cmd=%v played=%v", liveCmd, liveRes.(Model).PlayedSeconds)
		}
	})
}

func (m *Model) cancelPlaybackForTest() {
	if m.playbackCancel != nil {
		m.playbackCancel()
		m.playbackCancel = nil
	}
}

func TestUpdate_SeekGenerationGuardsAndStreamCache(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.playbackGen = 5
	model.PlayedSeconds = 50
	model.SelectedTrack = &SelectedTrack{
		initialSetupDone: true,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId:         testVideoID1,
				Title:           testSongTitle,
				DurationSeconds: 200,
			},
		},
	}

	staleTickRes, _ := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 12, Generation: 4})
	if staleTickRes.(Model).PlayedSeconds != 50 {
		t.Fatalf("stale PlayedSecondsUpdateMsg should be ignored, got %v", staleTickRes.(Model).PlayedSeconds)
	}

	freshTickRes, _ := model.Update(types.PlayedSecondsUpdateMsg{CurrentSeconds: 51, Generation: 5})
	if freshTickRes.(Model).PlayedSeconds != 51 {
		t.Fatalf("matching PlayedSecondsUpdateMsg should update PlayedSeconds, got %v", freshTickRes.(Model).PlayedSeconds)
	}

	staleClosed := false
	stalePlayer := &types.Player{
		Close: func() error {
			staleClosed = true
			return nil
		},
	}
	staleDlRes, _ := model.Update(types.SearchAndDownloadMusicMsg{
		Player:     stalePlayer,
		VideoID:    testVideoID1,
		Generation: 4,
	})
	if !staleClosed {
		t.Fatal("expected stale SearchAndDownloadMusicMsg player to be closed")
	}
	if staleDlRes.(Model).PlayerProcess != nil {
		t.Fatal("expected stale SearchAndDownloadMusicMsg not to set PlayerProcess")
	}

	cachedStream := &types.StreamAndDuration{
		URL:       "https://example.com/cached.webm",
		Duration:  "200",
		FetchedAt: time.Now(),
	}
	vol65 := 65
	model.Volume = &vol65
	var appliedSeekVolume float64 = -1
	seekPlayer := &types.Player{
		SetVolumeFunc: func(volume float64) {
			appliedSeekVolume = volume
		},
	}
	seekDlRes, seekCmd := model.Update(types.SearchAndDownloadMusicMsg{
		Player:            seekPlayer,
		VideoID:           testVideoID1,
		StreamAndDuration: cachedStream,
		Generation:        5,
		IsSeek:            true,
	})
	updated := seekDlRes.(Model)
	if updated.PlayerProcess != seekPlayer {
		t.Fatal("expected PlayerProcess to be set for matching seek generation")
	}
	if appliedSeekVolume != 0.65 {
		t.Fatalf("appliedSeekVolume = %v, want 0.65", appliedSeekVolume)
	}
	if updated.SelectedTrack.StreamAndDuration != cachedStream {
		t.Fatal("expected StreamAndDuration to be cached on SelectedTrack for subsequent seeks")
	}
	if seekCmd != nil {
		t.Fatalf("expected nil cmd on seek completion (skipping liked/prefetch), got %v", seekCmd)
	}
}

type recordedDBusProp struct {
	iface    string
	property string
	value    any
}

type recordedDBusSignal struct {
	path   dbus.ObjectPath
	name   string
	values []any
}

type stubMusicClient struct {
	genconnect.MusicServiceClient
	checkSavedCalls    int
	savedResp          bool
	savedCalls         int
	savedLimit         int32
	savedTracks        []*musicpb.Song
	savedErr           error
	savedNilResp       bool
	historyCalls       int
	historyLimit       int32
	historyTracks      []*musicpb.Song
	historyErr         error
	historyNilResp     bool
	addHistoryCalls    int
	lastHistoryVideoID string
	addHistoryErr      error
	searchCalls        int
	lastSearchQuery    string
	lastSearchFilter   string
	searchErr          error
	searchResp         *musicpb.GetSearchResultsResponse
	searchByFilter     map[string]*musicpb.GetSearchResultsResponse
	trackCalls         int
	lastTrackVideoID   string
	trackResp          *musicpb.GetTrackResponse
	trackErr           error
	playlistCalls      int
	lastPlaylistID     string
	playlistResp       *musicpb.GetPlaylistItemsResponse
	playlistErr        error
	albumCalls         int
	lastAlbumBrowseID  string
	albumResp          *musicpb.GetAlbumTracksResponse
	albumErr           error
	watchCalls         int
	lastWatchVideoID   string
}

func (s *stubMusicClient) GetTrack(_ context.Context, req *musicpb.GetTrackRequest) (*musicpb.GetTrackResponse, error) {
	s.trackCalls++
	s.lastTrackVideoID = req.VideoId
	if s.trackErr != nil {
		return nil, s.trackErr
	}
	if s.trackResp != nil {
		return s.trackResp, nil
	}
	return &musicpb.GetTrackResponse{}, nil
}

func (s *stubMusicClient) GetPlaylistItems(_ context.Context, req *musicpb.GetPlaylistItemsRequest) (*musicpb.GetPlaylistItemsResponse, error) {
	s.playlistCalls++
	s.lastPlaylistID = req.PlaylistId
	if s.playlistErr != nil {
		return nil, s.playlistErr
	}
	if s.playlistResp != nil {
		return s.playlistResp, nil
	}
	return &musicpb.GetPlaylistItemsResponse{}, nil
}

func (s *stubMusicClient) GetAlbumTracks(_ context.Context, req *musicpb.GetAlbumTracksRequest) (*musicpb.GetAlbumTracksResponse, error) {
	s.albumCalls++
	s.lastAlbumBrowseID = req.BrowseId
	if s.albumErr != nil {
		return nil, s.albumErr
	}
	if s.albumResp != nil {
		return s.albumResp, nil
	}
	return &musicpb.GetAlbumTracksResponse{}, nil
}

func (s *stubMusicClient) GetWatchPlaylistItems(_ context.Context, req *musicpb.GetWatchPlaylistItemsRequest) (*musicpb.GetWatchPlaylistItemsResponse, error) {
	s.watchCalls++
	s.lastWatchVideoID = req.VideoId
	return &musicpb.GetWatchPlaylistItemsResponse{}, nil
}

func (s *stubMusicClient) GetSearchResults(_ context.Context, req *musicpb.GetSearchResultsRequest) (*musicpb.GetSearchResultsResponse, error) {
	s.searchCalls++
	s.lastSearchQuery = req.Query
	s.lastSearchFilter = req.Filter
	if s.searchErr != nil {
		return nil, s.searchErr
	}
	if s.searchByFilter != nil {
		if resp, ok := s.searchByFilter[req.Filter]; ok {
			return resp, nil
		}
	}
	if s.searchResp != nil {
		return s.searchResp, nil
	}
	return &musicpb.GetSearchResultsResponse{}, nil
}

func (s *stubMusicClient) CheckUserSavedTrack(_ context.Context, _ *musicpb.CheckUserSavedTrackRequest) (*musicpb.CheckUserSavedTrackResponse, error) {
	s.checkSavedCalls++
	return &musicpb.CheckUserSavedTrackResponse{IsSaved: s.savedResp}, nil
}

func (s *stubMusicClient) AddHistoryItem(_ context.Context, req *musicpb.AddHistoryItemRequest) (*musicpb.AddHistoryItemResponse, error) {
	s.addHistoryCalls++
	s.lastHistoryVideoID = req.VideoId
	if s.addHistoryErr != nil {
		return nil, s.addHistoryErr
	}
	return &musicpb.AddHistoryItemResponse{Success: true}, nil
}

func (s *stubMusicClient) GetUserSavedTracks(_ context.Context, req *musicpb.GetUserSavedTracksRequest) (*musicpb.GetUserSavedTracksResponse, error) {
	s.savedCalls++
	s.savedLimit = req.Limit
	if s.savedErr != nil {
		return nil, s.savedErr
	}
	if s.savedNilResp {
		return nil, nil //nolint:nilnil // simulates nil RPC response for defensive handling test
	}
	return &musicpb.GetUserSavedTracksResponse{Tracks: s.savedTracks, Total: int32(len(s.savedTracks))}, nil
}

func (s *stubMusicClient) GetUserTopItems(_ context.Context, req *musicpb.GetUserTopItemsRequest) (*musicpb.GetUserTopItemsResponse, error) {
	s.historyCalls++
	s.historyLimit = req.Limit
	if s.historyErr != nil {
		return nil, s.historyErr
	}
	if s.historyNilResp {
		return nil, nil //nolint:nilnil // simulates nil RPC response for defensive handling test
	}
	return &musicpb.GetUserTopItemsResponse{Tracks: s.historyTracks, Total: int32(len(s.historyTracks))}, nil
}

func newTestPlayerWithControls(playing bool) (*types.Player, *int, *int) {
	isPlaying := playing
	playCalls := 0
	pauseCalls := 0
	player := &types.Player{
		Close: func() error { return nil },
		PlayFunc: func() {
			playCalls++
			isPlaying = true
		},
		PauseFunc: func() {
			pauseCalls++
			isPlaying = false
		},
		IsPlayingFunc: func() bool {
			return isPlaying
		},
	}
	return player, &playCalls, &pauseCalls
}

func collectBatchMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var msgs []tea.Msg
		for _, subCmd := range batch {
			msgs = append(msgs, collectBatchMsgs(subCmd)...)
		}
		return msgs
	}
	return []tea.Msg{msg}
}

func TestUpdate_SeekMPRISPositionAndSeekedLifecycle(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = Player
	model.PlayedSeconds = 15
	model.SelectedTrack = &SelectedTrack{
		initialSetupDone: true,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId:         testVideoID1,
				Title:           testSongTitle,
				DurationSeconds: 120,
			},
		},
	}

	var propWrites []recordedDBusProp
	var signalEmits []recordedDBusSignal
	model.DBusConn = &Instance{
		setPropFunc: func(iface, property string, value any) error {
			propWrites = append(propWrites, recordedDBusProp{iface: iface, property: property, value: value})
			return nil
		},
		emitSignalFunc: func(path dbus.ObjectPath, name string, values ...any) error {
			signalEmits = append(signalEmits, recordedDBusSignal{path: path, name: name, values: values})
			return nil
		},
	}

	res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRight})
	seekingModel := res.(Model)
	seekingModel.cancelPlaybackForTest()

	for _, write := range propWrites {
		if write.property == mprisPropPosition {
			t.Fatalf("expected Position not to be written before seek succeeds, got %+v", write)
		}
	}
	if len(signalEmits) != 0 {
		t.Fatalf("expected no Seeked signal before seek succeeds, got %+v", signalEmits)
	}

	// Stale seek response must not announce Position or Seeked.
	stalePlayer, _, _ := newTestPlayerWithControls(true)
	staleRes, _ := seekingModel.Update(types.SearchAndDownloadMusicMsg{
		Player:     stalePlayer,
		VideoID:    testVideoID1,
		Generation: seekingModel.playbackGen + 99,
		IsSeek:     true,
	})
	_ = staleRes
	if len(signalEmits) != 0 {
		t.Fatalf("expected no Seeked signal for stale generation, got %+v", signalEmits)
	}

	// Matching seek success writes Position and emits Seeked with target microseconds.
	activePlayer, _, _ := newTestPlayerWithControls(true)
	_, _ = seekingModel.Update(types.SearchAndDownloadMusicMsg{
		Player:             activePlayer,
		VideoID:            testVideoID1,
		Generation:         seekingModel.playbackGen,
		IsSeek:             true,
		StartOffsetSeconds: 25,
	})

	wantMicros := int64(25 * 1_000_000)
	sawPos := false
	for _, write := range propWrites {
		if write.iface == mprisPlayerInterface && write.property == mprisPropPosition && write.value == wantMicros {
			sawPos = true
		}
	}
	if !sawPos {
		t.Fatalf("expected Position=%d written after seek success, got %+v", wantMicros, propWrites)
	}
	if len(signalEmits) != 1 {
		t.Fatalf("signalEmits count = %d, want 1 (%+v)", len(signalEmits), signalEmits)
	}
	if signalEmits[0].path != mprisObjectPath || signalEmits[0].name != mprisSeekedSignal || len(signalEmits[0].values) != 1 || signalEmits[0].values[0] != wantMicros {
		t.Fatalf("unexpected Seeked signal: %+v, want %s(%d)", signalEmits[0], mprisSeekedSignal, wantMicros)
	}
}

func TestUpdate_EarlySeekRunsPendingInitialTrackSetupOnce(t *testing.T) {
	t.Parallel()

	client := &stubMusicClient{savedResp: true}
	model := newTestModel()
	model.FocusedOn = Player
	model.YtMusicClient = client
	model.SelectedTrack = &SelectedTrack{
		initialSetupDone: false,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId:         testVideoID1,
				Title:           testSongTitle,
				DurationSeconds: 180,
			},
		},
	}

	res, _ := model.Update(tea.KeyMsg{Type: tea.KeyRight})
	seekingModel := res.(Model)
	seekingModel.cancelPlaybackForTest()

	firstPlayer, _, _ := newTestPlayerWithControls(true)
	firstDoneRes, firstCmd := seekingModel.Update(types.SearchAndDownloadMusicMsg{
		Player:             firstPlayer,
		VideoID:            testVideoID1,
		Generation:         seekingModel.playbackGen,
		IsSeek:             true,
		StartOffsetSeconds: 10,
	})
	firstDone := firstDoneRes.(Model)
	if !firstDone.SelectedTrack.initialSetupDone {
		t.Fatal("expected initialSetupDone to be marked true after first successful seek response")
	}
	if firstCmd == nil {
		t.Fatal("expected initial liked-state lookup cmd to run on first successful seek when setup was pending")
	}

	msgs := collectBatchMsgs(firstCmd)
	var savedMsg *types.CheckUserSavedTrackResponseMsg
	for _, item := range msgs {
		if typed, ok := item.(types.CheckUserSavedTrackResponseMsg); ok {
			savedMsg = &typed
		}
	}
	if savedMsg == nil {
		t.Fatalf("expected CheckUserSavedTrackResponseMsg in batch msgs, got %+v", msgs)
	}
	if client.checkSavedCalls != 1 {
		t.Fatalf("checkSavedCalls = %d, want 1", client.checkSavedCalls)
	}

	likedRes, _ := firstDone.Update(*savedMsg)
	likedModel := likedRes.(Model)
	if !likedModel.SelectedTrack.isLiked {
		t.Fatal("expected isLiked to become true from pending initial lookup")
	}

	// Subsequent ordinary seek should NOT repeat initial setup.
	secondSeekRes, _ := likedModel.Update(tea.KeyMsg{Type: tea.KeyRight})
	secondSeeking := secondSeekRes.(Model)
	secondSeeking.cancelPlaybackForTest()

	secondPlayer, _, _ := newTestPlayerWithControls(true)
	_, secondCmd := secondSeeking.Update(types.SearchAndDownloadMusicMsg{
		Player:             secondPlayer,
		VideoID:            testVideoID1,
		Generation:         secondSeeking.playbackGen,
		IsSeek:             true,
		StartOffsetSeconds: 20,
	})
	if secondCmd != nil {
		t.Fatalf("expected nil cmd on subsequent seek after initial setup completed, got %v", secondCmd)
	}
	if client.checkSavedCalls != 1 {
		t.Fatalf("checkSavedCalls = %d after second seek, want 1", client.checkSavedCalls)
	}
}

func TestUpdate_SeekPreservesPauseAndPendingPlayPauseIntent(t *testing.T) {
	t.Parallel()

	t.Run("seeking a paused track keeps pause across consecutive pending seeks", func(t *testing.T) {
		t.Parallel()

		model := newTestModel()
		model.FocusedOn = Player
		model.PlayedSeconds = 30
		initialPlayer, _, _ := newTestPlayerWithControls(false) // paused
		model.PlayerProcess = initialPlayer
		model.SelectedTrack = &SelectedTrack{
			initialSetupDone: true,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         testVideoID1,
					Title:           testSongTitle,
					DurationSeconds: 180,
				},
			},
		}

		var statuses []string
		model.DBusConn = &Instance{
			setPropFunc: func(_, property string, value any) error {
				if property == mprisPropPlaybackStatus {
					if str, ok := value.(string); ok {
						statuses = append(statuses, str)
					}
				}
				return nil
			},
		}

		// First pending seek while paused.
		res1, _ := model.Update(tea.KeyMsg{Type: tea.KeyRight})
		pending1 := res1.(Model)
		pending1.cancelPlaybackForTest()
		if !pending1.isPaused {
			t.Fatal("expected isPaused=true after seeking paused player")
		}
		if pending1.IsPlaying() {
			t.Fatal("expected IsPlaying()=false while paused seek is pending")
		}
		if pending1.pendingPausedState == nil || !pending1.pendingPausedState.Load() {
			t.Fatal("expected pendingPausedState to be true after seeking paused player")
		}

		// Second consecutive pending seek while PlayerProcess is nil.
		res2, _ := pending1.Update(tea.KeyMsg{Type: tea.KeyRight})
		pending2 := res2.(Model)
		pending2.cancelPlaybackForTest()
		if !pending2.isPaused {
			t.Fatal("expected isPaused=true across consecutive pending seeks")
		}
		if pending2.pendingPausedState == nil || !pending2.pendingPausedState.Load() {
			t.Fatal("expected pendingPausedState=true on second consecutive pending seek")
		}

		// Replacement arrives (mocked as if Play had started unless paused): applyPlaybackIntent pauses it.
		replacement, replPlayCalls, replPauseCalls := newTestPlayerWithControls(true)
		doneRes, _ := pending2.Update(types.SearchAndDownloadMusicMsg{
			Player:             replacement,
			VideoID:            testVideoID1,
			Generation:         pending2.playbackGen,
			IsSeek:             true,
			StartOffsetSeconds: 50,
		})
		doneModel := doneRes.(Model)
		if *replPauseCalls != 1 {
			t.Fatalf("replacement PauseCalls = %d, want 1", *replPauseCalls)
		}
		if *replPlayCalls != 0 {
			t.Fatalf("replacement PlayCalls = %d, want 0", *replPlayCalls)
		}
		if doneModel.IsPlaying() {
			t.Fatal("expected doneModel.IsPlaying()=false when seek started paused")
		}
		if len(statuses) == 0 || statuses[len(statuses)-1] != mprisStatusPaused {
			t.Fatalf("expected final MPRIS PlaybackStatus=%q, got %v", mprisStatusPaused, statuses)
		}
	})

	t.Run("PlayPause while seek is pending updates atomic flag and final player state", func(t *testing.T) {
		t.Parallel()

		model := newTestModel()
		model.FocusedOn = Player
		model.PlayedSeconds = 20
		initialPlayer, _, _ := newTestPlayerWithControls(true) // playing
		model.PlayerProcess = initialPlayer
		model.SelectedTrack = &SelectedTrack{
			initialSetupDone: true,
			PlaylistTrackObject: types.PlaylistTrackObject{
				Track: &musicpb.Song{
					VideoId:         testVideoID1,
					Title:           testSongTitle,
					DurationSeconds: 180,
				},
			},
		}

		var statuses []string
		model.DBusConn = &Instance{
			setPropFunc: func(_, property string, value any) error {
				if property == mprisPropPlaybackStatus {
					if str, ok := value.(string); ok {
						statuses = append(statuses, str)
					}
				}
				return nil
			},
		}

		seekRes, _ := model.Update(tea.KeyMsg{Type: tea.KeyRight})
		pending := seekRes.(Model)
		pending.cancelPlaybackForTest()
		if !pending.IsPlaying() {
			t.Fatal("expected IsPlaying()=true while playing seek is pending")
		}

		// User triggers PlayPause via DBus while replacement is pending.
		toggled, _ := pending.HandleMusicPausePlay()
		if !toggled.isPaused {
			t.Fatal("expected isPaused=true after PlayPause during pending seek")
		}
		if toggled.pendingPausedState == nil || !toggled.pendingPausedState.Load() {
			t.Fatal("expected pendingPausedState to reflect pause toggle during pending seek")
		}
		if toggled.IsPlaying() {
			t.Fatal("expected IsPlaying()=false after pausing during pending seek")
		}
		if len(statuses) == 0 || statuses[len(statuses)-1] != mprisStatusPaused {
			t.Fatalf("expected MPRIS PlaybackStatus=%q, got %v", mprisStatusPaused, statuses)
		}

		replacement, _, pauseCalls := newTestPlayerWithControls(false)
		doneRes, _ := toggled.Update(types.SearchAndDownloadMusicMsg{
			Player:             replacement,
			VideoID:            testVideoID1,
			Generation:         toggled.playbackGen,
			IsSeek:             true,
			StartOffsetSeconds: 30,
		})
		done := doneRes.(Model)
		if *pauseCalls != 1 {
			t.Fatalf("pauseCalls = %d, want 1", *pauseCalls)
		}
		if done.IsPlaying() {
			t.Fatal("expected replacement to remain paused")
		}
	})
}

func TestUpdate_SeekFailureReconcilesStateAndAllowsResume(t *testing.T) {
	t.Parallel()

	model := newTestModel()
	model.FocusedOn = Player
	model.PlayedSeconds = 25
	model.CoreDepsPath = &youtube.CoreDepsPath{FFmpeg: "ffmpeg", YtDlp: "yt-dlp"}
	initialPlayer, _, _ := newTestPlayerWithControls(true)
	model.PlayerProcess = initialPlayer
	model.SelectedTrack = &SelectedTrack{
		initialSetupDone: true,
		PlaylistTrackObject: types.PlaylistTrackObject{
			Track: &musicpb.Song{
				VideoId:         testVideoID1,
				Title:           testSongTitle,
				DurationSeconds: 180,
			},
		},
	}

	var propWrites []recordedDBusProp
	var signalEmits []recordedDBusSignal
	model.DBusConn = &Instance{
		setPropFunc: func(iface, property string, value any) error {
			propWrites = append(propWrites, recordedDBusProp{iface: iface, property: property, value: value})
			return nil
		},
		emitSignalFunc: func(path dbus.ObjectPath, name string, values ...any) error {
			signalEmits = append(signalEmits, recordedDBusSignal{path: path, name: name, values: values})
			return nil
		},
	}

	// Two consecutive pending seeks from confirmed position 25 -> 35 -> 65.
	res1, _ := model.Update(tea.KeyMsg{Type: tea.KeyRight})
	res2, _ := res1.(Model).Update(tea.KeyMsg{Type: tea.KeyShiftRight})
	seeking := res2.(Model)
	seeking.cancelPlaybackForTest()
	if seeking.PlayedSeconds != 65 {
		t.Fatalf("optimistic PlayedSeconds = %v, want 65", seeking.PlayedSeconds)
	}

	// Matching seek fails.
	failedRes, alertCmd := seeking.Update(types.SearchAndDownloadMusicMsg{
		VideoID:    testVideoID1,
		Generation: seeking.playbackGen,
		IsSeek:     true,
		Err:        errors.New("network down"),
	})
	failed := failedRes.(Model)
	if alertCmd == nil {
		t.Fatal("expected error alert cmd on seek failure")
	}
	if failed.PlayedSeconds != 25 {
		t.Fatalf("PlayedSeconds after seek failure = %v, want reverted 25", failed.PlayedSeconds)
	}
	if failed.hasPendingSeek || failed.playbackPending {
		t.Fatalf("expected pending flags cleared after failure, got hasPendingSeek=%v playbackPending=%v", failed.hasPendingSeek, failed.playbackPending)
	}
	if failed.IsPlaying() {
		t.Fatal("expected IsPlaying()=false after seek failure")
	}
	if len(signalEmits) != 0 {
		t.Fatalf("expected no Seeked signal on seek failure, got %+v", signalEmits)
	}

	wantMicros := int64(25 * 1_000_000)
	var lastPos any
	var lastStatus any
	for _, write := range propWrites {
		switch write.property {
		case mprisPropPosition:
			lastPos = write.value
		case mprisPropPlaybackStatus:
			lastStatus = write.value
		}
	}
	if lastPos != wantMicros {
		t.Fatalf("reconciled MPRIS Position = %v, want %d", lastPos, wantMicros)
	}
	if lastStatus != mprisStatusPaused {
		t.Fatalf("reconciled MPRIS PlaybackStatus = %v, want %q", lastStatus, mprisStatusPaused)
	}

	// Pressing PlayPause when stopped after failure resumes playback from confirmed position.
	resumed, resumeCmd := failed.HandleMusicPausePlay()
	resumed.cancelPlaybackForTest()
	if resumeCmd == nil {
		t.Fatal("expected HandleMusicPausePlay after seek failure to return playback cmd")
	}
	if !resumed.playbackPending || resumed.isPaused {
		t.Fatalf("expected resumed state pending & unpaused, got playbackPending=%v isPaused=%v", resumed.playbackPending, resumed.isPaused)
	}
	if !resumed.hasPendingSeek || resumed.pendingSeekTarget != 25 {
		t.Fatalf("expected resume from confirmed offset 25, got hasPendingSeek=%v target=%v", resumed.hasPendingSeek, resumed.pendingSeekTarget)
	}
}
