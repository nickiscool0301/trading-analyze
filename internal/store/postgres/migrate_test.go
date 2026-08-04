package postgres

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"trading-analyze/internal/testutil"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestEmbeddedMigrationMatchesRootMigration(t *testing.T) {
	embedded, err := migrationFiles.ReadFile("migrations/00001_initial.sql")
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "00001_initial.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if string(embedded) != string(root) {
		t.Fatal("embedded migration differs from root migration")
	}
}

func TestAllEmbeddedMigrationsMatchRootMigrations(t *testing.T) {
	rootEntries, err := os.ReadDir(filepath.Join("..", "..", "..", "migrations"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range rootEntries {
		if filepath.Ext(entry.Name()) == ".sql" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	embeddedEntries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	var embeddedNames []string
	for _, entry := range embeddedEntries {
		if filepath.Ext(entry.Name()) == ".sql" {
			embeddedNames = append(embeddedNames, entry.Name())
		}
	}
	sort.Strings(embeddedNames)
	if !slices.Equal(names, embeddedNames) {
		t.Fatalf("migration filename sets differ: root=%v embedded=%v", names, embeddedNames)
	}
	for _, name := range names {
		embedded, err := migrationFiles.ReadFile(filepath.Join("migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		root, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if string(embedded) != string(root) {
			t.Fatalf("embedded migration %s differs from root migration", name)
		}
	}
}

func TestProceduralMigrationsHaveGooseStatementMarkers(t *testing.T) {
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".sql" {
			continue
		}
		contents, err := migrationFiles.ReadFile(filepath.Join("migrations", entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, proceduralStart := range []string{"DO $$", "LANGUAGE plpgsql AS $$"} {
			for offset := 0; ; {
				index := strings.Index(string(contents[offset:]), proceduralStart)
				if index < 0 {
					break
				}
				index += offset
				before := string(contents[:index])
				begin := strings.LastIndex(before, "-- +goose StatementBegin")
				endBefore := strings.LastIndex(before, "-- +goose StatementEnd")
				endAfter := strings.Index(string(contents[index:]), "-- +goose StatementEnd")
				if begin < 0 || begin < endBefore || endAfter < 0 {
					t.Fatalf("%s procedural block %q must be wrapped by Goose statement markers", entry.Name(), proceduralStart)
				}
				offset = index + len(proceduralStart)
			}
		}
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	db := testutil.NewPostgres(t)
	defer db.Close()
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
}

func TestMigration00007RejectsLegacyDuplicateRevisionGroups(t *testing.T) {
	db := testutil.NewPostgres(t)
	defer db.Close()
	ctx := context.Background()
	stdDB := stdlib.OpenDB(*db.Config().ConnConfig)
	defer stdDB.Close()
	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, stdDB, migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	var reportID string
	if err := db.QueryRow(ctx, `INSERT INTO issuers (legal_name) VALUES ('Legacy') RETURNING id`).Scan(&reportID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO financial_reports (issuer_id, fiscal_period_end, period_kind, report_type, scope, assurance) VALUES ($1, '2025-12-31', 'annual', 'financial_statement', 'consolidated', 'audited') RETURNING id`, reportID).Scan(&reportID); err != nil {
		t.Fatal(err)
	}
	var originalID string
	if err := db.QueryRow(ctx, `INSERT INTO report_revisions (financial_report_id, revision_kind, published_at) VALUES ($1, 'original', '2026-01-01') RETURNING id`, reportID).Scan(&originalID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO report_revisions (financial_report_id, revision_kind, published_at) VALUES ($1, 'original', '2026-01-02')`, reportID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO report_revisions (financial_report_id, revision_kind, published_at, supersedes_revision_id) VALUES ($1, 'correction', '2026-02-01', $2)`, reportID, originalID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO report_revisions (financial_report_id, revision_kind, published_at, supersedes_revision_id) VALUES ($1, 'correction', '2026-02-02', $2)`, reportID, originalID); err != nil {
		t.Fatal(err)
	}
	_, err = provider.Up(ctx)
	if err == nil || !strings.Contains(err.Error(), "migration 00007 blocked") || !strings.Contains(err.Error(), reportID) || !strings.Contains(err.Error(), "remediation") {
		t.Fatalf("migration error = %v", err)
	}
}
