package postgres

import (
	"context"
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
