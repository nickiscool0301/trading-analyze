package domain

import (
	"errors"
	"time"
)

var ErrInvalidCadence = errors.New("cadence must be daily or weekly")

// SourceFreshness defines operational health separately from scheduling:
// Due means the cadence says a run should start; Stale means source health is
// degraded. Disabled sources are neither due nor stale because they are not
// operationally scheduled. A successful source becomes stale only after two
// cadence intervals, the documented grace period.
func SourceFreshness(enabled bool, cadence string, asOf time.Time, lastSuccess, lastAttempt *time.Time, attemptStatus RunStatus) (due, stale bool, err error) {
	interval, err := CadenceDuration(cadence)
	if err != nil {
		return false, false, err
	}
	if !enabled {
		return false, false, nil
	}
	if lastSuccess == nil {
		return true, true, nil
	}
	age := asOf.Sub(*lastSuccess)
	due = age >= interval
	stale = age > 2*interval
	if lastAttempt != nil && lastAttempt.After(*lastSuccess) && (attemptStatus == RunFailed || attemptStatus == RunPartial) {
		stale = true
	}
	return due, stale, nil
}

func CadenceDuration(cadence string) (time.Duration, error) {
	switch cadence {
	case "daily":
		return 24 * time.Hour, nil
	case "weekly":
		return 7 * 24 * time.Hour, nil
	default:
		return 0, ErrInvalidCadence
	}
}
