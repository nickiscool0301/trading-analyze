package cli

import (
	"trading-analyze/internal/config"

	"github.com/spf13/cobra"
)

func NewRoot(cfg config.Config) *cobra.Command {
	return NewRootWithUniverseFactory(cfg, productionUniverseFactory)
}
