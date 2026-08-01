# VN30 Financial Report Collection Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a local-first Go pipeline that archives and verifies five completed fiscal years plus current-year quarterly first-party financial reports for dated VN30 constituents.

**Architecture:** A Go CLI and scheduler orchestrate source adapters, classification, validation, immutable object storage, and coverage reconciliation. PostgreSQL stores domain records and job state; MinIO stores content-addressed bytes; ClamAV scans payloads; standard HTTP is the default collection path and headless Chromium is an isolated fallback.

**Tech Stack:** Go 1.24+, Cobra, pgx v5, Goose, MinIO Go SDK v7, goquery, chromedp, robfig/cron v3, YAML v3, PostgreSQL 17, MinIO, ClamAV, Chromium, Docker Compose, testcontainers-go.

## Global Constraints

- V1 covers VN30 only; every Universe Snapshot must retain first-party evidence and effective dates.
- Collect five most recently completed fiscal years plus current-year quarterly reports.
- Keep consolidated and separate Financial Reports when both exist.
- Vietnamese Documents are required; English and bilingual Documents are linked alternate renditions.
- Use first-party HOSE, issuer IR, SSC, and VSDC sources only; never use aggregators.
- Preserve corrected, supplemented, and replacement Report Revisions; never overwrite history.
- Store verified bytes immutably by SHA-256 and retain every Publication's provenance.
- Maximum concurrency is one request per host with a default one request per second per host.
- Never bypass CAPTCHA, access controls, robots policy, site terms, or TLS verification.
- Ambiguity becomes a Review Case; absence becomes a Coverage Gap, never an invented fact.
- V1 excludes PDF extraction, OCR, financial metrics, embeddings, LLM analysis, recommendations, public APIs, and web UI.
- Canonical vocabulary comes from `CONTEXT.md`; do not introduce `Filing` as a domain type.
- All code paths accept `context.Context`; all external calls have bounded timeouts.
- Ordinary CI uses fixtures and containers, not live first-party websites.

## Planned File Structure

```text
.
├── cmd/collector/main.go
├── configs/
│   ├── sources.yaml
│   └── universe/vn30-development.yaml
├── internal/
│   ├── adapters/
│   │   ├── adapter.go
│   │   ├── hose/disclosures.go
│   │   ├── ir/browser.go
│   │   └── ir/html.go
│   ├── app/app.go
│   ├── classify/classifier.go
│   ├── cli/
│   ├── collect/service.go
│   ├── config/config.go
│   ├── coverage/reconciler.go
│   ├── domain/
│   ├── fetch/client.go
│   ├── schedule/scheduler.go
│   ├── store/object/minio.go
│   ├── store/postgres/
│   ├── universe/service.go
│   └── validate/
├── migrations/00001_initial.sql
├── testdata/
├── Dockerfile
├── compose.yaml
├── Makefile
└── go.mod
```

---

### Task 1: Bootstrap the Go CLI and local runtime

**Files:**
- Create: `.gitignore`
- Create: `go.mod`
- Create: `cmd/collector/main.go`
- Create: `internal/config/config.go`
- Create: `internal/config/config_test.go`
- Create: `internal/cli/root.go`
- Create: `.env.example`
- Create: `Dockerfile`
- Create: `compose.yaml`
- Create: `Makefile`

**Interfaces:**
- Consumes: No application code.
- Produces: `config.Load() (config.Config, error)`, `cli.NewRoot(config.Config) *cobra.Command`, and local PostgreSQL/MinIO/ClamAV services.

- [ ] **Step 1: Initialize version control and dependencies**

```bash
git init
go mod init trading-analyze
go get github.com/spf13/cobra@v1.9.1
go get gopkg.in/yaml.v3@v3.0.1
```

Expected: `.git/`, `go.mod`, and `go.sum` exist.

- [ ] **Step 2: Write the failing configuration tests**

```go
func TestLoadRejectsMissingRequiredValues(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("MINIO_ENDPOINT", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("expected DATABASE_URL error, got %v", err)
	}
}

func TestLoadUsesCrawlerDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://collector:collector@localhost:5432/collector?sslmode=disable")
	t.Setenv("MINIO_ENDPOINT", "localhost:9000")
	t.Setenv("MINIO_ACCESS_KEY", "collector")
	t.Setenv("MINIO_SECRET_KEY", "collector-secret")
	t.Setenv("CLAMAV_ADDRESS", "localhost:3310")
	t.Setenv("CRAWLER_CONTACT", "ops@example.invalid")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PerHostRPS != 1 || cfg.PerHostConcurrency != 1 || cfg.MaxDocumentBytes != 100<<20 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}
```

- [ ] **Step 3: Run the tests to verify they fail**

Run: `go test ./internal/config -run TestLoad -v`

Expected: FAIL because `Load` and `Config` do not exist.

- [ ] **Step 4: Implement configuration and the root command**

```go
type Config struct {
	DatabaseURL        string
	MinIOEndpoint      string
	MinIOAccessKey     string
	MinIOSecretKey     string
	MinIOUseTLS        bool
	ClamAVAddress      string
	CrawlerContact     string
	PerHostRPS         int
	PerHostConcurrency int
	MaxDocumentBytes   int64
}

func Load() (Config, error) {
	cfg := Config{
		DatabaseURL: os.Getenv("DATABASE_URL"),
		MinIOEndpoint: os.Getenv("MINIO_ENDPOINT"),
		MinIOAccessKey: os.Getenv("MINIO_ACCESS_KEY"),
		MinIOSecretKey: os.Getenv("MINIO_SECRET_KEY"),
		ClamAVAddress: os.Getenv("CLAMAV_ADDRESS"),
		CrawlerContact: os.Getenv("CRAWLER_CONTACT"),
		PerHostRPS: 1,
		PerHostConcurrency: 1,
		MaxDocumentBytes: 100 << 20,
	}
	for name, value := range map[string]string{
		"DATABASE_URL": cfg.DatabaseURL,
		"MINIO_ENDPOINT": cfg.MinIOEndpoint,
		"MINIO_ACCESS_KEY": cfg.MinIOAccessKey,
		"MINIO_SECRET_KEY": cfg.MinIOSecretKey,
		"CLAMAV_ADDRESS": cfg.ClamAVAddress,
		"CRAWLER_CONTACT": cfg.CrawlerContact,
	} {
		if value == "" {
			return Config{}, fmt.Errorf("%s is required", name)
		}
	}
	return cfg, nil
}
```

`cmd/collector/main.go` calls `config.Load`, builds `cli.NewRoot`, executes it, prints errors to stderr, and exits non-zero. `cli.NewRoot` creates a `collector` Cobra command with `SilenceUsage: true`.

- [ ] **Step 5: Add local containers**

`.gitignore` must contain:

```gitignore
.env
.superpowers/
bin/
coverage.out
```

```yaml
services:
  postgres:
    image: postgres:17-alpine
    environment:
      POSTGRES_USER: collector
      POSTGRES_PASSWORD: collector
      POSTGRES_DB: collector
    ports: ["5432:5432"]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U collector"]
      interval: 5s
      timeout: 3s
      retries: 20
  minio:
    image: minio/minio:RELEASE.2025-04-22T22-12-26Z
    command: server /data --console-address :9001
    environment:
      MINIO_ROOT_USER: collector
      MINIO_ROOT_PASSWORD: collector-secret
    ports: ["9000:9000", "9001:9001"]
  clamav:
    image: clamav/clamav:1.4
    ports: ["3310:3310"]
```

`Dockerfile` uses `golang:1.24-bookworm` as builder and installs `chromium` and `ca-certificates` in the runtime image.

- [ ] **Step 6: Verify bootstrap**

Run: `go test ./internal/config -v && go run ./cmd/collector --help && docker compose config`

Expected: tests PASS, CLI help lists `collector`, and Compose configuration validates.

- [ ] **Step 7: Commit**

```bash
git add .gitignore go.mod go.sum cmd internal/config internal/cli .env.example Dockerfile compose.yaml Makefile
git commit -m "chore: bootstrap collector runtime"
```

---

### Task 2: Define canonical domain types and semantic identity

**Files:**
- Create: `internal/domain/identity.go`
- Create: `internal/domain/report.go`
- Create: `internal/domain/report_test.go`
- Create: `internal/domain/source.go`
- Create: `internal/domain/collection.go`

**Interfaces:**
- Consumes: Standard library only.
- Produces: `domain.Issuer`, `domain.UniverseSnapshot`, `domain.FinancialReport`, `domain.ReportRevision`, `domain.Document`, `domain.Publication`, `domain.Source`, `domain.Candidate`, `domain.CollectionRun`, `domain.CoverageGap`, and `domain.ReviewCase`.

- [ ] **Step 1: Write failing semantic-key tests**

```go
func TestFinancialReportKeyExcludesLanguageAndURL(t *testing.T) {
	r := FinancialReport{
		IssuerID: "issuer-hpg",
		FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
		PeriodKind: PeriodAnnual,
		ReportType: ReportFinancialStatement,
		Scope: ScopeConsolidated,
		Assurance: AssuranceAudited,
	}
	want := "issuer-hpg|2025-12-31|annual|financial_statement|consolidated|audited"
	if got := r.Key(); got != want {
		t.Fatalf("Key() = %q, want %q", got, want)
	}
}

func TestReportRevisionCanSupersedeOnlySameReport(t *testing.T) {
	err := ValidateSupersession(
		ReportRevision{ID: "r2", FinancialReportID: "report-a"},
		ReportRevision{ID: "r1", FinancialReportID: "report-b"},
	)
	if !errors.Is(err, ErrCrossReportSupersession) {
		t.Fatalf("got %v", err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/domain -v`

Expected: FAIL because the domain types are undefined.

- [ ] **Step 3: Implement enums, records, and invariants**

