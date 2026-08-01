package config

import (
	"fmt"
	"os"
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
