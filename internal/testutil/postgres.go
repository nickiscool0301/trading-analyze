package testutil

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func NewPostgres(t *testing.T) (db *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("Docker CLI prerequisite failed: %v", err)
	}
	if output, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		checkErr := fmt.Errorf("docker info failed: %w: %s", err, strings.TrimSpace(string(output)))
		if isDockerUnavailable(checkErr) {
			t.Skipf("PostgreSQL Testcontainers prerequisite unavailable: %v", checkErr)
		}
		t.Fatal(checkErr)
	}
	container, err := postgres.Run(ctx, "postgres:17-alpine",
		postgres.WithDatabase("collector"),
		postgres.WithUsername("collector"),
		postgres.WithPassword("collector"),
	)
	if err != nil {
		if isDockerUnavailable(err) {
			t.Skipf("PostgreSQL Testcontainers prerequisite unavailable: %v", err)
		}
		t.Fatal(fmt.Errorf("start PostgreSQL container: %w", err))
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
	if err := pingPostgres(ctx, db); err != nil {
		db.Close()
		t.Fatal(fmt.Errorf("ping PostgreSQL: %w", err))
	}
	return db
}

func pingPostgres(ctx context.Context, db *pgxpool.Pool) error {
	var lastErr error
	for {
		if err := db.Ping(ctx); err == nil {
			return nil
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w: last error: %v", ctx.Err(), lastErr)
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func isDockerUnavailable(err error) bool {
	message := strings.ToLower(err.Error())
	for _, phrase := range []string{
		"failed to connect to the docker api",
		"cannot connect to the docker daemon",
		"docker daemon is not running",
		"rootless docker not found",
		"docker endpoint is not available",
	} {
		if strings.Contains(message, phrase) {
			return true
		}
	}
	return false
}
