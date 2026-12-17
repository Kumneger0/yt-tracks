package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/ebitengine/oto/v3"
	"github.com/kumneger0/yt-tracks/internal/command"
	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/cookie"
	"github.com/kumneger0/yt-tracks/internal/types"
	"github.com/smallnest/ringbuffer"
)

var (
	otoContext         *oto.Context
	once               sync.Once
	createFFmpegStderr = func(name string) (io.WriteCloser, error) {
		return os.Create(name)
	}
	execFFmpegCommand = command.ExecCommand
	execYtDlpCommand  = command.ExecCommand
)

func getOtoContext() (*oto.Context, chan struct{}, error) {
	var readyChan chan struct{}
	var ctxErr error
	once.Do(func() {
		ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
			SampleRate:   44100,
			ChannelCount: 2,
			BufferSize:   0,
			Format:       oto.FormatSignedInt16LE,
		})
		readyChan = ready
		ctxErr = err
		otoContext = ctx
	})
	return otoContext, readyChan, ctxErr
}

type CoreDepsPath struct {
	FFmpeg string
	YtDlp  string
}

const StreamURLMaxAge = 20 * time.Minute

func clampVolume(volume float64) float64 {
	if math.IsNaN(volume) || volume < 0 {
		return 0
	}
	if volume > 1 {
		return 1
	}
	return volume
}

type PlaybackOptions struct {
	InitialVolume      float64
	StartOffsetSeconds float64
	Generation         uint64
	IsSeek             bool
	StartPaused        bool
	PausedState        *atomic.Bool
}

func (opts PlaybackOptions) shouldStartPaused() bool {
	if opts.PausedState != nil {
		return opts.PausedState.Load()
	}
	return opts.StartPaused
}

type playbackStarter interface {
	SetVolume(float64)
	Play()
}

func applyInitialPlayerState(player playbackStarter, opts PlaybackOptions) {
	player.SetVolume(clampVolume(opts.InitialVolume))
	if !opts.shouldStartPaused() {
		player.Play()
	}
}

func clampStartOffset(seconds float64) float64 {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return 0
	}
	return seconds
}

func SearchAndDownloadMusic(
	ctx context.Context,
	track *types.PlaylistTrackObject,
	coreDepsPath *CoreDepsPath,
	initialVolume float64,
) tea.Cmd {
	return SearchAndDownloadMusicWithOptions(ctx, track, coreDepsPath, PlaybackOptions{
		InitialVolume: initialVolume,
	})
}

