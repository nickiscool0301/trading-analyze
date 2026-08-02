package collect

import (
	"errors"
	"strings"
	"time"

	"trading-analyze/internal/domain"
)

var (
	ErrNonCanonicalSnapshot     = errors.New("collection requires an active canonical universe snapshot")
	ErrIssuerNotCanonicalMember = errors.New("issuer is not a member of the active canonical universe snapshot")
)

func RequireCanonical(snapshot domain.UniverseSnapshot, allow bool) error {
	if snapshot.Canonical || allow {
		return nil
	}
	return ErrNonCanonicalSnapshot
}

func SourceDue(source domain.Source, last, now time.Time) bool {
	if !source.Enabled {
		return false
	}
	if last.IsZero() {
		return true
	}
	interval := 24 * time.Hour
	if source.OwnerKind == domain.SourceIssuerIR || source.Cadence == "weekly" {
		interval = 7 * 24 * time.Hour
	}
	return !now.Before(last.Add(interval))
}

type DateWindow struct{ From, To time.Time }

func BackfillWindows(asOf time.Time, years int) []DateWindow {
	if years <= 0 {
		return nil
	}
	asOf = asOf.UTC().Truncate(24 * time.Hour)
	result := make([]DateWindow, 0, years)
	for i := 0; i < years; i++ {
		end := asOf.AddDate(-i, 0, 0)
		start := asOf.AddDate(-i-1, 0, 1)
		result = append(result, DateWindow{From: start, To: end})
	}
	return result
}

func ValidateIssuerSelection(ticker string, members []domain.Issuer) error {
	ticker = strings.ToUpper(strings.TrimSpace(ticker))
	for _, member := range members {
		if strings.ToUpper(strings.TrimSpace(member.Ticker)) == ticker {
			return nil
		}
	}
	return ErrIssuerNotCanonicalMember
}
