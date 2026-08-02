package testutil

import (
	"context"
	"strings"
	"testing"
	"time"

	"trading-analyze/internal/validate"
)

func TestClamAVServerSupportsHealthAndScanModes(t *testing.T) {
	server := NewClamAV(t)
	scanner := validate.NewClamAV(server.Address(), time.Second)
	if err := scanner.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		mode   ClamAVMode
		status validate.ScanStatus
	}{
		{name: "clean", mode: ClamAVClean, status: validate.ScanClean},
		{name: "infected", mode: ClamAVInfected, status: validate.ScanInfected},
		{name: "error", mode: ClamAVError, status: validate.ScanError},
	} {
		t.Run(test.name, func(t *testing.T) {
			server.SetMode(test.mode)
			status, err := scanner.Scan(context.Background(), strings.NewReader("payload"))
			if err != nil {
				t.Fatal(err)
			}
			if status != test.status {
				t.Fatalf("status = %v, want %v", status, test.status)
			}
		})
	}
}
