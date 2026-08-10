## Agent skills

## Repository workflow

This repository collects and verifies Vietnamese listed-company Financial Reports. It is evidence collection infrastructure, not an investment-advice system.

Before changing collection behavior, read `CONTEXT.md`, `docs/operations/collector.md`, and the relevant ADRs under `docs/adr/` when present. Use the domain terms defined in `CONTEXT.md` in code, tests, issues, and documentation.

### Safety and data integrity

- Treat the checked-in VN30 universe file as development-only unless it is explicitly marked canonical. Production collection must not use `--allow-noncanonical`.
- Keep collection first-party only. Respect source allowlists, robots policies, terms, and access controls; do not add CAPTCHA bypasses, stealth behavior, or access-control workarounds.
- Verified objects are immutable. Reconciliation creates Review Cases for inconsistencies; it must not delete or overwrite verified evidence.
- `migrations/` and `internal/store/postgres/migrations/` must remain byte-for-byte equivalent. The latter is embedded in the collector binary.
- Never commit `.env` or credentials. The collector requires exported environment variables; use `.env.example` only as a template.

### Local verification

- Docker-backed tests require a running Docker daemon. Run `go test -count=1 ./...`; use `go test -race -count=1 ./...` before merging concurrency-sensitive changes.
- Run `go vet ./...`, `git diff --check`, and `docker compose config --quiet` for collector/runtime changes.
- `docker compose down -v` destroys local PostgreSQL and MinIO data. Use it only when a disposable development environment needs to be reset.
- Follow `docs/operations/collector.md` for bootstrap, collection, recovery, backup, and production procedures.

### Issue tracker

Issues and specs are tracked as local Markdown files under `.scratch/`. See `docs/agents/issue-tracker.md`.

### Triage labels

Use the default five canonical triage labels. See `docs/agents/triage-labels.md`.

### Domain docs

This is a single-context repository with root-level domain documentation. See `docs/agents/domain.md`.
