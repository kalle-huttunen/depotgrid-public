package domain

import (
	"sort"
	"sync"
	"time"
)

const (
	WidgetRecommendations = "recommendations"
	WidgetReviews         = "reviews"
	WidgetActivityFeed    = "activity_feed"
	WidgetPlayerCounts    = "player_counts"
)

// AllWidgets lists the four secondary enrichment slots guarded by independent breakers.
func AllWidgets() []string {
	return []string{
		WidgetRecommendations,
		WidgetReviews,
		WidgetActivityFeed,
		WidgetPlayerCounts,
	}
}

type sample struct {
	latency time.Duration
	failed  bool
}

// SlidingBreaker trips open when sliding-window p95 latency or failure ratio breaches thresholds.
type SlidingBreaker struct {
	mu               sync.Mutex
	windowSize       int
	p95Threshold     time.Duration
	errRatioMax      float64
	cooldown         time.Duration
	samples          []sample
	cursor           int
	openUntil        time.Time
}

// NewSlidingBreaker initializes a latency and error-ratio circuit breaker.
func NewSlidingBreaker(p95Threshold time.Duration, errRatioMax float64, cooldown time.Duration) *SlidingBreaker {
	if p95Threshold <= 0 {
		p95Threshold = 120 * time.Millisecond
	}
	if errRatioMax <= 0 {
		errRatioMax = 0.02
	}
	if cooldown <= 0 {
		cooldown = 8 * time.Second
	}
	return &SlidingBreaker{
		windowSize:   20,
		p95Threshold: p95Threshold,
		errRatioMax:  errRatioMax,
		cooldown:     cooldown,
	}
}

// ShouldShed returns true when forced by OpenFeature or while the breaker is tripped open.
func (b *SlidingBreaker) ShouldShed(now time.Time, openFeatureForced bool) bool {
	if openFeatureForced {
		return true
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return now.Before(b.openUntil)
}

// Record logs one RPC call outcome and trips the breaker if thresholds breach.
func (b *SlidingBreaker) Record(elapsed time.Duration, failed bool, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	s := sample{latency: elapsed, failed: failed}
	if len(b.samples) < b.windowSize {
		b.samples = append(b.samples, s)
	} else {
		b.samples[b.cursor] = s
		b.cursor = (b.cursor + 1) % b.windowSize
	}

	// Fast trip if a call timed out or exceeded 1.5x p95 threshold immediately.
	if elapsed >= (b.p95Threshold*3)/2 || (failed && elapsed >= b.p95Threshold) {
		b.openUntil = now.Add(b.cooldown)
		return true
	}
	if len(b.samples) < 4 {
		return now.Before(b.openUntil)
	}

	durations := make([]time.Duration, len(b.samples))
	failures := 0
	for i, item := range b.samples {
		durations[i] = item.latency
		if item.failed {
			failures++
		}
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p95Idx := (len(durations) * 95) / 100
	if p95Idx >= len(durations) {
		p95Idx = len(durations) - 1
	}

	errRatio := float64(failures) / float64(len(b.samples))
	if durations[p95Idx] > b.p95Threshold || errRatio > b.errRatioMax {
		b.openUntil = now.Add(b.cooldown)
		return true
	}
	return now.Before(b.openUntil)
}
