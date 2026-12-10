package telemetry

import (
	"context"
	"io"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

type traceLogHandler struct {
	inner slog.Handler
}

func (h *traceLogHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h *traceLogHandler) Handle(ctx context.Context, rec slog.Record) error {
	sc := trace.SpanFromContext(ctx).SpanContext()
	if sc.IsValid() {
		rec.AddAttrs(
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}
	return h.inner.Handle(ctx, rec)
}

func (h *traceLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &traceLogHandler{inner: h.inner.WithAttrs(attrs)}
}

func (h *traceLogHandler) WithGroup(name string) slog.Handler {
	return &traceLogHandler{inner: h.inner.WithGroup(name)}
}

// NewLogger builds a structured JSON slog.Logger that automatically injects trace_id and span_id.
func NewLogger(out io.Writer, meta ServiceMeta, level slog.Level) *slog.Logger {
	base := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level})
	withMeta := base.WithAttrs([]slog.Attr{
		slog.String("service", meta.ServiceName),
		slog.String("version", meta.ServiceVersion),
		slog.String("track", meta.Track),
		slog.String("pod", meta.PodName),
	})
	return slog.New(&traceLogHandler{inner: withMeta})
}
