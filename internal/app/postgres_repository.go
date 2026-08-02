package app

import (
	"context"
	"time"

	"trading-analyze/internal/domain"
	"trading-analyze/internal/store/object"
	"trading-analyze/internal/store/postgres"
)

type postgresOperationsRepository struct{ repo *postgres.Repository }

func (r postgresOperationsRepository) ActiveSnapshot(ctx context.Context, asOf time.Time) (domain.UniverseSnapshot, error) {
	return r.repo.ActiveSnapshot(ctx, asOf)
}
func (r postgresOperationsRepository) Snapshot(ctx context.Context, id string) (domain.UniverseSnapshot, error) {
	return r.repo.Snapshot(ctx, id)
}
func (r postgresOperationsRepository) DueSources(ctx context.Context, now time.Time) ([]domain.Source, error) {
	return r.repo.DueSources(ctx, now)
}
func (r postgresOperationsRepository) AllSources(ctx context.Context, now time.Time) ([]domain.Source, error) {
	return r.repo.AllSources(ctx, now)
}
func (r postgresOperationsRepository) IssuerAt(ctx context.Context, ticker string, asOf time.Time) (domain.Issuer, error) {
	return r.repo.IssuerAt(ctx, ticker, asOf)
}
func (r postgresOperationsRepository) IssuerByID(ctx context.Context, id string) (domain.Issuer, error) {
	return r.repo.IssuerByID(ctx, id)
}
func (r postgresOperationsRepository) SourceIssuer(ctx context.Context, source domain.Source, asOf time.Time) (domain.Issuer, error) {
	return r.repo.SourceIssuer(ctx, source, asOf)
}
func (r postgresOperationsRepository) LastSuccessfulRun(ctx context.Context, sourceID, issuerID string) (time.Time, error) {
	return r.repo.LastSuccessfulRun(ctx, sourceID, issuerID)
}
func (r postgresOperationsRepository) Run(ctx context.Context, id string) (domain.CollectionRun, error) {
	return r.repo.GetRun(ctx, id)
}
func (r postgresOperationsRepository) ReviewList(ctx context.Context, filter ReviewFilter) ([]domain.ReviewCase, error) {
	return r.repo.ListReviewCases(ctx, postgres.ReviewFilter{Status: filter.Status, Kind: filter.Kind, SourceID: filter.SourceID, Ticker: filter.Ticker})
}
func (r postgresOperationsRepository) Resolve(ctx context.Context, id string, resolution map[string]any, now time.Time) error {
	_, err := r.repo.ResolveReviewCase(ctx, id, resolution, now)
	return err
}
func (r postgresOperationsRepository) Status(ctx context.Context) (Status, error) {
	counts, err := r.repo.Status(ctx)
	return Status{Sources: counts.Sources, Runs: counts.Runs, Documents: counts.Documents, CoverageGaps: counts.CoverageGaps, ReviewCases: counts.ReviewCases}, err
}
func (r postgresOperationsRepository) SourceFreshness(ctx context.Context, now time.Time) ([]SourceFreshness, error) {
	items, err := r.repo.SourceFreshness(ctx, now)
	result := make([]SourceFreshness, len(items))
	for i, item := range items {
		result[i] = SourceFreshness{ID: item.ID, Name: item.Name, Kind: item.Kind, Cadence: item.Cadence, Enabled: item.Enabled, LastSuccessfulFinishedAt: item.LastSuccessfulFinishedAt, LastAttemptedStartedAt: item.LastAttemptedStartedAt, LastAttemptedStatus: item.LastAttemptedStatus, Due: item.Due, Stale: item.Stale}
	}
	return result, err
}
func (r postgresOperationsRepository) ReconcileOrphans(ctx context.Context) (OrphanSummary, error) {
	counts, err := r.repo.ReconcileOrphans(ctx)
	return OrphanSummary{UnadoptedObjects: counts.StoredObjects, MissingObjects: counts.Documents, Reviews: counts.Publications}, err
}
func (r postgresOperationsRepository) ReconcileOrphansWithObjects(ctx context.Context, objects []object.VerifiedObject) (OrphanSummary, error) {
	counts, err := r.repo.ReconcileOrphansWithObjects(ctx, objects)
	return OrphanSummary{MissingObjects: counts.MissingObjects, UnadoptedObjects: counts.UnadoptedObjects, Reviews: counts.Reviews}, err
}
func (r postgresOperationsRepository) BackfillCursor(ctx context.Context, sourceID, issuerID string) (time.Time, error) {
	return r.repo.BackfillCursor(ctx, sourceID, issuerID)
}
func (r postgresOperationsRepository) SaveBackfillCursor(ctx context.Context, sourceID, issuerID string, next time.Time) error {
	return r.repo.SaveBackfillCursor(ctx, sourceID, issuerID, next)
}
