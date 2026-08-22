package collect

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"trading-analyze/internal/adapters"
	"trading-analyze/internal/adapters/hose"
	"trading-analyze/internal/classify"
	"trading-analyze/internal/domain"
	"trading-analyze/internal/validate"
)

func TestRunCreatesOneDocumentAndTwoPublicationsForSameBytes(t *testing.T) {
	payload := []byte("same report")
	fixture := newServiceFixture(payload)
	first, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.service.Run(context.Background(), fixture.irSource, fixture.issuer, fixture.window)
	if err != nil {
		t.Fatal(err)
	}
	if first.Verified != 1 || second.Deduplicated != 1 {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	if fixture.repo.objects != 1 || fixture.repo.documents != 1 || fixture.repo.publications != 2 {
		t.Fatalf("objects=%d documents=%d publications=%d", fixture.repo.objects, fixture.repo.documents, fixture.repo.publications)
	}
}

func TestRunRecordsEmptyDiscoveryOutcome(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.fetch.returnNoCandidates = true
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil {
		t.Fatal(err)
	}
	if !summary.NoCandidates || summary.Discovered != 0 {
		t.Fatalf("empty discovery summary = %+v", summary)
	}
	if fixture.repo.finishedSummary == nil || !fixture.repo.finishedSummary.NoCandidates {
		t.Fatalf("empty discovery was not persisted: %+v", fixture.repo.finishedSummary)
	}
}

func TestRunDoesNotDuplicateRepeatedPublication(t *testing.T) {
	fixture := newServiceFixture([]byte("same report"))
	if _, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window); err != nil {
		t.Fatal(err)
	}
	second, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || second.NewPublications != 0 || fixture.repo.publications != 1 {
		t.Fatalf("summary=%+v err=%v publications=%d", second, err, fixture.repo.publications)
	}
}

func TestRunUsesRepositoryStateAcrossServiceInstances(t *testing.T) {
	fixture := newServiceFixture([]byte("same report"))
	if _, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window); err != nil {
		t.Fatal(err)
	}
	secondService := New(fixture.repo, fakeRegistry{adapters: map[domain.AdapterKind]adapters.SourceAdapter{domain.AdapterHOSEDisclosures: fixture.fetch, domain.AdapterHTML: fixture.fetch}}, fixture.classifier, fixture.validator, fixture.objects)
	second, err := secondService.Run(context.Background(), fixture.irSource, fixture.issuer, fixture.window)
	if err != nil || second.Deduplicated != 1 || second.Verified != 0 {
		t.Fatalf("summary=%+v err=%v", second, err)
	}
}

func TestRunDerivesReportAndRevisionFromClassification(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.classifier.result = classify.Result{
		PeriodKind: domain.PeriodQuarter, FiscalYear: 2025, Quarter: 2,
		Scope: domain.ScopeSeparate, Assurance: domain.AssuranceReviewed,
		Language: domain.LanguageEnglish, RevisionKind: domain.RevisionCorrection,
	}
	fixture.fetch.candidate = domain.Candidate{Metadata: map[string]any{"supersedes_revision_id": "original-revision"}, ArtifactURL: "https://hose.example/report.pdf"}
	fixture.candidates = []domain.Candidate{{
		SourceID: fixture.hoseSource.ID, IssuerID: fixture.issuer.ID,
		LandingURL: "https://hose.example/landing", ArtifactURL: "https://hose.example/report.pdf",
		OriginalTitle: "Q2 2025 correction",
	}}
	if _, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window); err != nil {
		t.Fatal(err)
	}
	report := fixture.repo.report
	if !report.FiscalPeriodEnd.Equal(time.Date(2025, 6, 30, 0, 0, 0, 0, time.UTC)) || report.Scope != domain.ScopeSeparate || report.Assurance != domain.AssuranceReviewed || report.PeriodKind != domain.PeriodQuarter {
		t.Fatalf("report=%+v", report)
	}
	if fixture.repo.revision.RevisionKind != domain.RevisionCorrection || fixture.repo.revision.SupersedesRevisionID != "original-revision" || fixture.repo.document.Language != domain.LanguageEnglish {
		t.Fatalf("revision=%+v document=%+v", fixture.repo.revision, fixture.repo.document)
	}
}