```go
type PeriodKind string
const (
	PeriodQuarter PeriodKind = "quarter"
	PeriodInterim PeriodKind = "interim"
	PeriodAnnual PeriodKind = "annual"
)

type ReportScope string
const (
	ScopeConsolidated ReportScope = "consolidated"
	ScopeSeparate ReportScope = "separate"
	ScopeCombined ReportScope = "combined"
)

type Assurance string
const (
	AssuranceAudited Assurance = "audited"
	AssuranceReviewed Assurance = "reviewed"
	AssuranceUnaudited Assurance = "unaudited"
	AssuranceUnknown Assurance = "unknown"
)

type Issuer struct {
	ID string
	LegalName string
	Ticker string
	Venue string
	FiscalYearEndMonth time.Month
	FiscalYearEndDay int
	ExpectedScopes []ReportScope
}

type Source struct {
	ID string
	IssuerID string
	Ticker string
	OwnerKind SourceKind
	Name string
	SeedURL string
	AdapterKind AdapterKind
	Cadence string
	AllowedArtifactHosts []string
	Enabled bool
}

type FinancialReport struct {
	ID string
	IssuerID string
	FiscalPeriodEnd time.Time
	PeriodKind PeriodKind
	ReportType string
	Scope ReportScope
	Assurance Assurance
}

type StoredObject struct {
	SHA256 string
	MediaType string
	ByteLength int64
	ObjectKey string
	ScanStatus string
}

type QuarantineObject struct {
	SHA256 string
	ObjectKey string
	ByteLength int64
	Reason string
}

func (r FinancialReport) Key() string {
	return strings.Join([]string{
		r.IssuerID,
		r.FiscalPeriodEnd.Format("2006-01-02"),
		string(r.PeriodKind),
		r.ReportType,
		string(r.Scope),
		string(r.Assurance),
	}, "|")
}
```

Define typed constants for language, revision kind, source kind, adapter kind, run status, gap reason, and review status. `Candidate` retains `SourceID`, `IssuerID`, `PublishedAt`, `LandingURL`, `ArtifactURL`, `OriginalTitle`, `OriginalCategory`, and source metadata.

- [ ] **Step 4: Verify domain behavior**

Run: `go test ./internal/domain -v`

Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/domain
git commit -m "feat: define report collection domain"
```

---

### Task 3: Classify Vietnamese financial-report titles

**Files:**
- Create: `internal/classify/classifier.go`
- Create: `internal/classify/classifier_test.go`

**Interfaces:**
- Consumes: `domain.Candidate` and domain enums from Task 2.
- Produces: `classify.Classifier.Classify(domain.Candidate) (classify.Result, error)` and `classify.ErrAmbiguous`.

- [ ] **Step 1: Add Unicode normalization support**

Run: `go get golang.org/x/text@v0.23.0`

- [ ] **Step 2: Write table-driven failing tests**

```go
func TestClassifyVietnameseTitles(t *testing.T) {
	tests := []struct {
		title string
		period domain.PeriodKind
		scope domain.ReportScope
		assurance domain.Assurance
		language domain.Language
		revision domain.RevisionKind
	}{
		{"BCTC hop nhat Quy 1 nam 2025", domain.PeriodQuarter, domain.ScopeConsolidated, domain.AssuranceUnaudited, domain.LanguageVietnamese, domain.RevisionOriginal},
		{"Bao cao tai chinh rieng nam 2024 da kiem toan", domain.PeriodAnnual, domain.ScopeSeparate, domain.AssuranceAudited, domain.LanguageVietnamese, domain.RevisionOriginal},
		{"BCTC hop nhat ban nien 2025 da soat xet", domain.PeriodInterim, domain.ScopeConsolidated, domain.AssuranceReviewed, domain.LanguageVietnamese, domain.RevisionOriginal},
		{"Dinh chinh BCTC hop nhat Quy 2 nam 2025", domain.PeriodQuarter, domain.ScopeConsolidated, domain.AssuranceUnaudited, domain.LanguageVietnamese, domain.RevisionCorrection},
	}
	for _, tt := range tests {
		result, err := New().Classify(domain.Candidate{OriginalTitle: tt.title})
		if err != nil {
			t.Fatalf("%q: %v", tt.title, err)
		}
		if result.PeriodKind != tt.period || result.Scope != tt.scope || result.Assurance != tt.assurance || result.Language != tt.language || result.RevisionKind != tt.revision {
			t.Fatalf("%q: %+v", tt.title, result)
		}
	}
}

