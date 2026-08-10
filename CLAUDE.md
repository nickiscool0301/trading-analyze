# Collector Development Guide

## Start Here

Read `AGENTS.md`, `CONTEXT.md`, and `docs/operations/collector.md` before changing collection behavior. The project collects evidence for Vietnamese listed-company Financial Reports; it does not make investment recommendations.

Use the terminology in `CONTEXT.md`. In particular, do not call a Financial Report a "filing" or a Document a Financial Report.

## Local Development

```bash
cp .env.example .env
set -a
source ./.env
set +a
docker compose up -d --wait
go run ./cmd/collector universe sync \
  --file configs/universe/vn30-development.yaml \
  --allow-noncanonical
go run ./cmd/collector status --json
```

The checked-in universe is noncanonical and is only for development. Do not use `--allow-noncanonical` in production.

The process does not load `.env` automatically. Source it before commands that contact PostgreSQL, MinIO, or ClamAV.

## Verification

```bash
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
git diff --check
docker compose config --quiet
```

Docker is required for integration tests. Tests provision disposable PostgreSQL and MinIO containers through testcontainers.

## Invariants

- Keep `migrations/` and `internal/store/postgres/migrations/` identical; collector embeds the latter.
- Preserve immutable verified objects. Use reconciliation and Review Cases instead of deletion or overwrite.
- Keep Source seed and artifact host allowlists strict. Do not add evasion, CAPTCHA bypass, or access-control workarounds.
- Do not commit `.env`, credentials, downloaded reports, or generated local storage.
- `docker compose down -v` deletes local PostgreSQL and MinIO data. Use it only for disposable environments.

## References

- Operations: `docs/operations/collector.md`
- Development universe: `configs/universe/vn30-development.yaml`
- Source registry: `configs/sources.yaml`
- Source research: `docs/research/`
- Design and plan: `docs/superpowers/specs/` and `docs/superpowers/plans/`
