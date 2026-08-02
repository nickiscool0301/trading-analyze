# Task 12 Report

## Files and Scope

- `internal/coverage/expectation.go`: fiscal expectation generation and validation.
- `internal/coverage/reconciler.go`: evidence evaluation, review precedence, summaries, and repository port.
- `internal/coverage/reconciler_test.go`: in-memory strict-TDD coverage tests and race-focused cases.
- `internal/store/postgres/repository.go`: canonical snapshot/evidence queries and transactional gap application.
- `internal/store/postgres/coverage_integration_test.go`: Docker-gated PostgreSQL integration coverage.

Scope includes calendar and non-calendar fiscal years, leap/month-end validity, completed-year/current-quarter rules, language and scan verification, revision precedence, review-linked gap reasons, NotApplicable preservation, canonical snapshot membership, idempotent gap transitions, and summary reporting.

## TDD Evidence

RED:

```text
go test ./internal/coverage -run TestBuildExpectationsCalendarYearHasOnlyFullyEndedCurrentQuarters -count=1
FAIL
undefined: BuildExpectations
undefined: ErrInvalidIssuerCalendar
undefined: ErrInvalidCompletedYears
undefined: memoryRepository
undefined: New
undefined: Expectation
```

GREEN:

```text
go test ./internal/coverage -count=1
ok   trading-analyze/internal/coverage

go test -race ./internal/coverage -count=1
ok   trading-analyze/internal/coverage
```

## Verification

```text
go test ./...
PASS: all packages passed

go test -race ./...
PASS: all packages passed

go vet ./...
PASS: no diagnostics

git diff --check
PASS: no whitespace errors
```

The Docker-gated integration test was run exactly as follows:

```text
go test -v ./internal/store/postgres -run TestCoverageRepositoryLoadsEvidenceAndAppliesTransitions -count=1
--- SKIP: TestCoverageRepositoryLoadsEvidenceAndAppliesTransitions
PostgreSQL Testcontainers prerequisite unavailable: failed to connect to the Docker API at unix:///Users/nick/.docker/run/docker.sock
```

The skip is from the repository's existing Docker prerequisite handling; no Docker-backed integration result is claimed.

## Transaction and Design Decisions

- `coverage.Repository` separates read-side snapshot/evidence loading from `ApplyCoverage` so the production transition boundary is testable in memory.
- PostgreSQL applies all exact expectation transitions in one transaction. Context cancellation or SQL errors return before commit, preventing partial gap transitions.
- Gap identity uses issuer, fiscal-period end, period kind, scope, and assurance; PostgreSQL uniqueness prevents duplicates.
- A resolved `not_applicable` gap is an explicit human state and is preserved during automatic reconciliation.
- Verification requires a clean stored object, Vietnamese or bilingual document language, exact report/revision/document links, and first-party publication evidence.
- Revisions are ordered deterministically by publication time and ID; superseded revisions are excluded, allowing corrections/replacements to become the preferred valid revision.
- Review reasons use deterministic precedence: blocked source, invalid document, ambiguous classification/revision conflict.
- Snapshot loading requires the requested ID to be canonical and effective for `asOf`; membership is loaded from that snapshot.
- Expectations are sorted deterministically, with annual and Q4 remaining distinct through period kind and assurance.

## Concerns

- Docker-backed PostgreSQL integration could not execute in this environment because the Docker daemon was unavailable; the test is present and skips only that prerequisite failure.
- The repository currently stores the fixed report type as `financial_statement`; coverage expectations intentionally target that v1 scope.
- No additional product or root report was created.

## Commit

`492d0d2` (`492d0d283d9474b7d539a16f3d585d4603609555`) - `feat: reconcile report coverage gaps`

## Review Changes

The review hardening is in commit `757989e` (`757989e97589b7926a942c155283fc0009719bdd`) - `fix: harden task 12 reconciliation`.

- `asOf` is normalized once to a UTC business date before expectation generation and repository reconciliation. PostgreSQL receives `YYYY-MM-DD` text for date comparisons without a timestamptz cast. A timezone-boundary test covers the policy.
- Calendar validation rejects impossible month/day pairs such as February 31 and April 31. February 29 is accepted as a leap-compatible configuration and clamps in non-leap target years.
- PostgreSQL loads every revision, including revisions without documents, selects the latest active non-superseded revision deterministically, and evaluates all documents/publications grouped on that revision. An incomplete correction/replacement prevents fallback to an older revision.
- Evidence accepts any clean Vietnamese/bilingual document with valid first-party publication evidence on the selected revision. Issuer-IR publications require matching `sources.issuer_id`; exchange, regulator, and depository sources remain allowed. Cross-issuer issuer-IR evidence is rejected.
- Review reasons require an exact Coverage Gap link, or a candidate plus strict expectation identity details. Source/issuer-only reviews no longer blanket all slots and remain untouched as source-level reviews.
- The repository port now exposes one transactional reconciliation callback. PostgreSQL holds a transaction-scoped advisory lock for snapshot/date across load, planning, and gap application. The in-memory fake serializes the same boundary; concurrent reconciliation is covered under the race detector.

