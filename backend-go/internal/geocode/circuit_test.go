package geocode

import (
	"testing"
	"time"

	"github.com/tess1o/geopulse/backend-go/internal/config"
)

func TestCircuitRetriesAfterDelayAndIgnoresOldFailures(t *testing.T) {
	cfg := config.Geocoding{CircuitWindow: 2, CircuitRatio: 1, CircuitDelay: time.Second, CircuitTrials: 2}
	breaker := circuit{cfg: cfg}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	allow := func(now time.Time, expected bool) uint64 {
		t.Helper()
		ok, sequence := breaker.allow(now)
		if ok != expected {
			t.Fatalf("allow at %v: %t, wanted %t", now.Sub(at), ok, expected)
		}
		return sequence
	}
	old := allow(at, true)
	for range 2 {
		breaker.done(allow(at, true), false, at)
	}
	allow(at.Add(500*time.Millisecond), false)
	recovery := at.Add(time.Second)
	trial := allow(recovery, true)
	breaker.done(old, false, recovery)
	breaker.done(trial, true, recovery)
	breaker.done(allow(recovery, true), true, recovery)
	for range 3 {
		allow(recovery, true)
	}
}
