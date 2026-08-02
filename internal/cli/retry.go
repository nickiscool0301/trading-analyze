package cli

import (
	"errors"
	"github.com/spf13/cobra"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
)

func newRetryCommand(cfg config.Config, factory AppFactory) *cobra.Command {
	var id string
	cmd := &cobra.Command{Use: "retry", RunE: func(cmd *cobra.Command, _ []string) error {
		if id == "" {
			return errors.New("--run-id is required")
		}
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			return ops.Retry(cmd.Context(), id)
		})
	}}
	cmd.Flags().StringVar(&id, "run-id", "", "collection run ID")
	return cmd
}