//nolint:gocyclo
func SearchAndDownloadMusicWithOptions(
	ctx context.Context,
	track *types.PlaylistTrackObject,
	coreDepsPath *CoreDepsPath,
	opts PlaybackOptions,
) tea.Cmd {
	return func() tea.Msg {
		if track == nil || track.Track == nil {
			return nil
		}
		if ctx.Err() != nil {
			return nil
		}

		videoID := track.Track.VideoId
		streamAndDuration := track.StreamAndDuration
		startOffset := clampStartOffset(opts.StartOffsetSeconds)

		if coreDepsPath == nil {
			return types.SearchAndDownloadMusicMsg{
				Player:             nil,
				VideoID:            videoID,
				Err:                errors.New("failed to find necessary dependencies"),
				Generation:         opts.Generation,
				IsSeek:             opts.IsSeek,
				StartOffsetSeconds: startOffset,
			}
		}
		if coreDepsPath.FFmpeg == "" {
			return types.SearchAndDownloadMusicMsg{
				Player:             nil,
				VideoID:            videoID,
				Err:                errors.New("ffmpeg path is required for playback"),
				Generation:         opts.Generation,
				IsSeek:             opts.IsSeek,
				StartOffsetSeconds: startOffset,
			}
		}

		var streamURL *types.StreamAndDuration
		switch {
		case track.DirectURL != "":
			streamURL = &types.StreamAndDuration{
				URL:       track.DirectURL,
				Duration:  "0",
				FetchedAt: time.Now(),
			}
		case streamAndDuration != nil && streamAndDuration.IsFresh(StreamURLMaxAge):
			streamURL = streamAndDuration
		default:
			result, err := GetStreamURLAndDuration(ctx, videoID, coreDepsPath.YtDlp)
			if err != nil || result == nil {
				if ctx.Err() != nil {
					return nil
				}
				if err != nil {
					slog.Error(err.Error())
				}
				return types.SearchAndDownloadMusicMsg{
					Player:             nil,
					VideoID:            videoID,
					Err:                err,
					Generation:         opts.Generation,
					IsSeek:             opts.IsSeek,
					StartOffsetSeconds: startOffset,
				}
			}
			streamURL = result
		}
		track.StreamAndDuration = nil

		if ctx.Err() != nil {
			return nil
		}

		appConfig := config.GetConfig()
		logPath := os.TempDir()
		if appConfig != nil && appConfig.DebugDir != nil {
			logPath = *appConfig.DebugDir
		}
		ffStderr, err := createFFmpegStderr(filepath.Join(logPath, "ffstderr.log"))
		if err != nil {
			slog.Error(err.Error())
			return types.SearchAndDownloadMusicMsg{
				Player:             nil,
				VideoID:            videoID,
				StreamAndDuration:  streamURL,
				Err:                err,
				Generation:         opts.Generation,
				IsSeek:             opts.IsSeek,
				StartOffsetSeconds: startOffset,
			}
		}

		var headersBuf strings.Builder
		if streamURL.HTTPHeaders != nil {
			for k, v := range streamURL.HTTPHeaders {
				fmt.Fprintf(&headersBuf, "%s: %s\r\n", k, v)
			}
		}

		ffArgs := []string{
			"-reconnect", "1",
			"-reconnect_streamed", "1",
			"-reconnect_delay_max", "5",
			"-reconnect_on_network_error", "1",
			"-reconnect_on_http_error", "1",
		}
		if h := headersBuf.String(); h != "" {
			ffArgs = append(ffArgs, "-headers", h)
		}
		if startOffset > 0 {
			ffArgs = append(ffArgs, "-ss", strconv.FormatFloat(startOffset, 'f', 3, 64))
		}
		ffArgs = append(ffArgs,
			"-i", streamURL.URL,
			"-f", "s16le",
			"-ac", "2",
			"-ar", "44100",
			"pipe:1",
		)

		ffmpegCmd, err := execFFmpegCommand(ctx, coreDepsPath.FFmpeg, ffArgs...)
		if err != nil {
			_ = ffStderr.Close()
			slog.Error(err.Error())
			return types.SearchAndDownloadMusicMsg{
				Player:             nil,
				VideoID:            videoID,
				StreamAndDuration:  streamURL,
				Err:                err,
				Generation:         opts.Generation,
				IsSeek:             opts.IsSeek,
				StartOffsetSeconds: startOffset,
			}
		}

		pipeReader, pipeWriter := ringbuffer.New(1024 * 1024 * 5).Pipe()

		ffmpegCmd.Stderr = ffStderr
		ffmpegCmd.Stdout = pipeWriter

		if err := ffmpegCmd.Start(); err != nil {
			_ = pipeWriter.Close()
			_ = pipeReader.Close()
			if ffStderr != nil {
				_ = ffStderr.Close()
			}
			if ctx.Err() != nil {
				return nil
			}
			return types.SearchAndDownloadMusicMsg{
				Player:             nil,
				VideoID:            videoID,
				Err:                err,
				Generation:         opts.Generation,
				IsSeek:             opts.IsSeek,
				StartOffsetSeconds: startOffset,
			}
		}

		go func() {
			err := ffmpegCmd.Wait()
			if err != nil {
				slog.Info("ffmpeg exited", "err", err)
				_ = pipeWriter.CloseWithError(fmt.Errorf("ffmpeg: %w", err))
			} else {
				_ = pipeWriter.Close()
			}
		}()

		otoCtx, ready, err := getOtoContext()
		if err != nil {
			if ffmpegCmd.Process != nil {
				_ = command.KillProcess(ffmpegCmd.Process)
			}
			_ = pipeWriter.Close()
			_ = pipeReader.Close()
			if ffStderr != nil {
				_ = ffStderr.Close()
			}
			if ctx.Err() != nil {
				return nil
			}
			return types.SearchAndDownloadMusicMsg{
				Player:             nil,
				StreamAndDuration:  streamURL,
				VideoID:            videoID,
				Err:                err,
				Generation:         opts.Generation,
				IsSeek:             opts.IsSeek,
				StartOffsetSeconds: startOffset,
			}
		}
		if ready != nil {
			<-ready
		}

		if ctx.Err() != nil {
			if ffmpegCmd.Process != nil {
				_ = command.KillProcess(ffmpegCmd.Process)
			}
			_ = pipeWriter.Close()
			_ = pipeReader.Close()
			if ffStderr != nil {
				_ = ffStderr.Close()
			}
			return nil
		}

		counter := &types.ByteCounterReader{
			R:             pipeReader,
			OffsetSeconds: startOffset,
			Generation:    opts.Generation,
		}

		player := otoCtx.NewPlayer(counter)
		player.SetBufferSize(0)
		applyInitialPlayerState(player, opts)

		var once sync.Once
		cleanup := func() error {
			var closeErr error
			once.Do(func() {
				if ffmpegCmd.Process != nil {
					_ = command.KillProcess(ffmpegCmd.Process)
				}
				_ = pipeWriter.CloseWithError(fmt.Errorf("player closed"))
				_ = pipeReader.Close()
				if player != nil {
					player.Pause()
				}
				if ffStderr != nil {
					_ = ffStderr.Close()
				}
			})
			return closeErr
		}

		return types.SearchAndDownloadMusicMsg{
			Player: &types.Player{
				OtoPlayer:         player,
				ByteCounterReader: counter,
				Close:             cleanup,
				SetVolumeFunc:     player.SetVolume,
			},
			VideoID:            videoID,
			StreamAndDuration:  streamURL,
			Err:                nil,
			Generation:         opts.Generation,
			IsSeek:             opts.IsSeek,
			StartOffsetSeconds: startOffset,
		}
	}
}

