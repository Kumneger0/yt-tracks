package youtube

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	musicpb "github.com/kumneger0/yt-tracks/gen"
	"github.com/kumneger0/yt-tracks/internal/types"
)

func TestStreamAndDuration_IsFresh(t *testing.T) {
	const testAudioURL = "http://example.com/audio"

	tests := []struct {
		name     string
		input    *types.StreamAndDuration
		maxAge   time.Duration
		expected bool
	}{
		{
			name:     "nil object",
			input:    nil,
			maxAge:   StreamURLMaxAge,
			expected: false,
		},
		{
			name: "empty URL",
			input: &types.StreamAndDuration{
				URL:       "",
				Duration:  "120",
				FetchedAt: time.Now(),
			},
			maxAge:   StreamURLMaxAge,
			expected: false,
		},
		{
			name: "zero FetchedAt",
			input: &types.StreamAndDuration{
				URL:       testAudioURL,
				Duration:  "120",
				FetchedAt: time.Time{},
			},
			maxAge:   StreamURLMaxAge,
			expected: false,
		},
		{
			name: "expired FetchedAt",
			input: &types.StreamAndDuration{
				URL:       testAudioURL,
				Duration:  "120",
				FetchedAt: time.Now().Add(-25 * time.Minute),
			},
			maxAge:   20 * time.Minute,
			expected: false,
		},
		{
			name: "fresh FetchedAt",
			input: &types.StreamAndDuration{
				URL:       testAudioURL,
				Duration:  "120",
				FetchedAt: time.Now().Add(-5 * time.Minute),
			},
			maxAge:   20 * time.Minute,
			expected: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.input.IsFresh(tc.maxAge)
			if got != tc.expected {
				t.Errorf("IsFresh() = %v, want %v", got, tc.expected)
			}
		})
	}
}

const testMissingFFmpeg = "nonexistent-ffmpeg"

func TestSearchAndDownloadMusic_ClearsStreamAndDuration(t *testing.T) {
	track := &types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "test-video-id"},
		StreamAndDuration: &types.StreamAndDuration{
			URL:       "http://example.com/stream",
			Duration:  "180",
			FetchedAt: time.Now(),
		},
	}

	coreDeps := &CoreDepsPath{
		FFmpeg: testMissingFFmpeg,
		YtDlp:  "nonexistent-ytdlp",
	}

	cmd := SearchAndDownloadMusic(context.Background(), track, coreDeps, 1.0)
	if cmd == nil {
		t.Fatal("expected non-nil tea.Cmd")
	}

	_ = cmd()

	if track.StreamAndDuration != nil {
		t.Errorf("expected track.StreamAndDuration to be cleared to nil after playback call, got %+v", track.StreamAndDuration)
	}
}

type discardWriteCloser struct{}

func (discardWriteCloser) Write(p []byte) (int, error) {
	return len(p), nil
}

func (discardWriteCloser) Close() error {
	return nil
}

func TestSearchAndDownloadMusic_DirectURLBypassesYtDlp(t *testing.T) {
	directURL := "https://play.streamafrica.net/lofiradio"
	track := &types.PlaylistTrackObject{
		Track:     &musicpb.Song{VideoId: "lofi:box-lofi", Title: "Box Lofi"},
		IsLive:    true,
		DirectURL: directURL,
	}

	origCreate := createFFmpegStderr
	origExec := execFFmpegCommand
	t.Cleanup(func() {
		createFFmpegStderr = origCreate
		execFFmpegCommand = origExec
	})

	createFFmpegStderr = func(string) (io.WriteCloser, error) {
		return discardWriteCloser{}, nil
	}

	var seenBinary string
	var seenArgs []string
	execFFmpegCommand = func(_ context.Context, name string, args ...string) (*exec.Cmd, error) {
		seenBinary = name
		seenArgs = append([]string(nil), args...)
		return nil, errors.New("nonexistent-ffmpeg: executable file not found")
	}

	coreDeps := &CoreDepsPath{
		FFmpeg: testMissingFFmpeg,
		YtDlp:  "",
	}

	cmd := SearchAndDownloadMusic(context.Background(), track, coreDeps, 1.0)
	if cmd == nil {
		t.Fatal("expected non-nil tea.Cmd")
	}

	rawMsg := cmd()
	msg, ok := rawMsg.(types.SearchAndDownloadMusicMsg)
	if !ok {
		t.Fatalf("expected SearchAndDownloadMusicMsg, got %T", rawMsg)
	}
	if msg.Err == nil || !strings.Contains(msg.Err.Error(), testMissingFFmpeg) {
		t.Fatalf("expected ffmpeg start error proving yt-dlp was bypassed, got Err=%v", msg.Err)
	}
	if seenBinary != testMissingFFmpeg {
		t.Fatalf("ffmpeg binary = %q, want %q", seenBinary, testMissingFFmpeg)
	}
	if !slices.Contains(seenArgs, directURL) {
		t.Fatalf("expected direct URL %q in ffmpeg args %v", directURL, seenArgs)
	}
}

