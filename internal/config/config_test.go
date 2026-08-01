package config

import (
	"strings"
	"testing"
)

func TestLoadRejectsMissingRequiredValues(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("MINIO_ENDPOINT", "")
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("expected DATABASE_URL error, got %v", err)
	}
}

func TestLoadUsesCrawlerDefaults(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://collector:collector@localhost:5432/collector?sslmode=disable")
	t.Setenv("MINIO_ENDPOINT", "localhost:9000")
	t.Setenv("MINIO_ACCESS_KEY", "collector")
	t.Setenv("MINIO_SECRET_KEY", "collector-secret")
	t.Setenv("CLAMAV_ADDRESS", "localhost:3310")
	t.Setenv("CRAWLER_CONTACT", "ops@example.invalid")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PerHostRPS != 1 || cfg.PerHostConcurrency != 1 || cfg.MaxDocumentBytes != 100<<20 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}
