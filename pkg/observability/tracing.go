package observability

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

// StartTracing configures global OpenTelemetry tracing with an OTLP/gRPC exporter
// pointed at the OTel Collector (endpoint like "otel-collector.monitoring:4317").
//
// It is a NO-OP when endpoint is empty: the global tracer + propagator stay the
// default no-ops, so local runs and tests need zero configuration and the bus
// carriers below inject/extract nothing. Set OTEL_EXPORTER_OTLP_ENDPOINT to turn
// it on. Returns a shutdown func that flushes buffered spans on exit.
func StartTracing(ctx context.Context, serviceName, endpoint string) (func(context.Context) error, error) {
	if endpoint == "" {
		return func(context.Context) error { return nil }, nil
	}

	exp, err := otlptracegrpc.New(ctx,
		otlptracegrpc.WithEndpoint(endpoint),
		otlptracegrpc.WithInsecure(), // in-cluster traffic to the Collector
	)
	if err != nil {
		return nil, err
	}

	res, err := resource.New(ctx, resource.WithAttributes(semconv.ServiceName(serviceName)))
	if err != nil {
		return nil, err
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)

	// W3C Trace Context is what makes ONE trace id flow across every transport:
	// otelgrpc/otelhttp inject it into gRPC metadata / HTTP headers, and our
	// kafkabus/rabbitmq carriers inject it into message headers. Baggage rides
	// along for any extra correlation keys.
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	return tp.Shutdown, nil
}
