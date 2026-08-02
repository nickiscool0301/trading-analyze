package universe

import (
	"context"
	"errors"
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
	svc := New(fetcher, fakeValidator{}, fakeObjects{}, &fakeRepository{})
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
	_, err := New(&fakeFetcher{}, fakeValidator{}, fakeObjects{}, &fakeRepository{}).Sync(context.Background(), validInput(members))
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
	_, err := New(fetcher, fakeValidator{}, fakeObjects{}, &fakeRepository{}).Sync(context.Background(), input)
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

func (f fakeValidator) Validate(context.Context, io.Reader) (validate.Result, error) {
	return f.result, f.err
}

type fakeObjects struct{ key string }

func (f fakeObjects) PutVerified(context.Context, validate.Result) (string, error) { return f.key, nil }

type fakeRepository struct{ snapshot domain.UniverseSnapshot }

func (f *fakeRepository) SyncUniverse(_ context.Context, snapshot domain.UniverseSnapshot) (domain.UniverseSnapshot, error) {
	f.snapshot = snapshot
	return snapshot, nil
}

type trackingBody struct {
	io.Reader
	closed bool
}

func (b *trackingBody) Close() error { b.closed = true; return nil }
