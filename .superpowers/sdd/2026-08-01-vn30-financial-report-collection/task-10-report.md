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

## Review Fixes

- Review-fix base commit: `95c6ab4`.
- Candidates now carry parsed `PublishedAt` values as stable UTC timestamps.
- Matching response bodies preserve malformed JSON as ordered capture errors rather than silently becoming source drift.
- Form control discovery includes bounded parent/adjacent text and sets input, textarea, and select values through type-specific setters with input/change events.
- Pagination waits on matching-response completion or page-signature change, with context bounds and existing cap/cycle protection.
- Date windows compare inclusive UTC calendar dates, so records on Dec 31 pass a Dec 31 midnight upper bound.
- Added `internal/adapters/composition.NewRegistry` production wiring and resolution coverage for `domain.AdapterHOSEDisclosures`.
- HTML fingerprint retrieval failures are carried explicitly in `ErrSourceDrift`.

## Review Verification

```text
go test -race ./internal/adapters/hose ./internal/adapters/composition ./internal/collect -v  PASS
CGO_ENABLED=0 go test -mod=readonly ./...                                          PASS
git diff --check                                                                    PASS
```

## Remaining Fixes

- Review-fix base commit: `ac61305`.
- Control selection now scores exact aria-label, placeholder, and associated-label matches above nearest local group/sibling text, rejecting ambiguous ties and avoiding shared-parent text.
- Pagination transitions require a changed page plus all matching response IDs to settle through body retrieval or LoadingFailed; zero-response transitions use a bounded quiet period. LoadingFailed increments completion and surfaces immediately.
- Search window validation uses the same inclusive UTC calendar-date normalization as record filtering, including cross-timezone same-date boundaries.

## Remaining Fix Verification

```text
go test -race ./internal/adapters/... ./internal/collect -v  PASS
CGO_ENABLED=0 go test -mod=readonly ./...                 PASS
git diff --check                                           PASS
```

## Final Fixes

- Review-fix base commit: `2649375`.
- Browser form dates now use the same normalized UTC calendar dates as validation and filtering.
- Pagination fallback quietness is configurable, starts after the observed page transition, resets on every CDP response/loading event, and requires page change plus settled matching captures before returning.
- Added delayed-response state-machine coverage proving late matching activity prevents premature zero-response settlement.

## Final Verification

```text
go test -race ./internal/adapters/... ./internal/collect -v  PASS
CGO_ENABLED=0 go test -mod=readonly ./...                 PASS
git diff --check                                           PASS
```
