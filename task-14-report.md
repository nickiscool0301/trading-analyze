# Task14 Report

Date: 2026-08-02

## Scope

- Replaced the pilot registry with the brief matrix: 30 unique enabled IR tickers, 31 IR records because VJC has two distinct first-party report pages, plus one HOSE source.
- Loader validation retains HTTPS, IDNA/PSL, first-party artifact allowlists, adapter, cadence, and aggregator policy checks.
- Multiple IR sources per ticker are allowed; duplicate IDs and duplicate equivalent normalized records are rejected.
- Enabled IR ticker set is compared exactly with `configs/universe/vn30-development.yaml`, including no missing or extra ticker.

## Live Verification

Exact command:
`LIVE_SOURCES=1 go test ./internal/adapters -run TestLiveVN30Seeds -count=1 -v`

Result: PASS; all 32 configured sources were checked sequentially. Reachable sources were classified as verified page shape or blocked/CAPTCHA response. FPT, MBB, SAB, VHM, and VPL produced access-blocked/network outcomes; SHB and VIC produced HTTP 403. These are recorded as unverified access outcomes, not source-content verification. No cross-party redirect, TLS downgrade, aggregator, or configuration failure occurred.

The log is in `docs/research/source-verification-log.md`. The optional rerun filter is `LIVE_SOURCES_FILTER`, accepting source IDs or tickers.

## Verification Commands

Fresh results:

- `go test -race ./...`: PASS
- `go test ./...`: PASS
- `go vet ./...`: PASS
- `git diff --check`: PASS
