package postgres

import (
	"context"
	"os"
	"path/filepath"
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
