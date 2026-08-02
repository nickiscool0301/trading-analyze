package cli

import (
	"context"
	"errors"
	"fmt"
	"io"

	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
)

func withApp(cfg config.Config, factory AppFactory, ctx context.Context, run func(*app.App) error) (err error) {
	if factory == nil {
		return errors.New("application factory is not configured")
	}
	application, closeApp, err := factory(ctx, cfg)
	if err != nil {
		return fmt.Errorf("build application: %w", err)
	}
	if closeApp != nil {
		defer func() { err = errors.Join(err, closeApp()) }()
	}
	if application == nil {
		return errors.New("build application: nil app")
	}
	return run(application)
}

func requireOps(a *app.App) (app.Operations, error) {
	if a.Operations == nil {
		return nil, app.ErrNotConfigured
	}
	return a.Operations, nil
}

func outputWriter(cmd interface{ OutOrStdout() io.Writer }) io.Writer { return cmd.OutOrStdout() }
