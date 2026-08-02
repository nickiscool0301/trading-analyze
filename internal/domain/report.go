package domain

import (
	"errors"
	"strings"
	"time"
)

type PeriodKind string

const (
	PeriodQuarter PeriodKind = "quarter"
	PeriodInterim PeriodKind = "interim"
	PeriodAnnual  PeriodKind = "annual"
)

type ReportScope string

const (
	ScopeConsolidated ReportScope = "consolidated"
	ScopeSeparate     ReportScope = "separate"
	ScopeCombined     ReportScope = "combined"
)

type Assurance string

const (
	AssuranceAudited   Assurance = "audited"
	AssuranceReviewed  Assurance = "reviewed"
	AssuranceUnaudited Assurance = "unaudited"
	AssuranceUnknown   Assurance = "unknown"
)

const ReportFinancialStatement = "financial_statement"

type FinancialReport struct {
	ID              string
	IssuerID        string
	FiscalPeriodEnd time.Time
	PeriodKind      PeriodKind
	ReportType      string
	Scope           ReportScope
	Assurance       Assurance
}

func (r FinancialReport) Key() string {
	return strings.Join([]string{
		r.IssuerID,
		r.FiscalPeriodEnd.Format("2006-01-02"),
		string(r.PeriodKind),
		r.ReportType,
		string(r.Scope),
		string(r.Assurance),
	}, "|")
}

type ReportRevision struct {
	ID                   string
	FinancialReportID    string
	RevisionKind         RevisionKind
	PublishedAt          *time.Time
	SupersedesRevisionID string
}

var ErrCrossReportSupersession = errors.New("report revision cannot supersede a revision from another financial report")
var ErrMissingSupersededRevision = errors.New("report revision supersedes a missing revision")

func ValidateSupersession(revision, superseded ReportRevision) error {
	if revision.FinancialReportID != superseded.FinancialReportID {
		return ErrCrossReportSupersession
	}
	return nil
}

type Document struct {
	ID               string
	ReportRevisionID string
	ObjectSHA256     string
	Language         Language
}

type StoredObject struct {
	SHA256     string
	MediaType  string
	ByteLength int64
	ObjectKey  string
	ScanStatus string
	Metadata   map[string]any
}

type QuarantineObject struct {
	SHA256     string
	ObjectKey  string
	ByteLength int64
	Reason     string
}

type Language string

const (
	LanguageVietnamese Language = "vi"
	LanguageEnglish    Language = "en"
	LanguageBilingual  Language = "bilingual"
	LanguageUnknown    Language = "unknown"
)

type RevisionKind string

const (
	RevisionOriginal    RevisionKind = "original"
	RevisionCorrection  RevisionKind = "correction"
	RevisionSupplement  RevisionKind = "supplement"
	RevisionReplacement RevisionKind = "replacement"
)
