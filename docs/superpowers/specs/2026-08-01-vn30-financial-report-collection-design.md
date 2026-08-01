# VN30 Financial Report Collection Design

**Status:** Approved design

**Date:** 2026-08-01

## Purpose

Build a trustworthy archive of first-party financial reports for companies in the VN30 index. This archive is the source-data foundation for later extraction and LLM-assisted financial analysis. V1 collects and verifies source documents; it does not interpret financial performance or recommend whether to buy a stock.

The source investigation and first-party URL matrix are in [Primary sources for a Vietnam listed-company financial-report pipeline](../../research/vietnam-financial-report-sources.md). Canonical terminology is in [`CONTEXT.md`](../../../CONTEXT.md).

## Scope

### Company universe

V1 uses VN30 rather than an informal definition of "top Vietnamese companies." VN30 is a dated, rule-based HOSE index based on eligibility, free-float-adjusted market capitalization, and liquidity. It covers HOSE and must not be described as the 30 largest legal entities in Vietnam.

The system versions each VN30 Universe Snapshot with:

- The announcement source and retrieval evidence
- `announced_at`
- `effective_from`
- `effective_to`
- The Issuers included during that interval

The working research snapshot contains:

`ACB, BID, BSR, CTG, FPT, GAS, GVR, HDB, HPG, LPB, MBB, MSN, MWG, PLX, SAB, SHB, SSB, SSI, STB, TCB, TPB, VCB, VHM, VIB, VIC, VJC, VNM, VPB, VPL, VRE`.

This list seeds development only. Production collection must resolve the latest dated HOSE constituent publication before treating a snapshot as canonical, particularly around January and July review windows.

### Document coverage

For each in-scope Issuer, collect:

- Audited annual financial reports for the five most recently completed fiscal years
- All available quarterly financial reports within those fiscal years
- Current-year quarterly reports published after that completed-year window
- Consolidated and separate reports when both are officially published
- Vietnamese Documents as the required original-language rendition
- English Documents as linked alternate renditions when available
- Corrected, supplemented, and replacement Report Revisions without deleting earlier revisions

A Q4 report does not substitute for an audited annual report. Non-calendar fiscal years use the Issuer's actual fiscal-period end rather than calendar-year assumptions.

### First-party-only source policy

Use sources in this order:

1. HOSE dated index and issuer-disclosure records as canonical regulatory evidence
2. Issuer investor-relations sites for historical recovery, language variants, and cross-validation
3. SSC disclosures as secondary regulatory evidence when needed
4. VSDC for issuer identity, security identifiers, and corporate-action context, not as the primary report archive

Do not ingest reports from CafeF, Vietstock, broker portals, news sites, or other aggregators. A future licensed exchange feed may replace a public-page adapter without changing the rest of the system.

### Outside v1

- PDF text extraction, OCR, and table extraction
- Normalized financial facts or ratios
- Embeddings, retrieval-augmented generation, or chat
- Valuation models
- Buy, hold, or sell recommendations
- Public API or web dashboard
- VN100, HNX30, UPCoM, or all-market coverage

These require separate designs after the archive is trustworthy.

## Architecture

V1 is a local-first Docker Compose system consisting of:

- A Go collector process that exposes CLI commands and can run scheduled jobs
- PostgreSQL for identities, report metadata, provenance, job state, and coverage status
- MinIO for immutable original Document bytes
- ClamAV for malware scanning before a downloaded payload can become a verified Document
- Headless Chromium, controlled through an isolated browser adapter, for permitted dynamic pages that cannot be discovered through normal HTTP

The collector uses a hybrid adapter architecture. Standard HTTP adapters are the default. Browser automation is a low-concurrency fallback for dynamic or stateful pages and is never used to bypass CAPTCHAs, access challenges, or explicit denial.

### Component boundaries

#### Source registry

Stores Source configuration without embedding site-specific behavior in orchestration code. Each Source identifies its owner, source kind, stable seed URL, adapter kind, permitted cadence, and current status.

#### Source adapters

Each adapter owns pagination, cookies, private SPA endpoints, HTML parsing, browser interaction, and source-specific candidate extraction. All adapters expose one contract to the orchestrator:

