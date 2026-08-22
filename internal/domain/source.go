package domain

import "time"

type SourceKind string

const (
	SourceExchange   SourceKind = "exchange"
	SourceIssuerIR   SourceKind = "issuer_ir"
	SourceRegulator  SourceKind = "regulator"
	SourceDepository SourceKind = "depository"
)

type AdapterKind string

const (
	AdapterHOSEDisclosures AdapterKind = "hose_disclosures"
	AdapterHTML            AdapterKind = "html"
	AdapterBrowser         AdapterKind = "browser_links"
	AdapterACBAPI          AdapterKind = "acb_api"
	AdapterHDBAPI          AdapterKind = "hdb_api"
)

type Source struct {
	ID                   string
	IssuerID             string
	Ticker               string
	OwnerKind            SourceKind
	Name                 string
	SeedURL              string
	AdapterKind          AdapterKind
	Cadence              string
	AllowedArtifactHosts []string
	Enabled              bool
}

type Publication struct {
	ID               string
	SourceID         string
	DocumentID       string
	LandingURL       string
	ArtifactURL      string
	FinalURL         string
	PublishedAt      *time.Time
	RetrievedAt      time.Time
	OriginalTitle    string
	OriginalCategory string
	ResponseHeaders  map[string][]string
}

type Candidate struct {
	ID               string
	SourceID         string
	IssuerID         string
	PublishedAt      *time.Time
	LandingURL       string
	ArtifactURL      string
	OriginalTitle    string
	OriginalCategory string
	Metadata         map[string]any
}
