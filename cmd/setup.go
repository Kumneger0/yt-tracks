package cmd

import (
	"context"
	"fmt"

	"github.com/kumneger0/yt-tracks/internal/backend"
	"github.com/spf13/cobra"
)

func newSetupCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "setup",
		Short: "Extract and verify the local backend runtime",
		Long:  "Extract and verify the embedded local backend runtime in advance so yt-tracks launches instantly.",
		RunE: func(cmd *cobra.Command, args []string) error {
			parentCtx := cmd.Context()
			if parentCtx == nil {
				parentCtx = context.Background()
			}
			ctx, cancel := context.WithCancel(parentCtx)
			defer cancel()

			if err := backend.SetupEmbedded(ctx); err != nil {
				return fmt.Errorf("error during setup: %w", err)
			}
			return nil
		},
	}
}
