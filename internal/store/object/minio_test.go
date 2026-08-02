package object

import (
	"context"
	"github.com/minio/minio-go/v7"
	"testing"
	"time"
)

func TestListVerifiedRejectsUnboundedRequest(t *testing.T) {
	if _, err := (&Store{}).ListVerified(nil, 0); err == nil {
		t.Fatal("accepted zero list limit")
	}
}

func TestListVerifiedCancelsAndDrainsProducerAtLimit(t *testing.T) {
	closed := make(chan struct{})
	store := &Store{verifiedBucket: "verified", listObjects: func(ctx context.Context, _ string, _ minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo)
		go func() {
			defer close(out)
			defer close(closed)
			for i := 0; i < 4; i++ {
				select {
				case out <- minio.ObjectInfo{Key: "key"}:
				case <-ctx.Done():
					return
				}
			}
		}()
		return out
	}}
	if _, err := store.ListVerified(context.Background(), 2); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("producer was not drained")
	}
}
