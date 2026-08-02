package cli

import (
	"context"
	"io"

	"trading-analyze/internal/app"
	"trading-analyze/internal/config"

	"github.com/spf13/cobra"
)

func NewRoot(cfg config.Config) *cobra.Command {
	return NewRootWithApp(cfg, productionAppFactory)
}

type AppFactory func(context.Context, config.Config) (*app.App, func() error, error)

func productionAppFactory(ctx context.Context, cfg config.Config) (*app.App, func() error, error) {
	return app.Build(ctx, cfg)
}

func NewRootWithApp(cfg config.Config, factory AppFactory) *cobra.Command {
	root := &cobra.Command{Use: "collector", Short: "Collect VN30 financial reports", SilenceUsage: true}
	root.AddCommand(newUniverseCommandFromApp(cfg, factory))
	root.AddCommand(newCollectCommand(cfg, factory))
	root.AddCommand(newStatusCommand(cfg, factory))
	root.AddCommand(newReviewCommand(cfg, factory))
	root.AddCommand(newRetryCommand(cfg, factory))
	root.AddCommand(newReconcileCommand(cfg, factory))
	root.AddCommand(newScheduleCommand(cfg, factory))
	return root
}

func newUniverseCommandFromApp(cfg config.Config, factory AppFactory) *cobra.Command {
	return newUniverseCommandContext(cfg, func(ctx context.Context, cfg config.Config) (UniverseSyncService, io.Closer, error) {
		application, closeApp, err := factory(ctx, cfg)
		if err != nil {
			return nil, closeFunc(closeApp), err
		}
		if application == nil || application.Universe == nil {
			if closeApp != nil {
				_ = closeApp()
			}
			return nil, nil, app.ErrNotConfigured
		}
		return application.Universe, closeFunc(closeApp), nil
	})
}
