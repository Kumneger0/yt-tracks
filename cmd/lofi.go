package cmd

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode"

	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/spf13/cobra"
)

const (
	lofiDirectoryCLITimeout     = 30 * time.Second
	lofiDirectoryTimeoutMessage = "request timed out"
)

func newLofiStreamCmd() *cobra.Command {
	var listStations bool

	lofiCmd := &cobra.Command{
		Use:   "lofi-stream [station]",
		Short: "Play 24/7 lofi radio streams directly",
		Long:  "Open yt-tracks in Lofi Stream mode and optionally start playing a matching station.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if listStations {
				return printLofiStations(cmd.Context())
			}

			var stationQuery string
			if len(args) > 0 {
				stationQuery = args[0]
			}

			return runWithLock(func() error {
				return runApp(cmd, appOptions{
					startLofi:   true,
					lofiStation: stationQuery,
				})
			})
		},
	}

	lofiCmd.Flags().BoolVarP(&listStations, "list", "l", false, "list available lofi stream stations")
	return lofiCmd
}

func formatLofiDirectoryError(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
		return lofiDirectoryTimeoutMessage
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return lofiDirectoryTimeoutMessage
	}
	lowerErr := strings.ToLower(err.Error())
	if strings.Contains(lowerErr, "context deadline exceeded") || strings.Contains(lowerErr, "deadline_exceeded") {
		return lofiDirectoryTimeoutMessage
	}
	return err.Error()
}

func printLofiStations(parentCtx context.Context) error {
	cfg := config.GetUserConfig(runtime.GOOS)
	ctx, cancel := context.WithTimeout(parentCtx, lofiDirectoryCLITimeout)
	defer cancel()

	remote, err := lofi.FetchDirectory(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not fetch remote lofi directory (%s); showing built-in and custom stations.\n", formatLofiDirectoryError(err))
	}
	streams := lofi.AllStreams(cfg.LofiStreams, remote)
	for _, stream := range streams {
		popBadge := formatCLIStreamPopularity(stream)
		bitrateLabel := "-"
		if stream.Bitrate > 0 {
			bitrateLabel = fmt.Sprintf("%dk", stream.Bitrate)
		}
		fmt.Printf(
			"%-28s  %-10s  %-5s  %-30s  %s\n",
			sanitizeTerminalText(stream.ID),
			popBadge,
			bitrateLabel,
			sanitizeTerminalText(stream.Name),
			sanitizeTerminalText(stream.Description),
		)
	}
	return nil
}

var ansiEscapePattern = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])|\x9b[0-?]*[ -/]*[@-~]`)

func sanitizeTerminalText(raw string) string {
	cleaned := ansiEscapePattern.ReplaceAllString(raw, "")
	var builder strings.Builder
	builder.Grow(len(cleaned))
	for _, char := range cleaned {
		if char == '\n' || char == '\r' || char == '\t' {
			builder.WriteByte(' ')
			continue
		}
		if unicode.IsControl(char) {
			continue
		}
		builder.WriteRune(char)
	}
	return builder.String()
}

func formatCLIStreamPopularity(stream lofi.Stream) string {
	switch {
	case stream.IsCustom:
		return "Custom"
	case stream.Votes > 0:
		return "★ " + lofi.FormatCount(stream.Votes)
	default:
		return "Curated"
	}
}
