# Task 10 Report

## Status

- Starting commit: `dcb0b7a`
- Scope: HOSE disclosure candidate discovery, recursive JSON extraction, browser boundary, shared source-drift handling, and collection review behavior.
- No live HOSE, network, or Chrome tests were added.

## Implementation

- Added `hose.DisclosureAdapter` implementing `adapters.SourceAdapter` and compile-asserted registration compatibility with the existing adapter registry API.
- Added recursive mixed-value JSON walking with case-insensitive normalized aliases, explicit HOSE date layouts/timezones, exact normalized ticker filtering, inclusive windows, financial-statement title semantics shared from the IR adapter, deterministic artifact deduplication/order, and strict HTTP(S)/userinfo/host validation.
- Preserved the stable source landing URL; no captured/private endpoint URL is placed in candidate provenance.
- Added bounded chromedp search with fresh incognito contexts, download denial, credential/autofill restrictions, timeout cleanup, normalized control matching, exact ticker/date values, matching-response JSON capture, bounded pagination, and cycle detection.
- Added typed `adapters.ErrSourceDrift` fingerprint context. Malformed JSON remains a decode error; valid payloads with no recognizable records return source drift.
- Collection converts discovery source drift into one source-level review and finalizes the run without per-candidate or issuer duplication.

## TDD Evidence

- RED: focused HOSE/collect tests failed because the HOSE package and required behavior did not exist.
- GREEN: fixture-backed discovery, mixed JSON walking, date parsing, false-positive/unsafe URL filtering, drift, and source-review tests pass.

## Verification

```text
go test -race ./internal/adapters/hose ./internal/collect -v  PASS
CGO_ENABLED=0 go test -mod=readonly ./...                       PASS
git diff --check                                               PASS
```