func TestSearchAndDownloadMusic_EmptyFFmpegReturnsClearError(t *testing.T) {
	track := &types.PlaylistTrackObject{
		Track:     &musicpb.Song{VideoId: "lofi:box-lofi", Title: "Box Lofi"},
		IsLive:    true,
		DirectURL: "https://play.streamafrica.net/lofiradio",
	}

	cmd := SearchAndDownloadMusic(context.Background(), track, &CoreDepsPath{}, 1.0)
	if cmd == nil {
		t.Fatal("expected non-nil tea.Cmd")
	}

	msg, ok := cmd().(types.SearchAndDownloadMusicMsg)
	if !ok {
		t.Fatalf("expected SearchAndDownloadMusicMsg, got %T", msg)
	}
	if msg.Err == nil || !strings.Contains(msg.Err.Error(), "ffmpeg") {
		t.Fatalf("expected descriptive ffmpeg error, got Err=%v", msg.Err)
	}
}

func TestBuildYtDlpArgs(t *testing.T) {
	// Case 1: no cookie, non-verbose default
	args := buildYtDlpArgs("vid123", "", false)
	expectedTarget := "https://www.youtube.com/watch?v=vid123"
	if !slices.Contains(args, expectedTarget) {
		t.Errorf("expected args to contain target URL %s, got %v", expectedTarget, args)
	}
	if slices.Contains(args, "-v") {
		t.Errorf("expected default args to not contain -v, got %v", args)
	}
	if slices.Contains(args, "--cookies") {
		t.Errorf("expected args to not contain --cookies, got %v", args)
	}
	if slices.Contains(args, "--config-locations") {
		t.Errorf("expected args to not contain --config-locations, got %v", args)
	}

	// Case 2: with cookie and explicit verbose mode
	args = buildYtDlpArgs("vid123", "/path/to/cookie.txt", true)
	if !slices.Contains(args, "-v") {
		t.Errorf("expected verbose args to contain -v, got %v", args)
	}
	cookieIdx := slices.Index(args, "--cookies")
	if cookieIdx == -1 || cookieIdx+1 >= len(args) || args[cookieIdx+1] != "/path/to/cookie.txt" {
		t.Errorf("expected --cookies flag with cookie path, got %v", args)
	}
}

func TestBuildYtDlpFallbackArgs(t *testing.T) {
	args := buildYtDlpFallbackArgs("vid123", "/path/to/cookie.txt")
	if !slices.Contains(args, "--ignore-config") {
		t.Errorf("expected fallback args to contain --ignore-config, got %v", args)
	}
	if !slices.Contains(args, "https://www.youtube.com/watch?v=vid123") {
		t.Errorf("expected fallback args to contain target URL, got %v", args)
	}
	cookieIdx := slices.Index(args, "--cookies")
	if cookieIdx == -1 || cookieIdx+1 >= len(args) || args[cookieIdx+1] != "/path/to/cookie.txt" {
		t.Errorf("expected fallback args to contain --cookies flag, got %v", args)
	}
}

func TestHelperYtDlpProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	switch os.Getenv("YT_DLP_HELPER_MODE") {
	case "fail":
		os.Exit(1)
	case "null_views":
		fmt.Print(`{"url":"https://example.com/audio.webm","duration":123,"view_count":null,"http_headers":{"User-Agent":"test"}}`)
		os.Exit(0)
	}
	fmt.Print(`{"url":"https://example.com/audio.webm","duration":123,"view_count":1022638641,"http_headers":{"User-Agent":"test"}}`)
	os.Exit(0)
}

func TestGetStreamURLAndDuration_NoDeadlineOnPrimaryOrFallback(t *testing.T) {
	origExec := execYtDlpCommand
	t.Cleanup(func() {
		execYtDlpCommand = origExec
	})

	var calls int
	var deadlines []bool
	execYtDlpCommand = func(execCtx context.Context, _ string, _ ...string) (*exec.Cmd, error) {
		calls++
		_, hasDeadline := execCtx.Deadline()
		deadlines = append(deadlines, hasDeadline)

		mode := "ok"
		if calls == 1 {
			mode = "fail"
		}
		cmd := exec.CommandContext(execCtx, os.Args[0], "-test.run=TestHelperYtDlpProcess")
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "YT_DLP_HELPER_MODE="+mode)
		return cmd, nil
	}

	result, err := GetStreamURLAndDuration(context.Background(), "vid123", "yt-dlp")
	if err != nil {
		t.Fatalf("GetStreamURLAndDuration returned unexpected error: %v", err)
	}
	if result == nil || result.URL != "https://example.com/audio.webm" {
		t.Fatalf("unexpected stream result: %+v", result)
	}
	if result.ViewCount != 1022638641 {
		t.Fatalf("ViewCount = %d, want 1022638641", result.ViewCount)
	}
	if calls != 2 {
		t.Fatalf("expected 2 yt-dlp invocations (primary + fallback), got %d", calls)
	}
	for idx, hasDeadline := range deadlines {
		if hasDeadline {
			t.Fatalf("expected no deadline on invocation %d", idx+1)
		}
	}
}

