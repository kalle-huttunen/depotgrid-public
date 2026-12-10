package app

import (
	"encoding/json"
	"sync"
	"time"

	"depotgrid/pkg/telemetry"
)

// TelemetrySnapshot represents the live platform state pushed to the UI Telemetry Bar over SSE.
type TelemetrySnapshot struct {
	Track               string                `json:"track"`
	Revision            string                `json:"revision"`
	Pod                 string                `json:"pod"`
	SchemaPhase         string                `json:"schema_phase"`
	TraceID             string                `json:"trace_id"`
	CacheOutcome        string                `json:"cache_outcome"`
	BundlePricingActive bool                  `json:"bundle_pricing_active"`
	ShedWidgets         []string              `json:"shed_widgets"`
	BreakerStates       map[string]bool       `json:"breaker_states"`
	SigningKeys         []SigningKeySummary   `json:"signing_keys,omitempty"`
	Hops                []telemetry.HopRecord `json:"hops"`
	UpdatedAtUnixMs     int64                 `json:"updated_at_unix_ms"`
}

// SigningKeySummary exposes Ed25519 key status in the Hop Inspector drawer.
type SigningKeySummary struct {
	KeyID  string `json:"key_id"`
	Status string `json:"status"`
}

// SSEHub fans out TelemetrySnapshot updates to connected browser EventSource clients.
type SSEHub struct {
	mu          sync.RWMutex
	subscribers map[chan []byte]struct{}
	latest      TelemetrySnapshot
}

// NewSSEHub creates a fan-out SSE broadcaster with an initial baseline snapshot.
func NewSSEHub(meta telemetry.ServiceMeta) *SSEHub {
	return &SSEHub{
		subscribers: make(map[chan []byte]struct{}),
		latest: TelemetrySnapshot{
			Track:           meta.Track,
			Revision:        meta.ServiceVersion,
			Pod:             meta.PodName,
			SchemaPhase:     meta.SchemaPhase,
			CacheOutcome:    "IDLE",
			ShedWidgets:     []string{},
			BreakerStates:   map[string]bool{},
			Hops:            []telemetry.HopRecord{},
			UpdatedAtUnixMs: time.Now().UTC().UnixMilli(),
		},
	}
}

// Latest returns the most recently observed platform telemetry snapshot.
func (h *SSEHub) Latest() TelemetrySnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.latest
}

// Publish updates the latest snapshot and broadcasts JSON bytes non-blockingly to SSE listeners.
func (h *SSEHub) Publish(snap TelemetrySnapshot) {
	snap.UpdatedAtUnixMs = time.Now().UTC().UnixMilli()
	payload, err := json.Marshal(snap)
	if err != nil {
		return
	}

	h.mu.Lock()
	h.latest = snap
	for ch := range h.subscribers {
		select {
		case ch <- payload:
		default:
		}
	}
	h.mu.Unlock()
}

// Subscribe registers an SSE subscriber channel and returns an unsubscribe callback.
func (h *SSEHub) Subscribe() (<-chan []byte, func()) {
	ch := make(chan []byte, 8)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	initial, err := json.Marshal(h.latest)
	h.mu.Unlock()
	if err == nil {
		ch <- initial
	}

	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subscribers[ch]; ok {
			delete(h.subscribers, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}
