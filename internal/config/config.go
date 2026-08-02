package config

import (
	"fmt"
	"os"
	"time"
)

type Config struct {
	DatabaseURL        string
	MinIOEndpoint      string
	MinIOAccessKey     string
	MinIOSecretKey     string
	MinIOUseTLS        bool
	ClamAVAddress      string
	CrawlerContact     string
	PerHostRPS         int
	PerHostConcurrency int
	MaxDocumentBytes   int64
	SourcesPath        string
	VerifiedBucket     string
	QuarantineBucket   string
	StartupTimeout     time.Duration
}

func Load() (Config, error) {
	cfg := Config{
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		MinIOEndpoint:      os.Getenv("MINIO_ENDPOINT"),
		MinIOAccessKey:     os.Getenv("MINIO_ACCESS_KEY"),
		MinIOSecretKey:     os.Getenv("MINIO_SECRET_KEY"),
		ClamAVAddress:      os.Getenv("CLAMAV_ADDRESS"),
		CrawlerContact:     os.Getenv("CRAWLER_CONTACT"),
		PerHostRPS:         1,
		PerHostConcurrency: 1,
		MaxDocumentBytes:   100 << 20,
		SourcesPath:        os.Getenv("SOURCES_CONFIG"),
		VerifiedBucket:     os.Getenv("MINIO_VERIFIED_BUCKET"),
		QuarantineBucket:   os.Getenv("MINIO_QUARANTINE_BUCKET"),
	}
	if cfg.SourcesPath == "" {
		cfg.SourcesPath = "configs/sources.yaml"
	}
	if cfg.VerifiedBucket == "" {
		cfg.VerifiedBucket = "verified"
	}
	if cfg.QuarantineBucket == "" {
		cfg.QuarantineBucket = "quarantine"
	}
	required := []struct {
		name  string
		value string
	}{
		{"DATABASE_URL", cfg.DatabaseURL},
		{"MINIO_ENDPOINT", cfg.MinIOEndpoint},
		{"MINIO_ACCESS_KEY", cfg.MinIOAccessKey},
		{"MINIO_SECRET_KEY", cfg.MinIOSecretKey},
		{"CLAMAV_ADDRESS", cfg.ClamAVAddress},
		{"CRAWLER_CONTACT", cfg.CrawlerContact},
	}
	for _, item := range required {
		if item.value == "" {
			return Config{}, fmt.Errorf("%s is required", item.name)
		}
	}
	return cfg, nil
}