func TestClassifyRejectsMissingPeriod(t *testing.T) {
	_, err := New().Classify(domain.Candidate{OriginalTitle: "Bao cao tai chinh"})
	if !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("got %v", err)
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/classify -v`

Expected: FAIL because `Classifier` is undefined.

- [ ] **Step 4: Implement deterministic normalization and classification**

```go
type Result struct {
	PeriodKind domain.PeriodKind
	FiscalYear int
	Quarter int
	Scope domain.ReportScope
	Assurance domain.Assurance
	Language domain.Language
	RevisionKind domain.RevisionKind
}

func (Classifier) Classify(c domain.Candidate) (Result, error) {
	title := normalize(c.OriginalTitle)
	result := Result{
		Language: detectLanguage(title),
		RevisionKind: detectRevision(title),
	}
	result.PeriodKind, result.FiscalYear, result.Quarter = detectPeriod(title)
	result.Scope = detectScope(title)
	result.Assurance = detectAssurance(title, result.PeriodKind)
	if result.FiscalYear == 0 || result.PeriodKind == "" || result.Scope == "" {
		return Result{}, fmt.Errorf("%w: %q", ErrAmbiguous, c.OriginalTitle)
	}
	return result, nil
}
```

Normalize Unicode to lowercase ASCII for matching while preserving `Candidate.OriginalTitle`. Annual reports without `kiem toan` use `AssuranceUnknown`, not `AssuranceAudited`. Quarterly reports without assurance wording use `AssuranceUnaudited`. Add explicit cases for English, bilingual, `bo sung`, `thay the`, non-calendar fiscal years, and Q4 remaining quarterly.

- [ ] **Step 5: Run classifier tests**

Run: `go test ./internal/classify -v`

Expected: PASS for every taxonomy case.

- [ ] **Step 6: Commit**

```bash
git add internal/classify
git commit -m "feat: classify financial report titles"
```

---

### Task 4: Create the PostgreSQL schema and repository boundary

**Files:**
- Create: `migrations/00001_initial.sql`
- Create: `internal/store/postgres/db.go`
- Create: `internal/store/postgres/migrate.go`
- Create: `internal/store/postgres/repository.go`
- Create: `internal/store/postgres/repository_integration_test.go`
- Create: `internal/testutil/postgres.go`

**Interfaces:**
- Consumes: Domain types from Task 2 and `config.Config` from Task 1.
- Produces: `postgres.Open`, `postgres.Migrate`, and repository operations consumed by Task 8.

- [ ] **Step 1: Add database dependencies**

```bash
go get github.com/jackc/pgx/v5@v5.7.5
go get github.com/pressly/goose/v3@v3.24.1
go get github.com/testcontainers/testcontainers-go@v0.38.0
go get github.com/testcontainers/testcontainers-go/modules/postgres@v0.38.0
```

- [ ] **Step 2: Write a failing semantic-idempotency integration test**

```go
func TestUpsertFinancialReportIsIdempotent(t *testing.T) {
	ctx := context.Background()
	repo := newTestRepository(t)
	report := domain.FinancialReport{
		IssuerID: "00000000-0000-0000-0000-000000000001",
		FiscalPeriodEnd: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
		PeriodKind: domain.PeriodAnnual,
		ReportType: domain.ReportFinancialStatement,
		Scope: domain.ScopeConsolidated,
		Assurance: domain.AssuranceAudited,
	}
	first, err := repo.UpsertFinancialReport(ctx, report)
	if err != nil { t.Fatal(err) }
	second, err := repo.UpsertFinancialReport(ctx, report)
	if err != nil { t.Fatal(err) }
	if first.ID != second.ID {
		t.Fatalf("ids differ: %s %s", first.ID, second.ID)
	}
}
```

- [ ] **Step 3: Run the integration test to verify it fails**

Run: `go test ./internal/store/postgres -run TestUpsertFinancialReportIsIdempotent -v`

Expected: FAIL because migrations and repository do not exist.

- [ ] **Step 4: Create the schema**

The migration must create these tables in dependency order:

```sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE issuers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  legal_name text NOT NULL,
  fiscal_year_end_month smallint NOT NULL DEFAULT 12 CHECK (fiscal_year_end_month BETWEEN 1 AND 12),
  fiscal_year_end_day smallint NOT NULL DEFAULT 31 CHECK (fiscal_year_end_day BETWEEN 1 AND 31),
  expected_scopes text[] NOT NULL DEFAULT ARRAY['consolidated','separate'],
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE issuer_identifiers (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  issuer_id uuid NOT NULL REFERENCES issuers(id),
  kind text NOT NULL CHECK (kind IN ('ticker','isin','legal_name','venue')),
  value text NOT NULL,
  valid_from date NOT NULL,
  valid_to date,
  UNIQUE (kind, value, valid_from)
);
CREATE TABLE universe_snapshots (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  name text NOT NULL,
  announced_at timestamptz NOT NULL,
  effective_from date NOT NULL,
  effective_to date,
  evidence_url text NOT NULL,
  evidence_sha256 text NOT NULL,
  canonical boolean NOT NULL,
  UNIQUE (name, effective_from)
);
CREATE TABLE universe_memberships (
  snapshot_id uuid NOT NULL REFERENCES universe_snapshots(id),
  issuer_id uuid NOT NULL REFERENCES issuers(id),
  PRIMARY KEY (snapshot_id, issuer_id)
);
CREATE TABLE sources (
  id text PRIMARY KEY,
  issuer_id uuid REFERENCES issuers(id),
  owner_kind text NOT NULL,
  name text NOT NULL,
  seed_url text NOT NULL,
  adapter_kind text NOT NULL,
  cadence text NOT NULL,
  allowed_artifact_hosts text[] NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  last_fingerprint text,
  last_etag text,
  last_modified timestamptz
);
CREATE TABLE financial_reports (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  issuer_id uuid NOT NULL REFERENCES issuers(id),
  fiscal_period_end date NOT NULL,
  period_kind text NOT NULL,
  report_type text NOT NULL,
  scope text NOT NULL,
  assurance text NOT NULL,
  UNIQUE (issuer_id, fiscal_period_end, period_kind, report_type, scope, assurance)
);
CREATE TABLE report_revisions (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  financial_report_id uuid NOT NULL REFERENCES financial_reports(id),
  revision_kind text NOT NULL,
  published_at timestamptz,
  supersedes_revision_id uuid REFERENCES report_revisions(id)
);
CREATE UNIQUE INDEX report_revision_identity
  ON report_revisions (financial_report_id, revision_kind, COALESCE(published_at, '-infinity'::timestamptz));
CREATE TABLE stored_objects (
  sha256 text PRIMARY KEY,
  media_type text NOT NULL,
  byte_length bigint NOT NULL CHECK (byte_length > 0),
  object_key text NOT NULL UNIQUE,
  scan_status text NOT NULL CHECK (scan_status IN ('clean','infected','error')),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE quarantine_objects (
  sha256 text PRIMARY KEY,
  object_key text NOT NULL UNIQUE,
  byte_length bigint NOT NULL CHECK (byte_length > 0),
  reason text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE documents (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  report_revision_id uuid NOT NULL REFERENCES report_revisions(id),
  object_sha256 text NOT NULL REFERENCES stored_objects(sha256),
  language text NOT NULL,
  UNIQUE (report_revision_id, object_sha256, language)
);
CREATE TABLE publications (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  source_id text NOT NULL REFERENCES sources(id),
  document_id uuid NOT NULL REFERENCES documents(id),
  landing_url text NOT NULL,
  artifact_url text NOT NULL,
  final_url text NOT NULL,
  published_at timestamptz,
  retrieved_at timestamptz NOT NULL,
  original_title text NOT NULL,
  original_category text,
  response_headers jsonb NOT NULL DEFAULT '{}'::jsonb,
  UNIQUE (source_id, artifact_url, document_id)
);
CREATE TABLE publication_candidates (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  source_id text NOT NULL REFERENCES sources(id),
  issuer_id uuid NOT NULL REFERENCES issuers(id),
  landing_url text NOT NULL,
  artifact_url text NOT NULL,
  original_title text NOT NULL,
  original_category text,
  published_at timestamptz,
  metadata jsonb NOT NULL DEFAULT '{}'::jsonb,
  UNIQUE (source_id, artifact_url)
);
CREATE TABLE collection_runs (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  source_id text NOT NULL REFERENCES sources(id),
  issuer_id uuid REFERENCES issuers(id),
  window_start date NOT NULL,
  window_end date NOT NULL,
  cursor jsonb NOT NULL DEFAULT '{}'::jsonb,
  page_fingerprint text,
  status text NOT NULL,
  summary jsonb NOT NULL DEFAULT '{}'::jsonb,
  started_at timestamptz NOT NULL,
  finished_at timestamptz
);
CREATE TABLE coverage_gaps (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  issuer_id uuid NOT NULL REFERENCES issuers(id),
  fiscal_period_end date NOT NULL,
  period_kind text NOT NULL,
  scope text NOT NULL,
  assurance text NOT NULL,
  reason text NOT NULL,
  status text NOT NULL,
  UNIQUE (issuer_id, fiscal_period_end, period_kind, scope, assurance)
);
CREATE TABLE review_cases (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind text NOT NULL,
  status text NOT NULL,
  source_id text REFERENCES sources(id),
  issuer_id uuid REFERENCES issuers(id),
  candidate_id uuid REFERENCES publication_candidates(id),
  coverage_gap_id uuid REFERENCES coverage_gaps(id),
  details jsonb NOT NULL,
  resolution jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz
);
```

- [ ] **Step 5: Implement repository methods**

Implement `UpsertIssuer`, `UpsertSource`, `CreateUniverseSnapshot`, `UpsertCandidate`, `UpsertFinancialReport`, `CreateRevision`, `UpsertStoredObject`, `RecordQuarantineObject`, `CreateDocument`, `CreatePublication`, `StartRun`, `FinishRun`, `UpsertCoverageGap`, and `CreateReviewCase`. Use `INSERT ... ON CONFLICT ... RETURNING` and pgx transactions; uniqueness belongs in PostgreSQL, not read-modify-write Go code.

- [ ] **Step 6: Run repository tests**

Run: `go test ./internal/store/postgres -v`

Expected: PASS, including idempotency and foreign-key behavior.

- [ ] **Step 7: Commit**

```bash
git add migrations internal/store/postgres internal/testutil go.mod go.sum
git commit -m "feat: persist report archive metadata"
```

---

### Task 5: Validate, scan, and store immutable Documents

**Files:**
- Create: `internal/validate/validator.go`
- Create: `internal/validate/validator_test.go`
- Create: `internal/validate/clamav.go`
- Create: `internal/validate/clamav_test.go`
- Create: `internal/store/object/store.go`
- Create: `internal/store/object/minio.go`
- Create: `internal/store/object/minio_integration_test.go`
- Create: `internal/testutil/minio.go`

**Interfaces:**
- Consumes: `config.Config`.
- Produces: `validate.Validator.Validate(ctx, io.Reader) (validate.Result, error)`, `validate.Scanner.Scan(ctx, io.Reader)`, and `object.Store.PutVerified/PutQuarantine/Exists/Delete`.

- [ ] **Step 1: Add object-store dependencies**

```bash
go get github.com/minio/minio-go/v7@v7.0.95
go get github.com/testcontainers/testcontainers-go/modules/minio@v0.38.0
```

- [ ] **Step 2: Write failing validation tests**

```go
func TestValidatorAcceptsCleanPDFAndHashesBytes(t *testing.T) {
	payload := []byte("%PDF-1.7 financial report")
	v := New(100<<20, scannerStub{status: ScanClean})
	result, err := v.Validate(context.Background(), bytes.NewReader(payload))
	if err != nil { t.Fatal(err) }
	if result.MediaType != "application/pdf" || result.ByteLength != int64(len(payload)) {
		t.Fatalf("unexpected result: %+v", result)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(payload))
	if result.SHA256 != want { t.Fatalf("sha = %s, want %s", result.SHA256, want) }
}

func TestValidatorRejectsHTML(t *testing.T) {
	v := New(100<<20, scannerStub{status: ScanClean})
	_, err := v.Validate(context.Background(), strings.NewReader("<html>blocked</html>"))
	if !errors.Is(err, ErrUnsupportedContent) { t.Fatalf("got %v", err) }
}

func TestValidatorRejectsInfectedPayload(t *testing.T) {
	v := New(100<<20, scannerStub{status: ScanInfected})
	_, err := v.Validate(context.Background(), strings.NewReader("%PDF-1.7 bytes"))
	if !errors.Is(err, ErrInfected) { t.Fatalf("got %v", err) }
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/validate -v`

Expected: FAIL because validator and scanner do not exist.

- [ ] **Step 4: Implement validation and ClamAV INSTREAM**

```go
type Result struct {
	SHA256 string
	MediaType string
	ByteLength int64
	Bytes []byte
}

type Rejected struct {
	SHA256 string
	ByteLength int64
	Bytes []byte
	SafeToQuarantine bool
	Reason string
}

type Scanner interface {
	Scan(context.Context, io.Reader) (ScanStatus, error)
}

func (v Validator) Validate(ctx context.Context, r io.Reader) (Result, error) {
	payload, err := io.ReadAll(io.LimitReader(r, v.maxBytes+1))
	if err != nil { return Result{}, err }
	if int64(len(payload)) > v.maxBytes { return Result{}, ErrTooLarge }
	mediaType, err := detectPDFOrZIP(payload)
	if err != nil { return Result{}, err }
	status, err := v.scanner.Scan(ctx, bytes.NewReader(payload))
	if err != nil { return Result{}, fmt.Errorf("scan: %w", err) }
	if status != ScanClean { return Result{}, ErrInfected }
	sum := sha256.Sum256(payload)
	return Result{
		SHA256: hex.EncodeToString(sum[:]),
		MediaType: mediaType,
		ByteLength: int64(len(payload)),
		Bytes: payload,
	}, nil
}
```

Validation errors wrap a `Rejected` record. Unsupported but non-executable PDF/ZIP payloads can set `SafeToQuarantine: true`; ClamAV-infected payloads and scanner errors set it false. The ClamAV client implements the `zINSTREAM` chunk protocol over a deadline-bound TCP connection and maps `OK`, `FOUND`, and `ERROR` responses to distinct statuses.

- [ ] **Step 5: Implement MinIO content-addressed keys**

```go
func VerifiedKey(sha string) string {
	return path.Join("sha256", sha[0:2], sha[2:4], sha)
}

func (s *Store) PutVerified(ctx context.Context, result validate.Result) (string, error) {
	key := VerifiedKey(result.SHA256)
	_, err := s.client.PutObject(
		ctx, s.verifiedBucket, key,
		bytes.NewReader(result.Bytes), result.ByteLength,
		minio.PutObjectOptions{ContentType: result.MediaType},
	)
	return key, err
}
```

Create `verified` and `quarantine` buckets on startup. `PutVerified` is idempotent by key. `PutQuarantine` writes `quarantine/<date>/<sha256>` and never returns a verified object key.

- [ ] **Step 6: Run unit and MinIO integration tests**

Run: `go test ./internal/validate ./internal/store/object -v`

Expected: PASS for PDF, ZIP, HTML rejection, size rejection, infected payload, and idempotent writes.

- [ ] **Step 7: Commit**

```bash
git add internal/validate internal/store/object internal/testutil go.mod go.sum
git commit -m "feat: verify and store immutable documents"
```

---

### Task 6: Build the rate-limited HTTP fetcher and retry policy

**Files:**
- Create: `internal/fetch/client.go`
- Create: `internal/fetch/client_test.go`
- Create: `internal/fetch/errors.go`
- Create: `internal/fetch/retry.go`
- Create: `internal/fetch/retry_test.go`
- Create: `internal/fetch/robots.go`
- Create: `internal/fetch/robots_test.go`

**Interfaces:**
- Consumes: crawler limits and contact from `config.Config`.
- Produces: `fetch.Client.Get(ctx, rawURL) (fetch.Response, error)` and typed `fetch.ErrorClass` values.

- [ ] **Step 1: Add the rate limiter dependency**

```bash
go get golang.org/x/time@v0.12.0
go get github.com/temoto/robotstxt@v1.1.2
```

- [ ] **Step 2: Write failing retry and access-control tests**

```go
func TestClientRetriesTemporaryServerFailure(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = io.WriteString(w, "%PDF-1.7 report")
	}))
	defer server.Close()
	client := newTestClient(server.Client(), WithMaxAttempts(2), WithBackoff(time.Millisecond))
	response, err := client.Get(context.Background(), server.URL)
	if err != nil { t.Fatal(err) }
	defer response.Body.Close()
	if calls.Load() != 2 { t.Fatalf("calls = %d", calls.Load()) }
}

func TestClientDoesNotRetryForbidden(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer server.Close()
	_, err := newTestClient(server.Client(), WithMaxAttempts(4)).Get(context.Background(), server.URL)
	if !errors.Is(err, ErrAccessBlocked) { t.Fatalf("got %v", err) }
	if calls.Load() != 1 { t.Fatalf("calls = %d", calls.Load()) }
}

func TestClientRefusesRobotsDisallow(t *testing.T) {
	client := newTestClientWithRobots("User-agent: *\nDisallow: /private/")
	_, err := client.Get(context.Background(), "https://issuer.example/private/report.pdf")
	if !errors.Is(err, ErrRobotsDisallowed) { t.Fatalf("got %v", err) }
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `go test ./internal/fetch -v`

Expected: FAIL because client and typed errors do not exist.

- [ ] **Step 4: Implement host-scoped limits and response classification**

```go
type Response struct {
	Body io.ReadCloser
	StatusCode int
	FinalURL string
	Headers http.Header
}

type ErrorClass string
const (
	ErrorTransient ErrorClass = "transient"
	ErrorGone ErrorClass = "gone"
	ErrorAccessBlocked ErrorClass = "access_blocked"
	ErrorTLS ErrorClass = "tls"
	ErrorPermanent ErrorClass = "permanent"
)

func classifyStatus(code int) ErrorClass {
	switch {
	case code == http.StatusTooManyRequests || code >= 500:
		return ErrorTransient
	case code == http.StatusNotFound || code == http.StatusGone:
		return ErrorGone
	case code == http.StatusForbidden || code == http.StatusUnauthorized:
		return ErrorAccessBlocked
	default:
		return ErrorPermanent
	}
}
```

Maintain one `rate.Limiter` and one capacity-one semaphore per normalized hostname. Set `User-Agent` to `trading-analyze/1.0 (+<CRAWLER_CONTACT>)`. Cache each host's `robots.txt` for 24 hours; disallowed paths return `ErrRobotsDisallowed`, a 404 robots response allows crawling, and temporary robots failures block crawling until the next retry window. Retry only transient errors with bounded exponential backoff and jitter; honor `Retry-After`. Detect `x509.UnknownAuthorityError`, hostname mismatch, and certificate expiry as `ErrorTLS`; never set `InsecureSkipVerify`.

Add `GetConditional(ctx, Request{URL, ETag, ModifiedSince})`; send `If-None-Match` and `If-Modified-Since`, and expose HTTP 304 as `Response.NotModified`. HTML adapters use it for stable seed pages and persist returned `ETag`/Last-Modified metadata with the Source fingerprint.

- [ ] **Step 5: Run fetch tests under the race detector**

Run: `go test -race ./internal/fetch -v`

Expected: PASS, with no concurrent host-limit map races.

- [ ] **Step 6: Commit**

```bash
git add internal/fetch go.mod go.sum
git commit -m "feat: add polite resilient fetching"
```

---

### Task 7: Define adapters and implement static/browser link discovery

**Files:**
- Create: `internal/adapters/adapter.go`
- Create: `internal/adapters/ir/html.go`
- Create: `internal/adapters/ir/html_test.go`
- Create: `internal/adapters/ir/browser.go`
- Create: `internal/adapters/ir/browser_test.go`
- Create: `internal/adapters/ir/chromedp.go`
- Create: `testdata/ir/static-report-page.html`
- Create: `testdata/ir/dynamic-report-page.html`

**Interfaces:**
- Consumes: `domain.Source`, `domain.Issuer`, `domain.Candidate`, and `fetch.Client`.
- Produces: the spec's `adapters.SourceAdapter`, `ir.Renderer`, `ir.HTMLAdapter`, and `ir.BrowserAdapter`.

- [ ] **Step 1: Add parsing and browser dependencies**

```bash
go get github.com/PuerkitoBio/goquery@v1.10.3
go get github.com/chromedp/chromedp@v0.14.2
```

- [ ] **Step 2: Define the adapter contract**

```go
type DateWindow struct {
	From time.Time
	To time.Time
}

type FetchedDocument struct {
	Candidate domain.Candidate
	Body io.ReadCloser
	FinalURL string
	StatusCode int
	Headers http.Header
}

type SourceAdapter interface {
	Discover(context.Context, domain.Source, domain.Issuer, DateWindow) ([]domain.Candidate, error)
	Fetch(context.Context, domain.Candidate) (FetchedDocument, error)
}
```

- [ ] **Step 3: Write a failing static HTML contract test**

```go
func TestHTMLAdapterDiscoversOnlyReportArtifacts(t *testing.T) {
	page := fixtureServer(t, "testdata/ir/static-report-page.html")
	source := domain.Source{ID: "ir-hpg", SeedURL: page.URL, AdapterKind: domain.AdapterHTML}
	issuer := domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"}
	items, err := NewHTMLAdapter(page.Client()).Discover(context.Background(), source, issuer, adapters.DateWindow{
		From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC),
	})
	if err != nil { t.Fatal(err) }
	if len(items) != 2 { t.Fatalf("got %d candidates: %+v", len(items), items) }
	if items[0].LandingURL != page.URL || !strings.HasSuffix(items[0].ArtifactURL, ".pdf") {
		t.Fatalf("bad provenance: %+v", items[0])
	}
}
```

The fixture contains two BCTC links plus annual-report, governance, navigation, and off-domain links that must not become candidates.

- [ ] **Step 4: Implement static discovery**

Parse all `a[href]` elements, resolve relative URLs against `Source.SeedURL`, reject off-domain links unless the hostname is explicitly allowed by Source metadata, and accept only PDF/ZIP artifacts whose title or surrounding text contains normalized financial-statement tokens. Fingerprint the response body with SHA-256 and return it in candidate metadata.

- [ ] **Step 5: Write and implement a browser-renderer contract test**

```go
type Renderer interface {
	HTML(context.Context, string) (string, error)
	CaptureJSON(context.Context, string, *regexp.Regexp) ([][]byte, error)
}

func TestBrowserAdapterUsesRenderedDOM(t *testing.T) {
	renderer := rendererStub{html: `<a href="/reports/BCTC-Q1-2025.pdf">BCTC hop nhat Q1 2025</a>`}
	adapter := NewBrowserAdapter(renderer, fetcherStub{})
	items, err := adapter.Discover(context.Background(),
		domain.Source{ID: "ir-fpt", SeedURL: "https://fpt.example/ir", AdapterKind: domain.AdapterBrowser},
		domain.Issuer{ID: "issuer-fpt", Ticker: "FPT"},
		adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)},
	)
	if err != nil { t.Fatal(err) }
	if len(items) != 1 { t.Fatalf("got %+v", items) }
}
```

`chromedp.Renderer` uses a fresh incognito context per Source, waits for network idle with a hard timeout, disables downloads and credentials, and returns rendered HTML. `CaptureJSON` listens to DevTools network responses matching the supplied URL regex and reads response bodies without weakening browser security.

- [ ] **Step 6: Run adapter tests**

Run: `go test ./internal/adapters/... -v`

Expected: PASS without external network access.

- [ ] **Step 7: Commit**

```bash
git add internal/adapters testdata/ir go.mod go.sum
git commit -m "feat: add source adapter contracts"
```

---

### Task 8: Orchestrate idempotent candidate-to-Publication collection

**Files:**
- Create: `internal/collect/service.go`
- Create: `internal/collect/service_test.go`
- Create: `internal/collect/repository.go`
- Create: `internal/collect/ports.go`
- Modify: `internal/store/postgres/repository.go`

**Interfaces:**
- Consumes: SourceAdapter from Task 7, Classifier from Task 3, Validator/Object Store from Task 5, and PostgreSQL operations from Task 4.
- Produces: `collect.Service.Run(ctx, source, issuer, window) (domain.RunSummary, error)`.

- [ ] **Step 1: Define orchestration ports**

```go
type Repository interface {
	StartRun(context.Context, domain.Source, domain.Issuer, adapters.DateWindow) (domain.CollectionRun, error)
	UpsertCandidate(context.Context, domain.Candidate) (domain.Candidate, error)
	UpsertFinancialReport(context.Context, domain.FinancialReport) (domain.FinancialReport, error)
	CreateRevision(context.Context, domain.ReportRevision) (domain.ReportRevision, error)
	UpsertStoredObject(context.Context, domain.StoredObject) (domain.StoredObject, error)
	RecordQuarantineObject(context.Context, domain.QuarantineObject) (domain.QuarantineObject, error)
	CreateDocument(context.Context, domain.Document) (domain.Document, error)
	CreatePublication(context.Context, domain.Publication) (domain.Publication, error)
	CreateReviewCase(context.Context, domain.ReviewCase) (domain.ReviewCase, error)
	FinishRun(context.Context, domain.CollectionRun, domain.RunSummary, error) error
}

type ObjectStore interface {
	PutVerified(context.Context, validate.Result) (string, error)
	PutQuarantine(context.Context, string, []byte) (string, error)
}
```

- [ ] **Step 2: Write a failing idempotent collection test**

```go
func TestRunCreatesOneDocumentAndTwoPublicationsForSameBytes(t *testing.T) {
	payload := []byte("%PDF-1.7 report")
	fixture := newServiceFixture(payload)
	first, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil { t.Fatal(err) }
	second, err := fixture.service.Run(context.Background(), fixture.irSource, fixture.issuer, fixture.window)
	if err != nil { t.Fatal(err) }
	if first.Verified != 1 || second.Deduplicated != 1 {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	if fixture.repo.StoredObjectCount() != 1 || fixture.repo.PublicationCount() != 2 {
		t.Fatalf("objects=%d publications=%d", fixture.repo.StoredObjectCount(), fixture.repo.PublicationCount())
	}
}
```

- [ ] **Step 3: Run the test to verify it fails**

Run: `go test ./internal/collect -v`

Expected: FAIL because `Service` does not exist.

- [ ] **Step 4: Implement the collection transaction flow**

```go
func (s *Service) Run(ctx context.Context, source domain.Source, issuer domain.Issuer, window adapters.DateWindow) (summary domain.RunSummary, runErr error) {
	run, err := s.repo.StartRun(ctx, source, issuer, window)
	if err != nil { return summary, err }
	defer func() { runErr = errors.Join(runErr, s.repo.FinishRun(ctx, run, summary, runErr)) }()
	adapter, err := s.adapters.For(source.AdapterKind)
	if err != nil { return summary, err }
	candidates, err := adapter.Discover(ctx, source, issuer, window)
	if err != nil { return summary, err }
	for _, candidate := range candidates {
		summary.Discovered++
		if err := s.collectCandidate(ctx, source, issuer, candidate, &summary); err != nil {
			if !s.handleCandidateError(ctx, source, issuer, candidate, err, &summary) {
				return summary, err
			}
		}
	}
	return summary, nil
}
```

`collectCandidate` persists the candidate, classifies it, fetches and validates bytes, puts the content-addressed object, upserts Financial Report and Report Revision, creates Document and Publication, and updates summary counts. A safe `validate.Rejected` payload is written with `PutQuarantine` and `RecordQuarantineObject`; infected or scanner-error bytes are not retained. Classification ambiguity, access denial, invalid content, and conflicting revision relationships create Review Cases and allow the remaining candidates to continue. Database/object-store outages fail the run.

- [ ] **Step 5: Run unit and repository-backed integration tests**

Run: `go test ./internal/collect ./internal/store/postgres -v`

Expected: PASS for duplicate Publications, alternate languages, corrections, Review Cases, and interrupted runs.

- [ ] **Step 6: Commit**

```bash
git add internal/collect internal/store/postgres
git commit -m "feat: orchestrate verified report collection"
```

---

### Task 9: Import and validate dated VN30 Universe Snapshots

**Files:**
- Create: `internal/universe/service.go`
- Create: `internal/universe/service_test.go`
- Create: `internal/universe/input.go`
- Create: `configs/universe/vn30-development.yaml`
- Create: `internal/cli/universe.go`
- Modify: `internal/cli/root.go`

**Interfaces:**
- Consumes: fetch client, validator, object store, and repository.
- Produces: `universe.Service.Sync(ctx, universe.Input) (domain.UniverseSnapshot, error)` and `collector universe sync`.

- [ ] **Step 1: Write failing evidence and membership tests**

```go
func TestSyncRejectsWrongConstituentCount(t *testing.T) {
	input := Input{Name: "VN30", Canonical: true, Members: []MemberInput{{Ticker: "ACB"}, {Ticker: "HPG"}}}
	_, err := newFixtureService().Sync(context.Background(), input)
	if !errors.Is(err, ErrExpectedThirtyMembers) { t.Fatalf("got %v", err) }
}

func TestCollectRequiresCanonicalSnapshot(t *testing.T) {
	snapshot := domain.UniverseSnapshot{Name: "VN30", Canonical: false}
	err := ValidateForProduction(snapshot)
	if !errors.Is(err, ErrNonCanonicalSnapshot) { t.Fatalf("got %v", err) }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/universe -v`

Expected: FAIL because universe service does not exist.

- [ ] **Step 3: Implement evidence-preserving sync**

```go
type Input struct {
	Name string `yaml:"name"`
	AnnouncedAt time.Time `yaml:"announced_at"`
	EffectiveFrom time.Time `yaml:"effective_from"`
	EffectiveTo *time.Time `yaml:"effective_to"`
	EvidenceURL string `yaml:"evidence_url"`
	Canonical bool `yaml:"canonical"`
	Members []MemberInput `yaml:"members"`
}

type MemberInput struct {
	Ticker string `yaml:"ticker"`
	LegalName string `yaml:"legal_name"`
	Venue string `yaml:"venue"`
}

func (s *Service) Sync(ctx context.Context, input Input) (domain.UniverseSnapshot, error) {
	if input.Name != "VN30" || len(uniqueMemberTickers(input.Members)) != 30 {
		return domain.UniverseSnapshot{}, ErrExpectedThirtyMembers
	}
	evidence, err := s.fetcher.Get(ctx, input.EvidenceURL)
	if err != nil { return domain.UniverseSnapshot{}, err }
	verified, err := s.validator.Validate(ctx, evidence.Body)
	if err != nil { return domain.UniverseSnapshot{}, err }
	objectKey, err := s.objects.PutVerified(ctx, verified)
	if err != nil { return domain.UniverseSnapshot{}, err }
	return s.repo.CreateUniverseSnapshot(ctx, input, verified.SHA256, objectKey)
}
```

The sync upserts Issuers and ticker histories, archives evidence bytes, and writes all memberships transactionally. A canonical snapshot is immutable once used by a Collection Run.

- [ ] **Step 4: Add the development snapshot**

`configs/universe/vn30-development.yaml` uses the verified 2026-07-06 first-party tracker portfolio URL from the research report, sets `canonical: false`, and includes exactly:

```yaml
name: VN30
announced_at: 2026-07-03T00:00:00+07:00
effective_from: 2026-07-06T00:00:00+07:00
evidence_url: https://staticfile.hsx.vn/Uploads/UploadDocuments/2476690/20260703%20-%20FUEKIV30%20-%20DMCK%20co%20cau%20ngay%2006.07.2026.pdf
canonical: false
members:
  - {ticker: ACB, legal_name: Asia Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: BID, legal_name: Joint Stock Commercial Bank for Investment and Development of Vietnam, venue: HOSE}
  - {ticker: BSR, legal_name: Binh Son Refining and Petrochemical Joint Stock Company, venue: HOSE}
  - {ticker: CTG, legal_name: Vietnam Joint Stock Commercial Bank for Industry and Trade, venue: HOSE}
  - {ticker: FPT, legal_name: FPT Corporation, venue: HOSE}
  - {ticker: GAS, legal_name: PetroVietnam Gas Joint Stock Corporation, venue: HOSE}
  - {ticker: GVR, legal_name: Vietnam Rubber Group - Joint Stock Company, venue: HOSE}
  - {ticker: HDB, legal_name: Ho Chi Minh City Development Joint Stock Commercial Bank, venue: HOSE}
  - {ticker: HPG, legal_name: Hoa Phat Group Joint Stock Company, venue: HOSE}
  - {ticker: LPB, legal_name: Loc Phat Vietnam Joint Stock Commercial Bank, venue: HOSE}
  - {ticker: MBB, legal_name: Military Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: MSN, legal_name: Masan Group Corporation, venue: HOSE}
  - {ticker: MWG, legal_name: Mobile World Investment Corporation, venue: HOSE}
  - {ticker: PLX, legal_name: Vietnam National Petroleum Group, venue: HOSE}
  - {ticker: SAB, legal_name: Saigon Beer-Alcohol-Beverage Corporation, venue: HOSE}
  - {ticker: SHB, legal_name: Saigon-Hanoi Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: SSB, legal_name: Southeast Asia Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: SSI, legal_name: SSI Securities Corporation, venue: HOSE}
  - {ticker: STB, legal_name: Saigon Thuong Tin Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: TCB, legal_name: Vietnam Technological and Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: TPB, legal_name: Tien Phong Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: VCB, legal_name: Joint Stock Commercial Bank for Foreign Trade of Vietnam, venue: HOSE}
  - {ticker: VHM, legal_name: Vinhomes Joint Stock Company, venue: HOSE}
  - {ticker: VIB, legal_name: Vietnam International Commercial Joint Stock Bank, venue: HOSE}
  - {ticker: VIC, legal_name: Vingroup Joint Stock Company, venue: HOSE}
  - {ticker: VJC, legal_name: Vietjet Aviation Joint Stock Company, venue: HOSE}
  - {ticker: VNM, legal_name: Vietnam Dairy Products Joint Stock Company, venue: HOSE}
  - {ticker: VPB, legal_name: Vietnam Prosperity Joint Stock Commercial Bank, venue: HOSE}
  - {ticker: VPL, legal_name: Vinpearl Joint Stock Company, venue: HOSE}
  - {ticker: VRE, legal_name: Vincom Retail Joint Stock Company, venue: HOSE}
```

`collector universe sync --file ...` refuses non-canonical input unless `--allow-noncanonical` is set. Every production collect command refuses a non-canonical active snapshot.

- [ ] **Step 5: Verify and commit**

Run: `go test ./internal/universe ./internal/cli -v`

Expected: PASS for count, duplicate ticker, evidence validation, canonical gate, and immutable effective-period behavior.

```bash
git add internal/universe internal/cli configs/universe
git commit -m "feat: version VN30 universe snapshots"
```

---

### Task 10: Discover HOSE disclosure candidates

**Files:**
- Create: `internal/adapters/hose/disclosures.go`
- Create: `internal/adapters/hose/disclosures_test.go`
- Create: `internal/adapters/hose/chromedp.go`
- Create: `internal/adapters/hose/jsonwalk.go`
- Create: `testdata/hose/disclosures.json`
- Create: `testdata/hose/disclosure-page.html`

**Interfaces:**
- Consumes: `hose.DisclosureBrowser.Search`, `fetch.Client`, SourceAdapter contract, Issuer ticker, and DateWindow.
- Produces: `hose.DisclosureAdapter` registered as `domain.AdapterHOSEDisclosures`.

- [ ] **Step 1: Write a failing fixture-backed discovery test**

```go
func TestDisclosureAdapterFindsTickerReportsInWindow(t *testing.T) {
	payload := readFixture(t, "testdata/hose/disclosures.json")
	renderer := rendererStub{jsonBodies: [][]byte{payload}}
	adapter := NewDisclosureAdapter(renderer, fetcherStub{})
	items, err := adapter.Discover(context.Background(),
		domain.Source{ID: "hose-disclosures", SeedURL: "https://www.hsx.vn/vi/quy-dinh-hose/cong-bo-thong-tin"},
		domain.Issuer{ID: "issuer-hpg", Ticker: "HPG"},
		adapters.DateWindow{From: date(2025, 1, 1), To: date(2025, 12, 31)},
	)
	if err != nil { t.Fatal(err) }
	if len(items) != 2 { t.Fatalf("got %+v", items) }
	for _, item := range items {
		if item.SourceID != "hose-disclosures" || item.IssuerID != "issuer-hpg" || item.LandingURL == "" || item.ArtifactURL == "" {
			t.Fatalf("incomplete candidate: %+v", item)
		}
	}
}
```

The fixture includes HPG BCTC records, another ticker, an annual report, and an out-of-window record.

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/adapters/hose -v`

Expected: FAIL because HOSE adapter does not exist.

- [ ] **Step 3: Implement resilient JSON extraction**

```go
var aliases = FieldAliases{
	Ticker: []string{"symbol", "stockSymbol", "code", "ticker"},
	Title: []string{"title", "name", "subject", "headline"},
	Date: []string{"publishedAt", "publishDate", "date", "createdAt"},
	URL: []string{"attachmentUrl", "fileUrl", "downloadUrl", "url"},
}

func ExtractRecords(body []byte, aliases FieldAliases) ([]Record, error) {
	var value any
	if err := json.Unmarshal(body, &value); err != nil { return nil, err }
	var records []Record
	walkObjects(value, func(object map[string]any) {
		if record, ok := aliases.Record(object); ok {
			records = append(records, record)
		}
	})
	return records, nil
}
```

Define the browser boundary:

```go
type DisclosureBrowser interface {
	Search(context.Context, string, string, adapters.DateWindow, *regexp.Regexp) ([][]byte, error)
}
```

`chromedp.go` opens the stable HOSE disclosure page, locates controls by normalized `aria-label`, placeholder, or adjacent text containing `ma chung khoan`, `tu ngay`, and `den ngay`, fills exact ticker and `dd/mm/yyyy` dates, submits the button whose normalized text is `xem ket qua` or `tim kiem`, paginates until no enabled next control remains, and captures JSON responses matching `(?i)/(disclosure|news|article|issuer)/`. Recursively extract candidate records using the alias set, then filter by exact ticker, DateWindow, financial-statement title tokens, and first-party artifact hostname. Preserve the stable HOSE page as `LandingURL`; private API URLs remain response metadata, not source seeds.

- [ ] **Step 4: Add drift behavior**

If no captured response yields recognizable records, fingerprint the rendered HTML and return `adapters.ErrSourceDrift`. The collection service converts that error into one Source-level Review Case, not 30 duplicate Issuer cases.

- [ ] **Step 5: Run tests and commit**

Run: `go test ./internal/adapters/hose ./internal/collect -v`

Expected: PASS for field aliases, ticker/date filtering, relative artifact URLs, empty responses, and source drift.

```bash
git add internal/adapters/hose testdata/hose internal/collect
git commit -m "feat: discover HOSE financial reports"
```

---

### Task 11: Configure and prove the five-Issuer pilot

**Files:**
- Create: `internal/config/sources.go`
- Create: `internal/config/sources_test.go`
- Create: `configs/sources.yaml`
- Create: `internal/adapters/registry.go`
- Create: `internal/adapters/registry_test.go`
- Create: `testdata/pilot/acb.html`
- Create: `testdata/pilot/bsr.html`
- Create: `testdata/pilot/fpt.html`
- Create: `testdata/pilot/hpg.html`
- Create: `testdata/pilot/vic.html`

**Interfaces:**
- Consumes: HTML, browser, and HOSE adapters from Tasks 7 and 10.
- Produces: `config.LoadSources(path) ([]domain.Source, error)` and `adapters.Registry.For(domain.AdapterKind) SourceAdapter`.

- [ ] **Step 1: Write failing Source configuration tests**

```go
func TestLoadPilotSources(t *testing.T) {
	sources, err := LoadSources("../../configs/sources.yaml")
	if err != nil { t.Fatal(err) }
	var tickers []string
	for _, source := range sources {
		if source.OwnerKind == domain.SourceIssuerIR {
			tickers = append(tickers, source.Ticker)
		}
	}
	want := []string{"ACB", "BSR", "FPT", "HPG", "VIC"}
	if !slices.Equal(want, tickers) {
		t.Fatalf("tickers = %v, want %v", tickers, want)
	}
}

func TestLoadSourcesRejectsNonFirstPartyHost(t *testing.T) {
	_, err := decodeSources([]byte("sources:\n- id: bad\n  ticker: HPG\n  owner_kind: issuer_ir\n  seed_url: https://cafef.vn/hpg\n  adapter_kind: html\n  cadence: weekly\n"))
	if !errors.Is(err, ErrDisallowedSource) { t.Fatalf("got %v", err) }
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/config ./internal/adapters -v`

Expected: FAIL because Source loader and registry do not exist.

- [ ] **Step 3: Define and load pilot Sources**

```yaml
sources:
  - id: hose-disclosures
    owner_kind: exchange
    name: HOSE issuer disclosures
    seed_url: https://www.hsx.vn/vi/quy-dinh-hose/cong-bo-thong-tin
    adapter_kind: hose_disclosures
    cadence: daily
    allowed_artifact_hosts: [staticfile.hsx.vn]
  - id: ir-acb
    ticker: ACB
    owner_kind: issuer_ir
    name: ACB Investor Relations
    seed_url: https://acb.com.vn/nha-dau-tu
    adapter_kind: browser_links
    cadence: weekly
    allowed_artifact_hosts: [acb.com.vn]
  - id: ir-bsr
    ticker: BSR
    owner_kind: issuer_ir
    name: BSR Financial Statements
    seed_url: https://bsr.com.vn/bao-cao-tai-chinh
    adapter_kind: html
    cadence: weekly
    allowed_artifact_hosts: [bsr.com.vn]
  - id: ir-fpt
    ticker: FPT
    owner_kind: issuer_ir
    name: FPT Financial Reports
    seed_url: https://fpt.com/en/ir/report?tab=3
    adapter_kind: browser_links
    cadence: weekly
    allowed_artifact_hosts: [fpt.com]
  - id: ir-hpg
    ticker: HPG
    owner_kind: issuer_ir
    name: Hoa Phat Financial Statements
    seed_url: https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh
    adapter_kind: html
    cadence: weekly
    allowed_artifact_hosts: [www.hoaphat.com.vn, hoaphat.com.vn]
  - id: ir-vic
    ticker: VIC
    owner_kind: issuer_ir
    name: Vingroup Financial Statements
    seed_url: https://vingroup.net/en/investor-relations/financial-statement
    adapter_kind: browser_links
    cadence: weekly
    allowed_artifact_hosts: [vingroup.net, www.vingroup.net]
```

`LoadSources` validates unique IDs, HTTPS URLs, known adapter/cadence values, one ticker per issuer source, first-party allowlists, and absence of known aggregator domains.

- [ ] **Step 4: Implement registry and fixture contracts**

```go
type Registry struct {
	adapters map[domain.AdapterKind]adapters.SourceAdapter
}

func (r Registry) For(kind domain.AdapterKind) (adapters.SourceAdapter, error) {
	adapter, ok := r.adapters[kind]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownAdapter, kind)
	}
	return adapter, nil
}
```

Each pilot fixture must contain at least one annual audited, one quarterly, one consolidated or separate marker, and one irrelevant document. Run the same adapter contract against all five fixtures and assert candidates preserve Source, Issuer, landing URL, artifact URL, title, and published date.

- [ ] **Step 5: Add opt-in live pilot smoke tests**

```go
func TestLivePilotSeeds(t *testing.T) {
	if os.Getenv("LIVE_SOURCES") != "1" {
		t.Skip("set LIVE_SOURCES=1 for first-party smoke checks")
	}
	for _, source := range loadPilotSources(t) {
		t.Run(source.ID, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			err := smokeSeed(ctx, source)
			if err != nil { t.Fatal(err) }
		})
	}
}
```

Smoke checks verify permitted reachability and recognizable page shape only. They do not bulk-download Documents and do not run in ordinary CI.

- [ ] **Step 6: Verify and commit**

Run: `go test ./internal/config ./internal/adapters/... -v`

Expected: PASS for all five fixture contracts and Source-policy validation.

```bash
git add internal/config internal/adapters configs/sources.yaml testdata/pilot
git commit -m "feat: configure five issuer pilot"
```

---

### Task 12: Reconcile expected coverage and create Review Cases

**Files:**
- Create: `internal/coverage/reconciler.go`
- Create: `internal/coverage/reconciler_test.go`
- Create: `internal/coverage/expectation.go`
- Modify: `internal/store/postgres/repository.go`
- Modify: `internal/domain/collection.go`

**Interfaces:**
- Consumes: active canonical Universe Snapshot, Issuer fiscal calendars/scopes, Financial Reports, Documents, and Publications.
- Produces: `coverage.Reconciler.Reconcile(ctx, snapshotID, asOf, completedYears) (coverage.Summary, error)`.

- [ ] **Step 1: Write failing calendar and language tests**

```go
func TestBuildExpectationsIncludesFiveYearsAndCurrentYTD(t *testing.T) {
	issuer := domain.Issuer{
		ID: "issuer-hpg",
		FiscalYearEndMonth: time.December,
		FiscalYearEndDay: 31,
		ExpectedScopes: []domain.ReportScope{domain.ScopeConsolidated, domain.ScopeSeparate},
	}
	items := BuildExpectations(issuer, time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), 5)
	if len(items) != 54 {
		t.Fatalf("got %d expectations, want 54", len(items))
	}
	if !contains(items, date(2025, 12, 31), domain.PeriodQuarter, 4) {
		t.Fatal("Q4 expectation missing")
	}
	if !contains(items, date(2025, 12, 31), domain.PeriodAnnual, 0) {
		t.Fatal("audited annual expectation missing")
	}
}

