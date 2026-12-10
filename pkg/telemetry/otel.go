package telemetry

import (
	"context"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// ServiceMeta holds runtime deployment identity attached to spans, logs, and hop headers.
type ServiceMeta struct {
	ServiceName    string
	ServiceVersion string
	Track          string
	PodName        string
	SchemaPhase    string
}

// MetaFromEnv reads deployment metadata from Twelve-Factor environment variables.
func MetaFromEnv(defaultName, defaultTrack string) ServiceMeta {
	host, _ := os.Hostname()
	return ServiceMeta{
		ServiceName:    envOr("SERVICE_NAME", defaultName),
		ServiceVersion: envOr("SERVICE_VERSION", "v1.1.0"),
		Track:          envOr("DEPLOYMENT_TRACK", defaultTrack),
		PodName:        envOr("POD_NAME", envOr("HOSTNAME", host)),
		SchemaPhase:    envOr("SCHEMA_PHASE", "expand-004"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// SetupOTel initializes W3C trace context propagation and an OTLP gRPC TracerProvider.
func SetupOTel(ctx context.Context, meta ServiceMeta, otlpEndpoint string) (func(context.Context) error, error) {
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceName(meta.ServiceName),
			semconv.ServiceVersion(meta.ServiceVersion),
			attribute.String("deployment.track", meta.Track),
			attribute.String("k8s.pod.name", meta.PodName),
			attribute.String("db.schema_phase", meta.SchemaPhase),
		),
	)
	if err != nil {
		return nil, err
	}

	opts := []sdktrace.TracerProviderOption{
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	}
	if otlpEndpoint != "" {
		expCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		exp, expErr := otlptracegrpc.New(expCtx,
			otlptracegrpc.WithEndpointURL(otlpEndpoint),
			otlptracegrpc.WithInsecure(),
		)
		if expErr == nil {
			opts = append(opts, sdktrace.WithBatcher(exp))
		}
	}

	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	return tp.Shutdown, nil
}
