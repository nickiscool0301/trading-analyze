package postgres

import (
	"context"
	"os"
	"path/filepath"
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
