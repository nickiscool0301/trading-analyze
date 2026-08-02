package universe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/validate"
)

var (
	ErrExpectedThirtyMembers = errors.New("VN30 snapshot must contain exactly 30 unique members")
	ErrDuplicateTicker       = errors.New("duplicate normalized ticker")
	ErrInvalidName           = errors.New("universe name must be VN30")
	ErrInvalidMember         = errors.New("universe member requires ticker, legal name, and venue")
	ErrInvalidEffectiveRange = errors.New("invalid universe effective range")
	ErrEvidenceURL           = errors.New("evidence URL must use HTTPS")
	ErrNonCanonicalSnapshot  = errors.New("non-canonical universe snapshot is not allowed for production")
	ErrNonCanonicalInput     = errors.New("non-canonical universe input requires --allow-noncanonical")
	ErrUniverseConflict      = domain.ErrUniverseConflict
	ErrIssuerCardinality     = domain.ErrUniverseCardinality
)

type Fetcher interface {
	Get(context.Context, string) (fetch.Response, error)
}
type Validator interface {
	Validate(context.Context, io.Reader) (validate.Result, error)
}
type ObjectStore interface {
	PutVerified(context.Context, validate.Result) (string, error)
}
type Repository interface {
	SyncUniverse(context.Context, domain.UniverseSnapshot) (domain.UniverseSnapshot, error)
	UpsertStoredObject(context.Context, domain.StoredObject) (domain.StoredObject, error)
}

type Service struct {
	fetcher   Fetcher
	validator Validator
	objects   ObjectStore
	repo      Repository
}

func New(fetcher Fetcher, validator Validator, objects ObjectStore, repo Repository) *Service {
	return &Service{fetcher: fetcher, validator: validator, objects: objects, repo: repo}
}

func (s *Service) Sync(ctx context.Context, input Input) (domain.UniverseSnapshot, error) {
	members, err := normalizeAndValidate(input)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	response, err := s.fetcher.Get(ctx, input.EvidenceURL)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	if response.Body == nil {
		return domain.UniverseSnapshot{}, errors.New("evidence response has nil body")
	}
	verified, validateErr := s.validateAndClose(ctx, response.Body)
	if validateErr != nil {
		return domain.UniverseSnapshot{}, validateErr
	}
	if err := verifiedIntegrity(verified); err != nil {
		return domain.UniverseSnapshot{}, err
	}
	key, err := s.objects.PutVerified(ctx, verified)
	if err != nil {
		return domain.UniverseSnapshot{}, fmt.Errorf("store verified evidence: %w", err)
	}
	if strings.TrimSpace(key) == "" {
		return domain.UniverseSnapshot{}, errors.New("store verified evidence: empty object key")
	}
	if _, err := s.repo.UpsertStoredObject(ctx, domain.StoredObject{SHA256: verified.SHA256, MediaType: verified.MediaType, ByteLength: verified.ByteLength, ObjectKey: key, ScanStatus: "clean", Metadata: map[string]any{"kind": "universe_snapshot_evidence"}}); err != nil {
		return domain.UniverseSnapshot{}, fmt.Errorf("persist verified evidence metadata: %w", err)
	}
	snapshot := domain.UniverseSnapshot{Name: input.Name, AnnouncedAt: input.AnnouncedAt, EffectiveFrom: input.EffectiveFrom, EffectiveTo: input.EffectiveTo, EvidenceURL: input.EvidenceURL, EvidenceSHA256: verified.SHA256, EvidenceObjectKey: key, Canonical: input.Canonical, Members: members}
	stored, err := s.repo.SyncUniverse(ctx, snapshot)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	if err := validateIssuerCardinality(stored.Members); err != nil {
		return domain.UniverseSnapshot{}, err
	}
	return stored, nil
}

func validateIssuerCardinality(members []domain.Issuer) error {
	if len(members) != 30 {
		return ErrIssuerCardinality
	}
	seen := make(map[string]struct{}, len(members))
	for _, member := range members {
		if member.ID == "" {
			return ErrIssuerCardinality
		}
		if _, exists := seen[member.ID]; exists {
			return ErrIssuerCardinality
		}
		seen[member.ID] = struct{}{}
	}
	return nil
}

func (s *Service) validateAndClose(ctx context.Context, body io.ReadCloser) (validate.Result, error) {
	result, validationErr := s.validator.Validate(ctx, body)
	closeErr := body.Close()
	if validationErr != nil {
		return validate.Result{}, errors.Join(validationErr, closeErr)
	}
	if closeErr != nil {
		return validate.Result{}, closeErr
	}
	return result, nil
}

func normalizeAndValidate(input Input) ([]domain.Issuer, error) {
	if input.Name != "VN30" {
		return nil, ErrInvalidName
	}
	if len(input.Members) != 30 {
		return nil, ErrExpectedThirtyMembers
	}
	if input.AnnouncedAt.IsZero() || input.EffectiveFrom.IsZero() || input.AnnouncedAt.After(input.EffectiveFrom) {
		return nil, ErrInvalidEffectiveRange
	}
	if input.EffectiveTo != nil && input.EffectiveTo.Before(input.EffectiveFrom) {
		return nil, ErrInvalidEffectiveRange
	}
	u, err := url.Parse(strings.TrimSpace(input.EvidenceURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, ErrEvidenceURL
	}
	members := make([]domain.Issuer, 0, len(input.Members))
	seen := make(map[string]struct{}, len(input.Members))
	for _, member := range input.Members {
		ticker := strings.ToUpper(strings.TrimSpace(member.Ticker))
		legalName, venue := strings.TrimSpace(member.LegalName), strings.TrimSpace(member.Venue)
		if ticker == "" || legalName == "" || venue == "" {
			return nil, ErrInvalidMember
		}
		if _, exists := seen[ticker]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateTicker, ticker)
		}
		seen[ticker] = struct{}{}
		members = append(members, domain.Issuer{Ticker: ticker, LegalName: legalName, Venue: venue})
	}
	return members, nil
}

func verifiedIntegrity(result validate.Result) error {
	if result.SHA256 == "" || result.ByteLength <= 0 || result.ByteLength != int64(len(result.Bytes)) {
		return errors.New("invalid verified evidence result")
	}
	sum := sha256.Sum256(result.Bytes)
	if hex.EncodeToString(sum[:]) != result.SHA256 {
		return errors.New("verified evidence hash mismatch")
	}
	return nil
}

func ValidateForProduction(snapshot domain.UniverseSnapshot) error {
	if !snapshot.Canonical {
		return ErrNonCanonicalSnapshot
	}
	return nil
}
