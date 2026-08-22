package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/coverage"
	"trading-analyze/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

// One global xact-scoped lock serializes collection writes and reconciliation in v1.
// It favors correctness over report-level throughput; finer keys can be introduced later.
const evidenceAdvisoryLockName = "trading-analyze:financial-report-evidence"

var ErrIdentityConflict = errors.New("supplied ID conflicts with natural-key record")

func identityConflict(operation string, err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", operation, ErrIdentityConflict)
	}
	return fmt.Errorf("%s: %w", operation, err)
}

func New(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func uuidArg(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func jsonValue(value any) ([]byte, error) {
	if value == nil {
		return []byte("{}"), nil
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("marshal JSON: %w", err)
	}
	return b, nil
}

type rowScanner interface{ Scan(...any) error }

func scanIssuer(row rowScanner) (domain.Issuer, error) {
	var out domain.Issuer
	var month, day int16
	var scopes []string
	if err := row.Scan(&out.ID, &out.LegalName, &month, &day, &scopes); err != nil {
		return out, err
	}
	out.FiscalYearEndMonth, out.FiscalYearEndDay, out.ExpectedScopes = time.Month(month), int(day), make([]domain.ReportScope, len(scopes))
	for i := range scopes {
		out.ExpectedScopes[i] = domain.ReportScope(scopes[i])
	}
	return out, nil
}

func scanIssuerWithTicker(row rowScanner) (domain.Issuer, error) {
	var out domain.Issuer
	var month, day int16
	var scopes []string
	if err := row.Scan(&out.ID, &out.LegalName, &month, &day, &scopes, &out.Ticker); err != nil {
		return domain.Issuer{}, err
	}
	out.FiscalYearEndMonth, out.FiscalYearEndDay = time.Month(month), int(day)
	out.ExpectedScopes = make([]domain.ReportScope, len(scopes))
	for i := range scopes {
		out.ExpectedScopes[i] = domain.ReportScope(scopes[i])
	}
	return out, nil
}

func scanReview(row rowScanner) (domain.ReviewCase, error) {
	var out domain.ReviewCase
	var details, resolution []byte
	if err := row.Scan(&out.ID, &out.Kind, &out.Status, &out.SourceID, &out.IssuerID, &out.CandidateID, &out.CoverageGapID, &details, &resolution, &out.CreatedAt, &out.ResolvedAt); err != nil {
		return out, err
	}
	if err := json.Unmarshal(details, &out.Details); err != nil {
		return out, err
	}
	if resolution != nil {
		if err := json.Unmarshal(resolution, &out.Resolution); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (r *Repository) UpsertIssuer(ctx context.Context, issuer domain.Issuer) (domain.Issuer, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Issuer{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.Issuer{}, err
	}
	out, err := upsertIssuerTx(ctx, tx, issuer)
	if err != nil {
		return domain.Issuer{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Issuer{}, err
	}
	return out, nil
}

func upsertIssuerTx(ctx context.Context, tx pgx.Tx, issuer domain.Issuer) (domain.Issuer, error) {
	scopes := make([]string, len(issuer.ExpectedScopes))
	for i := range issuer.ExpectedScopes {
		scopes[i] = string(issuer.ExpectedScopes[i])
	}
	if len(scopes) == 0 {
		scopes = []string{"consolidated", "separate"}
	}
	row := tx.QueryRow(ctx, `INSERT INTO issuers (id, legal_name, fiscal_year_end_month, fiscal_year_end_day, expected_scopes)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, COALESCE(NULLIF($3, 0), 12), COALESCE(NULLIF($4, 0), 31), $5)
ON CONFLICT (id) DO UPDATE SET legal_name=EXCLUDED.legal_name, fiscal_year_end_month=EXCLUDED.fiscal_year_end_month,
fiscal_year_end_day=EXCLUDED.fiscal_year_end_day, expected_scopes=EXCLUDED.expected_scopes
RETURNING id, legal_name, fiscal_year_end_month, fiscal_year_end_day, expected_scopes`, uuidArg(issuer.ID), issuer.LegalName, int16(issuer.FiscalYearEndMonth), int16(issuer.FiscalYearEndDay), scopes)
	stored, err := scanIssuer(row)
	if err != nil {
		return domain.Issuer{}, fmt.Errorf("upsert issuer: %w", err)
	}
	if issuer.Ticker != "" || issuer.Venue != "" {
		for kind, value := range map[string]string{"ticker": issuer.Ticker, "venue": issuer.Venue} {
			if value == "" {
				continue
			}
			from := time.Now().UTC().Truncate(24 * time.Hour)
			if err := validateIdentifierRange(tx, ctx, kind, value, stored.ID, from, nil); err != nil {
				return domain.Issuer{}, err
			}
			if err := insertIdentifier(tx, ctx, stored.ID, kind, value, from, nil); err != nil {
				return domain.Issuer{}, fmt.Errorf("upsert issuer identifier: %w", err)
			}
		}
	}
	stored.Ticker, stored.Venue = issuer.Ticker, issuer.Venue
	return stored, nil
}

func (r *Repository) UpsertSource(ctx context.Context, source domain.Source) (domain.Source, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Source{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.Source{}, err
	}
	out, err := upsertSourceTx(ctx, tx, source)
	if err != nil {
		return domain.Source{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Source{}, err
	}
	return out, nil
}

func (r *Repository) SyncSources(ctx context.Context, sources []domain.Source, _ time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return err
	}
	ids := make([]string, 0, len(sources))
	for _, source := range sources {
		ids = append(ids, source.ID)
	}
	if _, err := tx.Exec(ctx, `UPDATE sources SET enabled=false WHERE NOT (id = ANY($1::text[]))`, ids); err != nil {
		return fmt.Errorf("disable removed sources: %w", err)
	}
	for _, source := range sources {
		if _, err := upsertSourceTx(ctx, tx, source); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func upsertSourceTx(ctx context.Context, tx pgx.Tx, source domain.Source) (domain.Source, error) {
	row := tx.QueryRow(ctx, `INSERT INTO sources (id, issuer_id, ticker_hint, owner_kind, name, seed_url, adapter_kind, cadence, allowed_artifact_hosts, enabled)
VALUES ($1, $2::uuid, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (id) DO UPDATE SET issuer_id=EXCLUDED.issuer_id, owner_kind=EXCLUDED.owner_kind, name=EXCLUDED.name, seed_url=EXCLUDED.seed_url,
adapter_kind=EXCLUDED.adapter_kind, cadence=EXCLUDED.cadence, allowed_artifact_hosts=EXCLUDED.allowed_artifact_hosts, enabled=EXCLUDED.enabled, ticker_hint=EXCLUDED.ticker_hint
RETURNING id, COALESCE(issuer_id::text, ''), ticker_hint, owner_kind, name, seed_url, adapter_kind, cadence, allowed_artifact_hosts, enabled`, source.ID, uuidArg(source.IssuerID), strings.ToUpper(strings.TrimSpace(source.Ticker)), source.OwnerKind, source.Name, source.SeedURL, source.AdapterKind, source.Cadence, source.AllowedArtifactHosts, source.Enabled)
	var out domain.Source
	if err := row.Scan(&out.ID, &out.IssuerID, &out.Ticker, &out.OwnerKind, &out.Name, &out.SeedURL, &out.AdapterKind, &out.Cadence, &out.AllowedArtifactHosts, &out.Enabled); err != nil {
		return out, fmt.Errorf("upsert source: %w", err)
	}
	out.Ticker = source.Ticker
	return out, nil
}

func (r *Repository) CreateUniverseSnapshot(ctx context.Context, snapshot domain.UniverseSnapshot) (domain.UniverseSnapshot, error) {
	return r.syncUniverse(ctx, snapshot, false)
}

func (r *Repository) SyncUniverse(ctx context.Context, snapshot domain.UniverseSnapshot) (domain.UniverseSnapshot, error) {
	return r.syncUniverse(ctx, snapshot, true)
}

func (r *Repository) syncUniverse(ctx context.Context, snapshot domain.UniverseSnapshot, requireVN30 bool) (domain.UniverseSnapshot, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.UniverseSnapshot{}, err
	}
	out, err := syncUniverseTx(ctx, tx, snapshot, requireVN30)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.UniverseSnapshot{}, err
	}
	return out, nil
}

func syncUniverseTx(ctx context.Context, tx pgx.Tx, snapshot domain.UniverseSnapshot, requireVN30 bool) (domain.UniverseSnapshot, error) {
	resolved := make([]domain.Issuer, 0, len(snapshot.Members))
	var err error
	for _, member := range snapshot.Members {
		var issuer domain.Issuer
		if member.ID != "" {
			issuer, err = scanIssuer(tx.QueryRow(ctx, `SELECT id, legal_name, fiscal_year_end_month, fiscal_year_end_day, expected_scopes FROM issuers WHERE id=$1`, member.ID))
		} else {
			issuer, err = resolveIssuerAt(tx, ctx, member, snapshot.EffectiveFrom, snapshot.EffectiveTo)
		}
		if err != nil {
			return domain.UniverseSnapshot{}, fmt.Errorf("resolve issuer %q: %w", member.LegalName, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE issuers SET legal_name=$2 WHERE id=$1`, issuer.ID, member.LegalName); err != nil {
			return domain.UniverseSnapshot{}, fmt.Errorf("update issuer: %w", err)
		}
		for kind, value := range map[string]string{"ticker": member.Ticker, "venue": member.Venue} {
			if value == "" {
				continue
			}
			owned, err := identifierRangeOwned(tx, ctx, issuer.ID, kind, value, snapshot.EffectiveFrom, snapshot.EffectiveTo)
			if err != nil {
				return domain.UniverseSnapshot{}, err
			}
			if owned {
				continue
			}
			if err := validateIdentifierRange(tx, ctx, kind, value, issuer.ID, snapshot.EffectiveFrom, snapshot.EffectiveTo); err != nil {
				return domain.UniverseSnapshot{}, err
			}
			if err := insertIdentifier(tx, ctx, issuer.ID, kind, value, snapshot.EffectiveFrom, snapshot.EffectiveTo); err != nil {
				return domain.UniverseSnapshot{}, fmt.Errorf("upsert issuer identifier: %w", err)
			}
		}
		issuer.Ticker, issuer.Venue = member.Ticker, member.Venue
		resolved = append(resolved, issuer)
	}
	issuerIDs := make(map[string]struct{}, len(resolved))
	for _, issuer := range resolved {
		issuerIDs[issuer.ID] = struct{}{}
	}
	if requireVN30 && (len(resolved) != 30 || len(issuerIDs) != 30) {
		return domain.UniverseSnapshot{}, domain.ErrUniverseCardinality
	}
	row := tx.QueryRow(ctx, `INSERT INTO universe_snapshots (id, name, announced_at, effective_from, effective_to, evidence_url, evidence_sha256, evidence_object_key, canonical)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (name, effective_from) DO NOTHING
RETURNING id, name, announced_at, effective_from, effective_to, evidence_url, evidence_sha256, evidence_object_key, canonical`, uuidArg(snapshot.ID), snapshot.Name, snapshot.AnnouncedAt, snapshot.EffectiveFrom, snapshot.EffectiveTo, snapshot.EvidenceURL, snapshot.EvidenceSHA256, snapshot.EvidenceObjectKey, snapshot.Canonical)
	var out domain.UniverseSnapshot
	inserted := true
	if err := row.Scan(&out.ID, &out.Name, &out.AnnouncedAt, &out.EffectiveFrom, &out.EffectiveTo, &out.EvidenceURL, &out.EvidenceSHA256, &out.EvidenceObjectKey, &out.Canonical); err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return out, fmt.Errorf("create universe snapshot: %w", err)
		}
		inserted = false
		if err := tx.QueryRow(ctx, `SELECT id, name, announced_at, effective_from, effective_to, evidence_url, evidence_sha256, evidence_object_key, canonical FROM universe_snapshots WHERE name=$1 AND effective_from=$2`, snapshot.Name, snapshot.EffectiveFrom).Scan(&out.ID, &out.Name, &out.AnnouncedAt, &out.EffectiveFrom, &out.EffectiveTo, &out.EvidenceURL, &out.EvidenceSHA256, &out.EvidenceObjectKey, &out.Canonical); err != nil {
			return out, identityConflict("create universe snapshot", err)
		}
		if snapshot.ID != "" && snapshot.ID != out.ID {
			return out, identityConflict("create universe snapshot", pgx.ErrNoRows)
		}
	}
	if !sameUniverseSnapshot(out, snapshot) {
		return domain.UniverseSnapshot{}, domain.ErrUniverseConflict
	}
	var existingIDs []string
	rows, err := tx.Query(ctx, `SELECT issuer_id::text FROM universe_memberships WHERE snapshot_id=$1`, out.ID)
	if err != nil {
		return domain.UniverseSnapshot{}, fmt.Errorf("read universe memberships: %w", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return domain.UniverseSnapshot{}, err
		}
		existingIDs = append(existingIDs, id)
	}
	rows.Close()
	if !inserted && len(existingIDs) != len(resolved) {
		return domain.UniverseSnapshot{}, domain.ErrUniverseConflict
	}
	for _, member := range resolved {
		if inserted {
			break
		}
		found := false
		for _, id := range existingIDs {
			if member.ID == id {
				found = true
				break
			}
		}
		if !found {
			return domain.UniverseSnapshot{}, domain.ErrUniverseConflict
		}
	}
	for _, member := range resolved {
		if inserted {
			if _, err := tx.Exec(ctx, `INSERT INTO universe_memberships (snapshot_id, issuer_id) VALUES ($1, $2)`, out.ID, member.ID); err != nil {
				return domain.UniverseSnapshot{}, fmt.Errorf("create universe membership: %w", err)
			}
		}
	}
	var membershipCount int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM universe_memberships WHERE snapshot_id=$1`, out.ID).Scan(&membershipCount); err != nil {
		return domain.UniverseSnapshot{}, fmt.Errorf("create universe membership: %w", err)
	}
	if membershipCount != len(resolved) || (requireVN30 && len(resolved) != 30) {
		return domain.UniverseSnapshot{}, domain.ErrUniverseCardinality
	}
	out.Members = resolved
	return out, nil
}

func identifierRangeOwned(tx pgx.Tx, ctx context.Context, issuerID, kind, value string, validFrom time.Time, validTo *time.Time) (bool, error) {
	var owned bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (
SELECT 1 FROM issuer_identifiers
WHERE issuer_id=$1 AND kind=$2 AND value=$3
  AND valid_from <= $4::date
  AND (valid_to IS NULL OR ($5::date IS NOT NULL AND valid_to >= $5::date))
)`, issuerID, kind, value, validFrom, validTo).Scan(&owned)
	return owned, err
}

func resolveIssuerAt(tx pgx.Tx, ctx context.Context, member domain.Issuer, effectiveFrom time.Time, effectiveTo *time.Time) (domain.Issuer, error) {
	rows, err := tx.Query(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes
FROM issuers i JOIN issuer_identifiers x ON x.issuer_id=i.id
WHERE x.kind='ticker' AND x.value=$1 AND x.valid_from <= $2::date AND (x.valid_to IS NULL OR x.valid_to >= $2::date)`, member.Ticker, effectiveFrom)
	if err != nil {
		return domain.Issuer{}, err
	}
	defer rows.Close()
	var matches []domain.Issuer
	ids := make(map[string]struct{})
	for rows.Next() {
		var issuer domain.Issuer
		if err := rows.Scan(&issuer.ID, &issuer.LegalName, new(int16), new(int16), new([]string)); err != nil {
			return domain.Issuer{}, err
		}
		matches = append(matches, issuer)
		ids[issuer.ID] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return domain.Issuer{}, err
	}
	rows.Close()
	if len(ids) > 1 {
		return domain.Issuer{}, domain.ErrIdentifierConflict
	}
	if len(ids) == 1 {
		var issuer domain.Issuer
		if err := tx.QueryRow(ctx, `SELECT id, legal_name, fiscal_year_end_month, fiscal_year_end_day, expected_scopes FROM issuers WHERE id=$1`, matches[0].ID).Scan(&issuer.ID, &issuer.LegalName, new(int16), new(int16), new([]string)); err != nil {
			return domain.Issuer{}, err
		}
		return issuer, nil
	}
	var overlaps bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM issuer_identifiers WHERE kind='ticker' AND value=$1 AND valid_from <= COALESCE($3::date, 'infinity'::date) AND (valid_to IS NULL OR valid_to >= $2::date))`, member.Ticker, effectiveFrom, effectiveTo).Scan(&overlaps); err != nil {
		return domain.Issuer{}, err
	}
	if overlaps {
		return domain.Issuer{}, domain.ErrIdentifierConflict
	}
	return scanIssuer(tx.QueryRow(ctx, `INSERT INTO issuers (legal_name) VALUES ($1) RETURNING id, legal_name, fiscal_year_end_month, fiscal_year_end_day, expected_scopes`, member.LegalName))
}

func identifierRangesOverlap(aFrom time.Time, aTo *time.Time, bFrom time.Time, bTo *time.Time) bool {
	if aTo != nil && bFrom.After(*aTo) {
		return false
	}
	if bTo != nil && aFrom.After(*bTo) {
		return false
	}
	return true
}

func sameIdentifierRange(aIssuer string, aFrom time.Time, aTo *time.Time, bIssuer string, bFrom time.Time, bTo *time.Time) bool {
	return aIssuer == bIssuer && sameDate(aFrom, bFrom) && sameDatePtr(aTo, bTo)
}

func validateIdentifierRange(tx pgx.Tx, ctx context.Context, kind, value, issuerID string, validFrom time.Time, validTo *time.Time) error {
	rows, err := tx.Query(ctx, `SELECT issuer_id::text, valid_from, valid_to FROM issuer_identifiers WHERE kind=$1 AND value=$2 FOR UPDATE`, kind, value)
	if err != nil {
		return mapIdentifierConflict(err)
	}
	defer rows.Close()
	for rows.Next() {
		var existingIssuer string
		var existingFrom time.Time
		var existingTo *time.Time
		if err := rows.Scan(&existingIssuer, &existingFrom, &existingTo); err != nil {
			return err
		}
		ownershipConflict := kind == "ticker" || existingIssuer == issuerID
		if identifierRangesOverlap(validFrom, validTo, existingFrom, existingTo) && ownershipConflict && !sameIdentifierRange(existingIssuer, existingFrom, existingTo, issuerID, validFrom, validTo) {
			return domain.ErrIdentifierConflict
		}
	}
	if err := rows.Err(); err != nil {
		return mapIdentifierConflict(err)
	}
	return nil
}

func insertIdentifier(tx pgx.Tx, ctx context.Context, issuerID, kind, value string, validFrom time.Time, validTo *time.Time) error {
	tag, err := tx.Exec(ctx, `INSERT INTO issuer_identifiers (issuer_id, kind, value, valid_from, valid_to) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, issuerID, kind, value, validFrom, validTo)
	if err != nil {
		return mapIdentifierConflict(err)
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM issuer_identifiers WHERE issuer_id=$1 AND kind=$2 AND value=$3 AND valid_from=$4 AND valid_to IS NOT DISTINCT FROM $5)`, issuerID, kind, value, validFrom, validTo).Scan(&exists); err != nil {
			return mapIdentifierConflict(err)
		}
		if !exists {
			return domain.ErrIdentifierConflict
		}
	}
	return nil
}

func mapIdentifierConflict(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "23505" || pgErr.Code == "23P01") {
		return domain.ErrIdentifierConflict
	}
	return err
}

func sameUniverseSnapshot(stored, supplied domain.UniverseSnapshot) bool {
	return stored.Name == supplied.Name && stored.AnnouncedAt.Equal(supplied.AnnouncedAt) && sameDate(stored.EffectiveFrom, supplied.EffectiveFrom) && sameDatePtr(stored.EffectiveTo, supplied.EffectiveTo) && stored.EvidenceURL == supplied.EvidenceURL && stored.EvidenceSHA256 == supplied.EvidenceSHA256 && stored.EvidenceObjectKey == supplied.EvidenceObjectKey && stored.Canonical == supplied.Canonical
}

func sameDatePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return sameDate(*a, *b)
}

func sameDate(a, b time.Time) bool {
	yearA, monthA, dayA := a.Date()
	yearB, monthB, dayB := b.Date()
	return yearA == yearB && monthA == monthB && dayA == dayB
}

func (r *Repository) UpsertCandidate(ctx context.Context, candidate domain.Candidate) (domain.Candidate, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Candidate{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.Candidate{}, err
	}
	out, err := upsertCandidateTx(ctx, tx, candidate)
	if err != nil {
		return domain.Candidate{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Candidate{}, err
	}
	return out, nil
}

func upsertCandidateTx(ctx context.Context, tx pgx.Tx, candidate domain.Candidate) (domain.Candidate, error) {
	metadata, err := jsonValue(candidate.Metadata)
	if err != nil {
		return domain.Candidate{}, err
	}
	row := tx.QueryRow(ctx, `INSERT INTO publication_candidates (id, source_id, issuer_id, landing_url, artifact_url, original_title, original_category, published_at, metadata)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (source_id, artifact_url) DO UPDATE SET issuer_id=EXCLUDED.issuer_id, landing_url=EXCLUDED.landing_url, original_title=EXCLUDED.original_title, original_category=EXCLUDED.original_category, published_at=EXCLUDED.published_at, metadata=EXCLUDED.metadata
WHERE $1::uuid IS NULL OR publication_candidates.id = EXCLUDED.id
RETURNING id, source_id, issuer_id, published_at, landing_url, artifact_url, original_title, original_category, metadata`, uuidArg(candidate.ID), candidate.SourceID, candidate.IssuerID, candidate.LandingURL, candidate.ArtifactURL, candidate.OriginalTitle, candidate.OriginalCategory, candidate.PublishedAt, metadata)
	out, err := scanCandidate(row)
	if err != nil {
		return out, identityConflict("upsert candidate", err)
	}
	return out, nil
}

func scanCandidate(row pgx.Row) (domain.Candidate, error) {
	var out domain.Candidate
	var metadata []byte
	if err := row.Scan(&out.ID, &out.SourceID, &out.IssuerID, &out.PublishedAt, &out.LandingURL, &out.ArtifactURL, &out.OriginalTitle, &out.OriginalCategory, &metadata); err != nil {
		return out, fmt.Errorf("scan candidate: %w", err)
	}
	if err := json.Unmarshal(metadata, &out.Metadata); err != nil {
		return out, fmt.Errorf("decode candidate metadata: %w", err)
	}
	return out, nil
}

func (r *Repository) UpsertFinancialReport(ctx context.Context, report domain.FinancialReport) (domain.FinancialReport, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.FinancialReport{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.FinancialReport{}, err
	}
	out, err := upsertFinancialReportTx(ctx, tx, report)
	if err != nil {
		return domain.FinancialReport{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.FinancialReport{}, err
	}
	return out, nil
}

func upsertFinancialReportTx(ctx context.Context, tx pgx.Tx, report domain.FinancialReport) (domain.FinancialReport, error) {
	row := tx.QueryRow(ctx, `INSERT INTO financial_reports (id, issuer_id, fiscal_period_end, period_kind, report_type, scope, assurance)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7)
ON CONFLICT (issuer_id, fiscal_period_end, period_kind, report_type, scope, assurance) DO UPDATE SET issuer_id=EXCLUDED.issuer_id
WHERE $1::uuid IS NULL OR financial_reports.id = EXCLUDED.id
RETURNING id, issuer_id, fiscal_period_end, period_kind, report_type, scope, assurance`, uuidArg(report.ID), report.IssuerID, report.FiscalPeriodEnd, report.PeriodKind, report.ReportType, report.Scope, report.Assurance)
	out, err := scanFinancialReport(row)
	if err != nil {
		return out, identityConflict("upsert financial report", err)
	}
	return out, nil
}

func scanFinancialReport(row pgx.Row) (domain.FinancialReport, error) {
	var out domain.FinancialReport
	if err := row.Scan(&out.ID, &out.IssuerID, &out.FiscalPeriodEnd, &out.PeriodKind, &out.ReportType, &out.Scope, &out.Assurance); err != nil {
		return out, fmt.Errorf("scan financial report: %w", err)
	}
	return out, nil
}

func (r *Repository) CreateRevision(ctx context.Context, revision domain.ReportRevision) (domain.ReportRevision, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.ReportRevision{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.ReportRevision{}, err
	}
	out, err := createRevisionTx(ctx, tx, revision)
	if err != nil {
		return domain.ReportRevision{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ReportRevision{}, err
	}
	return out, nil
}

func createRevisionTx(ctx context.Context, tx pgx.Tx, revision domain.ReportRevision) (domain.ReportRevision, error) {
	if revision.RevisionKind == domain.RevisionOriginal || (revision.RevisionKind == domain.RevisionCorrection && revision.SupersedesRevisionID != "") {
		query := `SELECT id, financial_report_id, revision_kind, published_at, COALESCE(supersedes_revision_id::text, '') FROM report_revisions WHERE financial_report_id=$1 AND revision_kind=$2`
		args := []any{revision.FinancialReportID, revision.RevisionKind}
		if revision.RevisionKind == domain.RevisionCorrection {
			query += ` AND supersedes_revision_id=$3`
			args = append(args, revision.SupersedesRevisionID)
		}
		query += ` ORDER BY published_at DESC NULLS LAST, id DESC LIMIT 1`
		var existing domain.ReportRevision
		if err := tx.QueryRow(ctx, query, args...).Scan(&existing.ID, &existing.FinancialReportID, &existing.RevisionKind, &existing.PublishedAt, &existing.SupersedesRevisionID); err == nil {
			if revision.ID != "" && revision.ID != existing.ID {
				return domain.ReportRevision{}, ErrIdentityConflict
			}
			return existing, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return domain.ReportRevision{}, fmt.Errorf("find existing report revision: %w", err)
		}
	}
	row := tx.QueryRow(ctx, `INSERT INTO report_revisions (id, financial_report_id, revision_kind, published_at, supersedes_revision_id)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5::uuid)
ON CONFLICT (financial_report_id, revision_kind, (COALESCE(published_at, '-infinity'::timestamptz))) DO UPDATE SET supersedes_revision_id=EXCLUDED.supersedes_revision_id
WHERE $1::uuid IS NULL OR report_revisions.id = EXCLUDED.id
RETURNING id, financial_report_id, revision_kind, published_at, COALESCE(supersedes_revision_id::text, '')`, uuidArg(revision.ID), revision.FinancialReportID, revision.RevisionKind, revision.PublishedAt, uuidArg(revision.SupersedesRevisionID))
	var out domain.ReportRevision
	if err := row.Scan(&out.ID, &out.FinancialReportID, &out.RevisionKind, &out.PublishedAt, &out.SupersedesRevisionID); err != nil {
		return out, identityConflict("create revision", err)
	}
	return out, nil
}

func (r *Repository) UpsertStoredObject(ctx context.Context, object domain.StoredObject) (domain.StoredObject, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.StoredObject{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.StoredObject{}, err
	}
	out, err := upsertStoredObjectTx(ctx, tx, object)
	if err != nil {
		return domain.StoredObject{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.StoredObject{}, err
	}
	return out, nil
}

func upsertStoredObjectTx(ctx context.Context, tx pgx.Tx, object domain.StoredObject) (domain.StoredObject, error) {
	metadata, err := jsonValue(object.Metadata)
	if err != nil {
		return domain.StoredObject{}, err
	}
	row := tx.QueryRow(ctx, `INSERT INTO stored_objects (sha256, media_type, byte_length, object_key, scan_status, metadata) VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (sha256) DO UPDATE SET media_type=EXCLUDED.media_type, byte_length=EXCLUDED.byte_length, object_key=EXCLUDED.object_key, scan_status=EXCLUDED.scan_status, metadata=EXCLUDED.metadata
RETURNING sha256, media_type, byte_length, object_key, scan_status, metadata`, object.SHA256, object.MediaType, object.ByteLength, object.ObjectKey, object.ScanStatus, metadata)
	var out domain.StoredObject
	var rawMetadata []byte
	if err := row.Scan(&out.SHA256, &out.MediaType, &out.ByteLength, &out.ObjectKey, &out.ScanStatus, &rawMetadata); err != nil {
		return out, fmt.Errorf("upsert stored object: %w", err)
	}
	if err := json.Unmarshal(rawMetadata, &out.Metadata); err != nil {
		return out, fmt.Errorf("decode stored object metadata: %w", err)
	}
	return out, nil
}

func (r *Repository) RecordQuarantineObject(ctx context.Context, object domain.QuarantineObject) (domain.QuarantineObject, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.QuarantineObject{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.QuarantineObject{}, err
	}
	out, err := recordQuarantineObjectTx(ctx, tx, object)
	if err != nil {
		return domain.QuarantineObject{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.QuarantineObject{}, err
	}
	return out, nil
}

func recordQuarantineObjectTx(ctx context.Context, tx pgx.Tx, object domain.QuarantineObject) (domain.QuarantineObject, error) {
	row := tx.QueryRow(ctx, `INSERT INTO quarantine_objects (sha256, object_key, byte_length, reason) VALUES ($1, $2, $3, $4)
ON CONFLICT (sha256) DO UPDATE SET object_key=EXCLUDED.object_key, byte_length=EXCLUDED.byte_length, reason=EXCLUDED.reason
RETURNING sha256, object_key, byte_length, reason`, object.SHA256, object.ObjectKey, object.ByteLength, object.Reason)
	var out domain.QuarantineObject
	if err := row.Scan(&out.SHA256, &out.ObjectKey, &out.ByteLength, &out.Reason); err != nil {
		return out, fmt.Errorf("record quarantine object: %w", err)
	}
	return out, nil
}

func (r *Repository) CreateDocument(ctx context.Context, document domain.Document) (domain.Document, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Document{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.Document{}, err
	}
	out, err := createDocumentTx(ctx, tx, document)
	if err != nil {
		return domain.Document{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Document{}, err
	}
	return out, nil
}

func createDocumentTx(ctx context.Context, tx pgx.Tx, document domain.Document) (domain.Document, error) {
	row := tx.QueryRow(ctx, `INSERT INTO documents (id, report_revision_id, object_sha256, language) VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4)
ON CONFLICT (report_revision_id, object_sha256, language) DO UPDATE SET language=EXCLUDED.language
WHERE $1::uuid IS NULL OR documents.id = EXCLUDED.id
RETURNING id, report_revision_id, object_sha256, language`, uuidArg(document.ID), document.ReportRevisionID, document.ObjectSHA256, document.Language)
	var out domain.Document
	if err := row.Scan(&out.ID, &out.ReportRevisionID, &out.ObjectSHA256, &out.Language); err != nil {
		return out, identityConflict("create document", err)
	}
	return out, nil
}

func (r *Repository) CreatePublication(ctx context.Context, publication domain.Publication) (domain.Publication, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.Publication{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.Publication{}, err
	}
	out, err := createPublicationTx(ctx, tx, publication)
	if err != nil {
		return domain.Publication{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Publication{}, err
	}
	return out, nil
}

func createPublicationTx(ctx context.Context, tx pgx.Tx, publication domain.Publication) (domain.Publication, error) {
	headers, err := jsonValue(publication.ResponseHeaders)
	if err != nil {
		return domain.Publication{}, err
	}
	row := tx.QueryRow(ctx, `INSERT INTO publications (id, source_id, document_id, landing_url, artifact_url, final_url, published_at, retrieved_at, original_title, original_category, response_headers)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (source_id, artifact_url, document_id) DO UPDATE SET landing_url=EXCLUDED.landing_url, final_url=EXCLUDED.final_url, published_at=EXCLUDED.published_at, retrieved_at=EXCLUDED.retrieved_at, original_title=EXCLUDED.original_title, original_category=EXCLUDED.original_category, response_headers=EXCLUDED.response_headers
WHERE $1::uuid IS NULL OR publications.id = EXCLUDED.id
RETURNING id, source_id, document_id, landing_url, artifact_url, final_url, published_at, retrieved_at, original_title, original_category, response_headers`, uuidArg(publication.ID), publication.SourceID, publication.DocumentID, publication.LandingURL, publication.ArtifactURL, publication.FinalURL, publication.PublishedAt, publication.RetrievedAt, publication.OriginalTitle, publication.OriginalCategory, headers)
	var out domain.Publication
	var raw []byte
	if err := row.Scan(&out.ID, &out.SourceID, &out.DocumentID, &out.LandingURL, &out.ArtifactURL, &out.FinalURL, &out.PublishedAt, &out.RetrievedAt, &out.OriginalTitle, &out.OriginalCategory, &raw); err != nil {
		return out, identityConflict("create publication", err)
	}
	if err := json.Unmarshal(raw, &out.ResponseHeaders); err != nil {
		return out, err
	}
	return out, nil
}

func (r *Repository) PersistCandidate(ctx context.Context, record domain.CandidateRecord) (domain.CandidatePersistResult, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.CandidatePersistResult{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.CandidatePersistResult{}, err
	}
	result, err := persistCandidateTx(ctx, tx, record)
	if err != nil {
		return domain.CandidatePersistResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CandidatePersistResult{}, err
	}
	return result, nil
}

func persistStoredObjectTx(ctx context.Context, tx pgx.Tx, object domain.StoredObject) (domain.StoredObject, error) {
	metadata, err := jsonValue(object.Metadata)
	if err != nil {
		return domain.StoredObject{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO stored_objects (sha256, media_type, byte_length, object_key, scan_status, metadata) VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (sha256) DO NOTHING`, object.SHA256, object.MediaType, object.ByteLength, object.ObjectKey, object.ScanStatus, metadata); err != nil {
		return domain.StoredObject{}, fmt.Errorf("persist stored object: %w", err)
	}
	var out domain.StoredObject
	var rawMetadata []byte
	if err := tx.QueryRow(ctx, `SELECT sha256, media_type, byte_length, object_key, scan_status, metadata FROM stored_objects WHERE sha256=$1`, object.SHA256).Scan(&out.SHA256, &out.MediaType, &out.ByteLength, &out.ObjectKey, &out.ScanStatus, &rawMetadata); err != nil {
		return out, fmt.Errorf("read stored object: %w", err)
	}
	if err := json.Unmarshal(rawMetadata, &out.Metadata); err != nil {
		return out, fmt.Errorf("decode stored object metadata: %w", err)
	}
	return out, nil
}

