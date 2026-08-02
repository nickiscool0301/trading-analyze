package domain

import (
	"errors"
	"time"
)

var ErrUniverseConflict = errors.New("universe snapshot conflicts with existing snapshot")
var ErrIdentifierConflict = errors.New("identifier history resolves to conflicting issuers")
var ErrUniverseCardinality = errors.New("universe snapshot membership cardinality mismatch")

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
