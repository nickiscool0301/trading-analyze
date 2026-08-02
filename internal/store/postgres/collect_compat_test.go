package postgres_test

import (
	"testing"

	"trading-analyze/internal/collect"
	"trading-analyze/internal/store/postgres"
	"trading-analyze/internal/universe"
)

func TestRepositoryImplementsCollectPort(t *testing.T) {
	var _ collect.Repository = (*postgres.Repository)(nil)
	var _ universe.Repository = (*postgres.Repository)(nil)
}