func TestRunQuarantinesOnlySafeRejectedPayload(t *testing.T) {
	fixture := newServiceFixture([]byte("bad"))
	fixture.validator.err = &testRejectedError{rejected: validate.Rejected{SHA256: "hash", ByteLength: 3, Bytes: []byte("bad"), SafeToQuarantine: true, Reason: "invalid document"}}
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.Rejected != 1 || summary.Quarantined != 1 || fixture.objects.quarantineCalls != 1 {
		t.Fatalf("summary=%+v err=%v quarantine=%d", summary, err, fixture.objects.quarantineCalls)
	}
	if !fixture.objects.lastRejected.SafeToQuarantine || fixture.objects.lastRejected.Reason != "invalid document" {
		t.Fatalf("rejection metadata=%+v", fixture.objects.lastRejected)
	}

	fixture = newServiceFixture([]byte("infected"))
	fixture.validator.err = validate.ErrInfected
	summary, err = fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.Quarantined != 0 || fixture.objects.quarantineCalls != 0 {
		t.Fatalf("infected summary=%+v err=%v quarantine=%d", summary, err, fixture.objects.quarantineCalls)
	}
}

func TestRunReviewsSafeInvalidPayloadAfterQuarantine(t *testing.T) {
	fixture := newServiceFixture([]byte("bad"))
	fixture.validator.err = &rejectedWithCause{cause: validate.ErrUnsupportedContent, rejected: validate.Rejected{SHA256: "hash", ByteLength: 3, Bytes: []byte("bad"), SafeToQuarantine: true, Reason: "invalid document"}}
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.ReviewCases != 1 || summary.Quarantined != 1 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
}

func TestRunMapsRevisionRelationshipConflictToReview(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.repo.revisionErr = domain.ErrCrossReportSupersession
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.ReviewCases != 1 || fixture.repo.reviewCases != 1 {
		t.Fatalf("summary=%+v err=%v reviews=%d", summary, err, fixture.repo.reviewCases)
	}
}

func TestRunFailsAdapterAndDiscoveryErrors(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.service = New(fixture.repo, Registry{}, fixture.classifier, fixture.validator, fixture.objects)
	if _, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window); !errors.Is(err, ErrAdapterNotFound) {
		t.Fatalf("adapter error=%v", err)
	}

	fixture = newServiceFixture([]byte("report"))
	fixture.fetch.discoverErr = errors.New("discovery failed")
	_, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if !errors.Is(err, fixture.fetch.discoverErr) || fixture.repo.finishCalls != 1 {
		t.Fatalf("discovery error=%v finish calls=%d", err, fixture.repo.finishCalls)
	}
}

func TestRunCreatesOneSourceReviewForDisclosureDriftAndFinalizes(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.fetch.discoverErr = &hose.ErrSourceDrift{Fingerprint: "abc123", HTMLBytes: 42, Reason: "no recognizable records"}
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.ReviewCases != 1 || fixture.repo.reviewCases != 1 || fixture.repo.finishCalls != 1 {
		t.Fatalf("summary=%+v err=%v reviews=%d finishes=%d", summary, err, fixture.repo.reviewCases, fixture.repo.finishCalls)
	}
	if fixture.repo.lastReview.CandidateID != "" || fixture.repo.lastReview.IssuerID != "" || fixture.repo.lastReview.Kind != domain.ReviewSourceDrift {
		t.Fatalf("review=%+v", fixture.repo.lastReview)
	}
}

func TestRunMapsDiscoveryAccessBlockToSourceReview(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.fetch.discoverErr = adapters.ErrAccessBlocked
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.ReviewCases != 1 || fixture.repo.reviewCases != 1 || fixture.repo.finishCalls != 1 {
		t.Fatalf("summary=%+v err=%v reviews=%d finishes=%d", summary, err, fixture.repo.reviewCases, fixture.repo.finishCalls)
	}
	if fixture.repo.lastReview.Kind != domain.ReviewAccessBlocked || fixture.repo.lastReview.IssuerID != fixture.issuer.ID {
		t.Fatalf("review=%+v", fixture.repo.lastReview)
	}
}

func TestRunMapsReviewableErrorsAndContinues(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.classifier.err = classify.ErrAmbiguous
	fixture.fetch.err = errors.New("access blocked")
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil {
		t.Fatal(err)
	}
	if summary.ReviewCases != 1 || fixture.repo.reviewCases != 1 {
		t.Fatalf("summary=%+v reviews=%d", summary, fixture.repo.reviewCases)
	}
}

func TestRunFinishesInterruptedRunAndJoinsFinishError(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.fetch.err = context.Canceled
	fixture.repo.finishErr = errors.New("finish failed")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := fixture.service.Run(ctx, fixture.hoseSource, fixture.issuer, fixture.window)
	if !errors.Is(err, context.Canceled) || !errors.Is(err, fixture.repo.finishErr) || fixture.repo.finishCalls != 1 || fixture.repo.finishContextErr != nil {
		t.Fatalf("err=%v finish calls=%d", err, fixture.repo.finishCalls)
	}
}

