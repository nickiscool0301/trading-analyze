package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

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
