package universe

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/domain"
	"trading-analyze/internal/fetch"
	"trading-analyze/internal/validate"
)

func TestSyncRejectsWrongConstituentCountBeforeFetch(t *testing.T) {
	fetcher := &fakeFetcher{}
	svc := New(fetcher, fakeValidator{}, &fakeObjects{}, &fakeRepository{})
	_, err := svc.Sync(context.Background(), Input{Name: "VN30", Members: []MemberInput{{Ticker: "ACB"}}})
	if !errors.Is(err, ErrExpectedThirtyMembers) {
		t.Fatalf("got %v", err)
	}
	if fetcher.calls != 0 {
		t.Fatalf("fetch called %d times", fetcher.calls)
	}
}

func TestSyncRejectsDuplicateNormalizedTicker(t *testing.T) {
	members := validMembers()
	members[0].Ticker = "ACB"
	members[1].Ticker = " acb "
	_, err := New(&fakeFetcher{}, fakeValidator{}, &fakeObjects{}, &fakeRepository{}).Sync(context.Background(), validInput(members))
	if !errors.Is(err, ErrDuplicateTicker) {
		t.Fatalf("got %v", err)
	}
}

func TestSyncClosesEvidenceBodyAndPersistsVerifiedMetadata(t *testing.T) {
	body := &trackingBody{Reader: strings.NewReader("%PDF-verified")}
	objects := &fakeObjects{key: "sha256/aa/bb/evidence"}
	repo := &fakeRepository{}
	input := validInput(validMembers())
	input.EvidenceURL = "https://example.test/evidence.pdf"
	svc := New(&fakeFetcher{response: fetch.Response{Body: body}}, fakeValidator{result: validate.Result{SHA256: "18a44e4002150c81914ba84bad719bc41fed145fd948ca072289ba35e2bb7141", ByteLength: 13, Bytes: []byte("%PDF-verified")}}, objects, repo)
	got, err := svc.Sync(context.Background(), input)
	if err != nil {
		t.Fatal(err)
	}
	if !body.closed {
		t.Fatal("evidence body was not closed")
	}
	if got.EvidenceSHA256 == "" || got.EvidenceObjectKey != objects.key {
		t.Fatalf("metadata = %#v", got)
	}
	if repo.snapshot.EvidenceSHA256 == "" || len(repo.snapshot.Members) != 30 {
		t.Fatalf("repository snapshot = %#v", repo.snapshot)
	}
}

func TestSyncRejectsInvalidEvidenceURLBeforeFetch(t *testing.T) {
	fetcher := &fakeFetcher{}
	input := validInput(validMembers())
	input.EvidenceURL = "http://example.test/evidence.pdf"
	_, err := New(fetcher, fakeValidator{}, &fakeObjects{}, &fakeRepository{}).Sync(context.Background(), input)
	if !errors.Is(err, ErrEvidenceURL) {
		t.Fatalf("got %v", err)
	}
	if fetcher.calls != 0 {
		t.Fatalf("fetch called %d times", fetcher.calls)
	}
}

func TestValidateForProductionRequiresCanonicalSnapshot(t *testing.T) {
	err := ValidateForProduction(domain.UniverseSnapshot{Name: "VN30", Canonical: false})
	if !errors.Is(err, ErrNonCanonicalSnapshot) {
		t.Fatalf("got %v", err)
	}
}

func TestSyncRejectsCollapsedIssuerMemberships(t *testing.T) {
	repo := &fakeRepository{snapshot: domain.UniverseSnapshot{Members: []domain.Issuer{{ID: "same"}}}}
	input := validInput(validMembers())
	body := &trackingBody{Reader: strings.NewReader("%PDF-verified")}
	svc := New(&fakeFetcher{response: fetch.Response{Body: body}}, fakeValidator{result: validate.Result{SHA256: "18a44e4002150c81914ba84bad719bc41fed145fd948ca072289ba35e2bb7141", ByteLength: 13, Bytes: []byte("%PDF-verified")}}, &fakeObjects{key: "sha256/key"}, repo)
	_, err := svc.Sync(context.Background(), input)
	if !errors.Is(err, ErrIssuerCardinality) {
		t.Fatalf("got %v", err)
	}
}

func TestSyncRetriesAdoptExistingVerifiedEvidenceKey(t *testing.T) {
	objects := &fakeObjects{computed: true}
	repo := &fakeRepository{err: domain.ErrUniverseConflict, failOnce: true}
	input := validInput(validMembers())
	result := validate.Result{SHA256: "18a44e4002150c81914ba84bad719bc41fed145fd948ca072289ba35e2bb7141", ByteLength: 13, Bytes: []byte("%PDF-verified")}
	newService := func() *Service {
		return New(&fakeFetcher{response: fetch.Response{Body: &trackingBody{Reader: strings.NewReader("%PDF-verified")}}}, fakeValidator{result: result}, objects, repo)
	}
	_, _ = newService().Sync(context.Background(), input)
	_, _ = newService().Sync(context.Background(), input)
	if objects.calls != 2 || objects.keys[0] != objects.keys[1] || len(objects.writes) != 1 || objects.deletes != 0 {
		t.Fatalf("evidence adoption calls=%d keys=%v", objects.calls, objects.keys)
	}
	if objects.keys[0] != "sha256/18/a4/18a44e4002150c81914ba84bad719bc41fed145fd948ca072289ba35e2bb7141" {
		t.Fatalf("unexpected SHA-derived key %q", objects.keys[0])
	}
}