func persistPublicationTx(ctx context.Context, tx pgx.Tx, publication domain.Publication) (domain.Publication, error) {
	headers, err := jsonValue(publication.ResponseHeaders)
	if err != nil {
		return domain.Publication{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO publications (id, source_id, document_id, landing_url, artifact_url, final_url, published_at, retrieved_at, original_title, original_category, response_headers)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (source_id, artifact_url, document_id) DO NOTHING`, uuidArg(publication.ID), publication.SourceID, publication.DocumentID, publication.LandingURL, publication.ArtifactURL, publication.FinalURL, publication.PublishedAt, publication.RetrievedAt, publication.OriginalTitle, publication.OriginalCategory, headers); err != nil {
		return domain.Publication{}, fmt.Errorf("persist publication: %w", err)
	}
	var out domain.Publication
	var rawHeaders []byte
	if err := tx.QueryRow(ctx, `SELECT id, source_id, document_id, landing_url, artifact_url, final_url, published_at, retrieved_at, original_title, original_category, response_headers FROM publications WHERE source_id=$1 AND artifact_url=$2 AND document_id=$3`, publication.SourceID, publication.ArtifactURL, publication.DocumentID).Scan(&out.ID, &out.SourceID, &out.DocumentID, &out.LandingURL, &out.ArtifactURL, &out.FinalURL, &out.PublishedAt, &out.RetrievedAt, &out.OriginalTitle, &out.OriginalCategory, &rawHeaders); err != nil {
		return out, fmt.Errorf("read publication: %w", err)
	}
	if err := json.Unmarshal(rawHeaders, &out.ResponseHeaders); err != nil {
		return out, err
	}
	return out, nil
}

func persistCandidateTx(ctx context.Context, tx pgx.Tx, record domain.CandidateRecord) (domain.CandidatePersistResult, error) {
	report, err := upsertFinancialReportTx(ctx, tx, record.Report)
	if err != nil {
		return domain.CandidatePersistResult{}, identityConflict("persist financial report", err)
	}

	var objectCreated bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM stored_objects WHERE sha256=$1)`, record.Object.SHA256).Scan(&objectCreated); err != nil {
		return domain.CandidatePersistResult{}, fmt.Errorf("check stored object: %w", err)
	}
	object, err := persistStoredObjectTx(ctx, tx, record.Object)
	if err != nil {
		return domain.CandidatePersistResult{}, err
	}

	revision := record.Revision
	revision.FinancialReportID = report.ID
	if revision.RevisionKind == domain.RevisionCorrection && revision.SupersedesRevisionID == "" {
		if err := tx.QueryRow(ctx, `SELECT id::text FROM report_revisions WHERE financial_report_id=$1 AND revision_kind=$2 ORDER BY published_at DESC NULLS LAST, id DESC LIMIT 1`, report.ID, domain.RevisionOriginal).Scan(&revision.SupersedesRevisionID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return domain.CandidatePersistResult{}, domain.ErrMissingSupersededRevision
			}
			return domain.CandidatePersistResult{}, fmt.Errorf("find original revision: %w", err)
		}
	}
	if revision.SupersedesRevisionID != "" {
		var supersededReportID string
		err := tx.QueryRow(ctx, `SELECT financial_report_id::text FROM report_revisions WHERE id=$1`, revision.SupersedesRevisionID).Scan(&supersededReportID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return domain.CandidatePersistResult{}, fmt.Errorf("read superseded revision: %w", err)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.CandidatePersistResult{}, domain.ErrMissingSupersededRevision
		}
		if supersededReportID != report.ID {
			return domain.CandidatePersistResult{}, domain.ErrCrossReportSupersession
		}
	}
	persistedRevision, err := createRevisionTx(ctx, tx, revision)
	if err != nil {
		return domain.CandidatePersistResult{}, err
	}

	document := record.Document
	document.ReportRevisionID = persistedRevision.ID
	persistedDocument, err := createDocumentTx(ctx, tx, document)
	if err != nil {
		return domain.CandidatePersistResult{}, err
	}

	publication := record.Publication
	publication.DocumentID = persistedDocument.ID
	var publicationCreated bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM publications WHERE source_id=$1 AND artifact_url=$2 AND document_id=$3)`, publication.SourceID, publication.ArtifactURL, publication.DocumentID).Scan(&publicationCreated); err != nil {
		return domain.CandidatePersistResult{}, fmt.Errorf("check publication: %w", err)
	}
	persistedPublication, err := persistPublicationTx(ctx, tx, publication)
	if err != nil {
		return domain.CandidatePersistResult{}, err
	}

	return domain.CandidatePersistResult{
		Report:             report,
		Revision:           persistedRevision,
		Object:             object,
		Document:           persistedDocument,
		Publication:        persistedPublication,
		ObjectCreated:      !objectCreated,
		PublicationCreated: !publicationCreated,
	}, nil
}

func summaryJSON(run domain.CollectionRun) ([]byte, error) { return jsonValue(run.Summary) }

func (r *Repository) StartRun(ctx context.Context, snapshot domain.UniverseSnapshot, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (domain.CollectionRun, error) {
	if snapshot.ID == "" {
		return domain.CollectionRun{}, errors.New("collection run requires universe snapshot")
	}
	run := domain.CollectionRun{UniverseSnapshotID: snapshot.ID, SourceID: source.ID, IssuerID: issuer.ID, WindowStart: window.From, WindowEnd: window.To, Status: domain.RunRunning, StartedAt: time.Now().UTC()}
	return r.startRun(ctx, run)
}

func (r *Repository) startRun(ctx context.Context, run domain.CollectionRun) (domain.CollectionRun, error) {
	cursor, err := jsonValue(run.Cursor)
	if err != nil {
		return domain.CollectionRun{}, err
	}
	summary, err := summaryJSON(run)
	if err != nil {
		return domain.CollectionRun{}, err
	}
	row := r.pool.QueryRow(ctx, `INSERT INTO collection_runs (id, universe_snapshot_id, source_id, issuer_id, window_start, window_end, cursor, page_fingerprint, status, summary, started_at, finished_at)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2::uuid, $3, $4::uuid, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id, universe_snapshot_id, source_id, COALESCE(issuer_id::text, ''), window_start, window_end, cursor, COALESCE(page_fingerprint, ''), status, summary, started_at, finished_at`, uuidArg(run.ID), uuidArg(run.UniverseSnapshotID), run.SourceID, uuidArg(run.IssuerID), run.WindowStart, run.WindowEnd, cursor, run.PageFingerprint, run.Status, summary, run.StartedAt, run.FinishedAt)
	return scanRun(row)
}

func (r *Repository) FinishRun(ctx context.Context, run domain.CollectionRun, summary domain.RunSummary, runErr error) error {
	run.Summary = summary
	run.Status = domain.RunSucceeded
	if runErr != nil {
		run.Status = domain.RunFailed
	} else if summary.ReviewCases > 0 || summary.Rejected > 0 {
		run.Status = domain.RunPartial
	}
	finished := time.Now().UTC()
	run.FinishedAt = &finished
	if _, err := r.finishRun(ctx, run); err != nil {
		return err
	}
	return nil
}

func (r *Repository) finishRun(ctx context.Context, run domain.CollectionRun) (domain.CollectionRun, error) {
	cursor, err := jsonValue(run.Cursor)
	if err != nil {
		return domain.CollectionRun{}, err
	}
	summary, err := summaryJSON(run)
	if err != nil {
		return domain.CollectionRun{}, err
	}
	row := r.pool.QueryRow(ctx, `UPDATE collection_runs SET cursor=$2, page_fingerprint=$3, status=$4, summary=$5, finished_at=$6 WHERE id=$1 RETURNING id, universe_snapshot_id, source_id, COALESCE(issuer_id::text, ''), window_start, window_end, cursor, COALESCE(page_fingerprint, ''), status, summary, started_at, finished_at`, run.ID, cursor, run.PageFingerprint, run.Status, summary, run.FinishedAt)
	return scanRun(row)
}

func scanRun(row pgx.Row) (domain.CollectionRun, error) {
	var out domain.CollectionRun
	var cursor, summary []byte
	if err := row.Scan(&out.ID, &out.UniverseSnapshotID, &out.SourceID, &out.IssuerID, &out.WindowStart, &out.WindowEnd, &cursor, &out.PageFingerprint, &out.Status, &summary, &out.StartedAt, &out.FinishedAt); err != nil {
		return out, fmt.Errorf("scan collection run: %w", err)
	}
	if err := json.Unmarshal(cursor, &out.Cursor); err != nil {
		return out, err
	}
	if err := json.Unmarshal(summary, &out.Summary); err != nil {
		return out, err
	}
	return out, nil
}

func (r *Repository) UpsertCoverageGap(ctx context.Context, gap domain.CoverageGap) (domain.CoverageGap, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.CoverageGap{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.CoverageGap{}, err
	}
	out, err := upsertCoverageGapTx(ctx, tx, gap)
	if err != nil {
		return domain.CoverageGap{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.CoverageGap{}, err
	}
	return out, nil
}

func upsertCoverageGapTx(ctx context.Context, tx pgx.Tx, gap domain.CoverageGap) (domain.CoverageGap, error) {
	row := tx.QueryRow(ctx, `INSERT INTO coverage_gaps (id, issuer_id, fiscal_period_end, period_kind, scope, assurance, reason, status) VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (issuer_id, fiscal_period_end, period_kind, scope, assurance) DO UPDATE SET reason=CASE WHEN coverage_gaps.status = 'resolved' AND coverage_gaps.reason = 'not_applicable' THEN coverage_gaps.reason ELSE EXCLUDED.reason END, status=CASE WHEN coverage_gaps.status = 'resolved' AND coverage_gaps.reason = 'not_applicable' THEN coverage_gaps.status ELSE EXCLUDED.status END
