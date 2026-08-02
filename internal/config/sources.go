package config

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
	"trading-analyze/internal/domain"
)

var (
	ErrDisallowedSource  = errors.New("source is not first-party")
	ErrDuplicateSourceID = errors.New("duplicate source id")
	ErrDuplicateTicker   = errors.New("duplicate issuer ticker")
	ErrUnknownAdapter    = errors.New("unknown source adapter")
	ErrUnknownCadence    = errors.New("unknown source cadence")
	ErrInvalidSourceURL  = errors.New("invalid source URL")
	ErrInvalidSource     = errors.New("invalid source")
	ErrMultipleDocuments = errors.New("source configuration must contain one YAML document")
)

type sourceFile struct {
	Sources []sourceInput `yaml:"sources"`
}

type sourceInput struct {
	ID                   string   `yaml:"id"`
	Ticker               string   `yaml:"ticker"`
	OwnerKind            string   `yaml:"owner_kind"`
	Name                 string   `yaml:"name"`
	SeedURL              string   `yaml:"seed_url"`
	AdapterKind          string   `yaml:"adapter_kind"`
	Cadence              string   `yaml:"cadence"`
	AllowedArtifactHosts []string `yaml:"allowed_artifact_hosts"`
}

func LoadSources(path string) ([]domain.Source, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeSources(body)
}

func decodeSources(body []byte) ([]domain.Source, error) {
	decoder := yaml.NewDecoder(strings.NewReader(string(body)))
	decoder.KnownFields(true)
	var input sourceFile
	if err := decoder.Decode(&input); err != nil {
		return nil, fmt.Errorf("decode sources: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, ErrMultipleDocuments
		}
		return nil, fmt.Errorf("decode sources: %w", err)
	}
	if len(input.Sources) == 0 {
		return nil, fmt.Errorf("%w: no sources", ErrInvalidSource)
	}

	result := make([]domain.Source, 0, len(input.Sources))
	seenIDs := make(map[string]struct{}, len(input.Sources))
	seenTickers := make(map[string]struct{})
	for _, raw := range input.Sources {
		source, err := normalizeSource(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seenIDs[source.ID]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateSourceID, source.ID)
		}
		seenIDs[source.ID] = struct{}{}
		if source.OwnerKind == domain.SourceIssuerIR {
			if _, exists := seenTickers[source.Ticker]; exists {
				return nil, fmt.Errorf("%w: %s", ErrDuplicateTicker, source.Ticker)
			}
			seenTickers[source.Ticker] = struct{}{}
		}
		result = append(result, source)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func normalizeSource(raw sourceInput) (domain.Source, error) {
	id := strings.TrimSpace(raw.ID)
	name := strings.TrimSpace(raw.Name)
	if id == "" || name == "" {
		return domain.Source{}, fmt.Errorf("%w: id and name are required", ErrInvalidSource)
	}
	owner := domain.SourceKind(strings.TrimSpace(raw.OwnerKind))
	if owner != domain.SourceExchange && owner != domain.SourceIssuerIR && owner != domain.SourceRegulator && owner != domain.SourceDepository {
		return domain.Source{}, fmt.Errorf("%w: owner_kind %q", ErrInvalidSource, raw.OwnerKind)
	}
	adapter := domain.AdapterKind(strings.TrimSpace(raw.AdapterKind))
	if adapter != domain.AdapterHOSEDisclosures && adapter != domain.AdapterHTML && adapter != domain.AdapterBrowser {
		return domain.Source{}, fmt.Errorf("%w: %s", ErrUnknownAdapter, raw.AdapterKind)
	}
	cadence := strings.TrimSpace(raw.Cadence)
	if cadence != "daily" && cadence != "weekly" {
		return domain.Source{}, fmt.Errorf("%w: %s", ErrUnknownCadence, raw.Cadence)
	}
	seed, err := url.Parse(strings.TrimSpace(raw.SeedURL))
	if err != nil || seed.Scheme != "https" || seed.Hostname() == "" || seed.User != nil {
		return domain.Source{}, fmt.Errorf("%w: %q", ErrInvalidSourceURL, raw.SeedURL)
	}
	seedHost := normalizeHost(seed.Hostname())
	seedDomain := registrableDomain(seedHost)
	if isAggregatorDomain(seedHost) {
		return domain.Source{}, fmt.Errorf("%w: seed host %s", ErrDisallowedSource, seedHost)
	}
	if len(raw.AllowedArtifactHosts) == 0 {
		return domain.Source{}, fmt.Errorf("%w: artifact allowlist is empty", ErrInvalidSource)
	}
	allowed := make([]string, 0, len(raw.AllowedArtifactHosts))
	seenHosts := map[string]struct{}{}
	for _, value := range raw.AllowedArtifactHosts {
		host := normalizeHost(value)
		if host == "" || strings.ContainsAny(host, "/:@") || registrableDomain(host) != seedDomain || isAggregatorDomain(host) {
			return domain.Source{}, fmt.Errorf("%w: artifact host %q", ErrDisallowedSource, value)
		}
		if _, exists := seenHosts[host]; !exists {
			seenHosts[host] = struct{}{}
			allowed = append(allowed, host)
		}
	}
	if owner == domain.SourceIssuerIR {
		ticker := strings.ToUpper(strings.TrimSpace(raw.Ticker))
		if ticker == "" {
			return domain.Source{}, fmt.Errorf("%w: issuer_ir ticker is required", ErrInvalidSource)
		}
		if _, exists := seenHosts[seedHost]; !exists {
			return domain.Source{}, fmt.Errorf("%w: seed host absent from allowlist", ErrInvalidSource)
		}
		raw.Ticker = ticker
	} else if strings.TrimSpace(raw.Ticker) != "" {
		return domain.Source{}, fmt.Errorf("%w: non-issuer source cannot have ticker", ErrInvalidSource)
	}
	sort.Strings(allowed)
	return domain.Source{ID: id, Ticker: strings.ToUpper(strings.TrimSpace(raw.Ticker)), OwnerKind: owner, Name: name, SeedURL: strings.TrimSpace(raw.SeedURL), AdapterKind: adapter, Cadence: cadence, AllowedArtifactHosts: allowed, Enabled: true}, nil
}

func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

func registrableDomain(host string) string {
	parts := strings.Split(normalizeHost(host), ".")
	if len(parts) < 2 {
		return normalizeHost(host)
	}
	lastTwo := strings.Join(parts[len(parts)-2:], ".")
	if lastTwo == "com.vn" || lastTwo == "net.vn" || lastTwo == "org.vn" || lastTwo == "gov.vn" {
		if len(parts) >= 3 {
			return strings.Join(parts[len(parts)-3:], ".")
		}
	}
	return lastTwo
}

var aggregatorDomains = map[string]struct{}{
	"cafef.vn": {}, "vietstock.vn": {}, "fireant.vn": {}, "stockbiz.vn": {}, "24hmoney.vn": {},
}

func isAggregatorDomain(host string) bool {
	host = normalizeHost(host)
	_, exists := aggregatorDomains[registrableDomain(host)]
	return exists
}