func TestReconcileRequiresVietnameseDocument(t *testing.T) {
	fixture := reportFixtureWithOnlyEnglishDocument()
	summary, err := fixture.reconciler.Reconcile(context.Background(), fixture.snapshotID, date(2026, 8, 1), 5)
	if err != nil { t.Fatal(err) }
	if summary.GapsByReason[domain.GapMissingVietnameseDocument] != 1 {
		t.Fatalf("summary=%+v", summary)
	}
}
```

Five completed years produce Q1-Q4 plus audited annual per year. At 2026-08-01, current-year expectations include Q1 and Q2 only. Two expected scopes therefore produce `(5 * 5 + 2) * 2 = 54` slots.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/coverage -v`

Expected: FAIL because expectations and reconciler do not exist.

- [ ] **Step 3: Implement fiscal-period generation**

```go
type Expectation struct {
	IssuerID string
	FiscalPeriodEnd time.Time
	PeriodKind domain.PeriodKind
	Quarter int
	Scope domain.ReportScope
	Assurance domain.Assurance
	RequiredLanguage domain.Language
}

func BuildExpectations(issuer domain.Issuer, asOf time.Time, completedYears int) []Expectation {
	var result []Expectation
	for _, fiscalYear := range completedFiscalYears(issuer, asOf, completedYears) {
		for quarter := 1; quarter <= 4; quarter++ {
			result = appendForScopes(result, issuer, quarterExpectation(issuer, fiscalYear, quarter))
		}
		result = appendForScopes(result, issuer, annualExpectation(issuer, fiscalYear))
	}
	for _, quarter := range completedCurrentQuarters(issuer, asOf) {
		result = appendForScopes(result, issuer, quarterExpectation(issuer, fiscalYearFor(asOf), quarter))
	}
	return result
}
```

