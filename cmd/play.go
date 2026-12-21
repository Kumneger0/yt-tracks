package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

func newPlayCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "play <query or YouTube URL>",
		Short: "Play a track, album, or playlist directly from a query or YouTube URL",
		Long: "Launch yt-tracks and immediately start playing the top matching track for a search query, " +
			"or resolve a YouTube / YouTube Music video, playlist, or album URL.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := strings.TrimSpace(strings.Join(args, " "))
			if target == "" {
				return fmt.Errorf("please provide a search query or YouTube URL")
			}
			return runWithLock(func() error {
				return runApp(cmd, appOptions{
					playTarget: target,
				})
			})
		},
	}
}
