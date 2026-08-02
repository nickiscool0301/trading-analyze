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
}