Annual expectations use `AssuranceAudited`; quarterly expectations use `AssuranceUnaudited`. Interim reviewed reports are recorded when discovered but are not required slots in the user-approved v1 scope.

- [ ] **Step 4: Implement gap/review transitions**

For every expectation, query matching Financial Reports and Report Revisions. Set:

- `verified` when a clean Vietnamese or bilingual Document has first-party Publication evidence.
- `missing_report` when no matching Financial Report exists.
- `missing_vietnamese_document` when only English Documents exist.
- `blocked_source`, `invalid_document`, or `ambiguous` when a linked Review Case explains the failure.
- `not_applicable` only through explicit human resolution.

Use `UpsertCoverageGap` so reruns update state without duplicates. Close a gap automatically only when its exact expectation becomes verified.

- [ ] **Step 5: Run reconciler tests**

Run: `go test ./internal/coverage ./internal/store/postgres -v`

Expected: PASS for calendar-year and non-calendar-year Issuers, Q4 versus annual, scopes, language, and gap transitions.

- [ ] **Step 6: Commit**

```bash
git add internal/coverage internal/store/postgres internal/domain
git commit -m "feat: reconcile report coverage gaps"
```

---

### Task 13: Expose CLI operations, reviews, retries, and schedules

**Files:**
- Create: `internal/app/app.go`
- Create: `internal/cli/collect.go`
- Create: `internal/cli/status.go`
- Create: `internal/cli/review.go`
- Create: `internal/cli/retry.go`
- Create: `internal/cli/reconcile.go`
- Create: `internal/cli/schedule.go`
- Create: `internal/cli/cli_test.go`
- Create: `internal/schedule/scheduler.go`
- Create: `internal/schedule/scheduler_test.go`
- Modify: `internal/cli/root.go`

