package object

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"trading-analyze/internal/testutil"
	"trading-analyze/internal/validate"
)

func TestVerifiedKeyGuardsMalformedHashes(t *testing.T) {
	for _, hash := range []string{"", "a", "not-a-sha256"} {
		if key := VerifiedKey(hash); key != "" {
			t.Fatalf("VerifiedKey(%q) = %q, want empty key", hash, key)
		}
	}
}

func TestPutQuarantineRejectsUnsafePayloadBeforeStorage(t *testing.T) {
	store := &Store{}
	_, err := store.PutQuarantine(context.Background(), validate.Rejected{SHA256: strings.Repeat("a", 64), Bytes: []byte("unsafe"), ByteLength: 6})
	if err == nil {
		t.Fatal("PutQuarantine accepted an unsafe payload")
	}
}

func TestPutVerifiedRejectsHashAndByteLengthMismatchesBeforeStorage(t *testing.T) {
	store := &Store{}
	payload := []byte("%PDF-1.7 immutable")
	validHash := fmt.Sprintf("%x", sha256.Sum256(payload))
	for _, test := range []struct {
		name   string
		result validate.Result
	}{
		{name: "hash", result: validate.Result{SHA256: strings.Repeat("a", 64), MediaType: "application/pdf", ByteLength: int64(len(payload)), Bytes: payload}},
		{name: "byte length", result: validate.Result{SHA256: validHash, MediaType: "application/pdf", ByteLength: int64(len(payload) + 1), Bytes: payload}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.PutVerified(context.Background(), test.result); err == nil {
				t.Fatal("PutVerified accepted mismatched content metadata")
			}
		})
	}
}

func TestPutQuarantineRejectsHashAndByteLengthMismatchesBeforeStorage(t *testing.T) {
	store := &Store{}
	payload := []byte("safe diagnostic payload")
	validHash := fmt.Sprintf("%x", sha256.Sum256(payload))
	for _, test := range []struct {
		name     string
		rejected validate.Rejected
	}{
		{name: "hash", rejected: validate.Rejected{SHA256: strings.Repeat("a", 64), ByteLength: int64(len(payload)), Bytes: payload, SafeToQuarantine: true}},
		{name: "byte length", rejected: validate.Rejected{SHA256: validHash, ByteLength: int64(len(payload) + 1), Bytes: payload, SafeToQuarantine: true}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := store.PutQuarantine(context.Background(), test.rejected); err == nil {
				t.Fatal("PutQuarantine accepted mismatched content metadata")
			}
		})
	}
}

func TestMinIOVerifiedWritesAreIdempotentAndSeparatedFromQuarantine(t *testing.T) {
	client, endpoint := testutil.NewMinIO(t)
	store, err := NewWithClient(context.Background(), client, "verified", "quarantine")
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("%PDF-1.7 immutable")
	hash := fmt.Sprintf("%x", sha256.Sum256(payload))
	result := validate.Result{SHA256: hash, MediaType: "application/pdf", ByteLength: int64(len(payload)), Bytes: payload}
	first, err := store.PutVerified(context.Background(), result)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.PutVerified(context.Background(), result)
	if err != nil || first != second {
		t.Fatalf("keys: %q %q, err=%v", first, second, err)
	}
	if !strings.HasPrefix(first, "sha256/") || strings.Contains(first, "quarantine") {
		t.Fatalf("unexpected verified key %q from %s", first, endpoint)
	}
	exists, err := store.Exists(context.Background(), store.VerifiedBucket(), first)
	if err != nil || !exists {
		t.Fatalf("verified exists=%v err=%v", exists, err)
	}

	quarantine := validate.Rejected{SHA256: hash, ByteLength: int64(len(payload)), Bytes: bytes.Clone(payload), SafeToQuarantine: true, Reason: "unsupported"}
	quarantineKey, err := store.PutQuarantine(context.Background(), quarantine)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(quarantineKey, "quarantine/") || quarantineKey == first {
		t.Fatalf("unexpected quarantine key %q", quarantineKey)
	}
	verifiedExists, err := store.Exists(context.Background(), store.VerifiedBucket(), quarantineKey)
	if err != nil {
		t.Fatal(err)
	}
	if verifiedExists {
		t.Fatalf("quarantine key appeared in verified bucket: %q", quarantineKey)
	}
	notFound, err := store.Exists(context.Background(), store.VerifiedBucket(), "missing/object")
	if err != nil || notFound {
		t.Fatalf("missing object exists=%v err=%v", notFound, err)
	}
	if err := store.Delete(context.Background(), store.VerifiedBucket(), first); err != nil {
		t.Fatal(err)
	}
	deleted, err := store.Exists(context.Background(), store.VerifiedBucket(), first)
	if err != nil || deleted {
		t.Fatalf("deleted object exists=%v err=%v", deleted, err)
	}
}
