package validate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

var (
	ErrUnsupportedContent = errors.New("unsupported content")
	ErrTooLarge           = errors.New("document is too large")
	ErrInfected           = errors.New("document is infected")
	ErrScan               = errors.New("scanner error")
)

type ScanStatus int

const (
	ScanClean ScanStatus = iota
	ScanInfected
	ScanError
)

type Scanner interface {
	Scan(context.Context, io.Reader) (ScanStatus, error)
}

type Result struct {
	SHA256     string
	MediaType  string
	ByteLength int64
	Bytes      []byte
}

type Rejected struct {
	SHA256           string
	ByteLength       int64
	Bytes            []byte
	SafeToQuarantine bool
	Reason           string
}

func (r Rejected) Error() string { return "rejected document: " + r.Reason }

type validationError struct {
	cause    error
	rejected Rejected
}

func (e *validationError) Error() string { return e.cause.Error() }

func (e *validationError) Unwrap() []error { return []error{e.cause, e.rejected} }

type Validator struct {
	maxBytes int64
	scanner  Scanner
}

func New(maxBytes int64, scanner Scanner) Validator {
	return Validator{maxBytes: maxBytes, scanner: scanner}
}

func (v Validator) Validate(ctx context.Context, r io.Reader) (Result, error) {
	payload, err := io.ReadAll(io.LimitReader(r, v.maxBytes+1))
	if err != nil {
		return Result{}, err
	}
	rejected := rejectedFor(payload, false, "")
	if int64(len(payload)) > v.maxBytes {
		rejected.Reason = ErrTooLarge.Error()
		return Result{}, &validationError{cause: ErrTooLarge, rejected: rejected}
	}
	mediaType, err := detectPDFOrZIP(payload)
	if err != nil {
		rejected.SafeToQuarantine = true
		rejected.Reason = err.Error()
		return Result{}, &validationError{cause: err, rejected: rejected}
	}
	// Scan only receives an in-memory reader, so upstream input cannot block during scanning.
	status, scanErr := v.scanner.Scan(ctx, bytes.NewReader(payload))
	if scanErr != nil || status == ScanError {
		rejected.Reason = ErrScan.Error()
		if scanErr == nil {
			scanErr = ErrScan
		}
		return Result{}, &validationError{cause: fmt.Errorf("scan: %w", scanErr), rejected: rejected}
	}
	if status != ScanClean {
		rejected.Reason = ErrInfected.Error()
		return Result{}, &validationError{cause: ErrInfected, rejected: rejected}
	}
	sum := sha256.Sum256(payload)
	return Result{
		SHA256:     hex.EncodeToString(sum[:]),
		MediaType:  mediaType,
		ByteLength: int64(len(payload)),
		Bytes:      payload,
	}, nil
}

// ValidateJSON validates small machine-readable evidence manifests with the
// same size, malware, and hashing guarantees as report artifacts.
func (v Validator) ValidateJSON(ctx context.Context, r io.Reader) (Result, error) {
	payload, err := io.ReadAll(io.LimitReader(r, v.maxBytes+1))
	if err != nil {
		return Result{}, err
	}
	rejected := rejectedFor(payload, false, "")
	if int64(len(payload)) > v.maxBytes {
		rejected.Reason = ErrTooLarge.Error()
		return Result{}, &validationError{cause: ErrTooLarge, rejected: rejected}
	}
	if !json.Valid(payload) {
		rejected.Reason = ErrUnsupportedContent.Error()
		return Result{}, &validationError{cause: ErrUnsupportedContent, rejected: rejected}
	}
	status, scanErr := v.scanner.Scan(ctx, bytes.NewReader(payload))
	if scanErr != nil || status == ScanError {
		rejected.Reason = ErrScan.Error()
		if scanErr == nil {
			scanErr = ErrScan
		}
		return Result{}, &validationError{cause: fmt.Errorf("scan: %w", scanErr), rejected: rejected}
	}
	if status != ScanClean {
		rejected.Reason = ErrInfected.Error()
		return Result{}, &validationError{cause: ErrInfected, rejected: rejected}
	}
	sum := sha256.Sum256(payload)
	return Result{SHA256: hex.EncodeToString(sum[:]), MediaType: "application/json", ByteLength: int64(len(payload)), Bytes: payload}, nil
}

func rejectedFor(payload []byte, safe bool, reason string) Rejected {
	sum := sha256.Sum256(payload)
	return Rejected{
		SHA256:           hex.EncodeToString(sum[:]),
		ByteLength:       int64(len(payload)),
		Bytes:            payload,
		SafeToQuarantine: safe,
		Reason:           reason,
	}
}

func detectPDFOrZIP(payload []byte) (string, error) {
	switch {
	case bytes.HasPrefix(payload, []byte("%PDF-")):
		return "application/pdf", nil
	case bytes.HasPrefix(payload, []byte("PK\x03\x04")), bytes.HasPrefix(payload, []byte("PK\x05\x06")):
		return "application/zip", nil
	default:
		return "", ErrUnsupportedContent
	}
}
