package universe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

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

type jsonValidator interface {
	ValidateJSON(context.Context, io.Reader) (validate.Result, error)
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
	_, err := normalizeAndValidate(input)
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
	return s.syncEvidence(ctx, input, response.Body)
}

// SyncHOSEVN30 fetches the current administrator-maintained VN30 membership
// and stores the paginated API responses as canonical evidence.
func (s *Service) SyncHOSEVN30(ctx context.Context, announcedAt, effectiveFrom time.Time) (domain.UniverseSnapshot, error) {
	index, err := FetchHOSEVN30(ctx, s.fetcher)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	return s.syncEvidence(ctx, Input{
		Name:           "VN30",
		AnnouncedAt:    announcedAt,
		EffectiveFrom:  effectiveFrom,
		EvidenceURL:    index.EvidenceURL,
		EvidenceFormat: "hose_vn30_json",
		Canonical:      true,
		Members:        index.Members,
	}, io.NopCloser(bytes.NewReader(index.Evidence)))
}

func (s *Service) syncEvidence(ctx context.Context, input Input, body io.ReadCloser) (domain.UniverseSnapshot, error) {
	members, err := normalizeAndValidate(input)
	if err != nil {
		return domain.UniverseSnapshot{}, err
	}
	if input.EvidenceFormat == "hose_vn30_json" {
		validator, ok := s.validator.(jsonValidator)
		if !ok {
			return domain.UniverseSnapshot{}, errors.New("JSON evidence validator is not configured")
		}
		verified, validateErr := s.validateJSONAndClose(ctx, validator, body)
		if validateErr != nil {
			return domain.UniverseSnapshot{}, validateErr
		}
		if err := validateHOSEVN30Evidence(verified.Bytes, input.Members); err != nil {
			return domain.UniverseSnapshot{}, err
		}
		return s.persistEvidence(ctx, input, members, verified)
	}
	verified, validateErr := s.validateAndClose(ctx, body)
	if validateErr != nil {
		return domain.UniverseSnapshot{}, validateErr
	}
	return s.persistEvidence(ctx, input, members, verified)
}

func (s *Service) persistEvidence(ctx context.Context, input Input, members []domain.Issuer, verified validate.Result) (domain.UniverseSnapshot, error) {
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

func (s *Service) validateJSONAndClose(ctx context.Context, validator jsonValidator, body io.ReadCloser) (validate.Result, error) {
	result, validationErr := validator.ValidateJSON(ctx, body)
	closeErr := body.Close()
	if validationErr != nil {
		return validate.Result{}, errors.Join(validationErr, closeErr)
	}
	if closeErr != nil {
		return validate.Result{}, closeErr
	}
	return result, nil
}

func validateHOSEVN30Evidence(raw []byte, members []MemberInput) error {
	var evidence hoseIndexEvidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return fmt.Errorf("decode HOSE VN30 evidence manifest: %w", err)
	}
	if evidence.Index != "VN30" || evidence.SourceURL != hoseVN30IndexURL || len(evidence.Pages) == 0 {
		return errors.New("invalid HOSE VN30 evidence manifest")
	}
	seen := make(map[string]struct{}, len(members))
	for _, pageRaw := range evidence.Pages {
		var page hoseIndexPage
		if err := json.Unmarshal(pageRaw, &page); err != nil {
			return fmt.Errorf("decode HOSE VN30 evidence page: %w", err)
		}
		for _, item := range page.Data.List {
			seen[item.Code] = struct{}{}
		}
	}
	if len(seen) != len(members) {
		return fmt.Errorf("HOSE VN30 evidence contains %d tickers, input contains %d", len(seen), len(members))
	}
	for _, member := range members {
		if _, ok := seen[member.Ticker]; !ok {
			return fmt.Errorf("HOSE VN30 evidence is missing ticker %s", member.Ticker)
		}
	}
	return nil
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
