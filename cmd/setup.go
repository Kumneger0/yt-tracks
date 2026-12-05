package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/kumneger0/yt-tracks/internal/backend"
	"github.com/spf13/cobra"
)

func newSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Extract and verify the local backend runtime",
		Long:  "Extract and verify the embedded local backend runtime in advance so yt-tracks launches instantly.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 10*time.Minute)
			defer cancel()

			if err := backend.SetupEmbedded(ctx); err != nil {
				return fmt.Errorf("error during setup: %w", err)
			}
			return nil
		},
	}
}
