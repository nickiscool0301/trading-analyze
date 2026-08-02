package postgres

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"

	"trading-analyze/internal/testutil"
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
