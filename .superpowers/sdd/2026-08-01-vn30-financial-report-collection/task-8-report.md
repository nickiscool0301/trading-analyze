# Task 8 Report

## Scope

- Added `internal/collect` ports, explicit adapter registry, and candidate-to-Publication orchestration.
- Added idempotent verified-object/document/publication handling with summary counters.
- Derived fiscal period end, scope, assurance, language, and revision metadata from classifier results.
- Preserved response-body closure and separated reviewable outcomes from context, database, and object-store failures.
- Quarantined only safe validation rejections; infected and scanner-error payloads are not retained.
- Adapted PostgreSQL `StartRun` and `FinishRun` to the Task 8 signatures while retaining private persistence helpers.

## TDD Coverage

- Same bytes produce one stored object/document and multiple Publications.
- Repeated Publications are not duplicated.
- Alternate language, fiscal quarter, correction, and supersession metadata.
- Ambiguous classification, access denial, source drift, invalid content, and revision conflicts.
- Safe quarantine, infected non-retention, adapter/discovery failure, interrupted runs, and joined `FinishRun` errors.

## Verification

- `go test -race ./internal/collect ./internal/store/postgres -v`: pass; PostgreSQL container tests skipped because Docker is unavailable.
- `CGO_ENABLED=0 go test -mod=readonly ./...`: pass; same recognized Docker-only skips.
- `git diff --check`: pass.

## Review Changes

- `collect.ObjectStore` now matches production quarantine semantics with full `validate.Rejected` metadata. Verified-object ownership is not inferred from non-atomic object-store preflight checks.
- `Service` no longer uses process-local persistence maps. `Repository.PersistCandidate` returns creation outcomes from the PostgreSQL transaction.
- Candidate report, revision relationship validation, stored-object metadata, Document, and Publication commit atomically after immutable object upload. Verified content is never deleted after DB failure or ambiguous ownership; immutable orphans remain available for reconciliation.
- Panic finalization records a failure, joins ordinary finalizer errors on non-panic paths, and re-panics the original value.

## Additional Evidence

- `TestRunUsesRepositoryStateAcrossServiceInstances` verifies counters using a fresh Service sharing repository state.
- `TestRunFinalizesPanicAndRepanicsOriginalValue` verifies FinishRun receives a panic failure and the original panic is preserved.
- `TestPersistCandidateRejectsCrossReportSupersessionAtomically` verifies PostgreSQL rollback of stored object, Document, and Publication metadata; skipped only when Docker is unavailable.
- Missing superseded revisions return a typed revision conflict and are reviewed without stopping later candidates.
