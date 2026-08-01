package cli

import (
	"trading-analyze/internal/config"

	"github.com/spf13/cobra"
)

func NewRoot(cfg config.Config) *cobra.Command {
	_ = cfg
	return &cobra.Command{
		Use:          "collector",
		Short:        "Collect VN30 financial reports",
		SilenceUsage: true,
	}
}