```go
type SourceAdapter interface {
	Discover(ctx context.Context, source Source, issuer Issuer, window DateWindow) ([]Candidate, error)
	Fetch(ctx context.Context, candidate Candidate) (FetchedDocument, error)
}
```

Initial adapter families are:

- HOSE VN30 membership
- HOSE issuer disclosures
- Generic static issuer IR pages
- Source-specific dynamic issuer IR pages
- Browser-backed discovery for permitted pages that reject or cannot serve normal HTTP discovery

SSC's stateful Oracle ADF workflow remains an isolated adapter and is added only after the primary HOSE and issuer paths work.

#### Collection orchestrator

Runs incremental and backfill jobs, controls per-host concurrency and rate limits, resumes saved cursors, invokes adapters, and coordinates normalization, validation, storage, and reconciliation. It depends only on adapter, repository, object-store, clock, and job-state interfaces.

#### Report classifier

Normalizes publisher titles while preserving the original Vietnamese title. It identifies:

- Report type: financial statement versus other document classes
- Period: quarter, interim, or annual
- Fiscal-period end
- Scope: consolidated, separate, or combined
- Assurance: audited, reviewed, unaudited, or unknown
- Language: Vietnamese, English, bilingual, or unknown
- Revision signals: correction, supplement, or replacement

Ambiguous classifications create Review Cases. They do not silently become verified Financial Reports.

#### Document validator

Fetches with GET rather than relying on HEAD, enforces response and size limits, checks MIME type and magic bytes, scans payloads with ClamAV, calculates SHA-256, and rejects HTML error pages disguised as PDFs. A payload cannot become a verified Document until every validation and malware check passes.

#### Metadata repository

Persists domain records and enforces semantic uniqueness, revision relationships, publication provenance, job cursors, and coverage states in PostgreSQL.

#### Object store

Stores verified original bytes under content-addressed MinIO keys. A separate quarantine bucket holds invalid or unsafe payloads when retention is safe and useful for diagnosis. A Document is immutable after verification. Matching SHA-256 values reuse one stored object while retaining every Publication record.

#### Coverage reconciler

Builds expected report slots for each Issuer and period, links verified Financial Reports, and records unresolved Coverage Gaps. It never treats "not discovered" as proof that an Issuer did not publish or file a report.

#### Review workflow

V1 uses CLI status and retry commands rather than a web UI. Review Cases cover blocked sources, invalid payloads, ambiguous classification, conflicting source metadata, different bytes for apparently equivalent reports, and unresolved Coverage Gaps.

## Domain Model

### VN30 Universe Snapshot

A dated set of Issuers included in VN30 for a specific effective period. Membership is historical data, not a mutable boolean on an Issuer.

### Issuer

A legal entity with an immutable internal identifier. Ticker, venue, legal name, and ISIN are time-varying identities attached to the Issuer; ticker alone is never a permanent key.

### Financial Report

One logical financial report identified by:

- Issuer
- Fiscal-period end
- Period kind
- Report type
- Scope
- Assurance level

Language and file location do not define a separate Financial Report.

### Report Revision

A published state of a Financial Report. A correction, supplement, or replacement creates another Report Revision linked through `supersedes_revision_id`. Earlier revisions remain queryable.

### Document

A Vietnamese, English, or bilingual PDF or ZIP carrying one Report Revision. A Document has content metadata such as SHA-256, MIME type, byte length, language, and immutable object key.

### Publication

Evidence that a Source published a Document. It records the stable landing page, artifact URL, final redirect URL, publisher timestamp, retrieval timestamp, original title, original category, and relevant response metadata.

If HOSE and an Issuer IR page serve identical bytes, one Document has two Publications. If they serve different bytes, the records remain separate until classified as alternate Documents or separate Report Revisions.

### Collection Run

One adapter execution over a Source, Issuer, and date window. It records cursor state, page fingerprint, outcome, counts, and retry classification.

### Coverage Gap

An expected Financial Report that has not been discovered or verified. Its state distinguishes not found, ambiguous, blocked source, invalid Document, and manually confirmed not applicable.

### Review Case

An operational item requiring human judgment or source-owner action. Resolution records the decision and links back to the affected Source, Publication candidate, Financial Report, Document, or Coverage Gap.

## Collection Flow

