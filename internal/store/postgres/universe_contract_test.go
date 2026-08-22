package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

func TestUniverseSyncResolvesTickerAsOfEffectiveDate(t *testing.T) {
	repo, db := newTestRepositoryAndPool(t)
	oldIssuer := repoIssuer(t, repo)
	currentIssuer := repoIssuer(t, repo)
	if _, err := db.Exec(context.Background(), `INSERT INTO issuer_identifiers (issuer_id, kind, value, valid_from, valid_to) VALUES ($1, 'ticker', 'DATE', $2, $3), ($4, 'ticker', 'DATE', $5, NULL)`, oldIssuer.ID, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC), currentIssuer.ID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	members := make([]domain.Issuer, 30)
	members[0] = domain.Issuer{Ticker: "DATE", LegalName: "Current Issuer", Venue: "HOSE"}
	for i := 1; i < len(members); i++ {
		issuer := repoIssuer(t, repo)
		members[i] = domain.Issuer{ID: issuer.ID, Ticker: "T" + string(rune('A'+i)), LegalName: issuer.LegalName, Venue: "HOSE"}
	}
	snapshot, err := repo.SyncUniverse(context.Background(), domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/date.pdf", EvidenceSHA256: "date", EvidenceObjectKey: "sha256/date", Members: members})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Members[0].ID != currentIssuer.ID {
		t.Fatalf("resolved issuer %q, want %q", snapshot.Members[0].ID, currentIssuer.ID)
	}
}

func TestUniverseSyncRejectsMultipleMatchingIssuerIDs(t *testing.T) {
	repo, db := newTestRepositoryAndPool(t)
	first := repoIssuer(t, repo)
	second := repoIssuer(t, repo)
	// This fixture represents legacy-corrupt overlapping history. Production
	// migrations keep these exclusion constraints enabled.
	if _, err := db.Exec(context.Background(), `ALTER TABLE issuer_identifiers DROP CONSTRAINT IF EXISTS issuer_identifiers_ticker_no_overlap; DROP INDEX IF EXISTS issuer_identifiers_ticker_owner`); err != nil {
		t.Fatal(err)
	}
	firstDate := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	secondDate := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if _, err := db.Exec(context.Background(), `INSERT INTO issuer_identifiers (issuer_id, kind, value, valid_from) VALUES ($1, 'ticker', 'DUP', $3), ($2, 'ticker', 'DUP', $4)`, first.ID, second.ID, firstDate, secondDate); err != nil {
		t.Fatal(err)
	}
	members := make([]domain.Issuer, 30)
	members[0] = domain.Issuer{Ticker: "DUP", LegalName: "Duplicate", Venue: "HOSE"}
	for i := 1; i < len(members); i++ {
		issuer := repoIssuer(t, repo)
		members[i] = domain.Issuer{ID: issuer.ID, Ticker: "U" + string(rune('A'+i)), LegalName: issuer.LegalName, Venue: "HOSE"}
	}
	_, err := repo.SyncUniverse(context.Background(), domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/dup.pdf", EvidenceSHA256: "dup", EvidenceObjectKey: "sha256/dup", Members: members})
	if !errors.Is(err, domain.ErrIdentifierConflict) {
		t.Fatalf("got %v", err)
	}
}

func TestUniverseSyncIsIdempotentAndRejectsConflictingMutation(t *testing.T) {
	repo := newTestRepository(t)
	input := domain.UniverseSnapshot{Name: "VN30", AnnouncedAt: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://hose.vn/vn30.pdf", EvidenceSHA256: "same", EvidenceObjectKey: "sha256/same"}
	first, err := repo.CreateUniverseSnapshot(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repo.CreateUniverseSnapshot(context.Background(), input)
	if err != nil || second.ID != first.ID {
		t.Fatalf("idempotent sync: %#v %v", second, err)
	}
	input.EvidenceSHA256 = "changed"
	if _, err := repo.CreateUniverseSnapshot(context.Background(), input); !errors.Is(err, domain.ErrUniverseConflict) {
		t.Fatalf("got %v", err)
	}
}
