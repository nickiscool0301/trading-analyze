# Task 15 Report

## Status

Implementation complete for the deterministic path. Full-stack acceptance is not claimed because Docker was unavailable in this environment.

## Changes

- Added `validate.ClamAV.Ping` and `internal/testutil` fake ClamAV support for `PING/PONG` and deterministic clean, infected, and scanner-error `INSTREAM` responses.
- Added injectable `app.BuildWithDependencies` health gates for PostgreSQL, MinIO, ClamAV, Chromium when browser-backed Sources are configured, source loading, and adapter registration. Startup cleanup closes prior resources and errors are dependency-specific.
- Added configurable source path and unique verified/quarantine bucket names.
- Added deterministic automatic correction supersession to the latest original revision within the same Financial Report; explicit supersession remains validated against cross-report and missing-revision errors.
- Added a real PostgreSQL/MinIO/Testcontainers acceptance harness with fixture HTTP Sources, unique buckets, closed HTTP bodies, idempotency, cross-Source object deduplication, language/revision/report linkage, correction-chain, and immutable object existence assertions.
- Added Compose healthchecks, named data volumes, development-only credential defaults, reproducible Make targets, and the operator runbook.

## Verification Evidence

Commands run from the worktree:

```text
go fmt ./...                         PASS
go vet ./...                         PASS
go test ./...                        PASS
go test -race ./...                  PASS
docker compose config                PASS
```

The focused RED/GREEN cycle first failed because `ClamAV.Ping` and `needsBrowser` were absent, then passed after the minimal implementation. The deterministic fake ClamAV test passed all clean/infected/error modes.

The acceptance command compiled and reached Testcontainers setup:

```text
go test ./internal/integration -run TestArchiveEndToEndIsIdempotentAndAuditable -count=1 -v
SKIP: PostgreSQL Testcontainers prerequisite unavailable:
docker info failed: exit status 1: failed to connect to the Docker API at
unix:///Users/nick/.docker/run/docker.sock; check if the path is correct and if
the daemon is running: dial unix /Users/nick/.docker/run/docker.sock: connect:
no such file or directory
```

The required Compose startup attempt produced:

```text
docker compose up -d --wait
unable to get image 'minio/minio:RELEASE.2025-04-22T22-12-26Z':
Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock.
Is the docker daemon running?
```

No project containers were started, so no teardown or volume removal was performed.

CLI help verified the current flags for `universe sync`, `collect issuer`, `reconcile`, `review list`, and `retry`. With `.env.example` loaded, `go run ./cmd/collector status --json` reached the PostgreSQL health gate and failed with connection refused on localhost:5432 because Compose was unavailable. An initial status attempt without `.env` also correctly failed configuration validation.

## Residual Risks

- The real PostgreSQL + MinIO + fixture HTTP acceptance assertions were not executed because Docker was unavailable; rerun the acceptance and `go run ./cmd/collector status --json` after starting Docker.
- Chromium launch was not exercised in this environment; the probe is injectable and uses incognito, disabled extensions/sync, denied-download renderer flags without disabling TLS or access controls.
- Compose healthcheck command availability inside the pinned MinIO/ClamAV images should be confirmed once containers can start.

## Review Follow-up

- Added root and embedded migrations for `sources.ticker_hint` and revision identity indexes.
- `app.BuildWithDependencies` now synchronizes configured Sources transactionally, retains ticker hints before universe sync, disables removed configured Sources, registers every configured adapter, and resolves issuer Sources against active as-of ticker identifiers during collection selection. Unknown or ambiguous mappings return an actionable `ErrSourceIssuerMapping` error.
- Added bounded startup context coverage for PostgreSQL open/migrate, MinIO bucket health/init, ClamAV PING/PONG, source loading, Chromium probing, adapter composition, and source synchronization. Caller cancellation is preserved.
- Added production-composition acceptance cases for missing Vietnamese coverage, invalid HTML, blocked access, orphan reconciliation without deletion, resumable backfill cursors, noncanonical snapshots, Q4 versus audited annual separation, same-byte cross-Source publication deduplication, language linkage, and deterministic correction chains. Fixture servers provide allowing `robots.txt`; no live issuer web is used.
- Updated the runbook to export `.env` before Go commands and documented concrete PostgreSQL dump/restore, MinIO mirror/quarantine, checksum, reconcile, scheduler-stop, Review Case, retry, robots/terms/licensing, and blocked-Source procedures.

Review verification from this worktree:

```text
gofmt (all changed Go files)              PASS
git diff --check                          PASS
go test ./internal/app ./internal/store/postgres PASS
go test ./internal/integration -count=1 -v PASS (8 Docker-gated tests skipped)
go test ./...                             PASS
go test -race ./...                       PASS
go vet ./...                              PASS
docker compose config                     PASS
```

The final Docker attempts remained unavailable:

```text
docker compose up -d --wait
unable to get image 'clamav/clamav:1.4':
Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock.
Is the docker daemon running?

docker compose ps --format json
Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock.
Is the docker daemon running?
```