1. Resolve and archive the dated VN30 Universe Snapshot.
2. Select in-scope Issuers from the snapshot effective during the requested window.
3. Run HOSE disclosure discovery by ticker and date window.
4. Run issuer IR discovery from stable report-category seed pages.
5. Normalize titles and classify candidates without discarding original source metadata.
6. Match candidates to a semantic Financial Report identity or create a Review Case when ambiguous.
7. Fetch each new candidate under its Source rate policy.
8. Validate status, content type, magic bytes, byte length, and safety.
9. Calculate SHA-256 and store new immutable bytes in MinIO.
10. Persist or reuse the Document, then create its Publication evidence and Report Revision relationship in one metadata transaction.
11. Reconcile duplicate Publications, alternate-language Documents, corrections, and expected report slots.
12. Emit a Collection Run summary and create Coverage Gaps or Review Cases for unresolved work.

The flow is idempotent. Re-running the same Source, Issuer, and date window creates no duplicate semantic records or object bytes.

## Scheduling

### Incremental collection

- Check HOSE disclosures daily using a lightweight page/API fingerprint before fetching Documents.
- Check the 30 issuer IR seed pages weekly.
- Permit a later configuration change to increase IR checks during quarterly and audited-annual publication seasons.
- Download only new or changed content.

### Historical backfill

An explicit command backfills the five most recently completed fiscal years plus current-year-to-date quarterly reports. Backfill proceeds newest to oldest, saves progress per Source and Issuer, and can resume after interruption.

The crawler exhausts stable pagination or year filters within the requested window rather than stopping after an arbitrary page count.

## Failure Handling and Safety

### Transient failures

Timeouts, connection resets, HTTP 429 responses, and temporary 5xx responses use bounded exponential backoff with jitter. The collector honors `Retry-After`, preserves the current cursor, and stops after a configured attempt budget.

### Changed or removed resources

HTTP 404 or 410 responses trigger rediscovery from the stable Source seed. Repeated failure creates a Review Case rather than retrying forever.

### Access controls

HTTP 403, CAPTCHA, bot challenges, and explicit access denial stop that adapter path. The collector uses an exchange copy, another permitted first-party Source, or human follow-up. It does not bypass controls.

### TLS failures

TLS verification fails closed. The system may use an officially equivalent hostname, such as the central HNX route found during research, but never disables certificate verification.

### Invalid or unsafe content

HTML masquerading as PDF, corrupt archives, oversized payloads, and payloads rejected by ClamAV do not create verified Documents. Evidence and hashes are retained in quarantine metadata when safe to do so, and a Review Case is created.

### Ambiguous metadata

The system retains the candidate and original title but does not guess fiscal period, scope, assurance, language, or revision relationship. Human resolution is explicit and auditable.

### Persistence failures

The collector validates and hashes a temporary download, uploads immutable bytes, and then commits metadata. A reconciliation job identifies and removes or adopts unreferenced objects created by interrupted transactions. Existing verified objects and metadata are never overwritten during retry.

## Crawl Policy

- Maximum concurrency of one request per host
- Default maximum of one request per second per host
- Descriptive user agent with project and contact information
- Conditional requests and page fingerprints where supported
- Bounded response sizes and request timeouts
- Respect robots instructions and recheck site terms before production backfill
- No CAPTCHA bypass, credential abuse, TLS bypass, or stealth automation

Public web pages are not assumed to grant bulk-data rights. Before production-scale or commercial use, evaluate HOSE/HNX licensed information products and obtain legal review of applicable terms.

## CLI Surface

V1 exposes commands equivalent to:

```text
collector universe sync
collector collect incremental
collector collect backfill --years 5
collector collect issuer --ticker HPG --from 2021-01-01
collector status
collector review list
collector review resolve
collector retry
collector reconcile
```

Command names and responsibilities above are normative for v1. Additional filtering flags do not merge these command responsibilities. Scheduled Docker jobs invoke the same application services as manual commands.

## Observability

Use structured logs with Collection Run, Source, Issuer, and candidate identifiers. Expose at least:

- Last successful discovery per Source
- Documents discovered, fetched, verified, deduplicated, rejected, and quarantined
- Retry counts and terminal failure classes
- Source page fingerprint changes
- Coverage Gaps by Issuer, period, and reason
- Open Review Cases and age
- MinIO/PostgreSQL reconciliation counts

