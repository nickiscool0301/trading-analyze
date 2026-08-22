package domain

import "time"

type RunStatus string

const (
	RunRunning   RunStatus = "running"
	RunSucceeded RunStatus = "succeeded"
	RunPartial   RunStatus = "partial"
	RunFailed    RunStatus = "failed"
)

type GapReason string

const (
	GapMissingReport             GapReason = "missing_report"
	GapMissingVietnameseDocument GapReason = "missing_vietnamese_document"
	GapBlockedSource             GapReason = "blocked_source"
	GapInvalidDocument           GapReason = "invalid_document"
	GapAmbiguous                 GapReason = "ambiguous"
	GapNotApplicable             GapReason = "not_applicable"
)

type GapStatus string

const (
	GapOpen     GapStatus = "open"
	GapResolved GapStatus = "resolved"
)

type ReviewStatus string

const (
	ReviewOpen     ReviewStatus = "open"
	ReviewResolved ReviewStatus = "resolved"
)

type ReviewKind string

const (
	ReviewSourceDrift             ReviewKind = "source_drift"
	ReviewAccessBlocked           ReviewKind = "access_blocked"
	ReviewInvalidDocument         ReviewKind = "invalid_document"
	ReviewAmbiguousClassification ReviewKind = "ambiguous_classification"
	ReviewRevisionConflict        ReviewKind = "revision_conflict"
	ReviewCoverageGap             ReviewKind = "coverage_gap"
)

type RunSummary struct {
	Discovered        int
	NoCandidates      bool `json:"no_candidates"`
	Fetched           int
	Verified          int
	Deduplicated      int
	Rejected          int
	Quarantined       int
	ReviewCases       int
	NewObjects        int
	NewPublications   int
	AllowNoncanonical bool `json:"allow_noncanonical"`
}

type CandidateRecord struct {
	Report      FinancialReport
	Revision    ReportRevision
	Object      StoredObject
	Document    Document
	Publication Publication
}

type CandidatePersistResult struct {
	Report             FinancialReport
	Revision           ReportRevision
	Object             StoredObject
	Document           Document
	Publication        Publication
	ObjectCreated      bool
	PublicationCreated bool
}

type CollectionRun struct {
	ID                 string
	SourceID           string
	IssuerID           string
	UniverseSnapshotID string
	WindowStart        time.Time
	WindowEnd          time.Time
	Cursor             map[string]any
	PageFingerprint    string
	Status             RunStatus
	Summary            RunSummary
	StartedAt          time.Time
	FinishedAt         *time.Time
}

type CoverageGap struct {
	ID              string
	IssuerID        string
	FiscalPeriodEnd time.Time
	PeriodKind      PeriodKind
	Scope           ReportScope
	Assurance       Assurance
	Reason          GapReason
	Status          GapStatus
}

type ReviewCase struct {
	ID            string
	Kind          ReviewKind
	Status        ReviewStatus
	SourceID      string
	IssuerID      string
	CandidateID   string
	CoverageGapID string
	Details       map[string]any
	Resolution    map[string]any
	CreatedAt     time.Time
	ResolvedAt    *time.Time
}
