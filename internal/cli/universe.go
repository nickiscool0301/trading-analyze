package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/universe"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type UniverseSyncService interface {
	Sync(context.Context, universe.Input) (domain.UniverseSnapshot, error)
}

type HOSEVN30SyncService interface {
	SyncHOSEVN30(context.Context, time.Time, time.Time) (domain.UniverseSnapshot, error)
}

type UniverseServiceFactory func(config.Config) (UniverseSyncService, io.Closer, error)

func productionUniverseFactory(cfg config.Config) (UniverseSyncService, io.Closer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	application, closeApp, err := app.Build(ctx, cfg)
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
}

type closeFunc func() error

func (f closeFunc) Close() error {
	if f == nil {
		return nil
	}
	return f()
}

func NewRootWithUniverseFactory(cfg config.Config, factory UniverseServiceFactory) *cobra.Command {
	root := &cobra.Command{Use: "collector", Short: "Collect VN30 financial reports", SilenceUsage: true}
	root.AddCommand(newUniverseCommand(cfg, factory))
	return root
}

func newUniverseCommand(cfg config.Config, factory UniverseServiceFactory) *cobra.Command {
	return newUniverseCommandContext(cfg, func(_ context.Context, cfg config.Config) (UniverseSyncService, io.Closer, error) {
		return factory(cfg)
	})
}

type ContextUniverseServiceFactory func(context.Context, config.Config) (UniverseSyncService, io.Closer, error)

func newUniverseCommandContext(cfg config.Config, factory ContextUniverseServiceFactory) *cobra.Command {
	var file string
	var allowNoncanonical bool
	cmd := &cobra.Command{Use: "universe", Short: "Manage VN30 universe snapshots"}
	syncCmd := &cobra.Command{
		Use: "sync", Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return fmt.Errorf("sync accepts no positional arguments")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) (runErr error) {
			if file == "" {
				return errors.New("--file is required")
			}
			input, err := readUniverseInput(file)
			if err != nil {
				return fmt.Errorf("read universe input %q: %w", file, err)
			}
			if !input.Canonical && !allowNoncanonical {
				return universe.ErrNonCanonicalInput
			}
			if factory == nil {
				return errors.New("universe sync dependencies are not configured")
			}
			service, closer, err := factory(cmd.Context(), cfg)
			if err != nil {
				if closer != nil {
					return fmt.Errorf("create universe sync service: %w", errors.Join(err, closer.Close()))
				}
				return fmt.Errorf("create universe sync service: %w", err)
			}
			if closer == nil {
				return errors.New("create universe sync service: nil resource closer")
			}
			defer func() { runErr = errors.Join(runErr, closer.Close()) }()
			if service == nil {
				return errors.New("create universe sync service: nil service")
			}
			if _, err := service.Sync(cmd.Context(), input); err != nil {
				return fmt.Errorf("sync universe: %w", err)
			}
			return nil
		},
	}
	syncCmd.Flags().StringVar(&file, "file", "", "YAML universe snapshot input")
	syncCmd.Flags().BoolVar(&allowNoncanonical, "allow-noncanonical", false, "allow development snapshots")
	cmd.AddCommand(syncCmd)
	cmd.AddCommand(newHOSEVN30SyncCommand(cfg, factory))
	return cmd
}

func newHOSEVN30SyncCommand(cfg config.Config, factory ContextUniverseServiceFactory) *cobra.Command {
	var announcedAt string
	var effectiveFrom string
	cmd := &cobra.Command{
		Use: "sync-hose-vn30",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if factory == nil {
				return errors.New("universe sync dependencies are not configured")
			}
			announced, err := time.Parse(time.RFC3339, announcedAt)
			if err != nil {
				return fmt.Errorf("parse --announced-at: %w", err)
			}
			effective, err := time.Parse("2006-01-02", effectiveFrom)
			if err != nil {
				return fmt.Errorf("parse --effective-from: %w", err)
			}
			service, closer, err := factory(cmd.Context(), cfg)
			if err != nil {
				return fmt.Errorf("create universe sync service: %w", errors.Join(err, closeIfPresent(closer)))
			}
			if closer == nil {
				return errors.New("create universe sync service: nil resource closer")
			}
			defer closer.Close()
			indexService, ok := service.(HOSEVN30SyncService)
			if !ok {
				return errors.New("universe sync service does not support HOSE VN30 index sync")
			}
			if _, err := indexService.SyncHOSEVN30(cmd.Context(), announced, effective); err != nil {
				return fmt.Errorf("sync HOSE VN30: %w", err)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&announcedAt, "announced-at", "", "HOSE publication time in RFC3339")
	cmd.Flags().StringVar(&effectiveFrom, "effective-from", "", "VN30 effective date in YYYY-MM-DD")
	_ = cmd.MarkFlagRequired("announced-at")
	_ = cmd.MarkFlagRequired("effective-from")
	return cmd
}

func closeIfPresent(closer io.Closer) error {
	if closer == nil {
		return nil
	}
	return closer.Close()
}

func readUniverseInput(path string) (input universe.Input, readErr error) {
	f, err := os.Open(path)
	if err != nil {
		return universe.Input{}, err
	}
	defer func() { readErr = errors.Join(readErr, f.Close()) }()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&input); err != nil {
		return universe.Input{}, fmt.Errorf("decode YAML: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return universe.Input{}, errors.New("single YAML document required")
		}
		return universe.Input{}, fmt.Errorf("read second YAML document: %w", err)
	}
	return input, nil
}