No full-stack acceptance pass is claimed. No project containers or volumes were created, so no teardown was required.

## Remaining Fixes Follow-up

- `SourceIssuer` now resolves every nonempty ticker hint against active identifier history for the requested date, even when `issuer_id` is populated. Ticker-only `SyncSources` clears the cached issuer ID. Regression coverage proves historical reassignment, stale-cache resistance, missing mappings, and ambiguous mappings.
- Migration `00007` now checks legacy original and correction duplicate groups before creating unique indexes. It aborts with the migration name, duplicate count, report/group IDs, and remediation hint instead of exposing a raw index error. Root and embedded migrations remain drift-tested; upgrade and idempotent paths are Docker-gated integration tests.
- Verified-object listing now carries content-addressed SHA, bounded size, and media type, using per-object stat when available. Reconciliation safely adopts missing `stored_objects` metadata only from the verified namespace, validates key/SHA/size invariants, never invents Documents or Reports, creates an idempotent linkage ReviewCase, and never deletes the object.
- Acceptance assertions now verify exact SHA/document/revision linkage and both `fixture-ir` and `fixture-hose` Publication source IDs, plus exact orphan metadata and idempotent rerun behavior.
- Restore runbook now stops the scheduler first and creates/verifies PostgreSQL and separate verified/quarantine MinIO SHA-256 manifests under timestamped backup paths.

Final deterministic verification:

```text
go test ./...                             PASS
go vet ./...                              PASS
go test ./internal/store/object ./internal/store/postgres ./internal/app PASS
go test ./internal/integration -count=1 -v PASS (8 Docker-gated tests skipped)
docker compose config                     PASS
git diff --check                          PASS
```

The final Docker attempt remained unavailable:

```text
docker compose up -d --wait
unable to get image 'minio/minio:RELEASE.2025-04-22T22-12-26Z': Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock. Is the docker daemon running?

docker compose ps --format json
Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock. Is the docker daemon running?
```

## Final Stream Error Follow-up

- `streamObject` now captures `body.Close()` errors under the same `sync.Once`, joins the watcher before reading the captured error, and applies precedence in order: caller context cancellation/deadline, read/hash error, then close error after a successful read.
- Added successful-read/close-error and cancellation-close-error regressions; cancellation errors cannot be masked by close failures. Focused race verification passes.

## Lifecycle Corrections Follow-up

- Restore now runs under `set -euo pipefail`, requires systemd `LoadState=loaded`, requires `sudo systemctl stop` success, and requires `ActiveState=inactive` from `systemctl show` before any restore command. Unknown, failed, permission, supervisor, or status errors abort. Alternate supervisors must provide an equivalent confirmed-inactive gate.
- `ListVerified` counts each object result before stat, including stat failures, never returns more than the configured limit, and cancels/drains the producer at the limit. Added many-stat-failure bounded-result and producer-cleanup coverage.
- `streamObject` uses `sync.Once` for reader closure, joins the cancellation watcher before returning, preserves caller context error precedence, and has repeated cancellation stress coverage under race detection.

Final Docker attempt remained unavailable:

```text
docker compose up -d --wait
unable to get image 'clamav/clamav:1.4': Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock. Is the docker daemon running?

docker compose ps --format json
Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock. Is the docker daemon running?
```

Full-stack acceptance remains unclaimed.

## Final Corrections Follow-up

- Fixed the adoption ReviewCase SQL predicate and added a non-Docker balanced-predicate/unit construction test; PostgreSQL/Testcontainers remains the canonical execution path.
- Verified-object reconciliation now stats each bounded listing result and streams MinIO bytes through SHA-256 without buffering the object. It compares content SHA and byte length to the content-addressed key and stat metadata before clean adoption, preserves media type, closes streams on context cancellation, and emits one idempotent ReviewInvalidDocument case with expected/actual details for read, hash, key, or size mismatch. Mismatched objects remain retained in the verified namespace; quarantine is not automatic because immutable verified content is never deleted.
- Added object-store streaming, tamper, and cancellation tests plus a real-MinIO acceptance case for mismatch and idempotent rerun.
- Restore instructions now stop `trading-analyze-collector` through systemd and fail closed if it remains active before restoring PostgreSQL or MinIO.

Final correction verification:

```text
go test ./internal/store/object ./internal/store/postgres ./internal/app PASS
go test ./...                             PASS
go test -race ./...                       PASS
go vet ./...                              PASS
gofmt (changed Go files)                  PASS
git diff --check                          PASS
docker compose config                     PASS
```

The Docker-gated integration suite remains deterministic and truthful when Docker is unavailable; no full-stack pass is claimed.

Final Docker attempt:

```text
docker compose up -d --wait
unable to get image 'clamav/clamav:1.4': Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock. Is the docker daemon running?

docker compose ps --format json
Cannot connect to the Docker daemon at unix:///Users/nick/.docker/run/docker.sock. Is the docker daemon running?
```
