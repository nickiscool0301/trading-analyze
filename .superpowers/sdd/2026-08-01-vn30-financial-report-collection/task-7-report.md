# Task 7 Report

## Evidence

- Starting commit: `d20f44f`
- Scope: adapter contracts, static HTML discovery, browser discovery boundary, chromedp renderer, fixtures, and exact dependency updates.
- Static discovery verifies first-party provenance, relative URL resolution, normalized allowed artifact hosts, PDF/ZIP path suffixes independent of query strings, financial-statement token normalization, available-date filtering, deterministic deduplication/order, and `page_sha256` metadata.
- Browser discovery consumes rendered HTML and shares the static link-filtering path.
- Production adapters accept the minimal `Fetcher` interface implemented by `fetch.Client`; raw `http.Client` is not an adapter dependency.
- Chromedp renderer uses bounded contexts, fresh incognito browser contexts, download/credential restrictions, network-idle waiting, response-body capture, and deferred cleanup.

## Verification

```text
go test -race ./internal/adapters/... -v       PASS
CGO_ENABLED=0 go test -mod=readonly ./...      PASS
git diff --check                               PASS
```

Exact dependencies:

- `github.com/PuerkitoBio/goquery v1.10.3`
- `github.com/chromedp/chromedp v0.14.2`

`chromedp v0.14.2` requires Go 1.24, so `go.mod` now declares `go 1.24` and records its transitive module updates.

## Concerns

- Unit tests do not launch Chrome or use live network access by design. Renderer behavior is covered through the `Renderer` boundary stub; a Chrome/container integration test remains outside Task 7.

## Review Fixes

- Review-fix base commit: `70b142e`; final fix commit is returned with the task status.
- `CaptureJSON` records matching request IDs, calls `GetResponseBody` only after `EventLoadingFinished`, waits for all capture goroutines, and returns deterministically sorted capture/load errors.
- Seed and resolved artifact URLs require HTTP(S), a host, and no userinfo; browser validation occurs before renderer navigation.
- Classification includes only bounded nearest-container text plus the anchor/path, while `OriginalTitle` remains anchor text. Financial tokens use boundaries, so `ABCTC` is excluded.
- Quarter references map Q1/Q2/Q3/Q4 to March 31/June 30/September 30/December 31 for filtering and `inferred_period_end` metadata. `PublishedAt` remains nil because these are inferred report period ends, not publication timestamps. Year-only references remain December 31 inference; undated links remain eligible.
- Browser candidates now fingerprint rendered HTML with SHA-256.
- Chrome download denial is applied through `Browser.setDownloadBehavior` against the fresh browser context before navigation, in addition to isolation and password-manager/autofill/credential-service flags.

## Review Verification

```text
go test -race ./internal/adapters/... -v       PASS
CGO_ENABLED=0 go test -mod=readonly ./...      PASS
```

## Remaining Fixes

- Review-fix base commit: `f38c1fe`.
- Financial statement classification now accepts bounded singular and plural English phrases, plus bilingual Vietnamese/English evidence; `ABCTC` remains excluded.
- Date extraction normalizes and diacritic-folds text before matching, so `Quý 1 2025` maps to `2025-03-31` for filtering and `inferred_period_end` metadata. `PublishedAt` remains nil because the inferred date is a report period end, not a publication timestamp.
- `CaptureJSON` now delegates event ordering, pending IDs, body retrieval completion, load failures, deterministic results/errors, quiescence, late-event rejection, and cancellation waiting to a unit-tested response-capture state machine. It no longer uses listener-driven `WaitGroup.Add`/`Wait` coordination.
- Lifecycle tests cover response-received/loading-finished ordering, body retrieval errors, loading failures, late events, and cancellation without Chrome or live network access.

## Remaining Limitation

- Chrome-backed renderer behavior remains boundary-tested only; CI does not launch Chrome or use live first-party network access.
