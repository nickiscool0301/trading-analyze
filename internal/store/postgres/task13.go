package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"trading-analyze/internal/domain"
)

var (
	ErrCleanRunNotRetryable  = errors.New("clean succeeded collection run is not retryable")
	ErrReviewAlreadyResolved = errors.New("review case is already resolved")
)

type ReviewFilter struct {
	Status   domain.ReviewStatus
	Kind     domain.ReviewKind
	SourceID string
	IssuerID string
}

type StatusCounts struct{ Sources, Runs, Documents, CoverageGaps, ReviewCases int }
type OrphanCounts struct{ StoredObjects, Publications, Documents int }

func (r *Repository) Status(ctx context.Context) (StatusCounts, error) {
	var out StatusCounts
	queries := []*int{&out.Sources, &out.Runs, &out.Documents, &out.CoverageGaps, &out.ReviewCases}
	tables := []string{"sources", "collection_runs", "documents", "coverage_gaps", "review_cases"}
	for i, table := range tables {
		if err := r.pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(queries[i]); err != nil {
			return StatusCounts{}, fmt.Errorf("count %s: %w", table, err)
		}
	}
	return out, nil
}

func (r *Repository) ListReviewCases(ctx context.Context, filter ReviewFilter) ([]domain.ReviewCase, error) {
	rows, err := r.pool.Query(ctx, `SELECT id, kind, status, COALESCE(source_id, ''), COALESCE(issuer_id::text, ''), COALESCE(candidate_id::text, ''), COALESCE(coverage_gap_id::text, ''), details, resolution, created_at, resolved_at FROM review_cases WHERE ($1='' OR status=$1) AND ($2='' OR kind=$2) AND ($3='' OR source_id=$3) AND ($4='' OR issuer_id::text=$4) ORDER BY created_at, id`, string(filter.Status), string(filter.Kind), filter.SourceID, filter.IssuerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]domain.ReviewCase, 0)
	for rows.Next() {
		item, err := scanReview(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) ResolveReviewCase(ctx context.Context, id string, resolution map[string]any, now time.Time) (domain.ReviewCase, error) {
	body, err := json.Marshal(resolution)
	if err != nil {
		return domain.ReviewCase{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.ReviewCase{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.ReviewCase{}, err
	}
	row := tx.QueryRow(ctx, `UPDATE review_cases SET status=$2, resolution=$3, resolved_at=$4 WHERE id=$1 AND status=$5 RETURNING id, kind, status, COALESCE(source_id, ''), COALESCE(issuer_id::text, ''), COALESCE(candidate_id::text, ''), COALESCE(coverage_gap_id::text, ''), details, resolution, created_at, resolved_at`, id, domain.ReviewResolved, body, now, domain.ReviewOpen)
	item, err := scanReview(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ReviewCase{}, ErrReviewAlreadyResolved
		}
		return domain.ReviewCase{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ReviewCase{}, err
	}
	return item, nil
}

func (r *Repository) RetryRun(ctx context.Context, id string) (domain.CollectionRun, error) {
	run, err := r.GetRun(ctx, id)
	if err != nil {
		return domain.CollectionRun{}, err
	}
	if run.Status == domain.RunSucceeded && run.Summary.Rejected == 0 && run.Summary.ReviewCases == 0 {
		return domain.CollectionRun{}, ErrCleanRunNotRetryable
	}
	if run.Status != domain.RunFailed && run.Status != domain.RunPartial {
		return domain.CollectionRun{}, fmt.Errorf("run %q is not retryable", id)
	}
	return run, nil
}

func (r *Repository) GetRun(ctx context.Context, id string) (domain.CollectionRun, error) {
	row := r.pool.QueryRow(ctx, `SELECT id, source_id, COALESCE(issuer_id::text, ''), window_start, window_end, cursor, COALESCE(page_fingerprint, ''), status, summary, started_at, finished_at FROM collection_runs WHERE id=$1`, id)
	return scanRun(row)
}

func (r *Repository) ReconcileOrphans(ctx context.Context) (OrphanCounts, error) {
	var out OrphanCounts
	queries := []struct {
		target *int
		sql    string
	}{
		{&out.StoredObjects, `SELECT count(*) FROM stored_objects o WHERE NOT EXISTS (SELECT 1 FROM documents d WHERE d.object_sha256=o.sha256)`},
		{&out.Documents, `SELECT count(*) FROM documents d WHERE NOT EXISTS (SELECT 1 FROM publications p WHERE p.document_id=d.id)`},
		{&out.Publications, `SELECT count(*) FROM publications p WHERE NOT EXISTS (SELECT 1 FROM documents d WHERE d.id=p.document_id)`},
	}
	for _, query := range queries {
		if err := r.pool.QueryRow(ctx, query.sql).Scan(query.target); err != nil {
			return OrphanCounts{}, err
		}
	}
	return out, nil
}