WHERE ($1::uuid IS NULL OR coverage_gaps.id = EXCLUDED.id) OR (coverage_gaps.status = 'resolved' AND coverage_gaps.reason = 'not_applicable')
RETURNING id, issuer_id, fiscal_period_end, period_kind, scope, assurance, reason, status`, uuidArg(gap.ID), gap.IssuerID, gap.FiscalPeriodEnd, gap.PeriodKind, gap.Scope, gap.Assurance, gap.Reason, gap.Status)
	var out domain.CoverageGap
	if err := row.Scan(&out.ID, &out.IssuerID, &out.FiscalPeriodEnd, &out.PeriodKind, &out.Scope, &out.Assurance, &out.Reason, &out.Status); err != nil {
		return out, identityConflict("upsert coverage gap", err)
	}
	return out, nil
}

func (r *Repository) LoadCoverage(ctx context.Context, snapshotID string, asOf time.Time) (coverage.SnapshotData, error) {
	return r.loadCoverage(ctx, r.pool, snapshotID, asOf)
}

type coverageQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (r *Repository) loadCoverage(ctx context.Context, q coverageQuerier, snapshotID string, asOf time.Time) (coverage.SnapshotData, error) {
	var out coverage.SnapshotData
	var snapshot domain.UniverseSnapshot
	asOf = coverage.NormalizeAsOf(asOf)
	date := asOf.Format("2006-01-02")
	if err := q.QueryRow(ctx, `SELECT id, name, announced_at, effective_from, effective_to, evidence_url, evidence_sha256, evidence_object_key, canonical