**Interfaces:**
- Consumes: universe, collect, coverage, repository, adapter registry, object store, validator, and clock.
- Produces: all normative CLI commands from the design and `schedule.Scheduler.Start(ctx)`.

- [ ] **Step 1: Write failing command-tree tests**

```go
func TestRootContainsNormativeCommands(t *testing.T) {
	root := newTestRoot()
	want := []string{
		"universe sync",
		"collect incremental",
		"collect backfill",
		"collect issuer",
		"status",
		"review list",
		"review resolve",
		"retry",
		"reconcile",
		"schedule",
	}
	for _, path := range want {
		if _, _, err := root.Find(strings.Fields(path)); err != nil {
			t.Errorf("missing %q: %v", path, err)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/cli ./internal/schedule -v`

Expected: FAIL because commands and scheduler do not exist.

- [ ] **Step 3: Assemble dependencies once**

Run: `go get github.com/robfig/cron/v3@v3.0.1`

```go
type App struct {
	Universe *universe.Service
	Collector *collect.Service
	Coverage *coverage.Reconciler
	Repository collect.Repository
	Scheduler *schedule.Scheduler
}

func Build(ctx context.Context, cfg config.Config) (*App, func() error, error) {
	pool, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil { return nil, nil, err }
	if err := postgres.Migrate(ctx, pool); err != nil { pool.Close(); return nil, nil, err }
	app, err := wireServices(ctx, cfg, pool)
	if err != nil { pool.Close(); return nil, nil, err }
	return app, func() error { pool.Close(); return nil }, nil
}
```

