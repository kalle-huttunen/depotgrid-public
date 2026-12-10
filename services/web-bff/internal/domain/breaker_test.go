package domain

import (
	"testing"
	"time"
)

func TestSlidingBreakerTripsOnLatencyBreachAndRecoversAfterCooldown(t *testing.T) {
	b := NewSlidingBreaker(120*time.Millisecond, 0.02, 5*time.Second)
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	if b.ShouldShed(now, false) {
		t.Fatalf("expected breaker closed initially")
	}
	if !b.ShouldShed(now, true) {
		t.Fatalf("expected OpenFeature override to shed immediately")
	}

	// Record a 240ms enrichment spike -> trips open.
	if !b.Record(240*time.Millisecond, false, now) {
		t.Fatalf("expected 240ms spike to trip 120ms breaker")
	}
	if !b.ShouldShed(now.Add(2*time.Second), false) {
		t.Fatalf("expected breaker to remain open inside cooldown window")
	}
	if b.ShouldShed(now.Add(6*time.Second), false) {
		t.Fatalf("expected breaker to close after cooldown expires")
	}
}
