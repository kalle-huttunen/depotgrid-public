package singlecache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSingleflightCoalescesFiveHundredConcurrentStampedeReads(t *testing.T) {
	cache := New(nil, 5*time.Second, 60*time.Second)

	var upstreamCalls atomic.Int32
	loader := func(context.Context) ([]byte, error) {
		upstreamCalls.Add(1)
		time.Sleep(35 * time.Millisecond)
		return []byte(`{"slug":"karelian-signal"}`), nil
	}

	const callers = 500
	var wg sync.WaitGroup
	var coalescedCount atomic.Int32

	wg.Add(callers)
	for i := 0; i < callers; i++ {
		go func() {
			defer wg.Done()
			body, outcome, err := cache.GetOrLoad(context.Background(), "game:karelian-signal", loader)
			if err != nil {
				t.Errorf("GetOrLoad: %v", err)
				return
			}
			if string(body) != `{"slug":"karelian-signal"}` {
				t.Errorf("unexpected payload %s", string(body))
			}
			if outcome == OutcomeCoalesced {
				coalescedCount.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := upstreamCalls.Load(); got != 1 {
		t.Fatalf("expected 500 concurrent reads to trigger 1 upstream call, got %d", got)
	}
	if coalescedCount.Load() == 0 {
		t.Fatalf("expected shared singleflight callers to report COALESCED")
	}
}
