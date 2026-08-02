package app

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestCleanupIsIdempotentAndJoinsErrors(t *testing.T) {
	first, second := errors.New("first"), errors.New("second")
	calls := 0
	closer := &cleanup{fn: func() error { calls++; return errors.Join(first, second) }}
	if err := closer.Close(); !errors.Is(err, first) || !errors.Is(err, second) {
		t.Fatalf("err = %v", err)
	}
	if err := closer.Close(); err == nil || calls != 1 {
		t.Fatalf("second close = %v calls=%d", err, calls)
	}
}

func TestLoggerRedactsSecretsURLsAndBytes(t *testing.T) {
	var output bytes.Buffer
	NewLogger(&output).Info("download", "url", "https://user:pass@example.test/report.pdf?token=secret", "bytes", []byte("pdf"))
	if strings.Contains(output.String(), "pass") || strings.Contains(output.String(), "token=secret") || strings.Contains(output.String(), "pdf\"") {
		t.Fatalf("log leaked secret: %s", output.String())
	}
}

func TestLoggerRedactsCredentialKeyVariants(t *testing.T) {
	var output bytes.Buffer
	NewLogger(&output).Info("credentials", "access_token", "access-value", "Authorization", "auth-value", "secret_key", "secret-value")
	for _, value := range []string{"access-value", "auth-value", "secret-value"} {
		if strings.Contains(output.String(), value) {
			t.Fatalf("log leaked %q: %s", value, output.String())
		}
	}
}