CLI commands call application services and render text tables by default plus JSON when `--json` is supplied. No command constructs adapters or database pools directly.

Construct one `log/slog` JSON logger in `app.Build` and inject it into fetch, adapters, collection, coverage, and scheduling. Every record includes `run_id`, `source_id`, and `issuer_id` when available; never log downloaded bytes or credentials.

- [ ] **Step 4: Implement command behavior**

- `collect incremental`: active canonical snapshot; daily Sources due now.
- `collect backfill --years 5`: newest-to-oldest windows, persisted cursor, all due issuer Sources.
- `collect issuer --ticker HPG --from 2021-01-01`: one Issuer with canonical-membership validation.
- `status`: source freshness, run counts, Document counts, Coverage Gaps, Review Cases.
- `review list`: filter by status, kind, Source, or ticker.
- `review resolve --id <uuid> --resolution <json-file>`: auditable transition to resolved.
- `retry --run-id <uuid>`: retry only failed/reviewable work, never clean completed runs.
- `reconcile`: coverage plus orphan object/metadata reconciliation.

All three `collect` subcommands accept `--allow-noncanonical` only for explicit development runs. The default is a hard canonical-snapshot requirement, and every non-canonical Collection Run records the override in its summary.

- [ ] **Step 5: Implement fixed scheduler cadence**

```go
func NewScheduler(logger cron.Logger, jobs Jobs) *Scheduler {
	location, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil { panic(err) }
	c := cron.New(
		cron.WithLocation(location),
		cron.WithChain(cron.SkipIfStillRunning(logger)),
	)
	s := &Scheduler{cron: c, jobs: jobs}
	_, _ = c.AddFunc("0 2 * * *", s.runDailyHOSE)
	_, _ = c.AddFunc("0 3 * * 0", s.runWeeklyIssuerIR)
	_, _ = c.AddFunc("30 3 * * 0", s.runWeeklyReconcile)
	return s
}
```

Daily HOSE runs at 02:00 ICT; issuer IR runs Sunday 03:00 ICT; reconciliation runs Sunday 03:30 ICT.

- [ ] **Step 6: Verify commands and scheduling**

Run: `go test ./internal/cli ./internal/schedule ./internal/app -v`

Expected: PASS for command discovery, required flags, JSON output, canonical snapshot gate, timezone, and overlap prevention.

- [ ] **Step 7: Commit**

```bash
git add internal/app internal/cli internal/schedule
git commit -m "feat: expose collection operations"
```

---

### Task 14: Expand the verified Source registry to all VN30 Issuers

**Files:**
- Modify: `configs/sources.yaml`
- Modify: `internal/config/sources_test.go`
- Create: `internal/adapters/live_smoke_test.go`
- Create: `docs/research/source-verification-log.md`

**Interfaces:**
- Consumes: Source loader, adapter registry, and the first-party matrix in `docs/research/vietnam-financial-report-sources.md`.
- Produces: at least one enabled issuer IR seed for every ticker in the active development snapshot, plus the HOSE disclosure Source.

- [ ] **Step 1: Write the failing registry-completeness test**

```go
func TestVN30RegistryHasOneIRSourcePerTicker(t *testing.T) {
	sources := loadSources(t, "../../configs/sources.yaml")
	snapshot := loadUniverse(t, "../../configs/universe/vn30-development.yaml")
	counts := map[string]int{}
	for _, source := range sources {
		if source.OwnerKind == domain.SourceIssuerIR && source.Enabled {
			counts[source.Ticker]++
		}
	}
	for _, member := range snapshot.Members {
		if counts[member.Ticker] < 1 {
			t.Errorf("%s has no enabled IR source", member.Ticker)
		}
	}
	if len(counts) != 30 {
		t.Fatalf("got %d issuer tickers, want 30", len(counts))
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/config -run TestVN30RegistryHasOneIRSourcePerTicker -v`

Expected: FAIL because only five pilot Issuers are configured.

- [ ] **Step 3: Replace the pilot registry with the complete first-party registry**

```yaml
sources:
  - {id: hose-disclosures, owner_kind: exchange, name: HOSE issuer disclosures, seed_url: "https://www.hsx.vn/vi/quy-dinh-hose/cong-bo-thong-tin", adapter_kind: hose_disclosures, cadence: daily, allowed_artifact_hosts: [staticfile.hsx.vn]}
  - {id: ir-acb, ticker: ACB, owner_kind: issuer_ir, name: ACB Investor Relations, seed_url: "https://acb.com.vn/nha-dau-tu", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [acb.com.vn]}
  - {id: ir-bid, ticker: BID, owner_kind: issuer_ir, name: BIDV Financial Statements, seed_url: "https://bidv.com.vn/bidv/quan-he-nha-dau-tu/bao-cao-va-tai-lieu/baocaotaichinh/khac/name24", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [bidv.com.vn]}
  - {id: ir-bsr, ticker: BSR, owner_kind: issuer_ir, name: BSR Financial Statements, seed_url: "https://bsr.com.vn/bao-cao-tai-chinh", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [bsr.com.vn]}
  - {id: ir-ctg, ticker: CTG, owner_kind: issuer_ir, name: VietinBank Periodic Reports, seed_url: "https://investor.vietinbank.vn/vi/periodicreports.aspx", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [investor.vietinbank.vn, vietinbank.vn]}
  - {id: ir-fpt, ticker: FPT, owner_kind: issuer_ir, name: FPT Financial Reports, seed_url: "https://fpt.com/en/ir/report?tab=3", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [fpt.com]}
  - {id: ir-gas, ticker: GAS, owner_kind: issuer_ir, name: PV GAS Shareholder Relations, seed_url: "https://www.pvgas.com.vn/quan-he-co-%C4%91ong", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [www.pvgas.com.vn, pvgas.com.vn]}
  - {id: ir-gvr, ticker: GVR, owner_kind: issuer_ir, name: Vietnam Rubber Group Financial Statements, seed_url: "https://vrg.vn/en/investor-relations/financial-statements/", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [vrg.vn]}
  - {id: ir-hdb, ticker: HDB, owner_kind: issuer_ir, name: HDBank Financial Statements, seed_url: "https://hdbank.com.vn/vi/investor/thong-tin-nhadau-tu/bao-cao-tai-chinh", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [hdbank.com.vn]}
  - {id: ir-hpg, ticker: HPG, owner_kind: issuer_ir, name: Hoa Phat Financial Statements, seed_url: "https://www.hoaphat.com.vn/quan-he-co-dong/bao-cao-tai-chinh", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [www.hoaphat.com.vn, hoaphat.com.vn]}
  - {id: ir-lpb, ticker: LPB, owner_kind: issuer_ir, name: LPBank Reports, seed_url: "https://lpbank.com.vn/nha-dau-tu/bao-cao", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [lpbank.com.vn]}
  - {id: ir-mbb, ticker: MBB, owner_kind: issuer_ir, name: MBBank Investor Relations, seed_url: "https://www.mbbank.com.vn/Investor/nha-", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.mbbank.com.vn, mbbank.com.vn]}
  - {id: ir-msn, ticker: MSN, owner_kind: issuer_ir, name: Masan Investor Relations, seed_url: "https://www.masangroup.com/vi/investor-relations/", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [www.masangroup.com, masangroup.com]}
  - {id: ir-mwg, ticker: MWG, owner_kind: issuer_ir, name: Mobile World Reports, seed_url: "https://mwg.vn/bao-cao", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [mwg.vn, www.mwg.vn]}
  - {id: ir-plx, ticker: PLX, owner_kind: issuer_ir, name: Petrolimex Investor Reports, seed_url: "https://petrolimex.com.vn/bao-cao-nha-dau-tu.html", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [petrolimex.com.vn]}
  - {id: ir-sab, ticker: SAB, owner_kind: issuer_ir, name: Sabeco Financial Statements, seed_url: "https://www.sabeco.com.vn/co-dong/bao-cao-tai-chinh/luu-tru", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [www.sabeco.com.vn, sabeco.com.vn]}
  - {id: ir-shb, ticker: SHB, owner_kind: issuer_ir, name: SHB Financial Statements, seed_url: "https://www.shb.com.vn/category/nha-dau-tu/bao-cao-tai-chinh/", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.shb.com.vn, shb.com.vn]}
  - {id: ir-ssb, ticker: SSB, owner_kind: issuer_ir, name: SeABank Financial Statements, seed_url: "https://www.seabank.com.vn/nha-dau-tu/bao-cao-tai-chinh", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.seabank.com.vn, seabank.com.vn]}
  - {id: ir-ssi, ticker: SSI, owner_kind: issuer_ir, name: SSI Financial Reports, seed_url: "https://www.ssi.com.vn/en/investor-relation/financial-report", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.ssi.com.vn, ssi.com.vn]}
  - {id: ir-stb, ticker: STB, owner_kind: issuer_ir, name: Sacombank Investor Reports, seed_url: "https://www.sacombank.com.vn/trang-chu/nha-dau-tu/bao-cao.html", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [www.sacombank.com.vn, sacombank.com.vn]}
  - {id: ir-tcb, ticker: TCB, owner_kind: issuer_ir, name: Techcombank VAS Financial Statements, seed_url: "https://techcombank.com/en/investors/financial-information/financial-statements-vas", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [techcombank.com]}
  - {id: ir-tpb, ticker: TPB, owner_kind: issuer_ir, name: TPBank Financial Statements, seed_url: "https://tpb.vn/nha-dau-tu/bao-cao-tai-chinh", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [tpb.vn]}
  - {id: ir-vcb, ticker: VCB, owner_kind: issuer_ir, name: Vietcombank Investor Relations, seed_url: "https://vietcombank.com.vn/vi-VN/Nha-dau-tu", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [vietcombank.com.vn, www.vietcombank.com.vn]}
  - {id: ir-vhm, ticker: VHM, owner_kind: issuer_ir, name: Vinhomes Financial Statements, seed_url: "https://vinhomes.vn/en/bao-cao-tai-chinh", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [vinhomes.vn]}
  - {id: ir-vib, ticker: VIB, owner_kind: issuer_ir, name: VIB Disclosure Archive, seed_url: "https://www.vib.com.vn/vn/nha-dau-tu/cong-bo-thong-tin", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.vib.com.vn, vib.com.vn]}
  - {id: ir-vic, ticker: VIC, owner_kind: issuer_ir, name: Vingroup Financial Statements, seed_url: "https://vingroup.net/en/investor-relations/financial-statement", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [vingroup.net, www.vingroup.net]}
  - {id: ir-vjc-quarterly, ticker: VJC, owner_kind: issuer_ir, name: Vietjet Quarterly Financial Statements, seed_url: "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-quy", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [ir.vietjetair.com]}
  - {id: ir-vjc-audited, ticker: VJC, owner_kind: issuer_ir, name: Vietjet Audited Financial Statements, seed_url: "https://ir.vietjetair.com/Home/Menu/bao-cao-tai-chinh-kiem-toan", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [ir.vietjetair.com]}
  - {id: ir-vnm, ticker: VNM, owner_kind: issuer_ir, name: Vinamilk Financial Reports, seed_url: "https://www.vinamilk.com.vn/en/investor/reports/financial/", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.vinamilk.com.vn, vinamilk.com.vn]}
  - {id: ir-vpb, ticker: VPB, owner_kind: issuer_ir, name: VPBank Investor Relations, seed_url: "https://www.vpbank.com.vn/en/quan-he-nha-", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [www.vpbank.com.vn, vpbank.com.vn]}
  - {id: ir-vpl, ticker: VPL, owner_kind: issuer_ir, name: Vinpearl Financial Statements, seed_url: "https://vinpearl.com/en/bao-cao-tai-chinh", adapter_kind: browser_links, cadence: weekly, allowed_artifact_hosts: [vinpearl.com]}
  - {id: ir-vre, ticker: VRE, owner_kind: issuer_ir, name: Vincom Retail Financial Statements, seed_url: "https://ir.vincom.com.vn/en/financial-statements-presentations/", adapter_kind: html, cadence: weekly, allowed_artifact_hosts: [ir.vincom.com.vn]}
```

