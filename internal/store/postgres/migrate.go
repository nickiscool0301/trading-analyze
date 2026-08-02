package postgres

import (
	"context"
	"embed"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/00001_initial.sql
var migrationFiles embed.FS

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	sqlBytes, err := migrationFiles.ReadFile("migrations/00001_initial.sql")
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	sqlText := string(sqlBytes)
	if down := strings.Index(sqlText, "-- +goose Down"); down >= 0 {
		sqlText = sqlText[:down]
	}
	if _, err := pool.Exec(ctx, sqlText); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	return nil
}
