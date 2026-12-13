package cmd

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"time"

	"github.com/kumneger0/yt-tracks/internal/config"
	"github.com/kumneger0/yt-tracks/internal/lofi"
	"github.com/spf13/cobra"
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

func printLofiStations(parentCtx context.Context) error {
	cfg := config.GetUserConfig(runtime.GOOS)
	ctx, cancel := context.WithTimeout(parentCtx, 4*time.Second)
	defer cancel()

	remote, err := lofi.FetchDirectory(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not fetch remote lofi directory (%v); showing built-in and custom stations.\n", err)
	}
	streams := lofi.AllStreams(cfg.LofiStreams, remote)
	for _, stream := range streams {
		popBadge := formatCLIStreamPopularity(stream)
		bitrateLabel := "-"
		if stream.Bitrate > 0 {
			bitrateLabel = fmt.Sprintf("%dk", stream.Bitrate)
		}
		fmt.Printf("%-28s  %-10s  %-5s  %-30s  %s\n", stream.ID, popBadge, bitrateLabel, stream.Name, stream.Description)
	}
	return nil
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
