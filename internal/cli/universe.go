package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/universe"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type UniverseSyncService interface {
	Sync(context.Context, universe.Input) (domain.UniverseSnapshot, error)
}

type UniverseServiceFactory func(config.Config) (UniverseSyncService, io.Closer, error)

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
		RunE: func(cmd *cobra.Command, _ []string) error {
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
				return fmt.Errorf("create universe sync service: %w", err)
			}
			if closer == nil {
				return errors.New("create universe sync service: nil resource closer")
			}
			defer func() { _ = closer.Close() }()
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

func readUniverseInput(path string) (universe.Input, error) {
	f, err := os.Open(path)
	if err != nil {
		return universe.Input{}, err
	}
	defer f.Close()
	var input universe.Input
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	if err := decoder.Decode(&input); err != nil {
		return universe.Input{}, fmt.Errorf("decode YAML: %w", err)
	}
	return input, nil
}
