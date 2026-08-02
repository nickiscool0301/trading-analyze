package object

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/minio/minio-go/v7"
	"testing"
	"time"
)

func TestListVerifiedReturnsContentAddressAndMediaMetadata(t *testing.T) {
	payload := []byte("verified")
	sum := sha256.Sum256(payload)
	sha := hex.EncodeToString(sum[:])
	key := VerifiedKey(sha)
	store := &Store{verifiedBucket: "verified", listObjects: func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 1)
		out <- minio.ObjectInfo{Key: key, Size: int64(len(payload))}
		close(out)
		return out
	}, statObject: func(context.Context, string, string, minio.StatObjectOptions) (minio.ObjectInfo, error) {
		return minio.ObjectInfo{Key: key, Size: int64(len(payload)), ContentType: "application/pdf"}, nil
	}}
	objects, err := store.ListVerified(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 1 || objects[0].SHA256 != sha || objects[0].Size != int64(len(payload)) || objects[0].MediaType != "application/pdf" {
		t.Fatalf("verified metadata = %+v", objects)
	}
}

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

func TestListVerifiedIgnoresDerivedCancellationAfterLimit(t *testing.T) {
	store := &Store{verifiedBucket: "verified", listObjects: func(ctx context.Context, _ string, _ minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 3)
		go func() {
			defer close(out)
			out <- minio.ObjectInfo{Key: "one"}
			out <- minio.ObjectInfo{Key: "two"}
			<-ctx.Done()
			out <- minio.ObjectInfo{Err: context.Canceled}
		}()
		return out
	}}
	items, err := store.ListVerified(context.Background(), 2)
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%d err=%v", len(items), err)
	}
}

func TestListVerifiedPreservesProducerErrorBeforeLimit(t *testing.T) {
	want := errors.New("producer failed")
	store := &Store{verifiedBucket: "verified", listObjects: func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 2)
		out <- minio.ObjectInfo{Key: "one"}
		out <- minio.ObjectInfo{Err: want}
		close(out)
		return out
	}}
	if _, err := store.ListVerified(context.Background(), 2); !errors.Is(err, want) {
		t.Fatalf("err=%v", err)
	}
}

func TestListVerifiedPreservesCallerCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	store := &Store{verifiedBucket: "verified", listObjects: func(ctx context.Context, _ string, _ minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 1)
		go func() {
			defer close(out)
			<-ctx.Done()
			out <- minio.ObjectInfo{Err: context.Canceled}
		}()
		return out
	}}
	cancel()
	if _, err := store.ListVerified(ctx, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}