No monitoring dashboard is required in v1; CLI summaries and machine-readable logs are sufficient.

## Testing Strategy

### Unit tests

Use table-driven tests for Vietnamese title classification, fiscal-period parsing, semantic Financial Report identity, Report Revision rules, language relationships, SHA-256 deduplication, payload validation, retry classification, and coverage-state transitions.

### Adapter contract tests

Store sanitized first-party HTML/API fixtures for every adapter. Verify candidate extraction, pagination, original metadata preservation, date-window filtering, stable landing-page provenance, and behavior when known page shapes change. Ordinary CI does not depend on live external sites.

### Integration tests

Use disposable PostgreSQL and MinIO services to test:

- End-to-end candidate-to-Document persistence
- Identical bytes published by multiple Sources
- Different-language Documents for one Report Revision
- Corrected Report Revisions without overwriting history
- Transaction interruption and object reconciliation
- Cursor resume after process interruption
- Idempotent repeated backfill and incremental runs

### Live smoke tests

Run opt-in, low-frequency checks against stable first-party seed pages. A live failure reports Source drift and creates a Review Case; it does not make ordinary CI nondeterministic.

## Rollout Milestones

### Milestone 1: Core collector

Deliver the domain model, database migrations, MinIO object storage, CLI, HTTP collection contract, validation, and a synthetic end-to-end integration test.

### Milestone 2: Five-Issuer pilot

Implement HOSE universe and disclosure discovery plus enough static and browser-capable IR adapters to collect the latest reports for:

- `ACB`: banking and a dynamic investor hub
- `BSR`: Liferay document-library URLs
- `FPT`: dynamic content and HTTP 403 fallback behavior
- `HPG`: conventional static report archive
- `VIC`: dynamic/blocked investor site with exchange fallback

### Milestone 3: Pilot backfill

Backfill the full v1 window for the five pilot Issuers. Every expected slot must become verified, an explicit Coverage Gap, or a Review Case before scaling.

### Milestone 4: VN30 rollout

Configure and validate Source adapters for every Issuer in the dated VN30 Universe Snapshot, then execute the v1 backfill window across all 30.

### Milestone 5: Unattended incremental collection

Enable daily HOSE and weekly issuer scheduling, source-freshness reporting, bounded retries, Review Case handling, and object/metadata reconciliation.

## V1 Completion Criteria

V1 is complete when:

- VN30 membership is tied to archived first-party evidence and effective dates.
- Every in-scope Issuer is represented by stable identity rather than ticker alone.
- Five completed fiscal years of audited annual and quarterly Financial Reports, plus current-year quarterly reports, have been sought for every in-scope Issuer.
- Consolidated and separate reports are retained when both exist.
- Vietnamese Documents are required; English Documents are linked when available.
- Every expected report slot is either verified or represented by an explicit Coverage Gap or Review Case.
- Every verified Document has valid bytes, SHA-256, immutable object storage, Source landing page, artifact URL, and retrieval timestamp.
- Corrected and replacement Report Revisions preserve superseded history.
- Repeated backfill and incremental runs create no duplicate semantic records or object bytes.
- No adapter bypasses access controls or TLS verification.
- The five-Issuer pilot and full VN30 integration checks pass.

## Risks and Mitigations

### HOSE private frontend APIs change

Keep them behind adapters, archive dated official files, test against fixtures, fingerprint live responses, and make Source drift visible.

### Issuer sites block scripted clients

Prefer exchange copies, use permitted browser discovery at low concurrency, and open Review Cases rather than evading controls.

### Historical archives are incomplete

Cross-check HOSE and issuer Sources, preserve observed coverage intervals, and report Coverage Gaps instead of claiming absence.

### Report classification is ambiguous

Preserve Vietnamese titles, use explicit canonical fields, and require human review for uncertain period, scope, assurance, language, or revision relationships.

### Public crawling is unsuitable for production scale

Keep adapter boundaries compatible with licensed feeds and evaluate official HOSE/HNX data products before commercial or high-volume operation.

### The current working VN30 list lacks the latest canonical HOSE basket document

Treat the research list as a development seed only. Milestone 2 begins by locating, archiving, and validating the latest effective HOSE VN30 constituent publication.
