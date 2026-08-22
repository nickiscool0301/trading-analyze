package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/store/object"
)

var (
	ErrCleanRunNotRetryable  = errors.New("clean succeeded collection run is not retryable")
	ErrReviewAlreadyResolved = errors.New("review case is already resolved")
	ErrSourceIssuerMapping   = errors.New("source ticker does not resolve to one active issuer")
)

type ReviewFilter struct {
	Status   domain.ReviewStatus
	Kind     domain.ReviewKind
	SourceID string
	IssuerID string
	Ticker   string
}

type StatusCounts struct{ Sources, Runs, Documents, CoverageGaps, ReviewCases int }
type OrphanCounts struct{ StoredObjects, Publications, Documents, MissingObjects, UnadoptedObjects, Reviews int }

type SourceFreshness struct {
	ID                       string
	Name                     string
	Kind                     domain.SourceKind
	Cadence                  string
	Enabled                  bool
	LastSuccessfulFinishedAt *time.Time
	LastAttemptedStartedAt   *time.Time
	LastAttemptedStatus      domain.RunStatus
	Due                      bool
	Stale                    bool
}

func (r *Repository) SourceFreshness(ctx context.Context, now time.Time) ([]SourceFreshness, error) {
	rows, err := r.pool.Query(ctx, `SELECT s.id, s.name, s.owner_kind, s.cadence, s.enabled, success.finished_at, attempt.started_at, COALESCE(attempt.status, '') FROM sources s LEFT JOIN LATERAL (SELECT finished_at FROM collection_runs WHERE source_id=s.id AND status='succeeded' ORDER BY finished_at DESC LIMIT 1) success ON true LEFT JOIN LATERAL (SELECT started_at, status FROM collection_runs WHERE source_id=s.id ORDER BY started_at DESC LIMIT 1) attempt ON true ORDER BY s.id`, now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []SourceFreshness
	for rows.Next() {
		var item SourceFreshness
		if err := rows.Scan(&item.ID, &item.Name, &item.Kind, &item.Cadence, &item.Enabled, &item.LastSuccessfulFinishedAt, &item.LastAttemptedStartedAt, &item.LastAttemptedStatus); err != nil {
			return nil, err
		}
		item.Due, item.Stale, err = domain.SourceFreshness(item.Enabled, item.Cadence, now.UTC(), item.LastSuccessfulFinishedAt, item.LastAttemptedStartedAt, item.LastAttemptedStatus)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) ActiveSnapshot(ctx context.Context, asOf time.Time) (domain.UniverseSnapshot, error) {
	var snapshot domain.UniverseSnapshot
	date := asOf.UTC().Format("2006-01-02")
	if err := r.pool.QueryRow(ctx, `SELECT id, name, announced_at, effective_from, effective_to, evidence_url, evidence_sha256, evidence_object_key, canonical FROM universe_snapshots WHERE effective_from <= $1 AND (effective_to IS NULL OR effective_to >= $1) ORDER BY effective_from DESC, id DESC LIMIT 1`, date).Scan(&snapshot.ID, &snapshot.Name, &snapshot.AnnouncedAt, &snapshot.EffectiveFrom, &snapshot.EffectiveTo, &snapshot.EvidenceURL, &snapshot.EvidenceSHA256, &snapshot.EvidenceObjectKey, &snapshot.Canonical); err != nil {
		return snapshot, err
	}
	rows, err := r.pool.Query(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes, COALESCE(x.value, '') FROM universe_memberships m JOIN issuers i ON i.id=m.issuer_id LEFT JOIN LATERAL (SELECT value FROM issuer_identifiers WHERE issuer_id=i.id AND kind='ticker' AND valid_from <= $2::date AND (valid_to IS NULL OR valid_to >= $2::date) ORDER BY valid_from DESC LIMIT 1) x ON true WHERE m.snapshot_id=$1 ORDER BY i.id`, snapshot.ID, date)
	if err != nil {
		return snapshot, err
	}
	defer rows.Close()
	for rows.Next() {
		var issuer domain.Issuer
		var month, day int16
		var scopes []string
		if scanErr := rows.Scan(&issuer.ID, &issuer.LegalName, &month, &day, &scopes, &issuer.Ticker); scanErr != nil {
			return snapshot, scanErr
		}
		issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay = time.Month(month), int(day)
		issuer.ExpectedScopes = make([]domain.ReportScope, len(scopes))
		for i := range scopes {
			issuer.ExpectedScopes[i] = domain.ReportScope(scopes[i])
		}
		snapshot.Members = append(snapshot.Members, issuer)
	}
	return snapshot, rows.Err()
}

func (r *Repository) Snapshot(ctx context.Context, id string) (domain.UniverseSnapshot, error) {
	var snapshot domain.UniverseSnapshot
	if err := r.pool.QueryRow(ctx, `SELECT id, name, announced_at, effective_from, effective_to, evidence_url, evidence_sha256, evidence_object_key, canonical FROM universe_snapshots WHERE id=$1`, id).Scan(&snapshot.ID, &snapshot.Name, &snapshot.AnnouncedAt, &snapshot.EffectiveFrom, &snapshot.EffectiveTo, &snapshot.EvidenceURL, &snapshot.EvidenceSHA256, &snapshot.EvidenceObjectKey, &snapshot.Canonical); err != nil {
		return snapshot, err
	}
	rows, err := r.pool.Query(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes, COALESCE(x.value, '') FROM universe_memberships m JOIN issuers i ON i.id=m.issuer_id LEFT JOIN LATERAL (SELECT value FROM issuer_identifiers WHERE issuer_id=i.id AND kind='ticker' ORDER BY valid_from DESC LIMIT 1) x ON true WHERE m.snapshot_id=$1 ORDER BY i.id`, id)
	if err != nil {
		return snapshot, err
	}
	defer rows.Close()
	for rows.Next() {
		var issuer domain.Issuer
		var month, day int16
		var scopes []string
		if err := rows.Scan(&issuer.ID, &issuer.LegalName, &month, &day, &scopes, &issuer.Ticker); err != nil {
			return snapshot, err
		}
		issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay = time.Month(month), int(day)
		issuer.ExpectedScopes = make([]domain.ReportScope, len(scopes))
		for i := range scopes {
			issuer.ExpectedScopes[i] = domain.ReportScope(scopes[i])
		}
		snapshot.Members = append(snapshot.Members, issuer)
	}
	return snapshot, rows.Err()
}

func (r *Repository) DueSources(ctx context.Context, now time.Time) ([]domain.Source, error) {
	rows, err := r.pool.Query(ctx, `SELECT s.id, COALESCE(s.issuer_id::text, ''), s.owner_kind, s.name, s.seed_url, s.adapter_kind, s.cadence, s.allowed_artifact_hosts, s.enabled, COALESCE(NULLIF(s.ticker_hint, ''), x.value, '') FROM sources s LEFT JOIN LATERAL (SELECT value FROM issuer_identifiers WHERE issuer_id=s.issuer_id AND kind='ticker' AND valid_from <= $1::date AND (valid_to IS NULL OR valid_to >= $1::date) ORDER BY valid_from DESC LIMIT 1) x ON true LEFT JOIN LATERAL (SELECT finished_at FROM collection_runs WHERE source_id=s.id AND status='succeeded' ORDER BY finished_at DESC LIMIT 1) last ON true WHERE s.enabled AND (s.owner_kind='exchange' OR last.finished_at IS NULL OR (s.owner_kind='issuer_ir' AND last.finished_at < $2 - interval '7 days')) ORDER BY s.id`, now.UTC().Format("2006-01-02"), now.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Source
	for rows.Next() {
		var source domain.Source
		if err := rows.Scan(&source.ID, &source.IssuerID, &source.OwnerKind, &source.Name, &source.SeedURL, &source.AdapterKind, &source.Cadence, &source.AllowedArtifactHosts, &source.Enabled, &source.Ticker); err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	return result, rows.Err()
}

func (r *Repository) AllSources(ctx context.Context, now time.Time) ([]domain.Source, error) {
	rows, err := r.pool.Query(ctx, `SELECT s.id, COALESCE(s.issuer_id::text, ''), s.owner_kind, s.name, s.seed_url, s.adapter_kind, s.cadence, s.allowed_artifact_hosts, s.enabled, COALESCE(NULLIF(s.ticker_hint, ''), x.value, '') FROM sources s LEFT JOIN LATERAL (SELECT value FROM issuer_identifiers WHERE issuer_id=s.issuer_id AND kind='ticker' AND valid_from <= $1::date AND (valid_to IS NULL OR valid_to >= $1::date) ORDER BY valid_from DESC LIMIT 1) x ON true WHERE s.enabled ORDER BY s.id`, now.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []domain.Source
	for rows.Next() {
		var source domain.Source
		if err := rows.Scan(&source.ID, &source.IssuerID, &source.OwnerKind, &source.Name, &source.SeedURL, &source.AdapterKind, &source.Cadence, &source.AllowedArtifactHosts, &source.Enabled, &source.Ticker); err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	return result, rows.Err()
}

func (r *Repository) IssuerAt(ctx context.Context, ticker string, asOf time.Time) (domain.Issuer, error) {
	var issuer domain.Issuer
	var month, day int16
	var scopes []string
	err := r.pool.QueryRow(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes, x.value FROM issuers i JOIN issuer_identifiers x ON x.issuer_id=i.id WHERE x.kind='ticker' AND upper(trim(x.value))=upper(trim($1)) AND x.valid_from <= $2::date AND (x.valid_to IS NULL OR x.valid_to >= $2::date) ORDER BY x.valid_from DESC LIMIT 1`, ticker, asOf.UTC().Format("2006-01-02")).Scan(&issuer.ID, &issuer.LegalName, &month, &day, &scopes, &issuer.Ticker)
	if err != nil {
		return domain.Issuer{}, err
	}
	issuer.FiscalYearEndMonth, issuer.FiscalYearEndDay = time.Month(month), int(day)
	issuer.ExpectedScopes = make([]domain.ReportScope, len(scopes))
	for i := range scopes {
		issuer.ExpectedScopes[i] = domain.ReportScope(scopes[i])
	}
	return issuer, nil
}

func (r *Repository) IssuerByID(ctx context.Context, id string) (domain.Issuer, error) {
	return scanIssuer(r.pool.QueryRow(ctx, `SELECT id, legal_name, fiscal_year_end_month, fiscal_year_end_day, expected_scopes FROM issuers WHERE id=$1`, id))
}

func (r *Repository) SourceIssuer(ctx context.Context, source domain.Source, asOf time.Time) (domain.Issuer, error) {
	ticker := strings.ToUpper(strings.TrimSpace(source.Ticker))
	if ticker == "" && source.IssuerID != "" {
		return scanIssuerWithTicker(r.pool.QueryRow(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes, COALESCE(x.value, '')
FROM issuers i
LEFT JOIN LATERAL (
  SELECT value FROM issuer_identifiers
  WHERE issuer_id=i.id AND kind='ticker' AND valid_from <= $2::date AND (valid_to IS NULL OR valid_to >= $2::date)
  ORDER BY valid_from DESC LIMIT 1
) x ON true
WHERE i.id=$1`, source.IssuerID, asOf.UTC().Format("2006-01-02")))
	}
	if ticker == "" {
		return domain.Issuer{}, fmt.Errorf("%w: source %s has no ticker hint", ErrSourceIssuerMapping, source.ID)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Issuer{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.Issuer{}, err
	}
	rows, err := tx.Query(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes, x.value FROM issuers i JOIN issuer_identifiers x ON x.issuer_id=i.id WHERE x.kind='ticker' AND upper(trim(x.value))=$1 AND x.valid_from <= $2::date AND (x.valid_to IS NULL OR x.valid_to >= $2::date) ORDER BY i.id`, ticker, asOf.UTC().Format("2006-01-02"))
	if err != nil {
		return domain.Issuer{}, err
	}
	var matches []domain.Issuer
	for rows.Next() {
		issuer, scanErr := scanIssuerWithTicker(rows)
		if scanErr != nil {
			rows.Close()
			return domain.Issuer{}, scanErr
		}
		matches = append(matches, issuer)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return domain.Issuer{}, err
	}
	rows.Close()
	if len(matches) == 0 {
		rows, err = tx.Query(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes, x.value FROM issuers i JOIN issuer_identifiers x ON x.issuer_id=i.id WHERE x.kind='ticker' AND upper(trim(x.value))=$1 ORDER BY i.id`, ticker)
		if err != nil {
			return domain.Issuer{}, err
		}
		for rows.Next() {
			issuer, scanErr := scanIssuerWithTicker(rows)
			if scanErr != nil {
				rows.Close()
				return domain.Issuer{}, scanErr
			}
			matches = append(matches, issuer)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return domain.Issuer{}, err
		}
		rows.Close()
	}
	if len(matches) != 1 {
		return domain.Issuer{}, fmt.Errorf("%w: source %s ticker %s matched %d issuers", ErrSourceIssuerMapping, source.ID, ticker, len(matches))
	}
	if _, err := tx.Exec(ctx, "UPDATE sources SET issuer_id=$2, ticker_hint=$3 WHERE id=$1", source.ID, matches[0].ID, ticker); err != nil {
		return domain.Issuer{}, fmt.Errorf("persist source %s issuer mapping: %w", source.ID, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Issuer{}, err
	}
	return matches[0], nil
}

func (r *Repository) LastSuccessfulRun(ctx context.Context, sourceID, issuerID string) (time.Time, error) {
	var value *time.Time
	if err := r.pool.QueryRow(ctx, `SELECT max(finished_at) FROM collection_runs WHERE source_id=$1 AND issuer_id=$2 AND status='succeeded'`, sourceID, uuidArg(issuerID)).Scan(&value); err != nil {
		return time.Time{}, err
	}
	if value == nil {
		return time.Time{}, nil
	}
	return value.UTC(), nil
}

func (r *Repository) BackfillCursor(ctx context.Context, sourceID, issuerID string) (time.Time, error) {
	var value *time.Time
	if err := r.pool.QueryRow(ctx, `SELECT next_window_start FROM collection_cursors WHERE source_id=$1 AND issuer_id=$2`, sourceID, issuerID).Scan(&value); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return time.Time{}, nil
		}
		return time.Time{}, err
	}
	if value == nil {
		return time.Time{}, nil
	}
	return value.UTC(), nil
}

func (r *Repository) SaveBackfillCursor(ctx context.Context, sourceID, issuerID string, next time.Time) error {
	var value any
	if !next.IsZero() {
		value = next.UTC().Format("2006-01-02")
	}
	_, err := r.pool.Exec(ctx, `INSERT INTO collection_cursors (source_id, issuer_id, next_window_start) VALUES ($1, $2, $3) ON CONFLICT (source_id, issuer_id) DO UPDATE SET next_window_start=EXCLUDED.next_window_start, updated_at=now()`, sourceID, issuerID, value)
	return err
}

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
	rows, err := r.pool.Query(ctx, `SELECT rc.id, rc.kind, rc.status, COALESCE(rc.source_id, ''), COALESCE(rc.issuer_id::text, ''), COALESCE(rc.candidate_id::text, ''), COALESCE(rc.coverage_gap_id::text, ''), rc.details, rc.resolution, rc.created_at, rc.resolved_at FROM review_cases rc LEFT JOIN LATERAL (SELECT value FROM issuer_identifiers WHERE issuer_id=rc.issuer_id AND kind='ticker' AND valid_from <= CURRENT_DATE AND (valid_to IS NULL OR valid_to >= CURRENT_DATE) ORDER BY valid_from DESC LIMIT 1) x ON true WHERE ($1='' OR rc.status=$1) AND ($2='' OR rc.kind=$2) AND ($3='' OR rc.source_id=$3) AND ($4='' OR rc.issuer_id::text=$4) AND ($5='' OR upper(trim(x.value))=upper(trim($5))) ORDER BY rc.created_at, rc.id`, string(filter.Status), string(filter.Kind), filter.SourceID, filter.IssuerID, filter.Ticker)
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
	row := r.pool.QueryRow(ctx, `SELECT id, universe_snapshot_id, source_id, COALESCE(issuer_id::text, ''), window_start, window_end, cursor, COALESCE(page_fingerprint, ''), status, summary, started_at, finished_at FROM collection_runs WHERE id=$1`, id)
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

const adoptUnattachedReviewQuery = `INSERT INTO review_cases (kind, status, details)
SELECT 'invalid_document', 'open', jsonb_build_object('object_key', $1::text, 'sha256', $2::text, 'reason', 'verified object adopted without document linkage')
WHERE NOT EXISTS (SELECT 1 FROM documents WHERE object_sha256=$2)
  AND NOT EXISTS (SELECT 1 FROM review_cases WHERE kind='invalid_document' AND status='open' AND details->>'object_key'=$1 AND details->>'reason'='verified object adopted without document linkage')`

func (r *Repository) ReconcileOrphansWithObjects(ctx context.Context, objects []object.VerifiedObject) (OrphanCounts, error) {
	var out OrphanCounts
	keys := make([]string, len(objects))
	for i := range objects {
		keys[i] = objects[i].Key
	}
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM stored_objects WHERE NOT (object_key = ANY($1::text[])) AND COALESCE(metadata->>'kind', '') <> 'universe_snapshot_evidence' AND NOT EXISTS (SELECT 1 FROM universe_snapshots WHERE evidence_object_key=stored_objects.object_key)`, keys).Scan(&out.MissingObjects); err != nil {
		return out, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return out, err
	}
	for _, verified := range objects {
		if !verified.Valid {
			details := map[string]any{"object_key": verified.Key, "expected_sha256": verified.SHA256, "expected_size": verified.Size, "actual_sha256": verified.ActualSHA256, "actual_size": verified.ActualSize, "reason": "verified object failed content verification", "error": verified.ValidationErr}
			detailsJSON, err := jsonValue(details)
			if err != nil {
				return out, err
			}
			rows, err := tx.Exec(ctx, `INSERT INTO review_cases (kind, status, details) SELECT 'invalid_document', 'open', $1::jsonb WHERE NOT EXISTS (SELECT 1 FROM review_cases WHERE kind='invalid_document' AND status='open' AND details->>'object_key'=$2::text AND details->>'reason'='verified object failed content verification')`, detailsJSON, verified.Key)
			if err != nil {
				return out, err
			}
			out.Reviews += int(rows.RowsAffected())
			continue
		}
		if verified.SHA256 == "" || verifiedObjectKey(verified.SHA256) != verified.Key || verified.Size <= 0 || verified.ActualSHA256 != verified.SHA256 || verified.ActualSize != verified.Size {
			return out, fmt.Errorf("refuse to adopt verified object %q: invalid verified metadata", verified.Key)
		}
		var rawMetadata []byte
		if err := tx.QueryRow(ctx, `SELECT metadata FROM stored_objects WHERE sha256=$1 OR object_key=$2`, verified.SHA256, verified.Key).Scan(&rawMetadata); err == nil {
			var metadata map[string]any
			if err := json.Unmarshal(rawMetadata, &metadata); err != nil {
				return out, err
			}
			if metadata["kind"] == "universe_snapshot_evidence" {
				continue
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return out, err
		} else {
			var evidence bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM universe_snapshots WHERE evidence_object_key=$1)`, verified.Key).Scan(&evidence); err != nil {
				return out, err
			}
			if evidence {
				continue
			}
		}
		mediaType := verified.MediaType
		if mediaType == "" {
			mediaType = "application/octet-stream"
		}
		stored := domain.StoredObject{SHA256: verified.SHA256, MediaType: mediaType, ByteLength: verified.Size, ObjectKey: verified.Key, ScanStatus: "clean"}
		var existing domain.StoredObject
		err := tx.QueryRow(ctx, `SELECT sha256, media_type, byte_length, object_key, scan_status FROM stored_objects WHERE sha256=$1 OR object_key=$2`, stored.SHA256, stored.ObjectKey).Scan(&existing.SHA256, &existing.MediaType, &existing.ByteLength, &existing.ObjectKey, &existing.ScanStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, err := tx.Exec(ctx, `INSERT INTO stored_objects (sha256, media_type, byte_length, object_key, scan_status, metadata) VALUES ($1, $2, $3, $4, 'clean', '{}'::jsonb)`, stored.SHA256, stored.MediaType, stored.ByteLength, stored.ObjectKey); err != nil {
				return out, fmt.Errorf("adopt verified object %q: %w", stored.ObjectKey, err)
			}
			out.UnadoptedObjects++
		} else if err != nil {
			return out, err
		} else if existing.SHA256 != stored.SHA256 || existing.ObjectKey != stored.ObjectKey || existing.ByteLength != stored.ByteLength {
			return out, fmt.Errorf("verified object metadata conflicts for key %q or SHA %q", stored.ObjectKey, stored.SHA256)
		}
		rows, err := tx.Exec(ctx, adoptUnattachedReviewQuery, stored.ObjectKey, stored.SHA256)
		if err != nil {
			return out, err
		}
		out.Reviews += int(rows.RowsAffected())
	}
	rows, err := tx.Exec(ctx, `INSERT INTO review_cases (kind, status, details) SELECT 'invalid_document', 'open', jsonb_build_object('object_key', o.object_key, 'reason', 'verified object is missing from object store') FROM stored_objects o WHERE NOT (o.object_key = ANY($1::text[])) AND COALESCE(o.metadata->>'kind', '') <> 'universe_snapshot_evidence' AND NOT EXISTS (SELECT 1 FROM universe_snapshots WHERE evidence_object_key=o.object_key) AND NOT EXISTS (SELECT 1 FROM review_cases rc WHERE rc.kind='invalid_document' AND rc.status='open' AND rc.details->>'object_key'=o.object_key)`, keys)
	if err != nil {
		return out, err
	}
	out.Reviews += int(rows.RowsAffected())
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func verifiedObjectKey(sha string) string {
	if len(sha) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(sha); err != nil {
		return ""
	}
	return path.Join("sha256", sha[:2], sha[2:4], sha)
}
