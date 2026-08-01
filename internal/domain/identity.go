package domain

import "time"

type Issuer struct {
	ID                 string
	LegalName          string
	Ticker             string
	Venue              string
	FiscalYearEndMonth time.Month
	FiscalYearEndDay   int
	ExpectedScopes     []ReportScope
}

type UniverseSnapshot struct {
	ID                string
	Name              string
	AnnouncedAt       time.Time
	EffectiveFrom     time.Time
	EffectiveTo       *time.Time
	EvidenceURL       string
	EvidenceSHA256    string
	EvidenceObjectKey string
	Canonical         bool
	Members           []Issuer
}
