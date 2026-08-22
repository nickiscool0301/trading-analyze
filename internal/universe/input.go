package universe

import "time"

type Input struct {
	Name           string        `yaml:"name"`
	AnnouncedAt    time.Time     `yaml:"announced_at"`
	EffectiveFrom  time.Time     `yaml:"effective_from"`
	EffectiveTo    *time.Time    `yaml:"effective_to"`
	EvidenceURL    string        `yaml:"evidence_url"`
	EvidenceFormat string        `yaml:"evidence_format,omitempty"`
	Canonical      bool          `yaml:"canonical"`
	Members        []MemberInput `yaml:"members"`
}

type MemberInput struct {
	Ticker    string `yaml:"ticker"`
	LegalName string `yaml:"legal_name"`
	Venue     string `yaml:"venue"`
}
