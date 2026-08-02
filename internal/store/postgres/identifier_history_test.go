package postgres

import (
	"testing"
	"time"
)

func TestIdentifierRangesOverlapInclusively(t *testing.T) {
	from := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	if !identifierRangesOverlap(from, &to, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), nil) {
		t.Fatal("expected inclusive boundary overlap")
	}
}

func TestIdentifierRangesDoNotOverlapAdjacentRanges(t *testing.T) {
	from := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	if identifierRangesOverlap(from, &to, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), nil) {
		t.Fatal("did not expect adjacent range overlap")
	}
}

func TestIdentifierRangeIdentityIncludesIssuerAndBounds(t *testing.T) {
	from := time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	if !sameIdentifierRange("issuer-a", from, &to, "issuer-a", from, &to) {
		t.Fatal("expected identical identifier ranges")
	}
	if sameIdentifierRange("issuer-a", from, &to, "issuer-b", from, &to) {
		t.Fatal("different issuer must not be idempotent")
	}
}
