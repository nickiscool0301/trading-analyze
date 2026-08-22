package validate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

type scannerStub struct {
	status ScanStatus
	err    error
}

func (s scannerStub) Scan(context.Context, io.Reader) (ScanStatus, error) {
	return s.status, s.err
}

func TestValidatorAcceptsCleanPDFAndHashesBytes(t *testing.T) {
	payload := []byte("%PDF-1.7 financial report")
	v := New(100<<20, scannerStub{status: ScanClean})
	result, err := v.Validate(context.Background(), bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if result.MediaType != "application/pdf" || result.ByteLength != int64(len(payload)) {
		t.Fatalf("unexpected result: %+v", result)
	}
	want := fmt.Sprintf("%x", sha256.Sum256(payload))
	if result.SHA256 != want {
		t.Fatalf("sha = %s, want %s", result.SHA256, want)
	}
}

func TestValidatorAcceptsCleanJSONEvidence(t *testing.T) {
	scanner := scannerStub{status: ScanClean}
	v := New(1024, scanner)
	result, err := v.ValidateJSON(context.Background(), strings.NewReader(`{"members":["ACB"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.MediaType != "application/json" || result.ByteLength == 0 {
		t.Fatalf("result = %#v", result)
	}
}

func TestValidatorAcceptsZIP(t *testing.T) {
	v := New(100<<20, scannerStub{status: ScanClean})
	result, err := v.Validate(context.Background(), bytes.NewReader([]byte("PK\x03\x04archive")))
	if err != nil {
		t.Fatal(err)
	}
	if result.MediaType != "application/zip" {
		t.Fatalf("media type = %s, want application/zip", result.MediaType)
	}
}

func TestValidatorRejectsHTMLWithSafeRejectedRecord(t *testing.T) {
	payload := []byte("<html>blocked</html>")
	v := New(100<<20, scannerStub{status: ScanClean})
	_, err := v.Validate(context.Background(), bytes.NewReader(payload))
	if !errors.Is(err, ErrUnsupportedContent) {
		t.Fatalf("got %v", err)
	}
	var rejected Rejected
	if !errors.As(err, &rejected) {
		t.Fatalf("error %T does not expose Rejected", err)
	}
	if !rejected.SafeToQuarantine || !bytes.Equal(rejected.Bytes, payload) {
		t.Fatalf("unexpected rejected record: %+v", rejected)
	}
}

func TestValidatorRejectsOversizedPayload(t *testing.T) {
	payload := []byte("%PDF-1.7 too large")
	v := New(int64(len(payload)-1), scannerStub{status: ScanClean})
	_, err := v.Validate(context.Background(), bytes.NewReader(payload))
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
}

func TestValidatorRejectsInfectedPayloadWithoutSafeQuarantine(t *testing.T) {
	payload := []byte("%PDF-1.7 bytes")
	v := New(100<<20, scannerStub{status: ScanInfected})
	_, err := v.Validate(context.Background(), bytes.NewReader(payload))
	if !errors.Is(err, ErrInfected) {
		t.Fatalf("got %v", err)
	}
	var rejected Rejected
	if !errors.As(err, &rejected) {
		t.Fatalf("error %T does not expose Rejected", err)
	}
	if rejected.SafeToQuarantine {
		t.Fatalf("infected payload marked safe: %+v", rejected)
	}
}

func TestValidatorRejectsScannerErrorWithoutSafeQuarantine(t *testing.T) {
	v := New(100<<20, scannerStub{status: ScanError, err: errors.New("scanner unavailable")})
	_, err := v.Validate(context.Background(), strings.NewReader("%PDF-1.7 bytes"))
	if err == nil || !strings.Contains(err.Error(), "scan:") {
		t.Fatalf("unexpected error: %v", err)
	}
	var rejected Rejected
	if !errors.As(err, &rejected) || rejected.SafeToQuarantine {
		t.Fatalf("unexpected rejected record: %+v", rejected)
	}
}

func TestValidatorRejectsExplicitScannerErrorStatusWithoutSafeQuarantine(t *testing.T) {
	v := New(100<<20, scannerStub{status: ScanError})
	_, err := v.Validate(context.Background(), strings.NewReader("%PDF-1.7 bytes"))
	if !errors.Is(err, ErrScan) {
		t.Fatalf("got %v", err)
	}
	var rejected Rejected
	if !errors.As(err, &rejected) || rejected.SafeToQuarantine {
		t.Fatalf("unexpected rejected record: %+v", rejected)
	}
}
