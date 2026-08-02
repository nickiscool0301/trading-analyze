package collect_test

import (
	"testing"

	"trading-analyze/internal/collect"
	"trading-analyze/internal/store/object"
)

func TestObjectStoreImplementsCollectPort(t *testing.T) {
	var _ collect.ObjectStore = (*object.Store)(nil)
}
