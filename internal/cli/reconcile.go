package cli

import (
	"github.com/spf13/cobra"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
)

func newReconcileCommand(cfg config.Config, factory AppFactory) *cobra.Command {
	return &cobra.Command{Use: "reconcile", RunE: func(cmd *cobra.Command, _ []string) error {
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			return ops.Reconcile(cmd.Context())
		})
	}}
}
