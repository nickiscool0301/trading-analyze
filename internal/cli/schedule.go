package cli

import (
	"github.com/spf13/cobra"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
)

func newScheduleCommand(cfg config.Config, factory AppFactory) *cobra.Command {
	return &cobra.Command{Use: "schedule", RunE: func(cmd *cobra.Command, _ []string) error {
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			if a.Scheduler == nil {
				return app.ErrNotConfigured
			}
			return a.Scheduler.Start(cmd.Context())
		})
	}}
}
