package cli

import (
	"encoding/json"
	"fmt"
	"github.com/spf13/cobra"
	"time"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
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
				if _, writeErr := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\tenabled=%t\tlast_success=%s\tlast_attempt=%s\tlast_attempt_status=%s\tdue=%t\tstale=%t\n", source.ID, source.Name, source.Kind, source.Cadence, source.Enabled, formatStatusTime(source.LastSuccessfulFinishedAt), formatStatusTime(source.LastAttemptedStartedAt), formatStatusStatus(source.LastAttemptedStatus), source.Due, source.Stale); writeErr != nil {
					return writeErr
				}
			}
			return err
		})
	}}
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON")
	return cmd
}

func formatStatusTime(value *time.Time) string {
	if value == nil {
		return "-"
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func formatStatusStatus(value domain.RunStatus) string {
	if value == "" {
		return "-"
	}
	return string(value)
}