FROM universe_snapshots WHERE id=$1 AND canonical=true AND effective_from <= $2 AND (effective_to IS NULL OR effective_to >= $2)`, snapshotID, date).Scan(&snapshot.ID, &snapshot.Name, &snapshot.AnnouncedAt, &snapshot.EffectiveFrom, &snapshot.EffectiveTo, &snapshot.EvidenceURL, &snapshot.EvidenceSHA256, &snapshot.EvidenceObjectKey, &snapshot.Canonical); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return out, coverage.ErrSnapshotNotCanonical
		}
		return out, fmt.Errorf("load canonical snapshot: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT i.id, i.legal_name, i.fiscal_year_end_month, i.fiscal_year_end_day, i.expected_scopes
FROM universe_memberships m JOIN issuers i ON i.id=m.issuer_id WHERE m.snapshot_id=$1 ORDER BY i.id`, snapshotID)
	if err != nil {
		return out, fmt.Errorf("load snapshot members: %w", err)
	}
	for rows.Next() {
		issuer, scanErr := scanIssuer(rows)
		if scanErr != nil {
			rows.Close()
			return out, scanErr
		}
		snapshot.Members = append(snapshot.Members, issuer)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return out, err
	}
	rows.Close()
	out.Snapshot = snapshot
	for _, issuer := range snapshot.Members {
		evidence, err := r.loadEvidence(ctx, q, issuer.ID)
		if err != nil {
			return coverage.SnapshotData{}, err
		}
		out.Evidence = append(out.Evidence, evidence...)
	}
	reviewRows, err := q.Query(ctx, `SELECT id, kind, status, COALESCE(source_id,''), COALESCE(issuer_id::text,''), COALESCE(candidate_id::text,''), COALESCE(coverage_gap_id::text,''), details, resolution, created_at, resolved_at
FROM review_cases WHERE status='open' AND (issuer_id = ANY($1::uuid[]) OR issuer_id IS NULL) ORDER BY id`, issuerIDs(snapshot.Members))
	if err != nil {
		return coverage.SnapshotData{}, fmt.Errorf("load open review cases: %w", err)
	}
	for reviewRows.Next() {
		review, scanErr := scanReview(reviewRows)
		if scanErr != nil {
			reviewRows.Close()
			return coverage.SnapshotData{}, scanErr
		}
		out.Reviews = append(out.Reviews, review)
	}
	if err := reviewRows.Err(); err != nil {
		reviewRows.Close()
		return coverage.SnapshotData{}, err
	}
	reviewRows.Close()
	gapRows, err := q.Query(ctx, `SELECT id, issuer_id, fiscal_period_end, period_kind, scope, assurance, reason, status FROM coverage_gaps WHERE issuer_id = ANY($1::uuid[])`, issuerIDs(snapshot.Members))
	if err != nil {
		return coverage.SnapshotData{}, fmt.Errorf("load coverage gaps: %w", err)
	}
	for gapRows.Next() {
		var gap domain.CoverageGap
		if err := gapRows.Scan(&gap.ID, &gap.IssuerID, &gap.FiscalPeriodEnd, &gap.PeriodKind, &gap.Scope, &gap.Assurance, &gap.Reason, &gap.Status); err != nil {
			gapRows.Close()
			return coverage.SnapshotData{}, err
		}
		out.Gaps = append(out.Gaps, gap)
	}
	if err := gapRows.Err(); err != nil {
		gapRows.Close()
		return coverage.SnapshotData{}, err
	}
	gapRows.Close()
	candidateRows, err := q.Query(ctx, `SELECT id, source_id, issuer_id, published_at, landing_url, artifact_url, original_title, original_category, metadata FROM publication_candidates WHERE issuer_id = ANY($1::uuid[]) ORDER BY id`, issuerIDs(snapshot.Members))
	if err != nil {
		return coverage.SnapshotData{}, fmt.Errorf("load publication candidates: %w", err)
	}
	for candidateRows.Next() {
		candidate, scanErr := scanCandidate(candidateRows)
		if scanErr != nil {
			candidateRows.Close()
			return coverage.SnapshotData{}, scanErr
		}
		out.Candidates = append(out.Candidates, candidate)
	}
	if err := candidateRows.Err(); err != nil {
		candidateRows.Close()
		return coverage.SnapshotData{}, err
	}
	candidateRows.Close()
	return out, nil
}

