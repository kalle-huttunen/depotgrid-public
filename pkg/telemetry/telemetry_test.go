package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
)

func TestWrapHTTPHandlerInjectsHopHeadersAndCorrelatesLogs(t *testing.T) {
	meta := ServiceMeta{
		ServiceName:    "web-bff",
		ServiceVersion: "v1.2.0",
		Track:          "green",
		PodName:        "web-bff-7c9d",
		SchemaPhase:    "expand-004",
	}
	shutdown, err := SetupOTel(context.Background(), meta, "")
	if err != nil {
		t.Fatalf("SetupOTel: %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()

	var logBuf bytes.Buffer
	logger := NewLogger(&logBuf, meta, slog.LevelInfo)
	reg := prometheus.NewRegistry()
	metrics := NewRPCMetrics(reg)

	handler := WrapHTTPHandler(meta, metrics, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger.InfoContext(r.Context(), "served game detail")
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/games/karelian-signal", nil))

	if got := rec.Header().Get(HeaderTrack); got != "green" {
		t.Fatalf("expected track=green, got %q", got)
	}
	traceID := rec.Header().Get(HeaderTraceID)
	if len(traceID) != 32 {
		t.Fatalf("expected 32-char trace_id header, got %q", traceID)
	}

	var entry map[string]any
	if err := json.Unmarshal(logBuf.Bytes(), &entry); err != nil {
		t.Fatalf("unmarshal log json: %v", err)
	}
	if entry["trace_id"] != traceID {
		t.Fatalf("expected JSON log trace_id %q to match header %q", entry["trace_id"], traceID)
	}
}
