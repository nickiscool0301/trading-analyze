package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/store/object"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/universe"
	"trading-analyze/internal/validate"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type UniverseSyncService interface {
	Sync(context.Context, universe.Input) (domain.UniverseSnapshot, error)
}

type UniverseServiceFactory func(config.Config) (UniverseSyncService, io.Closer, error)

func productionUniverseFactory(cfg config.Config) (UniverseSyncService, io.Closer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("open PostgreSQL: %w", err)
	}
	if err := postgres.Migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("migrate PostgreSQL: %w", err)
	}
	objects, err := object.New(ctx, cfg)
	if err != nil {
		pool.Close()
		return nil, nil, fmt.Errorf("open object store: %w", err)
	}
	validator := validate.New(cfg.MaxDocumentBytes, validate.NewClamAV(cfg.ClamAVAddress, 30*time.Second))
	service := universe.New(fetch.New(cfg), validator, objects, postgres.New(pool))
	return service, closeFunc(func() error { pool.Close(); return nil }), nil
}

type closeFunc func() error

func (f closeFunc) Close() error { return f() }

func NewRootWithUniverseFactory(cfg config.Config, factory UniverseServiceFactory) *cobra.Command {
	root := &cobra.Command{Use: "collector", Short: "Collect VN30 financial reports", SilenceUsage: true}
	root.AddCommand(newUniverseCommand(cfg, factory))
	return root
}

func newUniverseCommand(cfg config.Config, factory UniverseServiceFactory) *cobra.Command {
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
			service, closer, err := factory(cfg)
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
	return cmd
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
