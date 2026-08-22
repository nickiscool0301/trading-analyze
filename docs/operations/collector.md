# Collector Operations

This runbook describes the development snapshot workflow. The development snapshot is noncanonical and must not be used for production collection.

## Bootstrap

```bash
cp .env.example .env
set -a; . ./.env; set +a
docker compose up -d postgres minio clamav
go run ./cmd/collector universe sync --file configs/universe/vn30-development.yaml --allow-noncanonical
# Fetch and archive the current official HOSE VN30 membership.
go run ./cmd/collector universe sync-hose-vn30 \
  --announced-at 2026-07-31T00:00:00+07:00 \
  --effective-from 2026-08-01
go run ./cmd/collector status
```

The `universe sync` command requires `--file`; `--allow-noncanonical` is required for the checked-in development snapshot. `universe sync-hose-vn30` fetches all three pages from HOSE's official index API, validates the 30-member set, archives the raw JSON evidence, and creates a canonical snapshot. `status --json` emits source freshness, counts, coverage gaps, and Review Cases:

```bash
go run ./cmd/collector status --json
```

## Collection

Use the explicit issuer command for a targeted archive backfill. The ticker is
resolved in the current active universe; `--from` is only the historical
collection-window start, so it can precede the effective date of the current
universe snapshot:

```bash
go run ./cmd/collector collect issuer --ticker HPG --from 2021-01-01 --allow-noncanonical
go run ./cmd/collector collect backfill --years 5 --allow-noncanonical
go run ./cmd/collector collect incremental --allow-noncanonical
```

Backfill processes every configured source and issuer even when one collection
window fails. It returns a non-zero error summarizing failed scopes after the
remaining scopes finish; rerun the command to resume failed windows from their
per-source cursor. An empty discovery result is recorded as `no_candidates`;
coverage reconciliation determines whether that empty window represents a
missing expected report. Access-blocked sources are recorded as Review Cases
and do not stop other VN30 issuers.

Incremental daily/weekly sweeps use the same isolation rule: failures are
reported after all due issuer scopes have been attempted.

The scheduled jobs are daily HOSE, weekly issuer IR, and weekly reconciliation. Start the scheduler with `go run ./cmd/collector schedule`; stop it with `Ctrl-C` or the process supervisor's stop operation. Do not run overlapping schedulers against the same environment.

## Recovery

Reconcile after an interrupted upload or metadata transaction. Reconciliation records missing-object and unadopted-object evidence as Review Cases; it never deletes immutable verified objects.

```bash
go run ./cmd/collector reconcile
go run ./cmd/collector review list --status open
go run ./cmd/collector retry --run-id <failed-or-partial-run-id>
```

Inspect a Review Case as JSON and resolve it with a JSON object. Resolution is auditable and a resolved case cannot be resolved again:

```bash
go run ./cmd/collector review list --json --status open
go run ./cmd/collector review resolve --id <review-case-id> --resolution ./resolution.json
```

Retry only failed or partial runs. A clean successful run is deliberately not retryable.

## Backups

Back up PostgreSQL with `pg_dump` to an operator-controlled backup path, and back up both MinIO buckets with `mc mirror` or an equivalent object-store backup tool. Record the dump/object backup timestamps and SHA-256 values together. Restore PostgreSQL first, restore MinIO objects second, then run `collector reconcile` before resuming collection. Never overwrite or delete immutable verified objects as part of a restore.

Concrete development backup and restore commands:

```bash
set -euo pipefail
set -a; . ./.env; set +a
stamp=$(date -u +%Y%m%dT%H%M%SZ)
mkdir -p "backups/postgres/$stamp" "backups/minio/$stamp"
pg_dump --format=custom --file="backups/postgres/$stamp/collector.dump" "$DATABASE_URL"
sha256sum "backups/postgres/$stamp/collector.dump" > "backups/postgres/$stamp/SHA256SUMS"
mc alias set collector "http://$MINIO_ENDPOINT" "$MINIO_ACCESS_KEY" "$MINIO_SECRET_KEY"
mc mirror --overwrite "collector/$MINIO_VERIFIED_BUCKET" "backups/minio/$stamp/verified"
mc mirror --overwrite "collector/$MINIO_QUARANTINE_BUCKET" "backups/minio/$stamp/quarantine"
(
  cd "backups/minio/$stamp/verified" && find . -type f -print0 | sort -z | xargs -0 -r sha256sum
) > "backups/minio/$stamp/verified.SHA256SUMS"
(
  cd "backups/minio/$stamp/quarantine" && find . -type f -print0 | sort -z | xargs -0 -r sha256sum
) > "backups/minio/$stamp/quarantine.SHA256SUMS"

# Stop the scheduler process before restoring shared state. Every supervisor
# status/permission failure aborts the restore.
unit_load_state=$(systemctl show trading-analyze-collector -p LoadState --value)
if [[ "$unit_load_state" != "loaded" ]]; then
  echo "scheduler unit LoadState is $unit_load_state, expected loaded" >&2
  exit 1
fi
if ! sudo systemctl stop trading-analyze-collector; then
  echo "failed to stop trading-analyze-collector" >&2
  exit 1
fi
if ! active_state=$(systemctl show trading-analyze-collector -p ActiveState --value); then
  echo "failed to query scheduler ActiveState" >&2
  exit 1
fi
if [[ "$active_state" != "inactive" ]]; then
  echo "scheduler ActiveState is $active_state, refusing restore" >&2
  exit 1
fi
pg_restore --clean --if-exists --dbname="$DATABASE_URL" "backups/postgres/$stamp/collector.dump"
sha256sum --check "backups/postgres/$stamp/SHA256SUMS"
(cd "backups/minio/$stamp/verified" && sha256sum --check ../verified.SHA256SUMS)
(cd "backups/minio/$stamp/quarantine" && sha256sum --check ../quarantine.SHA256SUMS)
mc mirror --overwrite "backups/minio/$stamp/verified" "collector/$MINIO_VERIFIED_BUCKET"
mc mirror --overwrite "backups/minio/$stamp/quarantine" "collector/$MINIO_QUARANTINE_BUCKET"
go run ./cmd/collector reconcile
go run ./cmd/collector status --json
```

If a supervisor other than systemd owns the scheduler, replace this block with
its equivalent confirmed-inactive gate. Do not restore while the scheduler
state is unknown, failed, active, or otherwise unverifiable.

## Production Checklist

1. Replace `configs/universe/vn30-development.yaml` with a dated canonical HOSE evidence file containing exactly 30 unique Issuers.
2. Omit `--allow-noncanonical` from every production command.
3. Recheck each Source's robots policy, site terms, TLS behavior, and artifact host allowlist.
4. Record blocked Sources as Source-level Review Cases; do not add stealth, CAPTCHA bypass, or access-control workarounds.
5. Obtain an explicit legal/licensing decision before commercial or high-volume use of HOSE/HNX data products.
6. Verify PostgreSQL, MinIO, ClamAV, and Chromium health before enabling the scheduler.