func TestGetStreamURLAndDuration_CanceledSkipsFallback(t *testing.T) {
	origExec := execYtDlpCommand
	t.Cleanup(func() {
		execYtDlpCommand = origExec
	})

	ctx, cancel := context.WithCancel(context.Background())
	var calls int
	execYtDlpCommand = func(execCtx context.Context, _ string, _ ...string) (*exec.Cmd, error) {
		calls++
		cancel()
		cmd := exec.CommandContext(execCtx, os.Args[0], "-test.run=TestHelperYtDlpProcess")
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "YT_DLP_HELPER_MODE=fail")
		return cmd, nil
	}

	_, err := GetStreamURLAndDuration(ctx, "vid123", "yt-dlp")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected fallback to be skipped after cancellation (1 call), got %d", calls)
	}
}

func TestGetStreamURLAndDuration_ParsesAndDefaultsViewCount(t *testing.T) {
	origExec := execYtDlpCommand
	t.Cleanup(func() {
		execYtDlpCommand = origExec
	})

	tests := []struct {
		name      string
		mode      string
		wantViews int64
	}{
		{name: "parses numeric view_count", mode: "ok", wantViews: 1022638641},
		{name: "handles null view_count", mode: "null_views", wantViews: 0},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			execYtDlpCommand = func(execCtx context.Context, _ string, _ ...string) (*exec.Cmd, error) {
				cmd := exec.CommandContext(execCtx, os.Args[0], "-test.run=TestHelperYtDlpProcess")
				cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "YT_DLP_HELPER_MODE="+testCase.mode)
				return cmd, nil
			}

			result, err := GetStreamURLAndDuration(context.Background(), "vid123", "yt-dlp")
			if err != nil {
				t.Fatalf("GetStreamURLAndDuration returned unexpected error: %v", err)
			}
			if result.ViewCount != testCase.wantViews {
				t.Fatalf("ViewCount = %d, want %d", result.ViewCount, testCase.wantViews)
			}
		})
	}
}

func TestClampVolume(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input float64
		want  float64
	}{
		{name: "negative", input: -0.25, want: 0},
		{name: "nan", input: math.NaN(), want: 0},
		{name: "zero", input: 0, want: 0},
		{name: "mid", input: 0.45, want: 0.45},
		{name: "one", input: 1.0, want: 1.0},
		{name: "above one", input: 1.5, want: 1.0},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := clampVolume(testCase.input); got != testCase.want {
				t.Fatalf("clampVolume(%v) = %v, want %v", testCase.input, got, testCase.want)
			}
		})
	}
}

func TestSearchAndDownloadMusicWithOptions_SeekPassesSSBeforeInput(t *testing.T) {
	cachedURL := "https://example.com/cached-audio.webm"
	track := &types.PlaylistTrackObject{
		Track: &musicpb.Song{VideoId: "vid-seek", Title: "Seek Track"},
		StreamAndDuration: &types.StreamAndDuration{
			URL:       cachedURL,
			Duration:  "300",
			FetchedAt: time.Now(),
		},
	}

	origCreate := createFFmpegStderr
	origExec := execFFmpegCommand
	t.Cleanup(func() {
		createFFmpegStderr = origCreate
		execFFmpegCommand = origExec
	})

	createFFmpegStderr = func(string) (io.WriteCloser, error) {
		return discardWriteCloser{}, nil
	}

	var seenArgs []string
	execFFmpegCommand = func(_ context.Context, _ string, args ...string) (*exec.Cmd, error) {
		seenArgs = append([]string(nil), args...)
		return nil, errors.New("stop before starting process")
	}

	cmd := SearchAndDownloadMusicWithOptions(
		context.Background(),
		track,
		&CoreDepsPath{FFmpeg: testMissingFFmpeg, YtDlp: ""},
		PlaybackOptions{
			StartOffsetSeconds: 42.5,
			Generation:         7,
			IsSeek:             true,
		},
	)
	if cmd == nil {
		t.Fatal("expected non-nil cmd")
	}

	msg, ok := cmd().(types.SearchAndDownloadMusicMsg)
	if !ok {
		t.Fatalf("expected SearchAndDownloadMusicMsg, got %T", msg)
	}
	if msg.Generation != 7 || !msg.IsSeek {
		t.Fatalf("unexpected msg metadata: Generation=%d IsSeek=%v", msg.Generation, msg.IsSeek)
	}
	if msg.StartOffsetSeconds != 42.5 {
		t.Fatalf("msg.StartOffsetSeconds = %v, want 42.5", msg.StartOffsetSeconds)
	}

	ssIdx := slices.Index(seenArgs, "-ss")
	inputIdx := slices.Index(seenArgs, "-i")
	if ssIdx == -1 || ssIdx+1 >= len(seenArgs) || seenArgs[ssIdx+1] != "42.500" {
		t.Fatalf("expected -ss 42.500 in ffmpeg args %v", seenArgs)
	}
	if inputIdx == -1 || ssIdx > inputIdx {
		t.Fatalf("expected -ss before -i in ffmpeg args %v", seenArgs)
	}
	if seenArgs[inputIdx+1] != cachedURL {
		t.Fatalf("expected cached URL %q after -i, got %q", cachedURL, seenArgs[inputIdx+1])
	}
}

