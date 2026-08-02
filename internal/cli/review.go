package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"trading-analyze/internal/app"
	"trading-analyze/internal/config"
	"trading-analyze/internal/domain"
)

const maxResolutionBytes = 1 << 20

func newReviewCommand(cfg config.Config, factory AppFactory) *cobra.Command {
	review := &cobra.Command{Use: "review"}
	var status string
	var kind string
	var source string
	var ticker string
	var asJSON bool
	list := &cobra.Command{Use: "list", RunE: func(cmd *cobra.Command, _ []string) error {
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			cases, err := ops.ListReviews(cmd.Context(), app.ReviewFilter{Status: domain.ReviewStatus(status), Kind: domain.ReviewKind(kind), SourceID: source, Ticker: ticker})
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(cases)
			}
			for _, item := range cases {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", item.ID, item.Status, item.Kind); err != nil {
					return err
				}
			}
			return nil
		})
	}}
	list.Flags().StringVar(&status, "status", "", "review status")
	list.Flags().StringVar(&kind, "kind", "", "review kind")
	list.Flags().StringVar(&source, "source", "", "source ID")
	list.Flags().StringVar(&ticker, "ticker", "", "issuer ticker")
	list.Flags().BoolVar(&asJSON, "json", false, "emit JSON")
	var id, path string
	resolve := &cobra.Command{Use: "resolve", RunE: func(cmd *cobra.Command, _ []string) error {
		if id == "" || path == "" {
			return errors.New("--id and --resolution are required")
		}
		resolution, err := readResolution(path)
		if err != nil {
			return err
		}
		return withApp(cfg, factory, cmd.Context(), func(a *app.App) error {
			ops, err := requireOps(a)
			if err != nil {
				return err
			}
			return ops.ResolveReview(cmd.Context(), id, resolution)
		})
	}}
	resolve.Flags().StringVar(&id, "id", "", "review case ID")
	resolve.Flags().StringVar(&path, "resolution", "", "single JSON resolution file")
	review.AddCommand(list, resolve)
	return review
}

func readResolution(path string) (map[string]any, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	limited := io.LimitReader(f, maxResolutionBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(body) > maxResolutionBytes {
		return nil, errors.New("resolution exceeds maximum size")
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	var resolution map[string]any
	if err := decoder.Decode(&resolution); err != nil {
		return nil, fmt.Errorf("decode resolution: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, errors.New("resolution must contain a single JSON value")
	}
	if resolution == nil {
		return nil, errors.New("resolution must be a JSON object")
	}
	return resolution, nil
}

var _ = time.Time{}