## Review Verification

```text
go test ./...
PASS: all packages passed

go test -race ./...
PASS: all packages passed

go vet ./...
PASS: no diagnostics

git diff --check
PASS: no whitespace errors
```

The Docker integration test was rerun:

```text
go test -v ./internal/store/postgres -run TestCoverageRepositoryLoadsEvidenceAndAppliesTransitions -count=1
--- SKIP: TestCoverageRepositoryLoadsEvidenceAndAppliesTransitions
PostgreSQL Testcontainers prerequisite unavailable: failed to connect to the Docker API at unix:///Users/nick/.docker/run/docker.sock
```

No Docker-backed integration result is claimed because the daemon was unavailable.

## Remaining Review Changes

Task12 review hardening is in commit `f7ab50e` (`f7ab50e459ada432d79dcbe1225e57821062b3d2`) - `fix: serialize task 12 evidence reconciliation`.

- Removed the exported PostgreSQL `ApplyCoverage` mutation bypass. Production coverage mutation now goes through `ReconcileCoverage`'s locked transactional boundary.
- `PersistCandidate` and `ReconcileCoverage` acquire the same transaction-scoped global advisory lock before evidence writes or reconciliation load/plan/apply. A global v1 lock serializes all evidence work and trades throughput for stale-read safety; it can be narrowed to report/snapshot keys later. Both paths use one lock and have no lock-order inversion; rollback/cancellation releases the xact-scoped lock.
- Candidate-linked reviews now require the loaded candidate to belong to the target issuer and require strict exact expectation details. Cross-issuer candidates cannot explain a target expectation.
- Verification now requires `Document.ObjectSHA256 == StoredObject.SHA256` in the in-memory/domain evaluation path, in addition to clean scan, language, revision, and publication checks.

## ClamAV Review

The reported intermittent test was reproducible before the fix:

```text
go test ./internal/validate -run '^TestClamAVWatcherDoesNotCloseReaderAfterNormalReturn$' -count=100
FAIL: stress test observed no normal returns
```

Root cause was a race between normal `Scan` cleanup and the cancellation watcher. The watcher could close the connection/reader after normal completion had begun. Commit `b39f5b3` (`b39f5b36f669cbd844338a2398e2b167525e15d5`) - `fix: synchronize clamav scan cleanup` adds a synchronized completion gate; the assertion remains unchanged.

After the fix:

```text
go test ./internal/validate -run '^TestClamAVWatcherDoesNotCloseReaderAfterNormalReturn$' -count=100
PASS

go test -race ./internal/validate -run '^TestClamAVWatcherDoesNotCloseReaderAfterNormalReturn$' -count=100
PASS
```

## Final Review Verification

```text
go test ./...
PASS: all packages passed

go test -race ./...
PASS: all packages passed

go vet ./...
PASS: no diagnostics

git diff --check
PASS: no whitespace errors
```

The Docker integration test remains skipped only because the Docker daemon is unavailable, as recorded above.

## Interrupted Locking Patch Completion

The interrupted patch was completed from `f7ab50e` without resetting the worktree.

- Every public repository mutation that can change first-party or snapshot coverage evidence/state now begins a transaction, acquires `trading-analyze:financial-report-evidence` with `pg_advisory_xact_lock`, calls a private transaction helper, and commits.
- `PersistCandidate` and `ReconcileCoverage` retain one transaction and reuse private helpers; no nested transaction is introduced.
- `PersistCandidate` preserves its prior `DO NOTHING` behavior for existing stored objects and publications through batch-specific private helpers, while public upsert/create methods retain their existing update behavior.
- Collection run transitions remain outside the evidence lock because they do not mutate snapshot immutability or coverage evidence.
- `TestEvidenceMutationsWaitForSharedAdvisoryLock` behaviorally exercises the shared lock boundary for the evidence mutation set. It skips only when Docker is unavailable.

## Completion Verification

```text
go test ./...
PASS

go test -race ./...
PASS

go vet ./...
PASS

git diff --check
PASS
```

The focused PostgreSQL lock and coverage integration tests were run; both skipped because the Docker API socket was unavailable. No Docker-backed result is claimed.
