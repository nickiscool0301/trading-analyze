package domain

import (
	"testing"
	"time"
)

func TestSourceFreshnessSemantics(t *testing.T) {
	asOf := time.Date(2026, 8, 2, 12, 0, 0, 0, time.UTC)
	success := func(age time.Duration) *time.Time { value := asOf.Add(-age); return &value }
	attempt := func(age time.Duration) *time.Time { value := asOf.Add(-age); return &value }
	tests := []struct {
		name        string
		enabled     bool
		cadence     string
		lastSuccess *time.Time
		lastAttempt *time.Time
		status      RunStatus
		due, stale  bool
	}{
		{"daily recent", true, "daily", success(12 * time.Hour), attempt(12 * time.Hour), RunSucceeded, false, false},
		{"daily due not stale", true, "daily", success(25 * time.Hour), attempt(25 * time.Hour), RunSucceeded, true, false},
		{"daily stale age", true, "daily", success(49 * time.Hour), attempt(49 * time.Hour), RunSucceeded, true, true},
		{"failed latest attempt", true, "weekly", success(24 * time.Hour), attempt(2 * time.Hour), RunFailed, false, true},
		{"never successful", true, "daily", nil, nil, "", true, true},
		{"disabled", false, "weekly", success(30 * 24 * time.Hour), attempt(30 * 24 * time.Hour), RunFailed, false, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			due, stale, err := SourceFreshness(test.enabled, test.cadence, asOf, test.lastSuccess, test.lastAttempt, test.status)
			if err != nil || due != test.due || stale != test.stale {
				t.Fatalf("due=%t stale=%t err=%v", due, stale, err)
			}
		})
	}
}

func TestCadenceDurationIsExact(t *testing.T) {
	for _, test := range []struct {
		cadence string
		want    time.Duration
	}{{"daily", 24 * time.Hour}, {"weekly", 7 * 24 * time.Hour}} {
		got, err := CadenceDuration(test.cadence)
		if err != nil || got != test.want {
			t.Fatalf("cadence=%s got=%s err=%v", test.cadence, got, err)
		}
	}
	if _, err := CadenceDuration("monthly"); err == nil {
		t.Fatal("accepted unsupported cadence")
	}
}
