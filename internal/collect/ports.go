package collect

import (
	"context"
	"io"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/classify"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/validate"
)

type Repository interface {
	StartRun(context.Context, domain.Source, domain.Issuer, adapters.DateWindow) (domain.CollectionRun, error)
	UpsertCandidate(context.Context, domain.Candidate) (domain.Candidate, error)
	UpsertFinancialReport(context.Context, domain.FinancialReport) (domain.FinancialReport, error)
	CreateRevision(context.Context, domain.ReportRevision) (domain.ReportRevision, error)
	UpsertStoredObject(context.Context, domain.StoredObject) (domain.StoredObject, error)
	RecordQuarantineObject(context.Context, domain.QuarantineObject) (domain.QuarantineObject, error)
	CreateDocument(context.Context, domain.Document) (domain.Document, error)
	CreatePublication(context.Context, domain.Publication) (domain.Publication, error)
	CreateReviewCase(context.Context, domain.ReviewCase) (domain.ReviewCase, error)
	PersistCandidate(context.Context, domain.CandidateRecord) (domain.CandidatePersistResult, error)
	FinishRun(context.Context, domain.CollectionRun, domain.RunSummary, error) error
}

type ObjectStore interface {
	PutVerified(context.Context, validate.Result) (string, error)
	PutVerifiedWithCreated(context.Context, validate.Result) (string, bool, error)
	PutQuarantine(context.Context, validate.Rejected) (string, error)
	DeleteVerified(context.Context, string) error
}

type Classifier interface {
	Classify(domain.Candidate) (classify.Result, error)
}

type Validator interface {
	Validate(context.Context, io.Reader) (validate.Result, error)
}

type AdapterRegistry interface {
	For(domain.AdapterKind) (adapters.SourceAdapter, error)
}

type Registry map[domain.AdapterKind]adapters.SourceAdapter

func (r Registry) For(kind domain.AdapterKind) (adapters.SourceAdapter, error) {
	adapter, ok := r[kind]
	if !ok || adapter == nil {
		return nil, ErrAdapterNotFound
	}
	return adapter, nil
}