func issuerIDs(members []domain.Issuer) []string {
	ids := make([]string, len(members))
	for i := range members {
		ids[i] = members[i].ID
	}
	return ids
}

func (r *Repository) loadEvidence(ctx context.Context, q coverageQuerier, issuerID string) ([]coverage.ReportEvidence, error) {
	rows, err := q.Query(ctx, `SELECT fr.id, fr.issuer_id, fr.fiscal_period_end, fr.period_kind, fr.report_type, fr.scope, fr.assurance,
rr.id, rr.financial_report_id, rr.revision_kind, rr.published_at, COALESCE(rr.supersedes_revision_id::text,''),
d.id, d.report_revision_id, d.object_sha256, d.language, so.sha256, so.media_type, so.byte_length, so.object_key, so.scan_status,
p.id, p.source_id, p.document_id, p.landing_url, p.artifact_url, p.final_url, p.published_at, p.retrieved_at, p.original_title, p.original_category, p.response_headers, s.owner_kind, COALESCE(s.issuer_id::text,'')
FROM financial_reports fr JOIN report_revisions rr ON rr.financial_report_id=fr.id
LEFT JOIN documents d ON d.report_revision_id=rr.id LEFT JOIN stored_objects so ON so.sha256=d.object_sha256
LEFT JOIN (publications p JOIN sources s ON s.id=p.source_id AND s.owner_kind IN ('exchange','issuer_ir','regulator','depository')) ON p.document_id=d.id WHERE fr.issuer_id=$1 ORDER BY fr.id, rr.published_at DESC NULLS LAST, rr.id DESC, d.id, p.id`, issuerID)
	if err != nil {
		return nil, fmt.Errorf("load report evidence: %w", err)
	}
	defer rows.Close()
	byKey := map[string]*coverage.ReportEvidence{}
	for rows.Next() {
		var e coverage.ReportEvidence
		var documentID, documentRevisionID, documentObjectSHA, objectSHA, mediaType, objectKey, scanStatus, language *string
		var byteLength *int64
		var pID, pSource, pDoc, landing, artifact, finalURL, title, category *string
		var pPublished, retrieved *time.Time
		var rawHeaders []byte
		var sourceKind, sourceIssuer *string
		if err := rows.Scan(&e.Report.ID, &e.Report.IssuerID, &e.Report.FiscalPeriodEnd, &e.Report.PeriodKind, &e.Report.ReportType, &e.Report.Scope, &e.Report.Assurance, &e.Revision.ID, &e.Revision.FinancialReportID, &e.Revision.RevisionKind, &e.Revision.PublishedAt, &e.Revision.SupersedesRevisionID, &documentID, &documentRevisionID, &documentObjectSHA, &language, &objectSHA, &mediaType, &byteLength, &objectKey, &scanStatus, &pID, &pSource, &pDoc, &landing, &artifact, &finalURL, &pPublished, &retrieved, &title, &category, &rawHeaders, &sourceKind, &sourceIssuer); err != nil {
			return nil, err
		}
		key := e.Revision.ID
		stored, ok := byKey[key]
		if !ok {
			stored = &coverage.ReportEvidence{Report: e.Report, Revision: e.Revision}
			byKey[key] = stored
		}
		if documentID != nil {
			document := coverage.DocumentEvidence{Document: domain.Document{ID: *documentID, ReportRevisionID: *documentRevisionID, ObjectSHA256: *documentObjectSHA, Language: domain.Language(*language)}, Object: domain.StoredObject{SHA256: *objectSHA, MediaType: *mediaType, ByteLength: *byteLength, ObjectKey: *objectKey, ScanStatus: *scanStatus}}
			for _, existing := range stored.Documents {
				if existing.Document.ID == document.Document.ID {
					document = existing
				}
			}
			if pID != nil {
				publication := domain.Publication{ID: *pID, SourceID: *pSource, DocumentID: *pDoc, LandingURL: *landing, ArtifactURL: *artifact, FinalURL: *finalURL, PublishedAt: pPublished, OriginalTitle: *title, OriginalCategory: *category}
				if retrieved != nil {
					publication.RetrievedAt = *retrieved
				}
				_ = json.Unmarshal(rawHeaders, &publication.ResponseHeaders)
				document.Publications = append(document.Publications, coverage.PublicationEvidence{Publication: publication, SourceKind: domain.SourceKind(*sourceKind), SourceIssuer: nullableString(sourceIssuer)})
			}
			found := false
			for i := range stored.Documents {
				if stored.Documents[i].Document.ID == document.Document.ID {
					stored.Documents[i] = document
					found = true
					break
				}
			}
			if !found {
				stored.Documents = append(stored.Documents, document)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]coverage.ReportEvidence, 0, len(byKey))
	for _, evidence := range byKey {
		out = append(out, *evidence)
	}
	return out, nil
}

type coverageExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func lockEvidence(ctx context.Context, exec coverageExecutor) error {
	if _, err := exec.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, evidenceAdvisoryLockName); err != nil {
		return fmt.Errorf("lock financial report evidence: %w", err)
	}
	return nil
}

