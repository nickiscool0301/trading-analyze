package cli

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
)

func newCollectCommand(cfg config.Config, factory AppFactory) *cobra.Command {
	collect := &cobra.Command{Use: "collect", Short: "Collect source documents"}
	var allow bool
	collect.AddCommand(&cobra.Command{Use: "incremental", RunE: func(cmd *cobra.Command, _ []string) error {
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			return ops.Incremental(cmd.Context(), allow)
		})
	}})
	var years int
	backfill := &cobra.Command{Use: "backfill", RunE: func(cmd *cobra.Command, _ []string) error {
		if years <= 0 {
			return errors.New("--years must be positive")
		}
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			return ops.Backfill(cmd.Context(), years, allow)
		})
	}}
	backfill.Flags().IntVar(&years, "years", 5, "completed fiscal years")
	var ticker string
	var from string
	issuer := &cobra.Command{Use: "issuer", RunE: func(cmd *cobra.Command, _ []string) error {
		if ticker == "" || from == "" {
			return errors.New("--ticker and --from are required")
		}
		date, err := time.Parse("2006-01-02", from)
		if err != nil {
			return fmt.Errorf("parse --from: %w", err)
		}
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			return ops.CollectIssuer(cmd.Context(), ticker, date, allow)
		})
	}}
	issuer.Flags().StringVar(&ticker, "ticker", "", "issuer ticker")
	issuer.Flags().StringVar(&from, "from", "", "start date")
	collect.PersistentFlags().BoolVar(&allow, "allow-noncanonical", false, "allow development snapshots")
	collect.AddCommand(backfill, issuer)
	return collect
}

var _ context.Context
