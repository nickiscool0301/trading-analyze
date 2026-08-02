package postgres_test

import (
	"testing"

	"trading-analyze/internal/collect"
	"trading-analyze/internal/store/postgres"
)

func TestRepositoryImplementsCollectPort(t *testing.T) {
	var _ collect.Repository = (*postgres.Repository)(nil)
}
