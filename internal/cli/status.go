package cli

import (
	"encoding/json"
	"fmt"
	"github.com/spf13/cobra"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
)

func newStatusCommand(cfg config.Config, factory AppFactory) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{Use: "status", RunE: func(cmd *cobra.Command, _ []string) error {
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			status, err := ops.Status(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(status)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Sources\t%d\nRuns\t%d\nDocuments\t%d\nCoverage Gaps\t%d\nReview Cases\t%d\n", status.Sources, status.Runs, status.Documents, status.CoverageGaps, status.ReviewCases)
			for _, source := range status.SourceFreshness {
				if _, writeErr := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\tenabled=%t\tdue=%t\tstale=%t\n", source.ID, source.Name, source.Kind, source.Cadence, source.Enabled, source.Due, source.Stale); writeErr != nil {
					return writeErr
				}
			}
			return err
		})
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON")
	return cmd
}
