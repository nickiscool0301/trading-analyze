package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"sort"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
	"gopkg.in/yaml.v3"
	"trading-analyze/internal/domain"
)

var (
	ErrDisallowedSource      = errors.New("source is not first-party")
	ErrDuplicateSourceID     = errors.New("duplicate source id")
	ErrDuplicateSourceRecord = errors.New("duplicate equivalent source record")
	ErrUnknownAdapter        = errors.New("unknown source adapter")
	ErrUnknownCadence        = errors.New("unknown source cadence")
	ErrInvalidSourceURL      = errors.New("invalid source URL")
	ErrInvalidSource         = errors.New("invalid source")
	ErrMultipleDocuments     = errors.New("source configuration must contain one YAML document")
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
	seenRecords := make(map[string]struct{}, len(input.Sources))
	for _, raw := range input.Sources {
		source, err := normalizeSource(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seenIDs[source.ID]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateSourceID, source.ID)
		}
		seenIDs[source.ID] = struct{}{}
		recordKey := sourceRecordKey(source)
		if _, exists := seenRecords[recordKey]; exists {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateSourceRecord, source.ID)
		}
		seenRecords[recordKey] = struct{}{}
		result = append(result, source)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result, nil
}

func sourceRecordKey(source domain.Source) string {
	seedURL := source.SeedURL
	if canonical, err := canonicalSeedURL(seedURL); err == nil {
		seedURL = canonical
	}
	return strings.Join([]string{
		string(source.OwnerKind), source.Ticker, source.Name, seedURL,
		string(source.AdapterKind), source.Cadence, strings.Join(source.AllowedArtifactHosts, ","),
	}, "\x00")
}

func canonicalSeedURL(raw string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Hostname() == "" || parsed.User != nil {
		return "", ErrInvalidSourceURL
	}
	host, err := normalizeHost(parsed.Hostname())
	if err != nil {
		return "", err
	}
	port := parsed.Port()
	if (strings.EqualFold(parsed.Scheme, "https") && port == "443") || (strings.EqualFold(parsed.Scheme, "http") && port == "80") {
		port = ""
	}
	if strings.Contains(host, ":") {
		parsed.Host = "[" + host + "]"
	} else {
		parsed.Host = host
	}
	if port != "" {
		parsed.Host += ":" + port
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	escapedPath := normalizeEscapedPath(parsed.EscapedPath())
	if escapedPath == "" {
		escapedPath = "/"
		parsed.Path = "/"
	}
	if safeTrailingSlashEquivalence(escapedPath) && escapedPath != "/" {
		escapedPath = strings.TrimRight(escapedPath, "/")
		parsed.Path = strings.TrimRight(parsed.Path, "/")
	}
	parsed.RawPath = escapedPath
	values, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return "", err
	}
	parsed.RawQuery = values.Encode()
	parsed.Fragment = ""
	parsed.ForceQuery = false
	return parsed.String(), nil
}

func normalizeEscapedPath(escaped string) string {
	var normalized strings.Builder
	normalized.Grow(len(escaped))
	for i := 0; i < len(escaped); i++ {
		if escaped[i] == '%' && i+2 < len(escaped) && isHex(escaped[i+1]) && isHex(escaped[i+2]) {
			normalized.WriteByte('%')
			normalized.WriteByte(toUpperHex(escaped[i+1]))
			normalized.WriteByte(toUpperHex(escaped[i+2]))
			i += 2
			continue
		}
		normalized.WriteByte(escaped[i])
	}
	return normalized.String()
}

func safeTrailingSlashEquivalence(escaped string) bool {
	if strings.Contains(escaped, "%") {
		return false
	}
	for _, segment := range strings.Split(escaped, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return strings.HasSuffix(escaped, "/")
}

func isHex(value byte) bool {
	return value >= '0' && value <= '9' || value >= 'a' && value <= 'f' || value >= 'A' && value <= 'F'
}

func toUpperHex(value byte) byte {
	if value >= 'a' && value <= 'f' {
		return value - ('a' - 'A')
	}
	return value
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
	seedHost, err := normalizeHost(seed.Hostname())
	if err != nil {
		return domain.Source{}, fmt.Errorf("%w: %q", ErrInvalidSourceURL, raw.SeedURL)
	}
	if isAggregatorDomain(seedHost) {
		return domain.Source{}, fmt.Errorf("%w: seed host %s", ErrDisallowedSource, seedHost)
	}
	if len(raw.AllowedArtifactHosts) == 0 {
		return domain.Source{}, fmt.Errorf("%w: artifact allowlist is empty", ErrInvalidSource)
	}
	allowed := make([]string, 0, len(raw.AllowedArtifactHosts))
	seenHosts := map[string]struct{}{}
	for _, value := range raw.AllowedArtifactHosts {
		host, err := normalizeHost(value)
		if err != nil || !sameFirstPartyHost(seedHost, host) || isAggregatorDomain(host) {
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

func normalizeHost(host string) (string, error) {
	host = strings.TrimSpace(host)
	if strings.HasSuffix(host, ".") {
		host = strings.TrimSuffix(host, ".")
		if strings.HasSuffix(host, ".") {
			return "", fmt.Errorf("invalid DNS host %q", host)
		}
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "" {
		return "", errors.New("empty host")
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String(), nil
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || ascii == "" || strings.Contains(ascii, "..") {
		return "", fmt.Errorf("invalid DNS host %q", host)
	}
	ascii = strings.ToLower(strings.TrimRight(ascii, "."))
	if _, err := publicsuffix.EffectiveTLDPlusOne(ascii); err != nil {
		return "", fmt.Errorf("host has no registrable domain: %q", host)
	}
	return ascii, nil
}

var aggregatorDomains = map[string]struct{}{
	"cafef.vn": {}, "vietstock.vn": {}, "fireant.vn": {}, "stockbiz.vn": {}, "24hmoney.vn": {},
}

func isAggregatorDomain(host string) bool {
	registrable, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return false
	}
	_, exists := aggregatorDomains[registrable]
	return exists
}

func sameFirstPartyHost(seedHost, artifactHost string) bool {
	seedHost, seedErr := normalizeHost(seedHost)
	artifactHost, artifactErr := normalizeHost(artifactHost)
	if seedErr != nil || artifactErr != nil {
		return false
	}
	seedIP := net.ParseIP(seedHost)
	artifactIP := net.ParseIP(artifactHost)
	if seedIP != nil || artifactIP != nil {
		return seedIP != nil && artifactIP != nil && seedIP.String() == artifactIP.String()
	}
	seedDomain, seedErr := publicsuffix.EffectiveTLDPlusOne(seedHost)
	artifactDomain, artifactErr := publicsuffix.EffectiveTLDPlusOne(artifactHost)
	return seedErr == nil && artifactErr == nil && seedDomain == artifactDomain
}