func TestByteCounterReader_OffsetAndGeneration(t *testing.T) {
	payload := strings.Repeat("a", 17640) // 0.1s at 44100Hz * 2ch * 2bytes
	counter := &types.ByteCounterReader{
		R:             strings.NewReader(payload),
		OffsetSeconds: 30.0,
		Generation:    9,
	}

	buf := make([]byte, len(payload))
	nBytes, err := counter.Read(buf)
	if err != nil || nBytes != len(payload) {
		t.Fatalf("Read() = (%d, %v), want (%d, nil)", nBytes, err, len(payload))
	}

	gotSeconds := counter.CurrentSeconds()
	if gotSeconds < 30.09 || gotSeconds > 30.11 {
		t.Fatalf("CurrentSeconds() = %v, want ~30.1", gotSeconds)
	}

	select {
	case updateMsg := <-types.PlayedSecondsUpdateChan:
		if updateMsg.Generation != 9 {
			t.Fatalf("PlayedSecondsUpdateMsg.Generation = %d, want 9", updateMsg.Generation)
		}
		if updateMsg.CurrentSeconds < 30.09 || updateMsg.CurrentSeconds > 30.11 {
			t.Fatalf("PlayedSecondsUpdateMsg.CurrentSeconds = %v, want ~30.1", updateMsg.CurrentSeconds)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PlayedSecondsUpdateMsg")
	}
}

type fakePlaybackStarter struct {
	volume    float64
	playCount int
}

func (f *fakePlaybackStarter) SetVolume(vol float64) {
	f.volume = vol
}

func (f *fakePlaybackStarter) Play() {
	f.playCount++
}

func TestApplyInitialPlayerState_RespectsPausedIntent(t *testing.T) {
	t.Parallel()

	t.Run("starts playing by default", func(t *testing.T) {
		t.Parallel()
		starter := &fakePlaybackStarter{}
		applyInitialPlayerState(starter, PlaybackOptions{
			InitialVolume: 0.75,
			StartPaused:   false,
		})
		if starter.playCount != 1 {
			t.Fatalf("playCount = %d, want 1", starter.playCount)
		}
		if starter.volume != 0.75 {
			t.Fatalf("volume = %v, want 0.75", starter.volume)
		}
	})

	t.Run("skips Play when StartPaused is true", func(t *testing.T) {
		t.Parallel()
		starter := &fakePlaybackStarter{}
		applyInitialPlayerState(starter, PlaybackOptions{
			InitialVolume: 0.5,
			StartPaused:   true,
		})
		if starter.playCount != 0 {
			t.Fatalf("playCount = %d, want 0", starter.playCount)
		}
	})

	t.Run("PausedState atomic overrides StartPaused when toggled in flight", func(t *testing.T) {
		t.Parallel()
		pausedState := &atomic.Bool{}
		pausedState.Store(true)
		starter := &fakePlaybackStarter{}
		applyInitialPlayerState(starter, PlaybackOptions{
			InitialVolume: 0.5,
			StartPaused:   false,
			PausedState:   pausedState,
		})
		if starter.playCount != 0 {
			t.Fatalf("playCount = %d, want 0 when PausedState is true", starter.playCount)
		}

		pausedState.Store(false)
		resumedStarter := &fakePlaybackStarter{}
		applyInitialPlayerState(resumedStarter, PlaybackOptions{
			InitialVolume: 0.5,
			StartPaused:   true,
			PausedState:   pausedState,
		})
		if resumedStarter.playCount != 1 {
			t.Fatalf("playCount = %d, want 1 when PausedState is false", resumedStarter.playCount)
		}
	})
}
