package testutil

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/testcontainers/testcontainers-go"
	tcminio "github.com/testcontainers/testcontainers-go/modules/minio"
	"trading-analyze/internal/config"
)

func NewMinIO(t *testing.T) (*minio.Client, string) {
	cfg, client := NewMinIOWithConfig(t)
	return client, cfg.MinIOEndpoint
}

func NewMinIOWithConfig(t *testing.T) (config.Config, *minio.Client) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Fatalf("Docker CLI prerequisite failed: %v", err)
	}
	if output, err := exec.CommandContext(ctx, "docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		checkErr := fmt.Errorf("docker info failed: %w: %s", err, strings.TrimSpace(string(output)))
		if isDockerUnavailable(checkErr) {
			t.Skipf("MinIO Testcontainers prerequisite unavailable: %v", checkErr)
		}
		t.Fatal(checkErr)
	}
	container, err := tcminio.Run(ctx, "minio/minio:RELEASE.2024-01-16T16-07-38Z")
	if err != nil {
		if isDockerUnavailable(err) {
			t.Skipf("MinIO Testcontainers prerequisite unavailable: %v", err)
		}
		t.Fatal(fmt.Errorf("start MinIO container: %w", err))
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(container); err != nil {
			t.Errorf("terminate MinIO container: %v", err)
		}
	})
	endpoint, err := container.ConnectionString(ctx)
	if err != nil {
		t.Fatal(fmt.Errorf("get MinIO connection string: %w", err))
	}
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(container.Username, container.Password, ""), Secure: false})
	if err != nil {
		t.Fatal(fmt.Errorf("create MinIO client: %w", err))
	}
	return config.Config{MinIOEndpoint: endpoint, MinIOAccessKey: container.Username, MinIOSecretKey: container.Password}, client
}