- [ ] **Step 4: Verify each Source without bypass behavior**

Run the opt-in smoke test one Source at a time:

```bash
LIVE_SOURCES=1 go test ./internal/adapters -run TestLiveVN30Seeds -count=1 -v
```

For each Source, append date, status, final URL, adapter kind, observed artifact hostname, and outcome to `docs/research/source-verification-log.md`. A 403/CAPTCHA result is a valid recorded blocked outcome and must retain browser or HOSE fallback; it is not a reason to add stealth behavior.

- [ ] **Step 5: Run deterministic registry tests**

Run: `go test ./internal/config ./internal/adapters/... -v`

Expected: PASS with 30 covered issuer tickers, one HOSE Source, HTTPS seeds, first-party host allowlists, and known adapters.

- [ ] **Step 6: Commit**

```bash
git add configs/sources.yaml internal/config internal/adapters docs/research/source-verification-log.md
git commit -m "feat: register VN30 report sources"
```

---

### Task 15: Prove full-stack idempotency and write the operator runbook

**Files:**
- Create: `internal/integration/archive_test.go`
- Create: `internal/integration/fakesource_test.go`
- Create: `internal/testutil/clamav.go`
- Create: `docs/operations/collector.md`
- Modify: `internal/app/app.go`
- Modify: `Makefile`
- Modify: `compose.yaml`
- Modify: `.gitignore`

**Interfaces:**
- Consumes: every production component from Tasks 1-14.
- Produces: one reproducible full-stack acceptance test and documented bootstrap/backfill/incremental/recovery workflow.

- [ ] **Step 1: Write the failing end-to-end acceptance test**

```go
func TestArchiveEndToEndIsIdempotentAndAuditable(t *testing.T) {
	ctx := context.Background()
	env := startArchiveEnvironment(t)
	source := env.StartFirstPartyFixtureServer(t, []FixturePublication{
		{Title: "BCTC hop nhat Quy 1 nam 2025", Path: "/hpg-q1-2025-vi.pdf", Bytes: []byte("%PDF-1.7 q1 vi")},
		{Title: "BCTC hop nhat Quy 1 nam 2025 English", Path: "/hpg-q1-2025-en.pdf", Bytes: []byte("%PDF-1.7 q1 en")},
		{Title: "Dinh chinh BCTC hop nhat Quy 1 nam 2025", Path: "/hpg-q1-2025-correction.pdf", Bytes: []byte("%PDF-1.7 q1 corrected")},
	})
	first := env.RunCollection(t, source)
	second := env.RunCollection(t, source)
	if first.Verified != 3 {
		t.Fatalf("first run: %+v", first)
	}
	if second.NewObjects != 0 || second.NewPublications != 0 {
		t.Fatalf("second run not idempotent: %+v", second)
	}
	assertDatabaseCounts(t, env.DB, map[string]int{
		"financial_reports": 1,
		"report_revisions": 2,
		"stored_objects": 3,
		"documents": 3,
		"publications": 3,
	})
	assertRevisionChain(t, env.DB, "correction", "original")
	assertAllObjectsExist(t, env.MinIO, env.DB)
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test ./internal/integration -run TestArchiveEndToEndIsIdempotentAndAuditable -v`

Expected: FAIL until application assembly and test containers are wired end to end.

- [ ] **Step 3: Complete application assembly and health gates**

`app.Build` must wait for PostgreSQL, run migrations, create MinIO buckets, verify ClamAV `PING/PONG`, verify Chromium is launchable when browser Sources are enabled, load Source configuration, and register every adapter. Startup fails with one actionable dependency error rather than accepting a partially functional archive.

- [ ] **Step 4: Add acceptance cases**

Extend `archive_test.go` with exact assertions for:

- Same bytes from HOSE and issuer IR produce one Stored Object and two Publications.
- English-only report creates `missing_vietnamese_document`.
- Invalid HTML payload creates no Document and opens a Review Case.
- Access-blocked adapter opens one Source Review Case.
- Interrupted post-upload metadata transaction is repaired by `collector reconcile`.
- Saved backfill cursor resumes at the next unfinished Source/Issuer window.
- A non-canonical Universe Snapshot blocks production collection.
- A Q4 report and audited annual report remain separate Financial Reports.

- [ ] **Step 5: Write the operator runbook**

`docs/operations/collector.md` must contain these verified command sequences:

```bash
cp .env.example .env
docker compose up -d postgres minio clamav
go run ./cmd/collector universe sync --file configs/universe/vn30-development.yaml --allow-noncanonical
go run ./cmd/collector status
go run ./cmd/collector collect issuer --ticker HPG --from 2021-01-01 --allow-noncanonical
go run ./cmd/collector reconcile
go run ./cmd/collector review list
```

Production instructions replace the development snapshot with a canonical HOSE evidence file and omit `--allow-noncanonical`. Document backup paths for PostgreSQL and MinIO, how to stop the scheduler, how to inspect a Review Case, and how to retry a failed Collection Run. Add a pre-production checklist that rechecks robots policies and site terms, identifies blocked Sources, and requires an explicit decision on HOSE/HNX licensed data products before commercial or high-volume use.

- [ ] **Step 6: Run complete verification**

```bash
go fmt ./...
go vet ./...
go test ./...
go test -race ./...
docker compose config
docker compose up -d --wait
go run ./cmd/collector status --json
```

Expected: formatting has no diff, vet is clean, all deterministic tests PASS, race tests PASS, containers become healthy, and status returns valid JSON with Source freshness, counts, Coverage Gaps, and Review Cases.

- [ ] **Step 7: Commit**

```bash
git add internal/integration internal/testutil internal/app docs/operations Makefile compose.yaml .gitignore
git commit -m "test: verify VN30 archive pipeline"
```

---

## Final Acceptance Checklist

- [ ] Active production snapshot is canonical, dated, archived, and has exactly 30 unique Issuers.
- [ ] Five completed fiscal years plus current-year quarters are represented in coverage expectations.
- [ ] Every expected slot is verified or has an explicit Coverage Gap/Review Case.
- [ ] Vietnamese Documents are required and English/bilingual alternatives remain linked.
- [ ] Corrections preserve Report Revision history.
- [ ] Every verified object is clean, content-addressed, immutable, and provenance-linked.
- [ ] Repeated backfill and incremental runs are idempotent.
- [ ] HOSE runs daily at 02:00 ICT and issuer IR runs weekly Sunday at 03:00 ICT.
- [ ] No test or production adapter disables TLS or bypasses access controls.
- [ ] `go test -race ./...` passes without live web access.