func TestSyncHOSEVN30PersistsCanonicalAPIEvidence(t *testing.T) {
	indexFetcher := &hoseIndexFixture{pages: map[int]string{
		1: indexPage(1, 3, 30, []string{"VIC", "ACB"}),
		2: indexPage(2, 3, 30, []string{"FPT", "HPG"}),
		3: indexPage(3, 3, 30, fixtureTickers(26)),
	}}
	index, err := FetchHOSEVN30(context.Background(), indexFetcher)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(index.Evidence)
	validator := jsonFakeValidator{result: validate.Result{SHA256: hex.EncodeToString(sum[:]), ByteLength: int64(len(index.Evidence)), Bytes: index.Evidence}}
	repo := &fakeRepository{}
	svc := New(indexFetcher, validator, &fakeObjects{key: "sha256/index"}, repo)
	got, err := svc.SyncHOSEVN30(context.Background(), time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Canonical || len(got.Members) != 30 || repo.snapshot.EvidenceURL != hoseVN30IndexURL {
		t.Fatalf("snapshot = %#v", got)
	}
}

func validInput(members []MemberInput) Input {
	return Input{Name: "VN30", AnnouncedAt: time.Date(2026, 7, 3, 0, 0, 0, 0, time.UTC), EffectiveFrom: time.Date(2026, 7, 6, 0, 0, 0, 0, time.UTC), EvidenceURL: "https://example.test/evidence.pdf", Members: members}
}

func validMembers() []MemberInput {
	members := make([]MemberInput, 30)
	for i := range members {
		members[i] = MemberInput{Ticker: "T" + string(rune('A'+i/26)) + string(rune('A'+i%26)), LegalName: "Issuer " + string(rune('A'+i)), Venue: "HOSE"}
	}
	return members
}

type fakeFetcher struct {
	response fetch.Response
	calls    int
}

func (f *fakeFetcher) Get(context.Context, string) (fetch.Response, error) {
	f.calls++
	return f.response, nil
}

type fakeValidator struct {
	result validate.Result
	err    error
}

type jsonFakeValidator struct {
	result validate.Result
}

func (f jsonFakeValidator) Validate(context.Context, io.Reader) (validate.Result, error) {
	return f.result, nil
}

func (f jsonFakeValidator) ValidateJSON(context.Context, io.Reader) (validate.Result, error) {
	return f.result, nil
}

func (f fakeValidator) Validate(context.Context, io.Reader) (validate.Result, error) {
	return f.result, f.err
}

type fakeObjects struct {
	key      string
	computed bool
	calls    int
	keys     []string
	writes   map[string]int
	deletes  int
}

func (f *fakeObjects) PutVerified(_ context.Context, result validate.Result) (string, error) {
	f.calls++
	key := f.key
	if f.computed {
		sum := sha256.Sum256(result.Bytes)
		hash := hex.EncodeToString(sum[:])
		key = "sha256/" + hash[:2] + "/" + hash[2:4] + "/" + hash
	}
	if f.writes == nil {
		f.writes = make(map[string]int)
	}
	if f.writes[key] == 0 {
		f.writes[key]++
	}
	f.keys = append(f.keys, key)
	return key, nil
}

type fakeRepository struct {
	snapshot domain.UniverseSnapshot
	err      error
	failOnce bool
	calls    int
}

func (f *fakeRepository) SyncUniverse(_ context.Context, snapshot domain.UniverseSnapshot) (domain.UniverseSnapshot, error) {
	f.calls++
	if f.failOnce && f.calls == 1 {
		return domain.UniverseSnapshot{}, f.err
	}
	if len(f.snapshot.Members) == 0 && !f.failOnce {
		for i := range snapshot.Members {
			snapshot.Members[i].ID = fmt.Sprintf("issuer-%d", i)
		}
	}
	if f.failOnce && len(f.snapshot.Members) == 0 {
		for i := range snapshot.Members {
			snapshot.Members[i].ID = fmt.Sprintf("issuer-%d", i)
		}
	}
	f.snapshot = snapshot
	if f.err != nil && !f.failOnce {
		return domain.UniverseSnapshot{}, f.err
	}
	return snapshot, nil
}

func (f *fakeRepository) UpsertStoredObject(context.Context, domain.StoredObject) (domain.StoredObject, error) {
	return domain.StoredObject{}, nil
}

type trackingBody struct {
	io.Reader
	closed bool
}

func (b *trackingBody) Close() error { b.closed = true; return nil }