func TestRunFinalizesPanicAndRepanicsOriginalValue(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.fetch.panicValue = "boom"
	fixture.repo.finishErr = errors.New("finish failed")
	defer func() {
		recovered := recover()
		if recovered != "boom" {
			t.Fatalf("recovered=%v", recovered)
		}
		if fixture.repo.finishCalls != 1 || fixture.repo.finishedErr == nil || !strings.Contains(fixture.repo.finishedErr.Error(), "panic") {
			t.Fatalf("finish calls=%d runErr=%v", fixture.repo.finishCalls, fixture.repo.finishedErr)
		}
	}()
	fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
}

func TestRunRetainsVerifiedObjectWhenAtomicPersistenceFails(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.repo.persistErr = errors.New("transaction failed")
	_, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if !errors.Is(err, fixture.repo.persistErr) || fixture.objects.deleteCalls != 0 {
		t.Fatalf("err=%v delete calls=%d", err, fixture.objects.deleteCalls)
	}
}

func TestConcurrentPersistenceFailuresNeverDeleteVerifiedObject(t *testing.T) {
	sharedObjects := &fakeObjectStore{}
	first, second := newServiceFixture([]byte("report")), newServiceFixture([]byte("report"))
	first.objects, second.objects = sharedObjects, sharedObjects
	first.repo.persistErr, second.repo.persistErr = errors.New("first transaction failed"), errors.New("second transaction failed")
	var wg sync.WaitGroup
	for _, fixture := range []*serviceFixture{first, second} {
		wg.Add(1)
		go func(f *serviceFixture) {
			defer wg.Done()
			_, _ = f.service.Run(context.Background(), f.hoseSource, f.issuer, f.window)
		}(fixture)
	}
	wg.Wait()
	if sharedObjects.deleteCalls != 0 {
		t.Fatalf("delete calls=%d", sharedObjects.deleteCalls)
	}
}

func TestRunReviewsMissingSupersededRevisionAndContinues(t *testing.T) {
	fixture := newServiceFixture([]byte("report"))
	fixture.fetch.candidates = []domain.Candidate{
		{ArtifactURL: "https://hose.example/missing.pdf", OriginalTitle: "Consolidated annual financial statements 2025 audited"},
		{ArtifactURL: "https://hose.example/valid.pdf", OriginalTitle: "Consolidated annual financial statements 2025 audited"},
	}
	fixture.repo.persistErr = domain.ErrMissingSupersededRevision
	fixture.repo.persistErrOnce = true
	summary, err := fixture.service.Run(context.Background(), fixture.hoseSource, fixture.issuer, fixture.window)
	if err != nil || summary.ReviewCases != 1 || summary.Verified != 1 {
		t.Fatalf("summary=%+v err=%v", summary, err)
	}
}

type testRejectedError struct{ rejected validate.Rejected }

func (e *testRejectedError) Error() string { return e.rejected.Error() }
func (e *testRejectedError) Unwrap() error { return e.rejected }

type rejectedWithCause struct {
	cause    error
	rejected validate.Rejected
}

func (e *rejectedWithCause) Error() string   { return e.cause.Error() }
func (e *rejectedWithCause) Unwrap() []error { return []error{e.cause, e.rejected} }

type serviceFixture struct {
	service              *Service
	repo                 *fakeRepository
	objects              *fakeObjectStore
	classifier           *fakeClassifier
	validator            *fakeValidator
	fetch                *fakeAdapter
	candidates           []domain.Candidate
	hoseSource, irSource domain.Source
	issuer               domain.Issuer
	window               adapters.DateWindow
}

func newServiceFixture(payload []byte) *serviceFixture {
	f := &serviceFixture{
		repo: &fakeRepository{}, objects: &fakeObjectStore{}, classifier: &fakeClassifier{}, validator: &fakeValidator{}, fetch: &fakeAdapter{payload: payload},
		hoseSource: domain.Source{ID: "hose", IssuerID: "issuer", AdapterKind: domain.AdapterHOSEDisclosures},
		irSource:   domain.Source{ID: "ir", IssuerID: "issuer", AdapterKind: domain.AdapterHTML},
		issuer:     domain.Issuer{ID: "issuer", FiscalYearEndMonth: 12, FiscalYearEndDay: 31},
		window:     adapters.DateWindow{From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)},
	}
	f.candidates = []domain.Candidate{{SourceID: "hose", IssuerID: "issuer", LandingURL: "https://hose.example/landing", ArtifactURL: "https://hose.example/report.pdf", OriginalTitle: "Consolidated annual financial statements 2025 audited"}}
	f.service = New(f.repo, fakeRegistry{adapters: map[domain.AdapterKind]adapters.SourceAdapter{domain.AdapterHOSEDisclosures: f.fetch, domain.AdapterHTML: f.fetch}}, f.classifier, f.validator, f.objects)
	return f
}

