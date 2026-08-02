package object

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"github.com/minio/minio-go/v7"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type closeErrorReadCloser struct {
	reader   io.Reader
	closeErr error
}

func (r *closeErrorReadCloser) Read(p []byte) (int, error) { return r.reader.Read(p) }
func (r *closeErrorReadCloser) Close() error               { return r.closeErr }

func TestStreamObjectReturnsCloseErrorAfterSuccessfulRead(t *testing.T) {
	want := errors.New("close failed")
	sha, size, err := streamObject(context.Background(), func(context.Context, string, string, minio.GetObjectOptions) (io.ReadCloser, error) {
		return &closeErrorReadCloser{reader: bytes.NewReader([]byte("payload")), closeErr: want}, nil
	}, "verified", "key")
	if !errors.Is(err, want) || sha != "" || size != int64(len("payload")) {
		t.Fatalf("sha=%q size=%d err=%v, want close error after successful read", sha, size, err)
	}
}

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
	}, getObject: func(context.Context, string, string, minio.GetObjectOptions) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(payload)), nil
	}}
	objects, err := store.ListVerified(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 1 || !objects[0].Valid || objects[0].SHA256 != sha || objects[0].ActualSHA256 != sha || objects[0].Size != int64(len(payload)) || objects[0].MediaType != "application/pdf" {
		t.Fatalf("verified metadata = %+v", objects)
	}
}

func TestListVerifiedTraversesBeyondLegacyLimit(t *testing.T) {
	store := &Store{verifiedBucket: "verified", listObjects: func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 1001)
		for i := 0; i < 1001; i++ {
			out <- minio.ObjectInfo{Key: "object-" + strconv.Itoa(i), Size: 1}
		}
		close(out)
		return out
	}}
	objects, err := store.ListVerified(context.Background(), 1000)
	if err != nil || len(objects) != 1001 {
		t.Fatalf("objects=%d err=%v, want complete traversal", len(objects), err)
	}
}

func TestListVerifiedReportsContentMismatchWithoutAdopting(t *testing.T) {
	payload := []byte("verified")
	sum := sha256.Sum256(payload)
	key := VerifiedKey(hex.EncodeToString(sum[:]))
	store := &Store{verifiedBucket: "verified", listObjects: func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 1)
		out <- minio.ObjectInfo{Key: key, Size: int64(len(payload))}
		close(out)
		return out
	}, statObject: func(context.Context, string, string, minio.StatObjectOptions) (minio.ObjectInfo, error) {
		return minio.ObjectInfo{Key: key, Size: int64(len(payload)), ContentType: "application/pdf"}, nil
	}, getObject: func(context.Context, string, string, minio.GetObjectOptions) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader([]byte("tampered"))), nil
	}}
	objects, err := store.ListVerified(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 1 || objects[0].Valid || objects[0].ActualSHA256 == objects[0].SHA256 || objects[0].ValidationErr == "" {
		t.Fatalf("mismatch metadata = %+v", objects)
	}
}

type blockingReadCloser struct {
	closed     chan struct{}
	once       sync.Once
	closeCalls int32
	closeErr   error
}

func (r *blockingReadCloser) Read([]byte) (int, error) {
	<-r.closed
	return 0, io.ErrClosedPipe
}

func (r *blockingReadCloser) Close() error {
	atomic.AddInt32(&r.closeCalls, 1)
	r.once.Do(func() { close(r.closed) })
	return r.closeErr
}

func TestStreamObjectCancellationClosesReader(t *testing.T) {
	for i := 0; i < 100; i++ {
		reader := &blockingReadCloser{closed: make(chan struct{})}
		ctx, cancel := context.WithCancel(context.Background())
		started := make(chan struct{})
		done := make(chan struct{})
		go func() {
			_, _, _ = streamObject(ctx, func(context.Context, string, string, minio.GetObjectOptions) (io.ReadCloser, error) {
				close(started)
				return reader, nil
			}, "verified", "key")
			close(done)
		}()
		<-started
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("stream did not stop after cancellation")
		}
		if atomic.LoadInt32(&reader.closeCalls) != 1 {
			t.Fatalf("reader close calls = %d, want one", reader.closeCalls)
		}
	}
}

func TestStreamObjectCancellationErrorTakesPrecedenceOverCloseError(t *testing.T) {
	closeErr := errors.New("close failed during cancellation")
	reader := &blockingReadCloser{closed: make(chan struct{}), closeErr: closeErr}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, _, err := streamObject(ctx, func(context.Context, string, string, minio.GetObjectOptions) (io.ReadCloser, error) {
			close(started)
			return reader, nil
		}, "verified", "key")
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || errors.Is(err, closeErr) {
		t.Fatalf("cancellation error = %v, want context canceled", err)
	}
}

func TestListVerifiedAcceptsCompatibilityLimitWithoutTruncation(t *testing.T) {
	store := &Store{verifiedBucket: "verified", listObjects: func(context.Context, string, minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 1)
		out <- minio.ObjectInfo{Key: "one"}
		close(out)
		return out
	}}
	items, err := store.ListVerified(context.Background(), 0)
	if err != nil || len(items) != 1 {
		t.Fatalf("items=%d err=%v", len(items), err)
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

func TestListVerifiedTraversesEveryObjectWhenEveryStatFails(t *testing.T) {
	closed := make(chan struct{})
	store := &Store{verifiedBucket: "verified", listObjects: func(ctx context.Context, _ string, _ minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo)
		go func() {
			defer close(out)
			defer close(closed)
			for i := 0; i < 100; i++ {
				select {
				case out <- minio.ObjectInfo{Key: "sha256/failure"}:
				case <-ctx.Done():
					return
				}
			}
		}()
		return out
	}, statObject: func(context.Context, string, string, minio.StatObjectOptions) (minio.ObjectInfo, error) {
		return minio.ObjectInfo{}, errors.New("stat failed")
	}}
	items, err := store.ListVerified(context.Background(), 3)
	if err != nil || len(items) != 100 {
		t.Fatalf("items=%d err=%v, want every entry", len(items), err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("producer was not drained after stat failures reached limit")
	}
}

func TestListVerifiedIgnoresDerivedCancellationAfterLimit(t *testing.T) {
	store := &Store{verifiedBucket: "verified", listObjects: func(ctx context.Context, _ string, _ minio.ListObjectsOptions) <-chan minio.ObjectInfo {
		out := make(chan minio.ObjectInfo, 3)
		go func() {
			defer close(out)
			out <- minio.ObjectInfo{Key: "one"}
			out <- minio.ObjectInfo{Key: "two"}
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