func isYtDlpVerboseEnabled() bool {
	return os.Getenv("YT_TRACKS_YTDLP_VERBOSE") == "1"
}

func buildYtDlpArgs(videoID, cookiePath string, verbose bool) []string {
	targetURL := "https://www.youtube.com/watch?v=" + videoID
	args := []string{"-j", "--no-warnings"}
	if verbose {
		args = append(args, "-v")
	}

	if cookiePath != "" {
		args = append(args, "--cookies", cookiePath)
	}

	args = append(args, "-f", "ba[acodec=opus][tbr<=300]/ba[tbr<=300]/ba/b", targetURL)
	return args
}

func buildYtDlpFallbackArgs(videoID, cookiePath string) []string {
	targetURL := "https://www.youtube.com/watch?v=" + videoID
	fallbackArgs := []string{"--ignore-config", "-j", "--no-warnings", "-f", "ba[acodec=opus][tbr<=300]/ba[tbr<=300]/ba/b"}
	if cookiePath != "" {
		fallbackArgs = append(fallbackArgs, "--cookies", cookiePath)
	}
	fallbackArgs = append(fallbackArgs, targetURL)
	return fallbackArgs
}

func GetStreamURLAndDuration(ctx context.Context, videoID string, ytdlpPath string) (*types.StreamAndDuration, error) {
	cmdCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	appConfig := config.GetConfig()
	logPath := os.TempDir()
	if appConfig != nil && appConfig.DebugDir != nil {
		logPath = *appConfig.DebugDir
	}
	ytDlpError, err := os.Create(filepath.Join(logPath, "yt-dlp-error.log"))
	if err != nil {
		slog.Error(err.Error())
	}

	cookiePath := cookie.EnsureCookieFile()
	args := buildYtDlpArgs(videoID, cookiePath, isYtDlpVerboseEnabled())

	cmd, err := execYtDlpCommand(cmdCtx, ytdlpPath, args...)
	if err != nil {
		slog.Error(err.Error())
		return nil, err
	}
	cmd.Stderr = ytDlpError
	outBytes, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		slog.Error(err.Error())
		fallbackArgs := buildYtDlpFallbackArgs(videoID, cookiePath)
		fallbackCtx, fallbackCancel := context.WithCancel(ctx)
		defer fallbackCancel()
		cmd, err = execYtDlpCommand(fallbackCtx, ytdlpPath, fallbackArgs...)
		if err != nil {
			slog.Error(err.Error())
			return nil, err
		}
		cmd.Stderr = ytDlpError
		outBytes, err = cmd.Output()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			slog.Error(err.Error())
			return nil, fmt.Errorf("failed to fetch metadata using yt-dlp: %w", err)
		}
	}

	var data struct {
		URL         string            `json:"url"`
		Duration    float64           `json:"duration"`
		ViewCount   int64             `json:"view_count"`
		HTTPHeaders map[string]string `json:"http_headers"`
	}
	if err := json.Unmarshal(outBytes, &data); err != nil {
		slog.Error(err.Error())
		return nil, fmt.Errorf("failed to parse yt-dlp metadata: %w", err)
	}

	if data.URL == "" {
		err := fmt.Errorf("empty stream url returned by yt-dlp for video: %s", videoID)
		slog.Error(err.Error())
		return nil, err
	}

	if data.HTTPHeaders == nil {
		data.HTTPHeaders = make(map[string]string)
	}
	cookieHeader := ""
	for key, value := range data.HTTPHeaders {
		if strings.EqualFold(key, "Cookie") {
			delete(data.HTTPHeaders, key)
			if cookieHeader == "" && strings.TrimSpace(value) != "" {
				cookieHeader = value
			}
		}
	}
	if cookieHeader == "" {
		cookieHeader = cookie.GetCookieHeader()
	}
	if cookieHeader != "" {
		data.HTTPHeaders["Cookie"] = cookieHeader
	}

	durationInSeconds := int64(data.Duration)
	return &types.StreamAndDuration{
		URL:         data.URL,
		Duration:    strconv.FormatInt(durationInSeconds, 10),
		ViewCount:   max(data.ViewCount, 0),
		HTTPHeaders: data.HTTPHeaders,
		FetchedAt:   time.Now(),
	}, nil
}
