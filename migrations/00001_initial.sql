-- +goose Up
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE issuers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), legal_name text NOT NULL,
  fiscal_year_end_month smallint NOT NULL DEFAULT 12 CHECK (fiscal_year_end_month BETWEEN 1 AND 12),
  fiscal_year_end_day smallint NOT NULL DEFAULT 31 CHECK (fiscal_year_end_day BETWEEN 1 AND 31),
  expected_scopes text[] NOT NULL DEFAULT ARRAY['consolidated','separate'], created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE issuer_identifiers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), issuer_id uuid NOT NULL REFERENCES issuers(id),
  kind text NOT NULL CHECK (kind IN ('ticker','isin','legal_name','venue')), value text NOT NULL, valid_from date NOT NULL, valid_to date,
  UNIQUE (kind, value, valid_from)
);
CREATE TABLE universe_snapshots (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), name text NOT NULL, announced_at timestamptz NOT NULL, effective_from date NOT NULL, effective_to date,
  evidence_url text NOT NULL, evidence_sha256 text NOT NULL, canonical boolean NOT NULL, UNIQUE (name, effective_from)
);
CREATE TABLE universe_memberships (snapshot_id uuid NOT NULL REFERENCES universe_snapshots(id), issuer_id uuid NOT NULL REFERENCES issuers(id), PRIMARY KEY (snapshot_id, issuer_id));
CREATE TABLE sources (
  id text PRIMARY KEY, issuer_id uuid REFERENCES issuers(id), owner_kind text NOT NULL, name text NOT NULL, seed_url text NOT NULL,
  adapter_kind text NOT NULL, cadence text NOT NULL, allowed_artifact_hosts text[] NOT NULL, enabled boolean NOT NULL DEFAULT true,
  last_fingerprint text, last_etag text, last_modified timestamptz
);
CREATE TABLE financial_reports (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), issuer_id uuid NOT NULL REFERENCES issuers(id), fiscal_period_end date NOT NULL,
  period_kind text NOT NULL, report_type text NOT NULL, scope text NOT NULL, assurance text NOT NULL,
  UNIQUE (issuer_id, fiscal_period_end, period_kind, report_type, scope, assurance)
);
CREATE TABLE report_revisions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), financial_report_id uuid NOT NULL REFERENCES financial_reports(id), revision_kind text NOT NULL,
  published_at timestamptz, supersedes_revision_id uuid REFERENCES report_revisions(id)
);
CREATE UNIQUE INDEX report_revision_identity ON report_revisions (financial_report_id, revision_kind, COALESCE(published_at, '-infinity'::timestamptz));
CREATE TABLE stored_objects (
  sha256 text PRIMARY KEY, media_type text NOT NULL, byte_length bigint NOT NULL CHECK (byte_length > 0), object_key text NOT NULL UNIQUE,
  scan_status text NOT NULL CHECK (scan_status IN ('clean','infected','error')), created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE quarantine_objects (
  sha256 text PRIMARY KEY, object_key text NOT NULL UNIQUE, byte_length bigint NOT NULL CHECK (byte_length > 0), reason text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE documents (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), report_revision_id uuid NOT NULL REFERENCES report_revisions(id), object_sha256 text NOT NULL REFERENCES stored_objects(sha256), language text NOT NULL,
  UNIQUE (report_revision_id, object_sha256, language)
);
CREATE TABLE publications (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), source_id text NOT NULL REFERENCES sources(id), document_id uuid NOT NULL REFERENCES documents(id), landing_url text NOT NULL,
  artifact_url text NOT NULL, final_url text NOT NULL, published_at timestamptz, retrieved_at timestamptz NOT NULL, original_title text NOT NULL, original_category text,
  response_headers jsonb NOT NULL DEFAULT '{}'::jsonb, UNIQUE (source_id, artifact_url, document_id)
);
CREATE TABLE publication_candidates (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), source_id text NOT NULL REFERENCES sources(id), issuer_id uuid NOT NULL REFERENCES issuers(id), landing_url text NOT NULL,
  artifact_url text NOT NULL, original_title text NOT NULL, original_category text, published_at timestamptz, metadata jsonb NOT NULL DEFAULT '{}'::jsonb, UNIQUE (source_id, artifact_url)
);
CREATE TABLE collection_runs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), source_id text NOT NULL REFERENCES sources(id), issuer_id uuid REFERENCES issuers(id), window_start date NOT NULL, window_end date NOT NULL,
  cursor jsonb NOT NULL DEFAULT '{}'::jsonb, page_fingerprint text, status text NOT NULL, summary jsonb NOT NULL DEFAULT '{}'::jsonb, started_at timestamptz NOT NULL, finished_at timestamptz
);
CREATE TABLE coverage_gaps (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), issuer_id uuid NOT NULL REFERENCES issuers(id), fiscal_period_end date NOT NULL, period_kind text NOT NULL, scope text NOT NULL, assurance text NOT NULL,
  reason text NOT NULL, status text NOT NULL, UNIQUE (issuer_id, fiscal_period_end, period_kind, scope, assurance)
);
CREATE TABLE review_cases (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(), kind text NOT NULL, status text NOT NULL, source_id text REFERENCES sources(id), issuer_id uuid REFERENCES issuers(id), candidate_id uuid REFERENCES publication_candidates(id), coverage_gap_id uuid REFERENCES coverage_gaps(id),
  details jsonb NOT NULL, resolution jsonb, created_at timestamptz NOT NULL DEFAULT now(), resolved_at timestamptz
);

-- +goose Down
DROP TABLE review_cases, coverage_gaps, collection_runs, publication_candidates, publications, documents, quarantine_objects, stored_objects, report_revisions, financial_reports, sources, universe_memberships, universe_snapshots, issuer_identifiers, issuers;
