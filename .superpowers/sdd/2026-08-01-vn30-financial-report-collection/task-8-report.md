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
