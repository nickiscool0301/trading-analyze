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