type fakeRegistry struct {
	adapters map[domain.AdapterKind]adapters.SourceAdapter
}

func (r fakeRegistry) For(kind domain.AdapterKind) (adapters.SourceAdapter, error) {
	return r.adapters[kind], nil
}

type fakeAdapter struct {
	payload            []byte
	err                error
	discoverErr        error
	candidate          domain.Candidate
	panicValue         any
	candidates         []domain.Candidate
	returnNoCandidates bool
}

func (a *fakeAdapter) Discover(context.Context, domain.Source, domain.Issuer, adapters.DateWindow) ([]domain.Candidate, error) {
	if a.discoverErr != nil {
		return nil, a.discoverErr
	}
	if a.candidate.ArtifactURL != "" {
		return []domain.Candidate{a.candidate}, nil
	}
	if a.returnNoCandidates {
		return nil, nil
	}
	if len(a.candidates) > 0 {
		return a.candidates, nil
	}
	return []domain.Candidate{{SourceID: "hose", IssuerID: "issuer", LandingURL: "https://hose.example/landing", ArtifactURL: "https://hose.example/report.pdf", OriginalTitle: "Consolidated annual financial statements 2025 audited"}}, nil
}
func (a *fakeAdapter) Fetch(context.Context, domain.Source, domain.Candidate) (adapters.FetchedDocument, error) {
	if a.panicValue != nil {
		panic(a.panicValue)
	}
	if a.err != nil {
		return adapters.FetchedDocument{}, a.err
	}
	return adapters.FetchedDocument{Body: io.NopCloser(strings.NewReader(string(a.payload))), FinalURL: "https://hose.example/report.pdf"}, nil
}

type fakeClassifier struct {
	result classify.Result
	err    error
}

func (c *fakeClassifier) Classify(domain.Candidate) (classify.Result, error) {
	if c.err != nil {
		return classify.Result{}, c.err
	}
	if c.result.PeriodKind != "" {
		return c.result, nil
	}
	return classify.New().Classify(domain.Candidate{OriginalTitle: "Consolidated annual financial statements 2025 audited"})
}

type fakeValidator struct {
	result validate.Result
	err    error
}

func (v *fakeValidator) Validate(_ context.Context, reader io.Reader) (validate.Result, error) {
	if v.err != nil {
		return v.result, v.err
	}
	payload, _ := io.ReadAll(reader)
	sum := sha256.Sum256(payload)
	return validate.Result{SHA256: hex.EncodeToString(sum[:]), MediaType: "application/pdf", ByteLength: int64(len(payload)), Bytes: payload}, nil
}

type fakeObjectStore struct {
	puts, quarantineCalls int
	lastRejected          validate.Rejected
	deleteCalls           int
	mu                    sync.Mutex
}

func (s *fakeObjectStore) PutVerified(context.Context, validate.Result) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.puts++
	return "verified-key", nil
}
func (s *fakeObjectStore) PutQuarantine(_ context.Context, rejected validate.Rejected) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quarantineCalls++
	s.lastRejected = rejected
	return "quarantine-key", nil
}
func (s *fakeObjectStore) DeleteVerified(context.Context, string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteCalls++
	return nil
}

type fakeRepository struct {
	objects, documents, publications, reviewCases, finishCalls int
	report                                                     domain.FinancialReport
	revision                                                   domain.ReportRevision
	document                                                   domain.Document
	finishErr                                                  error
	finishedErr                                                error
	finishedSummary                                            *domain.RunSummary
	finishContextErr                                           error
	revisionErr                                                error
	persistErr                                                 error
	persistErrOnce                                             bool
	objectKeys                                                 map[string]bool
	documentKeys                                               map[string]bool
	publicationKeys                                            map[string]bool
	lastReview                                                 domain.ReviewCase
}

