package collect

import (
	"errors"
	"testing"
	"time"

	"trading-analyze/internal/domain"
)

func TestSourceDueUsesDailyHOSEAndWeeklyIssuerIR(t *testing.T) {
	now := time.Date(2026, 8, 2, 12, 0, 0, 0, time.FixedZone("ICT", 7*60*60))
	cases := []struct {
		name   string
		source domain.Source
		last   time.Time
		want   bool
	}{
		{"hose due", domain.Source{OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true}, now.Add(-25 * time.Hour), true},
		{"hose not due", domain.Source{OwnerKind: domain.SourceExchange, Cadence: "daily", Enabled: true}, now.Add(-23 * time.Hour), false},
		{"issuer due", domain.Source{OwnerKind: domain.SourceIssuerIR, Cadence: "weekly", Enabled: true}, now.Add(-8 * 24 * time.Hour), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SourceDue(tc.source, tc.last, now); got != tc.want {
				t.Fatalf("due = %v", got)
			}
		})
	}
}

func TestBackfillWindowsAreNewestToOldest(t *testing.T) {
	windows := BackfillWindows(time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC), 3)
	if len(windows) != 3 || !windows[0].From.After(windows[1].From) || !windows[1].From.After(windows[2].From) {
		t.Fatalf("windows = %#v", windows)
	}
}

func TestIssuerCollectionRequiresNormalizedCanonicalMembership(t *testing.T) {
	members := []domain.Issuer{{ID: "issuer-1", Ticker: "HPG"}}
	if err := ValidateIssuerSelection(" hpg ", members); err != nil {
		t.Fatal(err)
	}
	if err := ValidateIssuerSelection("VIC", members); !errors.Is(err, ErrIssuerNotCanonicalMember) {
		t.Fatalf("err = %v", err)
	}
}
