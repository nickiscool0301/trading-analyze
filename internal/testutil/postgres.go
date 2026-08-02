package testutil

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func NewPostgres(t *testing.T) (db *pgxpool.Pool) {
	t.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Skipf("PostgreSQL Testcontainers prerequisite unavailable: %v", recovered)
		}
	}()
	ctx := context.Background()
	container, err := postgres.Run(ctx, "postgres:17-alpine",
		postgres.WithDatabase("collector"),
		postgres.WithUsername("collector"),
		postgres.WithPassword("collector"),
	)
	if err != nil {
		t.Skipf("PostgreSQL Testcontainers prerequisite unavailable: %v", err)
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			t.Errorf("terminate PostgreSQL container: %v", err)
		}
	})
	connString, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(fmt.Errorf("get PostgreSQL connection string: %w", err))
	}
	db, err = pgxpool.New(ctx, connString)
	if err != nil {
		t.Fatal(fmt.Errorf("create PostgreSQL pool: %w", err))
	}
	if err := db.Ping(ctx); err != nil {
		db.Close()
		t.Fatal(fmt.Errorf("ping PostgreSQL: %w", err))
	}
	return db
}