func (r *fakeRepository) StartRun(context.Context, domain.UniverseSnapshot, domain.Source, domain.Issuer, adapters.DateWindow) (domain.CollectionRun, error) {
	return domain.CollectionRun{ID: "run", Status: domain.RunRunning}, nil
}
func (r *fakeRepository) UpsertCandidate(_ context.Context, candidate domain.Candidate) (domain.Candidate, error) {
	candidate.ID = "candidate"
	if candidate.LandingURL == "" {
		candidate.LandingURL = "https://hose.example/landing"
	}
	if candidate.ArtifactURL == "" {
		candidate.ArtifactURL = "https://hose.example/report.pdf"
	}
	if candidate.OriginalTitle == "" {
		candidate.OriginalTitle = "Consolidated annual financial statements 2025 audited"
	}
	return candidate, nil
}
func (r *fakeRepository) UpsertFinancialReport(_ context.Context, report domain.FinancialReport) (domain.FinancialReport, error) {
	report.ID = "report"
	r.report = report
	return report, nil
}
func (r *fakeRepository) CreateRevision(_ context.Context, revision domain.ReportRevision) (domain.ReportRevision, error) {
	if r.revisionErr != nil {
		return domain.ReportRevision{}, r.revisionErr
	}
	revision.ID = "revision"
	r.revision = revision
	return revision, nil
}
func (r *fakeRepository) UpsertStoredObject(_ context.Context, object domain.StoredObject) (domain.StoredObject, error) {
	if r.objectKeys == nil {
		r.objectKeys = map[string]bool{}
	}
	if !r.objectKeys[object.SHA256] {
		r.objects++
		r.objectKeys[object.SHA256] = true
	}
	return object, nil
}
func (r *fakeRepository) RecordQuarantineObject(context.Context, domain.QuarantineObject) (domain.QuarantineObject, error) {
	return domain.QuarantineObject{}, nil
}
func (r *fakeRepository) CreateDocument(_ context.Context, document domain.Document) (domain.Document, error) {
	if r.documentKeys == nil {
		r.documentKeys = map[string]bool{}
	}
	key := document.ReportRevisionID + "|" + document.ObjectSHA256 + "|" + string(document.Language)
	if !r.documentKeys[key] {
		r.documents++
		r.documentKeys[key] = true
	}
	document.ID = "document"
	r.document = document
	return document, nil
}
func (r *fakeRepository) CreatePublication(_ context.Context, p domain.Publication) (domain.Publication, error) {
	r.publications++
	p.ID = "publication"
	return p, nil
}
func (r *fakeRepository) CreateReviewCase(_ context.Context, review domain.ReviewCase) (domain.ReviewCase, error) {
	r.reviewCases++
	r.lastReview = review
	return domain.ReviewCase{ID: "review"}, nil
}
func (r *fakeRepository) PersistCandidate(_ context.Context, record domain.CandidateRecord) (domain.CandidatePersistResult, error) {
	if r.persistErr != nil {
		err := r.persistErr
		if r.persistErrOnce {
			r.persistErr = nil
		}
		return domain.CandidatePersistResult{}, err
	}
	if r.revisionErr != nil {
		return domain.CandidatePersistResult{}, r.revisionErr
	}
	record.Report.ID = "report"
	record.Revision.ID = "revision"
	record.Revision.FinancialReportID = record.Report.ID
	record.Document.ID = "document"
	record.Document.ReportRevisionID = record.Revision.ID
	record.Publication.ID = "publication"
	record.Publication.DocumentID = record.Document.ID
	if r.objectKeys == nil {
		r.objectKeys = map[string]bool{}
	}
	if r.documentKeys == nil {
		r.documentKeys = map[string]bool{}
	}
	if r.publicationKeys == nil {
		r.publicationKeys = map[string]bool{}
	}
	r.report = record.Report
	r.revision = record.Revision
	r.document = record.Document
	objectCreated := !r.objectKeys[record.Object.SHA256]
	if objectCreated {
		r.objectKeys[record.Object.SHA256] = true
		r.objects++
	}
	documentKey := record.Revision.ID + "|" + record.Object.SHA256 + "|" + string(record.Document.Language)
	if !r.documentKeys[documentKey] {
		r.documentKeys[documentKey] = true
		r.documents++
	}
	publicationKey := record.Publication.SourceID + "|" + record.Publication.ArtifactURL + "|" + record.Document.ID
	publicationCreated := !r.publicationKeys[publicationKey]
	if publicationCreated {
		r.publicationKeys[publicationKey] = true
		r.publications++
	}
	return domain.CandidatePersistResult{Report: record.Report, Revision: record.Revision, Object: record.Object, Document: record.Document, Publication: record.Publication, ObjectCreated: objectCreated, PublicationCreated: publicationCreated}, nil
}
func (r *fakeRepository) FinishRun(ctx context.Context, _ domain.CollectionRun, summary domain.RunSummary, runErr error) error {
	r.finishCalls++
	r.finishContextErr = ctx.Err()
	r.finishedSummary = &summary
	r.finishedErr = runErr
	return r.finishErr
}
