package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/domain"
	"trading-analyze/internal/testutil"
)

func TestSyncSourcesPersistsTickerHintsAndDisablesRemovedSources(t *testing.T) {
	db := testutil.NewPostgres(t)
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	if err := repo.SyncSources(ctx, []domain.Source{
		{ID: "ir-hpg", Ticker: "HPG", OwnerKind: domain.SourceIssuerIR, Name: "HPG IR", SeedURL: "https://hpg.example/ir", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"hpg.example"}, Enabled: true},
		{ID: "hose", OwnerKind: domain.SourceExchange, Name: "HOSE", SeedURL: "https://hose.example", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"hose.example"}, Enabled: true},
	}, time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var hint string
	var issuerID *string
	if err := db.QueryRow(ctx, "SELECT ticker_hint, issuer_id::text FROM sources WHERE id='ir-hpg'").Scan(&hint, &issuerID); err != nil {
		t.Fatal(err)
	}
	if hint != "HPG" || issuerID != nil {
		t.Fatalf("source bootstrap = hint %q issuer %v", hint, issuerID)
	}
	if err := repo.SyncSources(ctx, []domain.Source{{ID: "hose", OwnerKind: domain.SourceExchange, Name: "HOSE", SeedURL: "https://hose.example", AdapterKind: domain.AdapterHOSEDisclosures, Cadence: "daily", AllowedArtifactHosts: []string{"hose.example"}, Enabled: true}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var enabled bool
	if err := db.QueryRow(ctx, "SELECT enabled FROM sources WHERE id='ir-hpg'").Scan(&enabled); err != nil {
		t.Fatal(err)
	}
	if enabled {
		t.Fatal("removed configured source remained enabled")
	}
}

func TestSourceIssuerResolvesTickerHintAfterUniverseSync(t *testing.T) {
	db := testutil.NewPostgres(t)
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	issuer, err := repo.UpsertIssuer(ctx, domain.Issuer{LegalName: "Hoa Phat", Ticker: "HPG"})
	if err != nil {
		t.Fatal(err)
	}
	source, err := repo.UpsertSource(ctx, domain.Source{ID: "ir-hpg", Ticker: "HPG", OwnerKind: domain.SourceIssuerIR, Name: "HPG IR", SeedURL: "https://hpg.example/ir", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"hpg.example"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := repo.SourceIssuer(ctx, source, time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ID != issuer.ID {
		t.Fatalf("resolved issuer = %q, want %q", resolved.ID, issuer.ID)
	}
	var persisted string
	if err := db.QueryRow(ctx, "SELECT issuer_id::text FROM sources WHERE id='ir-hpg'").Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if persisted != issuer.ID {
		t.Fatalf("persisted issuer = %q, want %q", persisted, issuer.ID)
	}
}

func TestSourceIssuerResolvesTickerHistoryAndIgnoresStaleCache(t *testing.T) {
	db := testutil.NewPostgres(t)
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	repo := New(db)
	oldID := "00000000-0000-0000-0000-000000000101"
	newID := "00000000-0000-0000-0000-000000000102"
	for _, issuer := range []domain.Issuer{{ID: oldID, LegalName: "Old Holder"}, {ID: newID, LegalName: "New Holder"}} {
		if _, err := repo.UpsertIssuer(ctx, issuer); err != nil {
			t.Fatal(err)
		}
	}
	for _, identifier := range []struct {
		issuerID string
		from     string
		to       any
	}{
		{oldID, "2020-01-01", "2023-12-31"},
		{newID, "2024-01-01", nil},
	} {
		if _, err := db.Exec(ctx, `INSERT INTO issuer_identifiers (issuer_id, kind, value, valid_from, valid_to) VALUES ($1, 'ticker', 'HIST', $2, $3)`, identifier.issuerID, identifier.from, identifier.to); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.SyncSources(ctx, []domain.Source{{ID: "ir-hist", Ticker: "HIST", OwnerKind: domain.SourceIssuerIR, Name: "History", SeedURL: "https://history.example", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"history.example"}, Enabled: true}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	stale := domain.Source{ID: "ir-hist", IssuerID: oldID, Ticker: "HIST"}
	resolved, err := repo.SourceIssuer(ctx, stale, time.Date(2023, 6, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || resolved.ID != oldID {
		t.Fatalf("old historical resolution = %s, err=%v", resolved.ID, err)
	}
	resolved, err = repo.SourceIssuer(ctx, stale, time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || resolved.ID != newID {
		t.Fatalf("new historical resolution = %s, err=%v", resolved.ID, err)
	}
	var cachedID string
	if err := db.QueryRow(ctx, "SELECT issuer_id::text FROM sources WHERE id='ir-hist'").Scan(&cachedID); err != nil {
		t.Fatal(err)
	}
	if cachedID != newID {
		t.Fatalf("cached issuer_id = %s, want %s", cachedID, newID)
	}
	if err := repo.SyncSources(ctx, []domain.Source{{ID: "ir-hist", Ticker: "HIST", OwnerKind: domain.SourceIssuerIR, Name: "History", SeedURL: "https://history.example", AdapterKind: domain.AdapterHTML, Cadence: "weekly", AllowedArtifactHosts: []string{"history.example"}, Enabled: true}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	var cleared *string
	if err := db.QueryRow(ctx, "SELECT issuer_id::text FROM sources WHERE id='ir-hist'").Scan(&cleared); err != nil {
		t.Fatal(err)
	}
	if cleared != nil {
		t.Fatalf("sync retained issuer_id %s for ticker-only configuration", *cleared)
	}
	_, err = repo.SourceIssuer(ctx, domain.Source{ID: "missing", Ticker: "NONE"}, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, ErrSourceIssuerMapping) || !strings.Contains(err.Error(), "matched 0 issuers") {
		t.Fatalf("missing mapping error = %v", err)
	}
	// Model a legacy-corrupt overlapping history so application-level
	// ambiguity detection can be exercised without weakening production DDL.
	if _, err := db.Exec(ctx, `ALTER TABLE issuer_identifiers DROP CONSTRAINT IF EXISTS issuer_identifiers_ticker_no_overlap; DROP INDEX IF EXISTS issuer_identifiers_ticker_owner`); err != nil {
		t.Fatal(err)
	}
	ambiguousID := "00000000-0000-0000-0000-000000000103"
	if _, err := repo.UpsertIssuer(ctx, domain.Issuer{ID: ambiguousID, LegalName: "Ambiguous Holder"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO issuer_identifiers (issuer_id, kind, value, valid_from) VALUES ($1, 'ticker', 'HIST', '2024-01-01')`, ambiguousID); err != nil {
		t.Fatal(err)
	}
	_, err = repo.SourceIssuer(ctx, domain.Source{ID: "ir-hist", Ticker: "HIST"}, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, ErrSourceIssuerMapping) || !strings.Contains(err.Error(), "matched 2 issuers") {
		t.Fatalf("ambiguous mapping error = %v", err)
	}
}