func applyCoverage(ctx context.Context, exec coverageExecutor, transitions []coverage.Transition) error {
	for _, transition := range transitions {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := exec.Exec(ctx, `INSERT INTO coverage_gaps (issuer_id, fiscal_period_end, period_kind, scope, assurance, reason, status) VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (issuer_id, fiscal_period_end, period_kind, scope, assurance) DO UPDATE SET reason=CASE WHEN coverage_gaps.status='resolved' AND coverage_gaps.reason='not_applicable' THEN coverage_gaps.reason ELSE EXCLUDED.reason END, status=CASE WHEN coverage_gaps.status='resolved' AND coverage_gaps.reason='not_applicable' THEN coverage_gaps.status ELSE EXCLUDED.status END`, transition.Expectation.IssuerID, transition.Expectation.FiscalPeriodEnd, transition.Expectation.PeriodKind, transition.Expectation.Scope, transition.Expectation.Assurance, transition.Reason, transition.Status)
		if err != nil {
			return fmt.Errorf("apply coverage transition: %w", err)
		}
	}
	return nil
}

func (r *Repository) ReconcileCoverage(ctx context.Context, snapshotID string, asOf time.Time, plan func(coverage.SnapshotData) (coverage.Summary, []coverage.Transition, error)) (coverage.Summary, error) {
	asOf = coverage.NormalizeAsOf(asOf)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return coverage.Summary{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return coverage.Summary{}, err
	}
	data, err := r.loadCoverage(ctx, tx, snapshotID, asOf)
	if err != nil {
		return coverage.Summary{}, err
	}
	summary, transitions, err := plan(data)
	if err != nil {
		return coverage.Summary{}, err
	}
	if err := applyCoverage(ctx, tx, transitions); err != nil {
		return coverage.Summary{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return coverage.Summary{}, err
	}
	return summary, nil
}

func (r *Repository) CreateReviewCase(ctx context.Context, review domain.ReviewCase) (domain.ReviewCase, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return domain.ReviewCase{}, err
	}
	defer tx.Rollback(ctx)
	if err := lockEvidence(ctx, tx); err != nil {
		return domain.ReviewCase{}, err
	}
	out, err := createReviewCaseTx(ctx, tx, review)
	if err != nil {
		return domain.ReviewCase{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ReviewCase{}, err
	}
	return out, nil
}

func createReviewCaseTx(ctx context.Context, tx pgx.Tx, review domain.ReviewCase) (domain.ReviewCase, error) {
	details, err := jsonValue(review.Details)
	if err != nil {
		return domain.ReviewCase{}, err
	}
	var resolution any
	if review.Resolution != nil {
		resolution, err = jsonValue(review.Resolution)
		if err != nil {
			return domain.ReviewCase{}, err
		}
	}
	row := tx.QueryRow(ctx, `INSERT INTO review_cases (id, kind, status, source_id, issuer_id, candidate_id, coverage_gap_id, details, resolution, created_at, resolved_at)
VALUES (COALESCE($1::uuid, gen_random_uuid()), $2, $3, $4, $5::uuid, $6::uuid, $7::uuid, $8, $9, COALESCE($10, now()), $11)
RETURNING id, kind, status, COALESCE(source_id, ''), COALESCE(issuer_id::text, ''), COALESCE(candidate_id::text, ''), COALESCE(coverage_gap_id::text, ''), details, resolution, created_at, resolved_at`, uuidArg(review.ID), review.Kind, review.Status, nullString(review.SourceID), uuidArg(review.IssuerID), uuidArg(review.CandidateID), uuidArg(review.CoverageGapID), details, resolution, nullableTime(review.CreatedAt), review.ResolvedAt)
	var out domain.ReviewCase
	var detailsRaw, resolutionRaw []byte
	if err := row.Scan(&out.ID, &out.Kind, &out.Status, &out.SourceID, &out.IssuerID, &out.CandidateID, &out.CoverageGapID, &detailsRaw, &resolutionRaw, &out.CreatedAt, &out.ResolvedAt); err != nil {
		return out, fmt.Errorf("create review case: %w", err)
	}
	if err := json.Unmarshal(detailsRaw, &out.Details); err != nil {
		return out, err
	}
	if resolutionRaw != nil {
		if err := json.Unmarshal(resolutionRaw, &out.Resolution); err != nil {
			return out, err
		}
	}
	return out, nil
}

func nullString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func nullableString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}
